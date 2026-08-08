package workrecovery

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"reflect"
	"time"

	"github.com/nartc/nartctl/internal/guest"
	"github.com/nartc/nartctl/internal/imagebuilder"
	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/runner"
	"github.com/nartc/nartctl/internal/sandboxrecovery"
)

type EnvelopeResolver interface {
	Resolve(protocol.RandomID) (sandboxrecovery.Envelope, error)
}

type FileEnvelopeResolver struct {
	DataDirectory   string
	Platform        string
	ProtocolVersion int
}

func (resolver FileEnvelopeResolver) Resolve(sandboxID protocol.RandomID) (sandboxrecovery.Envelope, error) {
	if !filepath.IsAbs(resolver.DataDirectory) || filepath.Clean(resolver.DataDirectory) == string(filepath.Separator) ||
		resolver.Platform == "" || resolver.ProtocolVersion <= 0 {
		return sandboxrecovery.Envelope{}, errors.New("WorkOrder recovery envelope resolver is incomplete")
	}
	directory := filepath.Join(resolver.DataDirectory, "sandboxes", string(sandboxID))
	return sandboxrecovery.Load(
		filepath.Join(directory, sandboxrecovery.FileName),
		sandboxrecovery.Compatibility{
			SandboxID: sandboxID, Platform: resolver.Platform,
			ProtocolVersion: resolver.ProtocolVersion,
			DiskPath:        filepath.Join(directory, imagebuilder.DiskFileName),
		},
	)
}

type Observation struct {
	AcceptedWorkOrderIDs []protocol.RandomID
	Sandboxes            []protocol.Sandbox
	AgentRuns            []protocol.AgentRun
	PlacementAttempts    []protocol.PlacementAttempt
	ExecutionEpochs      []protocol.ExecutionEpoch
}

type Service struct {
	HostID                protocol.RandomID
	BootID                protocol.RandomID
	Store                 AcceptanceStore
	Envelopes             EnvelopeResolver
	Runtime               runner.PlatformRuntime
	Guests                GuestListenerFactory
	GuestSessions         *GuestSessionRegistry
	ReleaseWorkOrder      func(protocol.RandomID) error
	GuestHandshakeTimeout time.Duration
	NewRandomID           func() (protocol.RandomID, error)
	Now                   func() time.Time
	Logger                *slog.Logger
}

