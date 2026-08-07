package release

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadBinaryMetadata(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "nartctl-host")
	contents := "ELF bytes\n" + BinaryMetadataMarker + `{"format":"nartctl-binary-v2","name":"nartctl-host","version":"v1.2.3","commit":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","protocolVersion":5,"os":"linux","arch":"amd64"}` + "\n"
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	metadata, err := ReadBinaryMetadata(file)
	if err != nil {
		t.Fatal(err)
	}
	if metadata.Name != "nartctl-host" || metadata.Version != "v1.2.3" || metadata.ProtocolVersion != 5 || metadata.Arch != "amd64" {
		t.Fatalf("unexpected metadata: %+v", metadata)
	}
}

func TestReadBinaryMetadataRejectsExcessFields(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "nartctl-host")
	contents := BinaryMetadataMarker + `{"format":"nartctl-binary-v2","name":"nartctl-host","version":"v1.2.3","commit":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","protocolVersion":5,"os":"linux","arch":"amd64","extra":true}` + "\n"
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := ReadBinaryMetadata(file); err == nil {
		t.Fatal("metadata with an excess field was accepted")
	}
}
