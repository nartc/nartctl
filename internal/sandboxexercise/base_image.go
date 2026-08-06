package sandboxexercise

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/nartc/nartctl/internal/imagebuilder"
	"github.com/nartc/nartctl/internal/protocol"
)

type InstalledBaseImageResolver struct {
	DataDirectory string
}

func (resolver InstalledBaseImageResolver) Resolve(_ context.Context, intent protocol.SandboxExerciseIntent, installed InstalledIdentity) (string, error) {
	if !filepath.IsAbs(resolver.DataDirectory) || resolver.DataDirectory == string(filepath.Separator) {
		return "", errors.New("base-image resolver data directory must be an absolute non-root path")
	}
	if !baseImageIDPattern.MatchString(intent.BaseImageID) {
		return "", errors.New("base-image compatibility ID is invalid")
	}
	const bytesPerGiB = uint64(1024 * 1024 * 1024)
	if intent.Resources.DiskGiB > uint64(math.MaxInt64)/bytesPerGiB {
		return "", errors.New("Sandbox exercise disk size exceeds the supported range")
	}
	directory := filepath.Join(resolver.DataDirectory, "images", "base", intent.BaseImageID)
	info, err := os.Lstat(directory)
	if err != nil {
		return "", fmt.Errorf("inspect base-image directory: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0o700 {
		return "", errors.New("base-image directory is not a private real directory")
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return "", fmt.Errorf("list base-image directory: %w", err)
	}
	if len(entries) != 2 {
		return "", fmt.Errorf("base-image directory contains %d entries, expected 2", len(entries))
	}
	manifest, err := imagebuilder.ReadManifest(filepath.Join(directory, imagebuilder.ManifestFileName))
	if err != nil {
		return "", err
	}
	wantDiskBytes := int64(intent.Resources.DiskGiB * bytesPerGiB)
	if manifest.SchemaVersion != imagebuilder.ManifestSchemaVersion ||
		manifest.Format != imagebuilder.ImageFormat ||
		manifest.Platform != intent.Platform ||
		manifest.Architecture != "amd64" ||
		manifest.Guest.Version != intent.GuestVersion ||
		manifest.Guest.Version != installed.Version ||
		manifest.Guest.Commit != installed.Commit ||
		manifest.Guest.ProtocolVersion != installed.ProtocolVersion ||
		manifest.Builder.Version != installed.Version ||
		manifest.Builder.Commit != installed.Commit ||
		manifest.Builder.Name != "nartctl-image-builder" ||
		manifest.Builder.OS != "linux" ||
		manifest.Builder.Arch != "amd64" ||
		manifest.Disk.FileName != imagebuilder.DiskFileName ||
		manifest.Disk.FileSystem != "ext4" ||
		manifest.Disk.Size != wantDiskBytes ||
		manifest.Disk.Digest != string(intent.DiskDigest) {
		return "", errors.New("base-image manifest does not match the Sandbox exercise identity")
	}
	diskPath := filepath.Join(directory, imagebuilder.DiskFileName)
	if err := imagebuilder.VerifyDisk(diskPath, manifest.Disk); err != nil {
		return "", err
	}
	return diskPath, nil
}