func (service Service) Reconcile(ctx context.Context, desired protocol.DesiredState) (Observation, error) {
	if service.HostID == "" || service.BootID == "" || service.Store == nil || service.Envelopes == nil ||
		service.Runtime == nil || service.Guests == nil || service.GuestSessions == nil || service.GuestHandshakeTimeout < 0 {
		return Observation{}, errors.New("WorkOrder recovery service is incomplete")
	}
	states, err := service.Store.List()
	if err != nil {
		return Observation{}, fmt.Errorf("list Host-accepted WorkOrders: %w", err)
	}
	if desired.Mode == "inventory" {
		return observationFromStates(states), nil
	}
	desiredBySandbox := make(map[protocol.RandomID]desiredOwnership, len(desired.Sandboxes))
	for _, sandbox := range desired.Sandboxes {
		ownership, err := ownershipForSandbox(desired, sandbox)
		if err != nil {
			return Observation{}, err
		}
		desiredBySandbox[sandbox.ID] = ownership
	}
	for index := range states {
		state := states[index]
		wanted, present := desiredBySandbox[state.Sandbox.ID]
		if !present {
			continue
		}
		if wanted.sandbox.DesiredState == "destroyed" {
			if err := matchAcceptedImmutable(state, wanted); err != nil {
				return Observation{}, fmt.Errorf("Sandbox %s accepted ownership conflicts with discard desire: %w", state.Sandbox.ID, err)
			}
			if wanted.attempt.State == "pending" || wanted.attempt.State == "running" {
				return Observation{}, fmt.Errorf("Sandbox %s cannot be discarded while its attempt is %s", state.Sandbox.ID, wanted.attempt.State)
			}
			if wanted.sandbox.DesiredRevision < state.Sandbox.DesiredRevision {
				return Observation{}, fmt.Errorf("Sandbox %s discard desired revision regressed", state.Sandbox.ID)
			}
			state.Sandbox.DesiredState = "destroyed"
			state.Sandbox.DesiredRevision = wanted.sandbox.DesiredRevision
			state.Sandbox.ObservedLifecycle = "destroying"
			if err := service.Store.Save(state); err != nil {
				return Observation{}, fmt.Errorf("persist Sandbox %s destroying boundary: %w", state.Sandbox.ID, err)
			}
			service.GuestSessions.Replace(state.Sandbox.ID, nil)
			if err := service.Runtime.Destroy(context.WithoutCancel(ctx), string(state.Sandbox.ID)); err != nil {
				return Observation{}, fmt.Errorf("destroy Sandbox %s runtime: %w", state.Sandbox.ID, err)
			}
			if service.ReleaseWorkOrder == nil {
				return Observation{}, errors.New("WorkOrder recovery service cannot release discarded capacity")
			}
			if err := service.ReleaseWorkOrder(state.WorkOrder.ID); err != nil {
				return Observation{}, fmt.Errorf("release Sandbox %s capacity: %w", state.Sandbox.ID, err)
			}
			if err := service.Store.Delete(state.Sandbox.ID); err != nil {
				return Observation{}, fmt.Errorf("delete Sandbox %s retained state: %w", state.Sandbox.ID, err)
			}
			state.Sandbox.ObservedLifecycle = "destroyed"
			state.Sandbox.GuestBootID = nil
			states[index] = state
			continue
		}
		if err := matchAcceptedToDesired(state, wanted); err != nil {
			return Observation{}, fmt.Errorf("Sandbox %s accepted ownership conflicts with Controller desire: %w", state.Sandbox.ID, err)
		}
		if state.Sandbox.DesiredState != "running" || state.WorkOrder.RecoveryPolicy != "continue-existing" {
			continue
		}
		runtimeObservation, err := service.Runtime.Observe(ctx, string(state.Sandbox.ID))
		if err != nil {
			return Observation{}, fmt.Errorf("observe accepted Sandbox %s: %w", state.Sandbox.ID, err)
		}
		if runtimeObservation.State == runner.RuntimeRunning {
			continue
		}
		current := currentEpoch(state)
		if current == nil {
			return Observation{}, fmt.Errorf("accepted Sandbox %s has no current execution epoch", state.Sandbox.ID)
		}
		if (state.Attempt.State != "pending" && state.Attempt.State != "running") ||
			(current.State != "pending" && current.State != "running") {
			continue
		}
		if current.ID != wanted.currentEpoch.ID {
			if current.ParentEpochID == nil || *current.ParentEpochID != wanted.currentEpoch.ID || current.State != "pending" {
				continue
			}
		}
		envelope, err := service.resolveEnvelope(state)
		if err != nil {
			return Observation{}, err
		}
		if current.ID == wanted.currentEpoch.ID {
			state, err = service.mintSuccessor(state)
			if err != nil {
				return Observation{}, err
			}
			if err := service.Store.Save(state); err != nil {
				return Observation{}, fmt.Errorf("persist Sandbox %s successor recovery epoch: %w", state.Sandbox.ID, err)
			}
		}
		listener, listenErr := service.Guests.Listen(envelope.Spec)
		if listenErr != nil {
			state, err = service.failRecovery(ctx, state, fmt.Errorf("listen for recovered Guest: %w", listenErr))
			if err != nil {
				return Observation{}, err
			}
			states[index] = state
			continue
		}
		booted, bootErr := service.Runtime.ColdBoot(ctx, envelope.Spec)
		current = currentEpoch(state)
		if current == nil {
			_ = listener.Close()
			return Observation{}, errors.New("successor recovery epoch disappeared")
		}
		if bootErr != nil || booted.State != runner.RuntimeRunning {
			closeErr := listener.Close()
			destroyErr := service.Runtime.Destroy(context.WithoutCancel(ctx), string(state.Sandbox.ID))
			cause := bootErr
			if cause == nil {
				cause = fmt.Errorf("cold boot returned runtime state %q", booted.State)
			}
			state, err = service.failRecovery(ctx, state, errors.Join(cause, closeErr, destroyErr))
			if err != nil {
				return Observation{}, err
			}
			states[index] = state
			continue
		}
		current.State = "running"
		state.Attempt.State = "running"
		state.Sandbox.ObservedLifecycle = "waiting-for-guest-agent"
		if err := replaceCurrentEpoch(&state, *current); err != nil {
			return Observation{}, err
		}
		if err := service.Store.Save(state); err != nil {
			_ = listener.Close()
			_ = service.Runtime.Destroy(context.WithoutCancel(ctx), string(state.Sandbox.ID))
			return Observation{}, fmt.Errorf("persist running Sandbox %s recovery epoch: %w", state.Sandbox.ID, err)
		}
		state, err = service.acceptGuest(ctx, state, envelope, listener)
		if err != nil {
			return Observation{}, err
		}
		states[index] = state
	}
	return observationFromStates(states), nil
}

