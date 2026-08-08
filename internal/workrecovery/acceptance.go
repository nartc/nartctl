// Package workrecovery owns Host-local accepted WorkOrder identity and the
// narrow recovery authority derived from it.
package workrecovery

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/nartc/nartctl/internal/protocol"
)

const (
	AcceptanceFileName      = "accepted-work.json"
	AcceptanceSchemaVersion = 1
	maximumAcceptanceBytes  = 256 * 1024
)

// AcceptedState is the exact execution ownership a Host durably accepted. It
// deliberately excludes credentials and mutable Controller-only policy.
type AcceptedState struct {
	SchemaVersion int                                            `json:"schemaVersion"`
	WorkOrder     protocol.WorkOrder                             `json:"workOrder"`
	AgentRun      protocol.AgentRun                              `json:"agentRun"`
	Attempt       protocol.PlacementAttempt                      `json:"attempt"`
	Sandbox       protocol.Sandbox                               `json:"sandbox"`
	Epochs        []protocol.ExecutionEpoch                      `json:"epochs"`
	Repository    *protocol.RepositoryMaterializationObservation `json:"repository,omitempty"`
}

type AcceptanceStore interface {
	List() ([]AcceptedState, error)
	Save(AcceptedState) error
	Delete(protocol.RandomID) error
}

type FileAcceptanceStore struct {
	DataDirectory string
	HostID        protocol.RandomID
}

func (store FileAcceptanceStore) List() ([]AcceptedState, error) {
	if err := store.validate(); err != nil {
		return nil, err
	}
	root := filepath.Join(store.DataDirectory, "sandboxes")
	entries, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return []AcceptedState{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read accepted WorkOrder root: %w", err)
	}
	states := make([]AcceptedState, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			return nil, fmt.Errorf("unexpected non-directory Sandbox entry %q", entry.Name())
		}
		path := filepath.Join(root, entry.Name(), AcceptanceFileName)
		state, err := readAcceptedState(path, store.HostID)
		switch {
		case err == nil:
			if string(state.Sandbox.ID) != entry.Name() {
				return nil, fmt.Errorf("accepted WorkOrder identity does not match Sandbox directory %q", entry.Name())
			}
			states = append(states, state)
		case errors.Is(err, os.ErrNotExist):
		default:
			return nil, fmt.Errorf("read Sandbox %s accepted WorkOrder: %w", entry.Name(), err)
		}
	}
	sort.Slice(states, func(left, right int) bool {
		return states[left].Sandbox.ID < states[right].Sandbox.ID
	})
	return states, nil
}

func (store FileAcceptanceStore) Save(state AcceptedState) error {
	if err := store.validate(); err != nil {
		return err
	}
	if err := ValidateAcceptedState(state, store.HostID); err != nil {
		return err
	}
	directory := filepath.Join(store.DataDirectory, "sandboxes", string(state.Sandbox.ID))
	info, err := os.Lstat(directory)
	if err != nil {
		return fmt.Errorf("inspect accepted WorkOrder Sandbox directory: %w", err)
	}
	if !info.IsDir() {
		return errors.New("accepted WorkOrder Sandbox path is not a directory")
	}
	body, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode accepted WorkOrder: %w", err)
	}
	body = append(body, '\n')
	if len(body) > maximumAcceptanceBytes {
		return fmt.Errorf("accepted WorkOrder exceeds %d bytes", maximumAcceptanceBytes)
	}
	temporary, err := os.CreateTemp(directory, ".accepted-work-*")
	if err != nil {
		return fmt.Errorf("create accepted WorkOrder temporary file: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return fmt.Errorf("protect accepted WorkOrder temporary file: %w", err)
	}
	if _, err := temporary.Write(body); err != nil {
		temporary.Close()
		return fmt.Errorf("write accepted WorkOrder temporary file: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return fmt.Errorf("sync accepted WorkOrder temporary file: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close accepted WorkOrder temporary file: %w", err)
	}
	path := filepath.Join(directory, AcceptanceFileName)
	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("publish accepted WorkOrder: %w", err)
	}
	return syncDirectory(directory)
}

func (store FileAcceptanceStore) Delete(sandboxID protocol.RandomID) error {
	if err := store.validate(); err != nil {
		return err
	}
	if sandboxID == "" {
		return errors.New("accepted WorkOrder Sandbox ID is missing")
	}
	root := filepath.Join(store.DataDirectory, "sandboxes")
	directory := filepath.Join(root, string(sandboxID))
	if filepath.Dir(directory) != root {
		return errors.New("accepted WorkOrder Sandbox path escapes its root")
	}
	info, err := os.Lstat(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect discarded Sandbox directory: %w", err)
	}
	if !info.IsDir() {
		return errors.New("discarded Sandbox path is not a directory")
	}
	if err := os.RemoveAll(directory); err != nil {
		return fmt.Errorf("remove discarded Sandbox directory: %w", err)
	}
	if err := syncDirectory(root); err != nil {
		return fmt.Errorf("sync discarded Sandbox root: %w", err)
	}
	return nil
}

