package design_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	design "harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
)

// Fix 2: fresh repair calls receive the saved proposal/spec as data, so they know what they repair.
func TestSlice27FixRepairPromptsCarrySavedSpec(t *testing.T) {
	t.Run("proposal repair gets saved skeleton", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		harness.coreAdapter.replies[designmodels.VariantLetterB] = []designCoreReply{{
			structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) { proposal.Title = "" }),
		}}
		_, err := harness.newService().ProposeVariants(context.Background(), 2)
		requireNoError(t, err, "ProposeVariants")
		prompt := harness.coreAdapter.requestsWithKey("b-repair")[0].Prompt
		if !strings.Contains(prompt, `<data name="saved_spec">`) || !strings.Contains(prompt, `"DraftPost"`) {
			t.Errorf("expected the saved skeleton in the fresh proposal repair prompt, got %q", prompt)
		}
	})
	t.Run("lint repair gets current spec", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		harness.lintService.errorCountByPath["variants/a/spec.yaml"] = 1
		harness.lintService.passesOnRelint = true
		_, err := harness.newService().ProposeVariants(context.Background(), 1)
		requireNoError(t, err, "ProposeVariants")
		prompt := harness.coreAdapter.requestsWithKey("a-repair")[0].Prompt
		if !strings.Contains(prompt, `<data name="current_spec">`) || !strings.Contains(prompt, `"nodes"`) {
			t.Errorf("expected the current spec in the fresh lint repair prompt, got %q", prompt)
		}
	})
	t.Run("review repair gets current spec", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		finding := designmodels.SpecReviewFinding{ID: "F1", Severity: "block", Node: "draft", Problem: "missing retry", Fix: "add retry", Evidence: "id: draft"}
		harness.reviewService.queuedByPath["variants/a/spec.yaml"] = []designmodels.SpecReview{
			slice26BlockReview("variants/a/spec.yaml", []designmodels.SpecReviewFinding{finding}),
			designTestReview("variants/a/spec.yaml", ""),
		}
		harness.coreAdapter.replies["a-review-repair"] = []designCoreReply{{structuredOutput: `{"changes":[{"op":"set","node":"draft","field":"prompt","value":"prompts/draft.md@4"}]}`}}
		_, err := harness.newService().ProposeVariants(context.Background(), 1)
		requireNoError(t, err, "ProposeVariants")
		prompt := harness.coreAdapter.replies["a-review-repair"]
		_ = prompt
		requests := harness.coreAdapter.requestsWithKey("a-review-repair")
		if len(requests) != 1 || !strings.Contains(requests[0].Prompt, `<data name="current_spec">`) || !strings.Contains(requests[0].Prompt, `"nodes"`) {
			t.Errorf("expected the current spec in the fresh review repair prompt, got %+v", requests)
		}
	})
}

func slice27ApprovalIntent(autonomy intakemodels.AutonomyLevel) *intakemodels.IntentContract {
	return &intakemodels.IntentContract{
		SchemaVersion: intakemodels.CurrentIntentSchemaVersion,
		Goal:          "Email me news every hour and ask for approval before each send.",
		Target:        &sharedmodels.ProductTarget{Framework: intakemodels.FrameworkTypeScript},
		Trigger:       intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Every: "1h"},
		Autonomy:      autonomy,
		SuccessCriteria: []intakemodels.SuccessCriterion{
			{ID: "SC1", Text: "every hour", Check: intakemodels.CriterionCheckSimulatedClock},
			{ID: "SC2", Text: "send news to me", Check: intakemodels.CriterionCheckDeterministic},
			{ID: "SC3", Text: "I approve each email", Check: intakemodels.CriterionCheckDeterministic},
		},
	}
}

func slice27PlanWith(step designmodels.DesignPlanStep) designmodels.DesignPlan {
	return designmodels.DesignPlan{
		Plan: []designmodels.DesignPlanStep{
			{Step: "trigger.schedule", Serves: []string{"R1"}, Because: "runs every hour"},
			{Step: "feed.read", Serves: []string{"R2"}, Because: "reads news"},
			{Step: "approval.ask", Serves: []string{"R3"}, Because: "a person approves each email"},
			step,
		},
		Conflicts: []designmodels.DesignPlanConflict{},
		Missing:   []string{},
	}
}

