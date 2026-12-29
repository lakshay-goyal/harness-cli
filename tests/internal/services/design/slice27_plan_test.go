package design_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	design "harness_cli/internal/services/design"
)

// slice27PlanIntent is the four-requirement hourly request of the S09 step 6 example.
func slice27PlanIntent() *intakemodels.IntentContract {
	return &intakemodels.IntentContract{
		SchemaVersion: intakemodels.CurrentIntentSchemaVersion,
		Goal:          "Every hour, email me a summary of new AI news, but let me approve each email first.",
		Target:        &sharedmodels.ProductTarget{Framework: intakemodels.FrameworkTypeScript},
		Trigger:       intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Every: "1h"},
		Autonomy:      intakemodels.AutonomyApproveEach,
		SuccessCriteria: []intakemodels.SuccessCriterion{
			{ID: "SC1", Text: "every hour", Check: intakemodels.CriterionCheckSimulatedClock},
			{ID: "SC2", Text: "news about AI and AI agents", Check: intakemodels.CriterionCheckDeterministic},
			{ID: "SC3", Text: "send to me", Check: intakemodels.CriterionCheckDeterministic},
			{ID: "SC4", Text: "I approve each email", Check: intakemodels.CriterionCheckDeterministic},
		},
	}
}

func slice27GoodPlan() designmodels.DesignPlan {
	return designmodels.DesignPlan{
		Plan: []designmodels.DesignPlanStep{
			{Step: "trigger.schedule", Serves: []string{"R1"}, Because: "runs every hour"},
			{Step: "feed.read", Serves: []string{"R2"}, Because: "reads AI news about agents"},
			{Step: "email.send", Serves: []string{"R3"}, Because: "emails the summary to me"},
			{Step: "approval.ask", Serves: []string{"R4"}, Because: "a person approves each email"},
			{Step: "failure_log", Serves: []string{}, Because: "writes a failed send to the failure log"},
		},
		Conflicts: []designmodels.DesignPlanConflict{},
		Missing:   []string{},
	}
}

// T2: plan JSON validation requires every field and because of at most 15 words.
func TestSlice27PlanJSONValidationLimitsBecauseTo15WordsAndRequiresFields(t *testing.T) {
	plan := slice27GoodPlan()
	plan.Plan[0].Because = "one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen"
	plan.Plan[1].Step = ""
	plan.Plan[2].Serves = nil
	plan.Plan[3].Because = ""
	problems := design.ValidateDesignPlan(plan)
	joined := strings.Join(problems, "\n")
	for _, want := range []string{"because has 16 words; the limit is 15", "plan[1].step is required", "plan[2].serves is required", "plan[3].because is required"} {
		if !strings.Contains(joined, want) {
			t.Errorf("expected problem %q, got:\n%s", want, joined)
		}
	}
	missing := designmodels.DesignPlan{Plan: slice27GoodPlan().Plan, Conflicts: nil, Missing: nil}
	if joined := strings.Join(design.ValidateDesignPlan(missing), "\n"); !strings.Contains(joined, "conflicts is required") || !strings.Contains(joined, "missing is required") {
		t.Errorf("expected conflicts and missing required, got %s", joined)
	}
	_, err := design.CheckPlanCoversRequest(plan, slice27PlanIntent())
	var invalid *designerrors.ErrPlanInvalid
	if !errors.As(err, &invalid) {
		t.Errorf("expected ErrPlanInvalid for a broken plan shape, got %v", err)
	}
}

// T2: a plan that covers all four requirements passes and shows the coverage line.
func TestSlice27PlanCoversAllRequirementsAndShowsCoverageLine(t *testing.T) {
	result, err := design.CheckPlanCoversRequest(slice27GoodPlan(), slice27PlanIntent())
	if err != nil {
		t.Fatalf("expected the good plan to pass, got %v", err)
	}
	if result.Covered != 4 || result.Total != 4 || result.CoverageLine != "The plan covers 4 of 4 requirements" {
		t.Errorf("unexpected coverage %+v", result)
	}
	if len(result.NotAskedFor) != 0 || len(result.Questions) != 0 {
		t.Errorf("expected no extra steps or questions, got %+v", result)
	}
}

