package design_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// slice26PersonPrompter answers like a person at the terminal.
type slice26PersonPrompter struct {
	answers   []string
	questions []sharedmodels.Question
	err       error
}

func (prompter *slice26PersonPrompter) AsksPerson() bool { return true }

func (prompter *slice26PersonPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	if prompter.err != nil {
		return sharedmodels.Answer{}, prompter.err
	}
	answer := ""
	if len(prompter.answers) > 0 {
		answer = prompter.answers[0]
		prompter.answers = prompter.answers[1:]
	}
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{answer}}, nil
}

func slice26BlockReview(specPath string, findings []designmodels.SpecReviewFinding) designmodels.SpecReview {
	review := designTestReview(specPath, "")
	review.Verdict = designmodels.SpecReviewVerdictFix
	review.Findings = findings
	return review
}

func slice26SaveSpec(t *testing.T, harness *designTestHarness, spec *designmodels.WorkflowSpec) string {
	t.Helper()
	requireNoError(t, designrepositories.NewSpecRepository(harness.memoryStore).SaveSpec("spec.yaml", spec), "save spec.yaml")
	return harness.specHashAt(t, "spec.yaml")
}

func slice26RepairService(harness *designTestHarness) types.DesignService {
	return harness.newService()
}

func slice26Patch(t *testing.T, patch string) types.SpecRepairRequest {
	t.Helper()
	return types.SpecRepairRequest{Reason: "make the small change the build needs", PatchJSON: []byte(patch)}
}

// T1: a reviewer block gets one repair with that finding, then lint and review run again.
func TestSlice26BlockFindingGetsOneRepairThenReviewAgain(t *testing.T) {
	harness := newDesignTestHarness(t)
	finding := designmodels.SpecReviewFinding{ID: "F1", Severity: "block", Node: "draft", Problem: "missing retry", Fix: "add a retry", Evidence: "id: draft"}
	harness.reviewService.queuedByPath["variants/a/spec.yaml"] = []designmodels.SpecReview{
		slice26BlockReview("variants/a/spec.yaml", []designmodels.SpecReviewFinding{finding}),
		designTestReview("variants/a/spec.yaml", ""),
	}
	harness.coreAdapter.replies["a-review-repair"] = []designCoreReply{{structuredOutput: `{"changes":[{"op":"set","node":"draft","field":"prompt","value":"prompts/draft.md@4"}]}`}}

	variants, err := harness.newService().ProposeVariants(context.Background(), 1)

	requireNoError(t, err, "ProposeVariants")
	if len(harness.coreAdapter.requestsWithKey("a-review-repair")) != 1 {
		t.Fatalf("expected one review repair call, got %d", len(harness.coreAdapter.requestsWithKey("a-review-repair")))
	}
	if variants[0].Review.Verdict != designmodels.SpecReviewVerdictPass || variants[0].Blocked {
		t.Errorf("expected a passing review after the one repair, got %+v blocked=%v", variants[0].Review, variants[0].Blocked)
	}
	repairPrompt := harness.coreAdapter.requestsWithKey("a-review-repair")[0].Prompt
	if !strings.Contains(repairPrompt, "missing retry") || strings.Contains(repairPrompt, "spec_schema") || strings.Contains(repairPrompt, "Framework page") {
		t.Errorf("expected only the failed finding in the repair prompt, got %q", repairPrompt)
	}
}