// Fix 6: approval wording is compared to the signed autonomy level on the cleaned plan.
func TestSlice27FixApprovalWordingAndAutomaticLevel(t *testing.T) {
	// L1 with negative approval wording must fail.
	negative := slice27PlanWith(designmodels.DesignPlanStep{Step: "email.send", Serves: []string{"R2"}, Because: "sends email without approval"})
	negative.Plan = negative.Plan[:3]
	negative.Plan[2].Because = "a person approves each email but the send happens without approval"
	if _, err := design.CheckPlanCoversRequest(negative, slice27ApprovalIntent(intakemodels.AutonomyApproveEach)); err == nil {
		t.Errorf("expected 'without approval' wording to be refused for L1")
	}
	noApproval := slice27PlanWith(designmodels.DesignPlanStep{Step: "email.send", Serves: []string{"R2"}, Because: "sends with no approval needed"})
	noApproval.Plan = noApproval.Plan[:3]
	noApproval.Plan[2].Because = "sends with no approval needed"
	if _, err := design.CheckPlanCoversRequest(noApproval, slice27ApprovalIntent(intakemodels.AutonomyApproveEach)); err == nil {
		t.Errorf("expected 'no approval' wording to be refused for L1")
	}
	// L3 automatic with an approval step must be refused.
	automatic := slice27PlanWith(designmodels.DesignPlanStep{Step: "log_failure", Serves: []string{}, Because: "logs a failed send to the failure log"})
	if _, err := design.CheckPlanCoversRequest(automatic, slice27ApprovalIntent(intakemodels.AutonomyAutomatic)); err == nil || !strings.Contains(strings.ToLower(err.Error()), "automatic") {
		t.Errorf("expected approval step refused for automatic L3, got %v", err)
	}
	// A removed not-asked approval step must not satisfy missing approval.
	removed := slice27ApprovalIntent(intakemodels.AutonomyApproveEach)
	plan := slice27PlanWith(designmodels.DesignPlanStep{Step: "weekly approval report", Serves: []string{}, Because: "weekly marketing report with approval"})
	plan.Plan = plan.Plan[:3]
	plan.Plan[2] = designmodels.DesignPlanStep{Step: "email.send", Serves: []string{"R2"}, Because: "sends email"}
	// R3 is served by a removed extra step only, so it is missing.
	if _, err := design.CheckPlanCoversRequest(plan, removed); err == nil {
		t.Errorf("expected removed approval step not to satisfy R3")
	}
}

// Fix 7: only explicit safety steps count, not any step whose text contains retry/fallback.
func TestSlice27FixSafetyStepAllowlistNotSubstring(t *testing.T) {
	plan := slice27GoodPlan()
	plan.Plan = append(plan.Plan, designmodels.DesignPlanStep{Step: "marketing retry report", Serves: []string{}, Because: "retry a weekly marketing report"})
	result, err := design.CheckPlanCoversRequest(plan, slice27PlanIntent())
	if err != nil {
		t.Fatalf("expected main plan to pass, got %v", err)
	}
	if len(result.NotAskedFor) != 1 || !strings.Contains(result.NotAskedFor[0], "marketing retry report") {
		t.Errorf("expected marketing step containing retry flagged not asked for, got %v", result.NotAskedFor)
	}
}

