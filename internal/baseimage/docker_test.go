package baseimage

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/nartc/nartctl/internal/imagebuilder"
)

type recordedProcess struct {
	program   string
	arguments []string
}

type recordingRunner struct {
	calls           []recordedProcess
	inspectResponse []byte
}

func (runner *recordingRunner) Run(_ context.Context, program string, arguments []string) ([]byte, error) {
	runner.calls = append(runner.calls, recordedProcess{program: program, arguments: append([]string(nil), arguments...)})
	if strings.Contains(strings.Join(arguments, " "), "image inspect") {
		if runner.inspectResponse != nil {
			return runner.inspectResponse, nil
		}
		return []byte(`{"id":"sha256:2222222222222222222222222222222222222222222222222222222222222222","repoDigests":["registry.example/base@sha256:1111111111111111111111111111111111111111111111111111111111111111"],"os":"linux","architecture":"amd64","labels":null}`), nil
	}
	return []byte("ok"), nil
}

func TestDockerEngineLoadsAndVerifiesClosedBuilderIdentity(t *testing.T) {
	t.Parallel()

	expected := imagebuilder.BuilderIdentity{
		Name: "nartctl-image-builder", Version: "v1.2.3",
		Commit: strings.Repeat("a", 40), OS: "linux", Arch: "amd64",
	}
	labels := map[string]string{
		BuilderLabelFormat: "nartctl-image-builder-v1", BuilderLabelName: expected.Name,
		BuilderLabelVersion: expected.Version, BuilderLabelCommit: expected.Commit,
		BuilderLabelOS: expected.OS, BuilderLabelArch: expected.Arch,
	}
	response, err := json.Marshal(ImageIdentity{
		ID: "sha256:" + strings.Repeat("2", 64), OS: "linux", Architecture: "amd64", Labels: labels,
	})
	if err != nil {
		t.Fatal(err)
	}
	runner := &recordingRunner{inspectResponse: response}
	engine := DockerEngine{BinaryPath: "/usr/bin/docker", Host: "unix:///run/nartctl-docker/docker.sock", Runner: runner}
	installation, err := engine.LoadBuilder(context.Background(), "/private/builder.oci.tar", expected)
	if err != nil {
		t.Fatal(err)
	}
	if installation.ImageID != "sha256:"+strings.Repeat("2", 64) || installation.Identity != expected {
		t.Fatalf("unexpected builder installation: %+v", installation)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("unexpected command count: %d", len(runner.calls))
	}
	assertArgumentsContainInOrder(t, runner.calls[0].arguments,
		"image", "load", "--input", "/private/builder.oci.tar",
	)
	assertArgumentsContainInOrder(t, runner.calls[1].arguments,
		"image", "inspect", "--format",
	)
}

