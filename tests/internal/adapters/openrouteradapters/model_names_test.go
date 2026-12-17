package openrouteradapters_test

import (
	"testing"

	openrouteradapters "harness_cli/internal/adapters/openrouteradapters"
)

func TestToOpenRouterModelTurnsForgeIdsIntoOpenRouterIds(t *testing.T) {
	testCases := []struct {
		name     string
		model    string
		expected string
	}{
		{name: "opus", model: "claude-opus-5-5", expected: "anthropic/claude-opus-5.5"},
		{name: "haiku", model: "claude-haiku-5-5", expected: "anthropic/claude-haiku-5.5"},
		{name: "fable", model: "claude-fable-5-2", expected: "anthropic/claude-fable-5.2"},
		{name: "one version number", model: "claude-sonnet-5", expected: "anthropic/claude-sonnet-5"},
		{name: "snapshot date dropped", model: "claude-sonnet-4-5-20250929", expected: "anthropic/claude-sonnet-4.5"},
		{name: "already an OpenRouter id", model: "anthropic/claude-opus-5.5", expected: "anthropic/claude-opus-5.5"},
		{name: "another provider", model: "openai/gpt-5", expected: "openai/gpt-5"},
		{name: "not a claude id", model: "gpt-5", expected: "gpt-5"},
		{name: "surrounding spaces", model: "  claude-opus-5-5 ", expected: "anthropic/claude-opus-5.5"},
		{name: "blank stays blank", model: "  ", expected: ""},
		{name: "no version", model: "claude-opus", expected: "anthropic/claude-opus"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actual := openrouteradapters.ToOpenRouterModel(testCase.model)

			if actual != testCase.expected {
				t.Errorf("ToOpenRouterModel(%q): expected %q, got %q", testCase.model, testCase.expected, actual)
			}
		})
	}
}

func TestSidecarEnvironmentPointsTheSDKAtOpenRouterWithTheUsersKey(t *testing.T) {
	environment := openrouteradapters.SidecarEnvironment(testKey)

	expected := []string{
		"ANTHROPIC_BASE_URL=https://openrouter.ai/api",
		"ANTHROPIC_AUTH_TOKEN=" + testKey,
		"ANTHROPIC_API_KEY=",
		"CLAUDE_CODE_USE_BEDROCK=",
		"CLAUDE_CODE_USE_VERTEX=",
		"CLAUDE_CODE_DISABLE_TERMINAL_TITLE=1",
	}
	if len(environment) != len(expected) {
		t.Fatalf("expected %v, got %v", expected, environment)
	}
	for index := range expected {
		if environment[index] != expected[index] {
			t.Errorf("entry %d: expected %q, got %q", index, expected[index], environment[index])
		}
	}
}
