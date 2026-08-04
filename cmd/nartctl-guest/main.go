package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
)

var (
	version   = "dev"
	commit    = "unknown"
	buildTime = "unknown"
)

func main() {
	metadata := struct {
		Name      string `json:"name"`
		Version   string `json:"version"`
		Commit    string `json:"commit"`
		BuildTime string `json:"buildTime"`
		OS        string `json:"os"`
		Arch      string `json:"arch"`
	}{
		Name:      "nartctl-guest",
		Version:   version,
		Commit:    commit,
		BuildTime: buildTime,
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
	}
	if err := json.NewEncoder(os.Stdout).Encode(metadata); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
