//go:build darwin

package host

import (
	"fmt"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

func probeSystemMetrics(dataDir string) (systemMetrics, error) {
	totalMemory, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return systemMetrics{}, fmt.Errorf("inspect installed memory: %w", err)
	}
	var filesystem unix.Statfs_t
	if err := unix.Statfs(dataDir, &filesystem); err != nil {
		return systemMetrics{}, fmt.Errorf("inspect data filesystem: %w", err)
	}
	return systemMetrics{
		logicalCPUs:      uint64(runtime.NumCPU()),
		totalMemoryBytes: totalMemory,
		totalDiskBytes:   filesystem.Blocks * uint64(filesystem.Bsize),
		freeDiskBytes:    filesystem.Bavail * uint64(filesystem.Bsize),
	}, nil
}

func probeDataDirectoryAccess(dataDir string) error {
	info, err := os.Stat(dataDir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("not a directory")
	}
	return unix.Access(dataDir, unix.R_OK|unix.W_OK|unix.X_OK)
}
