// Package firecracker implements the Linux AMD64 Firecracker PlatformRuntime.
package firecracker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/runner"
)

const maxStateBytes = 1024 * 1024

type ProcessStatus string

const (
	ProcessAlive            ProcessStatus = "alive"
	ProcessAbsent           ProcessStatus = "absent"
	ProcessIdentityMismatch ProcessStatus = "identity-mismatch"
)

type ProcessStart struct {
	SandboxID     string
	Executable    string
	APISocketPath string
	ConsolePath   string
}

type ProcessManager interface {
	Start(context.Context, ProcessStart) (runner.ProcessIdentity, error)
	Inspect(context.Context, runner.ProcessIdentity) (ProcessStatus, error)
	Stop(context.Context, runner.ProcessIdentity) error
}

type BootConfiguration struct {
	APISocketPath string
	KernelPath    string
	DiskPath      string
	VsockPath     string
	BootArgs      string
	VCPUCount     int
	MemoryMiB     int
	GuestCID      uint32
	Network       *NetworkConfig
}

type APIClient interface {
	ConfigureAndStart(context.Context, BootConfiguration) error
}

type SocketWaiter interface {
	Wait(context.Context, string) error
}

type Options struct {
	FirecrackerPath string
	StateDir        string
	BootID          protocol.RandomID
	Processes       ProcessManager
	API             APIClient
	Sockets         SocketWaiter
	Network         NetworkManager
}

type Runtime struct {
	firecrackerPath string
	stateDir        string
	bootID          protocol.RandomID
	processes       ProcessManager
	api             APIClient
	sockets         SocketWaiter
	network         NetworkManager
}

type persistedState struct {
	SchemaVersion int                    `json:"schemaVersion"`
	BootID        protocol.RandomID      `json:"bootId"`
	Spec          runner.SandboxSpec     `json:"spec"`
	Process       runner.ProcessIdentity `json:"process"`
	Phase         string                 `json:"phase"`
}

type sandboxPaths struct {
	dir       string
	state     string
	apiSocket string
	vsock     string
	console   string
}

type GuestBootParameters struct {
	SandboxID                    string
	PreparedImageRevision        string
	ConfiguredTemplateRevisionID string
	GuestPort                    uint32
}

func DefaultBootArgs(parameters GuestBootParameters) (string, error) {
	for label, value := range map[string]string{
		"Sandbox ID":                   parameters.SandboxID,
		"configured Template revision": parameters.ConfiguredTemplateRevisionID,
	} {
		encoded, err := json.Marshal(value)
		if err != nil {
			return "", err
		}
		var id protocol.RandomID
		if err := json.Unmarshal(encoded, &id); err != nil {
			return "", fmt.Errorf("invalid %s: %w", label, err)
		}
	}
	if parameters.PreparedImageRevision == "" || strings.ContainsAny(parameters.PreparedImageRevision, " \t\r\n\x00") {
		return "", errors.New("prepared image revision must be a nonempty kernel argument value")
	}
	if parameters.GuestPort == 0 {
		return "", errors.New("Guest port must be positive")
	}
	return strings.Join([]string{
		"console=ttyS0",
		"reboot=k",
		"panic=1",
		"pci=off",
		"nomodules",
		"root=/dev/vda",
		"rootfstype=ext4",
		"rw",
		"init=/sbin/nartctl-guest",
		"nartctl.sandbox_id=" + parameters.SandboxID,
		"nartctl.prepared_image_revision=" + parameters.PreparedImageRevision,
		"nartctl.configured_template_revision_id=" + parameters.ConfiguredTemplateRevisionID,
		fmt.Sprintf("nartctl.guest_dial=vsock:2:%d", parameters.GuestPort),
	}, " "), nil
}

