package protocol

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCrossLanguageFixtures(t *testing.T) {
	t.Parallel()

	for _, fixtureKind := range []struct {
		name      string
		wantError bool
	}{
		{name: "valid", wantError: false},
		{name: "invalid", wantError: true},
	} {
		fixtureKind := fixtureKind
		t.Run(fixtureKind.name, func(t *testing.T) {
			t.Parallel()
			paths, err := filepath.Glob(filepath.Join("..", "..", "protocol-fixtures", fixtureKind.name, "*.json"))
			if err != nil {
				t.Fatal(err)
			}
			if len(paths) == 0 {
				t.Fatalf("no %s fixtures found", fixtureKind.name)
			}
			for _, path := range paths {
				path := path
				t.Run(filepath.Base(path), func(t *testing.T) {
					t.Parallel()
					data, err := os.ReadFile(path)
					if err != nil {
						t.Fatal(err)
					}
					_, err = Decode(data)
					if fixtureKind.wantError && err == nil {
						t.Fatal("invalid fixture was accepted")
					}
					if !fixtureKind.wantError && err != nil {
						t.Fatalf("valid fixture was rejected: %v", err)
					}
				})
			}
		})
	}
}

func TestSharedMessageSizeBound(t *testing.T) {
	t.Parallel()

	type cases struct {
		ProtocolVersion        int `json:"protocolVersion"`
		MaxEncodedMessageBytes int `json:"maxEncodedMessageBytes"`
	}
	data, err := os.ReadFile(filepath.Join("..", "..", "protocol-fixtures", "cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var shared cases
	if err := json.Unmarshal(data, &shared); err != nil {
		t.Fatal(err)
	}
	if shared.ProtocolVersion != Version || shared.MaxEncodedMessageBytes != MaxEncodedMessageBytes {
		t.Fatalf("shared fixture bounds do not match Go constants: %+v", shared)
	}
	if _, err := Decode([]byte(strings.Repeat("x", shared.MaxEncodedMessageBytes+1))); err == nil {
		t.Fatal("oversized message was accepted")
	}
}
