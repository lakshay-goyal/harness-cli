package agentcommands_test

import (
	"strings"
	"testing"

	agentcommands "harness_cli/internal/cli/agentcommands"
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
