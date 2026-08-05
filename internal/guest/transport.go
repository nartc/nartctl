package guest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"

	"github.com/nartc/nartctl/internal/protocol"
)

func FirecrackerVsockSocketPath(basePath string, port uint32) string {
	return basePath + "_" + strconv.FormatUint(uint64(port), 10)
}

func Dial(ctx context.Context, target string) (io.ReadWriteCloser, error) {
	if strings.HasPrefix(target, "unix:") {
		return (&net.Dialer{}).DialContext(ctx, "unix", strings.TrimPrefix(target, "unix:"))
	}
	if strings.HasPrefix(target, "vsock:") {
		parts := strings.Split(strings.TrimPrefix(target, "vsock:"), ":")
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid Guest vsock target %q", target)
		}
		cid, err := strconv.ParseUint(parts[0], 10, 32)
		if err != nil {
			return nil, fmt.Errorf("parse Guest vsock CID: %w", err)
		}
		port, err := strconv.ParseUint(parts[1], 10, 32)
		if err != nil {
			return nil, fmt.Errorf("parse Guest vsock port: %w", err)
		}
		if port == 0 {
			return nil, errors.New("Guest vsock port must be positive")
		}
		return dialVsock(ctx, uint32(cid), uint32(port))
	}
	return nil, fmt.Errorf("unsupported Guest dial target %q", target)
}

func jsonForValidation(message any) ([]byte, error) {
	encoded, err := json.Marshal(message)
	if err != nil {
		return nil, err
	}
	if len(encoded) > protocol.MaxEncodedMessageBytes {
		return nil, errors.New("encoded Guest message is too large")
	}
	return encoded, nil
}

func LoadBootID(path string) (protocol.RandomID, error) {
	encoded, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return parseRandomID(strings.TrimSpace(string(encoded)))
}

func parseRandomID(value string) (protocol.RandomID, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	var id protocol.RandomID
	if err := json.Unmarshal(encoded, &id); err != nil {
		return "", err
	}
	return id, nil
}
