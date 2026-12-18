package bench_test

import (
	"testing"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/services/bench"
)

// T6 (S07-095): the repair metric passes at 80% and fails below; no failed steps is honestly not measured.
func TestSlice30FailedBenchStepsRepairedWithoutPersonMetric(t *testing.T) {
	passed := bench.RepairedWithoutPersonMeasure(5, 4)
	if passed.Outcome != benchmodels.MeasureOutcomePassed {
		t.Errorf("4 of 5 repaired = %+v, want passed (80%%)", passed)
	}
	if failed := bench.RepairedWithoutPersonMeasure(8, 6); failed.Outcome != benchmodels.MeasureOutcomeFailed {
		t.Errorf("6 of 8 repaired = %+v, want failed", failed)
	}
	if none := bench.RepairedWithoutPersonMeasure(0, 0); none.Outcome != benchmodels.MeasureOutcomeNotMeasured {
		t.Errorf("no failed steps = %+v, want not_measured", none)
	}
}
