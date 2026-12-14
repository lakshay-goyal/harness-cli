package config_test

import (
	"errors"
	"testing"

	config "harness_cli/internal/config"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
)

// judgeConfigSetEnvironment sets the judge variables for one test (empty means "not set").
func judgeConfigSetEnvironment(t *testing.T, judge string, codexCommand string, fallbackModel string, scriptPath string) {
	t.Helper()
	t.Setenv(config.JudgeEnvName, judge)
	t.Setenv(config.CodexCommandEnvName, codexCommand)
	t.Setenv(config.JudgeFallbackModelEnvName, fallbackModel)
	t.Setenv(config.CoreScriptEnvName, scriptPath)
}

// T02 (R18, E39, E48, E50): defaults, set values as is, empty means default, nothing is trimmed.
func TestLoadJudgeConfigReadsDefaultsAndSetValues(t *testing.T) {
	testCases := []struct {
		name           string
		judge          string
		codexCommand   string
		fallbackModel  string
		scriptPath     string
		expectedConfig types.JudgeConfig
	}{
		{name: "nothing set", expectedConfig: types.JudgeConfig{Judge: "codex", CodexCommand: "codex", FallbackModel: "claude-sonnet-5-5", ScriptPath: ""}},
		{name: "set values", judge: "core", codexCommand: "/opt/codex", fallbackModel: "claude-x", scriptPath: "s.json", expectedConfig: types.JudgeConfig{Judge: "core", CodexCommand: "/opt/codex", FallbackModel: "claude-x", ScriptPath: "s.json"}},
		{name: "scripted with a script", judge: "scripted", scriptPath: "my script.json", expectedConfig: types.JudgeConfig{Judge: "scripted", CodexCommand: "codex", FallbackModel: "claude-sonnet-5-5", ScriptPath: "my script.json"}},
		{name: "a whitespace codex command is not trimmed", codexCommand: "  ", expectedConfig: types.JudgeConfig{Judge: "codex", CodexCommand: "  ", FallbackModel: "claude-sonnet-5-5"}},
		{name: "a multi-word codex command is kept as one value", codexCommand: "npx codex", expectedConfig: types.JudgeConfig{Judge: "codex", CodexCommand: "npx codex", FallbackModel: "claude-sonnet-5-5"}},
		{name: "a spaces-only script is ignored when the judge is codex", scriptPath: "   ", expectedConfig: types.JudgeConfig{Judge: "codex", CodexCommand: "codex", FallbackModel: "claude-sonnet-5-5", ScriptPath: "   "}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			judgeConfigSetEnvironment(t, testCase.judge, testCase.codexCommand, testCase.fallbackModel, testCase.scriptPath)

			judgeConfig, err := config.LoadJudgeConfig()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if judgeConfig != testCase.expectedConfig {
				t.Errorf("expected %+v, got %+v", testCase.expectedConfig, judgeConfig)
			}
		})
	}
}

// T03 (R19, E29, E30, E39, E47): an unknown judge or a blank script for scripted is ErrInvalidInput (exit 2).
func TestLoadJudgeConfigRejectsUnknownJudgeAndMissingScript(t *testing.T) {
	testCases := []struct {
		name           string
		judge          string
		scriptPath     string
		expectedField  string
		expectedReason string
	}{
		{name: "unknown judge", judge: "gpt", expectedField: "FORGE_JUDGE", expectedReason: "must be one of codex, core, scripted"},
		{name: "padded judge is not trimmed", judge: "  core  ", expectedField: "FORGE_JUDGE", expectedReason: "must be one of codex, core, scripted"},
		{name: "other letter case", judge: "Codex", expectedField: "FORGE_JUDGE", expectedReason: "must be one of codex, core, scripted"},
		{name: "scripted without a script", judge: "scripted", expectedField: "FORGE_CORE_SCRIPT"},
		{name: "scripted with a spaces-only script", judge: "scripted", scriptPath: "   ", expectedField: "FORGE_CORE_SCRIPT"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			judgeConfigSetEnvironment(t, testCase.judge, "", "", testCase.scriptPath)

			_, err := config.LoadJudgeConfig()

			var invalidInput *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInput) || invalidInput.Field != testCase.expectedField {
				t.Fatalf("expected ErrInvalidInput for %s, got %v", testCase.expectedField, err)
			}
			if testCase.expectedReason != "" && invalidInput.Reason != testCase.expectedReason {
				t.Errorf("expected reason %q, got %q", testCase.expectedReason, invalidInput.Reason)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}
}