func (service Service) resolveEnvelope(state AcceptedState) (sandboxrecovery.Envelope, error) {
	envelope, err := service.Envelopes.Resolve(state.Sandbox.ID)
	if err != nil {
		return sandboxrecovery.Envelope{}, fmt.Errorf("resolve accepted Sandbox %s recovery envelope: %w", state.Sandbox.ID, err)
	}
	if envelope.ConfiguredTemplateRevisionID != state.Sandbox.TemplateRevisionID {
		return sandboxrecovery.Envelope{}, fmt.Errorf("accepted Sandbox %s Template revision differs from recovery envelope", state.Sandbox.ID)
	}
	return envelope, nil
}

func (service Service) acceptGuest(
	ctx context.Context,
	state AcceptedState,
	envelope sandboxrecovery.Envelope,
	listener GuestListener,
) (AcceptedState, error) {
	timeout := service.GuestHandshakeTimeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	handshakeContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client, err := listener.Accept(handshakeContext)
	if err == nil {
		var hello protocol.GuestHello
		hello, err = client.Handshake(handshakeContext, state.Sandbox.ID)
		if err == nil {
			err = guest.ValidateHello(hello, guest.HelloExpectation{
				SandboxID:                    state.Sandbox.ID,
				AgentVersion:                 envelope.GuestVersion,
				PreparedImageRevision:        envelope.PreparedImageRevision,
				ConfiguredTemplateRevisionID: envelope.ConfiguredTemplateRevisionID,
			})
		}
		if err == nil {
			closeErr := listener.Close()
			if closeErr != nil {
				err = fmt.Errorf("close recovered Guest listener: %w", closeErr)
			} else {
				current := currentEpoch(state)
				if current == nil {
					_ = client.Close()
					return AcceptedState{}, errors.New("recovered Guest execution epoch disappeared")
				}
				current.State = "running"
				state.Attempt.State = "running"
				state.Sandbox.ObservedLifecycle = "configuring-guest"
				state.Sandbox.GuestBootID = &hello.GuestBootID
				if err := replaceCurrentEpoch(&state, *current); err != nil {
					_ = client.Close()
					return AcceptedState{}, err
				}
				if saveErr := service.Store.Save(state); saveErr != nil {
					_ = client.Close()
					destroyErr := service.Runtime.Destroy(context.WithoutCancel(ctx), string(state.Sandbox.ID))
					return service.failRecovery(ctx, state, errors.Join(
						fmt.Errorf("persist connected Guest for Sandbox %s: %w", state.Sandbox.ID, saveErr),
						destroyErr,
					))
				}
				service.GuestSessions.Replace(state.Sandbox.ID, client)
				return state, nil
			}
		}
		_ = client.Close()
	}
	closeErr := listener.Close()
	destroyErr := service.Runtime.Destroy(context.WithoutCancel(ctx), string(state.Sandbox.ID))
	return service.failRecovery(ctx, state, errors.Join(fmt.Errorf("recover Guest connection: %w", err), closeErr, destroyErr))
}

func (service Service) failRecovery(ctx context.Context, state AcceptedState, cause error) (AcceptedState, error) {
	service.GuestSessions.Replace(state.Sandbox.ID, nil)
	current := currentEpoch(state)
	if current == nil {
		return AcceptedState{}, errors.New("failed recovery execution epoch disappeared")
	}
	now := service.nowTimestamp()
	current.State = "failed"
	current.EndedAt = &now
	state.Attempt.State = "failed"
	state.Attempt.EndedAt = &now
	state.Sandbox.ObservedLifecycle = "failed"
	if err := replaceCurrentEpoch(&state, *current); err != nil {
		return AcceptedState{}, err
	}
	if err := service.Store.Save(state); err != nil {
		return AcceptedState{}, fmt.Errorf("persist failed Sandbox %s recovery epoch: %w", state.Sandbox.ID, err)
	}
	logger := service.Logger
	if logger == nil {
		logger = slog.Default()
	}
	logger.ErrorContext(ctx, "accepted Sandbox recovery failed", "sandboxId", state.Sandbox.ID, "error", cause)
	return state, nil
}

