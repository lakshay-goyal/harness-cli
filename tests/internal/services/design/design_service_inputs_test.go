package design_test

import (
	"testing"

	design "harness_cli/internal/services/design"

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
	harness.memoryStore = &designPathStore{MemoryFileStore: storage.NewMemoryFileStore()}
	harness.fileStore.MemoryFileStore = harness.memoryStore.MemoryFileStore
	requireNoError(t, intakerepositories.NewIntentRepository(harness.memoryStore).SaveIntent(testutil.NewXPostingIntent()), "saving the intent")
	researchRepository := researchrepositories.NewResearchRepository(harness.memoryStore)
	requireNoError(t, researchRepository.SaveReference(&researchmodels.ReferenceWorkflow{Steps: []researchmodels.ReferenceStep{}}), "saving the empty reference")
	requireNoError(t, researchRepository.SaveGaps(&researchmodels.GapList{Gaps: []researchmodels.Gap{}}), "saving the empty gaps")
	service, isDesignService := harness.newService().(*design.DesignServiceImpl)
	if !isDesignService {
		t.Fatal("expected NewDesignService to build a *DesignServiceImpl")
	}

	inputs, err := service.LoadDesignInputs()

	requireNoError(t, err, "loading empty design inputs")
	if inputs.Intent == nil {
		t.Error("expected the intent loaded")
	}
	if inputs.Claims == nil || len(inputs.Claims) != 0 {
		t.Errorf("expected an empty claim list, got %#v", inputs.Claims)
	}
	if inputs.Reference == nil || len(inputs.Reference.Steps) != 0 {
		t.Errorf("expected a reference with zero steps, got %+v", inputs.Reference)
	}
	if inputs.Gaps == nil || len(inputs.Gaps.Gaps) != 0 {
		t.Errorf("expected a gap list with zero gaps, got %+v", inputs.Gaps)
	}
}
