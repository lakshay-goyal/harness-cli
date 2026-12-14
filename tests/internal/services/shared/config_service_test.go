package shared_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

func loginRequestFor(framework string, model string) requests.LoginRequest {
	return requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey, Framework: framework, Model: model}
}

func newTestProjectConfigService(fileStore types.FileStore) types.ProjectConfigService {
	return shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(fileStore), testutil.DiscardLogger(), testutil.FixedClock())
}

func readConfigFile(t *testing.T, fileStore *storage.MemoryFileStore) sharedmodels.ProjectConfig {
	t.Helper()
	data, err := fileStore.ReadFile(sharedrepositories.ConfigFileName)
	if err != nil {
		t.Fatalf("read config.json: %v", err)
	}
	var config sharedmodels.ProjectConfig
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatalf("config.json is not JSON: %v", err)
	}
	return config
}

func TestProjectConfigLoadsAnEmptyConfigWhenMissing(t *testing.T) {
	service := newTestProjectConfigService(storage.NewMemoryFileStore())

	config, err := service.LoadConfig()

	if err != nil || config == nil || config.SchemaVersion != sharedmodels.CurrentProjectConfigSchemaVersion {
		t.Fatalf("config = %+v, err = %v; want an empty current config", config, err)
	}
	if len(config.Answers) != 0 || len(config.Decisions) != 0 {
		t.Errorf("config = %+v, want no answers or decisions", config)
	}
}

func TestProjectConfigSetPreferencesSavesFrameworkModelAndPreferences(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newTestProjectConfigService(fileStore)

	err := service.SetPreferences(map[string]string{"framework": "Python", "model": "deepseek/deepseek-r1", "owner_timezone": "Asia/Kolkata"})

	if err != nil {
		t.Fatalf("SetPreferences: %v", err)
	}
	config := readConfigFile(t, fileStore)
	if config.Framework != "python" || config.Model != "deepseek/deepseek-r1" || config.Preferences["owner_timezone"] != "Asia/Kolkata" {
		t.Fatalf("config = %+v, want saved framework, model and preference", config)
	}
	answer, found, err := service.FindAnswerForSlot("framework")
	if err != nil || !found || answer.Values[0] != "python" {
		t.Fatalf("framework answer = %+v found %v err %v; want python from the config", answer, found, err)
	}
}