func TestDockerEngineRejectsBuilderWithExtraLabel(t *testing.T) {
	t.Parallel()

	expected := imagebuilder.BuilderIdentity{
		Name: "nartctl-image-builder", Version: "v1.2.3",
		Commit: strings.Repeat("a", 40), OS: "linux", Arch: "amd64",
	}
	response, err := json.Marshal(ImageIdentity{
		ID: "sha256:" + strings.Repeat("2", 64), OS: "linux", Architecture: "amd64",
		Labels: map[string]string{
			BuilderLabelFormat: "nartctl-image-builder-v1", BuilderLabelName: expected.Name,
			BuilderLabelVersion: expected.Version, BuilderLabelCommit: expected.Commit,
			BuilderLabelOS: expected.OS, BuilderLabelArch: expected.Arch, "unexpected": "label",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	runner := &recordingRunner{inspectResponse: response}
	engine := DockerEngine{BinaryPath: "/usr/bin/docker", Host: "unix:///run/nartctl-docker/docker.sock", Runner: runner}
	if _, err := engine.LoadBuilder(context.Background(), "/private/builder.oci.tar", expected); err == nil || !strings.Contains(err.Error(), "expected 6") {
		t.Fatalf("unexpected extra-label result: %v", err)
	}
}

func TestDockerEngineUsesExactPullAndClosedInspectShape(t *testing.T) {
	t.Parallel()

	runner := &recordingRunner{}
	engine := DockerEngine{BinaryPath: "/usr/bin/docker", Host: "unix:///run/nartctl-docker/docker.sock", Runner: runner}
	image := "registry.example/base@sha256:" + strings.Repeat("1", 64)
	identity, err := engine.PullExact(context.Background(), image, "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if identity.Architecture != "amd64" || identity.OS != "linux" {
		t.Fatalf("unexpected identity: %+v", identity)
	}
	if len(runner.calls) != 2 {
		t.Fatalf("unexpected command count: %d", len(runner.calls))
	}
	assertArgumentsContainInOrder(t, runner.calls[0].arguments,
		"--host", engine.Host, "image", "pull", "--platform", "linux/amd64", image,
	)
	assertArgumentsContainInOrder(t, runner.calls[1].arguments,
		"--host", engine.Host, "image", "inspect", "--format",
	)
	format := runner.calls[1].arguments[len(runner.calls[1].arguments)-2]
	if !strings.Contains(format, `index .Config "Labels"`) || strings.Contains(format, ".Config.Labels") {
		t.Fatalf("inspect does not tolerate an image without a Labels key: %s", format)
	}
	if identity.Labels != nil {
		t.Fatalf("unlabeled source image returned labels: %#v", identity.Labels)
	}
}

func TestDockerEngineBuilderRunHasNoNetworkSocketOrWritableInput(t *testing.T) {
	t.Parallel()

	runner := &recordingRunner{}
	engine := DockerEngine{BinaryPath: "/usr/bin/docker", Host: "unix:///run/nartctl-docker/docker.sock", Runner: runner}
	imageID := "sha256:" + strings.Repeat("3", 64)
	if err := engine.RunBuilder(context.Background(), BuilderRun{
		ImageID: imageID, InputDirectory: "/private/input", OutputDirectory: "/private/output",
	}); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("unexpected command count: %d", len(runner.calls))
	}
	arguments := runner.calls[0].arguments
	joined := strings.Join(arguments, " ")
	for _, expected := range []string{
		"--network none", "--read-only", "--security-opt no-new-privileges",
		"--cap-drop ALL", "--pids-limit 128", "--cpus 2", "--memory 2048m",
		"/private/input:/input:ro,Z", "/private/output:/output:rw,Z",
		imageID + " --request /input/request.json --rootfs /input/rootfs.tar --guest /input/nartctl-guest --output /output",
	} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("builder command is missing %q:\n%s", expected, joined)
		}
	}
	if strings.Contains(joined, "docker.sock:/") {
		t.Fatalf("builder received a Docker socket mount:\n%s", joined)
	}
}

func TestDockerEngineCreatesButNeverStartsSourceContainer(t *testing.T) {
	t.Parallel()

	runner := &recordingRunner{}
	engine := DockerEngine{BinaryPath: "/usr/bin/docker", Host: "unix:///run/nartctl-docker/docker.sock", Runner: runner}
	image := "registry.example/base@sha256:" + strings.Repeat("1", 64)
	if err := engine.CreateSource(context.Background(), image, "amd64", "nartctl-source-fixture"); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(runner.calls[0].arguments, " ")
	if !strings.Contains(joined, "container create") || strings.Contains(joined, " start ") || strings.Contains(joined, " run ") {
		t.Fatalf("unexpected source-container command: %s", joined)
	}
}

func assertArgumentsContainInOrder(t *testing.T, actual []string, expected ...string) {
	t.Helper()
	index := 0
	for _, value := range actual {
		if index < len(expected) && value == expected[index] {
			index++
		}
	}
	if index != len(expected) {
		t.Fatalf("arguments do not contain expected sequence\nactual: %+v\nexpected: %+v", actual, expected)
	}
}
