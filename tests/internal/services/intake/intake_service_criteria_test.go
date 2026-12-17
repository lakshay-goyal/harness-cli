package intake_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/requests"
)

// intakeSavedCriteria is the saved criteria as compact "id|check|rubric|text" lines.
func intakeSavedCriteria(intent *intakemodels.IntentContract) []string {
	lines := []string{}
	for _, criterion := range intent.SuccessCriteria {
		lines = append(lines, criterion.ID+"|"+criterion.Check+"|"+criterion.Rubric+"|"+criterion.Text)
	}
	return lines
}

// intakeCriteriaGoal is a goal that quotes every criterion of the criteria drafting tests, so evidence matches.
const intakeCriteriaGoal = "Post my content calendar to X every day at 9am: " +
	"At most 3 posts are published per day; At most 1 posts are published per day; At most 2 posts are published per day; " +
	"At most 4 posts are published per day; At most 5 posts are published per day; At most 6 posts are published per day; " +
	"At most 7 posts are published per day; At most 8 posts are published per day; At most 9 posts are published per day; " +
	"Each post matches the brand tone rubric; posts are engaging; Posts go out between 09:00 and 09:05"

// T23 (R22, §4.7): accepted criteria are renumbered SC1…SCn in order, at most 8 are kept, a judge without rubric is dropped.
func TestRunIntakeDraftsCriteriaAndRenumbersThem(t *testing.T) {
	t.Run("renumbered and judge without rubric dropped", func(t *testing.T) {
		harness := newTestIntakeService(t, intakeTestOptions{})
		harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
			intakeTestCriterion{ID: "SC7", Text: intakeTestGoodCriterion, Check: "deterministic", Evidence: intakeTestGoodCriterion},
			intakeTestCriterion{ID: "SC3", Text: "Each post matches the brand tone rubric", Check: "judge", Rubric: "", Evidence: "Each post matches the brand tone rubric"},
			intakeTestCriterion{ID: "SC9", Text: "Posts go out between 09:00 and 09:05", Check: "simulated-clock", Evidence: "Posts go out between 09:00 and 09:05"},
		)))

		_, err := harness.runIntake(requests.IntakeRequest{Goal: intakeCriteriaGoal})

		requireNoError(t, err, "RunIntake")
		expected := []string{
			"SC1|deterministic||" + intakeTestGoodCriterion,
			"SC2|simulated-clock||Posts go out between 09:00 and 09:05",
		}
		if saved := intakeSavedCriteria(harness.savedIntent(t)); !reflect.DeepEqual(saved, expected) {
			t.Errorf("expected %v, got %v", expected, saved)
		}
	})

	t.Run("nine returned, eight kept", func(t *testing.T) {
		harness := newTestIntakeService(t, intakeTestOptions{})
		criteria := []intakeTestCriterion{}
		for number := 1; number <= 9; number++ {
			text := fmt.Sprintf("At most %d posts are published per day", number)
			criteria = append(criteria, intakeTestCriterion{ID: fmt.Sprintf("SC%d", number), Text: text, Check: "deterministic", Evidence: text})
		}
		harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(criteria...)))

		_, err := harness.runIntake(requests.IntakeRequest{Goal: intakeCriteriaGoal})

		requireNoError(t, err, "RunIntake")
		saved := harness.savedIntent(t).SuccessCriteria
		if len(saved) != 8 {
			t.Fatalf("expected 8 criteria, got %d", len(saved))
		}
		if saved[7].ID != "SC8" || saved[7].Text != "At most 8 posts are published per day" {
			t.Errorf("expected the first 8 in order, got last %+v", saved[7])
		}
	})
}