// T1: a remaining block stops headless runs; an interactive person may continue only with a typed reason saved as a gate.
func TestSlice26RemainingBlockStopsHeadlessAndOverrideNeedsTypedReason(t *testing.T) {
	harness := newDesignTestHarness(t)
	finding := designmodels.SpecReviewFinding{ID: "F1", Severity: "block", Node: "draft", Problem: "unsafe retry", Fix: "fix it", Evidence: "id: draft"}
	harness.reviewService.queuedByPath["variants/a/spec.yaml"] = []designmodels.SpecReview{
		slice26BlockReview("variants/a/spec.yaml", []designmodels.SpecReviewFinding{finding}),
		slice26BlockReview("variants/a/spec.yaml", []designmodels.SpecReviewFinding{finding}),
		slice26BlockReview("variants/a/spec.yaml", []designmodels.SpecReviewFinding{finding}),
	}
	// The default repair answer is not a patch, so the block stays.
	outcome, err := harness.newService().RunDesign(context.Background(), 1, nil)
	var blockedError *designerrors.ErrDesignBlockedByReview
	if !errors.As(err, &blockedError) {
		t.Fatalf("expected ErrDesignBlockedByReview in a headless run, got %v", err)
	}
	if outcome.Recommended != "" || outcome.Picked != "" {
		t.Errorf("a blocked design must never be recommended, got %+v", outcome)
	}
	if len(harness.phaseService.gates) != 0 {
		t.Errorf("expected no gate in a headless stop, got %+v", harness.phaseService.gates)
	}

	harness2 := newDesignTestHarness(t)
	harness2.reviewService.queuedByPath["variants/a/spec.yaml"] = []designmodels.SpecReview{
		slice26BlockReview("variants/a/spec.yaml", []designmodels.SpecReviewFinding{finding}),
		slice26BlockReview("variants/a/spec.yaml", []designmodels.SpecReviewFinding{finding}),
	}
	prompter := &slice26PersonPrompter{answers: []string{"the owner accepts the risk", "accept"}}
	outcome, err = harness2.newService().RunDesign(context.Background(), 1, prompter)
	requireNoError(t, err, "RunDesign override")
	overrideFound := false
	for _, gate := range harness2.phaseService.gates {
		if gate.Gate == sharedmodels.GateReviewBlockOverride {
			overrideFound = true
			if !strings.Contains(gate.Note, "the owner accepts the risk") {
				t.Errorf("expected the typed reason in the gate note, got %q", gate.Note)
			}
		}
	}
	if !overrideFound {
		t.Errorf("expected a review_block_override gate, got %+v", harness2.phaseService.gates)
	}
	if outcome.Picked != designmodels.VariantLetterA || outcome.Variants[0].Review.OverrideReason != "the owner accepts the risk" {
		t.Errorf("expected the override recorded and picked, got %+v", outcome)
	}
	savedReview, findErr := harness2.variantRepository().FindVariantReview(designmodels.VariantLetterA)
	requireNoError(t, findErr, "FindVariantReview")
	if savedReview.OverrideReason != "the owner accepts the risk" {
		t.Errorf("expected the override saved in review.json, got %q", savedReview.OverrideReason)
	}
}

// T1: a block on the approval rule can never be overridden, and a blocked variant cannot be picked without an override.
func TestSlice26ApprovalBlockCannotBeOverriddenAndBlockedPickRefused(t *testing.T) {
	harness := newDesignTestHarness(t)
	finding := designmodels.SpecReviewFinding{ID: "F1", Severity: "block", Category: designmodels.SpecReviewCategoryApprovalRule, Node: "approve", Problem: "approval rule drops the person's gate", Fix: "add it back", Evidence: "id: approve"}
	harness.reviewService.queuedByPath["variants/a/spec.yaml"] = []designmodels.SpecReview{
		slice26BlockReview("variants/a/spec.yaml", []designmodels.SpecReviewFinding{finding}),
		slice26BlockReview("variants/a/spec.yaml", []designmodels.SpecReviewFinding{finding}),
	}
	prompter := &slice26PersonPrompter{answers: []string{"still continue"}}
	_, err := harness.newService().RunDesign(context.Background(), 1, prompter)
	var blockedError *designerrors.ErrDesignBlockedByReview
	if !errors.As(err, &blockedError) {
		t.Fatalf("expected the approval block to refuse an override, got %v", err)
	}
	for _, gate := range harness.phaseService.gates {
		if gate.Gate == sharedmodels.GateReviewBlockOverride {
			t.Errorf("the approval rule can never be overridden")
		}
	}

	harnessPick := newDesignTestHarness(t)
	harnessPick.reviewService.queuedByPath["variants/a/spec.yaml"] = []designmodels.SpecReview{
		slice26BlockReview("variants/a/spec.yaml", []designmodels.SpecReviewFinding{{ID: "F1", Severity: "block", Node: "draft", Problem: "unsafe", Fix: "fix", Evidence: "id: draft"}}),
	}
	_, err = harnessPick.newService().ProposeVariants(context.Background(), 1)
	requireNoError(t, err, "ProposeVariants")
	err = harnessPick.newService().PickVariant(designmodels.VariantLetterA)
	var pickBlocked *designerrors.ErrVariantBlockedByReview
	if !errors.As(err, &pickBlocked) {
		t.Fatalf("expected a blocked variant to be refused on pick, got %v", err)
	}
}

