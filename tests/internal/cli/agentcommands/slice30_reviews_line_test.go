package agentcommands_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	agentcommands "harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T4 (S07-066): the start header shows Reviews: Codex when codex is installed, and says nothing when it is not.
func TestSlice30WelcomeShowsReviewsCodexWhenInstalled(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		installed bool
		wantLine  bool
	}{
		{name: "codex installed", installed: true, wantLine: true},
		{name: "codex missing", installed: false, wantLine: false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			dependencies := types.SessionDependencies{
				AgentService: &fakeAgentService{}, LoginService: &fakeLoginService{savedKey: "k"},
				Version: "test", Folder: "~/project", Model: "qwen/model",
				CodexInstalled: func() bool { return testCase.installed },
			}
			model := agentcommands.NewSessionModel(dependencies, &agentcommands.MessageSender{})
			header := printed(model)
			if strings.Contains(header, "Reviews: Codex") != testCase.wantLine {
				t.Errorf("header = %q, want Reviews line %v", header, testCase.wantLine)
			}
			if testCase.wantLine && !strings.Contains(header, "Reviews: Codex") {
				t.Errorf("header = %q, want Reviews: Codex", header)
			}
		})
	}
}

// Fix 14: /models sets a job model in config.json from the chat.
func TestSlice30ModelsCommandSetsJobInChat(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	store := storage.NewMemoryFileStore()
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(store), testutil.DiscardLogger(), testutil.FixedClock())
	model.Dependencies.ConfigService = configService
	model.PendingOutput = nil

	typeText(model, "/models design qwen/design-big")

	config, err := configService.LoadConfig()
	if err != nil || config.Models.Design != "qwen/design-big" {
		t.Fatalf("models design = %q err=%v; printed=%q", config.Models.Design, err, printed(model))
	}
	typeText(model, "/models design")
	config, _ = configService.LoadConfig()
	if config.Models.Design != "" {
		t.Errorf("reset design = %q, want blank", config.Models.Design)
	}
}

type slice30LookPathRunner struct {
	looked []string
	found  bool
}

func (runner *slice30LookPathRunner) Run(context.Context, types.ProcessRequest) (types.ProcessResult, error) {
	return types.ProcessResult{}, nil
}
func (runner *slice30LookPathRunner) LookPath(program string) (string, error) {
	runner.looked = append(runner.looked, program)
	if runner.found {
		return "/usr/local/bin/" + program, nil
	}
	return "", errors.New("not found")
}

// Fix minor: codex detection uses config.LoadJudgeConfig and the process adapter, not exec.LookPath directly.
func TestSlice30CodexReviewsUsesProcessAdapterAndConfig(t *testing.T) {
	t.Setenv("FORGE_JUDGE", "codex")
	t.Setenv("FORGE_CODEX_COMMAND", "custom-codex")
	runner := &slice30LookPathRunner{found: true}
	dependencies := types.SessionDependencies{
		AgentService: &fakeAgentService{}, LoginService: &fakeLoginService{savedKey: "k"},
		Version: "test", Folder: "~/project", Model: "qwen/model", ProcessRunner: runner,
	}
	model := agentcommands.NewSessionModel(dependencies, &agentcommands.MessageSender{})
	if !strings.Contains(printed(model), "Reviews: Codex") || len(runner.looked) == 0 || runner.looked[0] != "custom-codex" {
		t.Fatalf("looked=%v printed=%q; want Reviews line via custom-codex", runner.looked, printed(model))
	}
	t.Setenv("FORGE_JUDGE", "core")
	dependencies.ProcessRunner = runner
	model = agentcommands.NewSessionModel(dependencies, &agentcommands.MessageSender{})
	if strings.Contains(printed(model), "Reviews: Codex") {
		t.Errorf("FORGE_JUDGE=core must not show Reviews: Codex")
	}
}
