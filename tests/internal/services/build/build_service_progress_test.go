package build_test

import (
	"encoding/json"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// S08-017 (D102 m7): the build sends one progress event per node.
func TestBuildSendsProgressForEveryNode(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())

	if _, err := fixture.run(); err != nil {
		t.Fatalf("expected a passing build, got %v", err)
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
		if event.RunID != "run-build-progress" {
			t.Errorf("expected the app run id, got %q", event.RunID)
		}
		progresses = append(progresses, data)
	}
	if len(progresses) != 6 {
		t.Fatalf("expected 6 progress events, got %+v", progresses)
	}
	for index, progress := range progresses {
		if progress.Label != "build nodes" || progress.Done != index+1 || progress.Total != 6 {
			t.Errorf("progress %d: expected build nodes %d/6, got %+v", index, index+1, progress)
		}
	}
}

// S08-017 (m3): a failed node does not advance progress as if it finished.
func TestBuildFailedNodeDoesNotAdvanceProgress(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.failL1("guard", "mutant duplicate_post is rejected", "guard returned ok")

	if _, err := fixture.run(); err == nil {
		t.Fatal("expected the build to fail at guard")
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
	if len(progresses) != 2 {
		t.Fatalf("expected progress for the two successful nodes only, got %+v", progresses)
	}
	for index, progress := range progresses {
		if progress.Label != "build nodes" || progress.Done != index+1 || progress.Total != 6 {
			t.Errorf("progress %d: expected build nodes %d/6, got %+v", index, index+1, progress)
		}
	}
}
