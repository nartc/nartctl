package workexecution

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"

	"github.com/nartc/nartctl/internal/protocol"
)

const (
	resultFileName     = "work-order-result.json"
	maximumResultBytes = 1024 * 1024
)

type persistedResult struct {
	SchemaVersion int                                 `json:"schemaVersion"`
	Intent        protocol.WorkOrderLaunchIntent      `json:"intent"`
	Observation   protocol.ObservedWorkOrderExecution `json:"observation"`
}

func readResult(path string, intent protocol.WorkOrderLaunchIntent) (protocol.ObservedWorkOrderExecution, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return protocol.ObservedWorkOrderExecution{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || info.Size() <= 0 || info.Size() > maximumResultBytes {
		return protocol.ObservedWorkOrderExecution{}, errors.New("WorkOrder result is not a bounded private regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return protocol.ObservedWorkOrderExecution{}, err
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, maximumResultBytes+1))
	if err != nil {
		return protocol.ObservedWorkOrderExecution{}, fmt.Errorf("read WorkOrder result: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var result persistedResult
	if err := decoder.Decode(&result); err != nil {
		return protocol.ObservedWorkOrderExecution{}, fmt.Errorf("decode WorkOrder result: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return protocol.ObservedWorkOrderExecution{}, errors.New("WorkOrder result contains trailing JSON values")
	}
	if result.SchemaVersion != 1 || !reflect.DeepEqual(result.Intent, intent) ||
		result.Observation.WorkOrderID != intent.WorkOrderID || result.Observation.SandboxID != intent.SandboxID {
		return protocol.ObservedWorkOrderExecution{}, errors.New("WorkOrder result identity does not match its immutable launch")
	}
	return result.Observation, nil
}

func writeResult(path string, intent protocol.WorkOrderLaunchIntent, observation protocol.ObservedWorkOrderExecution) error {
	body, err := json.Marshal(persistedResult{SchemaVersion: 1, Intent: intent, Observation: observation})
	if err != nil {
		return fmt.Errorf("encode WorkOrder result: %w", err)
	}
	body = append(body, '\n')
	if len(body) > maximumResultBytes {
		return fmt.Errorf("WorkOrder result exceeds %d bytes", maximumResultBytes)
	}
	directory := filepath.Dir(path)
	temporary, err := os.CreateTemp(directory, ".work-order-result-*")
	if err != nil {
		return fmt.Errorf("create WorkOrder result temporary file: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if err := temporary.Chmod(0o600); err != nil {
		temporary.Close()
		return err
	}
	if _, err := temporary.Write(body); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("publish WorkOrder result: %w", err)
	}
	directoryHandle, err := os.Open(directory)
	if err != nil {
		return err
	}
	defer directoryHandle.Close()
	return directoryHandle.Sync()
}
