package workexecution

import (
	"errors"
	"strings"
	"testing"
)

func TestInstalledBaseImageResolverClassifiesLaunchIdentityErrorsOnly(t *testing.T) {
	t.Parallel()

	intent, _ := workDesiredFixture("/workspace")
	resolver := InstalledBaseImageResolver{DataDirectory: t.TempDir()}
	installed := InstalledIdentity{
		Version: "v0.13.1", Commit: strings.Repeat("a", 40), ProtocolVersion: 10,
	}

	intent.BaseImageID = "invalid"
	_, err := resolver.Resolve(intent, installed)
	var rejected baseImageLaunchRejection
	if !errors.As(err, &rejected) {
		t.Fatalf("invalid launch identity was not classified for terminal rejection: %v", err)
	}

	intent.BaseImageID = strings.Repeat("c", 64)
	_, err = resolver.Resolve(intent, installed)
	if err == nil || errors.As(err, &rejected) {
		t.Fatalf("missing Host base-image storage was misclassified as a launch rejection: %v", err)
	}
}
