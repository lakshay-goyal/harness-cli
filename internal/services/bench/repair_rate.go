package bench

import (
	"fmt"

	"harness_cli/internal/models/benchmodels"
)

// The S07 done-when repair target.
const (
	RepairMeasureName            = "failed_steps_repaired_without_person"
	MinRepairedWithoutPersonRate = 0.8
	repairMetricPercentScale     = 100.0
)

// RepairedWithoutPersonMeasure scores the share of failed bench steps repaired without a person. With no failed
// steps it is honestly not measured.
func RepairedWithoutPersonMeasure(failedSteps int, repairedWithoutPerson int) benchmodels.BenchMeasure {
	if failedSteps <= 0 {
		return benchmodels.BenchMeasure{Name: RepairMeasureName, Outcome: benchmodels.MeasureOutcomeNotMeasured, Reason: "no failed steps were recorded; live 80% repair proof is NOT_RUN: run forge bench run --filter ten --repetitions 3 --models <models> --max-cost <usd>, score it, and check failed_steps_repaired_without_person"}
	}
	rate := float64(repairedWithoutPerson) / float64(failedSteps)
	reason := fmt.Sprintf("repaired %d of %d failed steps without a person (target %.0f%%)", repairedWithoutPerson, failedSteps, MinRepairedWithoutPersonRate*repairMetricPercentScale)
	if rate+1e-9 >= MinRepairedWithoutPersonRate {
		return benchmodels.BenchMeasure{Name: RepairMeasureName, Outcome: benchmodels.MeasureOutcomePassed, Value: rate}
	}
	return benchmodels.BenchMeasure{Name: RepairMeasureName, Outcome: benchmodels.MeasureOutcomeFailed, Reason: reason, Value: rate}
}
