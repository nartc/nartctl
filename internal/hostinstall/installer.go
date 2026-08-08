package hostinstall

import (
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
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/nartc/nartctl/internal/baseimage"
	"github.com/nartc/nartctl/internal/host"
	"github.com/nartc/nartctl/internal/imagebuilder"
	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/release"
)

const (
	ManifestFileName   = "install-manifest.json"
	HostConfigFileName = "host.yaml"
	// Schema 5 requires the strict nartctl-binary-v2 metadata contract,
	// including the protocolVersion verified for both Host and Guest.
	ManifestSchemaVersion   = release.InstallManifestSchemaVersion
	MaximumManifestBytes    = 64 * 1024
	MaximumReleaseAssetSize = 512 * 1024 * 1024
)

type StagedAsset struct {
	FileName string `json:"fileName"`
	Size     int64  `json:"size"`
	Digest   string `json:"digest"`
}

type Manifest struct {
	SchemaVersion   int         `json:"schemaVersion"`
	Tag             string      `json:"tag"`
	Commit          string      `json:"commit"`
	ProtocolVersion int         `json:"protocolVersion"`
	Config          StagedAsset `json:"config"`
	Host            StagedAsset `json:"host"`
	Guest           StagedAsset `json:"guest"`
	Builder         StagedAsset `json:"builder"`
	Kernel          StagedAsset `json:"kernel"`
	BuilderImageID  string      `json:"builderImageId,omitempty"`
}

type ServiceController interface {
	Restart(context.Context) error
	Stop(context.Context) error
	Status(context.Context) (host.Status, error)
}

type BuilderManager interface {
	LoadBuilder(context.Context, string, imagebuilder.BuilderIdentity) (baseimage.BuilderInstallation, error)
	RemoveBuilder(context.Context, baseimage.BuilderInstallation) error
}

type BuilderManagerFactory interface {
	ForConfig(host.Config) (BuilderManager, error)
}

type SandboxPreflight interface {
	Inspect(context.Context, host.Config, int) ([]protocol.ObservedSandboxInventory, error)
}

type Paths struct {
	Staging  string
	Releases string
	Current  string
}

type ConfigTarget struct {
	Path     string
	OwnerUID int
	OwnerGID int
}

type Installer struct {
	Paths      Paths
	Config     ConfigTarget
	Controller ServiceController
	Builders   BuilderManagerFactory
	Preflight  SandboxPreflight
}

type Result struct {
	ConfigDigest   string      `json:"configDigest"`
	Tag            string      `json:"tag"`
	PreviousTag    string      `json:"previousTag"`
	Status         host.Status `json:"status"`
	Warnings       []string    `json:"warnings"`
	BuilderImageID string      `json:"builderImageId"`
}

type configActivation struct {
	backupPath  string
	hadPrevious bool
}

