package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// FileImageDiskBackend makes a full byte-for-byte copy. It deliberately avoids
// backing-file chains, so deleting the prepared source cannot invalidate an
// existing Sandbox.
type FileImageDiskBackend struct{}

func (FileImageDiskBackend) Clone(ctx context.Context, sourcePath, destinationPath string) (returnErr error) {
	if sourcePath == "" || destinationPath == "" {
		return errors.New("image clone paths must not be empty")
	}
	sourceAbsolute, err := filepath.Abs(sourcePath)
	if err != nil {
		return fmt.Errorf("resolve prepared image path: %w", err)
	}
	destinationAbsolute, err := filepath.Abs(destinationPath)
	if err != nil {
		return fmt.Errorf("resolve Sandbox disk path: %w", err)
	}
	if sourceAbsolute == destinationAbsolute {
		return errors.New("prepared image and Sandbox disk paths must differ")
	}

	source, err := os.Open(sourceAbsolute)
	if err != nil {
		return fmt.Errorf("open prepared image: %w", err)
	}
	defer func() {
		returnErr = errors.Join(returnErr, source.Close())
	}()
	info, err := source.Stat()
	if err != nil {
		return fmt.Errorf("inspect prepared image: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("prepared image is not a regular file: %s", sourceAbsolute)
	}

	destinationDir := filepath.Dir(destinationAbsolute)
	if err := os.MkdirAll(destinationDir, 0o700); err != nil {
		return fmt.Errorf("create Sandbox disk directory: %w", err)
	}
	if _, err := os.Lstat(destinationAbsolute); err == nil {
		return fmt.Errorf("Sandbox disk already exists: %s", destinationAbsolute)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect Sandbox disk destination: %w", err)
	}

	temporary, err := os.CreateTemp(destinationDir, ".nartctl-disk-*")
	if err != nil {
		return fmt.Errorf("create temporary Sandbox disk: %w", err)
	}
	temporaryPath := temporary.Name()
	temporaryClosed := false
	defer func() {
		if !temporaryClosed {
			returnErr = errors.Join(returnErr, temporary.Close())
		}
		if removeErr := os.Remove(temporaryPath); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			returnErr = errors.Join(returnErr, removeErr)
		}
	}()
	if err := temporary.Chmod(0o600); err != nil {
		return fmt.Errorf("protect temporary Sandbox disk: %w", err)
	}
	if err := copyWithContext(ctx, temporary, source); err != nil {
		return fmt.Errorf("copy prepared image: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		return fmt.Errorf("sync temporary Sandbox disk: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close temporary Sandbox disk: %w", err)
	}
	temporaryClosed = true

	// Link publishes without replacing a destination created by a concurrent
	// operation. The temporary file and final path then name the same standalone
	// inode until the temporary name is removed.
	if err := os.Link(temporaryPath, destinationAbsolute); err != nil {
		return fmt.Errorf("publish Sandbox disk: %w", err)
	}
	if err := os.Remove(temporaryPath); err != nil {
		return fmt.Errorf("remove temporary Sandbox disk name: %w", err)
	}
	if err := syncDirectory(destinationDir); err != nil {
		return fmt.Errorf("sync Sandbox disk directory: %w", err)
	}
	return nil
}

func copyWithContext(ctx context.Context, destination io.Writer, source io.Reader) error {
	buffer := make([]byte, 1024*1024)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		read, readErr := source.Read(buffer)
		if read > 0 {
			if _, writeErr := destination.Write(buffer[:read]); writeErr != nil {
				return writeErr
			}
		}
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}