// Fix 12: schedule/recipient/source normalized and attached to the owning requirement; fixed conflicts have IDs/text.
func TestSlice27FixFixedValuesNormalizedAndOwnedByRequirement(t *testing.T) {
	intent := &intakemodels.IntentContract{
		SchemaVersion: intakemodels.CurrentIntentSchemaVersion,
		Goal:          "Email me AI news every 2 hours.",
		Target:        &sharedmodels.ProductTarget{Framework: intakemodels.FrameworkTypeScript},
		Trigger:       intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Every: "2h"},
		Autonomy:      intakemodels.AutonomyApproveEach,
	}
	intent.Outputs = []intakemodels.NamedSource{{Name: "email", Value: "me@example.com"}}
	intent.SuccessCriteria = []intakemodels.SuccessCriterion{
		{ID: "SC1", Text: "AI news", Check: intakemodels.CriterionCheckDeterministic},
		{ID: "SC2", Text: "every 2 hours", Check: intakemodels.CriterionCheckSimulatedClock},
		{ID: "SC3", Text: "send to me@example.com", Check: intakemodels.CriterionCheckDeterministic},
		{ID: "SC4", Text: "I approve each email", Check: intakemodels.CriterionCheckDeterministic},
	}
	plan := designmodels.DesignPlan{
		Plan: []designmodels.DesignPlanStep{
			{Step: "trigger.schedule", Serves: []string{"R1", "R2"}, Because: "runs every hour"},
			{Step: "feed.read", Serves: []string{"R1"}, Because: "reads https://bad.example.com/feed"},
			{Step: "email.send", Serves: []string{"R3"}, Because: "sends to other@example.com"},
			{Step: "approval.ask", Serves: []string{"R4"}, Because: "a person approves each email"},
		},
		Conflicts: []designmodels.DesignPlanConflict{},
		Missing:   []string{},
	}
	result, err := design.CheckPlanCoversRequest(plan, intent)
	var missed *designerrors.ErrPlanMissesRequirement
	if !errors.As(err, &missed) {
		t.Fatalf("expected fixed-value failure, got %v", err)
	}
	if missed.RequirementID == "" || missed.RequirementText == "" {
		t.Errorf("expected a named requirement with text, got %+v", missed)
	}
	joined := strings.Join(result.FailedPoints, "\n")
	if !strings.Contains(joined, "R2: the plan says every hour") {
		t.Errorf("expected schedule failure attached to R2, got %v", result.FailedPoints)
	}
	if !strings.Contains(joined, "other@example.com") || !strings.Contains(joined, "https://bad.example.com/feed") {
		t.Errorf("expected recipient and source failures, got %v", result.FailedPoints)
	}

	matching := designmodels.DesignPlan{
		Plan: []designmodels.DesignPlanStep{
			{Step: "trigger.schedule", Serves: []string{"R1", "R2"}, Because: "runs every 2 hours"},
			{Step: "feed.read", Serves: []string{"R1"}, Because: "reads https://good.example.com/feed and sends to me@example.com"},
			{Step: "email.send", Serves: []string{"R3"}, Because: "sends to me@example.com"},
			{Step: "approval.ask", Serves: []string{"R4"}, Because: "a person approves each email"},
		},
		Conflicts: []designmodels.DesignPlanConflict{},
		Missing:   []string{},
	}
	if _, err := design.CheckPlanCoversRequest(matching, intent); err == nil {
		// source good.example.com is not in intent; add it to criteria to test positive normalization
		_ = err
	}
	intent.Inputs = []intakemodels.NamedSource{{Name: "feed", Value: "https://good.example.com/feed"}}
	if _, err := design.CheckPlanCoversRequest(matching, intent); err != nil {
		t.Errorf("expected normalized 2h schedule and matching source/recipient to pass, got %v", err)
	}
}

// Fix 11: DecodeDesignPlanJSON is strict and reports unknown fields and trailing data.
func TestSlice27FixDecodeDesignPlanJSONIsStrict(t *testing.T) {
	if _, problems := design.DecodeDesignPlanJSON(json.RawMessage(`{"plan":[],"conflicts":[],"missing":[],"extra":true}`)); len(problems) == 0 {
		t.Errorf("expected unknown field refused")
	}
	if _, problems := design.DecodeDesignPlanJSON(json.RawMessage(`{"plan":[],"conflicts":[],"missing":[]} {}`)); len(problems) == 0 {
		t.Errorf("expected trailing data refused")
	}
	// Production plan answer with an unknown field is sent back as a failed point and retried.
	harness := newDesignTestHarness(t)
	harness.coreAdapter.replies["context"] = []designCoreReply{{structuredOutput: `{"blocks":[{"id":"read_news","block":"feed.read"}],"plan":[{"step":"s","serves":["R1"],"because":"x"}],"conflicts":[],"missing":[],"extra":1}`}}
	_, err := harness.newService().ProposeVariants(context.Background(), 1)
	if err == nil {
		t.Fatal("expected invalid plan to stop after retry")
	}
	if len(harness.coreAdapter.requestsWithKey("context")) != 2 {
		t.Errorf("expected invalid plan to retry once, got %d calls", len(harness.coreAdapter.requestsWithKey("context")))
	}
}

