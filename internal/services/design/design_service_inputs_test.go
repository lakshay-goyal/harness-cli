package design

import (
	"testing"

	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// T20 (S75 R16, E09): the design inputs accept the empty research of the no-research ablation: a reference with
// zero steps, a gap list with zero gaps and no claims file are valid inputs, never an error for being empty.
func TestLoadDesignInputsAcceptsEmptyResearch(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.memoryStore = storage.NewMemoryFileStore()
	harness.fileStore.MemoryFileStore = harness.memoryStore
	requireNoError(t, intakerepositories.NewIntentRepository(harness.memoryStore).SaveIntent(testutil.NewXPostingIntent()), "saving the intent")
	researchRepository := researchrepositories.NewResearchRepository(harness.memoryStore)
	requireNoError(t, researchRepository.SaveReference(&researchmodels.ReferenceWorkflow{Steps: []researchmodels.ReferenceStep{}}), "saving the empty reference")
	requireNoError(t, researchRepository.SaveGaps(&researchmodels.GapList{Gaps: []researchmodels.Gap{}}), "saving the empty gaps")
	service, isDesignService := harness.newService().(*designService)
	if !isDesignService {
		t.Fatal("expected NewDesignService to build a *designService")
	}

	inputs, err := service.loadDesignInputs()

	requireNoError(t, err, "loading empty design inputs")
	if inputs.intent == nil {
		t.Error("expected the intent loaded")
	}
	if inputs.claims == nil || len(inputs.claims) != 0 {
		t.Errorf("expected an empty claim list, got %#v", inputs.claims)
	}
	if inputs.reference == nil || len(inputs.reference.Steps) != 0 {
		t.Errorf("expected a reference with zero steps, got %+v", inputs.reference)
	}
	if inputs.gaps == nil || len(inputs.gaps.Gaps) != 0 {
		t.Errorf("expected a gap list with zero gaps, got %+v", inputs.gaps)
	}
}
