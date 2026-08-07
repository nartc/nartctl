// Package sandboxexercise implements the Phase 1 Controller-owned Firecracker
// lifecycle proof without exposing a general physical-Host command API.
package sandboxexercise

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"time"
	"unicode/utf8"

	"github.com/nartc/nartctl/internal/guest"
	"github.com/nartc/nartctl/internal/host"
	"github.com/nartc/nartctl/internal/imagebuilder"
	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/runner"
	"github.com/nartc/nartctl/internal/runner/firecracker"
	"github.com/nartc/nartctl/internal/sandboxrecovery"
)

const (
	maximumResultBytes = 1024 * 1024
	maximumDetailBytes = 4096
	proofContents      = "nartctl-cold-boot-proof\n"
	proofPath          = "/workspace/.nartctl-cold-boot-proof"
	guestPort          = 10789
)

var baseImageIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type InstalledIdentity struct {
	Version         string
	Commit          string
	ProtocolVersion int
}

type BaseImageResolver interface {
	Resolve(context.Context, protocol.SandboxExerciseIntent, InstalledIdentity) (string, error)
}

type BootExpectation struct {
	SandboxID                    protocol.RandomID
	GuestVersion                 string
	PreparedImageRevision        protocol.RandomID
	ConfiguredTemplateRevisionID protocol.RandomID
}

type BootEvidence struct {
	GuestBootID protocol.RandomID
	Command     protocol.SandboxCommandObservation
}

type Machine interface {
	BootAndRun(context.Context, runner.SandboxSpec, bool, BootExpectation, guest.Command) (BootEvidence, error)
	Destroy(context.Context, string) error
}

type Service struct {
	DataDirectory   string
	KernelImagePath string
	Installed       InstalledIdentity
	Capacity        *host.CapacityLedger
	Images          BaseImageResolver
	Disks           runner.ImageDiskBackend
	Machine         Machine
}

type persistedResult struct {
	SchemaVersion int                              `json:"schemaVersion"`
	Intent        protocol.SandboxExerciseIntent   `json:"intent"`
	Observation   protocol.ObservedSandboxExercise `json:"observation"`
}

func (service Service) Exercise(ctx context.Context, intent protocol.SandboxExerciseIntent) (protocol.ObservedSandboxExercise, error) {
	if err := service.validate(); err != nil {
		return protocol.ObservedSandboxExercise{}, err
	}
	resultPath, err := service.resultPath(intent.ExerciseID)
	if err != nil {
		return protocol.ObservedSandboxExercise{}, err
	}
	if result, err := readPersistedResult(resultPath); err == nil {
		if !reflect.DeepEqual(result.Intent, intent) {
			return protocol.ObservedSandboxExercise{}, fmt.Errorf("Sandbox exercise %s was replayed with different immutable content", intent.ExerciseID)
		}
		return result.Observation, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return protocol.ObservedSandboxExercise{}, err
	}

	observation, runErr := service.run(ctx, intent)
	if runErr != nil {
		observation = protocol.ObservedSandboxExercise{
			ExerciseID: intent.ExerciseID,
			Status:     "failed",
			Detail:     boundedDetail(runErr.Error()),
		}
	}
	if err := writePersistedResult(resultPath, persistedResult{
		SchemaVersion: 1,
		Intent:        intent,
		Observation:   observation,
	}); err != nil {
		return protocol.ObservedSandboxExercise{}, err
	}
	return observation, nil
}

