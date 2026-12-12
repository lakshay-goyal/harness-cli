package adapters

import (
	"context"
	"errors"
	"io/fs"
	"os/exec"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/judgeadapters"
	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/adapters/scriptedadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/config"
	"harness_cli/internal/models/sharedmodels"
)

// noCoreForFallbackReason is the fallback reason when the factory was given no core adapter.
const noCoreForFallbackReason = "no agent core is configured"

// NewJudgeAdapterFromConfig builds the judge FORGE_JUDGE names. core may be nil; then the codex judge has no fallback.
func NewJudgeAdapterFromConfig(judgeConfig config.JudgeConfig, runner processadapters.ProcessRunner, core coreadapters.CoreAdapter, judgeProfile sharedmodels.AgentProfile) (judgeadapters.JudgeAdapter, error) {
	switch judgeConfig.Judge {
	case config.JudgeCodex:
		return newFallbackJudgeAdapter(judgeConfig, runner, core, judgeProfile), nil
	case config.JudgeCore:
		if core == nil {
			return nil, sharederrors.NewErrInvalidInput("core", "is required when FORGE_JUDGE is core")
		}
		return judgeadapters.NewCoreJudgeAdapter(core, judgeProfile), nil
	case config.JudgeScripted:
		return scriptedadapters.NewScriptedJudgeAdapter(judgeConfig.ScriptPath)
	}
	return nil, sharederrors.NewErrInvalidInput(config.JudgeEnvName, "must be one of codex, core, scripted")
}

// newFallbackJudgeAdapter builds the codex judge with the core judge (on the fallback model) behind it.
func newFallbackJudgeAdapter(judgeConfig config.JudgeConfig, runner processadapters.ProcessRunner, core coreadapters.CoreAdapter, judgeProfile sharedmodels.AgentProfile) judgeadapters.JudgeAdapter {
	var fallback judgeadapters.JudgeAdapter
	if core != nil {
		fallbackProfile := judgeProfile
		fallbackProfile.Model = judgeConfig.FallbackModel
		fallback = judgeadapters.NewCoreJudgeAdapter(core, fallbackProfile)
	}
	return &fallbackJudgeAdapter{
		codexCommand: judgeConfig.CodexCommand,
		runner:       runner,
		primary:      judgeadapters.NewCodexJudgeAdapter(judgeConfig.CodexCommand, runner),
		fallback:     fallback,
	}
}

// fallbackJudgeAdapter uses codex when it is installed and the core judge when it is not.
type fallbackJudgeAdapter struct {
	codexCommand string
	runner       processadapters.ProcessRunner
	primary      judgeadapters.JudgeAdapter
	fallback     judgeadapters.JudgeAdapter // nil when there is no core
}

// Judge asks codex when it is found, otherwise the core judge, and marks the result FellBack.
func (adapter *fallbackJudgeAdapter) Judge(ctx context.Context, request judgeadapters.JudgeRequest) (judgeadapters.JudgeResult, error) {
	// 1. Look for codex on every call, so installing it mid-session works.
	_, lookError := adapter.runner.LookPath(adapter.codexCommand)
	if lookError == nil {
		return adapter.askCodex(ctx, request)
	}

	// 2. Codex is missing: answer with the core judge.
	return adapter.askFallback(ctx, request, lookError.Error())
}

// askCodex asks codex. A codex that vanished before it started (not found) counts as missing; any other failure is returned.
// Codex gets no model: the caller's model (often the login model, such as an OpenRouter id) may be one codex
// cannot run (feature 009, D1709). The core fallback still gets the caller's request unchanged.
func (adapter *fallbackJudgeAdapter) askCodex(ctx context.Context, request judgeadapters.JudgeRequest) (judgeadapters.JudgeResult, error) {
	codexRequest := request
	codexRequest.Model = ""
	result, err := adapter.primary.Judge(ctx, codexRequest)
	var unavailable *verifyerrors.ErrJudgeUnavailable
	if errors.As(err, &unavailable) && codexWasNotFound(err) {
		return adapter.askFallback(ctx, request, unavailable.Reason)
	}
	return result, err
}

// codexWasNotFound is true when the program is missing. Any other start failure means codex is installed
// but broken, which is an infra error and must never switch the model family silently.
func codexWasNotFound(err error) bool {
	return errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist)
}

// askFallback asks the core judge. Exit 9 comes only when the core is missing too.
func (adapter *fallbackJudgeAdapter) askFallback(ctx context.Context, request judgeadapters.JudgeRequest, primaryReason string) (judgeadapters.JudgeResult, error) {
	if adapter.fallback == nil {
		return judgeadapters.JudgeResult{}, verifyerrors.NewErrNoJudgeAvailable(primaryReason, noCoreForFallbackReason)
	}
	result, err := adapter.fallback.Judge(ctx, request)
	var sidecarUnavailable *sharederrors.ErrSidecarUnavailable
	if errors.As(err, &sidecarUnavailable) {
		return judgeadapters.JudgeResult{}, verifyerrors.NewErrNoJudgeAvailable(primaryReason, sidecarUnavailable.Error())
	}
	if err != nil {
		return judgeadapters.JudgeResult{}, err
	}
	result.FellBack = true
	return result, nil
}
