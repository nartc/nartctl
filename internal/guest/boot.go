package guest

import (
	"errors"
	"fmt"
	"strings"

	"github.com/nartc/nartctl/internal/protocol"
)

type BootParameters struct {
	SandboxID                    protocol.RandomID
	PreparedImageRevision        string
	ConfiguredTemplateRevisionID protocol.RandomID
	DialTarget                   string
}

func ParseBootParameters(commandLine string) (BootParameters, error) {
	values := make(map[string]string)
	for _, field := range strings.Fields(commandLine) {
		name, value, found := strings.Cut(field, "=")
		if found {
			values[name] = value
		}
	}
	required := []string{
		"nartctl.sandbox_id",
		"nartctl.prepared_image_revision",
		"nartctl.configured_template_revision_id",
		"nartctl.guest_dial",
	}
	for _, name := range required {
		if values[name] == "" {
			return BootParameters{}, fmt.Errorf("Guest kernel command line is missing %s", name)
		}
	}
	sandboxID, err := parseRandomID(values["nartctl.sandbox_id"])
	if err != nil {
		return BootParameters{}, fmt.Errorf("parse Guest Sandbox ID: %w", err)
	}
	templateRevisionID, err := parseRandomID(values["nartctl.configured_template_revision_id"])
	if err != nil {
		return BootParameters{}, fmt.Errorf("parse configured Template revision ID: %w", err)
	}
	if strings.ContainsAny(values["nartctl.prepared_image_revision"], "\x00\r\n") {
		return BootParameters{}, errors.New("prepared image revision contains control bytes")
	}
	return BootParameters{
		SandboxID:                    sandboxID,
		PreparedImageRevision:        values["nartctl.prepared_image_revision"],
		ConfiguredTemplateRevisionID: templateRevisionID,
		DialTarget:                   values["nartctl.guest_dial"],
	}, nil
}
