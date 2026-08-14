package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/nartc/nartctl/internal/baseimage"
	"github.com/nartc/nartctl/internal/host"
	"github.com/nartc/nartctl/internal/hostinventory"
	"github.com/nartc/nartctl/internal/hostreconcile"
	"github.com/nartc/nartctl/internal/hostsession"
	"github.com/nartc/nartctl/internal/networkhelper"
	"github.com/nartc/nartctl/internal/owneragent"
	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/runner"
	"github.com/nartc/nartctl/internal/runner/firecracker"
	"github.com/nartc/nartctl/internal/sandboxexercise"
	"github.com/nartc/nartctl/internal/sshagentrelay"
	"github.com/nartc/nartctl/internal/workexecution"
	"github.com/nartc/nartctl/internal/workrecovery"
)

var (
	version   = "dev"
	commit    = "unknown"
	buildTime = "unknown"
)

const (
	maxReadinessLogDetailBytes = 4 * 1024
	startupReadinessDeadline   = 30 * time.Second
	startupReadinessRetryDelay = time.Second
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(arguments []string) error {
	if len(arguments) == 0 {
		return errors.New("usage: nartctl-host <version|serve|status|doctor|inventory|owner-agent-bridge|network-helper|network-status>")
	}
	switch arguments[0] {
	case "version":
		return runVersion(arguments[1:])
	case "serve":
		return runServe(arguments[1:])
	case "status":
		return runStatus(arguments[1:])
	case "doctor":
		return runDoctor(arguments[1:])
	case "inventory":
		return runInventory(arguments[1:])
	case "owner-agent-bridge":
		return runOwnerAgentBridge(arguments[1:])
	case "network-helper":
		return runNetworkHelper(arguments[1:])
	case "network-status":
		return runNetworkStatus(arguments[1:])
	default:
		return fmt.Errorf("unknown nartctl-host command %q", arguments[0])
	}
}

func runNetworkHelper(arguments []string) error {
	flags := flag.NewFlagSet("network-helper", flag.ContinueOnError)
	socketPath := flags.String("socket", networkhelper.DefaultSocketPath, "network-helper Unix socket")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("network-helper accepts no positional arguments")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	backend := networkhelper.NewLinuxBackend()
	if err := backend.Initialize(ctx); err != nil {
		return fmt.Errorf("initialize native network backend: %w", err)
	}
	return (networkhelper.Server{
		SocketPath: *socketPath,
		Backend:    backend,
		Logger:     slog.Default(),
	}).Serve(ctx)
}

func runOwnerAgentBridge(arguments []string) error {
	flags := flag.NewFlagSet("owner-agent-bridge", flag.ContinueOnError)
	configPath := flags.String("config", "/etc/nartctl/host.yaml", "installed Host configuration")
	upstreamSocket := flags.String("upstream-socket", "", "owner-session SSH-agent socket")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("owner-agent-bridge accepts no positional arguments")
	}
	if *upstreamSocket == "" {
		return errors.New("owner-agent-bridge requires --upstream-socket")
	}
	config, err := host.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	if config.GitSSH.Mode != "agent" {
		return errors.New("owner-agent-bridge requires Host gitSsh agent mode")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return (owneragent.Server{
		UpstreamSocket: *upstreamSocket, SocketPath: config.GitSSH.AgentSocket,
		PublicKeyFingerprint: config.GitSSH.PublicKeyFingerprint, Logger: slog.Default(),
	}).Serve(ctx)
}

func runVersion(arguments []string) error {
	flags := flag.NewFlagSet("version", flag.ContinueOnError)
	jsonOutput := flags.Bool("json", false, "write stable JSON output")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("version accepts no positional arguments")
	}
	build := currentBuild()
	if *jsonOutput {
		return json.NewEncoder(os.Stdout).Encode(struct {
			SchemaVersion   int            `json:"schemaVersion"`
			Build           host.BuildInfo `json:"build"`
			ProtocolVersion int            `json:"protocolVersion"`
		}{SchemaVersion: 1, Build: build, ProtocolVersion: protocol.Version})
	}
	fmt.Printf("%s %s (%s) %s/%s protocol=%d\n", build.Name, build.Version, build.Commit, build.OS, build.Arch, protocol.Version)
	return nil
}

