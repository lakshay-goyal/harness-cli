package intake_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/requests"
)

// T3 (S08-035): a judge criterion accepted by intake creates its rubric file so no criterion names a missing file.
func TestRunIntakeCreatesTheRubricOfAnAcceptedJudgeCriterion(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withRubrics: true})
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "Each post matches the brand tone rubric", Check: "judge", Rubric: "rubrics/tone.md", Evidence: "Each post matches the brand tone rubric"},
	)))

	_, err := harness.runIntake(requests.IntakeRequest{Goal: intakeCriteriaGoal})

	requireNoError(t, err, "RunIntake")
	data, readErr := harness.memoryStore.ReadFile("rubrics/tone.md")
	if readErr != nil || !strings.Contains(string(data), "Each post matches the brand tone rubric") {
		t.Fatalf("rubrics/tone.md = %q (%v), want the created rubric", data, readErr)
	}
}

// m1: a draft cancelled during criteria rewriting leaves no rubric file behind.
func TestRunIntakeCancelledDraftLeavesNoRubric(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withRubrics: true})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "Each post matches the brand tone rubric", Check: "judge", Rubric: "rubrics/tone.md", Evidence: "Each post matches the brand tone rubric"},
		intakeTestCriterion{ID: "SC2", Text: "posts are engaging", Check: "deterministic", Evidence: "posts are engaging"},
	)))
	harness.core.cancelOnTask = intakeTestTaskRewrite
	harness.core.cancelFunction = cancel

	_, err := harness.service.RunIntake(ctx, requests.IntakeRequest{Goal: intakeCriteriaGoal}, harness.prompter)

	var cancelled *intakeerrors.ErrIntakeCancelled
	if !errors.As(err, &cancelled) {
		t.Fatalf("expected ErrIntakeCancelled, got %v", err)
	}
	if exists, existsErr := harness.memoryStore.FileExists("rubrics/tone.md"); existsErr != nil || exists {
		t.Fatalf("rubrics/tone.md exists = %v (%v), want no rubric for a cancelled draft", exists, existsErr)
	}
}
