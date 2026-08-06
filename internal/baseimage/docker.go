package baseimage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/nartc/nartctl/internal/imagebuilder"
)

const (
	MaximumDockerOutputBytes = 1024 * 1024
	BuilderLabelFormat       = "org.nartctl.format"
	BuilderLabelName         = "org.nartctl.name"
	BuilderLabelVersion      = "org.nartctl.version"
	BuilderLabelCommit       = "org.nartctl.commit"
	BuilderLabelOS           = "org.nartctl.os"
	BuilderLabelArch         = "org.nartctl.arch"
	builderCPUs              = "2"
	builderMemory            = "2048m"
	builderPIDs              = "128"
	builderTmpfs             = "/tmp:rw,noexec,nosuid,nodev,size=1g,mode=0700"
)

type ImageIdentity struct {
	ID           string            `json:"id"`
	RepoDigests  []string          `json:"repoDigests"`
	OS           string            `json:"os"`
	Architecture string            `json:"architecture"`
	Labels       map[string]string `json:"labels"`
}

type BuilderInstallation struct {
	ImageID  string
	Identity imagebuilder.BuilderIdentity
}

type BuilderRun struct {
	ImageID         string
	InputDirectory  string
	OutputDirectory string
}

type Engine interface {
	PullExact(context.Context, string, string) (ImageIdentity, error)
	CreateSource(context.Context, string, string, string) error
	ExportSource(context.Context, string, string) error
	RemoveSource(context.Context, string) error
	RunBuilder(context.Context, BuilderRun) error
}

type ProcessRunner interface {
	Run(context.Context, string, []string) ([]byte, error)
}

type DockerEngine struct {
	BinaryPath string
	Host       string
	Runner     ProcessRunner
}

type SystemProcessRunner struct{}

func (engine DockerEngine) PullExact(ctx context.Context, image, architecture string) (ImageIdentity, error) {
	if err := engine.validate(); err != nil {
		return ImageIdentity{}, err
	}
	platform := "linux/" + architecture
	if _, err := engine.run(ctx, "image", "pull", "--platform", platform, image); err != nil {
		return ImageIdentity{}, fmt.Errorf("pull exact source image: %w", err)
	}
	return engine.inspect(ctx, image)
}

func (engine DockerEngine) LoadBuilder(ctx context.Context, archivePath string, expected imagebuilder.BuilderIdentity) (BuilderInstallation, error) {
	if err := imagebuilder.ValidateBuilderIdentity(expected); err != nil {
		return BuilderInstallation{}, err
	}
	if archivePath == "" || archivePath[0] != '/' {
		return BuilderInstallation{}, errors.New("builder archive path must be absolute")
	}
	if _, err := engine.run(ctx, "image", "load", "--input", archivePath); err != nil {
		return BuilderInstallation{}, fmt.Errorf("load image-builder archive: %w", err)
	}
	reference := BuilderReference(expected)
	identity, err := engine.inspect(ctx, reference)
	if err != nil {
		return BuilderInstallation{}, fmt.Errorf("inspect loaded image-builder: %w", err)
	}
	if err := validateBuilderImageIdentity(identity, expected); err != nil {
		return BuilderInstallation{}, err
	}
	return BuilderInstallation{ImageID: identity.ID, Identity: expected}, nil
}

func (engine DockerEngine) RemoveBuilder(ctx context.Context, installation BuilderInstallation) error {
	if err := imagebuilder.ValidateBuilderIdentity(installation.Identity); err != nil {
		return err
	}
	if _, err := engine.run(ctx, "image", "rm", BuilderReference(installation.Identity)); err != nil {
		return fmt.Errorf("remove candidate image-builder: %w", err)
	}
	return nil
}

func BuilderReference(identity imagebuilder.BuilderIdentity) string {
	return fmt.Sprintf("nartctl-image-builder:%s-%s", identity.Version, identity.Arch)
}

func (engine DockerEngine) CreateSource(ctx context.Context, image, architecture, name string) error {
	_, err := engine.run(
		ctx,
		"container", "create",
		"--name", name,
		"--platform", "linux/"+architecture,
		"--network", "none",
		image,
	)
	if err != nil {
		return fmt.Errorf("create source container without starting it: %w", err)
	}
	return nil
}

func (engine DockerEngine) ExportSource(ctx context.Context, name, outputPath string) error {
	if _, err := engine.run(ctx, "container", "export", "--output", outputPath, name); err != nil {
		return fmt.Errorf("export source-container rootfs: %w", err)
	}
	return nil
}

func (engine DockerEngine) RemoveSource(ctx context.Context, name string) error {
	if _, err := engine.run(ctx, "container", "rm", name); err != nil {
		return fmt.Errorf("remove source container: %w", err)
	}
	return nil
}