func runServe(arguments []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	configPath := flags.String("config", "/etc/nartctl/host.yaml", "installed Host configuration")
	socketPath := flags.String("socket", host.DefaultSocketPath, "local Host status socket")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("serve accepts no positional arguments")
	}
	config, err := host.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	inspectionCtx, inspectionCancel := context.WithTimeout(context.Background(), startupReadinessDeadline)
	inventory, inspectionAttempts := inspectStartupReadiness(
		inspectionCtx,
		startupReadinessRetryDelay,
		func(ctx context.Context) host.Inventory {
			return host.NewInspector().Inspect(ctx, config, currentBuild())
		},
	)
	inspectionCancel()
	if inspectionAttempts > 1 {
		slog.Info(
			"Host startup readiness stabilized",
			"ready",
			inventory.Ready,
			"attempts",
			inspectionAttempts,
		)
	}
	logStartupReadiness(slog.Default(), inventory)
	bootID, err := host.LoadBootID(host.DefaultBootIDPath)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	statusService := host.Service{
		Build:           currentBuild(),
		ProtocolVersion: protocol.Version,
		SocketPath:      *socketPath,
		Ready:           func() bool { return inventory.Ready },
	}
	ledger, err := host.NewCapacityLedger(config.Capacity)
	if err != nil {
		return fmt.Errorf("configure Host capacity ledger: %w", err)
	}
	installed, err := baseimage.LoadInstalledRelease(host.InstalledManifestPath, currentBuild())
	if err != nil {
		return err
	}
	if installed.ProtocolVersion != protocol.Version {
		return fmt.Errorf("installed release protocol is %d, running Host requires %d", installed.ProtocolVersion, protocol.Version)
	}
	baseImageService, err := baseimage.NewInstalledService(config, currentBuild(), installed, ledger)
	if err != nil {
		return err
	}
	runtimeStateDirectory := filepath.Join(config.Storage.DataDir, "runtime")
	nativeRuntime, err := firecracker.New(firecracker.Options{
		FirecrackerPath: config.Firecracker.BinaryPath,
		StateDir:        runtimeStateDirectory,
		BootID:          bootID,
		Network:         networkhelper.Client{},
	})
	if err != nil {
		return err
	}
	guestSessions := workrecovery.NewGuestSessionRegistry()
	exerciseService := sandboxexercise.Service{
		DataDirectory:   config.Storage.DataDir,
		KernelImagePath: filepath.Join(filepath.Dir(host.InstalledManifestPath), baseimage.InstalledKernelFileName),
		Installed: sandboxexercise.InstalledIdentity{
			Version: currentBuild().Version, Commit: currentBuild().Commit, ProtocolVersion: protocol.Version,
		},
		Capacity: ledger,
		Images: sandboxexercise.InstalledBaseImageResolver{
			DataDirectory: config.Storage.DataDir,
		},
		Disks: runner.FileImageDiskBackend{},
		Machine: sandboxexercise.FirecrackerMachine{
			Runtime: nativeRuntime, StateDirectory: runtimeStateDirectory,
		},
	}
	lifecycle, err := host.BeginLifecycle(config.Storage.DataDir, bootID)
	if err != nil {
		return fmt.Errorf("begin Host lifecycle: %w", err)
	}
	hello := host.NewHello(config, inventory, currentBuild(), bootID)
	acceptanceStore := workrecovery.FileAcceptanceStore{
		DataDirectory: config.Storage.DataDir, HostID: hello.HostID,
	}
	guestFactory := workrecovery.FirecrackerGuestListenerFactory{
		StateDirectory: runtimeStateDirectory,
	}
	workExecutionService := &workexecution.Service{
		HostID: hello.HostID, DataDirectory: config.Storage.DataDir,
		KernelImagePath: filepath.Join(filepath.Dir(host.InstalledManifestPath), baseimage.InstalledKernelFileName),
		Platform:        config.Platform,
		Installed: workexecution.InstalledIdentity{
			Version: currentBuild().Version, Commit: currentBuild().Commit, ProtocolVersion: protocol.Version,
		},
		Capacity: ledger, Images: workexecution.InstalledBaseImageResolver{DataDirectory: config.Storage.DataDir},
		Disks: runner.FileImageDiskBackend{}, Runtime: nativeRuntime, Guests: guestFactory,
		GuestSessions: guestSessions, Store: acceptanceStore,
	}
	if config.GitSSH.Mode == "agent" {
		workExecutionService.SSHAgent = sshagentrelay.Client{SocketPath: config.GitSSH.AgentSocket}
	}
	sessionRunner := hostsession.Runner{
		Client: hostsession.Client{
			Config: hostsession.Config{
				URL:                    config.Controller.SessionURL,
				PinnedControllerNodeID: config.Controller.TailscaleNodeID,
			},
			PeerIdentity: hostsession.NewLocalAPIResolver(hostsession.DefaultTailscaleSocketPath),
		},
		Hello:  hello,
		Logger: slog.Default(),
		Reconciler: hostreconcile.Reconciler{
			BaseImages: baseimage.Reconciler{
				HostID: hello.HostID, BootID: hello.BootID, RestartEvidence: lifecycle.Evidence, Platform: config.Platform,
				DataDirectory: config.Storage.DataDir, GuestCommit: installed.Commit,
				GuestProtocol: installed.ProtocolVersion, Builder: baseImageService,
			},
			SandboxExercises: exerciseService,
			SandboxInventory: hostinventory.Collector{
				DataDirectory: config.Storage.DataDir, RuntimeDirectory: runtimeStateDirectory,
				Platform: config.Platform, ProtocolVersion: protocol.Version, Runtime: nativeRuntime,
			},
			WorkRecovery: workrecovery.Service{
				HostID: hello.HostID, BootID: hello.BootID,
				Store: acceptanceStore,
				Envelopes: workrecovery.FileEnvelopeResolver{
					DataDirectory: config.Storage.DataDir, Platform: config.Platform,
					ProtocolVersion: protocol.Version,
				},
				Runtime:          nativeRuntime,
				Guests:           guestFactory,
				GuestSessions:    guestSessions,
				ReleaseWorkOrder: workExecutionService.ReleaseReservation,
				Logger:           slog.Default(),
			},
			WorkExecutions: workExecutionService,
		},
	}
	if err := runServices(ctx, cancel, statusService, sessionRunner); err != nil {
		return err
	}
	if err := lifecycle.MarkClean(); err != nil {
		return fmt.Errorf("mark Host lifecycle clean: %w", err)
	}
	return nil
}

