package imagebuilder

import (
	"archive/tar"
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nartc/nartctl/internal/release"
)

const (
	MaximumRequestBytes     = 64 * 1024
	MaximumGuestBytes       = 256 * 1024 * 1024
	MaximumRootFSEntries    = 1_000_000
	MaximumRootFSBytes      = 32 * 1024 * 1024 * 1024
	MaximumArchivePathBytes = 4096
	MaximumToolOutputBytes  = 64 * 1024
	defaultMkfsExt4Path     = "/usr/sbin/mkfs.ext4"
	defaultE2FSCKPath       = "/usr/sbin/e2fsck"
)

type Tools interface {
	MakeExt4(context.Context, string, string) error
	CheckExt4(context.Context, string) error
}

type SystemTools struct {
	MkfsExt4Path string
	E2FSCKPath   string
}

type Input struct {
	Request         Request
	Builder         BuilderIdentity
	RootFSTarPath   string
	GuestBinaryPath string
	OutputDirectory string
}

type Builder struct {
	Tools Tools
}

type archiveEntryMetadata struct {
	name      string
	mode      fs.FileMode
	uid       int
	gid       int
	modTime   time.Time
	directory bool
}

func ReadRequest(path string) (Request, error) {
	file, err := os.Open(path)
	if err != nil {
		return Request{}, fmt.Errorf("open image-build request: %w", err)
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, MaximumRequestBytes+1))
	if err != nil {
		return Request{}, fmt.Errorf("read image-build request: %w", err)
	}
	if len(body) > MaximumRequestBytes {
		return Request{}, fmt.Errorf("image-build request exceeds %d bytes", MaximumRequestBytes)
	}
	var request Request
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return Request{}, fmt.Errorf("decode image-build request: %w", err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return Request{}, fmt.Errorf("decode image-build request: %w", err)
	}
	if err := ValidateRequest(request); err != nil {
		return Request{}, err
	}
	return request, nil
}

func (builder Builder) Build(ctx context.Context, input Input) (Manifest, error) {
	if builder.Tools == nil {
		return Manifest{}, errors.New("image-builder tools are required")
	}
	if err := ValidateRequest(input.Request); err != nil {
		return Manifest{}, err
	}
	if err := ValidateBuilderIdentity(input.Builder); err != nil {
		return Manifest{}, err
	}
	if input.Builder.Arch != input.Request.Architecture {
		return Manifest{}, fmt.Errorf(
			"builder architecture %q does not match request architecture %q",
			input.Builder.Arch,
			input.Request.Architecture,
		)
	}
	if err := validateOutputDirectory(input.OutputDirectory); err != nil {
		return Manifest{}, err
	}
	guestMetadata, err := inspectGuest(input.GuestBinaryPath)
	if err != nil {
		return Manifest{}, err
	}
	expectedGuest := ExpectedGuestMetadata(input.Request)
	if guestMetadata != expectedGuest {
		return Manifest{}, fmt.Errorf("Guest metadata mismatch: expected %+v, received %+v", expectedGuest, guestMetadata)
	}

	workDirectory, err := os.MkdirTemp("", "nartctl-image-builder.")
	if err != nil {
		return Manifest{}, fmt.Errorf("create private image-builder work directory: %w", err)
	}
	defer os.RemoveAll(workDirectory)
	if err := os.Chmod(workDirectory, 0o700); err != nil {
		return Manifest{}, fmt.Errorf("secure image-builder work directory: %w", err)
	}
	rootfsDirectory := filepath.Join(workDirectory, "rootfs")
	if err := os.Mkdir(rootfsDirectory, 0o700); err != nil {
		return Manifest{}, fmt.Errorf("create rootfs work directory: %w", err)
	}
	rootfsIdentity, err := extractRootFS(input.RootFSTarPath, rootfsDirectory)
	if err != nil {
		return Manifest{}, err
	}
	if err := installMinimumBootFiles(rootfsDirectory, input.GuestBinaryPath); err != nil {
		return Manifest{}, err
	}

	partialDiskPath := filepath.Join(input.OutputDirectory, ".disk.raw.partial")
	diskPath := filepath.Join(input.OutputDirectory, DiskFileName)
	manifestPath := filepath.Join(input.OutputDirectory, ManifestFileName)
	partialManifestPath := filepath.Join(input.OutputDirectory, ".manifest.json.partial")
	defer func() {
		_ = os.Remove(partialDiskPath)
		_ = os.Remove(partialManifestPath)
	}()
	disk, err := os.OpenFile(partialDiskPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return Manifest{}, fmt.Errorf("create partial base disk: %w", err)
	}
	if err := disk.Truncate(input.Request.DiskSizeBytes); err != nil {
		disk.Close()
		return Manifest{}, fmt.Errorf("size partial base disk: %w", err)
	}
	if err := disk.Close(); err != nil {
		return Manifest{}, fmt.Errorf("close partial base disk: %w", err)
	}
	if err := builder.Tools.MakeExt4(ctx, rootfsDirectory, partialDiskPath); err != nil {
		return Manifest{}, fmt.Errorf("create ext4 base disk: %w", err)
	}
	if err := builder.Tools.CheckExt4(ctx, partialDiskPath); err != nil {
		return Manifest{}, fmt.Errorf("check ext4 base disk: %w", err)
	}
	diskIdentity, err := inspectDisk(partialDiskPath, input.Request.DiskSizeBytes)
	if err != nil {
		return Manifest{}, err
	}
	manifest := Manifest{
		SchemaVersion:   ManifestSchemaVersion,
		Format:          ImageFormat,
		BaseImageDigest: input.Request.BaseImageDigest,
		Platform:        input.Request.Platform,
		Architecture:    input.Request.Architecture,
		Builder:         input.Builder,
		Guest: GuestIdentity{
			Version:         input.Request.GuestVersion,
			Commit:          input.Request.GuestCommit,
			ProtocolVersion: input.Request.GuestProtocolVersion,
		},
		RootFS: rootfsIdentity,
		Disk:   diskIdentity,
	}
	if err := ValidateManifest(manifest, input.Request, input.Builder); err != nil {
		return Manifest{}, fmt.Errorf("validate generated base-image manifest: %w", err)
	}
	if err := writeManifest(partialManifestPath, manifest); err != nil {
		return Manifest{}, err
	}
	if err := os.Rename(partialDiskPath, diskPath); err != nil {
		return Manifest{}, fmt.Errorf("publish base disk: %w", err)
	}
	if err := os.Rename(partialManifestPath, manifestPath); err != nil {
		_ = os.Remove(diskPath)
		return Manifest{}, fmt.Errorf("publish base-image manifest: %w", err)
	}
	if err := syncDirectory(input.OutputDirectory); err != nil {
		_ = os.Remove(diskPath)
		_ = os.Remove(manifestPath)
		return Manifest{}, err
	}
	return manifest, nil
}