func New(options Options) (*Runtime, error) {
	if !filepath.IsAbs(options.FirecrackerPath) {
		return nil, errors.New("Firecracker executable path must be absolute")
	}
	if !filepath.IsAbs(options.StateDir) {
		return nil, errors.New("Firecracker state directory must be absolute")
	}
	if err := validateRandomID("Host boot ID", options.BootID); err != nil {
		return nil, err
	}
	longestSocket := filepath.Join(options.StateDir, "sandboxes", strings.Repeat("x", 36), "guest.vsock_4294967295")
	if len([]byte(longestSocket)) > 107 {
		return nil, fmt.Errorf("Firecracker state directory makes Guest socket paths exceed 107 bytes: %s", options.StateDir)
	}
	if options.Processes == nil {
		options.Processes = NewOSProcessManager()
	}
	if options.API == nil {
		options.API = UnixAPIClient{}
	}
	if options.Sockets == nil {
		options.Sockets = PollSocketWaiter{}
	}
	return &Runtime{
		firecrackerPath: filepath.Clean(options.FirecrackerPath),
		stateDir:        filepath.Clean(options.StateDir),
		bootID:          options.BootID,
		processes:       options.Processes,
		api:             options.API,
		sockets:         options.Sockets,
		network:         options.Network,
	}, nil
}

func (runtime *Runtime) Create(ctx context.Context, spec runner.SandboxSpec) (runner.Observation, error) {
	if err := validateSpec(spec); err != nil {
		return runner.Observation{}, err
	}
	paths := runtime.paths(spec.ID)
	if _, err := os.Lstat(paths.state); err == nil {
		return runner.Observation{}, fmt.Errorf("Firecracker state already exists for %s", spec.ID)
	} else if !errors.Is(err, os.ErrNotExist) {
		return runner.Observation{}, fmt.Errorf("inspect Firecracker state: %w", err)
	}
	return runtime.start(ctx, spec, "created")
}

func (runtime *Runtime) Observe(ctx context.Context, sandboxID string) (runner.Observation, error) {
	if err := validateSandboxID(sandboxID); err != nil {
		return runner.Observation{}, err
	}
	state, err := runtime.readState(sandboxID)
	if errors.Is(err, os.ErrNotExist) {
		return runner.Observation{SandboxID: sandboxID, State: runner.RuntimeAbsent, Reason: "runtime-state-absent"}, nil
	}
	if err != nil {
		return runner.Observation{}, err
	}
	if state.BootID != runtime.bootID {
		process := state.Process
		return runner.Observation{
			SandboxID: sandboxID,
			State:     runner.RuntimeStopped,
			Process:   &process,
			Reason:    "process-identity-mismatch",
		}, nil
	}
	status, err := runtime.processes.Inspect(ctx, state.Process)
	if err != nil {
		return runner.Observation{}, fmt.Errorf("inspect Firecracker process: %w", err)
	}
	process := state.Process
	switch status {
	case ProcessAlive:
		return runner.Observation{SandboxID: sandboxID, State: runner.RuntimeRunning, Process: &process, Reason: "process-identity-matched"}, nil
	case ProcessAbsent:
		return runner.Observation{SandboxID: sandboxID, State: runner.RuntimeStopped, Process: &process, Reason: "process-absent"}, nil
	case ProcessIdentityMismatch:
		return runner.Observation{SandboxID: sandboxID, State: runner.RuntimeStopped, Process: &process, Reason: "process-identity-mismatch"}, nil
	default:
		return runner.Observation{}, fmt.Errorf("unsupported Firecracker process status %q", status)
	}
}