func (service Service) mintSuccessor(state AcceptedState) (AcceptedState, error) {
	parent := currentEpoch(state)
	if parent == nil {
		return AcceptedState{}, errors.New("cannot mint recovery epoch without a current parent")
	}
	newID := service.NewRandomID
	if newID == nil {
		newID = newRandomID
	}
	epochID, err := newID()
	if err != nil {
		return AcceptedState{}, fmt.Errorf("mint successor execution epoch ID: %w", err)
	}
	fencingToken, err := newID()
	if err != nil {
		return AcceptedState{}, fmt.Errorf("mint successor fencing token: %w", err)
	}
	now := service.nowTimestamp()
	parent.State = "interrupted"
	parent.EndedAt = &now
	if err := replaceCurrentEpoch(&state, *parent); err != nil {
		return AcceptedState{}, err
	}
	parentID := parent.ID
	successor := protocol.ExecutionEpoch{
		ID: epochID, AttemptID: state.Attempt.ID, ParentEpochID: &parentID,
		MintedBy: "host-recovery", FencingToken: fencingToken, HostBootID: service.BootID,
		StartedAt: now, State: "pending",
	}
	state.Epochs = append(state.Epochs, successor)
	state.Attempt.EpochIDs = append(state.Attempt.EpochIDs, epochID)
	state.Attempt.State = "running"
	state.Sandbox.CurrentEpochID = &epochID
	state.Sandbox.GuestBootID = nil
	state.Sandbox.ObservedLifecycle = "recovering"
	return state, ValidateAcceptedState(state, service.HostID)
}

func (service Service) nowTimestamp() protocol.Timestamp {
	now := service.Now
	if now == nil {
		now = time.Now
	}
	return protocol.Timestamp(now().UTC().Format(time.RFC3339Nano))
}

type desiredOwnership struct {
	workOrder    protocol.WorkOrder
	agentRun     protocol.AgentRun
	attempt      protocol.PlacementAttempt
	sandbox      protocol.Sandbox
	epochs       []protocol.ExecutionEpoch
	currentEpoch protocol.ExecutionEpoch
}

func ownershipForSandbox(desired protocol.DesiredState, sandbox protocol.Sandbox) (desiredOwnership, error) {
	var result desiredOwnership
	result.sandbox = sandbox
	for _, workOrder := range desired.AcceptedWorkOrders {
		if workOrder.ID == sandbox.WorkOrderID {
			result.workOrder = workOrder
			break
		}
	}
	for _, run := range desired.AgentRuns {
		if run.WorkOrderID == sandbox.WorkOrderID {
			result.agentRun = run
			break
		}
	}
	if sandbox.CurrentAttemptID != nil {
		for _, attempt := range desired.PlacementAttempts {
			if attempt.ID == *sandbox.CurrentAttemptID {
				result.attempt = attempt
				break
			}
		}
	}
	for _, epoch := range desired.ExecutionEpochs {
		if epoch.AttemptID == result.attempt.ID {
			result.epochs = append(result.epochs, epoch)
		}
		if sandbox.CurrentEpochID != nil && epoch.ID == *sandbox.CurrentEpochID {
			result.currentEpoch = epoch
		}
	}
	if result.workOrder.ID == "" || result.agentRun.ID == "" || result.attempt.ID == "" || result.currentEpoch.ID == "" {
		return desiredOwnership{}, fmt.Errorf("desired Sandbox %s ownership is incomplete", sandbox.ID)
	}
	return result, nil
}

func matchAcceptedToDesired(accepted AcceptedState, desired desiredOwnership) error {
	if err := matchAcceptedImmutable(accepted, desired); err != nil {
		return err
	}
	if accepted.Sandbox.ID != desired.sandbox.ID || accepted.Sandbox.WorkOrderID != desired.sandbox.WorkOrderID ||
		accepted.Sandbox.HostID != desired.sandbox.HostID || accepted.Sandbox.TemplateRevisionID != desired.sandbox.TemplateRevisionID ||
		accepted.Sandbox.DesiredState != desired.sandbox.DesiredState || accepted.Sandbox.DesiredRevision != desired.sandbox.DesiredRevision ||
		accepted.Sandbox.CurrentAttemptID == nil || desired.sandbox.CurrentAttemptID == nil ||
		*accepted.Sandbox.CurrentAttemptID != *desired.sandbox.CurrentAttemptID {
		return errors.New("Sandbox desired or immutable identity differs")
	}
	if len(accepted.Epochs) < len(desired.epochs) || len(accepted.Epochs) > len(desired.epochs)+1 {
		return errors.New("Host-local execution epoch history is not the desired history or one recovery successor")
	}
	for index, epoch := range desired.epochs {
		if index >= len(accepted.Epochs) || !sameEpochIdentity(accepted.Epochs[index], epoch) {
			return errors.New("Controller and Host execution epoch histories differ")
		}
	}
	if len(accepted.Epochs) == len(desired.epochs)+1 {
		successor := accepted.Epochs[len(accepted.Epochs)-1]
		if successor.ParentEpochID == nil || *successor.ParentEpochID != desired.currentEpoch.ID || successor.MintedBy != "host-recovery" {
			return errors.New("Host-local extra epoch is not an authorized recovery successor")
		}
	}
	return nil
}

