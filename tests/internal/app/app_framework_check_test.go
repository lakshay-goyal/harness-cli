package app_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	app "harness_cli/internal/app"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// saveContractForN8n saves a contract signed for n8n in the store, with the framework in config.json given.
func saveContractForN8n(t *testing.T, forgeStore types.FileStore, configFramework string) {
	t.Helper()

	intentRepository := intakerepositories.NewIntentRepository(forgeStore)
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted}
	contentHash, err := intake.NewIntentService(intentRepository, testutil.DiscardLogger()).IntentHash(intent)
	if err != nil {
		t.Fatalf("could not hash the intent: %v", err)
	}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC), ContentHash: contentHash}
	if err := intentRepository.SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
	configText := `{"schema_version":1,"framework":"` + configFramework + `","answers":[],"decisions":[]}`
	if err := forgeStore.WriteFile("config.json", []byte(configText)); err != nil {
		t.Fatalf("could not save config.json: %v", err)
	}
}

// m1: the real App gives every step that can work on a signed contract the framework check. Nothing else was
// made in this project, so a step without the check fails with another error.
func TestTheLiveAppChecksTheFrameworkInEveryStep(t *testing.T) {
	forgeStore := storage.NewMemoryFileStore()
	saveContractForN8n(t, forgeStore, "crewai")
	application, err := app.NewApplication(types.Config{ForgeDirectory: filepath.Join(t.TempDir(), ".forge")}, forgeStore, storage.NewMemoryFileStore(), testutil.DiscardLogger(), nil, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the application: %v", err)
	}
	steps := map[string]func() error{
		"start a stage": func() error { return application.PhaseService.StartPhase(sharedmodels.PhaseResearch) },
		"gaps --refresh": func() error {
			_, gapsError := application.GapService.LoadOrAnalyzeGaps(context.Background(), true)
			return gapsError
		},
		"gaps decide": func() error { return application.GapService.DecideGaps(nil) },
	}
	for name, runStep := range steps {
		t.Run(name, func(t *testing.T) {
			var mismatchError *sharederrors.ErrFrameworkMismatch
			if stepError := runStep(); !errors.As(stepError, &mismatchError) {
				t.Errorf("err = %v, want the framework mismatch", stepError)
			}
		})
	}
}

// chatPerson is a person at the chat: it says so and answers every question with no, and keeps the questions.
type chatPerson struct{ questions []sharedmodels.Question }

func (person *chatPerson) AsksPerson() bool { return true }

func (person *chatPerson) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	person.questions = append(person.questions, question)
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{sharedmodels.ConfirmAnswerNo}}, nil
}

// F04: the chat's stage tools are wired to the same check, and a person at the chat is asked. A toolbox built without
// the check would give framework_check_missing here.
func TestTheLiveChatToolsAskThePersonAboutAChangedFramework(t *testing.T) {
	forgeStore := storage.NewMemoryFileStore()
	saveContractForN8n(t, forgeStore, "crewai")
	application, err := app.NewApplication(types.Config{ForgeDirectory: filepath.Join(t.TempDir(), ".forge")}, forgeStore, storage.NewMemoryFileStore(), testutil.DiscardLogger(), nil, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the application: %v", err)
	}
	person := &chatPerson{}

	result := application.AgentToolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "run_research"}, person)

	if !result.IsError || !strings.Contains(result.Text, sharederrors.NewErrFrameworkMismatch("n8n", "crewai").Error()) {
		t.Errorf("result = %+v, want the framework mismatch", result)
	}
	if len(person.questions) != 1 || person.questions[0].ID != intake.FrameworkChangeQuestionID {
		t.Errorf("questions = %+v, want the one framework question", person.questions)
	}
}

// R04: the real App wires the login to the one framework rule. A contract signed for n8n, no config.json and old
// credentials that say python: the login answers n8n, and asking changed no file.
func TestTheLiveLoginFindsTheSignedFrameworkBeforeAnOldCredentialsCopy(t *testing.T) {
	forgeStore := storage.NewMemoryFileStore()
	saveContractForN8n(t, forgeStore, "n8n")
	if err := forgeStore.DeleteFile("config.json"); err != nil {
		t.Fatal(err)
	}
	oldCredentials := testutil.LoggedInCredentials()
	oldCredentials.Framework = "python"
	if err := sharedrepositories.NewCredentialsRepository(storage.AsSecretFileStore(forgeStore)).SaveCredentials(oldCredentials); err != nil {
		t.Fatal(err)
	}
	application, err := app.NewApplication(types.Config{ForgeDirectory: filepath.Join(t.TempDir(), ".forge")}, forgeStore, storage.NewMemoryFileStore(), testutil.DiscardLogger(), nil, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the application: %v", err)
	}

	framework, isFixed := application.LoginService.FixedFramework()

	if !isFixed || framework != "n8n" {
		t.Errorf("framework = %q fixed = %v, want the signed n8n", framework, isFixed)
	}
	if exists, _ := forgeStore.FileExists("config.json"); exists {
		t.Error("asking for the framework wrote config.json")
	}
}

// M4: the real App's finder also reads the credentials.json copy. No contract, no config.json, an old credentials copy
// python: the login answers python from an old copy, and asking changed no file.
func TestTheLiveLoginFindsAnOldCredentialsCopyWithoutAContract(t *testing.T) {
	forgeStore := storage.NewMemoryFileStore()
	oldCredentials := testutil.LoggedInCredentials()
	oldCredentials.Framework = "python"
	if err := sharedrepositories.NewCredentialsRepository(storage.AsSecretFileStore(forgeStore)).SaveCredentials(oldCredentials); err != nil {
		t.Fatal(err)
	}
	application, err := app.NewApplication(types.Config{ForgeDirectory: filepath.Join(t.TempDir(), ".forge")}, forgeStore, storage.NewMemoryFileStore(), testutil.DiscardLogger(), nil, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the application: %v", err)
	}

	framework, isFixed := application.LoginService.FixedFramework()

	if !isFixed || framework != "python" {
		t.Errorf("framework = %q fixed = %v, want python from the old credentials copy", framework, isFixed)
	}
	if exists, _ := forgeStore.FileExists("config.json"); exists {
		t.Error("asking for the framework wrote config.json")
	}
}
