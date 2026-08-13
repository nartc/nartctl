// Package workexecution owns the production initial WorkOrder acceptance and
// launch path. Recovery remains in workrecovery and consumes the durable files
// written here.
package workexecution

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/nartc/nartctl/internal/guest"
	"github.com/nartc/nartctl/internal/host"
	"github.com/nartc/nartctl/internal/imagebuilder"
	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/runner"
	"github.com/nartc/nartctl/internal/runner/firecracker"
	"github.com/nartc/nartctl/internal/sandboxrecovery"
	"github.com/nartc/nartctl/internal/workrecovery"
)

const guestPort = 10789

type Service struct {
	HostID          protocol.RandomID
	DataDirectory   string
	KernelImagePath string
	Platform        string
	Installed       InstalledIdentity
	Capacity        *host.CapacityLedger
	Images          BaseImageResolver
	Disks           runner.ImageDiskBackend
	Runtime         runner.PlatformRuntime
	Guests          workrecovery.GuestListenerFactory
	GuestSessions   *workrecovery.GuestSessionRegistry
	SSHAgent        guest.SSHAgentRoundTripper
	Store           workrecovery.AcceptanceStore
	Now             func() time.Time

	reservationMutex sync.Mutex
	reservations     map[protocol.RandomID]*host.Reservation
}

type launchRejection struct {
	cause error
}

func (rejection launchRejection) Error() string {
	return rejection.cause.Error()
}

func (rejection launchRejection) Unwrap() error {
	return rejection.cause
}

func (service *Service) Reconcile(ctx context.Context, desired protocol.DesiredState) ([]protocol.ObservedWorkOrderExecution, error) {
	if err := service.validate(); err != nil {
		return nil, err
	}
	if desired.Mode == "inventory" {
		return []protocol.ObservedWorkOrderExecution{}, nil
	}
	states, err := service.Store.List()
	if err != nil {
		return nil, fmt.Errorf("list accepted WorkOrders before launch: %w", err)
	}
	stateBySandbox := make(map[protocol.RandomID]workrecovery.AcceptedState, len(states))
	for _, state := range states {
		stateBySandbox[state.Sandbox.ID] = state
	}
	observations := make([]protocol.ObservedWorkOrderExecution, 0, len(desired.WorkOrderLaunches))
	for _, intent := range desired.WorkOrderLaunches {
		resultPath := filepath.Join(service.DataDirectory, "sandboxes", string(intent.SandboxID), resultFileName)
		observation, readErr := readResult(resultPath, intent)
		if readErr == nil {
			observations = append(observations, observation)
			continue
		}
		if !errors.Is(readErr, os.ErrNotExist) {
			return nil, fmt.Errorf("read WorkOrder %s result: %w", intent.WorkOrderID, readErr)
		}
		ownership, err := ownershipForLaunch(desired, intent)
		if err != nil {
			return nil, err
		}
		if ownership.sandbox.DesiredState != "running" {
			continue
		}
		accepted, present := stateBySandbox[intent.SandboxID]
		if !present {
			accepted, err = service.accept(ctx, intent, ownership)
			if err != nil {
				var rejected launchRejection
				if !errors.As(err, &rejected) {
					return nil, err
				}
				observation, accepted, err = service.rejectBeforeLaunch(intent, ownership, rejected)
				if err != nil {
					return nil, err
				}
				stateBySandbox[intent.SandboxID] = accepted
				if err := writeResult(resultPath, intent, observation); err != nil {
					return nil, fmt.Errorf("persist rejected WorkOrder %s result: %w", intent.WorkOrderID, err)
				}
				observations = append(observations, observation)
				continue
			}
			stateBySandbox[intent.SandboxID] = accepted
		} else if err := matchAcceptedOwnership(accepted, ownership); err != nil {
			return nil, fmt.Errorf("WorkOrder %s accepted ownership conflicts with launch: %w", intent.WorkOrderID, err)
		}
		observation, accepted, err = service.execute(ctx, intent, accepted)
		if err != nil {
			return nil, err
		}
		stateBySandbox[intent.SandboxID] = accepted
		if err := writeResult(resultPath, intent, observation); err != nil {
			return nil, fmt.Errorf("persist WorkOrder %s result: %w", intent.WorkOrderID, err)
		}
		observations = append(observations, observation)
	}
	return observations, nil
}