// T1: recommendedLetter skips blocked variants and prefers fewer major findings when scores are within 0.02.
func TestSlice26RecommendedSkipsBlockedAndPrefersFewerMajorsWithinTolerance(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.scoringService.totalsBySpecID[designTestSpecID("a")] = 0.88
	harness.scoringService.totalsBySpecID[designTestSpecID("b")] = 0.87
	harness.reviewService.queuedByPath["variants/a/spec.yaml"] = []designmodels.SpecReview{
		slice26BlockReview("variants/a/spec.yaml", []designmodels.SpecReviewFinding{
			{ID: "F1", Severity: "major", Node: "draft", Problem: "p1", Fix: "f1", Evidence: "id: draft"},
			{ID: "F2", Severity: "major", Node: "draft", Problem: "p2", Fix: "f2", Evidence: "id: draft"},
		}),
	}
	prompter := &designScriptedPrompter{answer: "b"}
	_, err := harness.newService().RunDesign(context.Background(), 2, prompter)
	requireNoError(t, err, "RunDesign")
	if len(prompter.questions) == 0 || prompter.questions[0].Recommended != "b" {
		t.Errorf("expected b recommended with fewer major findings within 0.02, got %+v", prompter.questions)
	}

	harnessBlocked := newDesignTestHarness(t)
	harnessBlocked.scoringService.totalsBySpecID[designTestSpecID("a")] = 0.81
	harnessBlocked.scoringService.totalsBySpecID[designTestSpecID("b")] = 0.95
	harnessBlocked.reviewService.queuedByPath["variants/b/spec.yaml"] = []designmodels.SpecReview{
		slice26BlockReview("variants/b/spec.yaml", []designmodels.SpecReviewFinding{{ID: "F1", Severity: "block", Node: "draft", Problem: "unsafe", Fix: "fix", Evidence: "id: draft"}}),
	}
	outcome, err := harnessBlocked.newService().RunDesign(context.Background(), 2, nil)
	var headlessBlocked *designerrors.ErrDesignBlockedByReview
	if !errors.As(err, &headlessBlocked) {
		t.Fatalf("expected headless blocked stop, got %v", err)
	}
	if outcome.Recommended != "a" {
		t.Errorf("a blocked variant must never be recommended; got %q", outcome.Recommended)
	}
}

// T2: repair_spec applies a patch to a copy, runs checks, shows a diff, asks yes, keeps the old design and records spec_repaired.
func TestSlice26RepairSpecShowsDiffAsksYesAndRecordsTheRepair(t *testing.T) {
	harness := newDesignTestHarness(t)
	spec := designTestSpec(t, "a")
	oldHash := slice26SaveSpec(t, harness, spec)
	service := slice26RepairService(harness)
	request := slice26Patch(t, `{"changes":[{"op":"set","node":"draft","field":"prompt","value":"prompts/draft.md@4"}]}`)

	prompter := &slice26PersonPrompter{answers: []string{"no"}}
	outcome, err := service.RepairSpec(context.Background(), request, prompter)
	requireNoError(t, err, "RepairSpec no")
	if outcome.Applied || harness.specHashAt(t, "spec.yaml") != oldHash {
		t.Errorf("answering no must change no file")
	}
	if len(prompter.questions) != 1 || prompter.questions[0].ID != "design.repair_spec" {
		t.Fatalf("expected one yes/no question, got %+v", prompter.questions)
	}
	if strings.Contains(outcome.Suggestion, "prompts/draft.md@4") && !strings.Contains(outcome.Suggestion, "+ draft.prompt: prompts/draft.md@4") {
		t.Errorf("expected a plus line in the suggestion, got %q", outcome.Suggestion)
	}
	if !strings.Contains(outcome.Suggestion, "- draft.prompt: prompts/draft.md@3") || !strings.Contains(outcome.Suggestion, "All checks pass with this change. Your rules stay the same. Save it?") {
		t.Errorf("expected minus line and the yes question in the suggestion, got %q", outcome.Suggestion)
	}

	prompterYes := &slice26PersonPrompter{answers: []string{"yes"}}
	outcome, err = service.RepairSpec(context.Background(), request, prompterYes)
	requireNoError(t, err, "RepairSpec yes")
	newHash := harness.specHashAt(t, "spec.yaml")
	if !outcome.Applied || newHash == oldHash || outcome.OldHash != oldHash || outcome.NewHash != newHash {
		t.Errorf("expected applied with both hashes, got %+v old %s new %s", outcome, oldHash, newHash)
	}
	if !harness.fileExists(t, "design/previous/"+oldHash+".yaml") {
		t.Errorf("expected the old design kept in design/previous/<hash>.yaml")
	}
	gateFound := false
	for _, gate := range harness.phaseService.gates {
		if gate.Gate == sharedmodels.GateSpecRepaired {
			gateFound = true
			if !strings.Contains(gate.Note, "make the small change") || !strings.Contains(gate.Note, oldHash) || !strings.Contains(gate.Note, newHash) {
				t.Errorf("expected the reason and both hashes in the gate note, got %q", gate.Note)
			}
		}
	}
	if !gateFound {
		t.Errorf("expected the spec_repaired gate, got %+v", harness.phaseService.gates)
	}
	if len(harness.phaseService.startedPhases) != 1 || harness.phaseService.startedPhases[0] != sharedmodels.PhaseDesign || len(harness.phaseService.completedPhases) != 1 {
		t.Errorf("expected the design phase rerun without a model, got started %v completed %v", harness.phaseService.startedPhases, harness.phaseService.completedPhases)
	}
}