// T2, S09-067: a plan with "once a day" for "every hour" is refused and names R1 with its text.
func TestSlice27PlanOnceADayForEveryHourIsRefusedNamingR1(t *testing.T) {
	plan := slice27GoodPlan()
	plan.Plan[0].Because = "runs once a day"
	intent := slice27PlanIntent()

	result, err := design.CheckPlanCoversRequest(plan, intent)

	var missed *designerrors.ErrPlanMissesRequirement
	if !errors.As(err, &missed) {
		t.Fatalf("expected ErrPlanMissesRequirement, got %v", err)
	}
	if missed.RequirementID != "R1" || missed.RequirementText != "every hour" {
		t.Errorf("expected R1 with the user's text, got %+v", missed)
	}
	if !strings.Contains(err.Error(), "once a day") {
		t.Errorf("expected the failed point in the error, got %q", err.Error())
	}
	if !strings.Contains(strings.Join(result.FailedPoints, "\n"), "R1: the plan says once a day") {
		t.Errorf("expected failed point naming R1 and once a day, got %v", result.FailedPoints)
	}
}

// SP-1: the failed point names a missing requirement with its text, so the next plan knows what to add.
func TestPlanCheckNamesTheTextOfAMissingRequirement(t *testing.T) {
	plan := slice27GoodPlan()
	plan.Plan = append(plan.Plan[:1], plan.Plan[2:]...)

	result, err := design.CheckPlanCoversRequest(plan, slice27PlanIntent())

	expectedPoint := `R2: missing from the plan: "news about AI and AI agents"`
	if err == nil || !slices.Contains(result.FailedPoints, expectedPoint) {
		t.Errorf("expected the failed point %q, got %v and %v", expectedPoint, result.FailedPoints, err)
	}
	var missed *designerrors.ErrPlanMissesRequirement
	if !errors.As(err, &missed) || missed.RequirementID != "R2" || missed.RequirementText != "news about AI and AI agents" {
		t.Errorf("expected ErrPlanMissesRequirement for R2, got %v", err)
	}
}

// T2, S09-095: a plan without approval is refused with R4's requirement text.
func TestSlice27PlanWithoutApprovalIsRefused(t *testing.T) {
	plan := slice27GoodPlan()
	plan.Plan = []designmodels.DesignPlanStep{
		{Step: "trigger.schedule", Serves: []string{"R1"}, Because: "runs every hour"},
		{Step: "feed.read", Serves: []string{"R2"}, Because: "reads AI news about agents"},
		{Step: "email.send", Serves: []string{"R3", "R4"}, Because: "emails the summary to me"},
	}
	_, err := design.CheckPlanCoversRequest(plan, slice27PlanIntent())
	var missed *designerrors.ErrPlanMissesRequirement
	if !errors.As(err, &missed) {
		t.Fatalf("expected ErrPlanMissesRequirement for missing approval, got %v", err)
	}
	if missed.RequirementID != "R4" || missed.RequirementText != "I approve each email" {
		t.Errorf("expected R4 with its text, got %+v", missed)
	}
	if !strings.Contains(strings.ToLower(err.Error()), "missing approval") {
		t.Errorf("expected missing approval in the error, got %q", err.Error())
	}
}

// T2, S09-096: an extra weekly marketing report step is marked not asked for and removed.
func TestSlice27PlanExtraWeeklyMarketingReportIsMarkedNotAskedFor(t *testing.T) {
	plan := slice27GoodPlan()
	plan.Plan = append(plan.Plan, designmodels.DesignPlanStep{
		Step: "weekly marketing report", Serves: []string{}, Because: "sends a weekly marketing report",
	})
	result, err := design.CheckPlanCoversRequest(plan, slice27PlanIntent())
	if err != nil {
		t.Fatalf("expected the main plan to pass with the extra step removed, got %v", err)
	}
	if len(result.NotAskedFor) != 1 || !strings.Contains(result.NotAskedFor[0], "weekly marketing report") {
		t.Errorf("expected the extra step marked not asked for, got %v", result.NotAskedFor)
	}
	if !strings.Contains(strings.Join(result.FailedPoints, "\n"), "not asked for") {
		t.Errorf("expected a not asked for failed point, got %v", result.FailedPoints)
	}
	for _, step := range result.Plan.Plan {
		if strings.Contains(step.Step, "marketing") {
			t.Errorf("expected the not asked for step removed from the plan, got %+v", result.Plan.Plan)
		}
	}
}

