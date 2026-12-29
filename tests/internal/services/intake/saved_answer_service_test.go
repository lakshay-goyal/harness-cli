package intake_test

import (
	"errors"
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// newTestSavedAnswerService builds the service on the given store.
func newTestSavedAnswerService(fileStore types.FileStore) types.SavedAnswerService {
	return intake.NewSavedAnswerService(intakerepositories.NewSavedAnswersRepository(fileStore), testutil.DiscardLogger(), testutil.FixedClock())
}

func TestLoadSavedAnswersWithoutAFileReturnsNoAnswers(t *testing.T) {
	service := newTestSavedAnswerService(storage.NewMemoryFileStore())

	answers, err := service.LoadSavedAnswers()

	if err != nil || len(answers.Answers) != 0 || answers.SchemaVersion != intakemodels.CurrentSavedAnswersSchemaVersion {
		t.Fatalf("answers = %+v, err = %v; want an empty list", answers, err)
	}
}

func TestRememberAnswerReplacesTheEarlierAnswerToTheSameSlotOrQuestion(t *testing.T) {
	service := newTestSavedAnswerService(storage.NewMemoryFileStore())
	steps := []intakemodels.SavedAnswer{
		{Slot: "schedule", Question: "When?", Values: []string{"every 2 hours"}},
		{Question: "Which inbox?", Values: []string{"home"}},
		{Slot: "schedule", Question: "How often?", Values: []string{"every hour"}},
		{Question: "which   INBOX?", Values: []string{"work"}},
	}

	for _, step := range steps {
		requireNoError(t, service.RememberAnswer(step), "RememberAnswer")
	}

	answers, err := service.LoadSavedAnswers()
	requireNoError(t, err, "LoadSavedAnswers")
	if len(answers.Answers) != 2 {
		t.Fatalf("answers = %+v, want one per slot or question", answers.Answers)
	}
	if answers.Answers[0].Slot != "schedule" || answers.Answers[0].Values[0] != "every hour" || answers.Answers[0].AnsweredAt == "" {
		t.Errorf("schedule = %+v, want the newest answer with its time", answers.Answers[0])
	}
	if answers.Answers[1].Values[0] != "work" {
		t.Errorf("inbox = %+v, want the newest answer", answers.Answers[1])
	}
}

func TestRememberAnswerNeverWritesAnAnswerThatHoldsAKey(t *testing.T) {
	const key = "xoxb-1234567890-abcdefghijkl"
	testCases := []struct {
		name      string
		answer    intakemodels.SavedAnswer
		wantSaved string
	}{
		{name: "a key in the answer", answer: intakemodels.SavedAnswer{Slot: "accounts", Question: "Which apps?", Values: []string{"Gmail", "send with " + key}}},
		{name: "a key in the question", answer: intakemodels.SavedAnswer{Question: "goal source decision: answer " + key, Values: []string{"goal"}}},
		{name: "a harmless answer to a question that mentions a password", wantSaved: "Gmail, Slack",
			answer: intakemodels.SavedAnswer{Slot: "accounts", Question: "Which apps? Never type a password or key here.", Values: []string{"Gmail, Slack"}}},
		{name: "the name of the variable that holds the password", wantSaved: "SMTP_PASSWORD",
			answer: intakemodels.SavedAnswer{Slot: "accounts", Question: "Which apps?", Values: []string{"Gmail. password: SMTP_PASSWORD in .env"}}},
		{name: "a link to a sheet", wantSaved: "docs.google.com",
			answer: intakemodels.SavedAnswer{Slot: "inputs", Question: "Which source?", Values: []string{"https://docs.google.com/spreadsheets/d/1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms"}}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
			requireNoError(t, harness.savedAnswers.RememberAnswer(intakemodels.SavedAnswer{Slot: "budget", Values: []string{"5"}}), "saving another answer")

			err := harness.savedAnswers.RememberAnswer(testCase.answer)

			requireNoError(t, err, "RememberAnswer")
			savedText := string(harness.fileBytes(t, "config.json"))
			if strings.Contains(savedText, key) {
				t.Errorf("config.json holds the key:\n%s", savedText)
			}
			if !strings.Contains(savedText, testCase.wantSaved) {
				t.Errorf("config.json = %s, want %q saved", savedText, testCase.wantSaved)
			}
		})
	}
}

