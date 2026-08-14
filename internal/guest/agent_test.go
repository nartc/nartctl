package guest

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/sshagentrelay"
)

func testGuestHello() protocol.GuestHello {
	return protocol.GuestHello{
		Tag:                          "GuestHello",
		ProtocolVersion:              protocol.Version,
		SandboxID:                    "33333333-3333-4333-8333-333333333333",
		GuestBootID:                  "88888888-8888-4888-8888-888888888888",
		AgentVersion:                 "test",
		PreparedImageRevision:        "simple-linux-amd64-v1",
		ConfiguredTemplateRevisionID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
	}
}

func connectedAgent(t *testing.T) (*Client, func()) {
	return connectedAgentWith(t, Agent{Hello: testGuestHello()})
}

func connectedAgentWith(t *testing.T, agent Agent) (*Client, func()) {
	t.Helper()
	agentConnection, hostConnection := net.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- agent.Serve(ctx, agentConnection)
	}()
	client := NewClient(hostConnection)
	cleanup := func() {
		_ = client.Close()
		cancel()
		err := <-done
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrClosedPipe) && !errors.Is(err, net.ErrClosed) {
			t.Errorf("Guest agent stopped: %v", err)
		}
	}
	return client, cleanup
}

func TestGuestMaterializesExactRepositoryBundleAndReplaysWithoutReset(t *testing.T) {
	t.Parallel()
	if _, err := os.Stat(repositoryGitPath); err != nil {
		t.Skip("git is unavailable")
	}
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, source, "init")
	runTestGit(t, source, "config", "user.name", "nartctl test")
	runTestGit(t, source, "config", "user.email", "nartctl@example.invalid")
	if err := os.WriteFile(filepath.Join(source, "proof.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runTestGit(t, source, "add", "proof.txt")
	runTestGit(t, source, "commit", "-m", "base")
	baseCommit := strings.TrimSpace(runTestGit(t, source, "rev-parse", "HEAD"))
	bundlePath := filepath.Join(root, "repository.bundle")
	runTestGit(t, source, "bundle", "create", bundlePath, "HEAD")
	bundle, err := os.ReadFile(bundlePath)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(bundle)
	guestRoot := filepath.Join(root, "guest")
	if err := os.MkdirAll(filepath.Join(guestRoot, "workspace"), 0o755); err != nil {
		t.Fatal(err)
	}
	client, cleanup := connectedAgentWith(t, Agent{Hello: testGuestHello(), RootDirectory: guestRoot})
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := client.Handshake(ctx, testGuestHello().SandboxID); err != nil {
		t.Fatal(err)
	}
	intent := protocol.RepositoryMaterializationIntent{
		RepositorySSHURL: "git@github.com:nartc/nartctl.git",
		BaseCommit:       protocol.GitCommit(baseCommit),
		BundleDigest:     protocol.Sha256Digest(fmt.Sprintf("sha256:%x", digest[:])),
		BundleSizeBytes:  uint64(len(bundle)),
		BundleBase64:     base64.StdEncoding.EncodeToString(bundle),
		WorkspacePath:    "/workspace",
	}
	first, err := client.MaterializeRepository(ctx, RepositoryMaterialization{Intent: intent, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if string(first.BaseCommit) != baseCommit || first.RepositorySSHURL != intent.RepositorySSHURL {
		t.Fatalf("materialization evidence = %#v", first)
	}
	workspace := filepath.Join(guestRoot, "workspace")
	if head := strings.TrimSpace(runTestGit(t, workspace, "rev-parse", "HEAD")); head != baseCommit {
		t.Fatalf("materialized HEAD = %s", head)
	}
	if origin := strings.TrimSpace(runTestGit(t, workspace, "remote", "get-url", "origin")); origin != intent.RepositorySSHURL {
		t.Fatalf("materialized origin = %s", origin)
	}
	if err := os.WriteFile(filepath.Join(workspace, "proof.txt"), []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := client.MaterializeRepository(ctx, RepositoryMaterialization{Intent: intent, Timeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if second != first {
		t.Fatalf("replayed materialization = %#v, want %#v", second, first)
	}
	contents, err := os.ReadFile(filepath.Join(workspace, "proof.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(contents) != "changed\n" {
		t.Fatalf("replay reset writable checkout: %q", contents)
	}
}

func TestRepositoryGitCommandDoesNotRequirePath(t *testing.T) {
	t.Parallel()
	if _, err := os.Stat(repositoryGitPath); err != nil {
		t.Skip("git is unavailable")
	}
	command := repositoryGitCommand(context.Background(), "--version")
	command.Env = []string{
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
	}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("fixed-path Git command failed without PATH: %v\n%s", err, output)
	}
	if command.Path != repositoryGitPath {
		t.Fatalf("Git command path = %q, want %q", command.Path, repositoryGitPath)
	}
}

func runTestGit(t *testing.T, directory string, arguments ...string) string {
	t.Helper()
	command := exec.Command(repositoryGitPath, append([]string{"-C", directory}, arguments...)...)
	command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "LC_ALL=C")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %q failed: %v\n%s", arguments, err, output)
	}
	return string(output)
}

func TestGuestHandshakeRunsCommandAndStreamsOrderedOutput(t *testing.T) {
	t.Parallel()

	client, cleanup := connectedAgent(t)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	hello, err := client.Handshake(ctx, testGuestHello().SandboxID)
	if err != nil {
		t.Fatal(err)
	}
	if hello.GuestBootID != testGuestHello().GuestBootID {
		t.Fatalf("Guest boot ID = %s", hello.GuestBootID)
	}

	var chunks []OutputChunk
	result, err := client.RunCommand(ctx, Command{
		Argv:           []string{"/bin/sh", "-c", "printf stdout-value; printf stderr-value >&2"},
		Environment:    map[string]string{},
		Timeout:        2 * time.Second,
		MaxOutputBytes: 1024,
	}, func(chunk OutputChunk) error {
		chunks = append(chunks, chunk)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 0 || result.TimedOut || result.OutputTruncated {
		t.Fatalf("command result = %#v", result)
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	for index, chunk := range chunks {
		if chunk.Sequence != uint64(index+1) {
			t.Fatalf("chunk sequence = %d at index %d", chunk.Sequence, index)
		}
		switch chunk.Stream {
		case "stdout":
			stdout.Write(chunk.Data)
		case "stderr":
			stderr.Write(chunk.Data)
		default:
			t.Fatalf("unexpected stream %q", chunk.Stream)
		}
	}
	if stdout.String() != "stdout-value" || stderr.String() != "stderr-value" {
		t.Fatalf("stdout = %q, stderr = %q", stdout.String(), stderr.String())
	}
}

type recordingSSHAgent struct {
	mutex    sync.Mutex
	requests [][]byte
}

func (agent *recordingSSHAgent) RoundTrip(_ context.Context, request []byte) ([]byte, error) {
	agent.mutex.Lock()
	agent.requests = append(agent.requests, append([]byte(nil), request...))
	agent.mutex.Unlock()
	if !bytes.Equal(request, []byte{11}) {
		return nil, fmt.Errorf("unexpected SSH-agent request %x", request)
	}
	return []byte{12, 0, 0, 0, 0}, nil
}

func TestGuestCommandRelaysSSHAgentPacketWithinCommandLifetime(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "ga-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	forwarder := &recordingSSHAgent{}
	client, cleanup := connectedAgentWith(t, Agent{Hello: testGuestHello(), RootDirectory: root})
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := client.Handshake(ctx, testGuestHello().SandboxID); err != nil {
		t.Fatal(err)
	}
	result, err := client.RunCommand(ctx, Command{
		Argv: []string{os.Args[0], "-test.run=^TestGuestSSHAgentHelper$"},
		Environment: map[string]string{
			"NARTCTL_GUEST_SSH_AGENT_HELPER": "1",
		},
		Timeout:        5 * time.Second,
		MaxOutputBytes: 4096,
		SSHAgent:       forwarder,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 0 || result.TimedOut || result.OutputTruncated {
		t.Fatalf("relay helper result = %#v", result)
	}
	forwarder.mutex.Lock()
	requests := append([][]byte(nil), forwarder.requests...)
	forwarder.mutex.Unlock()
	if len(requests) != 1 || !bytes.Equal(requests[0], []byte{11}) {
		t.Fatalf("forwarded SSH-agent requests = %x", requests)
	}
	socketPath := filepath.Join(root, "run", "nartctl", "ssh-agent.sock")
	if _, err := os.Lstat(socketPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("command-scoped SSH-agent socket was retained: %v", err)
	}
}

func TestGuestSSHAgentHelper(t *testing.T) {
	if os.Getenv("NARTCTL_GUEST_SSH_AGENT_HELPER") != "1" {
		return
	}
	socketPath := os.Getenv("SSH_AUTH_SOCK")
	gitSSHCommand := os.Getenv("GIT_SSH_COMMAND")
	if !strings.Contains(gitSSHCommand, "ssh -4") || !strings.Contains(gitSSHCommand, "StrictHostKeyChecking=yes") || !strings.Contains(gitSSHCommand, "UserKnownHostsFile=/etc/ssh/ssh_known_hosts") {
		t.Fatalf("GIT_SSH_COMMAND = %q", gitSSHCommand)
	}
	connection, err := net.Dial("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer connection.Close()
	if err := sshagentrelay.WritePacket(connection, []byte{11}); err != nil {
		t.Fatal(err)
	}
	response, err := sshagentrelay.ReadPacket(connection)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(response, []byte{12, 0, 0, 0, 0}) {
		t.Fatalf("SSH-agent response = %x", response)
	}
}

func TestGuestCommandOutputIsBoundedAndReportsTruncation(t *testing.T) {
	t.Parallel()

	client, cleanup := connectedAgent(t)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.Handshake(ctx, testGuestHello().SandboxID); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	result, err := client.RunCommand(ctx, Command{
		Argv:           []string{"/bin/sh", "-c", "printf 1234567890"},
		Environment:    map[string]string{},
		Timeout:        2 * time.Second,
		MaxOutputBytes: 5,
	}, func(chunk OutputChunk) error {
		output.Write(chunk.Data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if output.String() != "12345" || !result.OutputTruncated {
		t.Fatalf("output = %q, result = %#v", output.String(), result)
	}
}

func TestGuestCommandTimeoutKillsTheProcessGroup(t *testing.T) {
	t.Parallel()

	client, cleanup := connectedAgent(t)
	defer cleanup()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.Handshake(ctx, testGuestHello().SandboxID); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	result, err := client.RunCommand(ctx, Command{
		Argv:           []string{"/bin/sh", "-c", "sleep 5"},
		Environment:    map[string]string{},
		Timeout:        time.Second,
		MaxOutputBytes: 1024,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !result.TimedOut || result.ExitCode == 0 {
		t.Fatalf("timeout result = %#v", result)
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("timed-out process group took %s to stop", elapsed)
	}
}

func TestGuestClientRejectsOutputSequenceGap(t *testing.T) {
	t.Parallel()

	serverConnection, clientConnection := net.Pipe()
	done := make(chan error, 1)
	go func() {
		defer serverConnection.Close()
		writer := &frameWriter{writer: serverConnection}
		if err := writer.write(testGuestHello()); err != nil {
			done <- err
			return
		}
		requestBytes, err := readFrame(bufio.NewReaderSize(serverConnection, 64*1024))
		if err != nil {
			done <- err
			return
		}
		message, err := protocol.Decode(requestBytes)
		if err != nil {
			done <- err
			return
		}
		request := message.(protocol.GuestCommandRequest)
		done <- writer.write(protocol.GuestCommandOutput{
			Tag:             "GuestCommandOutput",
			ProtocolVersion: protocol.Version,
			RequestID:       request.RequestID,
			SandboxID:       request.SandboxID,
			Sequence:        2,
			Stream:          "stdout",
			DataBase64:      "eA==",
		})
	}()
	client := NewClient(clientConnection)
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := client.Handshake(ctx, testGuestHello().SandboxID); err != nil {
		t.Fatal(err)
	}
	_, err := client.RunCommand(ctx, Command{
		Argv:           []string{"/bin/true"},
		Environment:    map[string]string{},
		Timeout:        time.Second,
		MaxOutputBytes: 1024,
	}, nil)
	if err == nil {
		t.Fatal("Guest output sequence gap was accepted")
	}
	if serverErr := <-done; serverErr != nil {
		t.Fatal(serverErr)
	}
}