func (installer Installer) Install(ctx context.Context) (result Result, resultErr error) {
	if err := installer.validate(); err != nil {
		return Result{}, err
	}
	stagingInfo, err := os.Lstat(installer.Paths.Staging)
	if err != nil {
		return Result{}, fmt.Errorf("inspect fixed installer staging directory: %w", err)
	}
	if !stagingInfo.IsDir() || stagingInfo.Mode()&os.ModeSymlink != 0 {
		return Result{}, errors.New("fixed installer staging path is not a real directory")
	}
	if stagingInfo.Mode().Perm() != 0o700 {
		return Result{}, fmt.Errorf("fixed installer staging mode is %04o, expected 0700", stagingInfo.Mode().Perm())
	}
	stagingRoot, err := os.OpenRoot(installer.Paths.Staging)
	if err != nil {
		return Result{}, fmt.Errorf("open fixed installer staging directory: %w", err)
	}
	defer stagingRoot.Close()

	manifest, err := readManifest(stagingRoot)
	if err != nil {
		return Result{}, err
	}
	if err := validateStagingEntries(stagingRoot, manifest); err != nil {
		return Result{}, err
	}
	if err := os.MkdirAll(installer.Paths.Releases, 0o755); err != nil {
		return Result{}, fmt.Errorf("create application releases directory: %w", err)
	}
	targetDirectory := filepath.Join(installer.Paths.Releases, manifest.Tag)
	if _, err := os.Lstat(targetDirectory); err == nil {
		return Result{}, fmt.Errorf("application release %s already exists", manifest.Tag)
	} else if !errors.Is(err, os.ErrNotExist) {
		return Result{}, fmt.Errorf("inspect application release target: %w", err)
	}
	publishDirectory := filepath.Join(
		installer.Paths.Releases,
		fmt.Sprintf(".%s.installing-%d", manifest.Tag, os.Getpid()),
	)
	if err := os.Mkdir(publishDirectory, 0o700); err != nil {
		return Result{}, fmt.Errorf("create unpublished application release: %w", err)
	}
	published := false
	defer func() {
		if !published {
			_ = os.RemoveAll(publishDirectory)
		}
	}()

	if err := copyAndVerifyAsset(stagingRoot, manifest.Host, publishDirectory, "nartctl-host", release.BinaryMetadata{
		Format: release.BinaryMetadataFormat, Name: "nartctl-host", Version: manifest.Tag,
		Commit: manifest.Commit, ProtocolVersion: manifest.ProtocolVersion, OS: "linux", Arch: "amd64",
	}); err != nil {
		return Result{}, err
	}
	if err := copyAndVerifyAsset(stagingRoot, manifest.Guest, publishDirectory, "nartctl-guest", release.BinaryMetadata{
		Format: release.BinaryMetadataFormat, Name: "nartctl-guest", Version: manifest.Tag,
		Commit: manifest.Commit, ProtocolVersion: manifest.ProtocolVersion, OS: "linux", Arch: "amd64",
	}); err != nil {
		return Result{}, err
	}
	if err := copyAndVerifyStagedFile(
		stagingRoot,
		manifest.Builder,
		filepath.Join(publishDirectory, "nartctl-image-builder.oci.tar"),
		0o444,
	); err != nil {
		return Result{}, err
	}
	if err := copyAndVerifyStagedFile(
		stagingRoot,
		manifest.Kernel,
		filepath.Join(publishDirectory, baseimage.InstalledKernelFileName),
		0o444,
	); err != nil {
		return Result{}, err
	}
	stagedConfigPath, stagedConfig, err := installer.stageConfiguration(stagingRoot, manifest.Config)
	if err != nil {
		return Result{}, err
	}
	defer func() {
		_ = os.Remove(stagedConfigPath)
	}()
	preflightInventory, err := installer.Preflight.Inspect(ctx, stagedConfig, manifest.ProtocolVersion)
	if err != nil {
		return Result{}, fmt.Errorf("inspect retained Sandboxes with candidate Host protocol: %w", err)
	}
	preflightWarnings := make([]string, 0)
	for _, sandbox := range preflightInventory {
		if sandbox.RecoveryState == "incompatible" && sandbox.GuestProtocolVersion != nil {
			preflightWarnings = append(
				preflightWarnings,
				fmt.Sprintf(
					"Sandbox %s requires owner recovery because Guest protocol %d is incompatible with candidate Host protocol %d",
					sandbox.SandboxID,
					*sandbox.GuestProtocolVersion,
					manifest.ProtocolVersion,
				),
			)
		}
	}
	builderManager, err := installer.Builders.ForConfig(stagedConfig)
	if err != nil {
		return Result{}, fmt.Errorf("configure image-builder manager: %w", err)
	}
	builderIdentity := imagebuilder.BuilderIdentity{
		Name: "nartctl-image-builder", Version: manifest.Tag, Commit: manifest.Commit, OS: "linux", Arch: "amd64",
	}
	builderInstallation, err := builderManager.LoadBuilder(
		ctx,
		filepath.Join(publishDirectory, "nartctl-image-builder.oci.tar"),
		builderIdentity,
	)
	if err != nil {
		return Result{}, fmt.Errorf("load candidate image-builder: %w", err)
	}
	builderCommitted := false
	defer func() {
		if builderCommitted {
			return
		}
		cleanupContext, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := builderManager.RemoveBuilder(cleanupContext, builderInstallation); err != nil {
			resultErr = errors.Join(resultErr, fmt.Errorf("remove unactivated image-builder: %w", err))
		}
	}()
	installedManifest := manifest
	installedManifest.BuilderImageID = builderInstallation.ImageID
	if err := writeInstalledManifest(publishDirectory, installedManifest); err != nil {
		return Result{}, err
	}
	if err := syncDirectory(publishDirectory); err != nil {
		return Result{}, err
	}
	if err := os.Chmod(publishDirectory, 0o755); err != nil {
		return Result{}, fmt.Errorf("seal unpublished application release: %w", err)
	}
	if err := os.Rename(publishDirectory, targetDirectory); err != nil {
		return Result{}, fmt.Errorf("publish application release: %w", err)
	}
	published = true
	if err := syncDirectory(installer.Paths.Releases); err != nil {
		return Result{}, err
	}

	previousTarget, previousTag, hadPrevious, err := readCurrent(installer.Paths.Current)
	if err != nil {
		return Result{}, installer.removeUnactivatedRelease(targetDirectory, err)
	}
	configChange, err := installer.activateConfiguration(stagedConfigPath)
	if err != nil {
		return Result{}, installer.removeUnactivatedRelease(targetDirectory, err)
	}
	if err := switchCurrent(installer.Paths.Current, filepath.Join("releases", manifest.Tag)); err != nil {
		releaseErr := restoreCurrent(installer.Paths.Current, previousTarget, hadPrevious)
		configErr := installer.rollbackConfiguration(configChange)
		if releaseErr != nil || configErr != nil {
			return Result{}, errors.Join(
				fmt.Errorf("activate application release %s: %w", manifest.Tag, err),
				fmt.Errorf("rollback application release %s: %w", manifest.Tag, errors.Join(releaseErr, configErr)),
			)
		}
		return Result{}, installer.removeUnactivatedRelease(targetDirectory, err)
	}
	status, activationErr := installer.activate(ctx, manifest)
	if activationErr != nil {
		rollbackErr := installer.rollback(ctx, previousTarget, hadPrevious, targetDirectory, configChange)
		if rollbackErr != nil {
			return Result{}, errors.Join(
				fmt.Errorf("activate application release %s: %w", manifest.Tag, activationErr),
				fmt.Errorf("rollback application release %s: %w", manifest.Tag, rollbackErr),
			)
		}
		return Result{}, fmt.Errorf("activate application release %s; prior release restored: %w", manifest.Tag, activationErr)
	}

	result = Result{
		ConfigDigest:   manifest.Config.Digest,
		Tag:            manifest.Tag,
		PreviousTag:    previousTag,
		Status:         status,
		Warnings:       preflightWarnings,
		BuilderImageID: builderInstallation.ImageID,
	}
	if err := installer.commitConfiguration(configChange); err != nil {
		result.Warnings = append(result.Warnings, fmt.Sprintf("remove previous Host configuration backup: %v", err))
	}
	if err := pruneReleases(installer.Paths.Releases, manifest.Tag, previousTag); err != nil {
		result.Warnings = append(result.Warnings, fmt.Sprintf("prune old releases: %v", err))
	}
	if err := clearStaging(stagingRoot, manifest); err != nil {
		result.Warnings = append(result.Warnings, fmt.Sprintf("clear installer staging: %v", err))
	}
	builderCommitted = true
	return result, nil
}

