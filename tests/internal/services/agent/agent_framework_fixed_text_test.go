package agent_test

import (
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/types"

	"harness_cli/internal/assets"
	"harness_cli/internal/testutil"
)

// T3 (S01-029..033): the start_project text and the system prompt tell the model that the framework is fixed and
// where the user changes it, so the chat gives the same answer as the command.
func TestStartProjectTextAndSystemPromptSayTheFrameworkIsFixed(t *testing.T) {
	toolbox := agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	description := ""
	for _, definition := range toolbox.Definitions() {
		if definition.Function.Name == "start_project" {
			description = definition.Function.Description
		}
	}

	for name, text := range map[string]string{"start_project description": description, "system prompt": assets.AgentSystemPrompt} {
		if !strings.Contains(text, "framework_is_fixed") && !strings.Contains(text, "framework is fixed") {
			t.Errorf("%s does not say the framework is fixed: %q", name, text)
		}
		if !strings.Contains(text, ".forge/config.json") {
			t.Errorf("%s does not name .forge/config.json as the place to change it", name)
		}
	}
}
