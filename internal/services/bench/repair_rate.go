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

// RepairCountsFromEvents counts failed steps and the ones repaired without a person from a task's event log.
// Every repair event with attempt 1 is one failed step; it counts as repaired without a person only when its phase
// later finishes passed. A failed phase with no repair event is one more failed, unrepaired step. With no such
// events both counts are zero (not measured).
func RepairCountsFromEvents(events []types.Event) (int, int) {
	tally := &repairEventTally{
		repairStepsByPhase: map[string]int{},
		phasesWithRepair:   map[string]bool{},
		phaseResults:       map[string]string{},
	}
	for _, event := range events {
		switch event.Type {
		case eventadapters.EventTypeRepair:
			tally.recordRepair(event)
		case eventadapters.EventTypePhaseFinished:
			tally.recordPhaseFinished(event)
		}
	}
	return tally.totals()
}

type repairEventTally struct {
	failedSteps        int
	repairStepsByPhase map[string]int
	phasesWithRepair   map[string]bool
	phaseResults       map[string]string
}

func (tally *repairEventTally) recordRepair(event types.Event) {
	var repair types.RepairData
	if json.Unmarshal(event.Data, &repair) != nil {
		return
	}
	tally.phasesWithRepair[event.Phase] = true
	if repair.Attempt == 1 {
		tally.failedSteps++
		tally.repairStepsByPhase[event.Phase]++
	}
}

func (tally *repairEventTally) recordPhaseFinished(event types.Event) {
	var finished struct {
		Phase  string `json:"phase"`
		Result string `json:"result"`
	}
	if json.Unmarshal(event.Data, &finished) != nil {
		return
	}
	phase := event.Phase
	if phase == "" {
		phase = finished.Phase
	}
	if finished.Result != "" {
		tally.phaseResults[phase] = finished.Result
	}
}

func (tally *repairEventTally) totals() (int, int) {
	repairedWithoutPerson := 0
	for phase, steps := range tally.repairStepsByPhase {
		if tally.phaseResults[phase] == eventadapters.PhaseResultPassed {
			repairedWithoutPerson += steps
		}
	}
	for phase, result := range tally.phaseResults {
		if result == eventadapters.PhaseResultFailed && !tally.phasesWithRepair[phase] {
			tally.failedSteps++
		}
	}
	return tally.failedSteps, repairedWithoutPerson
}