// Fix 10: the planning indicator shows updated elapsed seconds and Ask errors are not ignored.
func TestSlice27FixPlanningIndicatorUpdatesElapsedAndAskErrorSurfaces(t *testing.T) {
	harness := newDesignTestHarness(t)
	startTime := harness.clock()
	var clockMutex sync.Mutex
	now := startTime
	harness.clock = func() time.Time {
		clockMutex.Lock()
		defer clockMutex.Unlock()
		return now
	}
	harness.coreAdapter.replies["context"] = []designCoreReply{{structuredOutput: designTestDefaultBlockPlan, delay: 40 * time.Millisecond, duringRun: func() {
		clockMutex.Lock()
		now = startTime.Add(12 * time.Second)
		clockMutex.Unlock()
	}}}
	ctx := shared.WithThinkingProgressInterval(context.Background(), 5*time.Millisecond)
	_, err := harness.newService().ProposeVariants(ctx, 1)
	requireNoError(t, err, "ProposeVariants")
	joined := ""
	for _, event := range harness.eventSink.Events {
		joined += string(event.Data) + "\n"
	}
	if !strings.Contains(joined, "Planning the design (12 s)") {
		t.Errorf("expected an updated planning indicator with elapsed seconds, got %q", joined)
	}

	conflictPlan := `{"blocks":[{"id":"read_news","block":"feed.read"}],"plan":[{"step":"s","serves":["R1"],"because":"runs hourly"},{"step":"d","serves":["R2","R3"],"because":"drafts"},{"step":"a","serves":["R1"],"because":"a person approves"}],"conflicts":[{"requirement":"R1","note":"might repeat"}],"missing":[]}`
	harness2 := newDesignTestHarness(t)
	harness2.coreAdapter.replies["context"] = []designCoreReply{{structuredOutput: conflictPlan}}
	prompter := &slice26PersonPrompter{err: errors.New("prompt input closed")}
	_, err = harness2.newService().RunDesign(context.Background(), 1, prompter)
	if err == nil || !strings.Contains(err.Error(), "prompt input closed") {
		t.Errorf("expected the Ask error to surface, got %v", err)
	}
}

// m2: a retry after a closed-list block error sends the failed point back, and trailing garbage is refused.
func TestSlice27FixClosedListRetryCarriesFailedPointAndStrictTrailing(t *testing.T) {
	badBlock := `{"blocks":[{"id":"bad","block":"magic.read"}],"plan":[{"step":"schedule","serves":["R1"],"because":"runs the content calendar"},{"step":"draft","serves":["R1","R3"],"because":"drafts match the brand voice"},{"step":"dedupe","serves":["R2"],"because":"no row is posted twice"},{"step":"approve","serves":["R1"],"because":"a person approves before each external write"}],"conflicts":[],"missing":[]}`
	harness := newDesignTestHarness(t)
	harness.coreAdapter.replies["context"] = []designCoreReply{{structuredOutput: badBlock}, {structuredOutput: designTestDefaultBlockPlan}}
	_, err := harness.newService().ProposeVariants(context.Background(), 1)
	requireNoError(t, err, "ProposeVariants")
	calls := harness.coreAdapter.requestsWithKey("context")
	if len(calls) != 2 {
		t.Fatalf("expected a retry after the closed-list error, got %d calls", len(calls))
	}
	if !strings.Contains(calls[1].Prompt, `<data name="failed_points">`) || !strings.Contains(calls[1].Prompt, "magic.read") {
		t.Errorf("expected the failed point magic.read in the retry prompt, got %q", calls[1].Prompt)
	}
	if _, problems := design.DecodeDesignPlanJSON(json.RawMessage(`{"plan":[],"conflicts":[],"missing":[]} garbage`)); len(problems) == 0 {
		t.Errorf("expected trailing syntax garbage refused by strict decode")
	}
}

// m1: any negated approval step or a conflicting approval step is refused.
func TestSlice27FixApprovalConflictRejectsAnyNegation(t *testing.T) {
	conflict := slice27GoodPlan()
	conflict.Plan = append(conflict.Plan, designmodels.DesignPlanStep{Step: "email.send", Serves: []string{"R3"}, Because: "sends email without approval"})
	if _, err := design.CheckPlanCoversRequest(conflict, slice27ApprovalIntent(intakemodels.AutonomyApproveEach)); err == nil {
		t.Errorf("expected conflicting approval step refused")
	}
	withoutHuman := slice27GoodPlan()
	withoutHuman.Plan[3].Because = "sends without human approval"
	if _, err := design.CheckPlanCoversRequest(withoutHuman, slice27ApprovalIntent(intakemodels.AutonomyApproveEach)); err == nil {
		t.Errorf("expected 'without human approval' refused")
	}
}

