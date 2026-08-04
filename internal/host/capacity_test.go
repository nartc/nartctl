package host

import (
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestCapacityLedgerEnforcesSlotsAndAggregateResourcesAtomically(t *testing.T) {
	t.Parallel()

	limits := validTestConfig().Capacity
	limits.MaxAllocatedVCPUs = 3
	limits.MaxAllocatedMemoryMiB = 3072
	limits.MaxAllocatedDiskGiB = 30
	limits.MaxPerVMVCPUs = 1
	limits.MaxPerVMMemoryMiB = 1024
	limits.MaxPerVMDiskGiB = 10
	limits.DefaultVCPUs = 1
	limits.DefaultMemoryMiB = 1024
	limits.DefaultDiskGiB = 10
	ledger, err := NewCapacityLedger(limits)
	if err != nil {
		t.Fatal(err)
	}

	var accepted atomic.Uint64
	reservations := make(chan *Reservation, 10)
	var waitGroup sync.WaitGroup
	for index := 0; index < 10; index++ {
		waitGroup.Add(1)
		go func(id int) {
			defer waitGroup.Done()
			reservation, reserveErr := ledger.Reserve("sandbox-"+string(rune('a'+id)), limits.DefaultRequest(), false)
			if reserveErr == nil {
				accepted.Add(1)
				reservations <- reservation
			}
		}(index)
	}
	waitGroup.Wait()
	close(reservations)
	if accepted.Load() != 3 {
		t.Fatalf("expected exactly 3 atomic reservations, got %d", accepted.Load())
	}
	usage := ledger.Snapshot()
	if usage.ActiveVMs != 3 || usage.AllocatedVCPUs != 3 || usage.AllocatedMemoryMiB != 3072 || usage.AllocatedDiskGiB != 30 {
		t.Fatalf("unexpected usage: %+v", usage)
	}
	for reservation := range reservations {
		if err := reservation.Release(); err != nil {
			t.Fatal(err)
		}
	}
	if usage := ledger.Snapshot(); usage != (CapacityUsage{}) {
		t.Fatalf("capacity was not released: %+v", usage)
	}
}

func TestCapacityLedgerEnforcesBuilderSubsetAndIdempotentRelease(t *testing.T) {
	t.Parallel()

	limits := validTestConfig().Capacity
	ledger, err := NewCapacityLedger(limits)
	if err != nil {
		t.Fatal(err)
	}
	reservation, err := ledger.Reserve("builder-one", limits.DefaultRequest(), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ledger.Reserve("builder-two", limits.DefaultRequest(), true); err == nil || !strings.Contains(err.Error(), "image-builder") {
		t.Fatalf("expected image-builder subset rejection, got %v", err)
	}
	if err := reservation.Release(); err != nil {
		t.Fatal(err)
	}
	if err := reservation.Release(); err != nil {
		t.Fatalf("release must be idempotent: %v", err)
	}
}

func TestCapacityLedgerRejectsOversizedRunBeforeReservation(t *testing.T) {
	t.Parallel()

	limits := validTestConfig().Capacity
	ledger, err := NewCapacityLedger(limits)
	if err != nil {
		t.Fatal(err)
	}
	_, err = ledger.Reserve("oversized", ResourceRequest{
		VCPUs:     limits.MaxPerVMVCPUs + 1,
		MemoryMiB: limits.DefaultMemoryMiB,
		DiskGiB:   limits.DefaultDiskGiB,
	}, false)
	if err == nil || !strings.Contains(err.Error(), "per-VM limit") {
		t.Fatalf("expected per-VM rejection, got %v", err)
	}
	if usage := ledger.Snapshot(); usage != (CapacityUsage{}) {
		t.Fatalf("rejected request changed usage: %+v", usage)
	}
}