func (service Service) run(ctx context.Context, intent protocol.SandboxExerciseIntent) (observation protocol.ObservedSandboxExercise, returnErr error) {
	sourcePath, err := service.Images.Resolve(ctx, intent, service.Installed)
	if err != nil {
		return protocol.ObservedSandboxExercise{}, fmt.Errorf("resolve verified base image: %w", err)
	}
	reservation, err := service.Capacity.Reserve("sandbox-exercise:"+string(intent.ExerciseID), host.ResourceRequest{
		VCPUs: intent.Resources.VCPUs, MemoryMiB: intent.Resources.MemoryMiB, DiskGiB: intent.Resources.DiskGiB,
	}, false)
	if err != nil {
		return protocol.ObservedSandboxExercise{}, fmt.Errorf("reserve Sandbox exercise capacity: %w", err)
	}
	defer func() {
		returnErr = errors.Join(returnErr, reservation.Release())
	}()

	sandboxDirectory := filepath.Join(service.DataDirectory, "sandboxes", string(intent.ExerciseID))
	diskPath := filepath.Join(sandboxDirectory, imagebuilder.DiskFileName)
	if err := service.Machine.Destroy(context.WithoutCancel(ctx), string(intent.ExerciseID)); err != nil {
		return protocol.ObservedSandboxExercise{}, fmt.Errorf("clear prior Sandbox runtime: %w", err)
	}
	if err := os.RemoveAll(sandboxDirectory); err != nil {
		return protocol.ObservedSandboxExercise{}, fmt.Errorf("clear prior Sandbox disk: %w", err)
	}
	defer func() {
		cleanupContext := context.WithoutCancel(ctx)
		returnErr = errors.Join(returnErr, service.Machine.Destroy(cleanupContext, string(intent.ExerciseID)))
		returnErr = errors.Join(returnErr, os.RemoveAll(sandboxDirectory))
	}()
	if err := service.Disks.Clone(ctx, sourcePath, diskPath); err != nil {
		return protocol.ObservedSandboxExercise{}, fmt.Errorf("clone standalone Sandbox disk: %w", err)
	}

	bootArgs, err := firecracker.DefaultBootArgs(firecracker.GuestBootParameters{
		SandboxID:                    string(intent.ExerciseID),
		PreparedImageRevision:        string(intent.PreparedImageRevision),
		ConfiguredTemplateRevisionID: string(intent.ConfiguredTemplateRevisionID),
		GuestPort:                    guestPort,
	})
	if err != nil {
		return protocol.ObservedSandboxExercise{}, err
	}
	spec := runner.SandboxSpec{
		ID: string(intent.ExerciseID), KernelImagePath: service.KernelImagePath,
		DiskPath: diskPath, BootArgs: bootArgs, VCPUCount: int(intent.Resources.VCPUs),
		MemoryMiB: int(intent.Resources.MemoryMiB), GuestCID: guestCID(intent.ExerciseID), GuestPort: guestPort,
	}
	if err := sandboxrecovery.Write(
		filepath.Join(sandboxDirectory, sandboxrecovery.FileName),
		sandboxrecovery.Envelope{
			SchemaVersion: sandboxrecovery.SchemaVersion, SandboxID: intent.ExerciseID,
			Platform: intent.Platform, GuestVersion: intent.GuestVersion,
			GuestCommit:                  protocol.GitCommit(service.Installed.Commit),
			GuestProtocolVersion:         service.Installed.ProtocolVersion,
			PreparedImageRevision:        intent.PreparedImageRevision,
			ConfiguredTemplateRevisionID: intent.ConfiguredTemplateRevisionID,
			Resources:                    intent.Resources, Spec: spec,
		},
		sandboxrecovery.Compatibility{
			SandboxID: intent.ExerciseID, Platform: intent.Platform,
			ProtocolVersion: service.Installed.ProtocolVersion, DiskPath: diskPath,
		},
	); err != nil {
		return protocol.ObservedSandboxExercise{}, fmt.Errorf("persist Sandbox recovery envelope: %w", err)
	}
	expected := BootExpectation{
		SandboxID: intent.ExerciseID, GuestVersion: intent.GuestVersion,
		PreparedImageRevision:        intent.PreparedImageRevision,
		ConfiguredTemplateRevisionID: intent.ConfiguredTemplateRevisionID,
	}
	first, err := service.Machine.BootAndRun(ctx, spec, false, expected, proofWriteCommand())
	if err != nil {
		return protocol.ObservedSandboxExercise{}, fmt.Errorf("first Firecracker boot: %w", err)
	}
	if err := verifyProofOutput(first.Command); err != nil {
		return protocol.ObservedSandboxExercise{}, fmt.Errorf("first-boot proof command: %w", err)
	}
	if err := service.Machine.Destroy(ctx, string(intent.ExerciseID)); err != nil {
		return protocol.ObservedSandboxExercise{}, fmt.Errorf("stop first Firecracker boot: %w", err)
	}
	cold, err := service.Machine.BootAndRun(ctx, spec, true, expected, proofReadCommand())
	if err != nil {
		return protocol.ObservedSandboxExercise{}, fmt.Errorf("Firecracker cold boot: %w", err)
	}
	if first.GuestBootID == cold.GuestBootID {
		return protocol.ObservedSandboxExercise{}, errors.New("cold boot reused the first Guest boot ID")
	}
	if err := verifyProofOutput(cold.Command); err != nil {
		return protocol.ObservedSandboxExercise{}, fmt.Errorf("cold-boot proof command: %w", err)
	}
	if err := service.Machine.Destroy(ctx, string(intent.ExerciseID)); err != nil {
		return protocol.ObservedSandboxExercise{}, fmt.Errorf("destroy cold-booted Firecracker VM: %w", err)
	}
	return protocol.ObservedSandboxExercise{
		ExerciseID: intent.ExerciseID, Status: "succeeded",
		FirstGuestBootID: &first.GuestBootID, ColdGuestBootID: &cold.GuestBootID,
		FirstCommand: &first.Command, ColdCommand: &cold.Command,
		Detail: "Firecracker create, Guest command, cold boot, and destroy succeeded",
	}, nil
}

