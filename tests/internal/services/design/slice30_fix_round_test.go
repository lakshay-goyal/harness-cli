package design_test

import (
	"strings"
	"testing"

	intakerepositories "harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
)

// Fix 1: an over-limit design prompt drops whole blocks, logs the drop, and stays under 15000 tokens.
func TestSlice30FixDesignPromptDropsBlockAndLogs(t *testing.T) {
	harness := newDesignTestHarness(t)
	huge := strings.Repeat("long requirement text ", 9000)
	intent := testutil.NewXPostingIntent()
	intent.Goal = huge
	intent.SuccessCriteria[0].Text = huge
	if err := intakerepositories.NewIntentRepository(harness.memoryStore).SaveIntent(intent); err != nil {
		t.Fatal(err)
	}
	if _, err := harness.newService().ProposeVariants(t.Context(), 1); err != nil {
		t.Fatalf("ProposeVariants: %v", err)
	}
	for _, request := range harness.coreAdapter.requests {
		if tokens := shared.EstimatePromptTokens(request.Prompt); tokens > shared.PromptTokenLimitDesign {
			t.Errorf("design prompt has %d tokens, over %d", tokens, shared.PromptTokenLimitDesign)
		}
	}
	if !strings.Contains(harness.logBuffer.String(), "dropped block") {
		t.Errorf("expected dropped block logged, got %s", harness.logBuffer.String())
	}
}
