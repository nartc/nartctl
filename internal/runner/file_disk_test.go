package runner

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileImageDiskCloneSurvivesPreparedSourceDeletion(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	sourcePath := filepath.Join(root, "images", "prepared", "disk.raw")
	destinationPath := filepath.Join(root, "sandboxes", "sandbox-one", "disk.raw")
	if err := os.MkdirAll(filepath.Dir(sourcePath), 0o700); err != nil {
		t.Fatal(err)
	}
	want := bytes.Repeat([]byte("standalone-sandbox-disk\n"), 2048)
	if err := os.WriteFile(sourcePath, want, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := (FileImageDiskBackend{}).Clone(context.Background(), sourcePath, destinationPath); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Dir(sourcePath)); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(destinationPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("Sandbox disk changed after prepared source deletion")
	}
	info, err := os.Stat(destinationPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("Sandbox disk mode = %o, want 600", info.Mode().Perm())
	}
}

func TestFileImageDiskCloneDoesNotReplaceExistingDestination(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	sourcePath := filepath.Join(root, "prepared.raw")
	destinationPath := filepath.Join(root, "sandbox.raw")
	if err := os.WriteFile(sourcePath, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destinationPath, []byte("retained"), 0o600); err != nil {
		t.Fatal(err)
	}

	err := (FileImageDiskBackend{}).Clone(context.Background(), sourcePath, destinationPath)
	if err == nil {
		t.Fatal("existing Sandbox disk was replaced")
	}
	got, readErr := os.ReadFile(destinationPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != "retained" {
		t.Fatalf("existing Sandbox disk = %q, want retained", got)
	}
}

func TestFileImageDiskCloneCancellationLeavesNoPublishedDisk(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	sourcePath := filepath.Join(root, "prepared.raw")
	destinationPath := filepath.Join(root, "sandbox", "disk.raw")
	if err := os.WriteFile(sourcePath, bytes.Repeat([]byte("x"), 2*1024*1024), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := (FileImageDiskBackend{}).Clone(ctx, sourcePath, destinationPath)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("clone error = %v, want context cancellation", err)
	}
	if _, statErr := os.Stat(destinationPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("cancelled clone published a Sandbox disk: %v", statErr)
	}
}
