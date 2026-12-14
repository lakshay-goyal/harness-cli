package bench_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/testutil"
)

// recipePromotionScriptedPrompter answers by question id, records every question, and can fail on chosen ids.
type recipePromotionScriptedPrompter struct {
	answers   map[string]string
	failures  map[string]error
	questions []sharedmodels.Question
}

// Ask records the question; a missing script entry gives the default, like the answer file prompter.
func (prompter *recipePromotionScriptedPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	if failure, found := prompter.failures[question.ID]; found {
		return sharedmodels.Answer{}, failure
	}
	if value, found := prompter.answers[question.ID]; found {
		return sharedmodels.Answer{QuestionID: question.ID, Values: []string{value}}, nil
	}
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{question.Default}, UsedDefault: true}, nil
}

// recipePromotionFailingProposalRepository wraps a real repository and fails the chosen calls with a disk-full error.
type recipePromotionFailingProposalRepository struct {
	types.ProposalRepository
	failApprovedSave bool
	failProposalSave bool
}

// SaveApprovedRecipe fails when asked to, else saves.
func (repository *recipePromotionFailingProposalRepository) SaveApprovedRecipe(proposalID string, recipe *intakemodels.Recipe) error {
	if repository.failApprovedSave {
		return testutil.ErrDiskFull
	}
	return repository.ProposalRepository.SaveApprovedRecipe(proposalID, recipe)
}

// SaveRecipeProposal fails when asked to, else saves.
func (repository *recipePromotionFailingProposalRepository) SaveRecipeProposal(proposal *benchmodels.RecipeProposal) error {
	if repository.failProposalSave {
		return testutil.ErrDiskFull
	}
	return repository.ProposalRepository.SaveRecipeProposal(proposal)
}

// recipePromotionPendingProposal seeds a pending proposal for the current library hash of a recipe and returns it.
func recipePromotionPendingProposal(harness *recipePromotionHarness, recipeID string, targetVersion string) benchmodels.RecipeProposal {
	proposal := recipePromotionProposal(recipeID, targetVersion, benchmodels.ProposalStatusPending, harness.library(recipeID).ContentHash)
	proposal.Additions = append(proposal.Additions, benchmodels.ProposedAddition{
		Signature: bench.ClaimSignature("known limit of " + proposal.ID),
		Target:    benchmodels.ProposalTargetKnownLimits,
		Text:      "Known limit of " + proposal.ID + ".",
		Level:     researchmodels.ClaimLevelShould,
		Facet:     researchmodels.ClaimFacetPlatform,
		RunCount:  3,
		Projects:  []string{"/work/p1", "/work/p2", "/work/p3"},
	})
	harness.saveProposal(proposal)
	return proposal
}

// recipePromotionReview runs ReviewProposals with a background context.
func recipePromotionReview(harness *recipePromotionHarness, prompter *recipePromotionScriptedPrompter) ([]benchmodels.ProposalDecision, error) {
	return harness.service.ReviewProposals(context.Background(), prompter)
}

