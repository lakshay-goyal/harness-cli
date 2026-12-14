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
			if !strings.Contains(err.Error(), ".forge/answers.json") {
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
