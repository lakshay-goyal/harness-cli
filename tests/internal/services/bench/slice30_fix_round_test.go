package bench_test

import (
	"testing"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/services/bench"
)

// Fix minor: the repaired-without-person measure is part of EvaluateMeasures output.
func TestSlice30FixRepairMeasureIsInScorecardMeasures(t *testing.T) {
	measures := bench.EvaluateMeasures(bench.ScoreMeasureInput{})
	found := false
	for _, measure := range measures {
		if measure.Name == bench.RepairMeasureName || measure.Name == "failed_steps_repaired_without_person" {
			found = true
			if measure.Outcome != benchmodels.MeasureOutcomeNotMeasured {
				t.Errorf("with no data repair measure = %+v, want not_measured", measure)
			}
		}
	}
	if !found {
		t.Errorf("repair measure missing from %+v", measures)
	}
}
