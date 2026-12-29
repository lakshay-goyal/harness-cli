package intake_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// 013 HE-1: the agent wraps the answer file twice before the intake gets it. The answers that intake never asks for still
// reach the contract.
func TestAnswerFileReachesTheIntakeThroughTheWrappersOfTheAgent(t *testing.T) {
	answersPath := filepath.Join(t.TempDir(), "answers.json")
	answers := `{"schema_version":1,"answers":{"autonomy":"L1","accounts":"Notion","schedule":"daily 07:00","outputs":"a Notion page",
		"inputs":"none","budget":"$1 per month","owner_timezone":"Asia/Tokyo"}}`
	if err := os.WriteFile(answersPath, []byte(answers), 0o600); err != nil {
		t.Fatal(err)
	}
	answerFile, err := prompteradapters.NewAnswerFilePrompter(answersPath)
	if err != nil {
		t.Fatal(err)
	}
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger(), testutil.FixedClock())
	prompter := prompteradapters.NewWaitingEventPrompter(answerFile, &testutil.RecordingEventSink{}, func() string { return "run" }, testutil.FixedClock())
	prompter = shared.NewConfigPrompter(prompter, configService, testutil.DiscardLogger())
	harness := newTestIntakeService(t, intakeTestOptions{})

	_, err = harness.service.RunIntake(context.Background(), requests.IntakeRequest{
		Goal: intakeTestGoal, AnswersFlagGiven: true, AnswersPath: prompteradapters.AnswerFilePath(prompter)}, prompter)

	if err != nil && !errors.As(err, new(*intakeerrors.ErrIntakeDraftIncomplete)) {
		t.Fatalf("expected a draft, got %v", err)
	}
	saved := harness.savedIntent(t)
	if saved.Budget.LLMUSDPerMonth != 1 || saved.OwnerTimezone != "Asia/Tokyo" {
		t.Errorf("budget = %v, timezone = %q; want the values of the file", saved.Budget.LLMUSDPerMonth, saved.OwnerTimezone)
	}
}
