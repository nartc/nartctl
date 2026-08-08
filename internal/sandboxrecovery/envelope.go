// Package sandboxrecovery owns the durable, Host-local boot contract stored
// beside each writable Sandbox disk.
package sandboxrecovery

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"

	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/runner"
	"github.com/nartc/nartctl/internal/runner/firecracker"
)

const (
	FileName             = "runner.json"
	SchemaVersion        = 1
	MaximumEnvelopeBytes = 64 * 1024
	bytesPerGiB          = uint64(1024 * 1024 * 1024)
)

var (
	releaseVersionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?$`)
	gitCommitPattern      = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// Envelope contains the immutable identity and exact native inputs required
// to cold boot one retained writable disk. It intentionally contains no
// credentials or Controller authorization.
type Envelope struct {
	SchemaVersion                int                      `json:"schemaVersion"`
	SandboxID                    protocol.RandomID        `json:"sandboxId"`
	Platform                     string                   `json:"platform"`
	GuestVersion                 string                   `json:"guestVersion"`
	GuestCommit                  protocol.GitCommit       `json:"guestCommit"`
	GuestProtocolVersion         int                      `json:"guestProtocolVersion"`
	PreparedImageRevision        protocol.RandomID        `json:"preparedImageRevision"`
	ConfiguredTemplateRevisionID protocol.RandomID        `json:"configuredTemplateRevisionId"`
	Resources                    protocol.ResourceRequest `json:"resources"`
	Spec                         runner.SandboxSpec       `json:"spec"`
}

// Compatibility is supplied by the running Host so an old or transplanted
// envelope cannot silently become bootable under the wrong platform or wire
// protocol.
type Compatibility struct {
	SandboxID       protocol.RandomID
	Platform        string
	ProtocolVersion int
	DiskPath        string
}

type GuestProtocolIncompatibilityError struct {
	GuestProtocolVersion int
	HostProtocolVersion  int
}

func (err GuestProtocolIncompatibilityError) Error() string {
	return fmt.Sprintf(
		"Sandbox recovery envelope Guest protocol is %d, Host requires %d",
		err.GuestProtocolVersion,
		err.HostProtocolVersion,
	)
}

func Load(path string, compatibility Compatibility) (Envelope, error) {
	if !filepath.IsAbs(path) {
		return Envelope{}, errors.New("Sandbox recovery envelope path must be absolute")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return Envelope{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
		return Envelope{}, errors.New("Sandbox recovery envelope is not a private regular file")
	}
	if info.Size() <= 0 || info.Size() > MaximumEnvelopeBytes {
		return Envelope{}, fmt.Errorf("Sandbox recovery envelope size is outside 1..%d bytes", MaximumEnvelopeBytes)
	}
	file, err := os.Open(path)
	if err != nil {
		return Envelope{}, fmt.Errorf("open Sandbox recovery envelope: %w", err)
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, MaximumEnvelopeBytes+1))
	if err != nil {
		return Envelope{}, fmt.Errorf("read Sandbox recovery envelope: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var envelope Envelope
	if err := decoder.Decode(&envelope); err != nil {
		return Envelope{}, fmt.Errorf("decode Sandbox recovery envelope: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return Envelope{}, errors.New("Sandbox recovery envelope contains trailing JSON values")
	}
	if err := Validate(envelope, compatibility); err != nil {
		return Envelope{}, err
	}
	return envelope, nil
}

func Write(path string, envelope Envelope, compatibility Compatibility) error {
	if !filepath.IsAbs(path) {
		return errors.New("Sandbox recovery envelope path must be absolute")
	}
	if err := Validate(envelope, compatibility); err != nil {
		return err
	}
	body, err := json.Marshal(envelope)
	if err != nil {
		return fmt.Errorf("encode Sandbox recovery envelope: %w", err)
	}
	body = append(body, '\n')
	if len(body) > MaximumEnvelopeBytes {
		return fmt.Errorf("Sandbox recovery envelope exceeds %d bytes", MaximumEnvelopeBytes)
	}
	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, ".runner-*")
	if err != nil {
		return fmt.Errorf("create temporary Sandbox recovery envelope: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return fmt.Errorf("protect Sandbox recovery envelope: %w", err)
	}
	if _, err := temporary.Write(body); err != nil {
		temporary.Close()
		return fmt.Errorf("write Sandbox recovery envelope: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return fmt.Errorf("sync Sandbox recovery envelope: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close Sandbox recovery envelope: %w", err)
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("publish Sandbox recovery envelope: %w", err)
	}
	return syncDirectory(directory)
}

func Validate(envelope Envelope, compatibility Compatibility) error {
	if compatibility.SandboxID == "" || compatibility.Platform == "" || compatibility.ProtocolVersion <= 0 ||
		!filepath.IsAbs(compatibility.DiskPath) {
		return errors.New("Sandbox recovery compatibility contract is incomplete")
	}
	if err := validateRandomID("compatibility Sandbox ID", compatibility.SandboxID); err != nil {
		return err
	}
	if envelope.SchemaVersion != SchemaVersion {
		return fmt.Errorf("Sandbox recovery envelope schema is %d, expected %d", envelope.SchemaVersion, SchemaVersion)
	}
	if envelope.SandboxID != compatibility.SandboxID || envelope.Spec.ID != string(compatibility.SandboxID) {
		return errors.New("Sandbox recovery envelope identity does not match its directory")
	}
	if envelope.Platform != compatibility.Platform {
		return fmt.Errorf("Sandbox recovery envelope platform %q does not match Host platform %q", envelope.Platform, compatibility.Platform)
	}
	if !releaseVersionPattern.MatchString(envelope.GuestVersion) || !gitCommitPattern.MatchString(string(envelope.GuestCommit)) {
		return errors.New("Sandbox recovery envelope Guest release identity is invalid")
	}
	if envelope.GuestProtocolVersion != compatibility.ProtocolVersion {
		return GuestProtocolIncompatibilityError{
			GuestProtocolVersion: envelope.GuestProtocolVersion,
			HostProtocolVersion:  compatibility.ProtocolVersion,
		}
	}
	if envelope.PreparedImageRevision == "" || envelope.ConfiguredTemplateRevisionID == "" {
		return errors.New("Sandbox recovery envelope revision identity is incomplete")
	}
	for label, id := range map[string]protocol.RandomID{
		"Sandbox ID":                   envelope.SandboxID,
		"prepared image revision":      envelope.PreparedImageRevision,
		"configured Template revision": envelope.ConfiguredTemplateRevisionID,
	} {
		if err := validateRandomID(label, id); err != nil {
			return err
		}
	}
	if envelope.Resources.VCPUs == 0 || envelope.Resources.MemoryMiB == 0 || envelope.Resources.DiskGiB == 0 ||
		envelope.Resources.VCPUs > uint64(math.MaxInt64) || envelope.Resources.MemoryMiB > uint64(math.MaxInt64) ||
		envelope.Resources.DiskGiB > uint64(math.MaxInt64)/bytesPerGiB {
		return errors.New("Sandbox recovery envelope resources are outside supported bounds")
	}
	if envelope.Spec.VCPUCount != int(envelope.Resources.VCPUs) || envelope.Spec.MemoryMiB != int(envelope.Resources.MemoryMiB) {
		return errors.New("Sandbox recovery envelope resources do not match its native boot specification")
	}
	if filepath.Clean(envelope.Spec.DiskPath) != filepath.Clean(compatibility.DiskPath) {
		return errors.New("Sandbox recovery envelope disk path does not match its directory")
	}
	if !filepath.IsAbs(envelope.Spec.KernelImagePath) {
		return errors.New("Sandbox recovery envelope kernel path must be absolute")
	}
	for label, path := range map[string]string{
		"kernel image": envelope.Spec.KernelImagePath,
		"Sandbox disk": envelope.Spec.DiskPath,
	} {
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("inspect Sandbox recovery %s: %w", label, err)
		}
		if !info.Mode().IsRegular() || info.Size() <= 0 {
			return fmt.Errorf("Sandbox recovery %s is not a positive regular file", label)
		}
	}
	diskInfo, err := os.Stat(envelope.Spec.DiskPath)
	if err != nil {
		return fmt.Errorf("inspect Sandbox recovery disk size: %w", err)
	}
	if diskInfo.Size() != int64(envelope.Resources.DiskGiB*bytesPerGiB) {
		return errors.New("Sandbox recovery envelope disk size does not match its resource contract")
	}
	if envelope.Spec.GuestCID < 3 || envelope.Spec.GuestPort == 0 {
		return errors.New("Sandbox recovery envelope Guest socket identity is invalid")
	}
	wantBootArgs, err := firecracker.DefaultBootArgs(firecracker.GuestBootParameters{
		SandboxID:                    string(envelope.SandboxID),
		PreparedImageRevision:        string(envelope.PreparedImageRevision),
		ConfiguredTemplateRevisionID: string(envelope.ConfiguredTemplateRevisionID),
		GuestPort:                    envelope.Spec.GuestPort,
	})
	if err != nil {
		return fmt.Errorf("derive Sandbox recovery boot arguments: %w", err)
	}
	if envelope.Spec.BootArgs != wantBootArgs {
		return errors.New("Sandbox recovery envelope boot arguments do not match its immutable identity")
	}
	return nil
}

func validateRandomID(label string, value protocol.RandomID) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var decoded protocol.RandomID
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return fmt.Errorf("invalid Sandbox recovery %s: %w", label, err)
	}
	return nil
}

func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}
