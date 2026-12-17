package design_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/testutil"
)

// designGuardMismatch is the error the framework guard returns in these tests.
var designGuardMismatch = sharederrors.NewErrFrameworkMismatch("n8n", "python")

// T5 (S01-007, S01-139): a forced mismatch at the start of the design stage stops a pick; nothing is written and no
// gate is recorded.
func TestPickVariantStopsWhenTheFrameworkGuardFailsAtTheStartOfDesign(t *testing.T) {
	harness := newDesignTestHarness(t)
	designSaveThreeVariants(t, harness)
	harness.frameworkChangeService = &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"design start": designGuardMismatch}}

	err := harness.newService().PickVariant(designmodels.VariantLetterB)

	if !errors.Is(err, designGuardMismatch) {
		t.Errorf("err = %v, want the guard's mismatch", err)
	}
	designRequireNothingPicked(t, harness)
}

// T5, T6 (S01-007, S01-139): a forced mismatch at the end of the design stage stops it before the design phase is
// completed: the result is not "done".
func TestPickVariantDoesNotFinishWhenTheFrameworkGuardFailsAtTheEndOfDesign(t *testing.T) {
	harness := newDesignTestHarness(t)
	designSaveThreeVariants(t, harness)
	harness.frameworkChangeService = &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"design end": designGuardMismatch}}

	err := harness.newService().PickVariant(designmodels.VariantLetterB)

	if !errors.Is(err, designGuardMismatch) {
		t.Errorf("err = %v, want the guard's mismatch", err)
	}
	if len(harness.phaseService.completedPhases) != 0 {
		t.Errorf("completed phases = %v, want none", harness.phaseService.completedPhases)
	}
}

// T6: a pick that goes well is checked at the start and at the end of design, in that order.
func TestPickVariantChecksTheFrameworkAtTheStartAndTheEndOfDesign(t *testing.T) {
	harness := newDesignTestHarness(t)
	designSaveThreeVariants(t, harness)
	changeService := &testutil.FakeFrameworkChangeService{}
	harness.frameworkChangeService = changeService

	requireNoError(t, harness.newService().PickVariant(designmodels.VariantLetterB), "PickVariant")

	if want := []string{"design start", "design end"}; !reflect.DeepEqual(changeService.GuardCalls, want) {
		t.Errorf("guard calls = %v, want %v", changeService.GuardCalls, want)
	}
}

// withoutAIStep rewrites the saved spec of a variant so that no step uses a model, and saves the variant files again.
func withoutAIStep(t *testing.T, harness *designTestHarness, letter string) {
	t.Helper()
	specPath := "variants/" + letter + "/spec.yaml"
	repository := designrepositories.NewSpecRepository(harness.memoryStore)
	spec, err := repository.FindSpec(specPath)
	requireNoError(t, err, "loading the variant spec")
	for index := range spec.Nodes {
		if spec.Nodes[index].Kind == designmodels.NodeKindLLM || spec.Nodes[index].Kind == designmodels.NodeKindAgent {
			spec.Nodes[index].Kind = designmodels.NodeKindTransform
			spec.Nodes[index].Model = ""
			spec.Nodes[index].Prompt = ""
		}
	}
	requireNoError(t, repository.SaveSpec(specPath, spec), "saving the variant spec")
	harness.saveVariantFilesForSpec(t, letter, 0.88, 0)
}

// S01-073, S01-020, S01 "Was the framework really used": a design with no AI step cannot use CrewAI or the Agent SDK,
// since they would do nothing. The pick is refused during design, with the offer of plain Python or TypeScript, and
// nothing is picked. The user hears it in design, not at the end.
func TestADesignWithoutAnAIStepIsRefusedForCrewAIAndTheAgentSDK(t *testing.T) {
	for _, framework := range []string{"crewai", "agent-sdk"} {
		t.Run(framework, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			saveIntentForFramework(t, harness, framework)
			designSaveThreeVariants(t, harness)
			withoutAIStep(t, harness, designmodels.VariantLetterB)

			err := harness.newService().PickVariant(designmodels.VariantLetterB)

			if err == nil {
				t.Fatal("the pick went through although no step uses a model")
			}
			for _, part := range []string{framework, "AI step", "python", "typescript"} {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("error %q does not name %q", err.Error(), part)
				}
			}
			designRequireNothingPicked(t, harness)
		})
	}
}

// The same design is fine for the frameworks that do not need an AI step: Python, TypeScript, LangGraph and n8n.
func TestADesignWithoutAnAIStepIsFineForTheOtherFrameworks(t *testing.T) {
	for _, framework := range []string{"python", "typescript", "langgraph", "n8n"} {
		t.Run(framework, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			saveIntentForFramework(t, harness, framework)
			designSaveThreeVariants(t, harness)
			withoutAIStep(t, harness, designmodels.VariantLetterB)

			requireNoError(t, harness.newService().PickVariant(designmodels.VariantLetterB), "PickVariant")
		})
	}
}

// D91, D102: a pick of a design phase that is already running is a continuation, so it saves no second start check.
func TestPickVariantOnARunningDesignSavesNoSecondStartCheck(t *testing.T) {
	harness := newDesignTestHarness(t)
	designSaveThreeVariants(t, harness)
	harness.phaseService.designRunning = true
	changeService := &testutil.FakeFrameworkChangeService{}
	harness.frameworkChangeService = changeService

	requireNoError(t, harness.newService().PickVariant(designmodels.VariantLetterB), "PickVariant")

	if want := []string{"design end"}; !reflect.DeepEqual(changeService.GuardCalls, want) {
		t.Errorf("guard calls = %v, want %v", changeService.GuardCalls, want)
	}
	if want := []string{"design"}; !reflect.DeepEqual(changeService.ContinueCalls, want) {
		t.Errorf("continue calls = %v, want %v", changeService.ContinueCalls, want)
	}
}
