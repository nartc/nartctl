package workexecution

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nartc/nartctl/internal/guest"
	"github.com/nartc/nartctl/internal/host"
	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/runner"
	"github.com/nartc/nartctl/internal/sandboxrecovery"
	"github.com/nartc/nartctl/internal/workrecovery"
)

const (
	workHostID    = protocol.RandomID("11111111-1111-4111-8111-111111111111")
	workSandboxID = protocol.RandomID("33333333-3333-4333-8333-333333333333")
)

type fixedImageResolver struct {
	path  string
	err   error
	calls int
}

func (resolver *fixedImageResolver) Resolve(protocol.WorkOrderLaunchIntent, InstalledIdentity) (string, error) {
	resolver.calls++
	if resolver.err != nil {
		return "", resolver.err
	}
	return resolver.path, nil
}

type sparseWorkDisk struct{}

func (sparseWorkDisk) Clone(_ context.Context, sourcePath, destinationPath string) error {
	if _, err := os.Lstat(sourcePath); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(destinationPath), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(destinationPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := file.Truncate(1024 * 1024 * 1024); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

type echoSSHAgent struct{}

func (echoSSHAgent) RoundTrip(_ context.Context, request []byte) ([]byte, error) {
	return append([]byte(nil), request...), nil
}

type acceptanceCheckingRuntime struct {
	dataDirectory string
	creates       int
}

func (runtime *acceptanceCheckingRuntime) Create(_ context.Context, spec runner.SandboxSpec) (runner.Observation, error) {
	acceptedPath := filepath.Join(runtime.dataDirectory, "sandboxes", spec.ID, workrecovery.AcceptanceFileName)
	accepted, err := os.Lstat(acceptedPath)
	if err != nil {
		return runner.Observation{}, err
	}
	if !accepted.Mode().IsRegular() || accepted.Mode().Perm() != 0o600 {
		return runner.Observation{}, os.ErrPermission
	}
	runnerPath := filepath.Join(runtime.dataDirectory, "sandboxes", spec.ID, sandboxrecovery.FileName)
	if _, err := os.Lstat(runnerPath); err != nil {
		return runner.Observation{}, err
	}
	runtime.creates++
	return runner.Observation{SandboxID: spec.ID, State: runner.RuntimeRunning, Reason: "fixture-created"}, nil
}

func (*acceptanceCheckingRuntime) Observe(_ context.Context, sandboxID string) (runner.Observation, error) {
	return runner.Observation{SandboxID: sandboxID, State: runner.RuntimeAbsent, Reason: "fixture-absent"}, nil
}

func (*acceptanceCheckingRuntime) ColdBoot(context.Context, runner.SandboxSpec) (runner.Observation, error) {
	return runner.Observation{}, os.ErrInvalid
}

func (*acceptanceCheckingRuntime) Destroy(context.Context, string) error { return nil }

type workGuestListenerFactory struct {
	hello         protocol.GuestHello
	rootDirectory string
	listens       int
}

func (factory *workGuestListenerFactory) Listen(runner.SandboxSpec) (workrecovery.GuestListener, error) {
	factory.listens++
	return workGuestListener{hello: factory.hello, rootDirectory: factory.rootDirectory}, nil
}

type workGuestListener struct {
	hello         protocol.GuestHello
	rootDirectory string
}

func (listener workGuestListener) Accept(context.Context) (*guest.Client, error) {
	hostConnection, guestConnection := net.Pipe()
	go func() {
		_ = (guest.Agent{Hello: listener.hello, RootDirectory: listener.rootDirectory}).Serve(context.Background(), guestConnection)
	}()
	return guest.NewClient(hostConnection), nil
}

func (workGuestListener) Close() error { return nil }

func TestServiceDurablyAcceptsBeforeLaunchAndReplaysTerminalResult(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	sourcePath := filepath.Join(root, "base.raw")
	if err := os.WriteFile(sourcePath, []byte("base image"), 0o600); err != nil {
		t.Fatal(err)
	}
	kernelPath := filepath.Join(root, "vmlinux")
	if err := os.WriteFile(kernelPath, []byte("kernel"), 0o400); err != nil {
		t.Fatal(err)
	}
	ledger, err := host.NewCapacityLedger(host.CapacityConfig{
		MaxVMs: 3, MaxImageBuilders: 1, MaxAllocatedVCPUs: 6, MaxAllocatedMemoryMiB: 10240,
		MaxAllocatedDiskGiB: 128, MaxPerVMVCPUs: 4, MaxPerVMMemoryMiB: 8192,
		MaxPerVMDiskGiB: 64, DefaultVCPUs: 2, DefaultMemoryMiB: 3072, DefaultDiskGiB: 32,
	})
	if err != nil {
		t.Fatal(err)
	}
	images := &fixedImageResolver{path: sourcePath}
	runtime := &acceptanceCheckingRuntime{dataDirectory: root}
	guestRoot := filepath.Join(root, "guest")
	if err := os.MkdirAll(filepath.Join(guestRoot, "workspace"), 0o755); err != nil {
		t.Fatal(err)
	}
	repositorySource := filepath.Join(root, "repository-source")
	if err := os.Mkdir(repositorySource, 0o700); err != nil {
		t.Fatal(err)
	}
	runWorkGit(t, repositorySource, "init")
	runWorkGit(t, repositorySource, "config", "user.name", "nartctl test")
	runWorkGit(t, repositorySource, "config", "user.email", "nartctl@example.invalid")
	if err := os.WriteFile(filepath.Join(repositorySource, "proof.txt"), []byte("nartctl-work-order\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runWorkGit(t, repositorySource, "add", "proof.txt")
	runWorkGit(t, repositorySource, "commit", "-m", "base")
	baseCommit := strings.TrimSpace(runWorkGit(t, repositorySource, "rev-parse", "HEAD"))
	bundlePath := filepath.Join(root, "repository.bundle")
	runWorkGit(t, repositorySource, "bundle", "create", bundlePath, "HEAD")
	bundle, err := os.ReadFile(bundlePath)
	if err != nil {
		t.Fatal(err)
	}
	bundleDigest := sha256.Sum256(bundle)
	intent, desired := workDesiredFixture("/workspace")
	desired.AcceptedWorkOrders[0].BaseCommit = protocol.GitCommit(baseCommit)
	intent.Repository = &protocol.RepositoryMaterializationIntent{
		RepositorySSHURL: desired.AcceptedWorkOrders[0].RepositorySSHURL,
		BaseCommit:       protocol.GitCommit(baseCommit),
		BundleDigest:     protocol.Sha256Digest(fmt.Sprintf("sha256:%x", bundleDigest[:])),
		BundleSizeBytes:  uint64(len(bundle)), BundleBase64: base64.StdEncoding.EncodeToString(bundle),
		WorkspacePath: "/workspace",
	}
	intent.Command.Argv = []string{"/bin/sh", "-c", "cat proof.txt"}
	desired.WorkOrderLaunches[0] = intent
	listeners := &workGuestListenerFactory{hello: protocol.GuestHello{
		Tag: "GuestHello", ProtocolVersion: protocol.Version, SandboxID: intent.SandboxID,
		GuestBootID: "15151515-1515-4515-8515-151515151515", AgentVersion: intent.GuestVersion,
		PreparedImageRevision:        string(intent.PreparedImageRevision),
		ConfiguredTemplateRevisionID: intent.ConfiguredTemplateRevisionID,
	}, rootDirectory: guestRoot}
	sessions := workrecovery.NewGuestSessionRegistry()
	service := Service{
		HostID: workHostID, DataDirectory: root, KernelImagePath: kernelPath,
		Platform:  "linux-amd64-firecracker-v1",
		Installed: InstalledIdentity{Version: "v0.9.0", Commit: strings.Repeat("a", 40), ProtocolVersion: protocol.Version},
		Capacity:  ledger, Images: images, Disks: sparseWorkDisk{}, Runtime: runtime,
		Guests: listeners, GuestSessions: sessions,
		Store: workrecovery.FileAcceptanceStore{DataDirectory: root, HostID: workHostID},
		Now:   func() time.Time { return time.Date(2026, 8, 7, 23, 0, 0, 0, time.UTC) },
	}

	observed, err := service.Reconcile(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	if len(observed) != 1 || observed[0].Status != "succeeded" || observed[0].Command == nil {
		t.Fatalf("unexpected WorkOrder observation: %+v", observed)
	}
	wantOutput := base64.StdEncoding.EncodeToString([]byte("nartctl-work-order\n"))
	if len(observed[0].Command.Output) != 1 || observed[0].Command.Output[0].DataBase64 != wantOutput {
		t.Fatalf("unexpected WorkOrder output: %+v", observed[0].Command.Output)
	}
	if runtime.creates != 1 || listeners.listens != 1 || images.calls != 1 {
		t.Fatalf("unexpected launch counts: runtime=%d listeners=%d images=%d", runtime.creates, listeners.listens, images.calls)
	}
	accepted, err := service.Store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(accepted) != 1 || accepted[0].Repository == nil || !reflect.DeepEqual(accepted[0].Repository, observed[0].Repository) {
		t.Fatalf("repository materialization was not durably accepted: %+v", accepted)
	}
	if usage := ledger.Snapshot(); usage.ActiveVMs != 1 || usage.AllocatedVCPUs != 2 || usage.AllocatedMemoryMiB != 2048 {
		t.Fatalf("WorkOrder capacity was not retained: %+v", usage)
	}
	acceptedPath := filepath.Join(root, "sandboxes", string(intent.SandboxID), workrecovery.AcceptanceFileName)
	resultPath := filepath.Join(root, "sandboxes", string(intent.SandboxID), resultFileName)
	for _, path := range []string{acceptedPath, resultPath} {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
			t.Fatalf("durable WorkOrder file %s is invalid: info=%v err=%v", path, info, err)
		}
	}

	replayed, err := service.Reconcile(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(replayed, observed) || runtime.creates != 1 || listeners.listens != 1 || images.calls != 1 {
		t.Fatalf("terminal WorkOrder result was not replayed exactly: %+v", replayed)
	}
	sessions.Replace(intent.SandboxID, nil)
	if err := service.ReleaseReservation(intent.WorkOrderID); err != nil {
		t.Fatal(err)
	}
	if err := service.Store.Delete(intent.SandboxID); err != nil {
		t.Fatal(err)
	}
	desired.Sandboxes[0].DesiredState = "destroyed"
	desired.Sandboxes[0].DesiredRevision++
	desired.Sandboxes[0].ObservedLifecycle = "destroying"
	destroyed, err := service.Reconcile(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	if len(destroyed) != 0 || runtime.creates != 1 || listeners.listens != 1 || images.calls != 1 {
		t.Fatalf("destroyed Sandbox launch was recreated: %+v", destroyed)
	}
}

func TestServiceDurablyRejectsMismatchedBaseImageWithoutLaunching(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	kernelPath := filepath.Join(root, "vmlinux")
	if err := os.WriteFile(kernelPath, []byte("kernel"), 0o400); err != nil {
		t.Fatal(err)
	}
	ledger, err := host.NewCapacityLedger(host.CapacityConfig{
		MaxVMs: 3, MaxImageBuilders: 1, MaxAllocatedVCPUs: 6, MaxAllocatedMemoryMiB: 10240,
		MaxAllocatedDiskGiB: 128, MaxPerVMVCPUs: 4, MaxPerVMMemoryMiB: 8192,
		MaxPerVMDiskGiB: 64, DefaultVCPUs: 2, DefaultMemoryMiB: 3072, DefaultDiskGiB: 32,
	})
	if err != nil {
		t.Fatal(err)
	}
	images := &fixedImageResolver{err: baseImageLaunchRejection{detail: "base-image manifest does not match the WorkOrder launch identity"}}
	runtime := &acceptanceCheckingRuntime{dataDirectory: root}
	listeners := &workGuestListenerFactory{}
	intent, desired := workDesiredFixture("/workspace")
	service := Service{
		HostID: workHostID, DataDirectory: root, KernelImagePath: kernelPath,
		Platform:  "linux-amd64-firecracker-v1",
		Installed: InstalledIdentity{Version: "v0.13.1", Commit: strings.Repeat("a", 40), ProtocolVersion: protocol.Version},
		Capacity:  ledger, Images: images, Disks: sparseWorkDisk{}, Runtime: runtime,
		Guests: listeners, GuestSessions: workrecovery.NewGuestSessionRegistry(),
		Store: workrecovery.FileAcceptanceStore{DataDirectory: root, HostID: workHostID},
		Now:   func() time.Time { return time.Date(2026, 8, 12, 21, 0, 0, 0, time.UTC) },
	}

	observed, err := service.Reconcile(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	if len(observed) != 1 || observed[0].Status != "failed" ||
		!strings.Contains(observed[0].Detail, "base-image manifest does not match") ||
		observed[0].GuestBootID != nil || observed[0].Command != nil {
		t.Fatalf("unexpected rejected WorkOrder observation: %+v", observed)
	}
	accepted, err := service.Store.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(accepted) != 1 || accepted[0].Attempt.State != "failed" ||
		accepted[0].Sandbox.ObservedLifecycle != "failed" || accepted[0].Epochs[0].State != "failed" ||
		accepted[0].Attempt.EndedAt == nil || accepted[0].Epochs[0].EndedAt == nil {
		t.Fatalf("rejected WorkOrder ownership is not terminal: %+v", accepted)
	}
	if usage := ledger.Snapshot(); usage.ActiveVMs != 0 || usage.AllocatedVCPUs != 0 || usage.AllocatedMemoryMiB != 0 {
		t.Fatalf("rejected WorkOrder reserved capacity: %+v", usage)
	}
	if runtime.creates != 0 || listeners.listens != 0 || images.calls != 1 {
		t.Fatalf("rejected WorkOrder reached launch dependencies: runtime=%d listeners=%d images=%d", runtime.creates, listeners.listens, images.calls)
	}
	sandboxDirectory := filepath.Join(root, "sandboxes", string(intent.SandboxID))
	for _, path := range []string{
		filepath.Join(sandboxDirectory, workrecovery.AcceptanceFileName),
		filepath.Join(sandboxDirectory, resultFileName),
	} {
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 {
			t.Fatalf("durable rejection file %s is invalid: info=%v err=%v", path, info, err)
		}
	}
	for _, path := range []string{
		filepath.Join(sandboxDirectory, sandboxrecovery.FileName),
		filepath.Join(sandboxDirectory, "disk.raw"),
	} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("rejected WorkOrder published launch artifact %s: %v", path, err)
		}
	}

	replayed, err := service.Reconcile(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(replayed, observed) || runtime.creates != 0 || listeners.listens != 0 || images.calls != 1 {
		t.Fatalf("rejected WorkOrder result was not replayed exactly: %+v", replayed)
	}
}

func TestSSHAgentRelayRequiresCurrentRunningAttemptAndEpoch(t *testing.T) {
	_, desired := workDesiredFixture("/workspace")
	state := workrecovery.AcceptedState{
		SchemaVersion: workrecovery.AcceptanceSchemaVersion,
		WorkOrder:     desired.AcceptedWorkOrders[0],
		AgentRun:      desired.AgentRuns[0],
		Attempt:       desired.PlacementAttempts[0],
		Sandbox:       desired.Sandboxes[0],
		Epochs:        desired.ExecutionEpochs,
	}
	state.Attempt.State = "running"
	state.Epochs[0].State = "running"
	service := Service{SSHAgent: echoSSHAgent{}}
	relay, err := service.sshAgentForState(state)
	if err != nil {
		t.Fatal(err)
	}
	response, err := relay.RoundTrip(context.Background(), []byte{11})
	if err != nil || !reflect.DeepEqual(response, []byte{11}) {
		t.Fatalf("subject-scoped relay response=%x err=%v", response, err)
	}

	state.Epochs[0].State = "succeeded"
	if _, err := service.sshAgentForState(state); err == nil {
		t.Fatal("terminal execution epoch received an SSH-agent relay")
	}
	state.Epochs[0].State = "running"
	otherAttempt := protocol.RandomID("abababab-abab-4bab-8bab-abababababab")
	state.Sandbox.CurrentAttemptID = &otherAttempt
	if _, err := service.sshAgentForState(state); err == nil {
		t.Fatal("mismatched current attempt received an SSH-agent relay")
	}
}

func runWorkGit(t *testing.T, directory string, arguments ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", directory}, arguments...)...)
	command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "LC_ALL=C")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %q failed: %v\n%s", arguments, err, output)
	}
	return string(output)
}

func workDesiredFixture(workingDirectory string) (protocol.WorkOrderLaunchIntent, protocol.DesiredState) {
	workOrderID := protocol.RandomID("44444444-4444-4444-8444-444444444444")
	runID := protocol.RandomID("66666666-6666-4666-8666-666666666666")
	attemptID := protocol.RandomID("77777777-7777-4777-8777-777777777777")
	epochID := protocol.RandomID("99999999-9999-4999-8999-999999999999")
	templateID := protocol.RandomID("55555555-5555-4555-8555-555555555555")
	createdAt := protocol.Timestamp("2026-08-07T22:00:00Z")
	currentAttemptID := attemptID
	currentEpochID := epochID
	workOrder := protocol.WorkOrder{
		ID: workOrderID, CreatedAt: createdAt, Instruction: "execute the first WorkOrder",
		RepositorySSHURL: "git@github.com:nartc/nartctl.git",
		BaseCommit:       "0123456789abcdef0123456789abcdef01234567", TemplateRevisionID: templateID,
		PlatformConstraints: []string{"linux-amd64-firecracker-v1"}, RuntimeOverrides: map[string]string{},
		RecoveryPolicy: "continue-existing", RequestedPreviewPorts: []uint64{}, RetentionHours: 24,
		Phase: "accepted",
	}
	agentRun := protocol.AgentRun{ID: runID, WorkOrderID: workOrderID, AttemptIDs: []protocol.RandomID{attemptID}}
	attempt := protocol.PlacementAttempt{
		ID: attemptID, AgentRunID: runID, HostID: workHostID, SandboxID: workSandboxID,
		StartedAt: createdAt, State: "pending", EpochIDs: []protocol.RandomID{epochID},
	}
	sandbox := protocol.Sandbox{
		ID: workSandboxID, WorkOrderID: workOrderID, HostID: workHostID, TemplateRevisionID: templateID,
		DesiredState: "running", DesiredRevision: 1, ObservedLifecycle: "queued",
		CurrentAttemptID: &currentAttemptID, CurrentEpochID: &currentEpochID,
	}
	epoch := protocol.ExecutionEpoch{
		ID: epochID, AttemptID: attemptID, MintedBy: "controller",
		FencingToken: "12121212-1212-4212-8212-121212121212",
		HostBootID:   "13131313-1313-4313-8313-131313131313", StartedAt: createdAt, State: "pending",
	}
	intent := protocol.WorkOrderLaunchIntent{
		WorkOrderID: workOrderID, SandboxID: workSandboxID, BaseImageID: strings.Repeat("c", 64),
		DiskDigest: protocol.Sha256Digest("sha256:" + strings.Repeat("d", 64)),
		Platform:   "linux-amd64-firecracker-v1", PreparedImageRevision: "20202020-2020-4020-8020-202020202020",
		ConfiguredTemplateRevisionID: templateID, GuestVersion: "v0.9.0",
		Resources: protocol.ResourceRequest{VCPUs: 2, MemoryMiB: 2048, DiskGiB: 1},
		Command: protocol.WorkOrderCommand{
			Argv: []string{"/bin/sh", "-c", "printf 'nartctl-work-order\\n'"}, WorkingDirectory: workingDirectory,
			Environment: map[string]string{}, TimeoutSeconds: 30, MaxOutputBytes: 65536,
		},
	}
	return intent, protocol.DesiredState{
		Mode: "reconcile", AcceptedWorkOrders: []protocol.WorkOrder{workOrder}, Sandboxes: []protocol.Sandbox{sandbox},
		AgentRuns: []protocol.AgentRun{agentRun}, PlacementAttempts: []protocol.PlacementAttempt{attempt},
		ExecutionEpochs: []protocol.ExecutionEpoch{epoch}, WorkOrderLaunches: []protocol.WorkOrderLaunchIntent{intent},
	}
}

var _ runner.ImageDiskBackend = sparseWorkDisk{}
var _ runner.PlatformRuntime = (*acceptanceCheckingRuntime)(nil)
var _ BaseImageResolver = (*fixedImageResolver)(nil)
var _ workrecovery.GuestListenerFactory = (*workGuestListenerFactory)(nil)
var _ guest.SSHAgentRoundTripper = echoSSHAgent{}
