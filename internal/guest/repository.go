package guest

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/nartc/nartctl/internal/protocol"
)

const (
	repositoryMarkerSchemaVersion = 1
	repositoryToolOutputBytes     = 64 * 1024
	repositoryGitPath             = "/usr/bin/git"
)

type repositoryMarker struct {
	SchemaVersion int                                           `json:"schemaVersion"`
	Repository    protocol.RepositoryMaterializationObservation `json:"repository"`
}

type boundedToolOutput struct {
	buffer    bytes.Buffer
	remaining int
	truncated bool
}

func (output *boundedToolOutput) Write(data []byte) (int, error) {
	originalLength := len(data)
	if len(data) > output.remaining {
		data = data[:output.remaining]
		output.truncated = true
	}
	if len(data) > 0 {
		_, _ = output.buffer.Write(data)
		output.remaining -= len(data)
	}
	return originalLength, nil
}

func materializeRepository(ctx context.Context, rootDirectory string, requestID protocol.RandomID, intent protocol.RepositoryMaterializationIntent) (protocol.RepositoryMaterializationObservation, error) {
	observation := protocol.RepositoryMaterializationObservation{
		RepositorySSHURL: intent.RepositorySSHURL,
		BaseCommit:       intent.BaseCommit,
		BundleDigest:     intent.BundleDigest,
		BundleSizeBytes:  intent.BundleSizeBytes,
		WorkspacePath:    intent.WorkspacePath,
	}
	workspacePath := filepath.Join(rootDirectory, strings.TrimPrefix(intent.WorkspacePath, "/"))
	markerPath := filepath.Join(workspacePath, ".nartctl", "repository.json")
	if marker, err := readRepositoryMarker(markerPath); err == nil {
		if !reflect.DeepEqual(marker.Repository, observation) {
			return protocol.RepositoryMaterializationObservation{}, errors.New("existing repository materialization marker differs from the request")
		}
		if err := verifyMaterializedRepository(ctx, workspacePath, observation); err != nil {
			return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("verify existing repository materialization: %w", err)
		}
		return observation, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return protocol.RepositoryMaterializationObservation{}, err
	}

	entries, err := os.ReadDir(workspacePath)
	if err != nil {
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("inspect repository workspace: %w", err)
	}
	if len(entries) != 0 {
		return protocol.RepositoryMaterializationObservation{}, errors.New("repository workspace is nonempty without a matching materialization marker")
	}

	bundle, err := base64.StdEncoding.DecodeString(intent.BundleBase64)
	if err != nil {
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("decode repository bundle: %w", err)
	}
	runtimeDirectory := filepath.Join(rootDirectory, "run", "nartctl", "repository")
	if err := os.MkdirAll(runtimeDirectory, 0o700); err != nil {
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("create repository runtime directory: %w", err)
	}
	bundlePath := filepath.Join(runtimeDirectory, string(requestID)+".bundle")
	if err := os.WriteFile(bundlePath, bundle, 0o600); err != nil {
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("write repository bundle: %w", err)
	}
	defer os.Remove(bundlePath)
	verificationRepository := filepath.Join(runtimeDirectory, string(requestID)+".verify.git")
	if err := os.RemoveAll(verificationRepository); err != nil {
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("remove stale repository verifier: %w", err)
	}
	defer os.RemoveAll(verificationRepository)
	if err := runGit(ctx, "init", "--bare", verificationRepository); err != nil {
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("create repository bundle verifier: %w", err)
	}
	if err := runGit(ctx, "-C", verificationRepository, "bundle", "verify", bundlePath); err != nil {
		return protocol.RepositoryMaterializationObservation{}, err
	}

	temporaryWorkspace := filepath.Join(filepath.Dir(workspacePath), ".nartctl-repository-"+string(requestID))
	if err := os.RemoveAll(temporaryWorkspace); err != nil {
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("remove stale private repository workspace: %w", err)
	}
	defer os.RemoveAll(temporaryWorkspace)
	if err := runGit(ctx, "clone", "--no-checkout", "--", bundlePath, temporaryWorkspace); err != nil {
		return protocol.RepositoryMaterializationObservation{}, err
	}
	commit := string(intent.BaseCommit)
	if err := runGit(ctx, "-C", temporaryWorkspace, "cat-file", "-e", commit+"^{commit}"); err != nil {
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("bundle does not contain base commit %s: %w", commit, err)
	}
	if err := runGit(ctx, "-C", temporaryWorkspace, "checkout", "--detach", "--force", commit); err != nil {
		return protocol.RepositoryMaterializationObservation{}, err
	}
	if err := runGit(ctx, "-C", temporaryWorkspace, "remote", "set-url", "origin", intent.RepositorySSHURL); err != nil {
		return protocol.RepositoryMaterializationObservation{}, err
	}
	markerPath = filepath.Join(temporaryWorkspace, ".nartctl", "repository.json")
	if err := writeRepositoryMarker(markerPath, repositoryMarker{
		SchemaVersion: repositoryMarkerSchemaVersion,
		Repository:    observation,
	}); err != nil {
		return protocol.RepositoryMaterializationObservation{}, err
	}
	if err := os.Remove(workspacePath); err != nil {
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("replace empty repository workspace: %w", err)
	}
	if err := os.Rename(temporaryWorkspace, workspacePath); err != nil {
		_ = os.Mkdir(workspacePath, 0o755)
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("publish repository workspace: %w", err)
	}
	if err := syncDirectory(filepath.Dir(workspacePath)); err != nil {
		return protocol.RepositoryMaterializationObservation{}, err
	}
	if err := verifyMaterializedRepository(ctx, workspacePath, observation); err != nil {
		return protocol.RepositoryMaterializationObservation{}, fmt.Errorf("verify published repository materialization: %w", err)
	}
	return observation, nil
}