func (installer Installer) validate() error {
	if installer.Controller == nil {
		return errors.New("Host service controller is required")
	}
	if installer.Builders == nil {
		return errors.New("image-builder manager factory is required")
	}
	if installer.Preflight == nil {
		return errors.New("Sandbox preflight is required")
	}
	for name, path := range map[string]string{
		"staging":  installer.Paths.Staging,
		"releases": installer.Paths.Releases,
		"current":  installer.Paths.Current,
		"config":   installer.Config.Path,
	} {
		if !filepath.IsAbs(path) {
			return fmt.Errorf("%s path must be absolute", name)
		}
	}
	if filepath.Dir(installer.Paths.Current) != filepath.Dir(installer.Paths.Releases) {
		return errors.New("current and releases paths must share the application root")
	}
	if installer.Config.OwnerUID < 0 || installer.Config.OwnerGID < 0 {
		return errors.New("Host configuration ownership is invalid")
	}
	return nil
}

func readManifest(root *os.Root) (Manifest, error) {
	file, err := openRegularStagedFile(root, ManifestFileName)
	if err != nil {
		return Manifest{}, err
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, MaximumManifestBytes+1))
	if err != nil {
		return Manifest{}, fmt.Errorf("read install manifest: %w", err)
	}
	if len(body) > MaximumManifestBytes {
		return Manifest{}, fmt.Errorf("install manifest exceeds %d bytes", MaximumManifestBytes)
	}
	var manifest Manifest
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{}, fmt.Errorf("decode install manifest: %w", err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return Manifest{}, fmt.Errorf("decode install manifest: %w", err)
	}
	if err := validateManifest(manifest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

func validateManifest(manifest Manifest) error {
	if manifest.SchemaVersion != ManifestSchemaVersion {
		return fmt.Errorf("unsupported install manifest schema version %d", manifest.SchemaVersion)
	}
	if !release.ValidReleaseTag(manifest.Tag) {
		return fmt.Errorf("invalid install release tag %q", manifest.Tag)
	}
	if !release.ValidGitCommit(manifest.Commit) {
		return fmt.Errorf("invalid install Git commit %q", manifest.Commit)
	}
	if manifest.ProtocolVersion <= 0 {
		return errors.New("install protocol version must be positive")
	}
	expectedHost := fmt.Sprintf("nartctl-host_%s_linux_amd64", manifest.Tag)
	expectedGuest := fmt.Sprintf("nartctl-guest_%s_linux_amd64", manifest.Tag)
	expectedBuilder := fmt.Sprintf("nartctl-image-builder_%s_linux_amd64.oci.tar", manifest.Tag)
	expectedKernel := fmt.Sprintf("nartctl-kernel_%s_linux_amd64", manifest.Tag)
	if manifest.BuilderImageID != "" {
		return errors.New("staged install manifest cannot select a loaded builder image ID")
	}
	if manifest.Config.FileName != HostConfigFileName {
		return fmt.Errorf("unexpected Host configuration name %q", manifest.Config.FileName)
	}
	if manifest.Host.FileName != expectedHost {
		return fmt.Errorf("unexpected Host asset name %q", manifest.Host.FileName)
	}
	if manifest.Guest.FileName != expectedGuest {
		return fmt.Errorf("unexpected Guest asset name %q", manifest.Guest.FileName)
	}
	if manifest.Builder.FileName != expectedBuilder {
		return fmt.Errorf("unexpected image-builder asset name %q", manifest.Builder.FileName)
	}
	if manifest.Kernel.FileName != expectedKernel {
		return fmt.Errorf("unexpected kernel asset name %q", manifest.Kernel.FileName)
	}
	if err := validateAsset(manifest.Host); err != nil {
		return fmt.Errorf("invalid Host asset: %w", err)
	}
	if err := validateAsset(manifest.Guest); err != nil {
		return fmt.Errorf("invalid Guest asset: %w", err)
	}
	if err := validateAsset(manifest.Builder); err != nil {
		return fmt.Errorf("invalid image-builder asset: %w", err)
	}
	if err := validateAsset(manifest.Kernel); err != nil {
		return fmt.Errorf("invalid kernel asset: %w", err)
	}
	if err := validateStagedFile(manifest.Config, host.MaxConfigBytes); err != nil {
		return fmt.Errorf("invalid Host configuration: %w", err)
	}
	return nil
}

func validateAsset(asset StagedAsset) error {
	return validateStagedFile(asset, MaximumReleaseAssetSize)
}

func validateStagedFile(asset StagedAsset, maximumSize int64) error {
	if asset.Size <= 0 || asset.Size > maximumSize {
		return fmt.Errorf("size %d is outside the release asset bound", asset.Size)
	}
	if len(asset.Digest) != len("sha256:")+sha256.Size*2 || !strings.HasPrefix(asset.Digest, "sha256:") {
		return fmt.Errorf("invalid SHA-256 digest %q", asset.Digest)
	}
	if _, err := hex.DecodeString(strings.TrimPrefix(asset.Digest, "sha256:")); err != nil {
		return fmt.Errorf("invalid SHA-256 digest %q", asset.Digest)
	}
	return nil
}

func validateStagingEntries(root *os.Root, manifest Manifest) error {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return fmt.Errorf("list fixed installer staging directory: %w", err)
	}
	want := map[string]bool{
		ManifestFileName:          true,
		manifest.Config.FileName:  true,
		manifest.Host.FileName:    true,
		manifest.Guest.FileName:   true,
		manifest.Builder.FileName: true,
		manifest.Kernel.FileName:  true,
	}
	if len(entries) != len(want) {
		return fmt.Errorf("installer staging contains %d entries, expected %d", len(entries), len(want))
	}
	for _, entry := range entries {
		if !want[entry.Name()] {
			return fmt.Errorf("installer staging contains unexpected entry %q", entry.Name())
		}
		info, err := root.Lstat(entry.Name())
		if err != nil {
			return fmt.Errorf("inspect staged entry %q: %w", entry.Name(), err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("staged entry %q is not a regular file", entry.Name())
		}
	}
	return nil
}

func openRegularStagedFile(root *os.Root, name string) (*os.File, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, fmt.Errorf("inspect staged file %q: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("staged file %q is not a regular file", name)
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open staged file %q: %w", name, err)
	}
	openedInfo, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("inspect opened staged file %q: %w", name, err)
	}
	if !openedInfo.Mode().IsRegular() {
		file.Close()
		return nil, fmt.Errorf("opened staged file %q is not regular", name)
	}
	return file, nil
}

