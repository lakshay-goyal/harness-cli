package shared

import (
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// lockedPhaseService wraps a PhaseService so that only one Forge process at a time reads state.json, changes it and
// writes it. Without this two processes that count at the same moment lose one of the two counts. Reading alone needs
// no lock, because state.json is always replaced as a whole.
type lockedPhaseService struct {
	types.PhaseService
	forgeFileStore types.LockingFileStore
}

// NewLockedPhaseService returns a PhaseService that holds the lock of the .forge folder during every change.
func NewLockedPhaseService(inner types.PhaseService, forgeFileStore types.LockingFileStore) types.PhaseService {
	return &lockedPhaseService{PhaseService: inner, forgeFileStore: forgeFileStore}
}

// StartPhase starts the phase under the lock.
func (service *lockedPhaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	return service.forgeFileStore.WithLock(func() error { return service.PhaseService.StartPhase(phase) })
}

// RecordGate saves the gate decision under the lock.
func (service *lockedPhaseService) RecordGate(gate sharedmodels.GateRecord) error {
	return service.forgeFileStore.WithLock(func() error { return service.PhaseService.RecordGate(gate) })
}

// CompletePhase passes the phase under the lock.
func (service *lockedPhaseService) CompletePhase(phase sharedmodels.ProjectPhase) error {
	return service.forgeFileStore.WithLock(func() error { return service.PhaseService.CompletePhase(phase) })
}

// BlockPhase blocks the phase under the lock.
func (service *lockedPhaseService) BlockPhase(phase sharedmodels.ProjectPhase, reason string) error {
	return service.forgeFileStore.WithLock(func() error { return service.PhaseService.BlockPhase(phase, reason) })
}

// CancelPhase cancels the phase under the lock.
func (service *lockedPhaseService) CancelPhase(phase sharedmodels.ProjectPhase, reason string) error {
	return service.forgeFileStore.WithLock(func() error { return service.PhaseService.CancelPhase(phase, reason) })
}

// AddBuildCost adds the cost under the lock.
func (service *lockedPhaseService) AddBuildCost(costUSD float64, isEstimate bool) error {
	return service.forgeFileStore.WithLock(func() error { return service.PhaseService.AddBuildCost(costUSD, isEstimate) })
}

// AddUnknownCostTokens adds the tokens under the lock.
func (service *lockedPhaseService) AddUnknownCostTokens(tokens int) error {
	return service.forgeFileStore.WithLock(func() error { return service.PhaseService.AddUnknownCostTokens(tokens) })
}

// AddCodexUsage counts the Codex call under the lock.
func (service *lockedPhaseService) AddCodexUsage(tokens int) error {
	return service.forgeFileStore.WithLock(func() error { return service.PhaseService.AddCodexUsage(tokens) })
}
