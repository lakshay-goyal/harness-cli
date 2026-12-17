package research_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
)

// m2: error messages name the actual run path of a production run, not runs/current/work.
func TestResearchErrorsNameTheActualRunPath(t *testing.T) {
	const runID = "run-20261201T090000-aaaaaa"
	harness := newGapTestHarness(t, gapTestOptions{researchRunID: runID})
	harness.seedSavedAnalysis(t, nil)
	gapsPath := sharedrepositories.RunWorkPath(runID, "research/gaps.json")
	if err := harness.store.MemoryFileStore.WriteFile(gapsPath, []byte("not json")); err != nil {
		t.Fatal(err)
	}
	_, err := harness.service.LoadOrAnalyzeGaps(context.Background(), false)
	if err == nil {
		t.Fatal("expected a load failure")
	}
	if !strings.Contains(err.Error(), gapsPath) {
		t.Fatalf("error = %q, want it to name %s", err.Error(), gapsPath)
	}
	if strings.Contains(err.Error(), "runs/current/") {
		t.Fatalf("error = %q, must not name runs/current", err.Error())
	}
	if got := researchrepositories.GapsLocation(harness.researchRepository); got != gapsPath {
		t.Fatalf("GapsLocation = %q, want %q", got, gapsPath)
	}
}