func (store FileAcceptanceStore) validate() error {
	if !filepath.IsAbs(store.DataDirectory) || filepath.Clean(store.DataDirectory) == string(filepath.Separator) {
		return errors.New("accepted WorkOrder data directory must be an absolute non-root path")
	}
	if store.HostID == "" {
		return errors.New("accepted WorkOrder Host ID is missing")
	}
	return nil
}

func readAcceptedState(path string, hostID protocol.RandomID) (AcceptedState, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return AcceptedState{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || info.Size() <= 0 || info.Size() > maximumAcceptanceBytes {
		return AcceptedState{}, errors.New("accepted WorkOrder is not a bounded private regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return AcceptedState{}, err
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, maximumAcceptanceBytes+1))
	if err != nil {
		return AcceptedState{}, fmt.Errorf("read accepted WorkOrder: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var state AcceptedState
	if err := decoder.Decode(&state); err != nil {
		return AcceptedState{}, fmt.Errorf("decode accepted WorkOrder: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return AcceptedState{}, errors.New("accepted WorkOrder contains trailing JSON values")
	}
	if err := ValidateAcceptedState(state, hostID); err != nil {
		return AcceptedState{}, err
	}
	return state, nil
}

func ValidateAcceptedState(state AcceptedState, hostID protocol.RandomID) error {
	if state.SchemaVersion != AcceptanceSchemaVersion {
		return fmt.Errorf("accepted WorkOrder schema is %d, expected %d", state.SchemaVersion, AcceptanceSchemaVersion)
	}
	if state.WorkOrder.Phase != "accepted" {
		return errors.New("Host-local WorkOrder is not accepted")
	}
	if state.WorkOrder.RecoveryPolicy != "continue-existing" && state.WorkOrder.RecoveryPolicy != "pause-for-review" {
		return fmt.Errorf("unsupported accepted WorkOrder recovery policy %q", state.WorkOrder.RecoveryPolicy)
	}
	if state.Sandbox.HostID != hostID || state.Attempt.HostID != hostID {
		return errors.New("accepted WorkOrder belongs to a different Host")
	}
	if state.Sandbox.TemplateRevisionID != state.WorkOrder.TemplateRevisionID {
		return errors.New("accepted WorkOrder and Sandbox Template revisions differ")
	}
	if state.Repository != nil {
		if state.Repository.RepositorySSHURL != state.WorkOrder.RepositorySSHURL ||
			state.Repository.BaseCommit != state.WorkOrder.BaseCommit ||
			state.Repository.BundleSizeBytes == 0 ||
			state.Repository.BundleSizeBytes > protocol.MaxRepositoryBundleBytes ||
			state.Repository.WorkspacePath != "/workspace" {
			return errors.New("accepted WorkOrder repository materialization identity is invalid")
		}
	}
	if err := protocol.ValidateExecutionOwnership(
		[]protocol.RandomID{state.WorkOrder.ID},
		[]protocol.Sandbox{state.Sandbox},
		[]protocol.AgentRun{state.AgentRun},
		[]protocol.PlacementAttempt{state.Attempt},
		state.Epochs,
	); err != nil {
		return fmt.Errorf("invalid accepted execution ownership: %w", err)
	}
	if len(state.Epochs) != len(state.Attempt.EpochIDs) {
		return errors.New("accepted WorkOrder epoch history is incomplete")
	}
	seenFences := make(map[protocol.RandomID]struct{}, len(state.Epochs))
	for index, epoch := range state.Epochs {
		if epoch.ID != state.Attempt.EpochIDs[index] {
			return errors.New("accepted WorkOrder epoch order differs from attempt ownership")
		}
		if _, duplicate := seenFences[epoch.FencingToken]; duplicate {
			return fmt.Errorf("accepted WorkOrder repeats fencing token %s", epoch.FencingToken)
		}
		seenFences[epoch.FencingToken] = struct{}{}
		if index == 0 {
			if epoch.MintedBy != "controller" || epoch.ParentEpochID != nil {
				return errors.New("accepted WorkOrder initial epoch was not Controller-minted")
			}
			continue
		}
		previous := state.Epochs[index-1]
		if epoch.MintedBy != "host-recovery" || epoch.ParentEpochID == nil || *epoch.ParentEpochID != previous.ID {
			return errors.New("accepted WorkOrder recovery epoch chain is invalid")
		}
	}
	return nil
}

func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}
