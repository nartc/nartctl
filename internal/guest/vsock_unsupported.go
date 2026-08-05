//go:build !linux

package guest

import (
	"context"
	"errors"
	"io"
)

func dialVsock(context.Context, uint32, uint32) (io.ReadWriteCloser, error) {
	return nil, errors.New("Guest vsock transport requires Linux")
}
