//go:build linux

package guest

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

func InitializePID1() error {
	if os.Getpid() != 1 {
		return nil
	}
	mounts := []struct {
		target string
		source string
		kind   string
		flags  uintptr
		data   string
	}{
		{target: "/proc", source: "proc", kind: "proc", flags: syscall.MS_NOSUID | syscall.MS_NOEXEC | syscall.MS_NODEV},
		{target: "/sys", source: "sysfs", kind: "sysfs", flags: syscall.MS_NOSUID | syscall.MS_NOEXEC | syscall.MS_NODEV},
		{target: "/dev", source: "devtmpfs", kind: "devtmpfs", flags: syscall.MS_NOSUID},
		{target: "/dev/pts", source: "devpts", kind: "devpts", flags: syscall.MS_NOSUID | syscall.MS_NOEXEC},
		{target: "/run", source: "tmpfs", kind: "tmpfs", flags: syscall.MS_NOSUID | syscall.MS_NODEV, data: "mode=0755"},
	}
	for _, mount := range mounts {
		if err := os.MkdirAll(mount.target, 0o755); err != nil {
			return fmt.Errorf("create Guest mountpoint %s: %w", mount.target, err)
		}
		if err := syscall.Mount(mount.source, mount.target, mount.kind, mount.flags, mount.data); err != nil && !errors.Is(err, syscall.EBUSY) {
			return fmt.Errorf("mount Guest %s: %w", mount.target, err)
		}
	}
	return nil
}
