package shared_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/build"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T4 (S07-061, 062, 084): the models block saves every job; old config files without it load unchanged.
func TestSlice30ModelsConfigBlockAndOldConfigFiles(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newTestProjectConfigService(fileStore)
	config := &sharedmodels.ProjectConfig{
		Framework: "typescript", Model: "login/model",
		Models: sharedmodels.ProjectModels{
			Default: "qwen/qwen4-35b-a3b", Design: "qwen/design-big", Build: "qwen/build-big",
			Review: "qwen/review-big", Stronger: "claude/stronger-big",
		},
		Preferences: map[string]string{}, Answers: []sharedmodels.ConfigAnswer{}, Decisions: []sharedmodels.ConfigDecision{},
	}
	if err := service.SaveConfig(config); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	loaded, err := service.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if loaded.Models != config.Models {
		t.Errorf("models = %+v, want %+v", loaded.Models, config.Models)
	}
	if shared.ModelForJob(loaded, shared.ModelJobDesign) != "qwen/design-big" {
		t.Errorf("design model = %q", shared.ModelForJob(loaded, shared.ModelJobDesign))
	}

	oldStore := storage.NewMemoryFileStore()
	oldJSON := `{"schema_version":1,"framework":"python","model":"deepseek/deepseek-r1","preferences":{"owner_timezone":"Asia/Kolkata"},"answers":[],"decisions":[]}`
	if err := oldStore.WriteFile(sharedrepositories.ConfigFileName, []byte(oldJSON)); err != nil {
		t.Fatal(err)
	}
	oldService := newTestProjectConfigService(oldStore)
	oldConfig, err := oldService.LoadConfig()
	if err != nil {
		t.Fatalf("old config LoadConfig: %v", err)
	}
	if oldConfig.Framework != "python" || oldConfig.Model != "deepseek/deepseek-r1" || oldConfig.Models != (sharedmodels.ProjectModels{}) {
		t.Errorf("old config changed: %+v", oldConfig)
	}
	if err := oldService.SaveConfig(oldConfig); err != nil {
		t.Fatalf("saving an old config: %v", err)
	}
	saved, _ := oldStore.ReadFile(sharedrepositories.ConfigFileName)
	if strings.Contains(string(saved), `"models"`) {
		t.Errorf("an old config with no models must not gain a models key: %s", saved)
	}
}

// T4 (S07-062, 083): a blank models.design falls back to default, then to the login model.
func TestSlice30ModelForJobBlankFallsBackToDefault(t *testing.T) {
	config := &sharedmodels.ProjectConfig{Model: "login/model", Models: sharedmodels.ProjectModels{Default: "qwen/default", Design: "   "}}
	if got := shared.ModelForJob(config, shared.ModelJobDesign); got != "qwen/default" {
		t.Errorf("blank design model = %q, want default", got)
	}
	config.Models.Default = ""
	if got := shared.ModelForJob(config, shared.ModelJobDesign); got != "login/model" {
		t.Errorf("blank default model = %q, want login model", got)
	}
}

// slice30LoginService builds the login-model profile wrap with its own config store.
func slice30LoginService(t *testing.T, saved *sharedmodels.Credentials, config *sharedmodels.ProjectConfig) types.ProfileService {
	t.Helper()
	credentialsStore := storage.NewMemoryFileStore()
	credentialsRepository := sharedrepositories.NewCredentialsRepository(credentialsStore)
	if saved != nil {
		if err := credentialsRepository.SaveCredentials(*saved); err != nil {
			t.Fatal(err)
		}
	}
	configStore := storage.NewMemoryFileStore()
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(configStore), testutil.DiscardLogger(), testutil.FixedClock())
	if config != nil {
		if err := configService.SaveConfig(config); err != nil {
			t.Fatal(err)
		}
	}
	profileRepository := sharedrepositories.NewProfileRepository(storage.NewMemoryFileStore(), assets.ProfileFiles)
	return shared.NewLoginModelProfileService(shared.NewProfileService(profileRepository, testutil.DiscardLogger()), credentialsRepository, configService)
}

