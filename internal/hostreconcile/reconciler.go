// Package hostreconcile composes independent Host-owned desired-state
// reconcilers into one authenticated Host session snapshot.
package hostreconcile

import (
	"context"
	"errors"
	"fmt"

	"github.com/nartc/nartctl/internal/protocol"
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

type Reconciler struct {
	BaseImages       BaseImageReconciler
	SandboxExercises SandboxExerciseService
	SandboxInventory SandboxInventory
}

func (reconciler Reconciler) Reconcile(ctx context.Context, desired protocol.DesiredState) (protocol.ObservedSnapshot, error) {
	if reconciler.BaseImages == nil || reconciler.SandboxExercises == nil || reconciler.SandboxInventory == nil {
		return protocol.ObservedSnapshot{}, errors.New("Host reconciler dependencies are incomplete")
	}
	baseDesired := desired
	baseDesired.SandboxExercises = []protocol.SandboxExerciseIntent{}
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
	snapshot.SandboxInventory, err = reconciler.SandboxInventory.Collect(ctx)
	if err != nil {
		return protocol.ObservedSnapshot{}, fmt.Errorf("collect Host Sandbox inventory: %w", err)
	}
	return snapshot, nil
}
