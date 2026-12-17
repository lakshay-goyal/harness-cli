package intake_test

import (
	"strings"
	"testing"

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
