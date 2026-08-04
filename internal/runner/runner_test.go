package runner

import (
	"context"
	"testing"
)

type fakeProcess struct {
	stopped bool
}

func (process *fakeProcess) Stop(context.Context) error {
	process.stopped = true
	return nil
}

type fakeRunner struct {
	process *fakeProcess
}

func (runner fakeRunner) Start(context.Context, SandboxSpec) (Process, error) {
	return runner.process, nil
}

func TestRunnerSeamUsesATestOnlyFake(t *testing.T) {
	t.Parallel()

	process := &fakeProcess{}
	runner := fakeRunner{process: process}
	running, err := runner.Start(context.Background(), SandboxSpec{ID: "sandbox-test", DiskPath: "/tmp/disk"})
	if err != nil {
		t.Fatal(err)
	}
	if err := running.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !process.stopped {
		t.Fatal("fake process did not observe Stop")
	}
}
