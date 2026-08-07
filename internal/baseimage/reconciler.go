package baseimage

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"unicode/utf8"

	"github.com/nartc/nartctl/internal/host"
	"github.com/nartc/nartctl/internal/protocol"
)

const MaximumObservationDetailBytes = 4096

type BuildService interface {
	Build(context.Context, BuildRequest) (Result, error)
}

type Reconciler struct {
	HostID          protocol.RandomID
	BootID          protocol.RandomID
	RestartEvidence protocol.HostRestartEvidence
	Platform        string
	DataDirectory   string
	GuestCommit     string
	GuestProtocol   int
	Builder         BuildService
}

func (reconciler Reconciler) Reconcile(ctx context.Context, desired protocol.DesiredState) (protocol.ObservedSnapshot, error) {
	if reconciler.HostID == "" || reconciler.BootID == "" {
		return protocol.ObservedSnapshot{}, errors.New("base-image reconciler Host identity is incomplete")
	}
	if reconciler.Platform == "" || reconciler.DataDirectory == "" || reconciler.GuestCommit == "" ||
		reconciler.GuestProtocol <= 0 || reconciler.Builder == nil {
		return protocol.ObservedSnapshot{}, errors.New("base-image reconciler configuration is incomplete")
	}
	if len(desired.Cancellations) != 0 || len(desired.InputEnvelopeRefs) != 0 ||
		len(desired.SandboxExercises) != 0 || len(desired.WorkOrderLaunches) != 0 {
		return protocol.ObservedSnapshot{}, errors.New("Host received unsupported desired-state resources")
	}
	observed := make([]protocol.ObservedBaseImage, 0, len(desired.BaseImageBuilds))
	seen := make(map[protocol.RandomID]struct{}, len(desired.BaseImageBuilds))
	for _, intent := range desired.BaseImageBuilds {
		if _, duplicate := seen[intent.BuildID]; duplicate {
			return protocol.ObservedSnapshot{}, fmt.Errorf("duplicate base-image build %s", intent.BuildID)
		}
		seen[intent.BuildID] = struct{}{}
		observed = append(observed, reconciler.build(ctx, intent))
	}
	freeDiskBytes, err := freeBytes(reconciler.DataDirectory)
	if err != nil {
		return protocol.ObservedSnapshot{}, err
	}
	return protocol.ObservedSnapshot{
		Tag:                      "ObservedSnapshot",
		ProtocolVersion:          protocol.Version,
		HostID:                   reconciler.HostID,
		BootID:                   reconciler.BootID,
		RestartEvidence:          reconciler.RestartEvidence,
		AcceptedWorkOrderIDs:     []protocol.RandomID{},
		Sandboxes:                []protocol.Sandbox{},
		AgentRuns:                []protocol.AgentRun{},
		PlacementAttempts:        []protocol.PlacementAttempt{},
		ExecutionEpochs:          []protocol.ExecutionEpoch{},
		SandboxInventory:         []protocol.ObservedSandboxInventory{},
		FreeDiskBytes:            freeDiskBytes,
		FirstAvailableSequence:   0,
		LastProducedSequence:     0,
		LastAcknowledgedSequence: 0,
		BaseImages:               observed,
		SandboxExercises:         []protocol.ObservedSandboxExercise{},
		WorkOrderExecutions:      []protocol.ObservedWorkOrderExecution{},
	}, nil
}

func (reconciler Reconciler) build(ctx context.Context, intent protocol.BaseImageBuildIntent) protocol.ObservedBaseImage {
	failed := func(err error) protocol.ObservedBaseImage {
		return protocol.ObservedBaseImage{
			BuildID: intent.BuildID, EnvironmentRevisionID: intent.EnvironmentRevisionID,
			Status: "failed", Cached: false, Detail: boundedObservationDetail(err.Error()),
		}
	}
	if intent.Platform != reconciler.Platform {
		return failed(fmt.Errorf("base-image intent platform %s does not match Host platform %s", intent.Platform, reconciler.Platform))
	}
	result, err := reconciler.Builder.Build(ctx, BuildRequest{
		SourceImage:          intent.SourceImage,
		Platform:             intent.Platform,
		Architecture:         intent.Architecture,
		GuestVersion:         intent.GuestVersion,
		GuestCommit:          reconciler.GuestCommit,
		GuestProtocolVersion: reconciler.GuestProtocol,
		DiskSizeBytes:        int64(intent.DiskSizeBytes),
		Resources: host.ResourceRequest{
			VCPUs: intent.Resources.VCPUs, MemoryMiB: intent.Resources.MemoryMiB, DiskGiB: intent.Resources.DiskGiB,
		},
	})
	if err != nil {
		return failed(err)
	}
	diskDigest := protocol.Sha256Digest(result.Manifest.Disk.Digest)
	detail := "base image published"
	if result.Cached {
		detail = "cached base image validated"
	}
	return protocol.ObservedBaseImage{
		BuildID: intent.BuildID, EnvironmentRevisionID: intent.EnvironmentRevisionID,
		Status: "succeeded", BaseImageID: result.ID, DiskDigest: &diskDigest,
		Cached: result.Cached, Detail: detail,
	}
}

func boundedObservationDetail(detail string) string {
	if detail == "" {
		return "base-image build failed without detail"
	}
	if len(detail) <= MaximumObservationDetailBytes {
		return detail
	}
	const suffix = " [truncated]"
	prefixBytes := MaximumObservationDetailBytes - len(suffix)
	for prefixBytes > 0 && !utf8.ValidString(detail[:prefixBytes]) {
		prefixBytes--
	}
	return detail[:prefixBytes] + suffix
}

func freeBytes(path string) (uint64, error) {
	var stats syscall.Statfs_t
	if err := syscall.Statfs(path, &stats); err != nil {
		return 0, fmt.Errorf("inspect base-image filesystem capacity: %w", err)
	}
	return stats.Bavail * uint64(stats.Bsize), nil
}