func matchAcceptedImmutable(accepted AcceptedState, desired desiredOwnership) error {
	if !reflect.DeepEqual(accepted.WorkOrder, desired.workOrder) || !reflect.DeepEqual(accepted.AgentRun, desired.agentRun) {
		return errors.New("WorkOrder or AgentRun immutable identity differs")
	}
	if accepted.Attempt.ID != desired.attempt.ID || accepted.Attempt.AgentRunID != desired.attempt.AgentRunID ||
		accepted.Attempt.HostID != desired.attempt.HostID || accepted.Attempt.SandboxID != desired.attempt.SandboxID ||
		accepted.Attempt.StartedAt != desired.attempt.StartedAt {
		return errors.New("placement-attempt immutable identity differs")
	}
	if accepted.Sandbox.ID != desired.sandbox.ID || accepted.Sandbox.WorkOrderID != desired.sandbox.WorkOrderID ||
		accepted.Sandbox.HostID != desired.sandbox.HostID || accepted.Sandbox.TemplateRevisionID != desired.sandbox.TemplateRevisionID ||
		accepted.Sandbox.CurrentAttemptID == nil || desired.sandbox.CurrentAttemptID == nil ||
		*accepted.Sandbox.CurrentAttemptID != *desired.sandbox.CurrentAttemptID {
		return errors.New("Sandbox immutable identity differs")
	}
	return nil
}

func sameEpochIdentity(left protocol.ExecutionEpoch, right protocol.ExecutionEpoch) bool {
	if left.ID != right.ID || left.AttemptID != right.AttemptID || left.MintedBy != right.MintedBy ||
		left.FencingToken != right.FencingToken || left.HostBootID != right.HostBootID || left.StartedAt != right.StartedAt {
		return false
	}
	if (left.ParentEpochID == nil) != (right.ParentEpochID == nil) {
		return false
	}
	return left.ParentEpochID == nil || *left.ParentEpochID == *right.ParentEpochID
}

func currentEpoch(state AcceptedState) *protocol.ExecutionEpoch {
	if state.Sandbox.CurrentEpochID == nil {
		return nil
	}
	for index := range state.Epochs {
		if state.Epochs[index].ID == *state.Sandbox.CurrentEpochID {
			return &state.Epochs[index]
		}
	}
	return nil
}

func replaceCurrentEpoch(state *AcceptedState, epoch protocol.ExecutionEpoch) error {
	for index := range state.Epochs {
		if state.Epochs[index].ID == epoch.ID {
			state.Epochs[index] = epoch
			return nil
		}
	}
	return fmt.Errorf("execution epoch %s is absent from accepted history", epoch.ID)
}

func observationFromStates(states []AcceptedState) Observation {
	observation := Observation{
		AcceptedWorkOrderIDs: []protocol.RandomID{}, Sandboxes: []protocol.Sandbox{},
		AgentRuns: []protocol.AgentRun{}, PlacementAttempts: []protocol.PlacementAttempt{},
		ExecutionEpochs: []protocol.ExecutionEpoch{},
	}
	for _, state := range states {
		observation.AcceptedWorkOrderIDs = append(observation.AcceptedWorkOrderIDs, state.WorkOrder.ID)
		observation.Sandboxes = append(observation.Sandboxes, state.Sandbox)
		observation.AgentRuns = append(observation.AgentRuns, state.AgentRun)
		observation.PlacementAttempts = append(observation.PlacementAttempts, state.Attempt)
		observation.ExecutionEpochs = append(observation.ExecutionEpochs, state.Epochs...)
	}
	return observation
}

func newRandomID() (protocol.RandomID, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	return protocol.RandomID(fmt.Sprintf(
		"%x-%x-%x-%x-%x",
		value[0:4], value[4:6], value[6:8], value[8:10], value[10:16],
	)), nil
}
