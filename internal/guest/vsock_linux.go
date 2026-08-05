//go:build linux

package guest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"golang.org/x/sys/unix"
)

func dialVsock(ctx context.Context, cid, port uint32) (io.ReadWriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fd, err := unix.Socket(unix.AF_VSOCK, unix.SOCK_STREAM|unix.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("create Guest vsock: %w", err)
	}
	if err := unix.Connect(fd, &unix.SockaddrVM{CID: cid, Port: port}); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("connect Guest vsock: %w", err)
	}
	file := os.NewFile(uintptr(fd), "nartctl-guest-vsock")
	if file == nil {
		_ = unix.Close(fd)
		return nil, errors.New("wrap Guest vsock file descriptor")
	}
	return file, nil
}
