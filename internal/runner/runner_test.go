package runner

import (
	"context"
	"testing"
)

type fakeRuntime struct {
	observation Observation
	destroyed   bool
}

func (runtime *fakeRuntime) Create(context.Context, SandboxSpec) (Observation, error) {
	return runtime.observation, nil
}

func (runtime *fakeRuntime) Observe(context.Context, string) (Observation, error) {
	return runtime.observation, nil
}

func (runtime *fakeRuntime) ColdBoot(context.Context, SandboxSpec) (Observation, error) {
	return runtime.observation, nil
}

func (runtime *fakeRuntime) Destroy(context.Context, string) error {
	runtime.destroyed = true
	return nil
}

func TestPlatformRuntimeSeamUsesATestOnlyFake(t *testing.T) {
	t.Parallel()

	want := Observation{SandboxID: "sandbox-test", State: RuntimeRunning, Reason: "created"}
	runtime := &fakeRuntime{observation: want}
	got, err := runtime.Create(context.Background(), SandboxSpec{ID: "sandbox-test"})
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("observation = %#v, want %#v", got, want)
	}
	if err := runtime.Destroy(context.Background(), "sandbox-test"); err != nil {
		t.Fatal(err)
	}
	if !runtime.destroyed {
		t.Fatal("fake runtime did not observe destroy")
	}
}
