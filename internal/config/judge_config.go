package config

import (
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// Judge names FORGE_JUDGE accepts.
const (
	JudgeCodex    = "codex"
	JudgeCore     = "core"
	JudgeScripted = "scripted"
)

// Environment variable names and defaults for judges.
const (
	JudgeEnvName              = "FORGE_JUDGE"
	CodexCommandEnvName       = "FORGE_CODEX_COMMAND"
	JudgeFallbackModelEnvName = "FORGE_JUDGE_FALLBACK_MODEL"
	DefaultJudge              = JudgeCodex
	DefaultCodexCommand       = "codex"
	DefaultJudgeFallbackModel = "claude-sonnet-5-5"
)

// judgeScriptRequiredReason is the reason given when the scripted judge has no script.
const judgeScriptRequiredReason = "is required when FORGE_JUDGE is scripted"

// allowedJudges lists every value FORGE_JUDGE may have.
var allowedJudges = []string{JudgeCodex, JudgeCore, JudgeScripted}

// LoadJudgeConfig reads the judge settings from the environment.
func LoadJudgeConfig() (types.JudgeConfig, error) {
	judge, err := ReadChoiceEnvOrDefault(JudgeEnvName, DefaultJudge, allowedJudges)
	if err != nil {
		return types.JudgeConfig{}, err
	}

	judgeConfig := types.JudgeConfig{
		Judge:         judge,
		CodexCommand:  readEnvOrDefault(CodexCommandEnvName, DefaultCodexCommand),
		FallbackModel: readEnvOrDefault(JudgeFallbackModelEnvName, DefaultJudgeFallbackModel),
		ScriptPath:    readEnvOrDefault(CoreScriptEnvName, ""),
	}

	if judgeConfig.Judge == JudgeScripted && strings.TrimSpace(judgeConfig.ScriptPath) == "" {
		return types.JudgeConfig{}, sharederrors.NewErrInvalidInput(CoreScriptEnvName, judgeScriptRequiredReason)
	}
	return judgeConfig, nil
}
