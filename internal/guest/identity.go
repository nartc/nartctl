package guest

import (
	"errors"

	"github.com/nartc/nartctl/internal/protocol"
)

type HelloExpectation struct {
	SandboxID                    protocol.RandomID
	AgentVersion                 string
	PreparedImageRevision        protocol.RandomID
	ConfiguredTemplateRevisionID protocol.RandomID
}

func ValidateHello(hello protocol.GuestHello, expected HelloExpectation) error {
	if expected.SandboxID == "" || expected.AgentVersion == "" ||
		expected.PreparedImageRevision == "" || expected.ConfiguredTemplateRevisionID == "" {
		return errors.New("GuestHello expectation is incomplete")
	}
	if hello.SandboxID != expected.SandboxID {
		return errors.New("GuestHello Sandbox ID does not match expected Sandbox")
	}
	if hello.AgentVersion != expected.AgentVersion ||
		hello.PreparedImageRevision != string(expected.PreparedImageRevision) ||
		hello.ConfiguredTemplateRevisionID != expected.ConfiguredTemplateRevisionID {
		return errors.New("GuestHello does not match the expected Sandbox identity")
	}
	return nil
}