func ReadManifest(path string) (Manifest, error) {
	file, err := os.Open(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("open base-image manifest: %w", err)
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, MaximumRequestBytes+1))
	if err != nil {
		return Manifest{}, fmt.Errorf("read base-image manifest: %w", err)
	}
	if len(body) > MaximumRequestBytes {
		return Manifest{}, fmt.Errorf("base-image manifest exceeds %d bytes", MaximumRequestBytes)
	}
	var manifest Manifest
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{}, fmt.Errorf("decode base-image manifest: %w", err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return Manifest{}, fmt.Errorf("decode base-image manifest: %w", err)
	}
	return manifest, nil
}

func VerifyDisk(path string, expected DiskIdentity) error {
	actual, err := inspectDisk(path, expected.Size)
	if err != nil {
		return err
	}
	if actual != expected {
		return fmt.Errorf("base-disk identity mismatch: expected %+v, received %+v", expected, actual)
	}
	return nil
}

func (tools SystemTools) MakeExt4(ctx context.Context, sourceDirectory, diskPath string) error {
	program := tools.MkfsExt4Path
	if program == "" {
		program = defaultMkfsExt4Path
	}
	return runBoundedTool(ctx, program, "-q", "-F", "-L", "nartctl-root", "-d", sourceDirectory, diskPath)
}

func (tools SystemTools) CheckExt4(ctx context.Context, diskPath string) error {
	program := tools.E2FSCKPath
	if program == "" {
		program = defaultE2FSCKPath
	}
	return runBoundedTool(ctx, program, "-f", "-n", diskPath)
}

func runBoundedTool(ctx context.Context, program string, arguments ...string) error {
	command := exec.CommandContext(ctx, program, arguments...)
	output := &boundedBuffer{remaining: MaximumToolOutputBytes}
	command.Stdout = output
	command.Stderr = output
	if err := command.Run(); err != nil {
		return fmt.Errorf("run fixed tool %q: %w: %s", program, err, strings.TrimSpace(output.String()))
	}
	return nil
}