func inspectStartupReadiness(
	ctx context.Context,
	retryDelay time.Duration,
	inspect func(context.Context) host.Inventory,
) (host.Inventory, int) {
	inventory := inspect(ctx)
	attempts := 1
	for !inventory.Ready && ctx.Err() == nil {
		timer := time.NewTimer(retryDelay)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return inventory, attempts
		case <-timer.C:
		}
		inventory = inspect(ctx)
		attempts++
	}
	return inventory, attempts
}

func logStartupReadiness(logger *slog.Logger, inventory host.Inventory) {
	logger.Info("Host startup readiness inspected", "ready", inventory.Ready)
	for _, check := range inventory.Doctor().Checks {
		logStartupReadinessCheck(logger, check)
	}
}

func logStartupReadinessCheck(logger *slog.Logger, check host.DoctorCheck) {
	level := slog.LevelInfo
	if check.Required && check.Readiness != host.ReadinessReady {
		level = slog.LevelWarn
	}
	logger.Log(
		context.Background(),
		level,
		"Host startup readiness check",
		"name",
		check.Name,
		"readiness",
		check.Readiness,
		"required",
		check.Required,
		"detail",
		boundedReadinessLogDetail(check.Detail),
	)
}

func boundedReadinessLogDetail(detail string) string {
	if len(detail) <= maxReadinessLogDetailBytes {
		return detail
	}
	const suffix = " [truncated]"
	prefixBytes := maxReadinessLogDetailBytes - len(suffix)
	for prefixBytes > 0 && !utf8.ValidString(detail[:prefixBytes]) {
		prefixBytes--
	}
	return detail[:prefixBytes] + suffix
}

type serviceResult struct {
	name string
	err  error
}

func runServices(
	ctx context.Context,
	cancel context.CancelFunc,
	statusService host.Service,
	sessionRunner hostsession.Runner,
) error {
	results := make(chan serviceResult, 2)
	go func() {
		results <- serviceResult{name: "Host status service", err: statusService.Serve(ctx)}
	}()
	go func() {
		results <- serviceResult{name: "Controller session", err: sessionRunner.Run(ctx)}
	}()
	first := <-results
	cancel()
	second := <-results
	if first.err != nil {
		return fmt.Errorf("%s stopped: %w", first.name, first.err)
	}
	if second.err != nil {
		return fmt.Errorf("%s stopped: %w", second.name, second.err)
	}
	return nil
}

func runStatus(arguments []string) error {
	flags := flag.NewFlagSet("status", flag.ContinueOnError)
	jsonOutput := flags.Bool("json", false, "write stable JSON output")
	socketPath := flags.String("socket", host.DefaultSocketPath, "local Host status socket")
	timeout := flags.Duration("timeout", 5*time.Second, "status handshake deadline")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("status accepts no positional arguments")
	}
	if *timeout <= 0 {
		return errors.New("status timeout must be positive")
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	status, err := host.QueryStatus(ctx, *socketPath)
	if err != nil {
		return err
	}
	if *jsonOutput {
		return json.NewEncoder(os.Stdout).Encode(status)
	}
	fmt.Printf("%s %s ready=%t pid=%d protocol=%d\n", status.Build.Name, status.Build.Version, status.Ready, status.PID, status.ProtocolVersion)
	return nil
}

