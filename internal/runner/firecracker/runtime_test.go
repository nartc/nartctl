package firecracker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nartc/nartctl/internal/runner"
)

const (
	firstHostBootID  = "11111111-1111-4111-8111-111111111111"
	secondHostBootID = "22222222-2222-4222-8222-222222222222"
)

type fakeProcessManager struct {
	starts     []ProcessStart
	identities []runner.ProcessIdentity
	statuses   map[int]ProcessStatus
	inspects   []runner.ProcessIdentity
	stops      []runner.ProcessIdentity
}

func (manager *fakeProcessManager) Start(_ context.Context, input ProcessStart) (runner.ProcessIdentity, error) {
	manager.starts = append(manager.starts, input)
	identity := runner.ProcessIdentity{
		PID:            1000 + len(manager.starts),
		StartTimeTicks: uint64(2000 + len(manager.starts)),
		ExecutablePath: input.Executable,
	}
	manager.identities = append(manager.identities, identity)
	manager.statuses[identity.PID] = ProcessAlive
	return identity, nil
}

func (manager *fakeProcessManager) Inspect(_ context.Context, identity runner.ProcessIdentity) (ProcessStatus, error) {
	manager.inspects = append(manager.inspects, identity)
	status, ok := manager.statuses[identity.PID]
	if !ok {
		return ProcessAbsent, nil
	}
	return status, nil
}

func (manager *fakeProcessManager) Stop(_ context.Context, identity runner.ProcessIdentity) error {
	manager.stops = append(manager.stops, identity)
	if manager.statuses[identity.PID] == ProcessAlive {
		manager.statuses[identity.PID] = ProcessAbsent
	}
	return nil
}

type fakeAPIClient struct {
	configurations []BootConfiguration
	err            error
}

type fakeNetworkManager struct {
	setups       []NetworkConfig
	cleanups     []NetworkConfig
	setupError   error
	cleanupError error
}

func (manager *fakeNetworkManager) Setup(_ context.Context, _ string, network NetworkConfig) error {
	manager.setups = append(manager.setups, network)
	return manager.setupError
}

func (manager *fakeNetworkManager) Cleanup(_ context.Context, _ string, network NetworkConfig) error {
	manager.cleanups = append(manager.cleanups, network)
	return manager.cleanupError
}

func (client *fakeAPIClient) ConfigureAndStart(_ context.Context, config BootConfiguration) error {
	client.configurations = append(client.configurations, config)
	return client.err
}

type immediateSocketWaiter struct{}

func (immediateSocketWaiter) Wait(context.Context, string) error { return nil }

type runtimeFixture struct {
	runtime   *Runtime
	processes *fakeProcessManager
	api       *fakeAPIClient
	spec      runner.SandboxSpec
}

