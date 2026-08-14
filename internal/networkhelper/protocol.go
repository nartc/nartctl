package networkhelper

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/nartc/nartctl/internal/sandboxnetwork"
)

const (
	SchemaVersion    = 1
	MaximumFrameSize = 8 * 1024
	maximumDetail    = 2 * 1024
)

type Operation string

const (
	OperationProbe   Operation = "probe"
	OperationSetup   Operation = "setup"
	OperationCleanup Operation = "cleanup"
)

type Request struct {
	SchemaVersion int       `json:"schemaVersion"`
	Operation     Operation `json:"operation"`
	SandboxID     string    `json:"sandboxId,omitempty"`
}

type Response struct {
	SchemaVersion int    `json:"schemaVersion"`
	Status        string `json:"status"`
	Detail        string `json:"detail"`
}

func (request Request) validate() error {
	if request.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported network-helper schemaVersion %d", request.SchemaVersion)
	}
	switch request.Operation {
	case OperationProbe:
		if request.SandboxID != "" {
			return errors.New("network-helper probe cannot name a Sandbox")
		}
	case OperationSetup, OperationCleanup:
		if _, err := sandboxnetwork.ForSandbox(request.SandboxID); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported network-helper operation %q", request.Operation)
	}
	return nil
}

func (response Response) validate() error {
	if response.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported network-helper response schemaVersion %d", response.SchemaVersion)
	}
	if response.Status != "ok" && response.Status != "error" {
		return fmt.Errorf("unsupported network-helper response status %q", response.Status)
	}
	if response.Detail == "" || len(response.Detail) > maximumDetail || strings.ContainsRune(response.Detail, '\x00') {
		return errors.New("network-helper response detail is empty, oversized, or contains NUL")
	}
	return nil
}

func decodeStrict[T any](reader io.Reader, target *T) error {
	contents, err := io.ReadAll(io.LimitReader(reader, MaximumFrameSize+1))
	if err != nil {
		return err
	}
	if len(contents) > MaximumFrameSize {
		return fmt.Errorf("network-helper frame exceeds %d bytes", MaximumFrameSize)
	}
	decoder := json.NewDecoder(bytes.NewReader(contents))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("network-helper frame contains trailing JSON values")
	}
	return nil
}

func boundedDetail(detail string) string {
	detail = strings.ReplaceAll(detail, "\x00", "")
	if len(detail) <= maximumDetail {
		return detail
	}
	return detail[:maximumDetail]
}