// T26 (R15, R16, E45): one single_choice question per pending proposal; approve writes the new recipe version, then saves approved.
func TestReviewProposalsApproveWritesTheNewRecipeVersionThenMarksApproved(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	proposal := recipePromotionPendingProposal(harness, recipePromotionRecipeID, "v1.1.0")
	prompter := &recipePromotionScriptedPrompter{answers: map[string]string{"promote:" + proposal.ID: benchmodels.ProposalAnswerApprove}}

	decisions, err := recipePromotionReview(harness, prompter)

	if err != nil {
		t.Fatalf("ReviewProposals failed: %v", err)
	}
	if len(prompter.questions) != 1 {
		t.Fatalf("expected one question, got %d", len(prompter.questions))
	}
	question := prompter.questions[0]
	optionValues := []string{}
	for _, option := range question.Options {
		optionValues = append(optionValues, option.Value)
	}
	location := harness.proposalRepository.ProposalLocation(proposal.ID)
	if question.ID != "promote:"+proposal.ID || question.Kind != sharedmodels.QuestionKindSingleChoice || question.Default != benchmodels.ProposalAnswerLater ||
		strings.Join(optionValues, ",") != "approve,reject,later" {
		t.Errorf("unexpected question: %+v", question)
	}
	if !strings.Contains(question.Why, "Proposal file: "+location+"\n") || !strings.Contains(question.Why, benchrepositories.RenderProposalDiff(proposal)) {
		t.Errorf("expected the file location and the diff in Why, got %q", question.Why)
	}
	recipeLocation := harness.proposalRepository.ApprovedRecipeLocation(proposal.ID)
	if len(decisions) != 1 || decisions[0].ProposalID != proposal.ID || decisions[0].Status != benchmodels.ProposalStatusApproved || decisions[0].RecipeLocation != recipeLocation {
		t.Errorf("unexpected decisions: %+v", decisions)
	}
	saved := harness.listProposals(recipePromotionRecipeID)[0]
	if saved.Status != benchmodels.ProposalStatusApproved || saved.DecidedAt == nil || !saved.DecidedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected the proposal approved with DecidedAt, got %+v", saved)
	}
	recipeBytes := harness.currentFileBytes("proposals/recipes/social/x-posting/v1.1.0/RECIPE.md")
	library := harness.library(recipePromotionRecipeID)
	files := fstest.MapFS{"recipes/social/x-posting/RECIPE.md": &fstest.MapFile{Data: recipeBytes}}
	approved, err := intakerepositories.NewRecipeRepository(files, "recipes").FindRecipe(recipePromotionRecipeID)
	if err != nil || approved == nil {
		t.Fatalf("the new RECIPE.md is not readable: %v", err)
	}
	if approved.Version != "v1.1.0" || approved.Body != library.Body ||
		len(approved.Checklist) != len(library.Checklist)+1 || approved.Checklist[len(approved.Checklist)-1] != proposal.Additions[0].Text ||
		len(approved.KnownLimits) != len(library.KnownLimits)+1 || approved.KnownLimits[len(approved.KnownLimits)-1] != proposal.Additions[1].Text {
		t.Errorf("unexpected approved recipe: version %s, checklist %v, known limits %v", approved.Version, approved.Checklist, approved.KnownLimits)
	}
}

// T52 (R15): questions come in recipe id order, then target version order.
func TestReviewProposalsAsksInRecipeThenVersionOrder(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	recipePromotionPendingProposal(harness, recipePromotionRecipeID, "v1.2.0")
	recipePromotionPendingProposal(harness, recipePromotionRecipeID, "v1.1.0")
	recipePromotionPendingProposal(harness, recipePromotionOtherRecipeID, "v1.1.0")
	prompter := &recipePromotionScriptedPrompter{}

	decisions, err := recipePromotionReview(harness, prompter)

	if err != nil {
		t.Fatalf("ReviewProposals failed: %v", err)
	}
	askedIDs := []string{}
	for _, question := range prompter.questions {
		askedIDs = append(askedIDs, question.ID)
	}
	expected := "promote:email/lead-follow-up/v1.1.0,promote:social/x-posting/v1.1.0,promote:social/x-posting/v1.2.0"
	if strings.Join(askedIDs, ",") != expected {
		t.Errorf("expected order %s, got %v", expected, askedIDs)
	}
	if len(decisions) != 3 {
		t.Errorf("expected one decision per question, got %+v", decisions)
	}
}

