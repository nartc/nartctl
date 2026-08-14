package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/nartc/nartctl/internal/guest"
	"github.com/nartc/nartctl/internal/protocol"
)

var (
	version   = "dev"
	commit    = "unknown"
	buildTime = "unknown"
)

type buildInfo struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildTime string `json:"buildTime"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(arguments []string) error {
	if len(arguments) == 0 {
		if os.Getpid() == 1 {
			return runServe(nil)
		}
		return writeVersion()
	}
	switch arguments[0] {
	case "version":
		if len(arguments) != 1 {
			return errors.New("version accepts no arguments")
		}
		return writeVersion()
	case "serve":
		return runServe(arguments[1:])
	default:
		return fmt.Errorf("unknown nartctl-guest command %q", arguments[0])
	}
}

func writeVersion() error {
	return json.NewEncoder(os.Stdout).Encode(currentBuild())
}

func runServe(arguments []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	commandLinePath := flags.String("command-line", "/proc/cmdline", "kernel command-line source")
	bootIDPath := flags.String("boot-id", "/proc/sys/kernel/random/boot_id", "kernel boot-ID source")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("serve accepts no positional arguments")
	}
	if err := guest.InitializePID1(); err != nil {
		return err
	}
	commandLine, err := os.ReadFile(*commandLinePath)
	if err != nil {
		return fmt.Errorf("read Guest kernel command line: %w", err)
	}
	parameters, err := guest.ParseBootParameters(strings.TrimSpace(string(commandLine)))
	if err != nil {
		return err
	}
	if err := guest.ConfigureNetworkBootstrap("/", parameters); err != nil {
		return err
	}
	bootID, err := guest.LoadBootID(*bootIDPath)
	if err != nil {
		return fmt.Errorf("read Guest boot ID: %w", err)
	}
	agent := guest.Agent{Hello: protocol.GuestHello{
		Tag:                          "GuestHello",
		ProtocolVersion:              protocol.Version,
		SandboxID:                    parameters.SandboxID,
		GuestBootID:                  bootID,
		AgentVersion:                 version,
		PreparedImageRevision:        parameters.PreparedImageRevision,
		ConfiguredTemplateRevisionID: parameters.ConfiguredTemplateRevisionID,
	}}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	logger := slog.Default()
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		connection, err := guest.Dial(ctx, parameters.DialTarget)
		if err != nil {
			logger.Warn("Guest transport unavailable; reconnecting", "error", err)
			if err := waitForRetry(ctx); err != nil {
				return nil
			}
			continue
		}
		if err := agent.Serve(ctx, connection); err != nil && ctx.Err() == nil {
			logger.Warn("Guest transport disconnected; reconnecting", "error", err)
		}
		if err := waitForRetry(ctx); err != nil {
			return nil
		}
	}
}

func waitForRetry(ctx context.Context) error {
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func currentBuild() buildInfo {
	return buildInfo{
		Name:      "nartctl-guest",
		Version:   version,
		Commit:    commit,
		BuildTime: buildTime,
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
	}
}