// T2: a conflict never changes a requirement and becomes a question to the user; fixed values disagreeing with intent are caught.
func TestSlice27PlanConflictBecomesQuestionAndFixedValuesAreChecked(t *testing.T) {
	intent := slice27PlanIntent()
	plan := slice27GoodPlan()
	plan.Conflicts = []designmodels.DesignPlanConflict{{Requirement: "R1", Note: "Hourly may repeat old news"}}
	result, err := design.CheckPlanCoversRequest(plan, intent)
	if err != nil {
		t.Fatalf("a conflict must not fail coverage, got %v", err)
	}
	if len(result.Questions) != 1 || !strings.Contains(result.Questions[0], "Hourly may repeat old news") || !strings.Contains(result.Questions[0], "What should Forge do?") {
		t.Errorf("expected the conflict turned into a clear user question, got %v", result.Questions)
	}
	if intent.SuccessCriteria[0].Text != "every hour" {
		t.Errorf("a conflict must never change the requirement text, got %q", intent.SuccessCriteria[0].Text)
	}

	fixed := slice27GoodPlan()
	fixed.Plan[2].Because = "emails someone.else@example.com"
	result, err = design.CheckPlanCoversRequest(fixed, intent)
	var missed *designerrors.ErrPlanMissesRequirement
	if !errors.As(err, &missed) {
		t.Fatalf("expected a wrong recipient to be refused, got %v", err)
	}
	if !strings.Contains(strings.Join(result.FailedPoints, "\n"), "someone.else@example.com") {
		t.Errorf("expected the wrong recipient named, got %v", result.FailedPoints)
	}

	wrongFramework := slice27GoodPlan()
	wrongFramework.Plan[0].Because = "runs every hour with python"
	if _, err := design.CheckPlanCoversRequest(wrongFramework, intent); err == nil || !strings.Contains(err.Error(), "python") {
		t.Errorf("expected a different framework refused, got %v", err)
	}
}

// T2: feedback sends back only the failed points, never "think again carefully".
func TestSlice27FailedPointFeedbackHasNoThinkAgainCarefully(t *testing.T) {
	feedback := design.FormatPlanFailedPoints([]string{" R1: the plan says once a day ", "R4: missing approval"})
	if feedback != "R1: the plan says once a day\nR4: missing approval" {
		t.Errorf("feedback = %q", feedback)
	}
	lower := strings.ToLower(feedback)
	if strings.Contains(lower, "think again") || strings.Contains(lower, "carefully") {
		t.Errorf("feedback must not contain think again carefully: %q", feedback)
	}
}

