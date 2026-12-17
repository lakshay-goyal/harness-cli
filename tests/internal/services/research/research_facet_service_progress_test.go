package research_test

import (
	"encoding/json"
	"testing"
)

// Reads the progress events as plain JSON, so this file compiles before the new types exist.

// T3 (S08-017): research sends one progress event for every facet that ends, with the same label and total 6.
func TestRunFacetsSendsOneProgressEventPerFinishedFacet(t *testing.T) {
	fixture := newResearchFacetTestFixture()

	_, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	doneValues := map[int]bool{}
	label := ""
	for _, event := range fixture.sink.events {
		if event.Type != "progress" {
			continue
		}
		var data struct {
			Label string `json:"label"`
			Done  int    `json:"done"`
			Total int    `json:"total"`
		}
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatalf("progress data is not ProgressData: %s", event.Data)
		}
		if data.Total != 6 || data.Label == "" || (label != "" && data.Label != label) {
			t.Errorf("expected total 6 and one label, got %+v", data)
		}
		label = data.Label
		doneValues[data.Done] = true
	}
	for done := 1; done <= 6; done++ {
		if !doneValues[done] {
			t.Errorf("expected a progress event with done %d, got %v", done, doneValues)
		}
	}
	if len(doneValues) != 6 {
		t.Errorf("expected exactly six progress events, got %v", doneValues)
	}
}
