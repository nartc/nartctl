//go:build linux

package host

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func probeSystemMetrics(dataDir string) (systemMetrics, error) {
	totalMemory, availableMemory, err := readLinuxMemory()
	if err != nil {
		return systemMetrics{}, err
	}
	var filesystem unix.Statfs_t
	if err := unix.Statfs(dataDir, &filesystem); err != nil {
		return systemMetrics{}, fmt.Errorf("inspect data filesystem: %w", err)
	}
	available := availableMemory
	return systemMetrics{
		logicalCPUs:          uint64(runtime.NumCPU()),
		totalMemoryBytes:     totalMemory,
		availableMemoryBytes: &available,
		totalDiskBytes:       filesystem.Blocks * uint64(filesystem.Bsize),
		freeDiskBytes:        filesystem.Bavail * uint64(filesystem.Bsize),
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

func readLinuxMemory() (uint64, uint64, error) {
	file, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0, fmt.Errorf("open /proc/meminfo: %w", err)
	}
	defer file.Close()
	var totalKiB uint64
	var availableKiB uint64
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		value, parseErr := strconv.ParseUint(fields[1], 10, 64)
		if parseErr != nil {
			return 0, 0, fmt.Errorf("parse /proc/meminfo: %w", parseErr)
		}
		switch fields[0] {
		case "MemTotal:":
			totalKiB = value
		case "MemAvailable:":
			availableKiB = value
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, 0, fmt.Errorf("read /proc/meminfo: %w", err)
	}
	if totalKiB == 0 || availableKiB == 0 {
		return 0, 0, fmt.Errorf("/proc/meminfo is missing total or available memory")
	}
	return totalKiB * 1024, availableKiB * 1024, nil
}