func newRuntimeFixture(t *testing.T) runtimeFixture {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "nrt-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	kernelPath := filepath.Join(root, "vmlinux")
	diskPath := filepath.Join(root, "disk.raw")
	for _, path := range []string{kernelPath, diskPath} {
		if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	processes := &fakeProcessManager{statuses: make(map[int]ProcessStatus)}
	api := &fakeAPIClient{}
	runtime, err := New(Options{
		FirecrackerPath: "/usr/local/bin/firecracker",
		StateDir:        filepath.Join(root, "runtime"),
		BootID:          firstHostBootID,
		Processes:       processes,
		API:             api,
		Sockets:         immediateSocketWaiter{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return runtimeFixture{
		runtime:   runtime,
		processes: processes,
		api:       api,
		spec: runner.SandboxSpec{
			ID:              "33333333-3333-4333-8333-333333333333",
			KernelImagePath: kernelPath,
			DiskPath:        diskPath,
			BootArgs:        "console=ttyS0 reboot=k init=/sbin/nartctl-guest",
			VCPUCount:       2,
			MemoryMiB:       512,
			GuestCID:        3,
			GuestPort:       1024,
		},
	}
}

func TestRuntimeCreatePersistsIdentityAndConfiguresFirecracker(t *testing.T) {
	t.Parallel()

	fixture := newRuntimeFixture(t)
	created, err := fixture.runtime.Create(context.Background(), fixture.spec)
	if err != nil {
		t.Fatal(err)
	}
	if created.State != runner.RuntimeRunning || created.Reason != "created" || created.Process == nil {
		t.Fatalf("created observation = %#v", created)
	}
	if len(fixture.processes.starts) != 1 || len(fixture.api.configurations) != 1 {
		t.Fatalf("starts = %d, configurations = %d", len(fixture.processes.starts), len(fixture.api.configurations))
	}
	configuration := fixture.api.configurations[0]
	if configuration.DiskPath != fixture.spec.DiskPath || configuration.KernelPath != fixture.spec.KernelImagePath {
		t.Fatalf("configuration = %#v", configuration)
	}
	observed, err := fixture.runtime.Observe(context.Background(), fixture.spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if observed.State != runner.RuntimeRunning || observed.Reason != "process-identity-matched" {
		t.Fatalf("observed = %#v", observed)
	}
	state, err := fixture.runtime.readState(fixture.spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if state.SchemaVersion != 2 || state.BootID != firstHostBootID {
		t.Fatalf("persisted runtime state = %#v", state)
	}
}

func TestRuntimeOwnsNetworkAcrossCreateAndDestroy(t *testing.T) {
	t.Parallel()

	fixture := newRuntimeFixture(t)
	networkManager := &fakeNetworkManager{}
	connected, err := New(Options{
		FirecrackerPath: fixture.runtime.firecrackerPath,
		StateDir:        fixture.runtime.stateDir,
		BootID:          firstHostBootID,
		Processes:       fixture.processes,
		API:             fixture.api,
		Sockets:         immediateSocketWaiter{},
		Network:         networkManager,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connected.Create(context.Background(), fixture.spec); err != nil {
		t.Fatal(err)
	}
	if len(networkManager.setups) != 1 || len(networkManager.cleanups) != 0 {
		t.Fatalf("network lifecycle after create: setup=%#v cleanup=%#v", networkManager.setups, networkManager.cleanups)
	}
	configuration := fixture.api.configurations[0]
	if configuration.Network == nil || *configuration.Network != networkManager.setups[0] {
		t.Fatalf("Firecracker configuration network = %#v, setup = %#v", configuration.Network, networkManager.setups)
	}
	if !strings.Contains(configuration.BootArgs, "ip="+configuration.Network.GuestAddress.String()+"::"+configuration.Network.HostAddress.String()) {
		t.Fatalf("Firecracker boot arguments omit network identity: %q", configuration.BootArgs)
	}
	if err := connected.Destroy(context.Background(), fixture.spec.ID); err != nil {
		t.Fatal(err)
	}
	if len(networkManager.cleanups) != 1 || networkManager.cleanups[0] != networkManager.setups[0] {
		t.Fatalf("network cleanup = %#v, setup = %#v", networkManager.cleanups, networkManager.setups)
	}
}

func TestRuntimeReappliesStableNetworkIdentityOnColdBoot(t *testing.T) {
	t.Parallel()

	fixture := newRuntimeFixture(t)
	networkManager := &fakeNetworkManager{}
	connected, err := New(Options{
		FirecrackerPath: fixture.runtime.firecrackerPath,
		StateDir:        fixture.runtime.stateDir,
		BootID:          firstHostBootID,
		Processes:       fixture.processes,
		API:             fixture.api,
		Sockets:         immediateSocketWaiter{},
		Network:         networkManager,
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := connected.Create(context.Background(), fixture.spec)
	if err != nil {
		t.Fatal(err)
	}
	fixture.processes.statuses[created.Process.PID] = ProcessAbsent
	if _, err := connected.ColdBoot(context.Background(), fixture.spec); err != nil {
		t.Fatal(err)
	}
	if len(networkManager.setups) != 2 || networkManager.setups[0] != networkManager.setups[1] {
		t.Fatalf("cold-boot network setups = %#v", networkManager.setups)
	}
	if len(networkManager.cleanups) != 0 {
		t.Fatalf("cold boot unexpectedly removed retained network: %#v", networkManager.cleanups)
	}
}

func TestRuntimeCleansNetworkAfterConfigurationFailure(t *testing.T) {
	t.Parallel()

	fixture := newRuntimeFixture(t)
	fixture.api.err = errors.New("rejected configuration")
	networkManager := &fakeNetworkManager{}
	connected, err := New(Options{
		FirecrackerPath: fixture.runtime.firecrackerPath,
		StateDir:        fixture.runtime.stateDir,
		BootID:          firstHostBootID,
		Processes:       fixture.processes,
		API:             fixture.api,
		Sockets:         immediateSocketWaiter{},
		Network:         networkManager,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connected.Create(context.Background(), fixture.spec); err == nil {
		t.Fatal("Firecracker configuration failure was accepted")
	}
	if len(networkManager.setups) != 1 || len(networkManager.cleanups) != 1 || networkManager.cleanups[0] != networkManager.setups[0] {
		t.Fatalf("network failure cleanup: setup=%#v cleanup=%#v", networkManager.setups, networkManager.cleanups)
	}
}

func TestRuntimeAttemptsCleanupAfterPartialNetworkSetup(t *testing.T) {
	t.Parallel()

	fixture := newRuntimeFixture(t)
	networkManager := &fakeNetworkManager{setupError: errors.New("partial setup")}
	connected, err := New(Options{
		FirecrackerPath: fixture.runtime.firecrackerPath,
		StateDir:        fixture.runtime.stateDir,
		BootID:          firstHostBootID,
		Processes:       fixture.processes,
		API:             fixture.api,
		Sockets:         immediateSocketWaiter{},
		Network:         networkManager,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := connected.Create(context.Background(), fixture.spec); err == nil {
		t.Fatal("network setup failure was accepted")
	}
	if len(networkManager.cleanups) != 1 || len(fixture.processes.starts) != 0 {
		t.Fatalf("partial setup cleanup=%#v process starts=%#v", networkManager.cleanups, fixture.processes.starts)
	}
}

func TestRuntimeUsesHostBootIdentityToFenceStaleProcessState(t *testing.T) {
	t.Parallel()

	fixture := newRuntimeFixture(t)
	created, err := fixture.runtime.Create(context.Background(), fixture.spec)
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := New(Options{
		FirecrackerPath: fixture.runtime.firecrackerPath,
		StateDir:        fixture.runtime.stateDir,
		BootID:          secondHostBootID,
		Processes:       fixture.processes,
		API:             fixture.api,
		Sockets:         immediateSocketWaiter{},
	})
	if err != nil {
		t.Fatal(err)
	}

	observed, err := restarted.Observe(context.Background(), fixture.spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if observed.State != runner.RuntimeStopped || observed.Reason != "process-identity-mismatch" ||
		observed.Process == nil || observed.Process.PID != created.Process.PID {
		t.Fatalf("cross-boot observation = %#v", observed)
	}
	if len(fixture.processes.inspects) != 0 {
		t.Fatalf("cross-boot observation inspected stale process identity: %#v", fixture.processes.inspects)
	}

	coldBooted, err := restarted.ColdBoot(context.Background(), fixture.spec)
	if err != nil {
		t.Fatal(err)
	}
	if coldBooted.Process == nil || coldBooted.Process.PID == created.Process.PID {
		t.Fatalf("cross-boot cold boot = %#v", coldBooted)
	}
	if len(fixture.processes.inspects) != 0 {
		t.Fatalf("cross-boot cold boot inspected stale process identity: %#v", fixture.processes.inspects)
	}
	state, err := restarted.readState(fixture.spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if state.BootID != secondHostBootID {
		t.Fatalf("cold-booted runtime retained Host boot ID %s", state.BootID)
	}
}

func TestRuntimeAdoptsAMatchingProcessAfterASameBootServiceRestart(t *testing.T) {
	t.Parallel()

	fixture := newRuntimeFixture(t)
	created, err := fixture.runtime.Create(context.Background(), fixture.spec)
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := New(Options{
		FirecrackerPath: fixture.runtime.firecrackerPath,
		StateDir:        fixture.runtime.stateDir,
		BootID:          firstHostBootID,
		Processes:       fixture.processes,
		API:             fixture.api,
		Sockets:         immediateSocketWaiter{},
	})
	if err != nil {
		t.Fatal(err)
	}

	observed, err := restarted.Observe(context.Background(), fixture.spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if observed.State != runner.RuntimeRunning || observed.Reason != "process-identity-matched" ||
		observed.Process == nil || observed.Process.PID != created.Process.PID {
		t.Fatalf("same-boot observation = %#v", observed)
	}
	if len(fixture.processes.inspects) != 1 || fixture.processes.inspects[0] != *created.Process {
		t.Fatalf("same-boot adoption inspected %#v", fixture.processes.inspects)
	}
}

func TestRuntimeDoesNotSignalAProcessRecordedByAnEarlierHostBoot(t *testing.T) {
	t.Parallel()

	fixture := newRuntimeFixture(t)
	if _, err := fixture.runtime.Create(context.Background(), fixture.spec); err != nil {
		t.Fatal(err)
	}
	restarted, err := New(Options{
		FirecrackerPath: fixture.runtime.firecrackerPath,
		StateDir:        fixture.runtime.stateDir,
		BootID:          secondHostBootID,
		Processes:       fixture.processes,
		API:             fixture.api,
		Sockets:         immediateSocketWaiter{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := restarted.Destroy(context.Background(), fixture.spec.ID); err != nil {
		t.Fatal(err)
	}
	if len(fixture.processes.inspects) != 0 || len(fixture.processes.stops) != 0 {
		t.Fatalf("cross-boot destroy touched stale process identity: inspects=%#v stops=%#v", fixture.processes.inspects, fixture.processes.stops)
	}
	if _, err := os.Stat(restarted.paths(fixture.spec.ID).dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cross-boot destroy retained runtime state: %v", err)
	}
}

func TestRuntimeRejectsStateWithoutTheHostBootFence(t *testing.T) {
	t.Parallel()

	fixture := newRuntimeFixture(t)
	paths := fixture.runtime.paths(fixture.spec.ID)
	if err := os.MkdirAll(paths.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	legacy := persistedState{
		SchemaVersion: 1,
		Spec:          fixture.spec,
		Process: runner.ProcessIdentity{
			PID: 1001, StartTimeTicks: 2001, ExecutablePath: fixture.runtime.firecrackerPath,
		},
		Phase: "running",
	}
	if err := fixture.runtime.writeState(paths.state, legacy); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.runtime.Observe(context.Background(), fixture.spec.ID); err == nil {
		t.Fatal("runtime state without a Host boot fence was accepted")
	}
	if _, err := os.Stat(paths.state); err != nil {
		t.Fatalf("invalid runtime evidence was changed: %v", err)
	}
}

func TestRuntimeColdBootsTheSameWritableDiskAfterProcessLoss(t *testing.T) {
	t.Parallel()

	fixture := newRuntimeFixture(t)
	created, err := fixture.runtime.Create(context.Background(), fixture.spec)
	if err != nil {
		t.Fatal(err)
	}
	fixture.processes.statuses[created.Process.PID] = ProcessAbsent

	coldBooted, err := fixture.runtime.ColdBoot(context.Background(), fixture.spec)
	if err != nil {
		t.Fatal(err)
	}
	if coldBooted.Reason != "cold-booted" || coldBooted.Process == nil || coldBooted.Process.PID == created.Process.PID {
		t.Fatalf("cold boot observation = %#v", coldBooted)
	}
	if len(fixture.api.configurations) != 2 {
		t.Fatalf("configuration count = %d, want 2", len(fixture.api.configurations))
	}
	if fixture.api.configurations[0].DiskPath != fixture.api.configurations[1].DiskPath {
		t.Fatal("cold boot did not reuse the retained writable disk")
	}
}

func TestRuntimeColdBootPreservesPreboundGuestListener(t *testing.T) {
	t.Parallel()

	fixture := newRuntimeFixture(t)
	paths := fixture.runtime.paths(fixture.spec.ID)
	if err := os.MkdirAll(paths.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	listenerPath := paths.vsock + "_10789"
	if err := os.WriteFile(listenerPath, []byte("listener fixture"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.runtime.ColdBoot(context.Background(), fixture.spec); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(listenerPath); err != nil {
		t.Fatalf("cold boot removed the pre-bound Guest listener: %v", err)
	}
}

func TestRuntimeReportsPIDReuseAndDoesNotTreatItAsRunning(t *testing.T) {
	t.Parallel()

	fixture := newRuntimeFixture(t)
	created, err := fixture.runtime.Create(context.Background(), fixture.spec)
	if err != nil {
		t.Fatal(err)
	}
	fixture.processes.statuses[created.Process.PID] = ProcessIdentityMismatch

	observed, err := fixture.runtime.Observe(context.Background(), fixture.spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if observed.State != runner.RuntimeStopped || observed.Reason != "process-identity-mismatch" {
		t.Fatalf("observation = %#v", observed)
	}
	if err := fixture.runtime.Destroy(context.Background(), fixture.spec.ID); err != nil {
		t.Fatal(err)
	}
	if len(fixture.processes.stops) != 1 || fixture.processes.stops[0] != *created.Process {
		t.Fatalf("stop identities = %#v", fixture.processes.stops)
	}
}

func TestRuntimeConfigurationFailureStopsVMMAndRetainsDisk(t *testing.T) {
	t.Parallel()

	fixture := newRuntimeFixture(t)
	fixture.api.err = errors.New("rejected configuration")
	if _, err := fixture.runtime.Create(context.Background(), fixture.spec); err == nil {
		t.Fatal("Firecracker API failure was accepted")
	}
	if len(fixture.processes.stops) != 1 {
		t.Fatalf("stop count = %d, want 1", len(fixture.processes.stops))
	}
	if _, err := os.Stat(fixture.spec.DiskPath); err != nil {
		t.Fatalf("configuration failure removed writable disk: %v", err)
	}
	observed, err := fixture.runtime.Observe(context.Background(), fixture.spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if observed.State != runner.RuntimeAbsent {
		t.Fatalf("observation = %#v, want absent", observed)
	}
}

func TestRuntimeDestroyIsIdempotentAndLeavesWritableDisk(t *testing.T) {
	t.Parallel()

	fixture := newRuntimeFixture(t)
	if _, err := fixture.runtime.Create(context.Background(), fixture.spec); err != nil {
		t.Fatal(err)
	}
	if err := fixture.runtime.Destroy(context.Background(), fixture.spec.ID); err != nil {
		t.Fatal(err)
	}
	if err := fixture.runtime.Destroy(context.Background(), fixture.spec.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(fixture.spec.DiskPath); err != nil {
		t.Fatalf("runtime destroy removed lifecycle-owned disk: %v", err)
	}
}

func TestDefaultBootArgsCarriesGuestHandshakeIdentityAndVsockTarget(t *testing.T) {
	t.Parallel()

	bootArgs, err := DefaultBootArgs(GuestBootParameters{
		SandboxID:                    "33333333-3333-4333-8333-333333333333",
		PreparedImageRevision:        "simple-linux-amd64-v1",
		ConfiguredTemplateRevisionID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		GuestPort:                    1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"init=/sbin/nartctl-guest",
		"nartctl.sandbox_id=33333333-3333-4333-8333-333333333333",
		"nartctl.prepared_image_revision=simple-linux-amd64-v1",
		"nartctl.configured_template_revision_id=aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
		"nartctl.guest_dial=vsock:2:1024",
	} {
		if !strings.Contains(bootArgs, want) {
			t.Fatalf("boot args %q do not contain %q", bootArgs, want)
		}
	}
}
