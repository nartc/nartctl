// Package hostinventory collects the read-only Host-local evidence used by the
// Controller restart and restore handshake.
package hostinventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/nartc/nartctl/internal/imagebuilder"
	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/runner"
)

type RuntimeObserver interface {
	Observe(context.Context, string) (runner.Observation, error)
}

type Collector struct {
	DataDirectory    string
	RuntimeDirectory string
	Runtime          RuntimeObserver
}

func (collector Collector) Collect(ctx context.Context) ([]protocol.ObservedSandboxInventory, error) {
	if !safeAbsoluteDirectory(collector.DataDirectory) || !safeAbsoluteDirectory(collector.RuntimeDirectory) {
		return nil, errors.New("Host Sandbox inventory directories must be absolute non-root paths")
	}
	if collector.Runtime == nil {
		return nil, errors.New("Host Sandbox inventory runtime is missing")
	}

	diskRoot := filepath.Join(collector.DataDirectory, "sandboxes")
	runtimeRoot := filepath.Join(collector.RuntimeDirectory, "sandboxes")
	diskIDs, err := listSandboxIDs(diskRoot)
	if err != nil {
		return nil, fmt.Errorf("inspect Sandbox disk inventory: %w", err)
	}
	runtimeIDs, err := listSandboxIDs(runtimeRoot)
	if err != nil {
		return nil, fmt.Errorf("inspect Sandbox runtime inventory: %w", err)
	}
	ids := make(map[protocol.RandomID]struct{}, len(diskIDs)+len(runtimeIDs))
	for _, id := range diskIDs {
		ids[id] = struct{}{}
	}
	for _, id := range runtimeIDs {
		ids[id] = struct{}{}
	}
	ordered := make([]protocol.RandomID, 0, len(ids))
	for id := range ids {
		ordered = append(ordered, id)
	}
	sort.Slice(ordered, func(left, right int) bool { return ordered[left] < ordered[right] })

	inventory := make([]protocol.ObservedSandboxInventory, 0, len(ordered))
	for _, id := range ordered {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		entry := protocol.ObservedSandboxInventory{
			SandboxID: id,
			DiskState: "missing",
		}
		diskPath := filepath.Join(diskRoot, string(id), imagebuilder.DiskFileName)
		info, err := os.Lstat(diskPath)
		switch {
		case err == nil:
			if !info.Mode().IsRegular() || info.Size() <= 0 {
				return nil, fmt.Errorf("Sandbox %s disk is not a positive regular file", id)
			}
			size := uint64(info.Size())
			entry.DiskState = "present"
			entry.DiskSizeBytes = &size
		case errors.Is(err, os.ErrNotExist):
		default:
			return nil, fmt.Errorf("inspect Sandbox %s disk: %w", id, err)
		}

		observation, err := collector.Runtime.Observe(ctx, string(id))
		if err != nil {
			return nil, fmt.Errorf("observe Sandbox %s runtime: %w", id, err)
		}
		if observation.SandboxID != string(id) {
			return nil, fmt.Errorf("Sandbox %s runtime returned identity %s", id, observation.SandboxID)
		}
		entry.RuntimeState = string(observation.State)
		entry.RuntimeReason = observation.Reason
		if observation.Process != nil {
			if observation.Process.PID <= 0 {
				return nil, fmt.Errorf("Sandbox %s runtime returned an invalid process ID", id)
			}
			entry.Process = &protocol.HostProcessIdentity{
				PID:            uint64(observation.Process.PID),
				StartTimeTicks: observation.Process.StartTimeTicks,
				ExecutablePath: observation.Process.ExecutablePath,
			}
		}
		inventory = append(inventory, entry)
	}
	return inventory, nil
}

func safeAbsoluteDirectory(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) != string(filepath.Separator)
}

func listSandboxIDs(root string) ([]protocol.RandomID, error) {
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return []protocol.RandomID{}, nil
	}
	if err != nil {
		return nil, err
	}
	ids := make([]protocol.RandomID, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			return nil, fmt.Errorf("unexpected non-directory entry %q", entry.Name())
		}
		encoded, err := json.Marshal(entry.Name())
		if err != nil {
			return nil, err
		}
		var id protocol.RandomID
		if err := json.Unmarshal(encoded, &id); err != nil {
			return nil, fmt.Errorf("unrecognized Sandbox directory %q: %w", entry.Name(), err)
		}
		ids = append(ids, id)
	}
	return ids, nil
}
