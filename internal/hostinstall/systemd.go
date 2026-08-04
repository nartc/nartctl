package hostinstall

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"time"

	"github.com/nartc/nartctl/internal/host"
)

const maximumSystemctlOutputBytes = 64 * 1024

type SystemdController struct {
	SystemctlPath    string
	Unit             string
	SocketPath       string
	HandshakeTimeout time.Duration
	PollInterval     time.Duration
}

func (controller SystemdController) Restart(ctx context.Context) error {
	return controller.runSystemctl(ctx, "restart")
}

func (controller SystemdController) Stop(ctx context.Context) error {
	return controller.runSystemctl(ctx, "stop")
}

func (controller SystemdController) Status(ctx context.Context) (host.Status, error) {
	if controller.HandshakeTimeout <= 0 || controller.PollInterval <= 0 {
		return host.Status{}, errors.New("systemd handshake timing must be positive")
	}
	statusCtx, cancel := context.WithTimeout(ctx, controller.HandshakeTimeout)
	defer cancel()
	var lastErr error
	for {
		queryCtx, queryCancel := context.WithTimeout(statusCtx, min(time.Second, controller.PollInterval*5))
		status, err := host.QueryStatus(queryCtx, controller.SocketPath)
		queryCancel()
		if err == nil {
			return status, nil
		}
		lastErr = err
		timer := time.NewTimer(controller.PollInterval)
		select {
		case <-statusCtx.Done():
			timer.Stop()
			return host.Status{}, fmt.Errorf("Host status handshake deadline exceeded: %w", lastErr)
		case <-timer.C:
		}
	}
}

func (controller SystemdController) runSystemctl(ctx context.Context, action string) error {
	if controller.SystemctlPath == "" || controller.Unit == "" {
		return errors.New("systemd controller is incomplete")
	}
	command := exec.CommandContext(ctx, controller.SystemctlPath, action, controller.Unit)
	command.Env = []string{"LANG=C", "PATH=/usr/sbin:/usr/bin:/sbin:/bin"}
	output := &boundedBuffer{maximum: maximumSystemctlOutputBytes}
	command.Stdout = output
	command.Stderr = output
	if err := command.Run(); err != nil {
		return fmt.Errorf("systemctl %s %s: %w: %s", action, controller.Unit, err, output.String())
	}
	return nil
}

type boundedBuffer struct {
	buffer  bytes.Buffer
	maximum int
	overrun bool
}

func (buffer *boundedBuffer) Write(value []byte) (int, error) {
	written := len(value)
	remaining := buffer.maximum - buffer.buffer.Len()
	if remaining > 0 {
		if len(value) > remaining {
			value = value[:remaining]
			buffer.overrun = true
		}
		_, _ = buffer.buffer.Write(value)
	} else {
		buffer.overrun = true
	}
	return written, nil
}

func (buffer *boundedBuffer) String() string {
	if buffer.overrun {
		return buffer.buffer.String() + " [output truncated]"
	}
	return buffer.buffer.String()
}
