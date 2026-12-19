package shared

import (
	"errors"
	"log/slog"
	"sync"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// lockedPhaseService wraps a PhaseService so that only one Forge process at a time reads state.json, changes it and
// writes it. Without this two processes that count at the same moment lose one of the two counts. Reading alone needs
// no lock, because state.json is always replaced as a whole.
type lockedPhaseService struct {
	types.PhaseService
	stateLock types.LockingFileStore
	logger    *slog.Logger

	// waitingCounts are the costs and calls that could not be saved, because another Forge process held the lock too
	// long. The next change saves them first. waitingMutex guards them, because research workers count in parallel
	// (ADR 0005).
	waitingMutex  sync.Mutex
	waitingCounts []func() error
}

// NewLockedPhaseService returns a PhaseService that holds the lock of the .forge folder during every change.
func NewLockedPhaseService(inner types.PhaseService, stateLock types.LockingFileStore, logger *slog.Logger) types.PhaseService {
	return &lockedPhaseService{PhaseService: inner, stateLock: stateLock, logger: logger}
}

// StartPhase starts the phase under the lock.
func (service *lockedPhaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	return service.change(func() error { return service.PhaseService.StartPhase(phase) })
}

// RecordGate saves the gate decision under the lock.
func (service *lockedPhaseService) RecordGate(gate sharedmodels.GateRecord) error {
	return service.change(func() error { return service.PhaseService.RecordGate(gate) })
}

// CompletePhase passes the phase under the lock.
func (service *lockedPhaseService) CompletePhase(phase sharedmodels.ProjectPhase) error {
	return service.change(func() error { return service.PhaseService.CompletePhase(phase) })
}

// BlockPhase blocks the phase under the lock.
func (service *lockedPhaseService) BlockPhase(phase sharedmodels.ProjectPhase, reason string) error {
	return service.change(func() error { return service.PhaseService.BlockPhase(phase, reason) })
}

// CancelPhase cancels the phase under the lock.
func (service *lockedPhaseService) CancelPhase(phase sharedmodels.ProjectPhase, reason string) error {
	return service.change(func() error { return service.PhaseService.CancelPhase(phase, reason) })
}

// AddBuildCost adds the cost under the lock.
func (service *lockedPhaseService) AddBuildCost(costUSD float64, isEstimate bool) error {
	return service.count(func() error { return service.PhaseService.AddBuildCost(costUSD, isEstimate) })
}

// AddUnknownCostTokens adds the tokens under the lock.
func (service *lockedPhaseService) AddUnknownCostTokens(tokens int) error {
	return service.count(func() error { return service.PhaseService.AddUnknownCostTokens(tokens) })
}

// AddCodexUsage counts the Codex call under the lock.
func (service *lockedPhaseService) AddCodexUsage(tokens int) error {
	return service.count(func() error { return service.PhaseService.AddCodexUsage(tokens) })
}

// SetDifficulty saves the difficulty under the lock.
func (service *lockedPhaseService) SetDifficulty(score sharedmodels.ComplexityScore) error {
	return service.change(func() error { return service.PhaseService.SetDifficulty(score) })
}

// SetUserDifficulty reads the saved reasons and writes the user's number in one locked change.
func (service *lockedPhaseService) SetUserDifficulty(number int) (sharedmodels.ComplexityScore, error) {
	var score sharedmodels.ComplexityScore
	err := service.change(func() error {
		var changeError error
		score, changeError = service.PhaseService.SetUserDifficulty(number)
		return changeError
	})
	return score, err
}

// SetThinkingFallback saves the per-model fallback under the lock.
func (service *lockedPhaseService) SetThinkingFallback(model string, level string) error {
	return service.change(func() error { return service.PhaseService.SetThinkingFallback(model, level) })
}

// RecordThinkingFallback checks and saves the per-model fallback in one locked change.
func (service *lockedPhaseService) RecordThinkingFallback(model string, level string) (bool, error) {
	changed := false
	err := service.change(func() error {
		var changeError error
		changed, changeError = service.PhaseService.RecordThinkingFallback(model, level)
		return changeError
	})
	return changed, err
}

// change saves the waiting counts and then runs the change, both under the lock.
func (service *lockedPhaseService) change(change func() error) error {
	return ChangeStateUnderLock(service.stateLock, service.logger, func() error {
		if err := service.saveWaitingCounts(); err != nil {
			return err
		}
		return change()
	})
}

// count runs a change that counts a finished model call. When the project is busy the count waits for the next change
// and there is no error: an error here would throw away the result of the call, which is already paid.
func (service *lockedPhaseService) count(count func() error) error {
	err := service.change(count)
	var projectBusy *sharederrors.ErrProjectBusy
	if !errors.As(err, &projectBusy) {
		return err
	}
	service.logger.Warn("a cost or a call is counted later, because the project is busy")
	service.waitingMutex.Lock()
	defer service.waitingMutex.Unlock()
	service.waitingCounts = append(service.waitingCounts, count)
	return nil
}

// saveWaitingCounts saves every count that waits. A count that fails stays, and so do the ones after it.
func (service *lockedPhaseService) saveWaitingCounts() error {
	service.waitingMutex.Lock()
	defer service.waitingMutex.Unlock()
	for len(service.waitingCounts) > 0 {
		if err := service.waitingCounts[0](); err != nil {
			return err
		}
		service.waitingCounts = service.waitingCounts[1:]
	}
	return nil
}
