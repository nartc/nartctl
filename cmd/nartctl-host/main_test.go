package main

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/nartc/nartctl/internal/host"
)

func TestOwnerAgentBridgeRejectsIncompleteConfiguration(t *testing.T) {
	t.Parallel()

	err := run([]string{"owner-agent-bridge"})
	if err == nil || !strings.Contains(err.Error(), "requires --upstream-socket") {
		t.Fatalf("unexpected incomplete bridge result: %v", err)
	}
}

func TestOwnerAgentBridgeRejectsPositionalArguments(t *testing.T) {
	t.Parallel()

	err := runOwnerAgentBridge([]string{"unexpected"})
	if err == nil || !strings.Contains(err.Error(), "accepts no positional arguments") {
		t.Fatalf("unexpected positional bridge result: %v", err)
	}
}

func TestNetworkHelperRejectsPositionalArguments(t *testing.T) {
	t.Parallel()

	err := runNetworkHelper([]string{"unexpected"})
	if err == nil || !strings.Contains(err.Error(), "accepts no positional arguments") {
		t.Fatalf("unexpected positional network-helper result: %v", err)
	}
}

func TestInspectStartupReadinessRetriesUntilRequiredDependenciesRecover(t *testing.T) {
	t.Parallel()

	attempts := 0
	inventory, reportedAttempts := inspectStartupReadiness(
		context.Background(),
		time.Millisecond,
		func(context.Context) host.Inventory {
			attempts++
			return host.Inventory{Ready: attempts == 3}
		},
	)

	if !inventory.Ready {
		t.Fatal("expected startup readiness to recover")
	}
	if attempts != 3 || reportedAttempts != attempts {
		t.Fatalf("unexpected inspection attempts: inspected=%d reported=%d", attempts, reportedAttempts)
	}
}

func TestInspectStartupReadinessReturnsLastInventoryAtDeadline(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(context.Background())
	expected := host.Inventory{Name: "tower", Ready: false}
	inventory, attempts := inspectStartupReadiness(
		ctx,
		time.Hour,
		func(context.Context) host.Inventory {
			cancel()
			return expected
		},
	)

	if inventory != expected {
		t.Fatalf("unexpected inventory: %+v", inventory)
	}
	if attempts != 1 {
		t.Fatalf("unexpected inspection attempts: %d", attempts)
	}
}

func TestLogStartupReadinessCheckWarnsWithBoundedDetail(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&output, nil))
	detail := strings.Repeat("failure-", maxReadinessLogDetailBytes) + "世界"

	logStartupReadinessCheck(logger, host.DoctorCheck{
		Name:      "image-builder",
		Readiness: host.ReadinessUnavailable,
		Required:  true,
		Detail:    detail,
	})

	logged := output.String()
	if !strings.Contains(logged, `level=WARN msg="Host startup readiness check" name=image-builder readiness=unavailable required=true`) {
		t.Fatalf("required readiness failure was not logged as a warning: %s", logged)
	}
	if !strings.Contains(logged, "[truncated]") {
		t.Fatalf("oversized readiness detail was not marked as truncated: %s", logged)
	}
	if !utf8.ValidString(logged) {
		t.Fatal("bounded readiness detail split a UTF-8 encoding")
	}
}

func TestLogStartupReadinessCheckKeepsOptionalStateInformational(t *testing.T) {
	var output bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&output, nil))

	logStartupReadinessCheck(logger, host.DoctorCheck{
		Name:      "git-ssh-identity",
		Readiness: host.ReadinessNeedsOwnerUnlock,
		Required:  false,
		Detail:    "configured owner SSH agent is unavailable",
	})

	logged := output.String()
	if !strings.Contains(logged, `level=INFO msg="Host startup readiness check" name=git-ssh-identity readiness=needs-owner-unlock required=false`) {
		t.Fatalf("optional readiness state was not logged as information: %s", logged)
	}
	if !strings.Contains(logged, `detail="configured owner SSH agent is unavailable"`) {
		t.Fatalf("optional readiness detail is missing: %s", logged)
	}
}