func runNetworkStatus(arguments []string) error {
	flags := flag.NewFlagSet("network-status", flag.ContinueOnError)
	jsonOutput := flags.Bool("json", false, "write stable JSON output")
	socketPath := flags.String("socket", networkhelper.DefaultSocketPath, "network-helper Unix socket")
	timeout := flags.Duration("timeout", 5*time.Second, "network-helper probe deadline")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("network-status accepts no positional arguments")
	}
	if *timeout <= 0 {
		return errors.New("network-status timeout must be positive")
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	status := networkhelper.InspectStatus(ctx, networkhelper.Client{SocketPath: *socketPath, Timeout: *timeout})
	if *jsonOutput {
		if err := json.NewEncoder(os.Stdout).Encode(status); err != nil {
			return err
		}
	} else {
		fmt.Printf("network-helper %s %s\n", status.Readiness, status.Detail)
	}
	if status.Readiness != "ready" {
		return errors.New("network-helper is unavailable")
	}
	return nil
}

func runDoctor(arguments []string) error {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	jsonOutput := flags.Bool("json", false, "write stable JSON output")
	configPath := flags.String("config", "/etc/nartctl/host.yaml", "installed Host configuration")
	timeout := flags.Duration("timeout", 15*time.Second, "diagnostic deadline")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("doctor accepts no positional arguments")
	}
	if *timeout <= 0 {
		return errors.New("doctor timeout must be positive")
	}
	config, err := host.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	report := host.NewInspector().Inspect(ctx, config, currentBuild()).Doctor()
	if *jsonOutput {
		if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
			return err
		}
	} else {
		for _, check := range report.Checks {
			fmt.Printf("%s %s required=%t %s\n", check.Readiness, check.Name, check.Required, check.Detail)
		}
		fmt.Printf("healthy=%t\n", report.Healthy)
	}
	if !report.Healthy {
		return errors.New("Host doctor found unavailable checks")
	}
	return nil
}

func runInventory(arguments []string) error {
	flags := flag.NewFlagSet("inventory", flag.ContinueOnError)
	jsonOutput := flags.Bool("json", false, "write stable JSON output")
	configPath := flags.String("config", "/etc/nartctl/host.yaml", "installed Host configuration")
	timeout := flags.Duration("timeout", 15*time.Second, "inventory deadline")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("inventory accepts no positional arguments")
	}
	if *timeout <= 0 {
		return errors.New("inventory timeout must be positive")
	}
	config, err := host.LoadConfig(*configPath)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	inventory := host.NewInspector().Inspect(ctx, config, currentBuild())
	if *jsonOutput {
		return json.NewEncoder(os.Stdout).Encode(inventory)
	}
	fmt.Printf("%s %s ready=%t runner=%s platform=%s\n", inventory.Name, inventory.OS+"/"+inventory.Arch, inventory.Ready, inventory.Runner, inventory.Platform)
	fmt.Printf("capacity logical_cpus=%d memory_bytes=%d max_vms=%d max_allocated_vcpus=%d max_allocated_memory_mib=%d\n",
		inventory.Capacity.LogicalCPUs,
		inventory.Capacity.TotalMemoryBytes,
		inventory.Capacity.Limits.MaxVMs,
		inventory.Capacity.Limits.MaxAllocatedVCPUs,
		inventory.Capacity.Limits.MaxAllocatedMemoryMiB,
	)
	fmt.Printf("storage free_bytes=%d total_bytes=%d pressure=%s\n", inventory.Storage.FreeBytes, inventory.Storage.TotalBytes, inventory.Storage.Pressure)
	fmt.Printf("kvm=%s firecracker=%s jailer=%s docker=%s image_builder=%s\n", inventory.Dependencies.KVM.Readiness, inventory.Dependencies.Firecracker.Readiness, inventory.Dependencies.Jailer.Readiness, inventory.Dependencies.Docker.Readiness, inventory.Dependencies.ImageBuilder.Readiness)
	fmt.Printf("git_ssh=%s name=%s fingerprint=%s\n", inventory.GitSSHIdentity.Readiness, inventory.GitSSHIdentity.DisplayName, inventory.GitSSHIdentity.PublicKeyFingerprint)
	return nil
}

func currentBuild() host.BuildInfo {
	return host.BuildInfo{
		Name:      "nartctl-host",
		Version:   version,
		Commit:    commit,
		BuildTime: buildTime,
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
	}
}
