package runner

import "context"

type SandboxSpec struct {
	ID       string
	DiskPath string
}

type Process interface {
	Stop(context.Context) error
}

type Runner interface {
	Start(context.Context, SandboxSpec) (Process, error)
}