func copyAndVerifyAsset(root *os.Root, asset StagedAsset, destinationDirectory, destinationName string, expected release.BinaryMetadata) error {
	destinationPath := filepath.Join(destinationDirectory, destinationName)
	if err := copyAndVerifyStagedFile(root, asset, destinationPath, 0o555); err != nil {
		return err
	}
	installed, err := os.Open(destinationPath)
	if err != nil {
		return fmt.Errorf("open unpublished %s metadata: %w", destinationName, err)
	}
	metadata, metadataErr := release.ReadBinaryMetadata(installed)
	closeErr := installed.Close()
	if metadataErr != nil {
		return fmt.Errorf("verify unpublished %s metadata: %w", destinationName, metadataErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close unpublished %s metadata: %w", destinationName, closeErr)
	}
	if metadata != expected {
		return fmt.Errorf("unpublished %s metadata mismatch: expected %+v, received %+v", destinationName, expected, metadata)
	}
	return nil
}

func copyAndVerifyStagedFile(root *os.Root, staged StagedAsset, destinationPath string, mode fs.FileMode) error {
	source, err := openRegularStagedFile(root, staged.FileName)
	if err != nil {
		return err
	}
	defer source.Close()
	info, err := source.Stat()
	if err != nil {
		return fmt.Errorf("stat staged file %q: %w", staged.FileName, err)
	}
	if info.Size() != staged.Size {
		return fmt.Errorf("staged file %q size mismatch: expected %d, received %d", staged.FileName, staged.Size, info.Size())
	}
	destination, err := os.OpenFile(destinationPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return fmt.Errorf("create staged destination for %q: %w", staged.FileName, err)
	}
	completed := false
	defer func() {
		if !completed {
			_ = os.Remove(destinationPath)
		}
	}()
	hash := sha256.New()
	count, copyErr := io.Copy(io.MultiWriter(destination, hash), io.LimitReader(source, staged.Size+1))
	syncErr := destination.Sync()
	closeErr := destination.Close()
	if copyErr != nil {
		return fmt.Errorf("copy staged file %q: %w", staged.FileName, copyErr)
	}
	if syncErr != nil {
		return fmt.Errorf("sync staged destination for %q: %w", staged.FileName, syncErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close staged destination for %q: %w", staged.FileName, closeErr)
	}
	if count != staged.Size {
		return fmt.Errorf("staged file %q changed size while copying: expected %d, received %d", staged.FileName, staged.Size, count)
	}
	actualDigest := "sha256:" + hex.EncodeToString(hash.Sum(nil))
	if actualDigest != staged.Digest {
		return fmt.Errorf("staged file %q digest mismatch: expected %s, received %s", staged.FileName, staged.Digest, actualDigest)
	}
	completed = true
	return nil
}

func (installer Installer) stageConfiguration(root *os.Root, staged StagedAsset) (string, host.Config, error) {
	parent := filepath.Dir(installer.Config.Path)
	parentInfo, err := os.Lstat(parent)
	if err != nil {
		return "", host.Config{}, fmt.Errorf("inspect Host configuration directory: %w", err)
	}
	if !parentInfo.IsDir() || parentInfo.Mode()&os.ModeSymlink != 0 {
		return "", host.Config{}, errors.New("Host configuration directory is not a real directory")
	}
	if parentInfo.Mode().Perm() != 0o750 {
		return "", host.Config{}, fmt.Errorf("Host configuration directory mode is %04o, expected 0750", parentInfo.Mode().Perm())
	}
	parentStat, ok := parentInfo.Sys().(*syscall.Stat_t)
	if !ok {
		return "", host.Config{}, errors.New("Host configuration directory ownership is unavailable")
	}
	if int(parentStat.Uid) != installer.Config.OwnerUID || int(parentStat.Gid) != installer.Config.OwnerGID {
		return "", host.Config{}, fmt.Errorf(
			"Host configuration directory owner is %d:%d, expected %d:%d",
			parentStat.Uid,
			parentStat.Gid,
			installer.Config.OwnerUID,
			installer.Config.OwnerGID,
		)
	}
	stagedPath := fmt.Sprintf("%s.installing-%d", installer.Config.Path, os.Getpid())
	if err := copyAndVerifyStagedFile(root, staged, stagedPath, 0o600); err != nil {
		return "", host.Config{}, err
	}
	removeOnError := true
	defer func() {
		if removeOnError {
			_ = os.Remove(stagedPath)
		}
	}()
	if err := os.Chown(stagedPath, installer.Config.OwnerUID, installer.Config.OwnerGID); err != nil {
		return "", host.Config{}, fmt.Errorf("set staged Host configuration ownership: %w", err)
	}
	if err := os.Chmod(stagedPath, 0o640); err != nil {
		return "", host.Config{}, fmt.Errorf("set staged Host configuration mode: %w", err)
	}
	config, err := host.LoadConfig(stagedPath)
	if err != nil {
		return "", host.Config{}, fmt.Errorf("validate staged Host configuration: %w", err)
	}
	if err := syncDirectory(parent); err != nil {
		return "", host.Config{}, err
	}
	removeOnError = false
	return stagedPath, config, nil
}

func (installer Installer) activateConfiguration(stagedPath string) (configActivation, error) {
	change := configActivation{backupPath: installer.Config.Path + ".nartctl-rollback"}
	if _, err := os.Lstat(change.backupPath); err == nil {
		return configActivation{}, errors.New("previous Host configuration rollback file still exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return configActivation{}, fmt.Errorf("inspect Host configuration rollback file: %w", err)
	}
	if info, err := os.Lstat(installer.Config.Path); err == nil {
		if err := installer.validateInstalledConfiguration(info); err != nil {
			return configActivation{}, err
		}
		if err := os.Link(installer.Config.Path, change.backupPath); err != nil {
			return configActivation{}, fmt.Errorf("preserve previous Host configuration: %w", err)
		}
		change.hadPrevious = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return configActivation{}, fmt.Errorf("inspect installed Host configuration: %w", err)
	}
	if err := os.Rename(stagedPath, installer.Config.Path); err != nil {
		var cleanupErr error
		if change.hadPrevious {
			cleanupErr = os.Remove(change.backupPath)
		}
		return configActivation{}, errors.Join(
			fmt.Errorf("activate Host configuration: %w", err),
			cleanupErr,
		)
	}
	if err := syncDirectory(filepath.Dir(installer.Config.Path)); err != nil {
		return configActivation{}, errors.Join(err, installer.rollbackConfiguration(change))
	}
	return change, nil
}

func (installer Installer) validateInstalledConfiguration(info fs.FileInfo) error {
	if !info.Mode().IsRegular() {
		return errors.New("installed Host configuration is not a regular file")
	}
	if info.Mode().Perm() != 0o640 {
		return fmt.Errorf("installed Host configuration mode is %04o, expected 0640", info.Mode().Perm())
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("installed Host configuration ownership is unavailable")
	}
	if int(stat.Uid) != installer.Config.OwnerUID || int(stat.Gid) != installer.Config.OwnerGID {
		return fmt.Errorf(
			"installed Host configuration owner is %d:%d, expected %d:%d",
			stat.Uid,
			stat.Gid,
			installer.Config.OwnerUID,
			installer.Config.OwnerGID,
		)
	}
	return nil
}

func (installer Installer) rollbackConfiguration(change configActivation) error {
	if change.hadPrevious {
		if err := os.Rename(change.backupPath, installer.Config.Path); err != nil {
			return fmt.Errorf("restore previous Host configuration: %w", err)
		}
	} else if err := os.Remove(installer.Config.Path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove failed Host configuration: %w", err)
	}
	return syncDirectory(filepath.Dir(installer.Config.Path))
}

func (installer Installer) commitConfiguration(change configActivation) error {
	if !change.hadPrevious {
		return nil
	}
	if err := os.Remove(change.backupPath); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(installer.Config.Path))
}

func writeInstalledManifest(directory string, manifest Manifest) error {
	body, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("encode installed manifest: %w", err)
	}
	body = append(body, '\n')
	path := filepath.Join(directory, ManifestFileName)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o444)
	if err != nil {
		return fmt.Errorf("create installed manifest: %w", err)
	}
	if _, err := file.Write(body); err != nil {
		file.Close()
		return fmt.Errorf("write installed manifest: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync installed manifest: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close installed manifest: %w", err)
	}
	return nil
}

