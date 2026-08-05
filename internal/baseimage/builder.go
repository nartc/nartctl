package baseimage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/nartc/nartctl/internal/host"
	"github.com/nartc/nartctl/internal/imagebuilder"
)

const MaximumSourceReferenceBytes = 512

var (
	digestReferencePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9./:_-]*@sha256:[0-9a-f]{64}$`)
	imageIDPattern         = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

type BuildRequest struct {
	SourceImage          string
	Platform             string
	Architecture         string
	GuestVersion         string
	GuestCommit          string
	GuestProtocolVersion int
	DiskSizeBytes        int64
	Resources            host.ResourceRequest
}

type Result struct {
	ID       string
	Path     string
	Manifest imagebuilder.Manifest
	Cached   bool
}

type Service struct {
	DataDirectory   string
	GuestBinaryPath string
	Engine          Engine
	Capacity        *host.CapacityLedger
	Builder         BuilderInstallation
}

func (service Service) Build(ctx context.Context, request BuildRequest) (Result, error) {
	buildRequest, err := service.validate(request)
	if err != nil {
		return Result{}, err
	}
	buildID, err := calculateBuildID(buildRequest, service.Builder)
	if err != nil {
		return Result{}, err
	}
	baseRoot := filepath.Join(service.DataDirectory, "images", "base")
	if err := ensurePrivateDirectory(baseRoot); err != nil {
		return Result{}, err
	}
	destination := filepath.Join(baseRoot, buildID)
	if _, err := os.Lstat(destination); err == nil {
		manifest, err := validatePublishedImage(destination, buildRequest, service.Builder.Identity)
		if err != nil {
			return Result{}, fmt.Errorf("validate cached base image %s: %w", buildID, err)
		}
		return Result{ID: buildID, Path: destination, Manifest: manifest, Cached: true}, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return Result{}, fmt.Errorf("inspect base-image destination: %w", err)
	}

	reservation, err := service.Capacity.Reserve("image-builder:"+buildID, request.Resources, true)
	if err != nil {
		return Result{}, fmt.Errorf("reserve base-image construction capacity: %w", err)
	}
	defer reservation.Release()
	workDirectory, err := os.MkdirTemp(baseRoot, ".building-")
	if err != nil {
		return Result{}, fmt.Errorf("create private base-image work directory: %w", err)
	}
	defer os.RemoveAll(workDirectory)
	if err := os.Chmod(workDirectory, 0o700); err != nil {
		return Result{}, fmt.Errorf("secure base-image work directory: %w", err)
	}
	inputDirectory := filepath.Join(workDirectory, "input")
	outputDirectory := filepath.Join(workDirectory, "output")
	for _, directory := range []string{inputDirectory, outputDirectory} {
		if err := os.Mkdir(directory, 0o700); err != nil {
			return Result{}, fmt.Errorf("create private builder directory: %w", err)
		}
	}

	sourceIdentity, err := service.Engine.PullExact(ctx, request.SourceImage, request.Architecture)
	if err != nil {
		return Result{}, err
	}
	if err := validateSourceIdentity(sourceIdentity, buildRequest.BaseImageDigest, request.Architecture); err != nil {
		return Result{}, err
	}
	containerName := "nartctl-source-" + buildID[:24]
	if err := service.Engine.CreateSource(ctx, request.SourceImage, request.Architecture, containerName); err != nil {
		return Result{}, err
	}
	containerCreated := true
	defer func() {
		if containerCreated {
			_ = service.Engine.RemoveSource(context.WithoutCancel(ctx), containerName)
		}
	}()
	rootfsPath := filepath.Join(inputDirectory, "rootfs.tar")
	if err := service.Engine.ExportSource(ctx, containerName, rootfsPath); err != nil {
		return Result{}, err
	}
	if err := service.Engine.RemoveSource(context.WithoutCancel(ctx), containerName); err != nil {
		return Result{}, err
	}
	containerCreated = false
	if err := copyRegularFile(service.GuestBinaryPath, filepath.Join(inputDirectory, "nartctl-guest"), imagebuilder.MaximumGuestBytes); err != nil {
		return Result{}, err
	}
	if err := writeBuildRequest(filepath.Join(inputDirectory, "request.json"), buildRequest); err != nil {
		return Result{}, err
	}
	if err := syncDirectory(inputDirectory); err != nil {
		return Result{}, err
	}
	if err := service.Engine.RunBuilder(ctx, BuilderRun{
		ImageID: service.Builder.ImageID, InputDirectory: inputDirectory, OutputDirectory: outputDirectory,
	}); err != nil {
		return Result{}, err
	}
	manifest, err := validatePublishedImage(outputDirectory, buildRequest, service.Builder.Identity)
	if err != nil {
		return Result{}, fmt.Errorf("validate builder output: %w", err)
	}
	if err := os.Rename(outputDirectory, destination); err != nil {
		return Result{}, fmt.Errorf("atomically publish base image: %w", err)
	}
	if err := syncDirectory(baseRoot); err != nil {
		_ = os.RemoveAll(destination)
		return Result{}, err
	}
	return Result{ID: buildID, Path: destination, Manifest: manifest, Cached: false}, nil
}

func (service Service) validate(request BuildRequest) (imagebuilder.Request, error) {
	if service.Engine == nil {
		return imagebuilder.Request{}, errors.New("base-image Docker engine is required")
	}
	if service.Capacity == nil {
		return imagebuilder.Request{}, errors.New("base-image capacity ledger is required")
	}
	if !filepath.IsAbs(service.DataDirectory) || service.DataDirectory == string(filepath.Separator) {
		return imagebuilder.Request{}, errors.New("base-image data directory must be absolute and cannot be the filesystem root")
	}
	if !filepath.IsAbs(service.GuestBinaryPath) {
		return imagebuilder.Request{}, errors.New("Guest binary path must be absolute")
	}
	if !imageIDPattern.MatchString(service.Builder.ImageID) {
		return imagebuilder.Request{}, fmt.Errorf("invalid installed builder image ID %q", service.Builder.ImageID)
	}
	if err := imagebuilder.ValidateBuilderIdentity(service.Builder.Identity); err != nil {
		return imagebuilder.Request{}, err
	}
	if request.GuestVersion != service.Builder.Identity.Version {
		return imagebuilder.Request{}, fmt.Errorf(
			"requested Guest version %q does not match installed release %q",
			request.GuestVersion,
			service.Builder.Identity.Version,
		)
	}
	if len(request.SourceImage) == 0 || len(request.SourceImage) > MaximumSourceReferenceBytes || !digestReferencePattern.MatchString(request.SourceImage) {
		return imagebuilder.Request{}, fmt.Errorf("source image %q must be a lowercase repository@sha256 digest reference", request.SourceImage)
	}
	separator := strings.LastIndex(request.SourceImage, "@")
	if separator <= 0 || strings.Contains(request.SourceImage[:separator], "..") || strings.Contains(request.SourceImage[:separator], "//") {
		return imagebuilder.Request{}, fmt.Errorf("source image %q has an invalid repository name", request.SourceImage)
	}
	buildRequest := imagebuilder.Request{
		SchemaVersion: imagebuilder.RequestSchemaVersion, BaseImageDigest: request.SourceImage[separator+1:],
		Platform: request.Platform, Architecture: request.Architecture,
		GuestVersion: request.GuestVersion, GuestCommit: request.GuestCommit,
		GuestProtocolVersion: request.GuestProtocolVersion, DiskSizeBytes: request.DiskSizeBytes,
	}
	if err := imagebuilder.ValidateRequest(buildRequest); err != nil {
		return imagebuilder.Request{}, err
	}
	if service.Builder.Identity.Arch != request.Architecture {
		return imagebuilder.Request{}, errors.New("installed builder architecture does not match the base-image request")
	}
	return buildRequest, nil
}

func validateSourceIdentity(identity ImageIdentity, digest, architecture string) error {
	if !imageIDPattern.MatchString(identity.ID) {
		return fmt.Errorf("source image returned invalid image ID %q", identity.ID)
	}
	if identity.OS != "linux" || identity.Architecture != architecture {
		return fmt.Errorf("source image selected %s/%s, expected linux/%s", identity.OS, identity.Architecture, architecture)
	}
	for _, repoDigest := range identity.RepoDigests {
		if strings.HasSuffix(repoDigest, "@"+digest) {
			return nil
		}
	}
	return fmt.Errorf("source image does not report requested digest %s", digest)
}

func validatePublishedImage(directory string, request imagebuilder.Request, builder imagebuilder.BuilderIdentity) (imagebuilder.Manifest, error) {
	info, err := os.Lstat(directory)
	if err != nil {
		return imagebuilder.Manifest{}, fmt.Errorf("inspect base-image directory: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0o700 {
		return imagebuilder.Manifest{}, errors.New("base-image output is not a private real directory")
	}
	entries, err := os.ReadDir(directory)
	if err != nil {
		return imagebuilder.Manifest{}, fmt.Errorf("list base-image output: %w", err)
	}
	if len(entries) != 2 {
		return imagebuilder.Manifest{}, fmt.Errorf("base-image output contains %d entries, expected 2", len(entries))
	}
	want := map[string]bool{imagebuilder.DiskFileName: true, imagebuilder.ManifestFileName: true}
	for _, entry := range entries {
		if !want[entry.Name()] || entry.Type()&os.ModeSymlink != 0 {
			return imagebuilder.Manifest{}, fmt.Errorf("base-image output contains unexpected entry %q", entry.Name())
		}
		info, err := entry.Info()
		if err != nil {
			return imagebuilder.Manifest{}, fmt.Errorf("inspect base-image output entry %q: %w", entry.Name(), err)
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
			return imagebuilder.Manifest{}, fmt.Errorf("base-image output entry %q is not a private regular file", entry.Name())
		}
	}
	manifest, err := imagebuilder.ReadManifest(filepath.Join(directory, imagebuilder.ManifestFileName))
	if err != nil {
		return imagebuilder.Manifest{}, err
	}
	if err := imagebuilder.ValidateManifest(manifest, request, builder); err != nil {
		return imagebuilder.Manifest{}, err
	}
	if err := imagebuilder.VerifyDisk(filepath.Join(directory, imagebuilder.DiskFileName), manifest.Disk); err != nil {
		return imagebuilder.Manifest{}, err
	}
	return manifest, nil
}

func calculateBuildID(request imagebuilder.Request, builder BuilderInstallation) (string, error) {
	body, err := json.Marshal(struct {
		Request imagebuilder.Request
		Builder BuilderInstallation
	}{Request: request, Builder: builder})
	if err != nil {
		return "", fmt.Errorf("encode base-image compatibility identity: %w", err)
	}
	digest := sha256.Sum256(body)
	return hex.EncodeToString(digest[:]), nil
}

func ensurePrivateDirectory(directory string) error {
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("create private base-image directory: %w", err)
	}
	info, err := os.Lstat(directory)
	if err != nil {
		return fmt.Errorf("inspect private base-image directory: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("base-image root is not a real directory")
	}
	if err := os.Chmod(directory, 0o700); err != nil {
		return fmt.Errorf("secure base-image directory: %w", err)
	}
	return nil
}

func copyRegularFile(sourcePath, destinationPath string, maximumBytes int64) error {
	info, err := os.Lstat(sourcePath)
	if err != nil {
		return fmt.Errorf("inspect installed Guest binary: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maximumBytes {
		return fmt.Errorf("installed Guest binary is not a bounded regular file")
	}
	source, err := os.Open(sourcePath)
	if err != nil {
		return fmt.Errorf("open installed Guest binary: %w", err)
	}
	defer source.Close()
	destination, err := os.OpenFile(destinationPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o500)
	if err != nil {
		return fmt.Errorf("create private Guest input: %w", err)
	}
	copied, copyErr := io.Copy(destination, io.LimitReader(source, maximumBytes+1))
	syncErr := destination.Sync()
	closeErr := destination.Close()
	if copyErr != nil || syncErr != nil || closeErr != nil {
		return errors.Join(copyErr, syncErr, closeErr)
	}
	if copied != info.Size() {
		return errors.New("installed Guest binary changed while being copied")
	}
	return nil
}

func writeBuildRequest(path string, request imagebuilder.Request) error {
	body, err := json.Marshal(request)
	if err != nil {
		return fmt.Errorf("encode image-build request: %w", err)
	}
	body = append(body, '\n')
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o400)
	if err != nil {
		return fmt.Errorf("create private image-build request: %w", err)
	}
	if _, err := file.Write(body); err != nil {
		file.Close()
		return fmt.Errorf("write private image-build request: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync private image-build request: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close private image-build request: %w", err)
	}
	return nil
}

func syncDirectory(directory string) error {
	file, err := os.Open(directory)
	if err != nil {
		return fmt.Errorf("open base-image directory for sync: %w", err)
	}
	defer file.Close()
	if err := file.Sync(); err != nil {
		return fmt.Errorf("sync base-image directory: %w", err)
	}
	return nil
}
