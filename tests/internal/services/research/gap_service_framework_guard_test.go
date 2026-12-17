package research_test

import (
	"context"
	"errors"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/testutil"
)

// T5 (S01-006, S01-139): the gap steps are the research stage. A forced mismatch at its start stops the refresh and
// the decision before a researcher is paid or a question is asked.
func TestGapStepsStopWhenTheFrameworkGuardFailsAtTheStartOfResearch(t *testing.T) {
	guardMismatch := sharederrors.NewErrFrameworkMismatch("n8n", "python")
	t.Run("refresh while research is running", func(t *testing.T) {
		changeService := &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"research start": guardMismatch}}
		harness := newGapTestHarness(t, gapTestOptions{frameworkChangeService: changeService})
		harness.seedVerifiedClaims(t, "C1", "C2")

		_, err := harness.service.LoadOrAnalyzeGaps(context.Background(), true)

		if !errors.Is(err, guardMismatch) || len(harness.core.requests) != 0 {
			t.Errorf("err = %v, researcher calls = %d; want the guard's mismatch and none", err, len(harness.core.requests))
		}
	})
	t.Run("decide", func(t *testing.T) {
		changeService := &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"research start": guardMismatch}}
		harness := newGapTestHarness(t, gapTestOptions{frameworkChangeService: changeService})
		harness.seedSavedAnalysis(t, []researchmodels.Gap{})
		prompter := newScriptedGapPrompter(map[string]string{})

		err := harness.service.DecideGaps(prompter)

		if !errors.Is(err, guardMismatch) || len(prompter.asked) != 0 {
			t.Errorf("err = %v, questions = %d; want the guard's mismatch and none", err, len(prompter.asked))
		}
	})
}