func (service *Service) accept(ctx context.Context, intent protocol.WorkOrderLaunchIntent, ownership launchOwnership) (workrecovery.AcceptedState, error) {
	sandboxDirectory := filepath.Join(service.DataDirectory, "sandboxes", string(intent.SandboxID))
	if _, err := os.Lstat(sandboxDirectory); err == nil {
		return workrecovery.AcceptedState{}, fmt.Errorf("unaccepted Sandbox directory already exists for %s", intent.SandboxID)
	} else if !errors.Is(err, os.ErrNotExist) {
		return workrecovery.AcceptedState{}, err
	}
	sourcePath, err := service.Images.Resolve(intent, service.Installed)
	if err != nil {
		var rejected baseImageLaunchRejection
		if errors.As(err, &rejected) {
			return workrecovery.AcceptedState{}, launchRejection{
				cause: fmt.Errorf("resolve WorkOrder base image: %w", err),
			}
		}
		return workrecovery.AcceptedState{}, fmt.Errorf("resolve WorkOrder base image: %w", err)
	}
	reservation, err := service.Capacity.Reserve("work-order:"+string(intent.WorkOrderID), host.ResourceRequest{
		VCPUs: intent.Resources.VCPUs, MemoryMiB: intent.Resources.MemoryMiB, DiskGiB: intent.Resources.DiskGiB,
	}, false)
	if err != nil {
		return workrecovery.AcceptedState{}, fmt.Errorf("reserve WorkOrder capacity: %w", err)
	}
	held := false
	defer func() {
		if !held {
			_ = reservation.Release()
		}
	}()
	diskPath := filepath.Join(sandboxDirectory, imagebuilder.DiskFileName)
	if err := service.Disks.Clone(ctx, sourcePath, diskPath); err != nil {
		return workrecovery.AcceptedState{}, fmt.Errorf("clone WorkOrder Sandbox disk: %w", err)
	}
	bootArgs, err := firecracker.DefaultBootArgs(firecracker.GuestBootParameters{
		SandboxID: string(intent.SandboxID), PreparedImageRevision: string(intent.PreparedImageRevision),
		ConfiguredTemplateRevisionID: string(intent.ConfiguredTemplateRevisionID), GuestPort: guestPort,
	})
	if err != nil {
		return workrecovery.AcceptedState{}, err
	}
	spec := runner.SandboxSpec{
		ID: string(intent.SandboxID), KernelImagePath: service.KernelImagePath, DiskPath: diskPath,
		BootArgs: bootArgs, VCPUCount: int(intent.Resources.VCPUs), MemoryMiB: int(intent.Resources.MemoryMiB),
		GuestCID: guestCID(intent.SandboxID), GuestPort: guestPort,
	}
	if err := sandboxrecovery.Write(filepath.Join(sandboxDirectory, sandboxrecovery.FileName), sandboxrecovery.Envelope{
		SchemaVersion: sandboxrecovery.SchemaVersion, SandboxID: intent.SandboxID, Platform: intent.Platform,
		GuestVersion: intent.GuestVersion, GuestCommit: protocol.GitCommit(service.Installed.Commit),
		GuestProtocolVersion: service.Installed.ProtocolVersion, PreparedImageRevision: intent.PreparedImageRevision,
		ConfiguredTemplateRevisionID: intent.ConfiguredTemplateRevisionID, Resources: intent.Resources, Spec: spec,
	}, sandboxrecovery.Compatibility{
		SandboxID: intent.SandboxID, Platform: intent.Platform,
		ProtocolVersion: service.Installed.ProtocolVersion, DiskPath: diskPath,
	}); err != nil {
		return workrecovery.AcceptedState{}, fmt.Errorf("persist WorkOrder runner envelope: %w", err)
	}
	state := workrecovery.AcceptedState{
		SchemaVersion: workrecovery.AcceptanceSchemaVersion, WorkOrder: ownership.workOrder,
		AgentRun: ownership.agentRun, Attempt: ownership.attempt, Sandbox: ownership.sandbox,
		Epochs: ownership.epochs,
	}
	if err := service.Store.Save(state); err != nil {
		return workrecovery.AcceptedState{}, fmt.Errorf("durably accept WorkOrder before launch: %w", err)
	}
	service.holdReservation(intent.WorkOrderID, reservation)
	held = true
	return state, nil
}

