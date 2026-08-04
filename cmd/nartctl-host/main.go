package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/nartc/nartctl/internal/host"
	"github.com/nartc/nartctl/internal/protocol"
)

var (
	version   = "dev"
	commit    = "unknown"
	buildTime = "unknown"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(arguments []string) error {
	if len(arguments) == 0 {
		return errors.New("usage: nartctl-host <version|serve|status>")
	}
	switch arguments[0] {
	case "version":
		return runVersion(arguments[1:])
	case "serve":
		return runServe(arguments[1:])
	case "status":
		return runStatus(arguments[1:])
	default:
		return fmt.Errorf("unknown nartctl-host command %q", arguments[0])
	}
}

func runVersion(arguments []string) error {
	flags := flag.NewFlagSet("version", flag.ContinueOnError)
	jsonOutput := flags.Bool("json", false, "write stable JSON output")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("version accepts no positional arguments")
	}
	build := currentBuild()
	if *jsonOutput {
		return json.NewEncoder(os.Stdout).Encode(struct {
			SchemaVersion   int            `json:"schemaVersion"`
			Build           host.BuildInfo `json:"build"`
			ProtocolVersion int            `json:"protocolVersion"`
		}{SchemaVersion: 1, Build: build, ProtocolVersion: protocol.Version})
	}
	fmt.Printf("%s %s (%s) %s/%s protocol=%d\n", build.Name, build.Version, build.Commit, build.OS, build.Arch, protocol.Version)
	return nil
}

func runServe(arguments []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	configPath := flags.String("config", "/etc/nartctl/host.yaml", "installed Host configuration")
	socketPath := flags.String("socket", host.DefaultSocketPath, "local Host status socket")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("serve accepts no positional arguments")
	}
	if err := validateConfigFile(*configPath); err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	return (host.Service{
		Build:           currentBuild(),
		ProtocolVersion: protocol.Version,
		SocketPath:      *socketPath,
	}).Serve(ctx)
}

func runStatus(arguments []string) error {
	flags := flag.NewFlagSet("status", flag.ContinueOnError)
	jsonOutput := flags.Bool("json", false, "write stable JSON output")
	socketPath := flags.String("socket", host.DefaultSocketPath, "local Host status socket")
	timeout := flags.Duration("timeout", 5*time.Second, "status handshake deadline")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("status accepts no positional arguments")
	}
	if *timeout <= 0 {
		return errors.New("status timeout must be positive")
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	status, err := host.QueryStatus(ctx, *socketPath)
	if err != nil {
		return err
	}
	if *jsonOutput {
		return json.NewEncoder(os.Stdout).Encode(status)
	}
	fmt.Printf("%s %s ready=%t pid=%d protocol=%d\n", status.Build.Name, status.Build.Version, status.Ready, status.PID, status.ProtocolVersion)
	return nil
}

func currentBuild() host.BuildInfo {
	return host.BuildInfo{
		Name:      "nartctl-host",
		Version:   version,
		Commit:    commit,
		BuildTime: buildTime,
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
	}
}

func validateConfigFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("open Host configuration %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("Host configuration %q is not a regular file", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open Host configuration %q: %w", path, err)
	}
	return file.Close()
}