// T24 (R23, §4.7): an untestable criterion is rewritten; only untestable ids are sent; a foreign id is ignored.
func TestRunIntakeRewritesVagueCriteriaUntilTestable(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: intakeTestGoodCriterion, Check: "deterministic", Evidence: intakeTestGoodCriterion},
		intakeTestCriterion{ID: "SC2", Text: "posts are engaging", Check: "deterministic", Evidence: "posts are engaging"},
	)))
	harness.core.script(intakeTestTaskRewrite, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC2", Text: "Each post gets at least 5 likes from readers", Check: "deterministic", Evidence: "At most 5 posts are published per day"},
		intakeTestCriterion{ID: "SC1", Text: "A foreign rewrite that must be ignored", Check: "deterministic", Evidence: intakeTestGoodCriterion},
	)))

	_, err := harness.runIntake(requests.IntakeRequest{Goal: intakeCriteriaGoal})

	requireNoError(t, err, "RunIntake")
	rewriteCalls := harness.core.callsFor(intakeTestTaskRewrite)
	if len(rewriteCalls) != 1 {
		t.Fatalf("expected one rewrite call, got tasks %v", harness.core.tasks)
	}
	criteriaTasks := []string{}
	for _, task := range harness.core.tasks {
		if task != intakeTestTaskPropose && task != "complexity_facts" && task != intakeTestTaskListQuotes {
			criteriaTasks = append(criteriaTasks, task)
		}
	}
	if !reflect.DeepEqual(criteriaTasks, []string{intakeTestTaskDraft, intakeTestTaskRewrite}) {
		t.Errorf("expected the rewrite as the second criteria call, got %v", criteriaTasks)
	}
	rewritePrompt := rewriteCalls[0].Prompt
	if !strings.Contains(rewritePrompt, `"id":"SC2"`) || strings.Contains(rewritePrompt, `"id":"SC1"`) {
		t.Errorf("expected only SC2 sent for rewriting, got %q", rewritePrompt)
	}
	if !strings.Contains(rewritePrompt, "engaging") {
		t.Errorf("expected the reason sent with the criterion, got %q", rewritePrompt)
	}
	expected := []string{
		"SC1|deterministic||" + intakeTestGoodCriterion,
		"SC2|deterministic||Each post gets at least 5 likes from readers",
	}
	if saved := intakeSavedCriteria(harness.savedIntent(t)); !reflect.DeepEqual(saved, expected) {
		t.Errorf("expected %v, got %v", expected, saved)
	}
}

// T25 (R23, R27, E24): a criterion still vague after 3 rewrites leaves a saved draft and ErrIntakeDraftIncomplete.
func TestRunIntakeStillVagueAfterThreeRewritesReturnsDraftIncomplete(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	vagueCriterion := intakeCriteriaJSON(intakeTestCriterion{ID: "SC1", Text: "posts are engaging", Check: "deterministic", Evidence: "posts are engaging"})
	harness.core.script(intakeTestTaskDraft, intakeReply(vagueCriterion))
	harness.core.script(intakeTestTaskRewrite, intakeReply(vagueCriterion))

	intent, err := harness.runIntake(requests.IntakeRequest{Goal: intakeCriteriaGoal})

	incomplete := intakeRequireDraftIncomplete(t, err)
	if rewriteCalls := len(harness.core.callsFor(intakeTestTaskRewrite)); rewriteCalls != 3 {
		t.Errorf("expected exactly 3 rewrite calls, got %d", rewriteCalls)
	}
	if intent == nil {
		t.Fatalf("expected the saved intent returned together with the error")
	}
	expectedProblem := "success_criteria SC1: " + slotEngineVagueReason("engaging")
	if !reflect.DeepEqual(incomplete.Problems, []string{expectedProblem}) {
		t.Errorf("expected problems [%q], got %q", expectedProblem, incomplete.Problems)
	}
	if incomplete.Location != harness.intentRepository.StorageLocation() {
		t.Errorf("expected location %q, got %q", harness.intentRepository.StorageLocation(), incomplete.Location)
	}
	if !strings.Contains(err.Error(), "cannot be signed yet (1 problem(s)): "+expectedProblem) {
		t.Errorf("unexpected message %q", err.Error())
	}
	if saved := harness.savedIntent(t); len(saved.SuccessCriteria) != 1 || saved.SuccessCriteria[0].Text != "posts are engaging" {
		t.Errorf("expected the vague criterion saved, got %+v", saved.SuccessCriteria)
	}
}