func (engine DockerEngine) RunBuilder(ctx context.Context, run BuilderRun) error {
	arguments := []string{
		"container", "run", "--rm",
		"--network", "none",
		"--read-only",
		"--security-opt", "no-new-privileges",
		"--cap-drop", "ALL",
		"--cap-add", "CHOWN",
		"--cap-add", "DAC_OVERRIDE",
		"--cap-add", "FOWNER",
		"--cap-add", "FSETID",
		"--pids-limit", builderPIDs,
		"--cpus", builderCPUs,
		"--memory", builderMemory,
		"--memory-swap", builderMemory,
		"--tmpfs", builderTmpfs,
		"--volume", run.InputDirectory + ":/input:ro,Z",
		"--volume", run.OutputDirectory + ":/output:rw,Z",
		run.ImageID,
		"--request", "/input/request.json",
		"--rootfs", "/input/rootfs.tar",
		"--guest", "/input/nartctl-guest",
		"--output", "/output",
	}
	if _, err := engine.run(ctx, arguments...); err != nil {
		return fmt.Errorf("run networkless image-builder container: %w", err)
	}
	return nil
}

func (engine DockerEngine) validate() error {
	if engine.BinaryPath == "" || engine.BinaryPath[0] != '/' {
		return errors.New("Docker binary path must be absolute")
	}
	if engine.Host == "" || !strings.HasPrefix(engine.Host, "unix:///") {
		return errors.New("Docker Host must be an absolute Unix socket URL")
	}
	if engine.Runner == nil {
		return errors.New("Docker process runner is required")
	}
	return nil
}

func (engine DockerEngine) run(ctx context.Context, arguments ...string) ([]byte, error) {
	if err := engine.validate(); err != nil {
		return nil, err
	}
	fullArguments := append([]string{"--host", engine.Host}, arguments...)
	return engine.Runner.Run(ctx, engine.BinaryPath, fullArguments)
}

func (engine DockerEngine) inspect(ctx context.Context, image string) (ImageIdentity, error) {
	format := `{"id":{{json .Id}},"repoDigests":{{json .RepoDigests}},"os":{{json .Os}},"architecture":{{json .Architecture}},"labels":{{json (index .Config "Labels")}}}`
	output, err := engine.run(ctx, "image", "inspect", "--format", format, image)
	if err != nil {
		return ImageIdentity{}, err
	}
	var identity ImageIdentity
	decoder := json.NewDecoder(bytes.NewReader(output))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&identity); err != nil {
		return ImageIdentity{}, fmt.Errorf("decode image identity: %w", err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return ImageIdentity{}, fmt.Errorf("decode image identity: %w", err)
	}
	return identity, nil
}

func validateBuilderImageIdentity(actual ImageIdentity, expected imagebuilder.BuilderIdentity) error {
	if !imageIDPattern.MatchString(actual.ID) {
		return fmt.Errorf("loaded builder returned invalid image ID %q", actual.ID)
	}
	if actual.OS != expected.OS || actual.Architecture != expected.Arch {
		return fmt.Errorf("loaded builder selected %s/%s, expected %s/%s", actual.OS, actual.Architecture, expected.OS, expected.Arch)
	}
	expectedLabels := map[string]string{
		BuilderLabelFormat:  "nartctl-image-builder-v1",
		BuilderLabelName:    expected.Name,
		BuilderLabelVersion: expected.Version,
		BuilderLabelCommit:  expected.Commit,
		BuilderLabelOS:      expected.OS,
		BuilderLabelArch:    expected.Arch,
	}
	if len(actual.Labels) != len(expectedLabels) {
		return fmt.Errorf("loaded builder has %d labels, expected %d", len(actual.Labels), len(expectedLabels))
	}
	for name, value := range expectedLabels {
		if actual.Labels[name] != value {
			return fmt.Errorf("loaded builder label %q does not match expected identity", name)
		}
	}
	return nil
}

func (SystemProcessRunner) Run(ctx context.Context, program string, arguments []string) ([]byte, error) {
	command := exec.CommandContext(ctx, program, arguments...)
	output := &boundedOutput{remaining: MaximumDockerOutputBytes}
	command.Stdout = output
	command.Stderr = output
	if err := command.Run(); err != nil {
		return nil, fmt.Errorf("run %q: %w: %s", program, err, strings.TrimSpace(output.String()))
	}
	return output.Bytes(), nil
}

type boundedOutput struct {
	buffer    bytes.Buffer
	remaining int
}

func (output *boundedOutput) Write(value []byte) (int, error) {
	written := len(value)
	if output.remaining > 0 {
		keep := min(len(value), output.remaining)
		_, _ = output.buffer.Write(value[:keep])
		output.remaining -= keep
	}
	return written, nil
}

func (output *boundedOutput) Bytes() []byte {
	return output.buffer.Bytes()
}

func (output *boundedOutput) String() string {
	return output.buffer.String()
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
