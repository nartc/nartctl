package workexecution

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"

	"github.com/nartc/nartctl/internal/imagebuilder"
	"github.com/nartc/nartctl/internal/protocol"
)

var baseImageIDPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

type InstalledIdentity struct {
	Version         string
	Commit          string
	ProtocolVersion int
}

type baseImageLaunchRejection struct {
	detail string
}

func (rejection baseImageLaunchRejection) Error() string {
	return rejection.detail
}

type BaseImageResolver interface {
	Resolve(protocol.WorkOrderLaunchIntent, InstalledIdentity) (string, error)
}

type InstalledBaseImageResolver struct {
	DataDirectory string
}

func (resolver InstalledBaseImageResolver) Resolve(intent protocol.WorkOrderLaunchIntent, installed InstalledIdentity) (string, error) {
	if !filepath.IsAbs(resolver.DataDirectory) || filepath.Clean(resolver.DataDirectory) == string(filepath.Separator) {
		return "", errors.New("WorkOrder base-image data directory must be an absolute non-root path")
	}
	if !baseImageIDPattern.MatchString(intent.BaseImageID) {
		return "", baseImageLaunchRejection{detail: "WorkOrder base-image compatibility ID is invalid"}
	}
	const bytesPerGiB = uint64(1024 * 1024 * 1024)
	if intent.Resources.DiskGiB > uint64(math.MaxInt64)/bytesPerGiB {
		return "", baseImageLaunchRejection{detail: "WorkOrder disk size exceeds the supported range"}
	}
	directory := filepath.Join(resolver.DataDirectory, "images", "base", intent.BaseImageID)
	info, err := os.Lstat(directory)
	if err != nil {
		return "", fmt.Errorf("inspect WorkOrder base-image directory: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0o700 {
		return "", errors.New("WorkOrder base-image directory is not a private real directory")
	}
	manifest, err := imagebuilder.ReadManifest(filepath.Join(directory, imagebuilder.ManifestFileName))
	if err != nil {
		return "", err
	}
	wantDiskBytes := int64(intent.Resources.DiskGiB * bytesPerGiB)
	if manifest.SchemaVersion != imagebuilder.ManifestSchemaVersion || manifest.Format != imagebuilder.ImageFormat ||
		manifest.Platform != intent.Platform || manifest.Architecture != "amd64" ||
		manifest.Guest.Version != intent.GuestVersion || manifest.Guest.Version != installed.Version ||
		manifest.Guest.Commit != installed.Commit || manifest.Guest.ProtocolVersion != installed.ProtocolVersion ||
		manifest.Builder.Version != installed.Version || manifest.Builder.Commit != installed.Commit ||
		manifest.Builder.Name != "nartctl-image-builder" || manifest.Builder.OS != "linux" || manifest.Builder.Arch != "amd64" ||
		manifest.Disk.FileName != imagebuilder.DiskFileName || manifest.Disk.FileSystem != "ext4" ||
		manifest.Disk.Size != wantDiskBytes || manifest.Disk.Digest != string(intent.DiskDigest) {
		return "", baseImageLaunchRejection{detail: "base-image manifest does not match the WorkOrder launch identity"}
	}
	diskPath := filepath.Join(directory, imagebuilder.DiskFileName)
	if err := imagebuilder.VerifyDisk(diskPath, manifest.Disk); err != nil {
		return "", err
	}
	return diskPath, nil
}
