package sandboxexercise

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/nartc/nartctl/internal/guest"
	"github.com/nartc/nartctl/internal/protocol"
	"github.com/nartc/nartctl/internal/runner"
)

type FirecrackerMachine struct {
	Runtime          runner.PlatformRuntime
	StateDirectory   string
	HandshakeTimeout time.Duration
}

func (machine FirecrackerMachine) BootAndRun(
	ctx context.Context,
	spec runner.SandboxSpec,
	coldBoot bool,
	expected BootExpectation,
	command guest.Command,
) (BootEvidence, error) {
	if machine.Runtime == nil || !filepath.IsAbs(machine.StateDirectory) {
		return BootEvidence{}, errors.New("Firecracker machine configuration is incomplete")
	}
	timeout := machine.HandshakeTimeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	if timeout < 0 {
		return BootEvidence{}, errors.New("Firecracker Guest handshake timeout is invalid")
	}
	basePath := filepath.Join(machine.StateDirectory, "sandboxes", spec.ID, "guest.vsock")
	listener, err := guest.ListenFirecrackerVsock(basePath, spec.GuestPort)
	if err != nil {
		return BootEvidence{}, err
	}
	defer listener.Close()
	if coldBoot {
		_, err = machine.Runtime.ColdBoot(ctx, spec)
	} else {
		_, err = machine.Runtime.Create(ctx, spec)
	}
	if err != nil {
		return BootEvidence{}, err
	}
	handshakeContext, cancelHandshake := context.WithTimeout(ctx, timeout)
	defer cancelHandshake()
	client, err := listener.Accept(handshakeContext)
	if err != nil {
		return BootEvidence{}, fmt.Errorf("accept Guest connection: %w", err)
	}
	defer client.Close()
	hello, err := client.Handshake(handshakeContext, expected.SandboxID)
	if err != nil {
		return BootEvidence{}, err
	}
	if err := guest.ValidateHello(hello, guest.HelloExpectation{
		SandboxID:                    expected.SandboxID,
		AgentVersion:                 expected.GuestVersion,
		PreparedImageRevision:        expected.PreparedImageRevision,
		ConfiguredTemplateRevisionID: expected.ConfiguredTemplateRevisionID,
	}); err != nil {
		return BootEvidence{}, err
	}
	output := make([]protocol.SandboxCommandOutput, 0)
	commandContext, cancelCommand := context.WithTimeout(ctx, command.Timeout+5*time.Second)
	defer cancelCommand()
	result, err := client.RunCommand(commandContext, command, func(chunk guest.OutputChunk) error {
		output = append(output, protocol.SandboxCommandOutput{
			Sequence: chunk.Sequence, Stream: chunk.Stream,
			DataBase64: base64.StdEncoding.EncodeToString(chunk.Data),
		})
		return nil
	})
	if err != nil {
		return BootEvidence{}, err
	}
	return BootEvidence{
		GuestBootID: hello.GuestBootID,
		Command: protocol.SandboxCommandObservation{
			Output: output, ExitCode: result.ExitCode, Signal: result.Signal,
			TimedOut: result.TimedOut, OutputTruncated: result.OutputTruncated,
		},
	}, nil
}

func (machine FirecrackerMachine) Destroy(ctx context.Context, sandboxID string) error {
	if machine.Runtime == nil {
		return errors.New("Firecracker runtime is missing")
	}
	return machine.Runtime.Destroy(ctx, sandboxID)
}

func decodeOutput(encoded string) ([]byte, error) {
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("decode Sandbox command output: %w", err)
	}
	return decoded, nil
}
