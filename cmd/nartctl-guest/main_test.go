package main

import (
	"encoding/json"
	"io"
	"os"
	"testing"
)

func TestRunWithoutArgumentsRetainsBuildMetadataBehaviorOutsidePID1(t *testing.T) {
	if os.Getpid() == 1 {
		t.Skip("test process unexpectedly runs as PID 1")
	}
	read, write, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStdout := os.Stdout
	os.Stdout = write
	t.Cleanup(func() { os.Stdout = oldStdout })
	if err := run(nil); err != nil {
		t.Fatal(err)
	}
	if err := write.Close(); err != nil {
		t.Fatal(err)
	}
	encoded, err := io.ReadAll(read)
	if err != nil {
		t.Fatal(err)
	}
	var metadata buildInfo
	if err := json.Unmarshal(encoded, &metadata); err != nil {
		t.Fatal(err)
	}
	if metadata.Name != "nartctl-guest" {
		t.Fatalf("metadata = %#v", metadata)
	}
}
