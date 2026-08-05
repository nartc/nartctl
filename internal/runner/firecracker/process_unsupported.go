//go:build !linux

package firecracker

import (
	"context"
	"errors"

	"github.com/nartc/nartctl/internal/runner"
)

type unsupportedProcessManager struct{}

func NewOSProcessManager() ProcessManager { return unsupportedProcessManager{} }

func (unsupportedProcessManager) Start(context.Context, ProcessStart) (runner.ProcessIdentity, error) {
	return runner.ProcessIdentity{}, errors.New("Firecracker process supervision requires Linux")
}

func (unsupportedProcessManager) Inspect(context.Context, runner.ProcessIdentity) (ProcessStatus, error) {
	return "", errors.New("Firecracker process supervision requires Linux")
}

func (unsupportedProcessManager) Stop(context.Context, runner.ProcessIdentity) error {
	return errors.New("Firecracker process supervision requires Linux")
}
