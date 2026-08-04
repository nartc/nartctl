package host

import (
	"errors"
	"fmt"
	"sync"
)

type ResourceRequest struct {
	VCPUs     uint64 `json:"vcpus"`
	MemoryMiB uint64 `json:"memoryMiB"`
	DiskGiB   uint64 `json:"diskGiB"`
}

type CapacityUsage struct {
	ActiveVMs           uint64 `json:"activeVms"`
	ActiveImageBuilders uint64 `json:"activeImageBuilders"`
	AllocatedVCPUs      uint64 `json:"allocatedVcpus"`
	AllocatedMemoryMiB  uint64 `json:"allocatedMemoryMiB"`
	AllocatedDiskGiB    uint64 `json:"allocatedDiskGiB"`
}

type capacityAllocation struct {
	request      ResourceRequest
	imageBuilder bool
}

type CapacityLedger struct {
	mu          sync.Mutex
	limits      CapacityConfig
	usage       CapacityUsage
	allocations map[string]capacityAllocation
}

type Reservation struct {
	ledger *CapacityLedger
	id     string
	once   sync.Once
	err    error
}

func NewCapacityLedger(limits CapacityConfig) (*CapacityLedger, error) {
	if err := limits.validate(); err != nil {
		return nil, err
	}
	return &CapacityLedger{limits: limits, allocations: make(map[string]capacityAllocation)}, nil
}

func (limits CapacityConfig) DefaultRequest() ResourceRequest {
	return ResourceRequest{
		VCPUs:     limits.DefaultVCPUs,
		MemoryMiB: limits.DefaultMemoryMiB,
		DiskGiB:   limits.DefaultDiskGiB,
	}
}

func (limits CapacityConfig) ValidateRequest(request ResourceRequest) error {
	if request.VCPUs == 0 || request.MemoryMiB == 0 || request.DiskGiB == 0 {
		return errors.New("vCPU, memory, and disk requests must all be positive")
	}
	if request.VCPUs > limits.MaxPerVMVCPUs {
		return fmt.Errorf("requested %d vCPUs exceeds per-VM limit %d", request.VCPUs, limits.MaxPerVMVCPUs)
	}
	if request.MemoryMiB > limits.MaxPerVMMemoryMiB {
		return fmt.Errorf("requested %d MiB memory exceeds per-VM limit %d", request.MemoryMiB, limits.MaxPerVMMemoryMiB)
	}
	if request.DiskGiB > limits.MaxPerVMDiskGiB {
		return fmt.Errorf("requested %d GiB disk exceeds per-VM limit %d", request.DiskGiB, limits.MaxPerVMDiskGiB)
	}
	return nil
}

func (ledger *CapacityLedger) Reserve(id string, request ResourceRequest, imageBuilder bool) (*Reservation, error) {
	if ledger == nil {
		return nil, errors.New("capacity ledger is nil")
	}
	if id == "" {
		return nil, errors.New("reservation ID is empty")
	}
	if err := ledger.limits.ValidateRequest(request); err != nil {
		return nil, err
	}
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	if _, exists := ledger.allocations[id]; exists {
		return nil, fmt.Errorf("reservation %q already exists", id)
	}
	if ledger.usage.ActiveVMs >= ledger.limits.MaxVMs {
		return nil, errors.New("maximum active VM slots reached")
	}
	if imageBuilder && ledger.usage.ActiveImageBuilders >= ledger.limits.MaxImageBuilders {
		return nil, errors.New("maximum active image-builder slots reached")
	}
	if request.VCPUs > ledger.limits.MaxAllocatedVCPUs-ledger.usage.AllocatedVCPUs {
		return nil, errors.New("aggregate vCPU capacity is unavailable")
	}
	if request.MemoryMiB > ledger.limits.MaxAllocatedMemoryMiB-ledger.usage.AllocatedMemoryMiB {
		return nil, errors.New("aggregate memory capacity is unavailable")
	}
	if request.DiskGiB > ledger.limits.MaxAllocatedDiskGiB-ledger.usage.AllocatedDiskGiB {
		return nil, errors.New("aggregate disk capacity is unavailable")
	}
	ledger.allocations[id] = capacityAllocation{request: request, imageBuilder: imageBuilder}
	ledger.usage.ActiveVMs++
	if imageBuilder {
		ledger.usage.ActiveImageBuilders++
	}
	ledger.usage.AllocatedVCPUs += request.VCPUs
	ledger.usage.AllocatedMemoryMiB += request.MemoryMiB
	ledger.usage.AllocatedDiskGiB += request.DiskGiB
	return &Reservation{ledger: ledger, id: id}, nil
}

func (reservation *Reservation) Release() error {
	if reservation == nil || reservation.ledger == nil {
		return errors.New("reservation is nil")
	}
	reservation.once.Do(func() {
		reservation.err = reservation.ledger.release(reservation.id)
	})
	return reservation.err
}

func (ledger *CapacityLedger) Snapshot() CapacityUsage {
	if ledger == nil {
		return CapacityUsage{}
	}
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	return ledger.usage
}

func (ledger *CapacityLedger) release(id string) error {
	ledger.mu.Lock()
	defer ledger.mu.Unlock()
	allocation, exists := ledger.allocations[id]
	if !exists {
		return fmt.Errorf("reservation %q does not exist", id)
	}
	delete(ledger.allocations, id)
	ledger.usage.ActiveVMs--
	if allocation.imageBuilder {
		ledger.usage.ActiveImageBuilders--
	}
	ledger.usage.AllocatedVCPUs -= allocation.request.VCPUs
	ledger.usage.AllocatedMemoryMiB -= allocation.request.MemoryMiB
	ledger.usage.AllocatedDiskGiB -= allocation.request.DiskGiB
	return nil
}
