package bench_test

import (
	"encoding/json"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/services/bench"
	"harness_cli/internal/types"
)

// Round 2 minor: the repair measure is populated from repair and failed-phase events.
func TestSlice30Round2RepairMeasurePopulatedFromEvents(t *testing.T) {
	events := []types.Event{}
	for index := 0; index < 4; index++ {
		events = append(events, types.Event{Phase: "build", Type: eventadapters.EventTypeRepair,
			Data: json.RawMessage(`{"cause":"code guard: TypeError","attempt":1}`)})
	}
	events = append(events,
		types.Event{Phase: "build", Type: eventadapters.EventTypeRepair, Data: json.RawMessage(`{"cause":"code guard: TypeError","attempt":2}`)},
		types.Event{Phase: "build", Type: eventadapters.EventTypePhaseFinished, Data: json.RawMessage(`{"phase":"build","result":"passed"}`)},
		types.Event{Phase: "verify", Type: eventadapters.EventTypePhaseFinished, Data: json.RawMessage(`{"phase":"verify","result":"failed"}`)},
	)
	failed, repaired := bench.RepairCountsFromEvents(events)
	if failed != 5 || repaired != 4 {
		t.Fatalf("counts = %d/%d, want 5 failed and 4 repaired", failed, repaired)
	}
	measures := bench.EvaluateMeasures(bench.ScoreMeasureInput{FailedSteps: failed, RepairedWithoutPerson: repaired})
	found := false
	for _, measure := range measures {
		if measure.Name != bench.RepairMeasureName {
			continue
		}
		found = true
		if measure.Outcome != benchmodels.MeasureOutcomePassed {
			t.Errorf("repair measure = %+v, want passed at 80%%", measure)
		}
	}
	if !found {
		t.Fatalf("repair measure missing from %+v", measures)
	}
}

// Final minor + review major: a repair in a phase that later fails is a failed step, not a successful repair.
func TestSlice30Round2FailedRepairCountsAsUnrepaired(t *testing.T) {
	events := []types.Event{
		{Phase: "build", Type: eventadapters.EventTypeRepair, Data: json.RawMessage(`{"cause":"code guard: TypeError","attempt":1}`)},
		{Phase: "build", Type: eventadapters.EventTypePhaseFinished, Data: json.RawMessage(`{"phase":"build","result":"failed"}`)},
	}
	failed, repaired := bench.RepairCountsFromEvents(events)
	if failed != 1 || repaired != 0 {
		t.Fatalf("failed repair counts = %d/%d, want 1 failed and 0 repaired", failed, repaired)
	}
	measures := bench.EvaluateMeasures(bench.ScoreMeasureInput{FailedSteps: failed, RepairedWithoutPerson: repaired})
	for _, measure := range measures {
		if measure.Name == bench.RepairMeasureName && measure.Outcome != benchmodels.MeasureOutcomeFailed {
			t.Errorf("failed repair measure = %+v, want failed", measure)
		}
	}
}