func TestProjectConfigRememberAnswerReplacesTheSameSlotAndCanBeForgottenAndMoved(t *testing.T) {
	service := newTestProjectConfigService(storage.NewMemoryFileStore())
	if err := service.RememberAnswer(sharedmodels.ConfigAnswer{Slot: "schedule", Goal: "old goal", Values: []string{"every hour"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.RememberAnswer(sharedmodels.ConfigAnswer{Slot: "schedule", Goal: "old goal", Values: []string{"every day"}}); err != nil {
		t.Fatal(err)
	}
	config, err := service.LoadConfig()
	if err != nil || len(config.Answers) != 1 || config.Answers[0].Values[0] != "every day" || config.Answers[0].AnsweredAt == "" {
		t.Fatalf("answers = %+v err %v; want one replaced answer with time", config, err)
	}
	if err := service.MoveAnswersToGoal("new goal"); err != nil {
		t.Fatal(err)
	}
	config, _ = service.LoadConfig()
	if config.Answers[0].Goal != "new goal" {
		t.Fatalf("goal = %q, want new goal", config.Answers[0].Goal)
	}
	if err := service.ForgetAnswers([]string{"schedule"}); err != nil {
		t.Fatal(err)
	}
	_, found, err := service.FindAnswerForSlot("schedule")
	if err != nil || found {
		t.Fatalf("found = %v err = %v; want the forgotten slot gone", found, err)
	}
}

func TestProjectConfigFindsAnAnswerByQuestionIgnoringCaseAndSpacing(t *testing.T) {
	service := newTestProjectConfigService(storage.NewMemoryFileStore())
	if err := service.RememberAnswer(sharedmodels.ConfigAnswer{Question: "Which inbox?", Values: []string{"home"}}); err != nil {
		t.Fatal(err)
	}

	answer, found, err := service.FindAnswerToQuestion("  which   INBOX? ")

	if err != nil || !found || answer.Values[0] != "home" {
		t.Fatalf("answer = %+v found %v err %v; want home", answer, found, err)
	}
}

func TestProjectConfigRecordDecisionReplacesTheSameQuestionAndKeepsDifferentOnes(t *testing.T) {
	service := newTestProjectConfigService(storage.NewMemoryFileStore())
	if err := service.RecordDecision(sharedmodels.ConfigDecision{ID: "design.pick", Question: "Pick one", Values: []string{"A"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.RecordDecision(sharedmodels.ConfigDecision{ID: "design.pick", Question: "Pick one", Values: []string{"B"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.RecordDecision(sharedmodels.ConfigDecision{ID: "containment.decision", Question: "Run 1", Values: []string{"yes"}}); err != nil {
		t.Fatal(err)
	}

	config, err := service.LoadConfig()

	if err != nil || len(config.Decisions) != 2 {
		t.Fatalf("decisions = %+v err %v; want the replaced pick and the other decision", config.Decisions, err)
	}
	if config.Decisions[0].Values[0] != "B" || config.Decisions[0].AnsweredAt == "" {
		t.Fatalf("decision = %+v, want B with a time", config.Decisions[0])
	}
}

func TestProjectConfigEnsureKeepsAnExistingFile(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newTestProjectConfigService(fileStore)
	if err := service.SetPreferences(map[string]string{"framework": "n8n"}); err != nil {
		t.Fatal(err)
	}

	if err := service.EnsureConfig(); err != nil {
		t.Fatal(err)
	}

	if config := readConfigFile(t, fileStore); config.Framework != "n8n" {
		t.Fatalf("framework = %q, want the existing n8n kept", config.Framework)
	}
}

func TestProjectConfigBrokenOrNewerFileReturnsErrLoadingConfig(t *testing.T) {
	for _, content := range []string{"{", `{"schema_version":99}`} {
		fileStore := storage.NewMemoryFileStore()
		if err := fileStore.WriteFile(sharedrepositories.ConfigFileName, []byte(content)); err != nil {
			t.Fatal(err)
		}
		service := newTestProjectConfigService(fileStore)

		_, err := service.LoadConfig()

		var loadingError *sharederrors.ErrLoadingConfig
		if !errors.As(err, &loadingError) {
			t.Errorf("%q: expected ErrLoadingConfig, got %v", content, err)
		}
	}
}

func TestConfigPrompterRecordsTheQuestionAndAnswerInConfig(t *testing.T) {
	service := newTestProjectConfigService(storage.NewMemoryFileStore())
	inner := &testutil.FakeQuestionPrompter{AnswerValues: []string{"B"}}
	prompter := shared.NewConfigPrompter(inner, service, testutil.DiscardLogger())

	answer, err := prompter.Ask(sharedmodels.Question{ID: "design.pick", Slot: "design.pick", Text: "Pick one", Kind: sharedmodels.QuestionKindSingleChoice, Options: []sharedmodels.QuestionOption{{Value: "A"}, {Value: "B"}}})

	if err != nil || len(answer.Values) != 1 || answer.Values[0] != "B" {
		t.Fatalf("answer = %+v err = %v, want B unchanged", answer, err)
	}
	config, err := service.LoadConfig()
	if err != nil || len(config.Decisions) != 1 || config.Decisions[0].ID != "design.pick" || config.Decisions[0].Values[0] != "B" {
		t.Fatalf("config decisions = %+v err %v; want the decision recorded", config.Decisions, err)
	}
}

func TestLoginWithConfigSavesFrameworkAndModelInConfigAndPrefersIt(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	configService := newTestProjectConfigService(fileStore)
	loginService := shared.NewLoginServiceWithConfig(
		sharedrepositories.NewCredentialsRepository(storage.AsSecretFileStore(fileStore)),
		testutil.AcceptingKeyChecker(), configService, testutil.DiscardLogger())

	credentials, err := loginService.Login(t.Context(), loginRequestFor("python", "deepseek/deepseek-r1"))

	if err != nil || credentials.Framework != "python" {
		t.Fatalf("credentials = %+v err = %v, want python", credentials, err)
	}
	config := readConfigFile(t, fileStore)
	if config.Framework != "python" || config.Model != "deepseek/deepseek-r1" {
		t.Fatalf("config = %+v, want framework and model from login", config)
	}
	if loginService.SavedFramework() != "python" {
		t.Fatalf("SavedFramework = %q, want python", loginService.SavedFramework())
	}
	if err := configService.SetPreferences(map[string]string{"model": "deepseek/deepseek-v4.1-flash"}); err != nil {
		t.Fatal(err)
	}
	if loginService.SavedAgentModel() != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("SavedAgentModel = %q, want the config.json model first", loginService.SavedAgentModel())
	}
}

func TestReadConfigDoesNotStoreTheAPIKey(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	configService := newTestProjectConfigService(fileStore)
	loginService := shared.NewLoginServiceWithConfig(
		sharedrepositories.NewCredentialsRepository(storage.AsSecretFileStore(fileStore)),
		testutil.AcceptingKeyChecker(), configService, testutil.DiscardLogger())
	if _, err := loginService.Login(t.Context(), loginRequestFor("python", "")); err != nil {
		t.Fatal(err)
	}

	config := readConfigFile(t, fileStore)
	if config.Framework != "python" {
		t.Fatalf("framework = %q, want python", config.Framework)
	}
	data, _ := fileStore.ReadFile(sharedrepositories.ConfigFileName)
	if strings.Contains(string(data), testutil.TestOpenRouterAPIKey) {
		t.Fatalf("config.json must not hold the API key: %s", data)
	}
}