func verifyMaterializedRepository(ctx context.Context, workspacePath string, observation protocol.RepositoryMaterializationObservation) error {
	if err := runGit(ctx, "-C", workspacePath, "cat-file", "-e", string(observation.BaseCommit)+"^{commit}"); err != nil {
		return err
	}
	origin, err := gitOutput(ctx, "-C", workspacePath, "remote", "get-url", "origin")
	if err != nil {
		return err
	}
	if strings.TrimSpace(origin) != observation.RepositorySSHURL {
		return fmt.Errorf("repository origin is %q, expected %q", strings.TrimSpace(origin), observation.RepositorySSHURL)
	}
	return nil
}

func runGit(ctx context.Context, arguments ...string) error {
	_, err := gitOutput(ctx, arguments...)
	return err
}

func gitOutput(ctx context.Context, arguments ...string) (string, error) {
	command := repositoryGitCommand(ctx, arguments...)
	output := &boundedToolOutput{remaining: repositoryToolOutputBytes}
	command.Stdout = output
	command.Stderr = output
	if err := command.Run(); err != nil {
		detail := strings.TrimSpace(output.buffer.String())
		if output.truncated {
			detail += " [output truncated]"
		}
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("run git %q: %s", arguments, detail)
	}
	return output.buffer.String(), nil
}

func repositoryGitCommand(ctx context.Context, arguments ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, repositoryGitPath, arguments...)
	command.Env = append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
	)
	return command
}

func readRepositoryMarker(path string) (repositoryMarker, error) {
	file, err := os.Open(path)
	if err != nil {
		return repositoryMarker{}, err
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, 64*1024))
	decoder.DisallowUnknownFields()
	var marker repositoryMarker
	if err := decoder.Decode(&marker); err != nil {
		return repositoryMarker{}, fmt.Errorf("decode repository materialization marker: %w", err)
	}
	if marker.SchemaVersion != repositoryMarkerSchemaVersion {
		return repositoryMarker{}, fmt.Errorf("unsupported repository materialization marker schema %d", marker.SchemaVersion)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return repositoryMarker{}, errors.New("repository materialization marker contains trailing JSON values")
	}
	return marker, nil
}

func writeRepositoryMarker(path string, marker repositoryMarker) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create repository marker directory: %w", err)
	}
	encoded, err := json.Marshal(marker)
	if err != nil {
		return fmt.Errorf("encode repository materialization marker: %w", err)
	}
	temporaryPath := path + ".partial"
	file, err := os.OpenFile(temporaryPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("create repository materialization marker: %w", err)
	}
	remove := true
	defer func() {
		if remove {
			_ = os.Remove(temporaryPath)
		}
	}()
	if _, err := file.Write(encoded); err != nil {
		file.Close()
		return fmt.Errorf("write repository materialization marker: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("sync repository materialization marker: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close repository materialization marker: %w", err)
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return fmt.Errorf("publish repository materialization marker: %w", err)
	}
	remove = false
	return syncDirectory(filepath.Dir(path))
}

func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open directory for sync: %w", err)
	}
	defer directory.Close()
	if err := directory.Sync(); err != nil {
		return fmt.Errorf("sync directory: %w", err)
	}
	return nil
}