// T27 (R17, E17, E49): reject asks a free_text reason (default "rejected by reviewer") and saves it with DecidedAt.
func TestReviewProposalsRejectSavesTheReason(t *testing.T) {
	testCases := []struct {
		name           string
		reasonAnswer   map[string]string
		expectedReason string
	}{
		{"given reason", map[string]string{"reject_reason:social/x-posting/v1.1.0": "too vague: see \"notes\" # 1\n---\nsecond line"}, "too vague: see \"notes\" # 1\n---\nsecond line"},
		{"default reason", nil, bench.DefaultRejectReason},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newRecipePromotionHarness(t)
			proposal := recipePromotionPendingProposal(harness, recipePromotionRecipeID, "v1.1.0")
			answers := map[string]string{"promote:" + proposal.ID: benchmodels.ProposalAnswerReject}
			for key, value := range testCase.reasonAnswer {
				answers[key] = value
			}
			prompter := &recipePromotionScriptedPrompter{answers: answers}

			decisions, err := recipePromotionReview(harness, prompter)

			if err != nil {
				t.Fatalf("ReviewProposals failed: %v", err)
			}
			if len(prompter.questions) != 2 || prompter.questions[1].ID != "reject_reason:"+proposal.ID ||
				prompter.questions[1].Kind != sharedmodels.QuestionKindFreeText || prompter.questions[1].Default != bench.DefaultRejectReason {
				t.Fatalf("expected a free_text reason question with the default, got %+v", prompter.questions)
			}
			saved := harness.listProposals(recipePromotionRecipeID)[0]
			if saved.Status != benchmodels.ProposalStatusRejected || saved.RejectReason != testCase.expectedReason || saved.DecidedAt == nil || !saved.DecidedAt.Equal(testutil.FixedTime) {
				t.Errorf("unexpected saved proposal: %+v", saved)
			}
			if len(decisions) != 1 || decisions[0].Status != benchmodels.ProposalStatusRejected || decisions[0].RecipeLocation != "" {
				t.Errorf("unexpected decisions: %+v", decisions)
			}
			if harness.currentFileBytes("proposals/recipes/social/x-posting/v1.1.0/RECIPE.md") != nil {
				t.Errorf("a rejected proposal must not write a recipe file")
			}
		})
	}
}

// T28 (R18, E16): later, or no entry in the answers, leaves the proposal file unchanged and writes no recipe.
func TestReviewProposalsLaterLeavesEveryFileUnchanged(t *testing.T) {
	for _, answers := range []map[string]string{nil, {"promote:social/x-posting/v1.1.0": benchmodels.ProposalAnswerLater}} {
		harness := newRecipePromotionHarness(t)
		proposal := recipePromotionPendingProposal(harness, recipePromotionRecipeID, "v1.1.0")
		path := "proposals/recipes/social/x-posting/v1.1.0.md"
		before := harness.currentFileBytes(path)

		decisions, err := recipePromotionReview(harness, &recipePromotionScriptedPrompter{answers: answers})

		if err != nil {
			t.Fatalf("ReviewProposals failed: %v", err)
		}
		if !bytes.Equal(before, harness.currentFileBytes(path)) || len(harness.writes) != 0 {
			t.Errorf("expected nothing written, got %v", harness.writes)
		}
		if len(decisions) != 1 || decisions[0].ProposalID != proposal.ID || decisions[0].Status != benchmodels.ProposalStatusPending || decisions[0].RecipeLocation != "" {
			t.Errorf("expected one pending decision, got %+v", decisions)
		}
	}
}

// T29 (R19): a pending proposal whose base hash no longer matches is not asked about; it is marked stale and no recipe is written.
func TestReviewProposalsMarksProposalsForAChangedRecipeStaleWithoutAsking(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	harness.saveProposal(recipePromotionProposal(recipePromotionRecipeID, "v1.1.0", benchmodels.ProposalStatusPending, strings.Repeat("b", 64)))
	prompter := &recipePromotionScriptedPrompter{}

	decisions, err := recipePromotionReview(harness, prompter)

	if err != nil {
		t.Fatalf("ReviewProposals failed: %v", err)
	}
	if len(prompter.questions) != 0 {
		t.Errorf("expected no question, got %+v", prompter.questions)
	}
	saved := harness.listProposals(recipePromotionRecipeID)[0]
	if saved.Status != benchmodels.ProposalStatusStale || saved.DecidedAt == nil {
		t.Errorf("expected stale with DecidedAt, got %+v", saved)
	}
	if len(decisions) != 1 || decisions[0].Status != benchmodels.ProposalStatusStale || harness.currentFileBytes("proposals/recipes/social/x-posting/v1.1.0/RECIPE.md") != nil {
		t.Errorf("unexpected decisions %+v or a recipe file was written", decisions)
	}
}