type boundedBuffer struct {
	buffer    bytes.Buffer
	remaining int
}

func (buffer *boundedBuffer) Write(value []byte) (int, error) {
	written := len(value)
	if buffer.remaining > 0 {
		keep := min(len(value), buffer.remaining)
		_, _ = buffer.buffer.Write(value[:keep])
		buffer.remaining -= keep
	}
	return written, nil
}

func (buffer *boundedBuffer) String() string {
	return buffer.buffer.String()
}

func validateOutputDirectory(directory string) error {
	if !filepath.IsAbs(directory) {
		return errors.New("image-builder output directory must be absolute")
	}
	info, err := os.Lstat(directory)
	if err != nil {
		return fmt.Errorf("inspect image-builder output directory: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("image-builder output path is not a real directory")
	}
	if info.Mode().Perm() != 0o700 {
		return fmt.Errorf("image-builder output directory mode is %04o, expected 0700", info.Mode().Perm())
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return fmt.Errorf("list image-builder output directory: %w", err)
	}
	if len(entries) != 0 {
		return errors.New("image-builder output directory must be empty")
	}
	return nil
}

func inspectGuest(guestPath string) (release.BinaryMetadata, error) {
	info, err := os.Lstat(guestPath)
	if err != nil {
		return release.BinaryMetadata{}, fmt.Errorf("inspect Guest binary: %w", err)
	}
	if !info.Mode().IsRegular() {
		return release.BinaryMetadata{}, errors.New("Guest binary is not a regular file")
	}
	if info.Size() <= 0 || info.Size() > MaximumGuestBytes {
		return release.BinaryMetadata{}, fmt.Errorf("Guest binary size %d is outside the supported bound", info.Size())
	}
	file, err := os.Open(guestPath)
	if err != nil {
		return release.BinaryMetadata{}, fmt.Errorf("open Guest binary: %w", err)
	}
	defer file.Close()
	metadata, err := release.ReadBinaryMetadata(file)
	if err != nil {
		return release.BinaryMetadata{}, fmt.Errorf("verify Guest binary metadata: %w", err)
	}
	return metadata, nil
}

func extractRootFS(archivePath, rootfsDirectory string) (RootFSIdentity, error) {
	info, err := os.Lstat(archivePath)
	if err != nil {
		return RootFSIdentity{}, fmt.Errorf("inspect rootfs archive: %w", err)
	}
	if !info.Mode().IsRegular() {
		return RootFSIdentity{}, errors.New("rootfs archive is not a regular file")
	}
	archive, err := os.Open(archivePath)
	if err != nil {
		return RootFSIdentity{}, fmt.Errorf("open rootfs archive: %w", err)
	}
	defer archive.Close()
	root, err := os.OpenRoot(rootfsDirectory)
	if err != nil {
		return RootFSIdentity{}, fmt.Errorf("open rootfs extraction root: %w", err)
	}
	defer root.Close()

	reader := tar.NewReader(bufio.NewReader(archive))
	seen := make(map[string]struct{})
	metadata := make([]archiveEntryMetadata, 0)
	identity := RootFSIdentity{}
	for {
		header, nextErr := reader.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			return RootFSIdentity{}, fmt.Errorf("read rootfs archive: %w", nextErr)
		}
		name, err := cleanArchivePath(header.Name)
		if err != nil {
			return RootFSIdentity{}, fmt.Errorf("invalid rootfs entry %q: %w", header.Name, err)
		}
		if name == "." {
			if header.Typeflag == tar.TypeDir {
				continue
			}
			return RootFSIdentity{}, errors.New("rootfs archive root entry must be a directory")
		}
		if _, exists := seen[name]; exists {
			return RootFSIdentity{}, fmt.Errorf("duplicate rootfs entry %q", name)
		}
		seen[name] = struct{}{}
		identity.Entries++
		if identity.Entries > MaximumRootFSEntries {
			return RootFSIdentity{}, fmt.Errorf("rootfs archive exceeds %d entries", MaximumRootFSEntries)
		}
		mode, err := archiveMode(header.Mode)
		if err != nil {
			return RootFSIdentity{}, fmt.Errorf("invalid mode for rootfs entry %q: %w", name, err)
		}
		if header.Uid < 0 || header.Gid < 0 {
			return RootFSIdentity{}, fmt.Errorf("rootfs entry %q has negative ownership", name)
		}
		entry := archiveEntryMetadata{
			name: name, mode: mode, uid: header.Uid, gid: header.Gid, modTime: header.ModTime,
		}
		switch header.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(name, 0o700); err != nil {
				return RootFSIdentity{}, fmt.Errorf("create rootfs directory %q: %w", name, err)
			}
			entry.directory = true
		case tar.TypeReg, tar.TypeRegA:
			if header.Size < 0 || identity.UnpackedBytes > MaximumRootFSBytes-header.Size {
				return RootFSIdentity{}, fmt.Errorf("rootfs archive exceeds %d unpacked bytes", MaximumRootFSBytes)
			}
			identity.UnpackedBytes += header.Size
			if err := root.MkdirAll(path.Dir(name), 0o700); err != nil {
				return RootFSIdentity{}, fmt.Errorf("create parent for rootfs file %q: %w", name, err)
			}
			file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
			if err != nil {
				return RootFSIdentity{}, fmt.Errorf("create rootfs file %q: %w", name, err)
			}
			copied, copyErr := io.CopyN(file, reader, header.Size)
			closeErr := file.Close()
			if copyErr != nil {
				return RootFSIdentity{}, fmt.Errorf("extract rootfs file %q after %d bytes: %w", name, copied, copyErr)
			}
			if closeErr != nil {
				return RootFSIdentity{}, fmt.Errorf("close rootfs file %q: %w", name, closeErr)
			}
		case tar.TypeSymlink:
			if err := validateSymlinkTarget(header.Linkname); err != nil {
				return RootFSIdentity{}, fmt.Errorf("invalid symbolic-link target for %q: %w", name, err)
			}
			if err := root.MkdirAll(path.Dir(name), 0o700); err != nil {
				return RootFSIdentity{}, fmt.Errorf("create parent for rootfs symbolic link %q: %w", name, err)
			}
			if err := root.Symlink(header.Linkname, name); err != nil {
				return RootFSIdentity{}, fmt.Errorf("create rootfs symbolic link %q: %w", name, err)
			}
		case tar.TypeLink:
			target, err := cleanArchivePath(header.Linkname)
			if err != nil || target == "." {
				return RootFSIdentity{}, fmt.Errorf("invalid hard-link target for %q", name)
			}
			if err := root.MkdirAll(path.Dir(name), 0o700); err != nil {
				return RootFSIdentity{}, fmt.Errorf("create parent for rootfs hard link %q: %w", name, err)
			}
			if err := root.Link(target, name); err != nil {
				return RootFSIdentity{}, fmt.Errorf("create rootfs hard link %q to %q: %w", name, target, err)
			}
		default:
			return RootFSIdentity{}, fmt.Errorf("rootfs entry %q uses unsupported tar type %d", name, header.Typeflag)
		}
		metadata = append(metadata, entry)
	}
	for index := len(metadata) - 1; index >= 0; index-- {
		entry := metadata[index]
		if entry.directory {
			if err := root.Chmod(entry.name, entry.mode); err != nil {
				return RootFSIdentity{}, fmt.Errorf("set rootfs directory mode %q: %w", entry.name, err)
			}
		} else if info, err := root.Lstat(entry.name); err != nil {
			return RootFSIdentity{}, fmt.Errorf("inspect extracted rootfs entry %q: %w", entry.name, err)
		} else if info.Mode()&os.ModeSymlink == 0 {
			if err := root.Chmod(entry.name, entry.mode); err != nil {
				return RootFSIdentity{}, fmt.Errorf("set rootfs entry mode %q: %w", entry.name, err)
			}
		}
		if err := root.Lchown(entry.name, entry.uid, entry.gid); err != nil {
			return RootFSIdentity{}, fmt.Errorf("set rootfs entry ownership %q: %w", entry.name, err)
		}
		if !entry.modTime.IsZero() {
			if info, err := root.Lstat(entry.name); err != nil {
				return RootFSIdentity{}, fmt.Errorf("inspect rootfs entry time target %q: %w", entry.name, err)
			} else if info.Mode()&os.ModeSymlink == 0 {
				if err := root.Chtimes(entry.name, entry.modTime, entry.modTime); err != nil {
					return RootFSIdentity{}, fmt.Errorf("set rootfs entry time %q: %w", entry.name, err)
				}
			}
		}
	}
	return identity, nil
}