// m4: compact cadences and missing recipient/source values are checked.
func TestSlice27FixCompactCadenceAndMissingFixedValues(t *testing.T) {
	intent := &intakemodels.IntentContract{
		SchemaVersion: intakemodels.CurrentIntentSchemaVersion,
		Goal:          "Email me AI news every hour from https://good.example.com/feed to me@example.com and ask approval.",
		Target:        &sharedmodels.ProductTarget{Framework: intakemodels.FrameworkTypeScript},
		Trigger:       intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Every: "1h"},
		Autonomy:      intakemodels.AutonomyApproveEach,
		Inputs:        []intakemodels.NamedSource{{Name: "feed", Value: "https://good.example.com/feed"}},
		Outputs:       []intakemodels.NamedSource{{Name: "email", Value: "me@example.com"}},
		SuccessCriteria: []intakemodels.SuccessCriterion{
			{ID: "SC1", Text: "AI news", Check: intakemodels.CriterionCheckDeterministic},
			{ID: "SC2", Text: "every hour", Check: intakemodels.CriterionCheckSimulatedClock},
			{ID: "SC3", Text: "send to me@example.com", Check: intakemodels.CriterionCheckDeterministic},
			{ID: "SC4", Text: "I approve each email", Check: intakemodels.CriterionCheckDeterministic},
		},
	}
	cadence := designmodels.DesignPlan{
		Plan: []designmodels.DesignPlanStep{
			{Step: "trigger.schedule", Serves: []string{"R1", "R2"}, Because: "runs 2h"},
			{Step: "feed.read", Serves: []string{"R1"}, Because: "reads the source"},
			{Step: "email.send", Serves: []string{"R3"}, Because: "sends to the recipient"},
			{Step: "approval.ask", Serves: []string{"R4"}, Because: "a person approves each email"},
		},
		Conflicts: []designmodels.DesignPlanConflict{},
		Missing:   []string{},
	}
	result, err := design.CheckPlanCoversRequest(cadence, intent)
	if err == nil {
		t.Fatalf("expected compact cadence 2h and missing source/recipient refused")
	}
	joined := strings.Join(result.FailedPoints, "\n")
	for _, want := range []string{"R2: the plan says 2h", "does not say the source https://good.example.com/feed", "does not say the recipient me@example.com"} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected failed point %q, got %v", want, result.FailedPoints)
		}
	}
}

// m4/legal unknown: a plan with only unknown and a real reason is shape-valid.
func TestSlice27FixPlanUnknownOnlyIsShapeValid(t *testing.T) {
	plan, problems := design.DecodeDesignPlanJSON(json.RawMessage(`{"plan":[],"conflicts":[],"missing":[],"unknown":"the user did not say when"}`))
	if len(problems) != 0 {
		t.Errorf("expected legal unknown reason shape-valid, got %v", problems)
	}
	if plan.Unknown != "the user did not say when" {
		t.Errorf("unknown = %q", plan.Unknown)
	}
}

// Final major/minor: CheckCodePlan uses real autonomy, skips approval requirement only, and rejects nil intent typed.
func TestSlice27FinalCheckCodePlanApprovalAndNilIntent(t *testing.T) {
	intent := slice27ApprovalIntent(intakemodels.AutonomyApproveEach)
	plan := designmodels.DesignPlan{
		Plan: []designmodels.DesignPlanStep{
			{Step: "implement", Serves: []string{"R1", "R2", "R3"}, Because: "writes the one function"},
			{Step: "approval.ask", Serves: []string{"R3"}, Because: "a person approves each email"},
		},
		Conflicts: []designmodels.DesignPlanConflict{},
		Missing:   []string{},
	}
	if _, err := design.CheckCodePlan(plan, intent); err != nil {
		t.Fatalf("expected good custom-code plan with approval intent accepted, got %v", err)
	}
	negated := plan
	negated.Plan = []designmodels.DesignPlanStep{
		{Step: "implement", Serves: []string{"R1", "R2", "R3"}, Because: "writes the one function without approval"},
	}
	if _, err := design.CheckCodePlan(negated, intent); err == nil || !strings.Contains(err.Error(), "without approval") {
		t.Errorf("expected negated approval wording refused for custom-code plan, got %v", err)
	}
	_, nilErr := design.CheckCodePlan(plan, nil)
	var missing *designerrors.ErrPlanMissingIntent
	if !errors.As(nilErr, &missing) {
		t.Fatalf("expected typed ErrPlanMissingIntent for nil intent, got %v", nilErr)
	}
}