// The person changed the answer, so the old one must not come back in the next interview.
func TestRememberAnswerWithAKeyDropsTheEarlierAnswerToTheSlot(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	requireNoError(t, harness.savedAnswers.RememberAnswer(intakemodels.SavedAnswer{Slot: "accounts", Values: []string{"Gmail"}}), "saving the first answer")

	err := harness.savedAnswers.RememberAnswer(intakemodels.SavedAnswer{Slot: "accounts", Values: []string{"xoxb-1234567890-abcdefghijkl"}})

	requireNoError(t, err, "RememberAnswer")
	answers, loadError := harness.savedAnswers.LoadSavedAnswers()
	requireNoError(t, loadError, "LoadSavedAnswers")
	if len(answers.Answers) != 0 {
		t.Fatalf("answers = %+v, want none, so the slot is asked again", answers.Answers)
	}
}

// X-3: the same for a question the agent asked again. It has no slot, so its text finds the earlier answer.
func TestRememberAnswerWithAKeyDropsTheEarlierAnswerToTheQuestion(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	for _, answer := range []intakemodels.SavedAnswer{
		{Question: "Which sender should the mail use?", Values: []string{"home"}},
		{Question: "Which inbox?", Values: []string{"work"}},
		{Slot: "budget", Question: "Budget?", Values: []string{"5"}},
	} {
		requireNoError(t, harness.savedAnswers.RememberAnswer(answer), "saving an earlier answer")
	}

	err := harness.savedAnswers.RememberAnswer(intakemodels.SavedAnswer{Question: "which sender  should the mail use?", Values: []string{"xoxb-1234567890-abcdefghijkl"}})

	requireNoError(t, err, "RememberAnswer")
	_, isFound, findError := harness.savedAnswers.FindAnswerToQuestion("Which sender should the mail use?")
	requireNoError(t, findError, "FindAnswerToQuestion")
	if isFound {
		t.Error("the replaced answer came back, want the question asked again")
	}
	answers, loadError := harness.savedAnswers.LoadSavedAnswers()
	requireNoError(t, loadError, "LoadSavedAnswers")
	if len(answers.Answers) != 2 {
		t.Errorf("answers = %+v, want the two other answers kept", answers.Answers)
	}
}

func TestForgetSlotAnswersKeepsOtherSlotsAndAgentQuestions(t *testing.T) {
	service := newTestSavedAnswerService(storage.NewMemoryFileStore())
	for _, answer := range []intakemodels.SavedAnswer{
		{Slot: "schedule", Question: "When?", Values: []string{"every hour"}},
		{Slot: "budget", Question: "Budget?", Values: []string{"2"}},
		{Question: "schedule", Values: []string{"kept: no slot"}},
	} {
		requireNoError(t, service.RememberAnswer(answer), "RememberAnswer")
	}

	err := service.ForgetSlotAnswers([]string{"SCHEDULE"})

	requireNoError(t, err, "ForgetSlotAnswers")
	answers, _ := service.LoadSavedAnswers()
	slots := []string{}
	for _, answer := range answers.Answers {
		slots = append(slots, answer.Slot+"="+answer.Values[0])
	}
	if strings.Join(slots, ";") != "budget=2;=kept: no slot" {
		t.Fatalf("left %v, want budget and the agent question", slots)
	}
}