func (service *Service) rejectBeforeLaunch(
	intent protocol.WorkOrderLaunchIntent,
	ownership launchOwnership,
	cause error,
) (protocol.ObservedWorkOrderExecution, workrecovery.AcceptedState, error) {
	root := filepath.Join(service.DataDirectory, "sandboxes")
	sandboxDirectory := filepath.Join(root, string(intent.SandboxID))
	if filepath.Dir(sandboxDirectory) != root {
		return protocol.ObservedWorkOrderExecution{}, workrecovery.AcceptedState{}, errors.New("rejected WorkOrder Sandbox path escapes its root")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return protocol.ObservedWorkOrderExecution{}, workrecovery.AcceptedState{}, fmt.Errorf("create rejected WorkOrder root: %w", err)
	}
	if err := os.Mkdir(sandboxDirectory, 0o700); err != nil {
		return protocol.ObservedWorkOrderExecution{}, workrecovery.AcceptedState{}, fmt.Errorf("create rejected WorkOrder Sandbox directory: %w", err)
	}
	state := workrecovery.AcceptedState{
		SchemaVersion: workrecovery.AcceptanceSchemaVersion,
		WorkOrder:     ownership.workOrder,
		AgentRun:      ownership.agentRun,
		Attempt:       ownership.attempt,
		Sandbox:       ownership.sandbox,
		Epochs:        ownership.epochs,
	}
	observation, state, err := service.fail(state, intent, cause, nil, nil)
	if err != nil {
		acceptedPath := filepath.Join(sandboxDirectory, workrecovery.AcceptanceFileName)
		if _, inspectErr := os.Lstat(acceptedPath); errors.Is(inspectErr, os.ErrNotExist) {
			_ = os.Remove(sandboxDirectory)
		}
		return protocol.ObservedWorkOrderExecution{}, state, fmt.Errorf("durably reject WorkOrder before launch: %w", err)
	}
	return observation, state, nil
}