func readCurrent(currentPath string) (target string, tag string, exists bool, err error) {
	info, err := os.Lstat(currentPath)
	if errors.Is(err, os.ErrNotExist) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("inspect current application release: %w", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return "", "", false, errors.New("current application release is not a symlink")
	}
	target, err = os.Readlink(currentPath)
	if err != nil {
		return "", "", false, fmt.Errorf("read current application release: %w", err)
	}
	if filepath.Clean(target) != target || filepath.Dir(target) != "releases" {
		return "", "", false, fmt.Errorf("current application release has invalid target %q", target)
	}
	tag = filepath.Base(target)
	if !release.ValidReleaseTag(tag) {
		return "", "", false, fmt.Errorf("current application release has invalid tag %q", tag)
	}
	return target, tag, true, nil
}

func switchCurrent(currentPath, target string) error {
	stagedLink := fmt.Sprintf("%s.installing-%d", currentPath, os.Getpid())
	if err := os.Symlink(target, stagedLink); err != nil {
		return fmt.Errorf("create staged current link: %w", err)
	}
	if err := os.Rename(stagedLink, currentPath); err != nil {
		_ = os.Remove(stagedLink)
		return fmt.Errorf("activate current link: %w", err)
	}
	return syncDirectory(filepath.Dir(currentPath))
}

