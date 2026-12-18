package shared_test

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Fix round 1: named blocks of every tag shape drop whole, log, and report over-limit when nothing can drop.
func TestSlice30FixDropNamedBlocksAllTagsAndOverLimit(t *testing.T) {
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, nil))
	prompt := `<forge_data>{"goal":"` + strings.Repeat("x", 4000) + `"}</forge_data>` + "\n" +
		`<intent_data>{"goal":"` + strings.Repeat("y", 4000) + `"}</intent_data>` + "\n" +
		`<data name="claims">[` + strings.Repeat("z", 4000) + `]</data>` + "\nFIXED " + strings.Repeat("a", 100)
	fit := shared.DropNamedPromptBlocks(100, prompt, []string{"intake_data", "intent_data", "claims"}, logger)
	if fit.Tokens > 100 || fit.OverLimit {
		t.Errorf("expected fit under 100, got tokens %d over=%v dropped=%v", fit.Tokens, fit.OverLimit, fit.Dropped)
	}
	if len(fit.Dropped) != 3 {
		t.Errorf("dropped = %v, want all three named blocks", fit.Dropped)
	}
	for _, name := range []string{"intake_data", "intent_data", "claims"} {
		if !strings.Contains(logBuffer.String(), name) {
			t.Errorf("expected dropped block %q logged, got %q", name, logBuffer.String())
		}
	}
	if strings.Contains(fit.Text, `{"goal"`) || strings.Contains(fit.Text, "zzz") {
		t.Errorf("named JSON blocks must be dropped whole, got %q", fit.Text)
	}

	tooLong := shared.DropNamedPromptBlocks(5, strings.Repeat("fixed text ", 50), []string{"missing"}, logger)
	if !tooLong.OverLimit {
		t.Error("expected OverLimit when nothing left can drop")
	}
	if !strings.Contains(strings.ToLower(logBuffer.String()), "nothing left to drop") {
		t.Errorf("expected an explicit over-limit error logged, got %q", logBuffer.String())
	}
}

// Fix round 1: splitting a larger answer gives parts each under the answer limit.
func TestSlice30FixSplitAnswerIntoParts(t *testing.T) {
	text := strings.Repeat("line of answer text\n", 1200)
	if !shared.AnswerNeedsSplit(text) {
		t.Fatal("expected long text to need split")
	}
	parts := shared.SplitAnswer(text)
	if len(parts) < 2 {
		t.Fatalf("expected several parts, got %d", len(parts))
	}
	for index, part := range parts {
		if shared.EstimatePromptTokens(part) > shared.PromptAnswerLimitTokens+10 {
			t.Errorf("part %d has %d tokens, over limit", index, shared.EstimatePromptTokens(part))
		}
	}
	if strings.Join(parts, "") != text {
		t.Error("split must keep every character")
	}
}

// Fix round 1 minor: a blank models.<job> preference resets the job to default.
func TestSlice30FixBlankModelPreferenceResetsToDefault(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newTestProjectConfigService(fileStore)
	if err := service.SetPreferences(map[string]string{"models.default": "qwen/default", "models.design": "qwen/design"}); err != nil {
		t.Fatal(err)
	}
	if err := service.SetPreferences(map[string]string{"models.design": ""}); err != nil {
		t.Fatal(err)
	}
	config, err := service.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if config.Models.Design != "" {
		t.Errorf("models.design = %q, want blank", config.Models.Design)
	}
	if got := shared.ModelForJob(config, shared.ModelJobDesign); got != "qwen/default" {
		t.Errorf("design model = %q, want default", got)
	}
}

// Fix round 1 major 5: bench pass table is loaded from the saved model_table.json file.
func TestSlice30FixLoadBenchPassTable(t *testing.T) {
	store := storage.NewMemoryFileStore()
	tableJSON := `{"schema_version":1,"run_directory":".forge-bench/runs/r1","rows":[{"task_id":"t1","model":"qwen/passed","passed":true,"pass_rate":1,"repetitions":3}]}`
	if err := store.WriteFile(".forge-bench/runs/r1/model_table.json", []byte(tableJSON)); err != nil {
		t.Fatal(err)
	}
	table, err := shared.LoadBenchPassTable(store)
	if err != nil {
		t.Fatalf("LoadBenchPassTable: %v", err)
	}
	config := &sharedmodels.ProjectConfig{Models: sharedmodels.ProjectModels{Stronger: "qwen/passed"}}
	if got := shared.StrongerModelSuggestion(config, table); got != "qwen/passed" {
		t.Errorf("suggestion = %q, want qwen/passed", got)
	}
}

// Fix round 1: wrong-shape feedback names the wrong field and reason only.
func TestSlice30FixWrongShapeFieldAndReason(t *testing.T) {
	msg := shared.WrongShapeProblem("when", "must be a date (got xk2q)")
	if !strings.Contains(msg, "when") || !strings.Contains(msg, "must be a date") || strings.Contains(msg, "{") {
		t.Errorf("unexpected wrong-shape message %q", msg)
	}
	_ = types.Prompter(nil)
	_ = testutil.DiscardLogger
	_ = sharedrepositories.ConfigFileName
	_ = slog.Default
}

func TestSlice30FixReadAllowlistGateDeniesOtherFiles(t *testing.T) {
	gate := shared.NewToolGateService(standardProfileServiceForTest(), testGateSettings, identityResolverForTest, testutil.DiscardLogger())
	request := sharedmodels.ToolCallRequest{Phase: "build", ProfileName: "builder", ToolName: "Read", InputJSON: []byte(`{"file_path":"src/nodes/draft/body.ts"}`), ReadAllowlist: []string{"src/nodes/guard/body.ts"}}
	decision := gate.DecideToolCall(request)
	if decision.Allow || decision.Rule != sharedmodels.RuleReadNotAllowlisted {
		t.Errorf("expected read_not_allowlisted, got %+v", decision)
	}
	request.ReadAllowlist = []string{"src/nodes/draft/body.ts"}
	if got := gate.DecideToolCall(request); !got.Allow {
		t.Errorf("expected allowlisted file allowed, got %+v", got)
	}
}