// T2: without a person repair_spec stops and prints the suggestion; a failed check saves nothing and returns the problems.
func TestSlice26RepairSpecHeadlessAndFailedChecks(t *testing.T) {
	harness := newDesignTestHarness(t)
	oldHash := slice26SaveSpec(t, harness, designTestSpec(t, "a"))
	service := slice26RepairService(harness)
	request := slice26Patch(t, `{"changes":[{"op":"set","node":"draft","field":"prompt","value":"prompts/draft.md@4"}]}`)

	outcome, err := service.RepairSpec(context.Background(), request, nil)
	requireNoError(t, err, "RepairSpec headless")
	if outcome.Applied || !outcome.NeedsConfirmation || !strings.Contains(outcome.Suggestion, "- draft.prompt") || harness.specHashAt(t, "spec.yaml") != oldHash {
		t.Errorf("expected the suggestion without saving, got %+v", outcome)
	}

	harness.specBuildChecker = rejectingSpecBuildChecker{}
	service = slice26RepairService(harness)
	_, err = service.RepairSpec(context.Background(), request, &slice26PersonPrompter{answers: []string{"yes"}})
	var invalidError *designerrors.ErrSpecRepairInvalid
	if !errors.As(err, &invalidError) || len(invalidError.Problems) == 0 {
		t.Fatalf("expected ErrSpecRepairInvalid with problems, got %v", err)
	}
	if harness.specHashAt(t, "spec.yaml") != oldHash || len(harness.phaseService.gates) != 0 || harness.fileExists(t, "design/previous/"+oldHash+".yaml") {
		t.Errorf("a failed repair must save nothing")
	}
}

