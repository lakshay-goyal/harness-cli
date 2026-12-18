package intake_test

import (
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/assets"
	"harness_cli/internal/requests"
)

// Fix 8: criteria answer allows unknown with reason and prompt lists closed check names.
func TestSlice27FixCriteriaUnknownEscapeAndClosedChecks(t *testing.T) {
	if !strings.Contains(string(assets.CriterionRewriteSchemaJSON), `"unknown"`) {
		t.Errorf("expected unknown escape in criterion_rewrite schema")
	}
	harness := newFixedFrameworkHarness(t, "typescript")
	harness.core.script(intakeTestTaskListQuotes, intakeReply(`{"quotes":[]}`))
	harness.core.script(intakeTestTaskDraft, intakeReply(`{"criteria":[],"unknown":"the request has no checkable ask"}`))
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["accounts"] = []string{"Gmail"}
	harness.prompter.answers["schedule"] = []string{"daily 09:00"}
	harness.prompter.answers["outputs"] = []string{"me"}
	harness.prompter.answers["inputs"] = []string{"Gmail job alerts"}
	if _, err := harness.runIntake(requests.IntakeRequest{Goal: "Every day at 9am email me a digest of job alerts."}); err != nil && !strings.Contains(err.Error(), "draft") {
		t.Fatalf("expected legal unknown criteria accepted without breaking intake, got %v", err)
	}
	draftCalls := harness.core.callsFor(intakeTestTaskDraft)
	if len(draftCalls) != 1 || !strings.Contains(draftCalls[0].Prompt, "deterministic, judge, simulated-clock") {
		t.Errorf("expected the closed check names in the criteria prompt, got %+v", draftCalls)
	}
}

// M3/M4: unknown-only criteria answer is legal; invented quotes are dropped; close values are listed.
func TestSlice27FixUnknownOnlyCriteriaAndQuoteSourceValidation(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "typescript")
	harness.core.script(intakeTestTaskListQuotes, intakeReply(`{"quotes":[{"ask":"weekly marketing report","quote":"send a weekly marketing report"}]}`))
	harness.core.script(intakeTestTaskDraft, intakeReply(`{"unknown":"no checkable ask stated"}`))
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["accounts"] = []string{"Gmail"}
	harness.prompter.answers["schedule"] = []string{"daily 09:00"}
	harness.prompter.answers["outputs"] = []string{"me"}
	harness.prompter.answers["inputs"] = []string{"Gmail job alerts"}
	_, _ = harness.runIntake(requests.IntakeRequest{Goal: "Every day at 9am email me a digest of job alerts."})
	draftCalls := harness.core.callsFor(intakeTestTaskDraft)
	if len(draftCalls) != 1 {
		t.Fatalf("expected draft criteria call, got %d", len(draftCalls))
	}
	if strings.Contains(draftCalls[0].Prompt, "weekly marketing report") {
		t.Errorf("invented quote must be dropped before the draft call, got %q", draftCalls[0].Prompt)
	}
	if !strings.Contains(draftCalls[0].Prompt, `"unknown": "reason"`) || !strings.Contains(draftCalls[0].Prompt, "deterministic, judge, simulated-clock") {
		t.Errorf("expected closed check names and unknown escape in draft prompt")
	}
	// Conditions: proposal prompt lists closed slot names.
	proposeCalls := harness.core.callsFor(intakeTestTaskPropose)
	if len(proposeCalls) > 0 && !strings.Contains(proposeCalls[0].Prompt, "Use only these slot names:") {
		t.Errorf("expected closed slot names in propose prompt, got %q", proposeCalls[0].Prompt[:min(len(proposeCalls[0].Prompt), 300)])
	}
}