func (installer Installer) activate(ctx context.Context, manifest Manifest) (host.Status, error) {
	if err := installer.Controller.Restart(ctx); err != nil {
		return host.Status{}, err
	}
	status, err := installer.Controller.Status(ctx)
	if err != nil {
		return host.Status{}, err
	}
	if status.Build.Version != manifest.Tag || status.Build.Commit != manifest.Commit || status.Build.OS != "linux" || status.Build.Arch != "amd64" || status.ProtocolVersion != manifest.ProtocolVersion || !status.Ready {
		return host.Status{}, fmt.Errorf("incompatible Host handshake: %+v", status)
	}
	return status, nil
}

func (installer Installer) rollback(ctx context.Context, previousTarget string, hadPrevious bool, targetDirectory string, configChange configActivation) error {
	releaseErr := restoreCurrent(installer.Paths.Current, previousTarget, hadPrevious)
	configErr := installer.rollbackConfiguration(configChange)
	if releaseErr != nil || configErr != nil {
		return errors.Join(releaseErr, configErr)
	}
	if hadPrevious {
		if err := installer.Controller.Restart(ctx); err != nil {
			return err
		}
		if _, err := installer.Controller.Status(ctx); err != nil {
			return err
		}
	} else if err := installer.Controller.Stop(ctx); err != nil {
		return err
	}
	if err := os.RemoveAll(targetDirectory); err != nil {
		return fmt.Errorf("remove failed application release: %w", err)
	}
	return syncDirectory(installer.Paths.Releases)
}

