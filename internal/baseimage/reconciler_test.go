package baseimage

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/nartc/nartctl/internal/imagebuilder"
	"github.com/nartc/nartctl/internal/protocol"
)

type fakeBuildService struct {
	request BuildRequest
	result  Result
	err     error
}

func (service *fakeBuildService) Build(_ context.Context, request BuildRequest) (Result, error) {
	service.request = request
	return service.result, service.err
}

func TestReconcilerBuildsDesiredBaseImage(t *testing.T) {
	t.Parallel()

	build := &fakeBuildService{result: Result{
		ID: strings.Repeat("a", 64),
		Manifest: imagebuilder.Manifest{
			Disk: imagebuilder.DiskIdentity{Digest: "sha256:" + strings.Repeat("b", 64)},
		},
	}}
	reconciler := Reconciler{
		HostID: "11111111-1111-4111-8111-111111111111", BootID: "88888888-8888-4888-8888-888888888888",
		RestartEvidence: protocol.HostRestartEvidence{Classification: "unknown"},
		Platform:        "linux-amd64-firecracker-v1", DataDirectory: t.TempDir(),
		GuestCommit: strings.Repeat("c", 40), GuestProtocol: 1, Builder: build,
	}
	desired := desiredBaseImageFixture()
	observed, err := reconciler.Reconcile(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	if len(observed.BaseImages) != 1 || observed.BaseImages[0].Status != "succeeded" {
		t.Fatalf("unexpected observation: %+v", observed.BaseImages)
	}
	if build.request.SourceImage != desired.BaseImageBuilds[0].SourceImage || build.request.GuestCommit != strings.Repeat("c", 40) {
		t.Fatalf("unexpected build request: %+v", build.request)
	}
	if build.request.Resources.VCPUs != 2 || build.request.DiskSizeBytes != 4*1024*1024*1024 {
		t.Fatalf("unexpected build resources: %+v", build.request)
	}
}

func TestReconcilerReportsBoundedBuildFailure(t *testing.T) {
	t.Parallel()

	build := &fakeBuildService{err: errors.New(strings.Repeat("failure", 1024))}
	reconciler := Reconciler{
		HostID: "11111111-1111-4111-8111-111111111111", BootID: "88888888-8888-4888-8888-888888888888",
		RestartEvidence: protocol.HostRestartEvidence{Classification: "unknown"},
		Platform:        "linux-amd64-firecracker-v1", DataDirectory: t.TempDir(),
		GuestCommit: strings.Repeat("c", 40), GuestProtocol: 1, Builder: build,
	}
	observed, err := reconciler.Reconcile(context.Background(), desiredBaseImageFixture())
	if err != nil {
		t.Fatal(err)
	}
	image := observed.BaseImages[0]
	if image.Status != "failed" || image.BaseImageID != "" || image.DiskDigest != nil || image.Cached {
		t.Fatalf("unexpected failed observation: %+v", image)
	}
	if len(image.Detail) > MaximumObservationDetailBytes || !strings.HasSuffix(image.Detail, " [truncated]") {
		t.Fatalf("failure detail was not bounded: %d bytes", len(image.Detail))
	}
}

func desiredBaseImageFixture() protocol.DesiredState {
	return protocol.DesiredState{
		Tag: "DesiredState", ProtocolVersion: protocol.Version,
		IncarnationID: "99999999-9999-4999-8999-999999999999", Revision: 1,
		Mode:               "reconcile",
		AcceptedWorkOrders: []protocol.WorkOrder{}, Sandboxes: []protocol.Sandbox{},
		AgentRuns: []protocol.AgentRun{}, PlacementAttempts: []protocol.PlacementAttempt{}, ExecutionEpochs: []protocol.ExecutionEpoch{},
		Cancellations: []protocol.RandomID{}, InputEnvelopeRefs: []string{},
		BaseImageBuilds: []protocol.BaseImageBuildIntent{{
			BuildID:               "10101010-1010-4010-8010-101010101010",
			EnvironmentRevisionID: "20202020-2020-4020-8020-202020202020",
			SourceImage:           "docker.io/library/debian@sha256:" + strings.Repeat("d", 64),
			Platform:              "linux-amd64-firecracker-v1", Architecture: "amd64", GuestVersion: "v0.3.1",
			DiskSizeBytes: 4 * 1024 * 1024 * 1024,
			Resources:     protocol.ResourceRequest{VCPUs: 2, MemoryMiB: 2048, DiskGiB: 4},
		}},
	}
}