func cleanArchivePath(value string) (string, error) {
	if value == "" || len(value) > MaximumArchivePathBytes || !utf8.ValidString(value) || strings.ContainsRune(value, '\x00') {
		return "", errors.New("path is empty, oversized, or invalid UTF-8")
	}
	if path.IsAbs(value) {
		return "", errors.New("absolute paths are not allowed")
	}
	cleaned := path.Clean(value)
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", errors.New("path escapes the rootfs")
	}
	return cleaned, nil
}

func validateSymlinkTarget(value string) error {
	if value == "" || len(value) > MaximumArchivePathBytes || !utf8.ValidString(value) || strings.ContainsRune(value, '\x00') {
		return errors.New("target is empty, oversized, or invalid UTF-8")
	}
	return nil
}

func archiveMode(value int64) (fs.FileMode, error) {
	if value < 0 || value&^0o7777 != 0 {
		return 0, fmt.Errorf("unsupported mode %#o", value)
	}
	mode := fs.FileMode(value & 0o777)
	if value&0o4000 != 0 {
		mode |= fs.ModeSetuid
	}
	if value&0o2000 != 0 {
		mode |= fs.ModeSetgid
	}
	if value&0o1000 != 0 {
		mode |= fs.ModeSticky
	}
	return mode, nil
}