// T2: repair_spec refuses while a live deployment uses the design and refuses signed promise changes.
func TestSlice26RepairSpecRefusals(t *testing.T) {
	t.Run("active deployment", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		oldHash := slice26SaveSpec(t, harness, designTestSpec(t, "a"))
		repository := deployrepositories.NewDeploymentRepository(harness.memoryStore)
		requireNoError(t, repository.SaveDeployment(&deploymodels.Deployment{SchemaVersion: 1, Status: deploymodels.DeploymentStatusLive, EntryID: "forge-1"}), "save deployment")
		harness.deploymentRepository = repository
		_, err := slice26RepairService(harness).RepairSpec(context.Background(), slice26Patch(t, `{"changes":[{"op":"set","node":"draft","field":"prompt","value":"prompts/draft.md@4"}]}`), &slice26PersonPrompter{answers: []string{"yes"}})
		if err == nil || !strings.Contains(err.Error(), "deployed") || harness.specHashAt(t, "spec.yaml") != oldHash {
			t.Errorf("expected active deployment refusal, got %v", err)
		}
	})
	t.Run("approval removed", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		oldHash := slice26SaveSpec(t, harness, designTestSpec(t, "a"))
		_, err := slice26RepairService(harness).RepairSpec(context.Background(), slice26Patch(t, `{"changes":[{"op":"set","node":"approve","field":"human.policy","value":"first_runs"}]}`), &slice26PersonPrompter{answers: []string{"yes"}})
		var needsSignature *designerrors.ErrSpecRepairNeedsNewSignature
		if !errors.As(err, &needsSignature) || needsSignature.Field != "approval" || harness.specHashAt(t, "spec.yaml") != oldHash {
			t.Errorf("expected approval refusal, got %v", err)
		}
	})
	t.Run("recipient changed", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		spec := loadTestdataSpec(t, "demo_news_email_fixed.yaml")
		oldHash := slice26SaveSpec(t, harness, spec)
		request := slice26Patch(t, `{"changes":[{"op":"set","node":"send_email","field":"settings.to","value":"someone.else@example.com"}]}`)
		_, err := slice26RepairService(harness).RepairSpec(context.Background(), request, &slice26PersonPrompter{answers: []string{"yes"}})
		var needsSignature *designerrors.ErrSpecRepairNeedsNewSignature
		if !errors.As(err, &needsSignature) || needsSignature.Field != "recipient" || harness.specHashAt(t, "spec.yaml") != oldHash {
			t.Errorf("expected recipient refusal, got %v", err)
		}
	})
	t.Run("schedule changed", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		oldHash := slice26SaveSpec(t, harness, designTestSpec(t, "a"))
		request := slice26Patch(t, `{"changes":[{"op":"add_node","value":{"id":"trigger","kind":"trigger","block":"trigger.schedule","effects":"none","settings":{"cron":"0 7 * * *","tz":"UTC"}}}]}`)
		_, err := slice26RepairService(harness).RepairSpec(context.Background(), request, &slice26PersonPrompter{answers: []string{"yes"}})
		var needsSignature *designerrors.ErrSpecRepairNeedsNewSignature
		if !errors.As(err, &needsSignature) || needsSignature.Field != "schedule" || harness.specHashAt(t, "spec.yaml") != oldHash {
			t.Errorf("expected schedule refusal, got %v", err)
		}
	})
	t.Run("framework changed", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		oldHash := slice26SaveSpec(t, harness, designTestSpec(t, "a"))
		request := slice26Patch(t, `{"changes":[{"op":"set","node":"draft","field":"target.framework","value":"python"}]}`)
		_, err := slice26RepairService(harness).RepairSpec(context.Background(), request, &slice26PersonPrompter{answers: []string{"yes"}})
		var needsSignature *designerrors.ErrSpecRepairNeedsNewSignature
		if !errors.As(err, &needsSignature) || needsSignature.Field != "framework" || harness.specHashAt(t, "spec.yaml") != oldHash {
			t.Errorf("expected framework refusal, got %v", err)
		}
	})
	t.Run("spending limit changed", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		oldHash := slice26SaveSpec(t, harness, designTestSpec(t, "a"))
		request := slice26Patch(t, `{"changes":[{"op":"set","node":"draft","field":"budget.llm_usd_per_month","value":100}]}`)
		_, err := slice26RepairService(harness).RepairSpec(context.Background(), request, &slice26PersonPrompter{answers: []string{"yes"}})
		var needsSignature *designerrors.ErrSpecRepairNeedsNewSignature
		if !errors.As(err, &needsSignature) || needsSignature.Field != "spending limit" || harness.specHashAt(t, "spec.yaml") != oldHash {
			t.Errorf("expected spending limit refusal, got %v", err)
		}
	})
}