// T26 (R24, E25): a failing draft call keeps no criteria, warns, saves the draft and reports the V18 problem.
func TestRunIntakeCriteriaCallFailureKeepsCriteriaAndSavesDraft(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskDraft, intakeCoreReply{err: errors.New("upstream down")})

	_, err := harness.runIntake(intakeTestRequest())

	incomplete := intakeRequireDraftIncomplete(t, err)
	expectedProblem := "success_criteria: at least one success criterion is required"
	if intakeProblemWithPrefix(incomplete.Problems, expectedProblem) == "" {
		t.Errorf("expected the problem %q, got %q", expectedProblem, incomplete.Problems)
	}
	if saved := harness.savedIntent(t); len(saved.SuccessCriteria) != 0 {
		t.Errorf("expected no criteria saved, got %+v", saved.SuccessCriteria)
	}
	if !strings.Contains(harness.logOutput.String(), intakeTestSkippedCallLog) || !strings.Contains(harness.logOutput.String(), "level=WARN") {
		t.Errorf("expected a Warn log, got %q", harness.logOutput.String())
	}
	if len(harness.core.callsFor(intakeTestTaskRewrite)) != 0 {
		t.Errorf("expected no rewrite call without criteria")
	}
}

// T26b (R24, D07, review F06): a criteria answer without a criteria list is undecodable: it is logged
// as a skipped call, no criteria are kept and the draft is saved.
func TestRunIntakeTreatsCriteriaAnswerWithoutCriteriaListAsUndecodable(t *testing.T) {
	testCases := []struct {
		name  string
		reply string
	}{
		{name: "JSON null", reply: `null`},
		{name: "criteria null", reply: `{"criteria":null}`},
		{name: "criteria key missing", reply: `{}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newTestIntakeService(t, intakeTestOptions{})
			harness.core.script(intakeTestTaskDraft, intakeReply(testCase.reply))

			_, err := harness.runIntake(intakeTestRequest())

			_ = intakeRequireDraftIncomplete(t, err)
			if saved := harness.savedIntent(t); len(saved.SuccessCriteria) != 0 {
				t.Errorf("expected no criteria saved, got %+v", saved.SuccessCriteria)
			}
			logText := harness.logOutput.String()
			if !strings.Contains(logText, intakeTestSkippedCallLog) || !strings.Contains(logText, "reason=undecodable_output") {
				t.Errorf("expected a skipped-call warning with reason undecodable_output, got %q", logText)
			}
		})
	}
}

// T63 (§4.7, E-40): criteria with a bad check, rubric or text are dropped; the good ones are kept and renumbered.
func TestRunIntakeDropsCriteriaWithBadRubricOrCheck(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(
		intakeTestCriterion{ID: "SC1", Text: "Tone matches the rubric", Check: "judge", Rubric: "../outside.md", Evidence: "Post my content calendar"},
		intakeTestCriterion{ID: "SC2", Text: "Tone matches the rubric", Check: "judge", Rubric: "/etc/rubric.md", Evidence: "Post my content calendar"},
		intakeTestCriterion{ID: "SC3", Text: "Tone matches the rubric", Check: "judge", Rubric: "Rubrics/Tone.md", Evidence: "Post my content calendar"},
		intakeTestCriterion{ID: "SC4", Text: "At most 3 posts a day", Check: "deterministic", Rubric: "rubrics/tone.md", Evidence: "At most 3 posts are published per day"},
		intakeTestCriterion{ID: "SC5", Text: " \u0007 ", Check: "deterministic", Evidence: "Post my content calendar"},
		intakeTestCriterion{ID: "SC6", Text: strings.Repeat("a", 301), Check: "deterministic", Evidence: "Post my content calendar"},
		intakeTestCriterion{ID: "SC7", Text: "At most 3 posts a day", Check: "eyeball", Evidence: "At most 3 posts are published per day"},
		intakeTestCriterion{ID: "SC8", Text: "Each post matches the brand tone rubric", Check: "judge", Rubric: "rubrics/tone.md", Evidence: "Each post matches the brand tone rubric"},
		intakeTestCriterion{ID: "SC9", Text: intakeTestGoodCriterion, Check: "deterministic", Evidence: intakeTestGoodCriterion},
	)))

	_, err := harness.runIntake(requests.IntakeRequest{Goal: intakeCriteriaGoal})

	requireNoError(t, err, "RunIntake")
	expected := []string{
		"SC1|judge|rubrics/tone.md|Each post matches the brand tone rubric",
		"SC2|deterministic||" + intakeTestGoodCriterion,
	}
	if saved := intakeSavedCriteria(harness.savedIntent(t)); !reflect.DeepEqual(saved, expected) {
		t.Errorf("expected %v, got %v", expected, saved)
	}
}
