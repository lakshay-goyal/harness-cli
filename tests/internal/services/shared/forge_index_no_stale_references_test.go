package shared_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	shared "harness_cli/internal/services/shared"
)

// T3 (S08-035): the index never names a file Forge does not make.
func TestForgeIndexNamesNoNeverMadeFile(t *testing.T) {
	phases := []sharedmodels.ProjectPhase{
		sharedmodels.PhaseIntake, sharedmodels.PhaseResearch, sharedmodels.PhaseDesign, sharedmodels.PhaseBuild,
		sharedmodels.PhaseVerify, sharedmodels.PhaseSimulate, sharedmodels.PhaseDeploy, sharedmodels.PhaseMonitor,
	}
	for _, phase := range phases {
		for _, point := range shared.IndexPointsForPhase(phase, ".forge") {
			for _, stale := range []string{"traceability.json", "roundup_content", "rubrics/roundup", "research/brief.md", "research/claims.jsonl", "research/gaps.json"} {
				if strings.Contains(point.Path, stale) || strings.Contains(point.Description, stale) {
					t.Errorf("phase %s index names stale file %q via %+v", phase, stale, point)
				}
			}
		}
	}
}