// T53 (R15, E36, E37): proposals that are already approved, rejected or stale are not asked about again.
func TestReviewProposalsDoesNotAskAboutDecidedProposals(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	hash := harness.library(recipePromotionRecipeID).ContentHash
	harness.saveProposal(recipePromotionProposal(recipePromotionRecipeID, "v1.1.0", benchmodels.ProposalStatusApproved, hash))
	harness.saveProposal(recipePromotionProposal(recipePromotionRecipeID, "v1.2.0", benchmodels.ProposalStatusRejected, hash))
	harness.saveProposal(recipePromotionProposal(recipePromotionRecipeID, "v1.3.0", benchmodels.ProposalStatusStale, strings.Repeat("b", 64)))
	prompter := &recipePromotionScriptedPrompter{answers: map[string]string{"promote:social/x-posting/v1.1.0": benchmodels.ProposalAnswerApprove}}

	decisions, err := recipePromotionReview(harness, prompter)

	if err != nil || len(prompter.questions) != 0 || len(decisions) != 0 || len(harness.writes) != 0 {
		t.Errorf("expected no question, decision or write, got %+v, %+v, %v and %v", prompter.questions, decisions, harness.writes, err)
	}
}

// T30 (R20, E18): a prompter error stops the review and is returned unchanged; earlier decisions stay saved.
func TestReviewProposalsReturnsPrompterErrorAndKeepsEarlierDecisions(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	first := recipePromotionPendingProposal(harness, recipePromotionOtherRecipeID, "v1.1.0")
	second := recipePromotionPendingProposal(harness, recipePromotionRecipeID, "v1.1.0")
	closedError := sharederrors.NewErrPromptInputClosed("promote:" + second.ID)
	prompter := &recipePromotionScriptedPrompter{
		answers:  map[string]string{"promote:" + first.ID: benchmodels.ProposalAnswerApprove},
		failures: map[string]error{"promote:" + second.ID: closedError},
	}

	_, err := recipePromotionReview(harness, prompter)

	if !errors.Is(err, closedError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled {
		t.Fatalf("expected the prompter error unchanged (exit 10), got %v", err)
	}
	firstSaved := harness.listProposals(recipePromotionOtherRecipeID)[0]
	secondSaved := harness.listProposals(recipePromotionRecipeID)[0]
	if firstSaved.Status != benchmodels.ProposalStatusApproved || secondSaved.Status != benchmodels.ProposalStatusPending {
		t.Errorf("expected first approved and second pending, got %s and %s", firstSaved.Status, secondSaved.Status)
	}
}

// T54 (R17, R20, E51): when the reason question fails after reject, the error is returned unchanged and the proposal stays pending.
func TestReviewProposalsKeepsTheProposalPendingWhenTheReasonQuestionFails(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	proposal := recipePromotionPendingProposal(harness, recipePromotionRecipeID, "v1.1.0")
	closedError := sharederrors.NewErrPromptInputClosed("reject_reason:" + proposal.ID)
	prompter := &recipePromotionScriptedPrompter{
		answers:  map[string]string{"promote:" + proposal.ID: benchmodels.ProposalAnswerReject},
		failures: map[string]error{"reject_reason:" + proposal.ID: closedError},
	}

	_, err := recipePromotionReview(harness, prompter)

	if !errors.Is(err, closedError) {
		t.Errorf("expected the prompter error unchanged, got %v", err)
	}
	if harness.listProposals(recipePromotionRecipeID)[0].Status != benchmodels.ProposalStatusPending || len(harness.writes) != 0 {
		t.Errorf("expected the proposal pending and nothing written, got %v", harness.writes)
	}
}

// T31 (R21, E19, E20, E47): a failed recipe save leaves the proposal pending (exit 1, RECIPE.md path in the error);
// a failed proposal save after the recipe was written is exit 1 too, and the next approve rewrites the same recipe bytes.
func TestReviewProposalsLeavesProposalPendingWhenRecipeSaveFails(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	proposal := recipePromotionPendingProposal(harness, recipePromotionRecipeID, "v1.1.0")
	prompter := &recipePromotionScriptedPrompter{answers: map[string]string{"promote:" + proposal.ID: benchmodels.ProposalAnswerApprove}}
	recipePath := "proposals/recipes/social/x-posting/v1.1.0/RECIPE.md"

	failingRecipeSave := &recipePromotionFailingProposalRepository{ProposalRepository: harness.proposalRepository, failApprovedSave: true}
	harness.service = harness.buildService(failingRecipeSave, testutil.FixedClock())
	_, err := recipePromotionReview(harness, prompter)

	var savingError *bencherrors.ErrSavingRecipeProposal
	if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) || !strings.Contains(savingError.Path, "RECIPE.md") || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Fatalf("expected ErrSavingRecipeProposal with the RECIPE.md path and the cause, got %v", err)
	}
	if harness.listProposals(recipePromotionRecipeID)[0].Status != benchmodels.ProposalStatusPending || harness.currentFileBytes(recipePath) != nil {
		t.Errorf("expected the proposal pending and no recipe file")
	}

	failingProposalSave := &recipePromotionFailingProposalRepository{ProposalRepository: harness.proposalRepository, failProposalSave: true}
	harness.service = harness.buildService(failingProposalSave, testutil.FixedClock())
	_, err = recipePromotionReview(harness, prompter)
	if !errors.As(err, &savingError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Fatalf("expected ErrSavingRecipeProposal, got %v", err)
	}
	firstRecipeBytes := harness.currentFileBytes(recipePath)
	if firstRecipeBytes == nil || harness.listProposals(recipePromotionRecipeID)[0].Status != benchmodels.ProposalStatusPending {
		t.Fatalf("expected the recipe written and the proposal still pending")
	}

	harness.service = harness.buildService(harness.proposalRepository, testutil.FixedClock())
	if _, err = recipePromotionReview(harness, prompter); err != nil {
		t.Fatalf("the retry failed: %v", err)
	}
	if !bytes.Equal(firstRecipeBytes, harness.currentFileBytes(recipePath)) || harness.listProposals(recipePromotionRecipeID)[0].Status != benchmodels.ProposalStatusApproved {
		t.Errorf("expected the same recipe bytes and an approved proposal")
	}
}

