package config

import (
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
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

// JudgeConfig is the judge settings.
type JudgeConfig struct {
	// Judge is which judge gives verdicts: codex, core or scripted.
	Judge string
	// CodexCommand is the program that runs codex.
	CodexCommand string
	// FallbackModel is the model of the core judge used when codex is missing.
	FallbackModel string
	// ScriptPath is the script the scripted judge replays (only used when Judge is scripted).
	ScriptPath string
}

// LoadJudgeConfig reads the judge settings from the environment.
func LoadJudgeConfig() (JudgeConfig, error) {
	judge, err := ReadChoiceEnvOrDefault(JudgeEnvName, DefaultJudge, allowedJudges)
	if err != nil {
		return JudgeConfig{}, err
	}

	judgeConfig := JudgeConfig{
		Judge:         judge,
		CodexCommand:  readEnvOrDefault(CodexCommandEnvName, DefaultCodexCommand),
		FallbackModel: readEnvOrDefault(JudgeFallbackModelEnvName, DefaultJudgeFallbackModel),
		ScriptPath:    readEnvOrDefault(CoreScriptEnvName, ""),
	}

	if judgeConfig.Judge == JudgeScripted && strings.TrimSpace(judgeConfig.ScriptPath) == "" {
		return JudgeConfig{}, sharederrors.NewErrInvalidInput(CoreScriptEnvName, judgeScriptRequiredReason)
	}
	return judgeConfig, nil
}
