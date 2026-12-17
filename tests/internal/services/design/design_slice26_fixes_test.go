package design_test

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// slice26HandEditArrangesNewsSpec saves the news-email spec with a snapshot and an edited spec.yaml.
func slice26HandEditArrangesNewsSpec(t *testing.T, harness *designTestHarness) (designmodels.WorkflowSpec, string) {
	t.Helper()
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
	return edited, harness.specHashAt(t, "spec.yaml")
}

// B01: repair_spec completes the design phase with the real phase service and a spec_repaired gate.
func TestSlice26RepairSpecCompletesDesignWithRealPhaseService(t *testing.T) {
	harness := newDesignTestHarness(t)
	oldHash := slice26SaveSpec(t, harness, designTestSpec(t, "a"))
	state := &sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion,
		Name:          "demo",
		Goal:          "post to X",
		Phase:         sharedmodels.PhaseResearch,
		Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
			sharedmodels.PhaseIntake:   {Status: sharedmodels.PhaseStatusPassed, Attempts: 1},
			sharedmodels.PhaseResearch: {Status: sharedmodels.PhaseStatusPassed, Attempts: 1},
			sharedmodels.PhaseDesign:   {Status: sharedmodels.PhaseStatusPassed, Attempts: 1},
		},
		Gates: []sharedmodels.GateRecord{{
			Gate: sharedmodels.GateVariantPicked, Decision: sharedmodels.GateDecisionApproved,
			DecidedBy: sharedmodels.GateDeciderUser, DecidedAt: testutil.FixedTime.Add(-time.Hour),
		}},
		CreatedAt: testutil.FixedTime,
		UpdatedAt: testutil.FixedTime,
	}
	requireNoError(t, sharedrepositories.NewProjectRepository(harness.memoryStore).SaveProjectState(state), "save state")
	realPhase := shared.NewPhaseService(
		sharedrepositories.NewProjectRepository(harness.memoryStore),
		sharedrepositories.NewAuditRepository(harness.memoryStore),
		testutil.DiscardLogger(), testutil.FixedClock())
	service := harness.newServiceWithPhaseService(realPhase)
	request := slice26Patch(t, `{"changes":[{"op":"set","node":"draft","field":"prompt","value":"prompts/draft.md@4"}]}`)

	outcome, err := service.RepairSpec(context.Background(), request, &slice26PersonPrompter{answers: []string{"yes"}})

	requireNoError(t, err, "RepairSpec with real phase service")
	if !outcome.Applied || outcome.NewHash == oldHash {
		t.Errorf("expected the repair applied, got %+v", outcome)
	}
	after, loadErr := realPhase.CurrentState()
	requireNoError(t, loadErr, "CurrentState")
	if after.Phases[sharedmodels.PhaseDesign].Status != sharedmodels.PhaseStatusPassed {
		t.Errorf("expected design passed, got %+v", after.Phases[sharedmodels.PhaseDesign])
	}
	specRepairedFound := false
	for _, gate := range after.Gates {
		if gate.Gate == sharedmodels.GateSpecRepaired && gate.Decision == sharedmodels.GateDecisionApproved {
			specRepairedFound = true
		}
	}
	if !specRepairedFound {
		t.Errorf("expected the spec_repaired gate, got %+v", after.Gates)
	}
}

