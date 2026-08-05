package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/nartc/nartctl/internal/imagebuilder"
)

var (
	version   = "dev"
	commit    = "unknown"
	buildTime = "1970-01-01T00:00:00Z"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if runtime.GOOS != "linux" {
		return errors.New("nartctl-image-builder requires Linux")
	}
	if os.Geteuid() != 0 {
		return errors.New("nartctl-image-builder must run as container root")
	}
	flags := flag.NewFlagSet("nartctl-image-builder", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	requestPath := flags.String("request", "", "absolute path to the image-build request")
	rootfsPath := flags.String("rootfs", "", "absolute path to the exported rootfs tar")
	guestPath := flags.String("guest", "", "absolute path to the exact Guest binary")
	outputDirectory := flags.String("output", "", "absolute path to the private output directory")
	if err := flags.Parse(os.Args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 || *requestPath == "" || *rootfsPath == "" || *guestPath == "" || *outputDirectory == "" {
		return errors.New("exactly --request, --rootfs, --guest, and --output are required")
	}
	for name, value := range map[string]string{
		"request": *requestPath, "rootfs": *rootfsPath, "guest": *guestPath, "output": *outputDirectory,
	} {
		if !isAbsolute(value) {
			return fmt.Errorf("--%s must be an absolute path", name)
		}
	}
	request, err := imagebuilder.ReadRequest(*requestPath)
	if err != nil {
		return err
	}
	manifest, err := (imagebuilder.Builder{Tools: imagebuilder.SystemTools{}}).Build(context.Background(), imagebuilder.Input{
		Request: request,
		Builder: imagebuilder.BuilderIdentity{
			Name: "nartctl-image-builder", Version: version, Commit: commit, OS: runtime.GOOS, Arch: runtime.GOARCH,
		},
		RootFSTarPath: *rootfsPath, GuestBinaryPath: *guestPath, OutputDirectory: *outputDirectory,
	})
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(manifest)
}

func isAbsolute(value string) bool {
	return len(value) > 0 && value[0] == '/'
}

var _ = buildTime
