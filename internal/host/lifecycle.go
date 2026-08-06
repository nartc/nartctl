package host

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/nartc/nartctl/internal/protocol"
)

const (
	HostLifecycleFileName = "host-lifecycle.json"
	maximumLifecycleBytes = 64 * 1024
)

type lifecycleState struct {
	SchemaVersion int               `json:"schemaVersion"`
	BootID        protocol.RandomID `json:"bootId"`
	SessionID     protocol.RandomID `json:"sessionId"`
	Phase         string            `json:"phase"`
}

type Lifecycle struct {
	path      string
	bootID    protocol.RandomID
	sessionID protocol.RandomID
	Evidence  protocol.HostRestartEvidence
}

func BeginLifecycle(dataDirectory string, bootID protocol.RandomID) (*Lifecycle, error) {
	if !filepath.IsAbs(dataDirectory) || filepath.Clean(dataDirectory) == string(filepath.Separator) {
		return nil, errors.New("Host lifecycle data directory must be an absolute non-root path")
	}
	if bootID == "" {
		return nil, errors.New("Host lifecycle boot ID is missing")
	}
	path := filepath.Join(dataDirectory, HostLifecycleFileName)
	evidence := protocol.HostRestartEvidence{Classification: "unknown"}
	previous, err := readLifecycleState(path)
	if err == nil {
		previousBootID := previous.BootID
		evidence.PreviousBootID = &previousBootID
		switch {
		case previous.BootID == bootID:
			evidence.Classification = "same-host-boot"
		case previous.Phase == "clean":
			evidence.Classification = "clean-host-restart"
		default:
			evidence.Classification = "unclean-host-restart"
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	sessionID, err := newLifecycleSessionID()
	if err != nil {
		return nil, err
	}
	if err := writeLifecycleState(path, lifecycleState{
		SchemaVersion: 1,
		BootID:        bootID,
		SessionID:     sessionID,
		Phase:         "running",
	}); err != nil {
		return nil, err
	}
	return &Lifecycle{path: path, bootID: bootID, sessionID: sessionID, Evidence: evidence}, nil
}

func (lifecycle *Lifecycle) MarkClean() error {
	if lifecycle == nil || lifecycle.path == "" || lifecycle.bootID == "" || lifecycle.sessionID == "" {
		return errors.New("Host lifecycle session is incomplete")
	}
	state, err := readLifecycleState(lifecycle.path)
	if err != nil {
		return err
	}
	if state.BootID != lifecycle.bootID || state.SessionID != lifecycle.sessionID {
		return errors.New("Host lifecycle session was superseded")
	}
	if state.Phase == "clean" {
		return nil
	}
	state.Phase = "clean"
	return writeLifecycleState(lifecycle.path, state)
}

func readLifecycleState(path string) (lifecycleState, error) {
	file, err := os.Open(path)
	if err != nil {
		return lifecycleState{}, err
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, maximumLifecycleBytes+1))
	if err != nil {
		return lifecycleState{}, fmt.Errorf("read Host lifecycle state: %w", err)
	}
	if len(body) > maximumLifecycleBytes {
		return lifecycleState{}, fmt.Errorf("Host lifecycle state exceeds %d bytes", maximumLifecycleBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var state lifecycleState
	if err := decoder.Decode(&state); err != nil {
		return lifecycleState{}, fmt.Errorf("decode Host lifecycle state: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return lifecycleState{}, errors.New("Host lifecycle state contains trailing JSON values")
	}
	if state.SchemaVersion != 1 || state.BootID == "" || state.SessionID == "" ||
		(state.Phase != "running" && state.Phase != "clean") {
		return lifecycleState{}, errors.New("Host lifecycle state is incomplete or incompatible")
	}
	return state, nil
}

func writeLifecycleState(path string, state lifecycleState) error {
	body, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("encode Host lifecycle state: %w", err)
	}
	body = append(body, '\n')
	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, ".host-lifecycle-*")
	if err != nil {
		return fmt.Errorf("create temporary Host lifecycle state: %w", err)
	}
	temporaryPath := temporary.Name()
	temporaryClosed := false
	defer func() {
		if !temporaryClosed {
			_ = temporary.Close()
		}
		_ = os.Remove(temporaryPath)
	}()
	if err := temporary.Chmod(0o600); err != nil {
		return fmt.Errorf("protect Host lifecycle state: %w", err)
	}
	if _, err := temporary.Write(body); err != nil {
		return fmt.Errorf("write Host lifecycle state: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		return fmt.Errorf("sync Host lifecycle state: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close Host lifecycle state: %w", err)
	}
	temporaryClosed = true
	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("publish Host lifecycle state: %w", err)
	}
	return syncLifecycleDirectory(directory)
}

func syncLifecycleDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func newLifecycleSessionID() (protocol.RandomID, error) {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("generate Host lifecycle session ID: %w", err)
	}
	value[6] = (value[6] & 0x0f) | 0x40
	value[8] = (value[8] & 0x3f) | 0x80
	return protocol.RandomID(fmt.Sprintf(
		"%x-%x-%x-%x-%x",
		value[0:4],
		value[4:6],
		value[6:8],
		value[8:10],
		value[10:16],
	)), nil
}