func TestFindAnswerToQuestionIgnoresCaseAndSpacing(t *testing.T) {
	service := newTestSavedAnswerService(storage.NewMemoryFileStore())
	requireNoError(t, service.RememberAnswer(intakemodels.SavedAnswer{Question: "Which inbox?", Values: []string{"work"}}), "RememberAnswer")

	found, isFound, err := service.FindAnswerToQuestion("  which  INBOX? ")
	_, isOtherFound, otherError := service.FindAnswerToQuestion("Which folder?")
	_, isBlankFound, _ := service.FindAnswerToQuestion("   ")

	if err != nil || otherError != nil || !isFound || found.Values[0] != "work" || isOtherFound || isBlankFound {
		t.Fatalf("found = %+v (%v), other %v, blank %v, errors %v %v", found, isFound, isOtherFound, isBlankFound, err, otherError)
	}
}

func TestSavedAnswerServiceTurnsStorageFailuresIntoSavedAnswersErrors(t *testing.T) {
	brokenStore := storage.NewMemoryFileStore()
	requireNoError(t, brokenStore.WriteFile("answers.json", []byte("not json")), "writing a broken file")
	testCases := []struct {
		name          string
		run           func() error
		wantOperation string
	}{
		{"load a broken file", func() error {
			_, err := newTestSavedAnswerService(brokenStore).LoadSavedAnswers()
			return err
		}, "load"},
		{"find in a broken file", func() error {
			_, _, err := newTestSavedAnswerService(brokenStore).FindAnswerToQuestion("q")
			return err
		}, "load"},
		{"forget in a broken file", func() error {
			return newTestSavedAnswerService(brokenStore).ForgetSlotAnswers([]string{"schedule"})
		}, "load"},
		{"move answers in a broken file", func() error {
			return newTestSavedAnswerService(brokenStore).MoveAnswersToGoal("new goal")
		}, "load"},
		{"save on a full disk", func() error {
			service := newTestSavedAnswerService(intakeAnswersWriteFailingStore{MemoryFileStore: storage.NewMemoryFileStore()})
			return service.RememberAnswer(intakemodels.SavedAnswer{Slot: "schedule", Values: []string{"daily"}})
		}, "save"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := testCase.run()

			var savedAnswersError *intakeerrors.ErrSavedAnswers
			if !errors.As(err, &savedAnswersError) || savedAnswersError.Operation != testCase.wantOperation {
				t.Fatalf("expected ErrSavedAnswers(%s), got %v", testCase.wantOperation, err)
			}
			if !strings.Contains(err.Error(), ".forge/config.json") {
				t.Errorf("error %q does not name the file", err)
			}
		})
	}
}

func TestForgetSlotAnswersWithNoSlotsTouchesNothing(t *testing.T) {
	service := newTestSavedAnswerService(testutil.FailingFileStore{})

	err := service.ForgetSlotAnswers(nil)

	requireNoError(t, err, "ForgetSlotAnswers")
}

func TestMoveAnswersToGoalMovesSlotAnswersAndLeavesAgentQuestions(t *testing.T) {
	service := newTestSavedAnswerService(storage.NewMemoryFileStore())
	requireNoError(t, service.RememberAnswer(intakemodels.SavedAnswer{Slot: "autonomy", Goal: "old goal", Values: []string{"L1"}}), "RememberAnswer")
	requireNoError(t, service.RememberAnswer(intakemodels.SavedAnswer{Question: "Which inbox?", Values: []string{"work"}}), "RememberAnswer")

	err := service.MoveAnswersToGoal("new goal")

	requireNoError(t, err, "MoveAnswersToGoal")
	answers, _ := service.LoadSavedAnswers()
	if answers.Answers[0].Goal != "new goal" || answers.Answers[1].Goal != "" {
		t.Fatalf("answers = %+v, want only the slot answer moved", answers.Answers)
	}
}

func TestMoveAnswersToGoalWritesNothingWhenNoAnswerMoves(t *testing.T) {
	service := newTestSavedAnswerService(intakeAnswersWriteFailingStore{MemoryFileStore: storage.NewMemoryFileStore()})

	err := service.MoveAnswersToGoal("new goal")

	requireNoError(t, err, "MoveAnswersToGoal with nothing to move")
}
