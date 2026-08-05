package guest

import "testing"

func TestParseBootParametersReadsPinnedGuestIdentity(t *testing.T) {
	t.Parallel()

	parameters, err := ParseBootParameters(
		"console=ttyS0 " +
			"nartctl.sandbox_id=33333333-3333-4333-8333-333333333333 " +
			"nartctl.prepared_image_revision=simple-linux-amd64-v1 " +
			"nartctl.configured_template_revision_id=aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa " +
			"nartctl.guest_dial=vsock:2:1024",
	)
	if err != nil {
		t.Fatal(err)
	}
	if parameters.SandboxID != "33333333-3333-4333-8333-333333333333" || parameters.DialTarget != "vsock:2:1024" {
		t.Fatalf("parameters = %#v", parameters)
	}
}

func TestParseBootParametersRejectsMissingIdentity(t *testing.T) {
	t.Parallel()

	if _, err := ParseBootParameters("nartctl.guest_dial=vsock:2:1024"); err == nil {
		t.Fatal("incomplete Guest boot identity was accepted")
	}
}