// T3/T2: the design prompt asks for the short plan, shows the planning indicator and emits the coverage line.
func TestSlice27DesignEmitsPlanningIndicatorAndCoverageLine(t *testing.T) {
	harness := newDesignTestHarness(t)

	_, err := harness.newService().ProposeVariants(context.Background(), 1)

	requireNoError(t, err, "ProposeVariants")
	prompt := harness.coreAdapter.requestsWithKey("context")[0].Prompt
	if !strings.Contains(prompt, "short plan JSON") || !strings.Contains(prompt, `"unknown": "reason"`) {
		t.Errorf("expected the short plan and unknown escape in the design plan prompt, got %q", prompt)
	}
	texts := []string{}
	for _, event := range harness.eventSink.Events {
		texts = append(texts, string(event.Data))
	}
	joined := strings.Join(texts, "\n")
	if !strings.Contains(joined, "Planning the design (0 s)") {
		t.Errorf("expected the planning indicator event, got %q", joined)
	}
	if !strings.Contains(joined, "The plan covers 3 of 3 requirements") {
		t.Errorf("expected the coverage line event, got %q", joined)
	}
	fillPrompt := harness.coreAdapter.requestsWithKey("a")[0].Prompt
	for _, want := range []string{"TASK: plan_design: write variant a", "The plan covers 3 of 3 requirements", `<data name="plan">`, "Use only these block names: "} {
		if !strings.Contains(fillPrompt, want) {
			t.Errorf("expected the fill call to carry %q (S05-092), got %q", want, fillPrompt[:min(len(fillPrompt), 400)])
		}
	}
	// SP-4: the proposal schema has no "unknown" field, so the fill call does not offer it.
	if strings.Contains(fillPrompt, `"unknown"`) {
		t.Errorf("expected no unknown escape in the fill call")
	}
}

// T4/S09-093: a failed plan check asks the person before raising thinking, and never raises alone.
func TestSlice27PlanFailureAsksBeforeRaisingThinking(t *testing.T) {
	badPlan := `{"blocks":[{"id":"read_news","block":"feed.read"},{"id":"log_news","block":"log.write"}],"plan":[{"step":"trigger.schedule","serves":["R1"],"because":"runs every hour"},{"step":"draft","serves":["R1","R3"],"because":"drafts match the brand voice"},{"step":"dedupe","serves":["R2"],"because":"no row is posted twice"},{"step":"approve","serves":["R1"],"because":"a person approves before each external write"}],"conflicts":[],"missing":[]}`

	t.Run("no person never raises", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		harness.coreAdapter.replies["context"] = []designCoreReply{{structuredOutput: badPlan}}
		_, err := harness.newService().ProposeVariants(context.Background(), 1)
		var missed *designerrors.ErrPlanMissesRequirement
		if !errors.As(err, &missed) {
			t.Fatalf("expected the failed plan check error, got %v", err)
		}
		state, _ := harness.phaseService.CurrentState()
		if state.Difficulty != nil {
			t.Errorf("without a person the thinking number must not change, got %+v", state.Difficulty)
		}
	})

	t.Run("person no keeps the number", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		harness.coreAdapter.replies["context"] = []designCoreReply{{structuredOutput: badPlan}}
		prompter := &slice26PersonPrompter{answers: []string{"no"}}
		_, err := harness.newService().RunDesign(context.Background(), 1, prompter)
		if err == nil {
			t.Fatal("expected the failed plan check to stop")
		}
		askedRaise := false
		for _, question := range prompter.questions {
			if question.ID == "thinking.raise" {
				askedRaise = true
			}
		}
		if !askedRaise {
			t.Errorf("expected the person to be asked about raising thinking, got %+v", prompter.questions)
		}
		state, _ := harness.phaseService.CurrentState()
		if state.Difficulty != nil && state.Difficulty.Number != 3 {
			t.Errorf("a no must keep the number, got %+v", state.Difficulty)
		}
	})

	t.Run("person yes raises and retries", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		harness.coreAdapter.replies["context"] = []designCoreReply{
			{structuredOutput: badPlan}, {structuredOutput: badPlan}, {structuredOutput: designTestDefaultBlockPlan},
		}
		prompter := &slice26PersonPrompter{answers: []string{"yes", "accept"}}
		_, err := harness.newService().RunDesign(context.Background(), 1, prompter)
		requireNoError(t, err, "RunDesign after raise")
		state, _ := harness.phaseService.CurrentState()
		if state.Difficulty == nil || state.Difficulty.Number != 4 || state.Difficulty.SetBy != sharedmodels.ComplexitySetByUser {
			t.Errorf("expected the user-raised number 4, got %+v", state.Difficulty)
		}
		if len(harness.coreAdapter.requestsWithKey("context")) != 3 {
			t.Errorf("expected one more plan try after raising, got %d context calls", len(harness.coreAdapter.requestsWithKey("context")))
		}
	})
}