// T4 (S07-063): each profile uses the model of its job before the login model.
func TestSlice30LoginModelProfileLooksUpTheJobModel(t *testing.T) {
	saved := &sharedmodels.Credentials{SchemaVersion: sharedmodels.CredentialsSchemaVersion, OpenRouterAPIKey: testutil.TestOpenRouterAPIKey, Model: "login/model"}
	config := &sharedmodels.ProjectConfig{Models: sharedmodels.ProjectModels{
		Default: "qwen/default", Design: "qwen/design", Build: "qwen/build", Review: "qwen/review", Stronger: "claude/stronger",
	}}
	service := slice30LoginService(t, saved, config)
	testCases := []struct {
		profile string
		want    string
	}{
		{profile: sharedmodels.ProfileArchitect, want: "qwen/design"},
		{profile: sharedmodels.ProfileBuilder, want: "qwen/build"},
		{profile: sharedmodels.ProfileSpecReviewer, want: "qwen/review"},
		{profile: sharedmodels.ProfileVerifier, want: "qwen/default"},
		{profile: sharedmodels.ProfileInterviewer, want: "qwen/default"},
	}
	for _, testCase := range testCases {
		profile, err := service.GetProfile(testCase.profile)
		if err != nil {
			t.Fatalf("%s: %v", testCase.profile, err)
		}
		if profile.Model != testCase.want {
			t.Errorf("%s model = %q, want %q", testCase.profile, profile.Model, testCase.want)
		}
	}
	blankConfig := &sharedmodels.ProjectConfig{Models: sharedmodels.ProjectModels{Default: "qwen/default", Design: " "}}
	blankService := slice30LoginService(t, saved, blankConfig)
	architect, err := blankService.GetProfile(sharedmodels.ProfileArchitect)
	if err != nil || architect.Model != "qwen/default" {
		t.Errorf("blank design model = %v (%v), want qwen/default", architect, err)
	}
}

// T4 (S07-064, 085, 099-101): the stronger model needs two failed repairs and a recorded yes or explicit headless setting.
func TestSlice30StrongerModelNeedsTwoFailedRepairsAndYes(t *testing.T) {
	config := &sharedmodels.ProjectConfig{Models: sharedmodels.ProjectModels{Default: "base/model", Stronger: "strong/model"}}
	noEnv := func(string) string { return "" }
	yesEnv := func(name string) string {
		if name == shared.StrongerModelEnvName {
			return "yes"
		}
		return ""
	}
	if shared.StrongerModelAllowed(config, false, noEnv) {
		t.Error("stronger model must never be allowed without a recorded yes")
	}
	if got := shared.RepairModel("base/model", config, 1, false, noEnv); got != "base/model" {
		t.Errorf("after one failed repair got %q, want base", got)
	}
	if got := shared.RepairModel("base/model", config, 2, false, noEnv); got != "base/model" {
		t.Errorf("after two failed repairs without a yes got %q, want base", got)
	}
	config.Decisions = append(config.Decisions, sharedmodels.ConfigDecision{ID: shared.StrongerModelDecisionID, Values: []string{sharedmodels.ConfirmAnswerYes}})
	if !shared.StrongerModelAllowed(config, false, noEnv) {
		t.Error("expected a recorded yes to allow the stronger model")
	}
	if got := shared.RepairModel("base/model", config, 2, false, noEnv); got != "strong/model" {
		t.Errorf("after two failed repairs and yes got %q, want strong", got)
	}
	if shared.StrongerModelAllowed(config, true, noEnv) {
		t.Error("headless run must need an explicit setting")
	}
	if !shared.StrongerModelAllowed(config, true, yesEnv) {
		t.Error("headless run with the explicit setting must allow stronger")
	}
	if got := shared.RepairModel("base/model", config, 1, true, yesEnv); got != "base/model" {
		t.Errorf("stronger model before two failed repairs got %q, want base", got)
	}
}

// T4 (S07-079): the suggested stronger model comes only from the S08 bench pass table.
func TestSlice30StrongerSuggestionOnlyFromBenchPassTable(t *testing.T) {
	table := benchmodels.BenchModelTable{Rows: []benchmodels.BenchModelTableRow{
		{TaskID: "t1", Model: "qwen/passed", Passed: true, PassRate: 1, Repetitions: 3},
		{TaskID: "t2", Model: "qwen/failed", Passed: false, PassRate: 0.5, Repetitions: 3},
	}}
	passed := shared.PassedBenchModels(table)
	if len(passed) != 1 || passed[0] != "qwen/passed" {
		t.Fatalf("passed bench models = %v, want [qwen/passed]", passed)
	}
	config := &sharedmodels.ProjectConfig{Models: sharedmodels.ProjectModels{Stronger: "qwen/passed"}}
	if got := shared.StrongerModelSuggestion(config, table); got != "qwen/passed" {
		t.Errorf("suggestion = %q, want qwen/passed", got)
	}
	config.Models.Stronger = "qwen/failed"
	if got := shared.StrongerModelSuggestion(config, table); got != "" {
		t.Errorf("suggestion for an unpassed model = %q, want empty", got)
	}
}

