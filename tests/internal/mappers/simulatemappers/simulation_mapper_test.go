package simulatemappers_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	simulatemappers "harness_cli/internal/mappers/simulatemappers"

	"harness_cli/internal/dtos/simulatedtos"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// simulationMapperRunID is the run id of the mapper fixture.
const simulationMapperRunID = "run-20261128T090000-0a1b2c"

// simulationMapperRun is a saved run with one clean and one dirty timeline entry and one failed assertion.
func simulationMapperRun() *verifymodels.SimulationRun {
	return &verifymodels.SimulationRun{
		SchemaVersion: verifymodels.CurrentSimulationSchemaVersion,
		RunID:         simulationMapperRunID,
		Window:        "7d",
		TimeZone:      "Europe/London",
		Seed:          1,
		Faults:        true,
		Layer: verifymodels.LayerResult{
			Status:     sharedmodels.CheckStatusFail,
			Simulation: &verifymodels.SimulationResult{RunID: simulationMapperRunID, Window: "7d", Ledger: map[string]string{"entries": "2", "weekend_entries": "1"}},
			Notes:      []string{"zone Europe/London · seed 1 · faults on"},
		},
		Assertions: []verifymodels.LedgerAssertionResult{
			{ID: verifymodels.AssertionNoDuplicateEffects, Source: verifymodels.AssertionSourceBuiltIn, Status: sharedmodels.CheckStatusPass, Observed: "0 duplicate keys"},
			{ID: "SC2", Source: verifymodels.AssertionSourceCriterion, Text: "0 on weekends", Status: sharedmodels.CheckStatusFail, Observed: "1 on weekends", Message: "Sat 05 Dec has 1 entry\x1b (expected 0)"},
		},
		Timeline: []verifymodels.TimelineEntry{
			{At: time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC), LocalTime: "Mon 30 Nov 09:00", NodeID: "publish", Connector: "x", Operation: "posts.create", Effects: sharedmodels.EffectExternalWrite, PayloadPreview: `{"text":"Shipping notes for week 49"}`},
			{At: time.Date(2026, 12, 5, 9, 0, 0, 0, time.UTC), LocalTime: "Sat 05 Dec 09:00", NodeID: "publish", Connector: "x", Operation: "posts.create", Effects: sharedmodels.EffectExternalWrite, PayloadPreview: "{\"text\":\"line one\nline\ttwo\"}"},
		},
	}
}

// T27 (R27, R36, E27): a timeline line reads "On <local time> it would call <connector>.<operation> (node <id>): <preview>";
// the DTO copies the run, keeps every timeline line and replaces control characters with '?'.
func TestSimulationMapperBuildsTimelineLinesAndCleansText(t *testing.T) {
	run := simulationMapperRun()

	firstLine := simulatemappers.ToTimelineLine(run.Timeline[0])
	simulationDTO := simulatemappers.ToSimulationDTO(run)

	expectedFirstLine := `On Mon 30 Nov 09:00 it would call x.posts.create (node publish): {"text":"Shipping notes for week 49"}`
	if firstLine != expectedFirstLine {
		t.Errorf("expected %q, got %q", expectedFirstLine, firstLine)
	}
	if simulationDTO.RunID != simulationMapperRunID || simulationDTO.Window != "7d" || simulationDTO.TimeZone != "Europe/London" ||
		simulationDTO.Seed != 1 || !simulationDTO.Faults || simulationDTO.Status != "fail" {
		t.Errorf("unexpected DTO header %+v", simulationDTO)
	}
	if simulationDTO.Directory != ".forge/sim/"+simulationMapperRunID+"/" {
		t.Errorf("expected the run directory, got %q", simulationDTO.Directory)
	}
	if !reflect.DeepEqual(simulationDTO.Metrics, map[string]string{"entries": "2", "weekend_entries": "1"}) {
		t.Errorf("expected the metrics copied, got %v", simulationDTO.Metrics)
	}
	expectedTimeline := []string{expectedFirstLine, `On Sat 05 Dec 09:00 it would call x.posts.create (node publish): {"text":"line one?line?two"}`}
	if !reflect.DeepEqual(simulationDTO.Timeline, expectedTimeline) {
		t.Errorf("expected timeline %q, got %q", expectedTimeline, simulationDTO.Timeline)
	}
	expectedAssertion := simulatedtos.SimulationAssertionDTO{ID: "SC2", Status: "fail", Text: "0 on weekends", Observed: "1 on weekends", Message: "Sat 05 Dec has 1 entry? (expected 0)"}
	if len(simulationDTO.Assertions) != 2 || !reflect.DeepEqual(simulationDTO.Assertions[1], expectedAssertion) {
		t.Errorf("expected the cleaned SC2 assertion %+v, got %+v", expectedAssertion, simulationDTO.Assertions)
	}
	if !reflect.DeepEqual(simulationDTO.Notes, []string{"zone Europe/London · seed 1 · faults on"}) {
		t.Errorf("expected the notes copied, got %v", simulationDTO.Notes)
	}
}

// T27 (R27): a long timeline keeps every line in the DTO, and a run whose harness failed (no simulation result)
// still maps without metrics.
func TestSimulationMapperKeepsEveryLineAndHandlesRunsWithoutOutputs(t *testing.T) {
	longRun := simulationMapperRun()
	for index := 0; index < 118; index++ {
		longRun.Timeline = append(longRun.Timeline, longRun.Timeline[0])
	}
	failedRun := &verifymodels.SimulationRun{
		SchemaVersion:   verifymodels.CurrentSimulationSchemaVersion,
		RunID:           simulationMapperRunID,
		Window:          "7d",
		TimeZone:        "UTC",
		HarnessExitCode: 1,
		Layer:           verifymodels.LayerResult{Status: sharedmodels.CheckStatusErrorInfra, Notes: []string{"zone UTC · seed 1 · faults off", "simulation aborted: boom"}},
	}

	longDTO := simulatemappers.ToSimulationDTO(longRun)
	failedDTO := simulatemappers.ToSimulationDTO(failedRun)

	if len(longDTO.Timeline) != 120 {
		t.Errorf("expected all 120 timeline lines, got %d", len(longDTO.Timeline))
	}
	if failedDTO.Status != "error_infra" || len(failedDTO.Metrics) != 0 || len(failedDTO.Timeline) != 0 {
		t.Errorf("expected an error_infra DTO without metrics or timeline, got %+v", failedDTO)
	}
	if !strings.HasPrefix(failedDTO.Notes[1], "simulation aborted") {
		t.Errorf("expected the abort note kept, got %v", failedDTO.Notes)
	}
}
