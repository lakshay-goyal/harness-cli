package simulate

import (
	"fmt"
	"path/filepath"

	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/models"
)

// guardSimulationSettings refuses settings that would make the harness write or read the wrong folder (D10).
func (service *simulationService) guardSimulationSettings() error {
	settings := service.settings
	if !filepath.IsAbs(settings.ProjectDirectory) {
		return simulateerrors.NewErrSimulationMisconfigured("FORGE_PROJECT_DIR", "must be an absolute path")
	}
	if !filepath.IsAbs(settings.StateDirectory) {
		return simulateerrors.NewErrSimulationMisconfigured("FORGE_DIR", "must be an absolute path")
	}
	expectedStateDirectory := filepath.Join(filepath.Clean(settings.ProjectDirectory), simulationStateFolderName)
	if filepath.Clean(settings.StateDirectory) != expectedStateDirectory {
		return simulateerrors.NewErrSimulationMisconfigured("FORGE_DIR", "must be "+expectedStateDirectory+" for simulate")
	}
	if settings.RandomSource == nil {
		return simulateerrors.NewErrSimulationMisconfigured("random_source", "is not set")
	}
	return nil
}

// guardProjectIsBuilt stops when there is no src/main.ts: simulating template stubs would prove nothing (D09).
func (service *simulationService) guardProjectIsBuilt() error {
	exists, err := service.simulationRepository.CompiledEntryExists()
	if err != nil {
		service.logger.Error("checking for the compiled project failed", "error", err)
		return simulateerrors.NewErrPreparingSimulation(err)
	}
	if !exists {
		return simulateerrors.NewErrSimulationNotBuilt(filepath.Join(service.settings.ProjectDirectory, models.CompiledEntryFile))
	}
	return nil
}

// simulationPhaseOutcome turns the layer status into the reason to block the phase ("" = do not block) and the
// error `forge simulate` exits with: fail (6) and unknown (7) block the phase, error_infra (9) does not, and pass
// and warn are no error.
func simulationPhaseOutcome(run *models.SimulationRun) (string, error) {
	reason := firstSimulationExplainingNote(run.Layer.Notes)
	switch run.Layer.Status {
	case models.CheckStatusPass, models.CheckStatusWarn:
		return "", nil
	case models.CheckStatusFail:
		failedCount := countFailedLedgerAssertions(run.Assertions)
		return fmt.Sprintf("L3 simulation failed: %d assertion(s)", failedCount), simulateerrors.NewErrSimulationFailed(run.RunID, failedCount)
	case models.CheckStatusErrorInfra:
		return "", simulateerrors.NewErrSimulationInfrastructure(run.RunID, reason)
	default:
		return reason, simulateerrors.NewErrSimulationInconclusive(run.RunID, reason)
	}
}

// firstSimulationExplainingNote is the first note after the "zone … · seed … · faults …" line, which explains the status.
func firstSimulationExplainingNote(notes []string) string {
	if len(notes) < 2 {
		return "no reason was recorded"
	}
	return notes[1]
}

// countFailedLedgerAssertions counts the assertions whose status is fail.
func countFailedLedgerAssertions(assertions []models.LedgerAssertionResult) int {
	failedCount := 0
	for _, assertion := range assertions {
		if assertion.Status == models.CheckStatusFail {
			failedCount++
		}
	}
	return failedCount
}