// T5 (S07-067-074): prompt fitting drops the least important whole block, logs it, and never cuts JSON in half.
func TestSlice30PromptFitDropsLeastImportantBlockAndLogs(t *testing.T) {
	if shared.PromptTokenLimitFor(shared.PromptJobIntake) != 4000 || shared.PromptTokenLimitFor(shared.PromptJobBuilder) != 6000 || shared.PromptTokenLimitFor(shared.PromptJobDesign) != 15000 {
		t.Errorf("prompt limits = %d/%d/%d", shared.PromptTokenLimitFor(shared.PromptJobIntake), shared.PromptTokenLimitFor(shared.PromptJobBuilder), shared.PromptTokenLimitFor(shared.PromptJobDesign))
	}
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, nil))
	jsonBlock := `{"when":"2026-01-15","items":["a","b"]}`
	blocks := []shared.PromptBlock{
		{Name: "fixed", Text: "Write one small function.", Required: true, Importance: 100},
		{Name: "data", Text: `<forge-data name="data">` + jsonBlock + `</forge-data>`, Required: true, Importance: 90},
		{Name: "criteria", Text: `<forge-data name="criteria">` + strings.Repeat("x", 500) + `</forge-data>`, Required: false, Importance: 10},
	}
	fit := shared.FitPromptToLimit(80, blocks, logger)
	if fit.Tokens > 80 {
		t.Errorf("tokens = %d, want at most 80", fit.Tokens)
	}
	if len(fit.Dropped) != 1 || fit.Dropped[0] != "criteria" {
		t.Errorf("dropped = %v, want [criteria]", fit.Dropped)
	}
	if !strings.Contains(fit.Text, `<forge-data name="data">`+jsonBlock+`</forge-data>`) {
		t.Errorf("the required JSON block was cut: %q", fit.Text)
	}
	if !strings.Contains(logBuffer.String(), "criteria") || !strings.Contains(strings.ToLower(logBuffer.String()), "drop") {
		t.Errorf("expected the dropped block logged, got %q", logBuffer.String())
	}
	if shared.EstimatePromptTokens(strings.Repeat("a", 4*shared.PromptTokenLimitBuilder+4)) <= shared.PromptTokenLimitBuilder {
		t.Error("expected more than 6000 tokens to exceed the builder limit")
	}
	if !shared.AnswerNeedsSplit(strings.Repeat("a", 4*1500+1)) || shared.AnswerNeedsSplit("short") {
		t.Error("expected answers over about 1500 tokens to need a split")
	}
}

// T5 (S07-071, 072): an over-limit builder prompt drops its least important block and logs it.
func TestSlice30BuilderPromptOverLimitDropsBlockAndLogs(t *testing.T) {
	spec := buildPromptSpecForSharedTest()
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, nil))
	prompt := buildPromptFromSharedTest(spec, strings.Repeat("const x = 1;\n", 1800), logger)
	if shared.EstimatePromptTokens(prompt) > shared.PromptTokenLimitBuilder {
		t.Fatalf("builder prompt has %d tokens, over the %d limit", shared.EstimatePromptTokens(prompt), shared.PromptTokenLimitBuilder)
	}
	if !strings.Contains(logBuffer.String(), "current_body") {
		t.Errorf("expected the dropped current_body block logged, got %q", logBuffer.String())
	}
}

// T5 (S07-074): a wrong-shape answer asks only for the wrong field and the reason.
func TestSlice30WrongShapeMessageNamesFieldAndReasonOnly(t *testing.T) {
	message := shared.WrongShapeProblem("body_ts", "is empty")
	if !strings.Contains(message, "body_ts") || !strings.Contains(message, "is empty") {
		t.Errorf("message = %q", message)
	}
	if strings.Contains(message, "{") || strings.Contains(message, "node_id") {
		t.Errorf("wrong-shape message must not resend the whole answer: %q", message)
	}
}

// buildPromptSpecForSharedTest is a minimal spec for the builder prompt size test.
func buildPromptSpecForSharedTest() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "x",
		Schemas: map[string]designmodels.JSONSchemaSubset{"Out": {Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{"text": {Type: "string"}}}},
		Nodes:   []designmodels.SpecNode{{ID: "draft", Kind: designmodels.NodeKindLLM, Prompt: "prompts/draft.md@1", Out: designmodels.NodeOutput{Schema: "Out"}}},
	}
}

// buildPromptFromSharedTest calls the builder prompt with a logger.
func buildPromptFromSharedTest(spec *designmodels.WorkflowSpec, currentBody string, logger *slog.Logger) string {
	intent := testutil.NewXPostingIntent()
	return build.BuildNodePromptWithLogger(types.NodePromptInput{
		Node: spec.Nodes[0], Spec: spec, Intent: intent, CurrentBody: currentBody,
	}, logger)
}