func (service *Service) execute(ctx context.Context, intent protocol.WorkOrderLaunchIntent, state workrecovery.AcceptedState) (protocol.ObservedWorkOrderExecution, workrecovery.AcceptedState, error) {
	client, connected := service.GuestSessions.Client(intent.SandboxID)
	if !connected {
		var err error
		state, client, err = service.connectGuest(ctx, intent, state)
		if err != nil {
			observation, failed, persistErr := service.fail(state, intent, err, nil, nil)
			return observation, failed, persistErr
		}
	}
	if intent.Repository != nil {
		if state.Repository == nil {
			state.Sandbox.ObservedLifecycle = "materializing-inputs"
			if err := service.Store.Save(state); err != nil {
				return protocol.ObservedWorkOrderExecution{}, state, fmt.Errorf("persist repository materialization boundary: %w", err)
			}
			materializationContext, cancel := context.WithTimeout(ctx, 125*time.Second)
			repository, materializeErr := client.MaterializeRepository(materializationContext, guest.RepositoryMaterialization{
				Intent: *intent.Repository, Timeout: 120 * time.Second,
			})
			cancel()
			if materializeErr != nil {
				observation, failed, persistErr := service.fail(state, intent, fmt.Errorf("materialize WorkOrder repository: %w", materializeErr), state.Sandbox.GuestBootID, nil)
				return observation, failed, persistErr
			}
			if err := matchRepositoryMaterialization(*intent.Repository, repository); err != nil {
				observation, failed, persistErr := service.fail(state, intent, err, state.Sandbox.GuestBootID, nil)
				return observation, failed, persistErr
			}
			state.Repository = &repository
			state.Sandbox.ObservedLifecycle = "starting-workload"
			if err := service.Store.Save(state); err != nil {
				return protocol.ObservedWorkOrderExecution{}, state, fmt.Errorf("persist repository materialization evidence: %w", err)
			}
		} else if err := matchRepositoryMaterialization(*intent.Repository, *state.Repository); err != nil {
			return protocol.ObservedWorkOrderExecution{}, state, fmt.Errorf("accepted repository materialization conflicts with launch: %w", err)
		}
	} else if state.Repository != nil {
		return protocol.ObservedWorkOrderExecution{}, state, errors.New("accepted repository materialization has no launch intent")
	}
	output := make([]protocol.SandboxCommandOutput, 0)
	sshAgent, err := service.sshAgentForState(state)
	if err != nil {
		observation, failed, persistErr := service.fail(state, intent, err, state.Sandbox.GuestBootID, nil)
		return observation, failed, persistErr
	}
	commandContext, cancel := context.WithTimeout(ctx, time.Duration(intent.Command.TimeoutSeconds+5)*time.Second)
	defer cancel()
	result, runErr := client.RunCommand(commandContext, guest.Command{
		Argv: intent.Command.Argv, WorkingDirectory: intent.Command.WorkingDirectory,
		Environment: intent.Command.Environment, Timeout: time.Duration(intent.Command.TimeoutSeconds) * time.Second,
		MaxOutputBytes: intent.Command.MaxOutputBytes, SSHAgent: sshAgent,
	}, func(chunk guest.OutputChunk) error {
		output = append(output, protocol.SandboxCommandOutput{
			Sequence: chunk.Sequence, Stream: chunk.Stream, DataBase64: base64.StdEncoding.EncodeToString(chunk.Data),
		})
		return nil
	})
	if runErr != nil {
		observation, failed, persistErr := service.fail(state, intent, runErr, state.Sandbox.GuestBootID, nil)
		return observation, failed, persistErr
	}
	command := protocol.SandboxCommandObservation{
		Output: output, ExitCode: result.ExitCode, Signal: result.Signal,
		TimedOut: result.TimedOut, OutputTruncated: result.OutputTruncated,
	}
	if result.ExitCode != 0 || result.Signal != "" || result.TimedOut || result.OutputTruncated {
		cause := fmt.Errorf("Guest workload failed: exit=%d signal=%q timedOut=%t outputTruncated=%t",
			result.ExitCode, result.Signal, result.TimedOut, result.OutputTruncated)
		observation, failed, persistErr := service.fail(state, intent, cause, state.Sandbox.GuestBootID, &command)
		return observation, failed, persistErr
	}
	now := service.nowTimestamp()
	state.Attempt.State = "succeeded"
	state.Attempt.EndedAt = &now
	state.Sandbox.ObservedLifecycle = "ready"
	if err := updateCurrentEpoch(&state, "succeeded", &now); err != nil {
		return protocol.ObservedWorkOrderExecution{}, state, err
	}
	if err := service.Store.Save(state); err != nil {
		return protocol.ObservedWorkOrderExecution{}, state, fmt.Errorf("persist successful WorkOrder ownership: %w", err)
	}
	detail := "WorkOrder accepted, Sandbox booted, and Guest workload succeeded"
	if state.Repository != nil {
		detail = "WorkOrder accepted, repository materialized, Sandbox booted, and Guest workload succeeded"
	}
	return protocol.ObservedWorkOrderExecution{
		WorkOrderID: intent.WorkOrderID, SandboxID: intent.SandboxID, Status: "succeeded",
		GuestBootID: state.Sandbox.GuestBootID, Repository: state.Repository, Command: &command,
		Detail: detail,
	}, state, nil
}

type subjectScopedSSHAgent struct {
	upstream         guest.SSHAgentRoundTripper
	sandboxID        protocol.RandomID
	attemptID        protocol.RandomID
	executionEpochID protocol.RandomID
	fencingToken     protocol.RandomID
}

