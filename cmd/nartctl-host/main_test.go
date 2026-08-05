package main

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nartc/nartctl/internal/host"
)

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