func installMinimumBootFiles(rootfsDirectory, guestPath string) error {
	root, err := os.OpenRoot(rootfsDirectory)
	if err != nil {
		return fmt.Errorf("open rootfs for Guest injection: %w", err)
	}
	defer root.Close()
	for _, directory := range []string{"proc", "sys", "dev", "dev/pts", "run", "tmp", "workspace", "sbin"} {
		if err := root.MkdirAll(directory, 0o755); err != nil {
			return fmt.Errorf("create minimum boot directory %q: %w", directory, err)
		}
	}
	if err := root.Chmod("tmp", 0o777|fs.ModeSticky); err != nil {
		return fmt.Errorf("set minimum /tmp mode: %w", err)
	}
	source, err := os.Open(guestPath)
	if err != nil {
		return fmt.Errorf("open Guest binary for injection: %w", err)
	}
	defer source.Close()
	destination, err := root.OpenFile("sbin/nartctl-guest", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o555)
	if err != nil {
		return fmt.Errorf("create injected Guest binary: %w", err)
	}
	copied, copyErr := io.Copy(destination, io.LimitReader(source, MaximumGuestBytes+1))
	syncErr := destination.Sync()
	closeErr := destination.Close()
	if copyErr != nil {
		return fmt.Errorf("inject Guest binary: %w", copyErr)
	}
	if copied <= 0 || copied > MaximumGuestBytes {
		return fmt.Errorf("injected Guest binary size %d is outside the supported bound", copied)
	}
	if syncErr != nil {
		return fmt.Errorf("sync injected Guest binary: %w", syncErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close injected Guest binary: %w", closeErr)
	}
	return nil
}

func inspectDisk(path string, expectedSize int64) (DiskIdentity, error) {
	file, err := os.Open(path)
	if err != nil {
		return DiskIdentity{}, fmt.Errorf("open built base disk: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return DiskIdentity{}, fmt.Errorf("stat built base disk: %w", err)
	}
	if !info.Mode().IsRegular() {
		return DiskIdentity{}, errors.New("built base disk is not a regular file")
	}
	if info.Size() != expectedSize {
		return DiskIdentity{}, fmt.Errorf("built base disk size %d does not match requested size %d", info.Size(), expectedSize)
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return DiskIdentity{}, fmt.Errorf("hash built base disk: %w", err)
	}
	return DiskIdentity{
		FileName: DiskFileName, FileSystem: "ext4", Size: info.Size(),
		Digest: "sha256:" + hex.EncodeToString(hash.Sum(nil)),
	}, nil
}

func writeManifest(path string, manifest Manifest) error {
	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("encode base-image manifest: %w", err)
	}
	body = append(body, '\n')
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create partial base-image manifest: %w", err)
	}
	if _, err := file.Write(body); err != nil {
		file.Close()
		return fmt.Errorf("write partial base-image manifest: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync partial base-image manifest: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close partial base-image manifest: %w", err)
	}
	return nil
}

func syncDirectory(directory string) error {
	file, err := os.Open(directory)
	if err != nil {
		return fmt.Errorf("open image-builder directory for sync: %w", err)
	}
	defer file.Close()
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync image-builder directory: %w", err)
	}
	return nil
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); errors.Is(err, io.EOF) {
		return nil
	} else if err != nil {
		return err
	}
	return errors.New("multiple JSON values are not allowed")
}