// T32 (R27): after detect and approve, every write is under proposals/recipes/ of the current Forge folder;
// forge.lock and the other projects' files are untouched.
func TestPromoteRecipesNeverWritesOutsideTheProposalsFolder(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	harness.seedRecurringClaim(recipePromotionRecurringText, researchmodels.ClaimFacetPlatform, recipePromotionSecondDirectory, recipePromotionThirdDirectory)
	lockBefore, lockError := harness.store(recipePromotionCurrentDirectory).MemoryFileStore.ReadFile("forge.lock")
	if lockError != nil {
		t.Fatalf("expected a seeded lock: %v", lockError)
	}
	prompter := &recipePromotionScriptedPrompter{answers: map[string]string{"promote:social/x-posting/v1.1.0": benchmodels.ProposalAnswerApprove}}

	result, err := harness.service.PromoteRecipes(context.Background(), recipePromotionRequest(recipePromotionSecondDirectory, recipePromotionThirdDirectory), prompter)

	if err != nil {
		t.Fatalf("PromoteRecipes failed: %v", err)
	}
	if len(result.CreatedProposals) != 1 || len(result.Decisions) != 1 || result.Decisions[0].Status != benchmodels.ProposalStatusApproved {
		t.Fatalf("expected one created and one approved proposal, got %+v", result)
	}
	if len(harness.writes) == 0 {
		t.Fatalf("expected writes")
	}
	expectedStore := recipePromotionCurrentDirectory + "/.forge::" + recipePromotionProposalsPrefix
	for _, write := range harness.writes {
		if !strings.HasPrefix(write, expectedStore) {
			t.Errorf("unexpected write %s", write)
		}
	}
	lockAfter, _ := harness.store(recipePromotionCurrentDirectory).MemoryFileStore.ReadFile("forge.lock")
	if !bytes.Equal(lockBefore, lockAfter) {
		t.Errorf("forge.lock changed")
	}
}

