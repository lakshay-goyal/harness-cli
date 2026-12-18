package bench

import (
	"encoding/json"
	"fmt"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/types"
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

// RepairCountsFromEvents counts failed steps and the ones repaired without a person from a task's event log:
// every repair event with attempt 1 is one failed step repaired without a person; a failed phase with no repair
// event in it is one failed step that stayed unrepaired. With no such events both counts are zero (not measured).
func RepairCountsFromEvents(events []types.Event) (int, int) {
	failedSteps := 0
	repairedWithoutPerson := 0
	phasesWithRepair := map[string]bool{}
	for _, event := range events {
		if event.Type == eventadapters.EventTypeRepair {
			var repair types.RepairData
			if json.Unmarshal(event.Data, &repair) != nil {
				continue
			}
			phasesWithRepair[event.Phase] = true
			if repair.Attempt == 1 {
				failedSteps++
				repairedWithoutPerson++
			}
		}
	}
	for _, event := range events {
		if event.Type != eventadapters.EventTypePhaseFinished {
			continue
		}
		var finished struct {
			Result string `json:"result"`
		}
		if json.Unmarshal(event.Data, &finished) != nil || finished.Result != eventadapters.PhaseResultFailed {
			continue
		}
		if !phasesWithRepair[event.Phase] {
			failedSteps++
		}
	}
	return failedSteps, repairedWithoutPerson
}
