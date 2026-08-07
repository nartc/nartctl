package guest

import "testing"

func TestValidateHelloRequiresTheExactSandboxIdentity(t *testing.T) {
	t.Parallel()

	hello := testGuestHello()
	expected := HelloExpectation{
		SandboxID:                    hello.SandboxID,
		AgentVersion:                 hello.AgentVersion,
		PreparedImageRevision:        "99999999-9999-4999-8999-999999999999",
		ConfiguredTemplateRevisionID: hello.ConfiguredTemplateRevisionID,
	}
	hello.PreparedImageRevision = string(expected.PreparedImageRevision)
	if err := ValidateHello(hello, expected); err != nil {
		t.Fatal(err)
	}

	hello.AgentVersion = "v0.0.0"
	if err := ValidateHello(hello, expected); err == nil {
		t.Fatal("wrong Guest release identity was accepted")
	}
}
