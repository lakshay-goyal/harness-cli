package shared_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
)

// T6 (S07-027, 031, 032): wide searches over a folder with .forge/judge are still denied, with a helpful text
// suggesting src/, prompts/ and tests/. No judge file name or content can come back.
func TestSlice30WideSearchDenialKeepsJudgeHiddenAndSuggestsFolders(t *testing.T) {
	gate := shared.NewToolGateService(standardProfileServiceForTest(), testGateSettings, identityResolverForTest, testutil.DiscardLogger())
	for _, request := range []sharedmodels.ToolCallRequest{
		toolCallForTest("build", "builder", "Glob", `{"pattern":"**/*.md","path":"."}`),
		toolCallForTest("build", "builder", "Grep", `{"pattern":"rubric","path":"."}`),
	} {
		decision := gate.DecideToolCall(request)
		if decision.Allow || decision.Rule != sharedmodels.RuleReadDenied {
			t.Errorf("%s wide search must stay denied, got %+v", request.ToolName, decision)
		}
		for _, folder := range []string{"src/", "prompts/", "tests/"} {
			if !strings.Contains(decision.Reason, folder) {
				t.Errorf("denial reason %q must suggest %q", decision.Reason, folder)
			}
		}
		if strings.Contains(decision.Reason, "rubric.md") || strings.Contains(decision.Reason, "case.json") {
			t.Errorf("denial reason must not name a judge file: %q", decision.Reason)
		}
	}

	judgeRead := gate.DecideToolCall(toolCallForTest("build", "builder", "Read", `{"file_path":".forge/judge/rubric.md"}`))
	if judgeRead.Allow || judgeRead.Rule != sharedmodels.RuleReadDenied {
		t.Errorf("expected .forge/judge to stay hidden, got %+v", judgeRead)
	}
}