// T3: a hand-edited spec.yaml is checked, shown with its difference and asked about exactly once.
func TestSlice26HandEditedSpecShowsDifferenceChecksAndAsksOnce(t *testing.T) {
	harness := newDesignTestHarness(t)
	// Use the news-email spec and its intent so every lint rule passes.
	requireNoError(t, intakerepositories.NewIntentRepository(harness.memoryStore).SaveIntent(testutil.NewNewsEmailIntent()), "save intent")
	spec := loadTestdataSpec(t, "demo_news_email_fixed.yaml")
	oldHash := slice26SaveSpec(t, harness, spec)
	requireNoError(t, designrepositories.NewSpecRepository(harness.memoryStore).SaveSpec("design/previous/"+oldHash+".yaml", spec), "save snapshot")
	harness.phaseService.state = &sharedmodels.ProjectState{Gates: []sharedmodels.GateRecord{{
		Gate: sharedmodels.GateVariantPicked, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser,
		Note: "variant a (simplest) spec " + oldHash[:12],
	}}}
	edited := *spec
	edited.Nodes = append([]designmodels.SpecNode{}, spec.Nodes...)
	edited.Nodes[1].Settings = map[string]any{"url": "https://news.example.com/other.xml", "max_items": 20}
	requireNoError(t, designrepositories.NewSpecRepository(harness.memoryStore).SaveSpec("spec.yaml", &edited), "edit spec.yaml")

	service := slice26RepairService(harness)
	prompter := &slice26PersonPrompter{answers: []string{"yes"}}
	outcome, err := service.ConfirmHandEditedSpec(context.Background(), prompter)

	requireNoError(t, err, "ConfirmHandEditedSpec")
	if !outcome.Changed || !outcome.Confirmed || len(prompter.questions) != 1 || prompter.questions[0].ID != "design.spec_edited" {
		t.Fatalf("expected one hand-edit question answered yes, got %+v questions %d", outcome, len(prompter.questions))
	}
	if !strings.Contains(outcome.Diff, "- read_news.settings:") || !strings.Contains(outcome.Diff, "+ read_news.settings:") {
		t.Errorf("expected the difference with minus and plus lines, got %q", outcome.Diff)
	}
	second, err := service.ConfirmHandEditedSpec(context.Background(), prompter)
	requireNoError(t, err, "ConfirmHandEditedSpec second")
	if second.Changed || len(prompter.questions) != 1 {
		t.Errorf("expected the accepted edit asked only once, got %+v and %d questions", second, len(prompter.questions))
	}
}

// T1: the rubric keeps only judgement checks and stays short; the schema requires evidence.
func TestSlice26ReviewRubricMovesCodeChecksOut(t *testing.T) {
	if lines := strings.Count(strings.TrimRight(assets.SpecReviewRubric, "\n"), "\n") + 1; lines > 80 {
		t.Errorf("rubric has %d lines, want at most 80", lines)
	}
	for _, removed := range []string{"Edges and bindings make sense", "Rate limits point at claims", "Every `external_write` node has an idempotency key"} {
		if strings.Contains(assets.SpecReviewRubric, removed) {
			t.Errorf("rubric still carries code-checkable rule %q", removed)
		}
	}
	if !strings.Contains(string(assets.SpecReviewSchemaJSON), `"evidence"`) || !strings.Contains(string(assets.SpecReviewSchemaJSON), `"minLength":1`) {
		t.Errorf("review schema must require non-blank evidence")
	}
}

// T3: an invalid hand edit runs checks first and saves nothing.
func TestSlice26HandEditedSpecInvalidSavesNothingAndDoesNotAsk(t *testing.T) {
	harness := newDesignTestHarness(t)
	spec := designTestSpec(t, "a")
	oldHash := slice26SaveSpec(t, harness, spec)
	requireNoError(t, designrepositories.NewSpecRepository(harness.memoryStore).SaveSpec("design/previous/"+oldHash+".yaml", spec), "save snapshot")
	harness.phaseService.state = &sharedmodels.ProjectState{Gates: []sharedmodels.GateRecord{{
		Gate: sharedmodels.GateVariantPicked, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser,
		Note: "variant a (simplest) spec " + oldHash[:12],
	}}}
	broken := *spec
	broken.Nodes = append([]designmodels.SpecNode{}, spec.Nodes...)
	broken.Nodes[1].Kind = "not-a-kind"
	requireNoError(t, designrepositories.NewSpecRepository(harness.memoryStore).SaveSpec("spec.yaml", &broken), "edit spec.yaml")
	prompter := &slice26PersonPrompter{answers: []string{"yes"}}
	_, err := slice26RepairService(harness).ConfirmHandEditedSpec(context.Background(), prompter)
	var invalidError *designerrors.ErrSpecEditedInvalid
	if !errors.As(err, &invalidError) || len(invalidError.Problems) == 0 || len(prompter.questions) != 0 {
		t.Errorf("expected invalid hand edit to fail checks without asking, got %v questions %d", err, len(prompter.questions))
	}
}
