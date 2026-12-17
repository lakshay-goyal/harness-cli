package intake_test

import (
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/intake"
)

// A phase that goes on after a cancel, or in a later Forge process, is checked like a phase that starts: a product that
// was changed in between stops it.
func TestAPhaseThatGoesOnIsCheckedLikeAStart(t *testing.T) {
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		if phaseGate.Phase == sharedmodels.PhaseIntake {
			continue // intake writes the contract, so it has no start check
		}
		t.Run(string(phaseGate.Phase), func(t *testing.T) {
			harness, _ := signedN8nProject(t)
			source := &forcedEvidenceSource{forcedStage: intake.FrameworkStageOfPhase(phaseGate.Phase), forcedMoment: intake.FrameworkCheckStart, forcedFramework: "python"}
			changeService, _ := newGuardedChangeService(harness, source, harness.sink)

			err := intake.NewFrameworkCheckedPhaseService(harness.phaseService, changeService).ContinuePhase(phaseGate.Phase)

			if errorCodeOf(err) != "framework_mismatch" {
				t.Errorf("err = %v, want framework_mismatch", err)
			}
		})
	}
}