// T33 (R28, R10, D11): one info line per save, decision and stale mark with the proposal id and the new status, and no claim text.
func TestRecipePromotionLogsStatusChangesWithoutClaimText(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	harness.seedRecurringClaim(recipePromotionRecurringText, researchmodels.ClaimFacetPlatform, recipePromotionSecondDirectory, recipePromotionThirdDirectory)
	prompter := &recipePromotionScriptedPrompter{answers: map[string]string{"promote:social/x-posting/v1.1.0": benchmodels.ProposalAnswerApprove}}

	if _, err := harness.service.PromoteRecipes(context.Background(), recipePromotionRequest(recipePromotionSecondDirectory, recipePromotionThirdDirectory), prompter); err != nil {
		t.Fatalf("PromoteRecipes failed: %v", err)
	}

	lines := recipePromotionLogLinesWith(t, harness.logBuffer, "social/x-posting/v1.1.0")
	if len(lines) != 2 || lines[0]["level"] != "INFO" || lines[1]["level"] != "INFO" {
		t.Fatalf("expected two info lines (saved, approved), got %v", lines)
	}
	if !strings.Contains(recipePromotionJoinValues(lines[0]), benchmodels.ProposalStatusPending) || !strings.Contains(recipePromotionJoinValues(lines[1]), benchmodels.ProposalStatusApproved) {
		t.Errorf("expected the statuses pending then approved, got %v", lines)
	}
	if strings.Contains(harness.logBuffer.String(), "free tier") {
		t.Errorf("the log must not hold claim text")
	}

	staleHarness := newRecipePromotionHarness(t)
	staleHarness.saveProposal(recipePromotionProposal(recipePromotionRecipeID, "v1.1.0", benchmodels.ProposalStatusPending, strings.Repeat("b", 64)))
	staleHarness.seedProject(recipePromotionCurrentDirectory, recipePromotionRecipeID)
	if _, err := staleHarness.detect(recipePromotionRequest()); err != nil {
		t.Fatalf("detect failed: %v", err)
	}
	staleLines := recipePromotionLogLinesWith(t, staleHarness.logBuffer, "social/x-posting/v1.1.0")
	if len(staleLines) != 1 || !strings.Contains(recipePromotionJoinValues(staleLines[0]), benchmodels.ProposalStatusStale) {
		t.Errorf("expected one info line for the stale mark, got %v", staleLines)
	}
}

// recipePromotionLogLinesWith decodes the JSON log lines that mention the given text.
func recipePromotionLogLinesWith(t *testing.T, logBuffer *bytes.Buffer, text string) []map[string]any {
	t.Helper()

	lines := []map[string]any{}
	for _, rawLine := range strings.Split(strings.TrimSpace(logBuffer.String()), "\n") {
		if !strings.Contains(rawLine, text) {
			continue
		}
		decoded := map[string]any{}
		if err := json.Unmarshal([]byte(rawLine), &decoded); err != nil {
			t.Fatalf("log line is not JSON: %q", rawLine)
		}
		lines = append(lines, decoded)
	}
	return lines
}

// recipePromotionJoinValues joins every string value of a decoded log line.
func recipePromotionJoinValues(line map[string]any) string {
	values := []string{}
	for _, value := range line {
		if text, isText := value.(string); isText {
			values = append(values, text)
		}
	}
	return strings.Join(values, " ")
}

// T57 (R24, E59): a cancelled context stops the review before the first question and returns context.Canceled unchanged.
func TestReviewProposalsStopsWhenTheContextIsCancelled(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	recipePromotionPendingProposal(harness, recipePromotionRecipeID, "v1.1.0")
	prompter := &recipePromotionScriptedPrompter{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := harness.service.ReviewProposals(ctx, prompter)

	if !errors.Is(err, context.Canceled) || len(prompter.questions) != 0 || len(harness.writes) != 0 {
		t.Errorf("expected context.Canceled, no question and no write, got %v, %v and %v", err, prompter.questions, harness.writes)
	}
}

// T58 (E21): a broken proposal file stops detection and review with ErrRecipeProposalInvalid (exit 1).
func TestPromotionStopsOnABrokenProposalFile(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	harness.seedProject(recipePromotionCurrentDirectory, recipePromotionRecipeID)
	if err := harness.store(recipePromotionCurrentDirectory+"/.forge").MemoryFileStore.WriteFile("proposals/recipes/social/x-posting/v1.1.0.md", []byte("---\nstatus: done\n---\n")); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}

	_, detectError := harness.detect(recipePromotionRequest())
	_, reviewError := recipePromotionReview(harness, &recipePromotionScriptedPrompter{})

	for _, err := range []error{detectError, reviewError} {
		var invalidError *bencherrors.ErrRecipeProposalInvalid
		if !errors.As(err, &invalidError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected ErrRecipeProposalInvalid, got %v", err)
			continue
		}
		// Not double-wrapped: the invalid-file error keeps its own code and message.
		if invalidError.ErrorCode() != "recipe_proposal_invalid" || strings.Contains(err.Error(), "could not read recipe proposals") {
			t.Errorf("expected the plain ErrRecipeProposalInvalid, got code %q and message %q", invalidError.ErrorCode(), err.Error())
		}
	}
}
