//go:build linux

package firecracker

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nartc/nartctl/internal/runner"
)

type OSProcessManager struct{}

func NewOSProcessManager() ProcessManager { return OSProcessManager{} }

func (OSProcessManager) Start(_ context.Context, input ProcessStart) (runner.ProcessIdentity, error) {
	console, err := os.OpenFile(input.ConsolePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return runner.ProcessIdentity{}, err
	}
	command := exec.Command(input.Executable, "--api-sock", input.APISocketPath, "--id", input.SandboxID)
	command.Stdout = console
	command.Stderr = console
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := command.Start(); err != nil {
		console.Close()
		return runner.ProcessIdentity{}, err
	}
	identity, err := readProcessIdentity(command.Process.Pid)
	if err != nil {
		_ = command.Process.Kill()
		_ = command.Wait()
		_ = console.Close()
		return runner.ProcessIdentity{}, err
	}
	go func() {
		_ = command.Wait()
		_ = console.Close()
	}()
	return identity, nil
}

func (OSProcessManager) Inspect(_ context.Context, expected runner.ProcessIdentity) (ProcessStatus, error) {
	actual, err := readProcessIdentity(expected.PID)
	if errors.Is(err, os.ErrNotExist) {
		return ProcessAbsent, nil
	}
	if err != nil {
		return "", err
	}
	if actual.StartTimeTicks != expected.StartTimeTicks || filepath.Clean(actual.ExecutablePath) != filepath.Clean(expected.ExecutablePath) {
		return ProcessIdentityMismatch, nil
	}
	return ProcessAlive, nil
}

func (manager OSProcessManager) Stop(ctx context.Context, expected runner.ProcessIdentity) error {
	status, err := manager.Inspect(ctx, expected)
	if err != nil || status != ProcessAlive {
		return err
	}
	if err := syscall.Kill(-expected.PID, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		status, err := manager.Inspect(ctx, expected)
		if err != nil {
			return err
		}
		if status != ProcessAlive {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			if err := syscall.Kill(-expected.PID, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
				return err
			}
			return nil
		case <-ticker.C:
		}
	}
}

func readProcessIdentity(pid int) (runner.ProcessIdentity, error) {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return runner.ProcessIdentity{}, err
	}
	closing := strings.LastIndex(string(stat), ") ")
	if closing < 0 {
		return runner.ProcessIdentity{}, errors.New("unexpected /proc process stat shape")
	}
	fields := strings.Fields(string(stat)[closing+2:])
	if len(fields) <= 19 {
		return runner.ProcessIdentity{}, errors.New("incomplete /proc process stat")
	}
	startTime, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil {
		return runner.ProcessIdentity{}, fmt.Errorf("parse process start time: %w", err)
	}
	executable, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return runner.ProcessIdentity{}, err
	}
	return runner.ProcessIdentity{PID: pid, StartTimeTicks: startTime, ExecutablePath: executable}, nil
}
