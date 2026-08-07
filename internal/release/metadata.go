package release

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
)

const (
	BinaryMetadataMarker       = "NARTCTL_METADATA_V1:"
	BinaryMetadataFormat       = "nartctl-binary-v2"
	MaximumMetadataTrailerSize = 4096
)

var (
	releaseTagPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)
	gitCommitPattern  = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

type BinaryMetadata struct {
	Format          string `json:"format"`
	Name            string `json:"name"`
	Version         string `json:"version"`
	Commit          string `json:"commit"`
	ProtocolVersion int    `json:"protocolVersion"`
	OS              string `json:"os"`
	Arch            string `json:"arch"`
}

func ReadBinaryMetadata(file *os.File) (BinaryMetadata, error) {
	info, err := file.Stat()
	if err != nil {
		return BinaryMetadata{}, fmt.Errorf("stat binary metadata source: %w", err)
	}
	trailerSize := min(info.Size(), MaximumMetadataTrailerSize)
	if trailerSize <= 0 {
		return BinaryMetadata{}, errors.New("binary metadata source is empty")
	}
	if _, err := file.Seek(-trailerSize, io.SeekEnd); err != nil {
		return BinaryMetadata{}, fmt.Errorf("seek to binary metadata trailer: %w", err)
	}
	trailer := make([]byte, trailerSize)
	if _, err := io.ReadFull(file, trailer); err != nil {
		return BinaryMetadata{}, fmt.Errorf("read binary metadata trailer: %w", err)
	}
	marker := []byte(BinaryMetadataMarker)
	markerIndex := bytes.LastIndex(trailer, marker)
	if markerIndex < 0 {
		return BinaryMetadata{}, errors.New("missing binary metadata trailer")
	}
	payload := trailer[markerIndex+len(marker):]
	newlineIndex := bytes.IndexByte(payload, '\n')
	if newlineIndex < 0 {
		return BinaryMetadata{}, errors.New("unterminated binary metadata trailer")
	}
	payload = payload[:newlineIndex]
	var metadata BinaryMetadata
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&metadata); err != nil {
		return BinaryMetadata{}, fmt.Errorf("decode binary metadata: %w", err)
	}
	if err := ensureJSONEOF(decoder); err != nil {
		return BinaryMetadata{}, fmt.Errorf("decode binary metadata: %w", err)
	}
	if err := ValidateBinaryMetadata(metadata); err != nil {
		return BinaryMetadata{}, err
	}
	return metadata, nil
}

func ValidateBinaryMetadata(metadata BinaryMetadata) error {
	if metadata.Format != BinaryMetadataFormat {
		return fmt.Errorf("unsupported binary metadata format %q", metadata.Format)
	}
	if metadata.Name != "nartctl-host" && metadata.Name != "nartctl-guest" {
		return fmt.Errorf("unsupported binary name %q", metadata.Name)
	}
	if !releaseTagPattern.MatchString(metadata.Version) {
		return fmt.Errorf("invalid binary release version %q", metadata.Version)
	}
	if !gitCommitPattern.MatchString(metadata.Commit) {
		return fmt.Errorf("invalid binary Git commit %q", metadata.Commit)
	}
	if metadata.ProtocolVersion <= 0 {
		return fmt.Errorf("invalid binary protocol version %d", metadata.ProtocolVersion)
	}
	if metadata.OS != "linux" && metadata.OS != "darwin" {
		return fmt.Errorf("unsupported binary operating system %q", metadata.OS)
	}
	if metadata.Arch != "amd64" && metadata.Arch != "arm64" {
		return fmt.Errorf("unsupported binary architecture %q", metadata.Arch)
	}
	return nil
}

func ValidReleaseTag(value string) bool {
	return releaseTagPattern.MatchString(value)
}

func ValidGitCommit(value string) bool {
	return gitCommitPattern.MatchString(value)
}

func ensureJSONEOF(decoder *json.Decoder) error {
	var extra any
	if err := decoder.Decode(&extra); errors.Is(err, io.EOF) {
		return nil
	} else if err != nil {
		return err
	}
	return errors.New("multiple JSON values are not allowed")
}
