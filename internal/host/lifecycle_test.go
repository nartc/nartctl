package host

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nartc/nartctl/internal/protocol"
)

const (
	firstLifecycleBootID  = protocol.RandomID("11111111-1111-4111-8111-111111111111")
	secondLifecycleBootID = protocol.RandomID("22222222-2222-4222-8222-222222222222")
)

func TestLifecycleClassifiesFirstStartAndSameBootServiceRestart(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	first, err := BeginLifecycle(directory, firstLifecycleBootID)
	if err != nil {
		t.Fatal(err)
	}
	if first.Evidence.Classification != "unknown" || first.Evidence.PreviousBootID != nil {
		t.Fatalf("unexpected first-start evidence: %+v", first.Evidence)
	}
	if err := first.MarkClean(); err != nil {
		t.Fatal(err)
	}
	second, err := BeginLifecycle(directory, firstLifecycleBootID)
	if err != nil {
		t.Fatal(err)
	}
	if second.Evidence.Classification != "same-host-boot" || second.Evidence.PreviousBootID == nil ||
		*second.Evidence.PreviousBootID != firstLifecycleBootID {
		t.Fatalf("unexpected same-boot evidence: %+v", second.Evidence)
	}
}

func TestLifecycleDistinguishesCleanAndUncleanHostRestarts(t *testing.T) {
	t.Parallel()

	t.Run("clean", func(t *testing.T) {
		directory := t.TempDir()
		first, err := BeginLifecycle(directory, firstLifecycleBootID)
		if err != nil {
			t.Fatal(err)
		}
		if err := first.MarkClean(); err != nil {
			t.Fatal(err)
		}
		restarted, err := BeginLifecycle(directory, secondLifecycleBootID)
		if err != nil {
			t.Fatal(err)
		}
		if restarted.Evidence.Classification != "clean-host-restart" || restarted.Evidence.PreviousBootID == nil ||
			*restarted.Evidence.PreviousBootID != firstLifecycleBootID {
			t.Fatalf("unexpected clean-restart evidence: %+v", restarted.Evidence)
		}
	})

	t.Run("unclean", func(t *testing.T) {
		directory := t.TempDir()
		if _, err := BeginLifecycle(directory, firstLifecycleBootID); err != nil {
			t.Fatal(err)
		}
		restarted, err := BeginLifecycle(directory, secondLifecycleBootID)
		if err != nil {
			t.Fatal(err)
		}
		if restarted.Evidence.Classification != "unclean-host-restart" || restarted.Evidence.PreviousBootID == nil ||
			*restarted.Evidence.PreviousBootID != firstLifecycleBootID {
			t.Fatalf("unexpected unclean-restart evidence: %+v", restarted.Evidence)
		}
	})
}

func TestLifecyclePreventsASupersededSessionFromMarkingClean(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	first, err := BeginLifecycle(directory, firstLifecycleBootID)
	if err != nil {
		t.Fatal(err)
	}
	second, err := BeginLifecycle(directory, firstLifecycleBootID)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.MarkClean(); err == nil {
		t.Fatal("superseded lifecycle session marked the Host clean")
	}
	if err := second.MarkClean(); err != nil {
		t.Fatal(err)
	}
}

func TestLifecycleRejectsCorruptStateWithoutReplacingIt(t *testing.T) {
	t.Parallel()

	directory := t.TempDir()
	path := filepath.Join(directory, HostLifecycleFileName)
	want := []byte("not lifecycle json\n")
	if err := os.WriteFile(path, want, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := BeginLifecycle(directory, firstLifecycleBootID); err == nil {
		t.Fatal("corrupt lifecycle state was accepted")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatal("corrupt lifecycle evidence was replaced")
	}
}
