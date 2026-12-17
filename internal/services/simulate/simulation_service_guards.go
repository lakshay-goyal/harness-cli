package simulate

import (
	"fmt"
	"path/filepath"

	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/shared"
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

// productEntryExists reports whether the product's entry file exists. The repository may implement the optional
// ProductEntryExists(path) method; older fakes only know src/main.ts through CompiledEntryExists.
type productEntryExistsRepository interface {
	ProductEntryExists(relativePath string) (bool, error)
}

// guardProjectIsBuilt stops when the product's entry file is missing: simulating template stubs would prove nothing.
func (service *simulationService) guardProjectIsBuilt(program shared.ProductProgram) error {
	var exists bool
	var err error
	if checker, canCheck := service.simulationRepository.(productEntryExistsRepository); canCheck {
		exists, err = checker.ProductEntryExists(program.EntryPath())
	} else if program.EntryPath() == verifymodels.CompiledEntryFile {
		exists, err = service.simulationRepository.CompiledEntryExists()
	}
	if err != nil {
		service.logger.Error("checking for the compiled project failed", "error", err)
		return simulateerrors.NewErrPreparingSimulation(err)
	}
	if !exists {
		return simulateerrors.NewErrSimulationNotBuilt(filepath.Join(service.settings.ProjectDirectory, filepath.FromSlash(program.EntryPath())))
	}
	return nil
}

// simulationPhaseOutcome turns the layer status into the reason to block the phase ("" = do not block) and the
// error `forge simulate` exits with: fail (6) and unknown (7) block the phase, error_infra (9) does not, and pass
// and warn are no error.
func simulationPhaseOutcome(run *verifymodels.SimulationRun) (string, error) {
	reason := firstSimulationExplainingNote(run.Layer.Notes)
	switch run.Layer.Status {
	case sharedmodels.CheckStatusPass, sharedmodels.CheckStatusWarn:
		return "", nil
	case sharedmodels.CheckStatusFail:
		failedCount := countFailedLedgerAssertions(run.Assertions)
		blockReason := fmt.Sprintf("L3 simulation failed: %d assertion(s)", failedCount)
		if failedRunsMessage := findFailedRunsMessage(run.Assertions); failedRunsMessage != "" {
			return blockReason + ". " + failedRunsMessage, simulateerrors.NewErrSimulationRunsFailed(run.RunID, failedCount, failedRunsMessage)
		}
		if proofMessage := findProofSheetFailure(run.Assertions); proofMessage != "" {
			return blockReason + ". proof sheet: " + proofMessage, simulateerrors.NewErrSimulationRunsFailed(run.RunID, failedCount, "proof sheet: "+proofMessage)
		}
		return blockReason, simulateerrors.NewErrSimulationFailed(run.RunID, failedCount)
	case sharedmodels.CheckStatusErrorInfra:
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

// findFailedRunsMessage is the message of a failed runs_succeed check, or "" when that check passed.
func findFailedRunsMessage(assertions []verifymodels.LedgerAssertionResult) string {
	for _, assertion := range assertions {
		if assertion.ID == verifymodels.AssertionRunsSucceed && assertion.Status == sharedmodels.CheckStatusFail {
			return assertion.Message
		}
	}
	return ""
}

// findProofSheetFailure is the message of a failed proof_sheet assertion, or "" when none failed.
func findProofSheetFailure(assertions []verifymodels.LedgerAssertionResult) string {
	for _, assertion := range assertions {
		if assertion.ID == "proof_sheet" && assertion.Status == sharedmodels.CheckStatusFail {
			return assertion.Message
		}
	}
	return ""
}

// countFailedLedgerAssertions counts the assertions whose status is fail.
func countFailedLedgerAssertions(assertions []verifymodels.LedgerAssertionResult) int {
	failedCount := 0
	for _, assertion := range assertions {
		if assertion.Status == sharedmodels.CheckStatusFail {
			failedCount++
		}
	}
	return failedCount
}
