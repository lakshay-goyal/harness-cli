package shared

import (
	"log/slog"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// PhaseDecoratorIndexFailedLog is logged at warn level when FORGE.md could not be grown after a phase passed.
const PhaseDecoratorIndexFailedLog = "FORGE.md was not updated after the phase passed; the phase result is kept"

// forgeIndexingPhaseService adds each passed phase's index points to FORGE.md (R12, D17).
// It copies the "log, don't fail" decorator of deploy.versionedDeployService: a FORGE.md failure is a warning,
// never a failed phase (D18).
type forgeIndexingPhaseService struct {
	inner             types.PhaseService
	forgeIndexService types.ForgeIndexService
	logger            *slog.Logger
}

// NewForgeIndexingPhaseService returns a PhaseService whose CompletePhase also grows FORGE.md.
func NewForgeIndexingPhaseService(inner types.PhaseService, forgeIndexService types.ForgeIndexService, logger *slog.Logger) types.PhaseService {
	return &forgeIndexingPhaseService{inner: inner, forgeIndexService: forgeIndexService, logger: logger}
}

// CompletePhase completes the phase, then adds its index points to FORGE.md.
func (service *forgeIndexingPhaseService) CompletePhase(phase sharedmodels.ProjectPhase) error {
	// 1. Complete the phase. Its error comes back as it is, and FORGE.md is left alone.
	if err := service.inner.CompletePhase(phase); err != nil {
		return err
	}

	// 2. Add the phase's index points. The phase has already passed, so a failure is only a warning (D18).
	if err := service.forgeIndexService.AddIndexPointsForPhase(phase); err != nil {
		service.logger.Warn(PhaseDecoratorIndexFailedLog, "phase", string(phase), "error", err)
	}
	return nil
}

// releasePhaseLock goes straight to the inner service, which holds the lock.
func (service *forgeIndexingPhaseService) releasePhaseLock() {
	if holder, holdsLock := service.inner.(phaseLockHolder); holdsLock {
		holder.releasePhaseLock()
	}
}

// workAsCandidate goes straight to the inner service, which holds the lock.
func (service *forgeIndexingPhaseService) workAsCandidate() {
	if holder, holdsLock := service.inner.(phaseLockHolder); holdsLock {
		holder.workAsCandidate()
	}
}

// CurrentState goes straight to the inner service.
func (service *forgeIndexingPhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	return service.inner.CurrentState()
}

// StartPhase goes straight to the inner service.
func (service *forgeIndexingPhaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	return service.inner.StartPhase(phase)
}

// ContinuePhase goes straight to the inner service.
func (service *forgeIndexingPhaseService) ContinuePhase(phase sharedmodels.ProjectPhase) error {
	return service.inner.ContinuePhase(phase)
}

// RecordGate goes straight to the inner service.
func (service *forgeIndexingPhaseService) RecordGate(gate sharedmodels.GateRecord) error {
	return service.inner.RecordGate(gate)
}

// BlockPhase goes straight to the inner service.
func (service *forgeIndexingPhaseService) BlockPhase(phase sharedmodels.ProjectPhase, reason string) error {
	return service.inner.BlockPhase(phase, reason)
}

// CancelPhase goes straight to the inner service.
func (service *forgeIndexingPhaseService) CancelPhase(phase sharedmodels.ProjectPhase, reason string) error {
	return service.inner.CancelPhase(phase, reason)
}

// SetDifficulty goes straight to the inner service.
func (service *forgeIndexingPhaseService) SetDifficulty(score sharedmodels.ComplexityScore) error {
	return service.inner.SetDifficulty(score)
}

// SetUserDifficulty goes straight to the inner service.
func (service *forgeIndexingPhaseService) SetUserDifficulty(number int) (sharedmodels.ComplexityScore, error) {
	return service.inner.SetUserDifficulty(number)
}

// SetThinkingFallback goes straight to the inner service.
func (service *forgeIndexingPhaseService) SetThinkingFallback(model string, level string) error {
	return service.inner.SetThinkingFallback(model, level)
}

// RecordThinkingFallback goes straight to the inner service.
func (service *forgeIndexingPhaseService) RecordThinkingFallback(model string, level string) (bool, error) {
	return service.inner.RecordThinkingFallback(model, level)
}

// AddBuildCost goes straight to the inner service.
func (service *forgeIndexingPhaseService) AddBuildCost(costUSD float64, isEstimate bool) error {
	return service.inner.AddBuildCost(costUSD, isEstimate)
}

// AddUnknownCostTokens goes straight to the inner service.
func (service *forgeIndexingPhaseService) AddUnknownCostTokens(tokens int) error {
	return service.inner.AddUnknownCostTokens(tokens)
}

// AddCodexUsage goes straight to the inner service.
func (service *forgeIndexingPhaseService) AddCodexUsage(tokens int) error {
	return service.inner.AddCodexUsage(tokens)
}

// AppendAudit goes straight to the inner service.
func (service *forgeIndexingPhaseService) AppendAudit(entry sharedmodels.AuditEntry) error {
	return service.inner.AppendAudit(entry)
}

// ListAudit goes straight to the inner service.
func (service *forgeIndexingPhaseService) ListAudit() ([]sharedmodels.AuditEntry, error) {
	return service.inner.ListAudit()
}