func (runtime *Runtime) ColdBoot(ctx context.Context, spec runner.SandboxSpec) (runner.Observation, error) {
	if err := validateSpec(spec); err != nil {
		return runner.Observation{}, err
	}
	state, err := runtime.readState(spec.ID)
	if err == nil {
		if state.BootID == runtime.bootID {
			status, inspectErr := runtime.processes.Inspect(ctx, state.Process)
			if inspectErr != nil {
				return runner.Observation{}, fmt.Errorf("inspect prior Firecracker process: %w", inspectErr)
			}
			if status == ProcessAlive {
				return runner.Observation{}, fmt.Errorf("cannot cold boot running Sandbox %s", spec.ID)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return runner.Observation{}, err
	}
	paths := runtime.paths(spec.ID)
	for _, path := range []string{paths.state, paths.apiSocket, paths.vsock, paths.console} {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return runner.Observation{}, fmt.Errorf("remove stopped Firecracker state %s: %w", path, err)
		}
	}
	return runtime.start(ctx, spec, "cold-booted")
}

func (runtime *Runtime) Destroy(ctx context.Context, sandboxID string) error {
	if err := validateSandboxID(sandboxID); err != nil {
		return err
	}
	state, err := runtime.readState(sandboxID)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil {
		if state.BootID == runtime.bootID {
			if stopErr := runtime.processes.Stop(ctx, state.Process); stopErr != nil {
				return fmt.Errorf("stop Firecracker process: %w", stopErr)
			}
		}
	}
	if runtime.network != nil {
		network, networkErr := NetworkForSandbox(sandboxID)
		if networkErr != nil {
			return networkErr
		}
		if cleanupErr := runtime.network.Cleanup(ctx, sandboxID, network); cleanupErr != nil {
			return fmt.Errorf("cleanup Firecracker network: %w", cleanupErr)
		}
	}
	paths := runtime.paths(sandboxID)
	if removeErr := os.RemoveAll(paths.dir); removeErr != nil {
		return fmt.Errorf("remove Firecracker runtime state: %w", removeErr)
	}
	if err := syncDirectory(filepath.Dir(paths.dir)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (runtime *Runtime) start(ctx context.Context, spec runner.SandboxSpec, reason string) (observation runner.Observation, returnErr error) {
	if err := ctx.Err(); err != nil {
		return runner.Observation{}, err
	}
	paths := runtime.paths(spec.ID)
	if err := os.MkdirAll(paths.dir, 0o700); err != nil {
		return runner.Observation{}, fmt.Errorf("create Firecracker Sandbox state: %w", err)
	}
	if err := os.Remove(paths.apiSocket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return runner.Observation{}, fmt.Errorf("remove stale Firecracker API socket: %w", err)
	}
	if err := os.Remove(paths.vsock); err != nil && !errors.Is(err, os.ErrNotExist) {
		return runner.Observation{}, fmt.Errorf("remove stale Firecracker vsock path: %w", err)
	}

	var network *NetworkConfig
	bootArgs := spec.BootArgs
	if runtime.network != nil {
		derived, err := NetworkForSandbox(spec.ID)
		if err != nil {
			return runner.Observation{}, err
		}
		if err := runtime.network.Setup(ctx, spec.ID, derived); err != nil {
			return runner.Observation{}, fmt.Errorf(
				"setup Firecracker network: %w",
				errors.Join(err, runtime.network.Cleanup(context.WithoutCancel(ctx), spec.ID, derived)),
			)
		}
		network = &derived
		networkArgs, err := networkBootArgs(derived)
		if err != nil {
			return runner.Observation{}, errors.Join(err, runtime.network.Cleanup(context.WithoutCancel(ctx), spec.ID, derived))
		}
		bootArgs += " " + networkArgs
	}
	networkReady := network != nil
	defer func() {
		if returnErr == nil || !networkReady {
			return
		}
		returnErr = errors.Join(returnErr, runtime.network.Cleanup(context.WithoutCancel(ctx), spec.ID, *network))
	}()

	identity, err := runtime.processes.Start(ctx, ProcessStart{
		SandboxID:     spec.ID,
		Executable:    runtime.firecrackerPath,
		APISocketPath: paths.apiSocket,
		ConsolePath:   paths.console,
	})
	if err != nil {
		_ = os.RemoveAll(paths.dir)
		return runner.Observation{}, fmt.Errorf("start Firecracker process: %w", err)
	}
	started := true
	defer func() {
		if returnErr == nil || !started {
			return
		}
		returnErr = errors.Join(returnErr, runtime.processes.Stop(context.WithoutCancel(ctx), identity))
		returnErr = errors.Join(returnErr, os.RemoveAll(paths.dir))
	}()

	state := persistedState{
		SchemaVersion: 2,
		BootID:        runtime.bootID,
		Spec:          spec,
		Process:       identity,
		Phase:         "starting",
	}
	if err := runtime.writeState(paths.state, state); err != nil {
		return runner.Observation{}, err
	}
	if err := runtime.sockets.Wait(ctx, paths.apiSocket); err != nil {
		return runner.Observation{}, fmt.Errorf("wait for Firecracker API socket: %w", err)
	}
	if err := runtime.api.ConfigureAndStart(ctx, BootConfiguration{
		APISocketPath: paths.apiSocket,
		KernelPath:    spec.KernelImagePath,
		DiskPath:      spec.DiskPath,
		VsockPath:     paths.vsock,
		BootArgs:      bootArgs,
		VCPUCount:     spec.VCPUCount,
		MemoryMiB:     spec.MemoryMiB,
		GuestCID:      spec.GuestCID,
		Network:       network,
	}); err != nil {
		return runner.Observation{}, fmt.Errorf("configure Firecracker VM: %w", err)
	}
	state.Phase = "running"
	if err := runtime.writeState(paths.state, state); err != nil {
		return runner.Observation{}, err
	}
	started = false
	networkReady = false
	process := identity
	return runner.Observation{SandboxID: spec.ID, State: runner.RuntimeRunning, Process: &process, Reason: reason}, nil
}

func validateSpec(spec runner.SandboxSpec) error {
	if err := validateSandboxID(spec.ID); err != nil {
		return err
	}
	if !filepath.IsAbs(spec.KernelImagePath) || !filepath.IsAbs(spec.DiskPath) {
		return errors.New("Firecracker kernel and disk paths must be absolute")
	}
	for label, path := range map[string]string{"kernel image": spec.KernelImagePath, "Sandbox disk": spec.DiskPath} {
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("inspect %s: %w", label, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", label)
		}
	}
	if spec.BootArgs == "" {
		return errors.New("Firecracker boot arguments must not be empty")
	}
	if spec.VCPUCount <= 0 || spec.MemoryMiB <= 0 {
		return errors.New("Firecracker vCPU and memory values must be positive")
	}
	if spec.GuestCID < 3 || spec.GuestPort == 0 {
		return errors.New("Firecracker Guest CID must be at least 3 and Guest port must be positive")
	}
	return nil
}

func validateSandboxID(sandboxID string) error {
	return validateRandomID("Firecracker Sandbox ID", protocol.RandomID(sandboxID))
}

func validateRandomID(label string, value protocol.RandomID) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var id protocol.RandomID
	if err := json.Unmarshal(encoded, &id); err != nil {
		return fmt.Errorf("invalid %s: %w", label, err)
	}
	return nil
}

func (runtime *Runtime) paths(sandboxID string) sandboxPaths {
	dir := filepath.Join(runtime.stateDir, "sandboxes", sandboxID)
	return sandboxPaths{
		dir:       dir,
		state:     filepath.Join(dir, "state.json"),
		apiSocket: filepath.Join(dir, "fc.sock"),
		vsock:     filepath.Join(dir, "guest.vsock"),
		console:   filepath.Join(dir, "console.log"),
	}
}

func (runtime *Runtime) readState(sandboxID string) (persistedState, error) {
	path := runtime.paths(sandboxID).state
	file, err := os.Open(path)
	if err != nil {
		return persistedState{}, err
	}
	defer file.Close()
	encoded, err := io.ReadAll(io.LimitReader(file, maxStateBytes+1))
	if err != nil {
		return persistedState{}, fmt.Errorf("read Firecracker state: %w", err)
	}
	if len(encoded) > maxStateBytes {
		return persistedState{}, fmt.Errorf("Firecracker state exceeds %d bytes", maxStateBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	var state persistedState
	if err := decoder.Decode(&state); err != nil {
		return persistedState{}, fmt.Errorf("decode Firecracker state: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return persistedState{}, errors.New("Firecracker state contains trailing JSON values")
	}
	if state.SchemaVersion != 2 || state.BootID == "" || state.Spec.ID != sandboxID || state.Phase != "running" || state.Process.PID <= 0 || state.Process.StartTimeTicks == 0 || state.Process.ExecutablePath == "" {
		return persistedState{}, errors.New("Firecracker state is incomplete or incompatible")
	}
	if err := validateRandomID("persisted Host boot ID", state.BootID); err != nil {
		return persistedState{}, err
	}
	return state, nil
}

func (runtime *Runtime) writeState(path string, state persistedState) error {
	encoded, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode Firecracker state: %w", err)
	}
	encoded = append(encoded, '\n')
	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, ".state-*")
	if err != nil {
		return fmt.Errorf("create temporary Firecracker state: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return fmt.Errorf("protect Firecracker state: %w", err)
	}
	if _, err := io.Copy(temporary, bytes.NewReader(encoded)); err != nil {
		temporary.Close()
		return fmt.Errorf("write Firecracker state: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return fmt.Errorf("sync Firecracker state: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close Firecracker state: %w", err)
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("publish Firecracker state: %w", err)
	}
	return syncDirectory(directory)
}

func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}