// Final minor: unknown-only quotes/criteria match anyOf schemas; invented ask is rejected; rewrite stops on unknown.
func TestSlice27FinalIntakeUnknownOnlySchemasAskValidationAndRewriteStop(t *testing.T) {
	for _, rawSchema := range [][]byte{assets.CriterionQuotesSchemaJSON, assets.CriterionRewriteSchemaJSON} {
		var schema map[string]any
		if err := json.Unmarshal(rawSchema, &schema); err != nil {
			t.Fatalf("schema JSON: %v", err)
		}
		anyOf, ok := schema["anyOf"].([]any)
		if !ok || len(anyOf) != 2 {
			t.Fatalf("expected anyOf unknown-only schema, got %v", schema["anyOf"])
		}
	}
	harness := newFixedFrameworkHarness(t, "typescript")
	harness.core.script(intakeTestTaskListQuotes, intakeReply(`{"quotes":[{"ask":"weekly marketing report","quote":"email me a digest every day"}]}`))
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "At most 1 digest is sent per day", Check: "deterministic", Evidence: "email me a digest every day"},
	)))
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["accounts"] = []string{"Gmail"}
	harness.prompter.answers["schedule"] = []string{"daily 09:00"}
	harness.prompter.answers["outputs"] = []string{"me"}
	harness.prompter.answers["inputs"] = []string{"Gmail job alerts"}
	_, _ = harness.runIntake(requests.IntakeRequest{Goal: "Every day at 9am email me a digest of job alerts from Gmail."})
	quotesCalls := harness.core.callsFor(intakeTestTaskListQuotes)
	if len(quotesCalls) != 1 || strings.Contains(quotesCalls[0].Prompt, "source names") {
		t.Errorf("prompt must not ask for a source field, got %+v", quotesCalls)
	}
	draftCalls := harness.core.callsFor(intakeTestTaskDraft)
	if len(draftCalls) != 1 || strings.Contains(draftCalls[0].Prompt, "weekly marketing report") {
		t.Errorf("invented ask must be dropped, got %+v", draftCalls)
	}

	// Unknown-only quotes answer is legal and yields no quotes.
	harness2 := newFixedFrameworkHarness(t, "typescript")
	harness2.core.script(intakeTestTaskListQuotes, intakeReply(`{"unknown":"the request has no quotes"}`))
	harness2.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "At most 1 digest is sent per day", Check: "deterministic", Evidence: "email me a digest every day"},
	)))
	harness2.prompter.answers["autonomy"] = []string{"L1"}
	harness2.prompter.answers["accounts"] = []string{"Gmail"}
	harness2.prompter.answers["schedule"] = []string{"daily 09:00"}
	harness2.prompter.answers["outputs"] = []string{"me"}
	harness2.prompter.answers["inputs"] = []string{"Gmail job alerts"}
	_, _ = harness2.runIntake(requests.IntakeRequest{Goal: "Every day at 9am email me a digest of job alerts from Gmail."})
	if len(harness2.core.callsFor(intakeTestTaskDraft)) != 1 {
		t.Errorf("expected unknown-only quotes to continue to draft")
	}
}

// Final minor 5: an unknown-only rewrite answer logs and stops the rewrite round cleanly.
func TestSlice27FinalRewriteUnknownStopsCleanly(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "typescript")
	harness.core.script(intakeTestTaskListQuotes, intakeReply(`{"quotes":[{"ask":"email a daily digest","quote":"email me a digest every day"}]}`))
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "the posts are engaging", Check: "deterministic", Evidence: "email me a digest every day"},
	)))
	harness.core.script(intakeTestTaskRewrite, intakeReply(`{"unknown":"cannot rewrite this check"}`))
	harness.prompter.answers["autonomy"] = []string{"L1"}
	harness.prompter.answers["accounts"] = []string{"Gmail"}
	harness.prompter.answers["schedule"] = []string{"daily 09:00"}
	harness.prompter.answers["outputs"] = []string{"me"}
	harness.prompter.answers["inputs"] = []string{"Gmail job alerts"}
	harness.prompter.answers["forge_criteria"] = []string{"accept all"}
	_, _ = harness.runIntake(requests.IntakeRequest{Goal: "Every day at 9am email me a digest of job alerts from Gmail."})
	if calls := harness.core.callsFor(intakeTestTaskRewrite); len(calls) > 1 {
		t.Errorf("expected rewrite loop to stop after unknown answer, got %d calls", len(calls))
	}
}
