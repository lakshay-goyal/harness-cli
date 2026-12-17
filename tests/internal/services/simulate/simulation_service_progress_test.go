package simulate_test

import (
	"context"
	"encoding/json"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// S08-017 (D102 m7): simulation sends progress before and after the harness runs.
func TestSimulationSendsProgressAroundTheHarness(t *testing.T) {
	fixture := newSimulationServiceFixture(t)

	if _, _, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest()); err != nil {
		t.Fatalf("expected a passing simulation, got %v", err)
	}

	progresses := []types.ProgressData{}
	for _, event := range fixture.eventSink.Events {
		if event.Type != eventadapters.EventTypeProgress {
			continue
		}
		var data types.ProgressData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatalf("bad progress data %s: %v", event.Data, err)
		}
		progresses = append(progresses, data)
	}
	if len(progresses) != 2 || progresses[0].Done != 0 || progresses[1].Done != 1 || progresses[0].Total != 1 || progresses[1].Total != 1 {
		t.Fatalf("expected progress 0/1 then 1/1, got %+v", progresses)
	}
	for _, progress := range progresses {
		if progress.Label != "simulation" {
			t.Errorf("expected label simulation, got %+v", progress)
		}
	}
}
