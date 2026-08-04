package main

import (
	"encoding/json"
	"fmt"
	"os"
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
	}{
		Name:      "nartctl-guest",
		Version:   version,
		Commit:    commit,
		BuildTime: buildTime,
	}
	if err := json.NewEncoder(os.Stdout).Encode(metadata); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
