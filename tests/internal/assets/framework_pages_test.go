package assets_test

import (
	"strings"
	"testing"

	"harness_cli/internal/assets"
)

// T1: every framework has a fixed page of at most 40 lines with strengths, limits, step mapping and one example.
func TestEveryFrameworkHasAShortPage(t *testing.T) {
	frameworks := []string{"typescript", "python", "crewai", "langgraph", "n8n", "agent-sdk"}
	for _, framework := range frameworks {
		page := assets.FrameworkPage(framework)
		if page == "" {
			t.Fatalf("%s page is missing", framework)
		}
		lines := strings.Split(strings.TrimRight(page, "\n"), "\n")
		if len(lines) > 40 {
			t.Errorf("%s page has %d lines, want at most 40", framework, len(lines))
		}
		lowered := strings.ToLower(page)
		for _, wanted := range []string{"strengths", "limits", "step mapping", "correct example"} {
			if !strings.Contains(lowered, wanted) {
				t.Errorf("%s page does not mention %s", framework, wanted)
			}
		}
		if !strings.Contains(page, "```") {
			t.Errorf("%s page has no example block", framework)
		}
		if strings.Contains(page, "run_text_write") {
			t.Errorf("%s page uses a runtime function that does not exist", framework)
		}
	}
	typescriptPage := assets.FrameworkPage("typescript")
	if strings.Contains(typescriptPage, "`code.custom`: a body in `src/nodes/<id>/body.ts`") {
		t.Errorf("typescript page must point code.custom to node.ts")
	}
}

// Slice 22 S02-053: the design-time Agent SDK page warns that a cheap model must support tools for agent.task
// until the live bench tool-support check is run.
func TestAgentSDKFrameworkPageWarnsAboutToolSupportForCheapModels(t *testing.T) {
	page := assets.FrameworkPage("agent-sdk")
	for _, wanted := range []string{"cheap model", "support tools", "agent.task", "bench"} {
		if !strings.Contains(page, wanted) {
			t.Errorf("agent-sdk page misses the tool-support warning word %q:\n%s", wanted, page)
		}
	}
}
