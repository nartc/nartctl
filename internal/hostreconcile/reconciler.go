// Package hostreconcile composes independent Host-owned desired-state
// reconcilers into one authenticated Host session snapshot.
package hostreconcile

import (
	"context"
	"errors"
	"fmt"

	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/workrecovery"
)

type BaseImageReconciler interface {
	Reconcile(context.Context, protocol.DesiredState) (protocol.ObservedSnapshot, error)
}

type SandboxExerciseService interface {
	Exercise(context.Context, protocol.SandboxExerciseIntent) (protocol.ObservedSandboxExercise, error)
}

type SandboxInventory interface {
	Collect(context.Context) ([]protocol.ObservedSandboxInventory, error)
}

type WorkRecoveryService interface {
	Reconcile(context.Context, protocol.DesiredState) (workrecovery.Observation, error)
}

type WorkExecutionService interface {
	Reconcile(context.Context, protocol.DesiredState) ([]protocol.ObservedWorkOrderExecution, error)
}

type Reconciler struct {
	BaseImages       BaseImageReconciler
	SandboxExercises SandboxExerciseService
	SandboxInventory SandboxInventory
	WorkRecovery     WorkRecoveryService
	WorkExecutions   WorkExecutionService
}

func (reconciler Reconciler) Reconcile(ctx context.Context, desired protocol.DesiredState) (protocol.ObservedSnapshot, error) {
	if reconciler.BaseImages == nil || reconciler.SandboxExercises == nil || reconciler.SandboxInventory == nil ||
		reconciler.WorkRecovery == nil || reconciler.WorkExecutions == nil {
		return protocol.ObservedSnapshot{}, errors.New("Host reconciler dependencies are incomplete")
	}
	work, err := reconciler.WorkRecovery.Reconcile(ctx, desired)
	if err != nil {
		return protocol.ObservedSnapshot{}, fmt.Errorf("reconcile Host-accepted WorkOrders: %w", err)
	}
	executions, err := reconciler.WorkExecutions.Reconcile(ctx, desired)
	if err != nil {
		return protocol.ObservedSnapshot{}, fmt.Errorf("reconcile WorkOrder executions: %w", err)
	}
	if desired.Mode == "reconcile" && len(desired.WorkOrderLaunches) != 0 {
		work, err = reconciler.WorkRecovery.Reconcile(ctx, desired)
		if err != nil {
			return protocol.ObservedSnapshot{}, fmt.Errorf("inspect launched WorkOrder ownership: %w", err)
		}
	}
	baseDesired := desired
	baseDesired.SandboxExercises = []protocol.SandboxExerciseIntent{}
	baseDesired.AcceptedWorkOrders = []protocol.WorkOrder{}
	baseDesired.Sandboxes = []protocol.Sandbox{}
	baseDesired.AgentRuns = []protocol.AgentRun{}
	baseDesired.PlacementAttempts = []protocol.PlacementAttempt{}
	baseDesired.ExecutionEpochs = []protocol.ExecutionEpoch{}
	baseDesired.WorkOrderLaunches = []protocol.WorkOrderLaunchIntent{}
	snapshot, err := reconciler.BaseImages.Reconcile(ctx, baseDesired)
	if err != nil {
		return protocol.ObservedSnapshot{}, err
	}
	observed := make([]protocol.ObservedSandboxExercise, 0, len(desired.SandboxExercises))
	seen := make(map[protocol.RandomID]struct{}, len(desired.SandboxExercises))
	for _, intent := range desired.SandboxExercises {
		if _, duplicate := seen[intent.ExerciseID]; duplicate {
			return protocol.ObservedSnapshot{}, fmt.Errorf("duplicate Sandbox exercise %s", intent.ExerciseID)
		}
		seen[intent.ExerciseID] = struct{}{}
		observation, err := reconciler.SandboxExercises.Exercise(ctx, intent)
		if err != nil {
			return protocol.ObservedSnapshot{}, fmt.Errorf("reconcile Sandbox exercise %s: %w", intent.ExerciseID, err)
		}
		observed = append(observed, observation)
	}
	snapshot.SandboxExercises = observed
	snapshot.AcceptedWorkOrderIDs = work.AcceptedWorkOrderIDs
	snapshot.Sandboxes = work.Sandboxes
	snapshot.AgentRuns = work.AgentRuns
	snapshot.PlacementAttempts = work.PlacementAttempts
	snapshot.ExecutionEpochs = work.ExecutionEpochs
	snapshot.WorkOrderExecutions = executions
	snapshot.SandboxInventory, err = reconciler.SandboxInventory.Collect(ctx)
	if err != nil {
		return protocol.ObservedSnapshot{}, fmt.Errorf("collect Host Sandbox inventory: %w", err)
	}
	return snapshot, nil
}