func restoreCurrent(currentPath, previousTarget string, hadPrevious bool) error {
	if hadPrevious {
		return switchCurrent(currentPath, previousTarget)
	}
	if err := os.Remove(currentPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return syncDirectory(filepath.Dir(currentPath))
}

func (installer Installer) removeUnactivatedRelease(targetDirectory string, activationErr error) error {
	if err := os.RemoveAll(targetDirectory); err != nil {
		return errors.Join(activationErr, fmt.Errorf("remove unactivated application release: %w", err))
	}
	if err := syncDirectory(installer.Paths.Releases); err != nil {
		return errors.Join(activationErr, err)
	}
	return activationErr
}

func pruneReleases(releasesPath, activeTag, previousTag string) error {
	entries, err := os.ReadDir(releasesPath)
	if err != nil {
		return err
	}
	keep := map[string]bool{activeTag: true}
	if previousTag != "" {
		keep[previousTag] = true
	}
	var candidates []string
	for _, entry := range entries {
		if !release.ValidReleaseTag(entry.Name()) || keep[entry.Name()] {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing to prune non-directory release %q", entry.Name())
		}
		candidates = append(candidates, entry.Name())
	}
	sort.Strings(candidates)
	root, err := os.OpenRoot(releasesPath)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, candidate := range candidates {
		if err := root.RemoveAll(candidate); err != nil {
			return err
		}
	}
	return syncDirectory(releasesPath)
}

func clearStaging(root *os.Root, manifest Manifest) error {
	for _, name := range []string{
		manifest.Host.FileName,
		manifest.Guest.FileName,
		manifest.Builder.FileName,
		manifest.Kernel.FileName,
		manifest.Config.FileName,
		ManifestFileName,
	} {
		if err := root.Remove(name); err != nil {
			return err
		}
	}
	return nil
}

func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open directory %q for sync: %w", path, err)
	}
	defer directory.Close()
	if err := directory.Sync(); err != nil {
		return fmt.Errorf("sync directory %q: %w", path, err)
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