func (relay subjectScopedSSHAgent) RoundTrip(ctx context.Context, request []byte) ([]byte, error) {
	if relay.upstream == nil || relay.sandboxID == "" || relay.attemptID == "" ||
		relay.executionEpochID == "" || relay.fencingToken == "" {
		return nil, errors.New("SSH-agent relay subject is incomplete")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return relay.upstream.RoundTrip(ctx, request)
}

func (service *Service) sshAgentForState(state workrecovery.AcceptedState) (guest.SSHAgentRoundTripper, error) {
	if service.SSHAgent == nil {
		return nil, nil
	}
	if state.Sandbox.CurrentAttemptID == nil || *state.Sandbox.CurrentAttemptID != state.Attempt.ID ||
		state.Sandbox.CurrentEpochID == nil {
		return nil, errors.New("WorkOrder SSH-agent relay lacks current Sandbox ownership")
	}
	for _, epoch := range state.Epochs {
		if epoch.ID != *state.Sandbox.CurrentEpochID {
			continue
		}
		if epoch.AttemptID != state.Attempt.ID || state.Attempt.State != "running" || epoch.State != "running" {
			return nil, errors.New("WorkOrder SSH-agent relay subject is not running")
		}
		return subjectScopedSSHAgent{
			upstream: service.SSHAgent, sandboxID: state.Sandbox.ID, attemptID: state.Attempt.ID,
			executionEpochID: epoch.ID, fencingToken: epoch.FencingToken,
		}, nil
	}
	return nil, errors.New("WorkOrder SSH-agent relay execution epoch is missing")
}

func (service *Service) connectGuest(ctx context.Context, intent protocol.WorkOrderLaunchIntent, state workrecovery.AcceptedState) (workrecovery.AcceptedState, *guest.Client, error) {
	directory := filepath.Join(service.DataDirectory, "sandboxes", string(intent.SandboxID))
	envelope, err := sandboxrecovery.Load(filepath.Join(directory, sandboxrecovery.FileName), sandboxrecovery.Compatibility{
		SandboxID: intent.SandboxID, Platform: service.Platform, ProtocolVersion: service.Installed.ProtocolVersion,
		DiskPath: filepath.Join(directory, imagebuilder.DiskFileName),
	})
	if err != nil {
		return state, nil, fmt.Errorf("load accepted WorkOrder runner envelope: %w", err)
	}
	listener, err := service.Guests.Listen(envelope.Spec)
	if err != nil {
		return state, nil, fmt.Errorf("listen for WorkOrder Guest: %w", err)
	}
	defer listener.Close()
	runtimeObservation, err := service.Runtime.Observe(ctx, string(intent.SandboxID))
	if err != nil {
		return state, nil, err
	}
	switch runtimeObservation.State {
	case runner.RuntimeAbsent:
		runtimeObservation, err = service.Runtime.Create(ctx, envelope.Spec)
	case runner.RuntimeStopped:
		runtimeObservation, err = service.Runtime.ColdBoot(ctx, envelope.Spec)
	case runner.RuntimeRunning:
	default:
		err = fmt.Errorf("unsupported WorkOrder runtime state %q", runtimeObservation.State)
	}
	if err != nil || runtimeObservation.State != runner.RuntimeRunning {
		if err == nil {
			err = fmt.Errorf("WorkOrder runtime did not start: %s", runtimeObservation.Reason)
		}
		return state, nil, err
	}
	state.Attempt.State = "running"
	state.Sandbox.ObservedLifecycle = "waiting-for-guest-agent"
	if err := updateCurrentEpoch(&state, "running", nil); err != nil {
		return state, nil, err
	}
	if err := service.Store.Save(state); err != nil {
		return state, nil, fmt.Errorf("persist running WorkOrder ownership: %w", err)
	}
	handshakeContext, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	client, err := listener.Accept(handshakeContext)
	if err != nil {
		return state, nil, fmt.Errorf("accept WorkOrder Guest: %w", err)
	}
	hello, err := client.Handshake(handshakeContext, intent.SandboxID)
	if err == nil {
		err = guest.ValidateHello(hello, guest.HelloExpectation{
			SandboxID: intent.SandboxID, AgentVersion: intent.GuestVersion,
			PreparedImageRevision:        intent.PreparedImageRevision,
			ConfiguredTemplateRevisionID: intent.ConfiguredTemplateRevisionID,
		})
	}
	if err != nil {
		_ = client.Close()
		return state, nil, fmt.Errorf("validate WorkOrder Guest: %w", err)
	}
	state.Sandbox.ObservedLifecycle = "configuring-guest"
	state.Sandbox.GuestBootID = &hello.GuestBootID
	if err := service.Store.Save(state); err != nil {
		_ = client.Close()
		return state, nil, fmt.Errorf("persist connected WorkOrder Guest: %w", err)
	}
	service.GuestSessions.Replace(intent.SandboxID, client)
	return state, client, nil
}

func (service *Service) fail(state workrecovery.AcceptedState, intent protocol.WorkOrderLaunchIntent, cause error, guestBootID *protocol.RandomID, command *protocol.SandboxCommandObservation) (protocol.ObservedWorkOrderExecution, workrecovery.AcceptedState, error) {
	now := service.nowTimestamp()
	state.Attempt.State = "failed"
	state.Attempt.EndedAt = &now
	state.Sandbox.ObservedLifecycle = "failed"
	if err := updateCurrentEpoch(&state, "failed", &now); err != nil {
		return protocol.ObservedWorkOrderExecution{}, state, err
	}
	if err := service.Store.Save(state); err != nil {
		return protocol.ObservedWorkOrderExecution{}, state, fmt.Errorf("persist failed WorkOrder ownership: %w", err)
	}
	return protocol.ObservedWorkOrderExecution{
		WorkOrderID: intent.WorkOrderID, SandboxID: intent.SandboxID, Status: "failed",
		GuestBootID: guestBootID, Repository: state.Repository, Command: command, Detail: boundedDetail(cause.Error()),
	}, state, nil
}

func matchRepositoryMaterialization(intent protocol.RepositoryMaterializationIntent, observation protocol.RepositoryMaterializationObservation) error {
	if intent.RepositorySSHURL != observation.RepositorySSHURL || intent.BaseCommit != observation.BaseCommit ||
		intent.BundleDigest != observation.BundleDigest || intent.BundleSizeBytes != observation.BundleSizeBytes ||
		intent.WorkspacePath != observation.WorkspacePath {
		return errors.New("Guest repository materialization evidence differs from the accepted intent")
	}
	return nil
}

func (service *Service) validate() error {
	if service.HostID == "" || !filepath.IsAbs(service.DataDirectory) ||
		filepath.Clean(service.DataDirectory) == string(filepath.Separator) || !filepath.IsAbs(service.KernelImagePath) ||
		service.Platform == "" || service.Installed.Version == "" || service.Installed.Commit == "" ||
		service.Installed.ProtocolVersion <= 0 || service.Capacity == nil || service.Images == nil ||
		service.Disks == nil || service.Runtime == nil || service.Guests == nil || service.GuestSessions == nil || service.Store == nil {
		return errors.New("WorkOrder execution service is incomplete")
	}
	return nil
}

func (service *Service) holdReservation(workOrderID protocol.RandomID, reservation *host.Reservation) {
	service.reservationMutex.Lock()
	defer service.reservationMutex.Unlock()
	if service.reservations == nil {
		service.reservations = make(map[protocol.RandomID]*host.Reservation)
	}
	service.reservations[workOrderID] = reservation
}

func (service *Service) ReleaseReservation(workOrderID protocol.RandomID) error {
	service.reservationMutex.Lock()
	reservation := service.reservations[workOrderID]
	delete(service.reservations, workOrderID)
	service.reservationMutex.Unlock()
	if reservation == nil {
		return nil
	}
	return reservation.Release()
}

func (service *Service) nowTimestamp() protocol.Timestamp {
	now := service.Now
	if now == nil {
		now = time.Now
	}
	return protocol.Timestamp(now().UTC().Format(time.RFC3339Nano))
}

func boundedDetail(detail string) string {
	if len(detail) <= 4096 {
		return detail
	}
	end := 4096
	for end > 0 && !utf8.ValidString(detail[:end]) {
		end--
	}
	return detail[:end]
}

type launchOwnership struct {
	workOrder protocol.WorkOrder
	agentRun  protocol.AgentRun
	attempt   protocol.PlacementAttempt
	sandbox   protocol.Sandbox
	epochs    []protocol.ExecutionEpoch
}

func ownershipForLaunch(desired protocol.DesiredState, intent protocol.WorkOrderLaunchIntent) (launchOwnership, error) {
	var ownership launchOwnership
	for _, workOrder := range desired.AcceptedWorkOrders {
		if workOrder.ID == intent.WorkOrderID {
			ownership.workOrder = workOrder
			break
		}
	}
	for _, sandbox := range desired.Sandboxes {
		if sandbox.ID == intent.SandboxID {
			ownership.sandbox = sandbox
			break
		}
	}
	for _, run := range desired.AgentRuns {
		if run.WorkOrderID == intent.WorkOrderID {
			ownership.agentRun = run
			break
		}
	}
	if ownership.sandbox.CurrentAttemptID != nil {
		for _, attempt := range desired.PlacementAttempts {
			if attempt.ID == *ownership.sandbox.CurrentAttemptID {
				ownership.attempt = attempt
				break
			}
		}
	}
	for _, epoch := range desired.ExecutionEpochs {
		if epoch.AttemptID == ownership.attempt.ID {
			ownership.epochs = append(ownership.epochs, epoch)
		}
	}
	if ownership.workOrder.ID == "" || ownership.agentRun.ID == "" || ownership.attempt.ID == "" || ownership.sandbox.ID == "" || len(ownership.epochs) == 0 {
		return launchOwnership{}, fmt.Errorf("WorkOrder launch %s ownership graph is incomplete", intent.WorkOrderID)
	}
	return ownership, nil
}

func matchAcceptedOwnership(state workrecovery.AcceptedState, ownership launchOwnership) error {
	if !reflect.DeepEqual(state.WorkOrder, ownership.workOrder) || !reflect.DeepEqual(state.AgentRun, ownership.agentRun) ||
		state.Attempt.ID != ownership.attempt.ID || state.Attempt.AgentRunID != ownership.attempt.AgentRunID ||
		state.Attempt.HostID != ownership.attempt.HostID || state.Attempt.SandboxID != ownership.attempt.SandboxID ||
		state.Attempt.StartedAt != ownership.attempt.StartedAt || state.Sandbox.ID != ownership.sandbox.ID ||
		state.Sandbox.WorkOrderID != ownership.sandbox.WorkOrderID || state.Sandbox.HostID != ownership.sandbox.HostID ||
		state.Sandbox.TemplateRevisionID != ownership.sandbox.TemplateRevisionID {
		return errors.New("immutable WorkOrder ownership differs")
	}
	if len(state.Epochs) < len(ownership.epochs) {
		return errors.New("accepted WorkOrder epoch history is incomplete")
	}
	for index, epoch := range ownership.epochs {
		accepted := state.Epochs[index]
		if accepted.ID != epoch.ID || accepted.AttemptID != epoch.AttemptID || accepted.ParentEpochID != epoch.ParentEpochID ||
			accepted.MintedBy != epoch.MintedBy || accepted.FencingToken != epoch.FencingToken ||
			accepted.HostBootID != epoch.HostBootID || accepted.StartedAt != epoch.StartedAt {
			return errors.New("immutable execution-epoch identity differs")
		}
	}
	return nil
}

func updateCurrentEpoch(state *workrecovery.AcceptedState, epochState string, endedAt *protocol.Timestamp) error {
	if state.Sandbox.CurrentEpochID == nil {
		return errors.New("accepted WorkOrder has no current execution epoch")
	}
	for index := range state.Epochs {
		if state.Epochs[index].ID == *state.Sandbox.CurrentEpochID {
			state.Epochs[index].State = epochState
			state.Epochs[index].EndedAt = endedAt
			return nil
		}
	}
	return errors.New("accepted WorkOrder current execution epoch is absent")
}

func guestCID(id protocol.RandomID) uint32 {
	var value uint32 = 2166136261
	for _, character := range []byte(id) {
		value ^= uint32(character)
		value *= 16777619
	}
	return 3 + value%(^(uint32(0))-2)
}
