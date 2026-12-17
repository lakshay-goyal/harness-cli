package intake_test

import (
	"strings"
	"testing"

	"harness_cli/internal/requests"
	"harness_cli/internal/types"
)

// T1: criteria drafting starts each task fresh and passes the saved quotes, with one check per quote.
func TestSlice27CriteriaTasksStartFreshAndPassSavedQuotes(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "typescript")
	harness.core.script(intakeTestTaskListQuotes, intakeReply(`{"quotes":[{"ask":"email a daily digest","quote":"email me a digest every day"}]}`))
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "At most 1 digest is sent per day", Check: "deterministic", Evidence: "email me a digest every day"},
	)))
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["accounts"] = []string{"Gmail"}
	harness.prompter.answers["schedule"] = []string{"daily 09:00"}
	harness.prompter.answers["outputs"] = []string{"me"}
	harness.prompter.answers["inputs"] = []string{"Gmail job alerts"}

	_, _ = harness.runIntake(requests.IntakeRequest{Goal: "Every day at 9am email me a digest of job alerts."})

	quotesCalls := harness.core.callsFor(intakeTestTaskListQuotes)
	draftCalls := harness.core.callsFor(intakeTestTaskDraft)
	if len(quotesCalls) != 1 || len(draftCalls) != 1 {
		t.Fatalf("expected one quotes call and one draft call, got %d and %d", len(quotesCalls), len(draftCalls))
	}
	for _, call := range []types.AgentRunRequest{quotesCalls[0], draftCalls[0]} {
		if call.ResumeSessionID != "" {
			t.Errorf("expected a fresh session for %q, got resume %q", call.RunID, call.ResumeSessionID)
		}
	}
	if !strings.Contains(quotesCalls[0].Prompt, "TASK: list_criteria_quotes:") || !strings.Contains(quotesCalls[0].Prompt, "list what the user asked for") {
		t.Errorf("expected the quotes task card, got %q", quotesCalls[0].Prompt[:min(len(quotesCalls[0].Prompt), 300)])
	}
	draftPrompt := draftCalls[0].Prompt
	if !strings.Contains(draftPrompt, "Write one check per quote") {
		t.Errorf("expected the one-check-per-quote rule in the draft prompt")
	}
	if !strings.Contains(draftPrompt, "email me a digest every day") || !strings.Contains(draftPrompt, `"quotes"`) {
		t.Errorf("expected the saved quotes passed into the draft task, got %q", draftPrompt)
	}
	if !strings.Contains(draftPrompt, "TASK: draft_criteria:") {
		t.Errorf("expected the draft criteria task card, got %q", draftPrompt[:min(len(draftPrompt), 300)])
	}
}
