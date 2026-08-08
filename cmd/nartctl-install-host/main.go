package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/nartc/nartctl/internal/baseimage"
	"github.com/nartc/nartctl/internal/host"
	"github.com/nartc/nartctl/internal/hostinstall"
	"github.com/nartc/nartctl/internal/hostinventory"
	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/runner/firecracker"
)

const (
	stagingParent = "/var/tmp/nartctl-installer"
	stagingPath   = "/var/tmp/nartctl-installer/incoming"
	releasesPath  = "/opt/nartctl/releases"
	currentPath   = "/opt/nartctl/current"
	configPath    = "/etc/nartctl/host.yaml"
	lockPath      = "/run/lock/nartctl-install-host.lock"
	adminUser     = "nartctower"
	serviceUser   = "nartctl"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 1 {
		return errors.New("nartctl-install-host accepts no arguments")
	}
	if os.Geteuid() != 0 {
		return errors.New("nartctl-install-host must run as root")
	}
	lock, err := acquireLock()
	if err != nil {
		return err
	}
	defer func() {
		_ = syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
		_ = lock.Close()
	}()
	if err := validateStagingOwnership(); err != nil {
		return err
	}
	controller := hostinstall.SystemdController{
		SystemctlPath:    "/usr/bin/systemctl",
		Unit:             "nartctl-host.service",
		SocketPath:       host.DefaultSocketPath,
		HandshakeTimeout: 15 * time.Second,
		PollInterval:     100 * time.Millisecond,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	configGID, err := accountGroupID(serviceUser)
	if err != nil {
		return err
	}
	result, err := (hostinstall.Installer{
		Paths: hostinstall.Paths{
			Staging:  stagingPath,
			Releases: releasesPath,
			Current:  currentPath,
		},
		Config: hostinstall.ConfigTarget{
			Path:     configPath,
			OwnerUID: 0,
			OwnerGID: configGID,
		},
		Controller: controller,
		Builders:   dockerBuilderFactory{},
		Preflight:  sandboxPreflight{},
	}).Install(ctx)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		SchemaVersion int         `json:"schemaVersion"`
		Result        interface{} `json:"result"`
	}{SchemaVersion: 1, Result: result})
}

type sandboxPreflight struct{}

func (sandboxPreflight) Inspect(
	ctx context.Context,
	config host.Config,
	protocolVersion int,
) ([]protocol.ObservedSandboxInventory, error) {
	bootID, err := host.LoadBootID(host.DefaultBootIDPath)
	if err != nil {
		return nil, err
	}
	runtimeDirectory := filepath.Join(config.Storage.DataDir, "runtime")
	nativeRuntime, err := firecracker.New(firecracker.Options{
		FirecrackerPath: config.Firecracker.BinaryPath,
		StateDir:        runtimeDirectory,
		BootID:          bootID,
	})
	if err != nil {
		return nil, err
	}
	return (hostinventory.Collector{
		DataDirectory:    config.Storage.DataDir,
		RuntimeDirectory: runtimeDirectory,
		Platform:         config.Platform,
		ProtocolVersion:  protocolVersion,
		Runtime:          nativeRuntime,
	}).Collect(ctx)
}

type dockerBuilderFactory struct{}

func (dockerBuilderFactory) ForConfig(config host.Config) (hostinstall.BuilderManager, error) {
	if config.Docker == nil {
		return nil, errors.New("Host configuration must declare Docker before installing image-builder assets")
	}
	return baseimage.DockerEngine{
		BinaryPath: config.Docker.BinaryPath,
		Host:       config.Docker.Host,
		Runner:     baseimage.SystemProcessRunner{},
	}, nil
}

func acquireLock() (*os.File, error) {
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open root installer lock: %w", err)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		return nil, fmt.Errorf("another Host installation is active: %w", err)
	}
	return lock, nil
}

func validateStagingOwnership() error {
	account, err := user.Lookup(adminUser)
	if err != nil {
		return fmt.Errorf("look up installer administrator %q: %w", adminUser, err)
	}
	uid, err := strconv.ParseUint(account.Uid, 10, 32)
	if err != nil {
		return fmt.Errorf("parse installer administrator UID: %w", err)
	}
	gid, err := strconv.ParseUint(account.Gid, 10, 32)
	if err != nil {
		return fmt.Errorf("parse installer administrator GID: %w", err)
	}
	if err := validateOwnedDirectory(stagingParent, 0, 0, 0o755); err != nil {
		return err
	}
	return validateOwnedDirectory(stagingPath, uint32(uid), uint32(gid), 0o700)
}

func accountGroupID(accountName string) (int, error) {
	account, err := user.Lookup(accountName)
	if err != nil {
		return 0, fmt.Errorf("look up account %q: %w", accountName, err)
	}
	gid, err := strconv.ParseUint(account.Gid, 10, 31)
	if err != nil {
		return 0, fmt.Errorf("parse account %q GID: %w", accountName, err)
	}
	return int(gid), nil
}

func validateOwnedDirectory(path string, uid, gid uint32, mode os.FileMode) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect fixed directory %q: %w", path, err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("fixed path %q is not a real directory", path)
	}
	if info.Mode().Perm() != mode {
		return fmt.Errorf("fixed directory %q has mode %04o, expected %04o", path, info.Mode().Perm(), mode)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("fixed directory %q ownership is unavailable", path)
	}
	if stat.Uid != uid || stat.Gid != gid {
		return fmt.Errorf("fixed directory %q has owner %d:%d, expected %d:%d", path, stat.Uid, stat.Gid, uid, gid)
	}
	return nil
}