func (service Service) validate() error {
	if !filepath.IsAbs(service.DataDirectory) || service.DataDirectory == string(filepath.Separator) {
		return errors.New("Sandbox exercise data directory must be an absolute non-root path")
	}
	if !filepath.IsAbs(service.KernelImagePath) {
		return errors.New("Sandbox exercise kernel path must be absolute")
	}
	if service.Installed.Version == "" || service.Installed.Commit == "" || service.Installed.ProtocolVersion <= 0 {
		return errors.New("Sandbox exercise installed identity is incomplete")
	}
	if service.Capacity == nil || service.Images == nil || service.Disks == nil || service.Machine == nil {
		return errors.New("Sandbox exercise dependencies are incomplete")
	}
	return nil
}

func (service Service) resultPath(exerciseID protocol.RandomID) (string, error) {
	root := filepath.Join(service.DataDirectory, "sandbox-exercises")
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", fmt.Errorf("create Sandbox exercise result root: %w", err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		return "", fmt.Errorf("protect Sandbox exercise result root: %w", err)
	}
	return filepath.Join(root, string(exerciseID)+".json"), nil
}

func proofWriteCommand() guest.Command {
	return guest.Command{
		Argv: []string{"/bin/sh", "-c",
			"printf 'nartctl-cold-boot-proof\\n' > " + proofPath +
				" && /usr/bin/sync -f " + proofPath +
				" && cat " + proofPath},
		WorkingDirectory: "/workspace", Environment: map[string]string{},
		Timeout: 30 * time.Second, MaxOutputBytes: 64 * 1024,
	}
}

func proofReadCommand() guest.Command {
	return guest.Command{
		Argv:             []string{"/bin/sh", "-c", "cat " + proofPath},
		WorkingDirectory: "/workspace", Environment: map[string]string{},
		Timeout: 30 * time.Second, MaxOutputBytes: 64 * 1024,
	}
}

func verifyProofOutput(command protocol.SandboxCommandObservation) error {
	if command.ExitCode != 0 || command.Signal != "" || command.TimedOut || command.OutputTruncated {
		return fmt.Errorf("command result is not successful: %+v", command)
	}
	var stdout bytes.Buffer
	for _, chunk := range command.Output {
		if chunk.Stream != "stdout" {
			return errors.New("proof command wrote to stderr")
		}
		decoded, err := decodeOutput(chunk.DataBase64)
		if err != nil {
			return err
		}
		stdout.Write(decoded)
	}
	if stdout.String() != proofContents {
		return fmt.Errorf("proof output is %q, expected %q", stdout.String(), proofContents)
	}
	return nil
}

func readPersistedResult(path string) (persistedResult, error) {
	file, err := os.Open(path)
	if err != nil {
		return persistedResult{}, err
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, maximumResultBytes+1))
	if err != nil {
		return persistedResult{}, fmt.Errorf("read Sandbox exercise result: %w", err)
	}
	if len(body) > maximumResultBytes {
		return persistedResult{}, fmt.Errorf("Sandbox exercise result exceeds %d bytes", maximumResultBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var result persistedResult
	if err := decoder.Decode(&result); err != nil {
		return persistedResult{}, fmt.Errorf("decode Sandbox exercise result: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return persistedResult{}, errors.New("Sandbox exercise result contains trailing JSON values")
	}
	if result.SchemaVersion != 1 || result.Intent.ExerciseID == "" || result.Observation.ExerciseID != result.Intent.ExerciseID {
		return persistedResult{}, errors.New("Sandbox exercise result is incomplete or incompatible")
	}
	return result, nil
}

func writePersistedResult(path string, result persistedResult) error {
	body, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("encode Sandbox exercise result: %w", err)
	}
	body = append(body, '\n')
	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, ".exercise-*")
	if err != nil {
		return fmt.Errorf("create temporary Sandbox exercise result: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return err
	}
	if _, err := temporary.Write(body); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("publish Sandbox exercise result: %w", err)
	}
	return syncDirectory(directory)
}

func boundedDetail(detail string) string {
	if detail == "" {
		return "Sandbox exercise failed without detail"
	}
	if len(detail) <= maximumDetailBytes {
		return detail
	}
	const suffix = " [truncated]"
	prefixBytes := maximumDetailBytes - len(suffix)
	for prefixBytes > 0 && !utf8.ValidString(detail[:prefixBytes]) {
		prefixBytes--
	}
	return detail[:prefixBytes] + suffix
}

func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}