// Slice 26 validator: removing human.policy, human or the approval node is refused, never restored by defaults.
func TestSlice26RepairRefusesApprovalFieldRemoval(t *testing.T) {
	testCases := []struct {
		name  string
		patch string
	}{
		{"human.policy removed", `{"changes":[{"op":"remove","node":"approve","field":"human.policy"}]}`},
		{"human removed", `{"changes":[{"op":"remove","node":"approve","field":"human"}]}`},
		{"approval node removed", `{"changes":[{"op":"remove_node","node":"approve"}]}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			oldHash := slice26SaveSpec(t, harness, designTestSpec(t, "a"))
			_, err := slice26RepairService(harness).RepairSpec(context.Background(), slice26Patch(t, testCase.patch), &slice26PersonPrompter{answers: []string{"yes"}})
			var needsSignature *designerrors.ErrSpecRepairNeedsNewSignature
			if !errors.As(err, &needsSignature) || needsSignature.Field != "approval" || harness.specHashAt(t, "spec.yaml") != oldHash || len(harness.phaseService.gates) != 0 {
				t.Errorf("expected approval refusal with nothing saved, got %v hash %s", err, harness.specHashAt(t, "spec.yaml"))
			}
		})
	}
}

// Slice 26 validator: the first design call's task card asks for the block plan, not the workflow spec proposal.
func TestSlice26FirstCallTaskCardReturnsBlockPlan(t *testing.T) {
	harness := newDesignTestHarness(t)
	contextPrompt := designContextPrompt(t, harness)
	if !strings.Contains(contextPrompt, "RETURN: JSON with the design block plan") {
		t.Errorf("expected the first call's task card to ask for the block plan, got\n%s", contextPrompt[:min(len(contextPrompt), 500)])
	}
	if strings.Contains(contextPrompt, "RETURN: JSON with the workflow spec proposal") {
		t.Errorf("the first call's task card must not ask for the workflow spec proposal")
	}
	fillPrompt := harness.coreAdapter.requestsWithKey(designmodels.VariantLetterA)[0].Prompt
	if !strings.Contains(fillPrompt, "RETURN: JSON with the workflow spec proposal") {
		t.Errorf("expected the fill call's task card to ask for the workflow spec proposal, got\n%s", fillPrompt[:min(len(fillPrompt), 500)])
	}
}

// M01: a hand-edit check with a non-person prompter asks nothing and needs confirmation.
func TestSlice26HandEditedSpecNonPersonNeedsConfirmation(t *testing.T) {
	harness := newDesignTestHarness(t)
	_, currentHash := slice26HandEditArrangesNewsSpec(t, harness)
	prompter := &designScriptedPrompter{answer: "yes"}

	outcome, err := slice26RepairService(harness).ConfirmHandEditedSpec(context.Background(), prompter)

	requireNoError(t, err, "ConfirmHandEditedSpec")
	if !outcome.Changed || outcome.Confirmed || !outcome.NeedsConfirmation {
		t.Errorf("expected changed needing confirmation, got %+v", outcome)
	}
	if len(prompter.questions) != 0 {
		t.Errorf("a non-person prompter must not be asked, got %+v", prompter.questions)
	}
	if harness.fileExists(t, "design/edited/"+currentHash+".yaml") {
		t.Errorf("a non-person must not accept the hand edit")
	}
}

// M01: repair_spec with a non-person prompter asks nothing and returns the suggestion.
func TestSlice26RepairSpecNonPersonNeedsConfirmation(t *testing.T) {
	harness := newDesignTestHarness(t)
	oldHash := slice26SaveSpec(t, harness, designTestSpec(t, "a"))
	prompter := &designScriptedPrompter{answer: "yes"}
	request := slice26Patch(t, `{"changes":[{"op":"set","node":"draft","field":"prompt","value":"prompts/draft.md@4"}]}`)

	outcome, err := slice26RepairService(harness).RepairSpec(context.Background(), request, prompter)

	requireNoError(t, err, "RepairSpec")
	if outcome.Applied || !outcome.NeedsConfirmation || len(prompter.questions) != 0 || harness.specHashAt(t, "spec.yaml") != oldHash {
		t.Errorf("expected needs confirmation with no question, got %+v questions %d", outcome, len(prompter.questions))
	}
}

// M03: alternatives with a blocked variant show the block, take a typed reason and make the variant pickable.
func TestSlice26ShowAlternativesRunsBlockFlow(t *testing.T) {
	harness := newDesignTestHarness(t)
	finding := designmodels.SpecReviewFinding{ID: "F1", Severity: "block", Node: "draft", Problem: "unsafe retry", Fix: "add a retry", Evidence: "id: draft"}
	harness.reviewService.queuedByPath["variants/b/spec.yaml"] = []designmodels.SpecReview{
		slice26BlockReview("variants/b/spec.yaml", []designmodels.SpecReviewFinding{finding}),
	}
	prompter := &slice26PersonPrompter{answers: []string{"alternatives", "the owner accepts the risk", designmodels.VariantLetterB}}

	outcome, err := harness.newService().RunDesign(context.Background(), 1, prompter)

	requireNoError(t, err, "RunDesign alternatives")
	if outcome.Picked != designmodels.VariantLetterB {
		t.Errorf("expected b picked after override, got %+v", outcome)
	}
	overrideQuestionFound := false
	for _, question := range prompter.questions {
		if question.ID == "design.review_block_override" {
			overrideQuestionFound = true
			if !strings.Contains(question.Text, "unsafe retry") || !strings.Contains(question.Text, "add a retry") {
				t.Errorf("expected the block findings in the override question, got %q", question.Text)
			}
		}
	}
	if !overrideQuestionFound {
		t.Errorf("expected the override question in alternatives, got %+v", prompter.questions)
	}
	gateFound := false
	for _, gate := range harness.phaseService.gates {
		if gate.Gate == sharedmodels.GateReviewBlockOverride && strings.Contains(gate.Note, "the owner accepts the risk") {
			gateFound = true
		}
	}
	if !gateFound {
		t.Errorf("expected the override gate after alternatives, got %+v", harness.phaseService.gates)
	}
}

// M03: a change that leaves a block runs the block flow, and a blank reason stops with the findings shown.
func TestSlice26ChangeSingleVariantRunsBlockFlow(t *testing.T) {
	harness := newDesignTestHarness(t)
	finding := designmodels.SpecReviewFinding{ID: "F1", Severity: "block", Node: "draft", Problem: "unsafe retry", Fix: "add a retry", Evidence: "id: draft"}
	harness.reviewService.queuedByPath["variants/a/spec.yaml"] = []designmodels.SpecReview{
		designTestReview("variants/a/spec.yaml", ""),
		slice26BlockReview("variants/a/spec.yaml", []designmodels.SpecReviewFinding{finding}),
	}
	prompter := &slice26PersonPrompter{answers: []string{"change", "add a retry", "the owner accepts the risk", "accept"}}

	outcome, err := harness.newService().RunDesign(context.Background(), 1, prompter)

	requireNoError(t, err, "RunDesign change")
	if outcome.Picked != designmodels.VariantLetterA || outcome.Variants[0].Review.OverrideReason != "the owner accepts the risk" {
		t.Errorf("expected a picked with override after change, got %+v", outcome)
	}
	overrideQuestionFound := false
	for _, question := range prompter.questions {
		if question.ID == "design.review_block_override" {
			overrideQuestionFound = true
			if !strings.Contains(question.Text, "unsafe retry") || !strings.Contains(question.Text, "add a retry") {
				t.Errorf("expected the block findings in the override question, got %q", question.Text)
			}
		}
	}
	if !overrideQuestionFound {
		t.Errorf("expected the override question after change, got %+v", prompter.questions)
	}
	gateFound := false
	for _, gate := range harness.phaseService.gates {
		if gate.Gate == sharedmodels.GateReviewBlockOverride && strings.Contains(gate.Note, "the owner accepts the risk") {
			gateFound = true
		}
	}
	if !gateFound {
		t.Errorf("expected the override gate after change, got %+v", harness.phaseService.gates)
	}

	harnessStop := newDesignTestHarness(t)
	harnessStop.reviewService.queuedByPath["variants/a/spec.yaml"] = []designmodels.SpecReview{
		designTestReview("variants/a/spec.yaml", ""),
		slice26BlockReview("variants/a/spec.yaml", []designmodels.SpecReviewFinding{finding}),
	}
	stopPrompter := &slice26PersonPrompter{answers: []string{"change", "add a retry", ""}}
	_, err = harnessStop.newService().RunDesign(context.Background(), 1, stopPrompter)
	var blockedError *designerrors.ErrDesignBlockedByReview
	if !errors.As(err, &blockedError) || !strings.Contains(blockedError.Summary, "unsafe retry") {
		t.Errorf("expected ErrDesignBlockedByReview with the finding summary, got %v", err)
	}
}

// M04: each framework gets its designer hint in both design calls, and typescript/python get none.
func TestSlice26DesignerPromptsCarryPerFrameworkHints(t *testing.T) {
	hints := map[string]string{
		"typescript": "",
		"python":     "",
		"crewai":     "Each AI step needs a role and a goal. Join AI steps only when no check or approval lies between them",
		"langgraph":  "Show each branch and each failure route as an edge",
		"n8n":        "Use a native block before custom code",
		"agent-sdk":  "Agents read and write text. The fixed flow sends and asks for approval",
	}
	allHints := []string{}
	for _, hint := range hints {
		if hint != "" {
			allHints = append(allHints, hint)
		}
	}
	for framework, hint := range hints {
		t.Run(framework, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			saveIntentForFramework(t, harness, framework)

			contextPrompt := designContextPrompt(t, harness)
			fillPrompt := harness.coreAdapter.requestsWithKey(designmodels.VariantLetterA)[0].Prompt

			if hint == "" {
				for _, other := range allHints {
					if strings.Contains(contextPrompt, other) || strings.Contains(fillPrompt, other) {
						t.Errorf("%s must not carry another framework hint %q", framework, other)
					}
				}
				return
			}
			if !strings.Contains(contextPrompt, hint) {
				t.Errorf("expected the hint in the context prompt for %s:\n%s", framework, contextPrompt)
			}
			if !strings.Contains(fillPrompt, hint) {
				t.Errorf("expected the hint in the fill prompt for %s:\n%s", framework, fillPrompt)
			}
		})
	}
}

// M06: recommendedLetter compares every candidate against the highest total, not the last best.
func TestSlice26RecommendedComparesAgainstHighestTotal(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.scoringService.totalsBySpecID[designTestSpecID("a")] = 0.90
	harness.scoringService.totalsBySpecID[designTestSpecID("b")] = 0.88
	harness.scoringService.totalsBySpecID[designTestSpecID("c")] = 0.86
	majorReview := func(path string, count int) designmodels.SpecReview {
		review := designTestReview(path, "")
		review.Verdict = designmodels.SpecReviewVerdictFix
		for index := 0; index < count; index++ {
			review.Findings = append(review.Findings, designmodels.SpecReviewFinding{
				ID: "F" + string(rune('1'+index)), Severity: designmodels.SpecReviewSeverityMajor,
				Node: "draft", Problem: "fair", Fix: "fix it", Evidence: "id: draft",
			})
		}
		return review
	}
	harness.reviewService.queuedByPath["variants/a/spec.yaml"] = []designmodels.SpecReview{majorReview("variants/a/spec.yaml", 2)}
	harness.reviewService.queuedByPath["variants/b/spec.yaml"] = []designmodels.SpecReview{majorReview("variants/b/spec.yaml", 1)}
	prompter := &designScriptedPrompter{answer: designmodels.VariantLetterA}

	_, err := harness.newService().RunDesign(context.Background(), 3, prompter)

	requireNoError(t, err, "RunDesign")
	if len(prompter.questions) == 0 || prompter.questions[0].Recommended != designmodels.VariantLetterB {
		t.Errorf("expected b recommended (0.88 with one major, within 0.02 of 0.90), got %+v", prompter.questions)
	}
}

// M07: a block plan with trailing garbage is rejected rather than accepted.
func TestSlice26BlockPlanRejectsTrailingGarbage(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.coreAdapter.replies["context"] = []designCoreReply{{structuredOutput: designTestDefaultBlockPlan + " trailing"}}

	_, err := harness.newService().ProposeVariants(context.Background(), 1)

	if err == nil {
		t.Fatalf("expected trailing garbage after the block plan to be refused")
	}
	if len(harness.coreAdapter.requestsWithKey(designmodels.VariantLetterA)) != 0 {
		t.Errorf("no variant proposal may run after a bad block plan")
	}
}

// M09: a failed save or check of the hand-edit confirmation returns a typed error, not Confirmed.
func TestSlice26HandEditedSpecConfirmationErrorsAreReturned(t *testing.T) {
	t.Run("save failure", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		_, currentHash := slice26HandEditArrangesNewsSpec(t, harness)
		harness.fileStore.writeFailures["design/edited/"+currentHash+".yaml"] = 1
		prompter := &slice26PersonPrompter{answers: []string{"yes"}}

		outcome, err := slice26RepairService(harness).ConfirmHandEditedSpec(context.Background(), prompter)

		var savingError *designerrors.ErrSavingSpec
		if !errors.As(err, &savingError) {
			t.Fatalf("expected ErrSavingSpec, got %v", err)
		}
		if outcome.Confirmed {
			t.Errorf("a failed save must not report Confirmed: %+v", outcome)
		}
	})
	t.Run("exists lookup failure", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		_, currentHash := slice26HandEditArrangesNewsSpec(t, harness)
		harness.fileStore.existsErrors["design/edited/"+currentHash+".yaml"] = fs.ErrPermission
		prompter := &slice26PersonPrompter{answers: []string{"yes"}}

		_, err := slice26RepairService(harness).ConfirmHandEditedSpec(context.Background(), prompter)

		var loadingError *designerrors.ErrLoadingSpec
		if !errors.As(err, &loadingError) {
			t.Fatalf("expected ErrLoadingSpec, got %v", err)
		}
	})
}

// slice26NoFileStoreSpecRepository exposes only SpecRepository, never a FileStore.
type slice26NoFileStoreSpecRepository struct {
	types.SpecRepository
}

// slice26ListFailingSpecRepository fails when asked to list snapshots.
type slice26ListFailingSpecRepository struct {
	types.SpecRepository
}

func (slice26ListFailingSpecRepository) ListSpecFiles(string) ([]string, error) {
	return nil, testutil.ErrDiskFull
}

// M10: snapshot lookup uses the repository and does not depend on a FileStore method.
func TestSlice26HandEditedSpecSnapshotLookupUsesRepository(t *testing.T) {
	harness := newDesignTestHarness(t)
	_, _ = slice26HandEditArrangesNewsSpec(t, harness)
	realRepository := designrepositories.NewSpecRepository(harness.memoryStore)
	harness.specRepositoryOverride = &slice26NoFileStoreSpecRepository{SpecRepository: realRepository}
	prompter := &slice26PersonPrompter{answers: []string{"no"}}

	outcome, err := harness.newService().ConfirmHandEditedSpec(context.Background(), prompter)

	requireNoError(t, err, "ConfirmHandEditedSpec")
	if !outcome.Changed || !strings.Contains(outcome.Diff, "- read_news.settings:") || !strings.Contains(outcome.Diff, "+ read_news.settings:") {
		t.Errorf("expected the diff found through the repository, got %+v", outcome)
	}
}

// M10: a snapshot listing failure returns a typed load error instead of a panic or silent skip.
func TestSlice26HandEditedSpecSnapshotLookupErrorIsReturned(t *testing.T) {
	harness := newDesignTestHarness(t)
	_, _ = slice26HandEditArrangesNewsSpec(t, harness)
	realRepository := designrepositories.NewSpecRepository(harness.memoryStore)
	harness.specRepositoryOverride = slice26ListFailingSpecRepository{SpecRepository: realRepository}
	prompter := &slice26PersonPrompter{answers: []string{"no"}}

	_, err := harness.newService().ConfirmHandEditedSpec(context.Background(), prompter)

	var loadingError *designerrors.ErrLoadingSpec
	if !errors.As(err, &loadingError) {
		t.Fatalf("expected ErrLoadingSpec for a snapshot listing failure, got %v", err)
	}
}

// M02: the typed approval_rule category protects a block on a non-approval node worded without keywords.
func TestSlice26ApprovalCategoryBlockOnNonApprovalNodeCannotBeOverridden(t *testing.T) {
	harness := newDesignTestHarness(t)
	finding := designmodels.SpecReviewFinding{
		ID: "F1", Severity: "block", Category: designmodels.SpecReviewCategoryApprovalRule,
		Node: "draft", Problem: "sends without asking the person", Fix: "ask the person first", Evidence: "id: draft",
	}
	harness.reviewService.queuedByPath["variants/a/spec.yaml"] = []designmodels.SpecReview{
		slice26BlockReview("variants/a/spec.yaml", []designmodels.SpecReviewFinding{finding}),
	}
	prompter := &slice26PersonPrompter{answers: []string{"continue anyway"}}

	_, err := harness.newService().RunDesign(context.Background(), 1, prompter)

	var blockedError *designerrors.ErrDesignBlockedByReview
	if !errors.As(err, &blockedError) || !strings.Contains(blockedError.Summary, "cannot be overridden") {
		t.Fatalf("expected the approval_rule category to refuse an override, got %v", err)
	}
	for _, question := range prompter.questions {
		if question.ID == "design.review_block_override" {
			t.Errorf("the approval_rule block must not ask for an override")
		}
	}
}

// M02: wording that mentions approval does not make a non-approval finding unoverridable.
func TestSlice26NonApprovalCategoryIsOverridableDespiteApprovalWords(t *testing.T) {
	harness := newDesignTestHarness(t)
	finding := designmodels.SpecReviewFinding{
		ID: "F1", Severity: "block", Category: designmodels.SpecReviewCategoryCorrectness,
		Node: "draft", Problem: "approval reminder text is unclear", Fix: "clarify it", Evidence: "id: draft",
	}
	harness.reviewService.queuedByPath["variants/a/spec.yaml"] = []designmodels.SpecReview{
		slice26BlockReview("variants/a/spec.yaml", []designmodels.SpecReviewFinding{finding}),
	}
	prompter := &slice26PersonPrompter{answers: []string{"the wording is fine", "accept"}}

	outcome, err := harness.newService().RunDesign(context.Background(), 1, prompter)

	requireNoError(t, err, "RunDesign override non-approval finding")
	if outcome.Picked != designmodels.VariantLetterA || outcome.Variants[0].Review.OverrideReason != "the wording is fine" {
		t.Errorf("expected a non-approval category to be overridable, got %+v", outcome)
	}
}
