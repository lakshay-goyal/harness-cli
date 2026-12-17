package adapters

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os/exec"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/judgeadapters"
	"harness_cli/internal/adapters/scriptedadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/config"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// noCoreForFallbackReason is the fallback reason when the factory was given no core adapter.
const noCoreForFallbackReason = "no agent core is configured"

// NewJudgeAdapterFromConfig builds the judge FORGE_JUDGE names. core may be nil; then the codex judge has no fallback.
// Every judge sends its events and one model_call event per call to sink.
func NewJudgeAdapterFromConfig(judgeConfig types.JudgeConfig, runner types.ProcessRunner, core types.CoreAdapter,
	judgeProfile sharedmodels.AgentProfile, sink types.EventSink, clock func() time.Time) (types.JudgeAdapter, error) {
	return NewJudgeAdapterFromConfigWithThinking(judgeConfig, runner, core, judgeProfile, sink, clock, nil, nil)
}

// NewJudgeAdapterFromConfigWithThinking is NewJudgeAdapterFromConfig with the phase service and logger that let a
// judge remember a model's thinking fallback.
func NewJudgeAdapterFromConfigWithThinking(judgeConfig types.JudgeConfig, runner types.ProcessRunner, core types.CoreAdapter,
	judgeProfile sharedmodels.AgentProfile, sink types.EventSink, clock func() time.Time,
	phaseService types.PhaseService, logger *slog.Logger) (types.JudgeAdapter, error) {
	switch judgeConfig.Judge {
	case config.JudgeCodex:
		return newFallbackJudgeAdapter(judgeConfig, runner, core, judgeProfile, sink, clock, phaseService, logger), nil
	case config.JudgeCore:
		if core == nil {
			return nil, sharederrors.NewErrInvalidInput("core", "is required when FORGE_JUDGE is core")
		}
		return newReportedCoreJudge(core, judgeProfile, sink, clock, phaseService, logger), nil
	case config.JudgeScripted:
		scriptedJudge, err := scriptedadapters.NewScriptedJudgeAdapter(judgeConfig.ScriptPath)
		if err != nil {
			return nil, err
		}
		return judgeadapters.NewEventEmittingJudgeAdapter(scriptedJudge, eventadapters.ModelProviderScripted, sink, clock), nil
	}
	return nil, sharederrors.NewErrInvalidInput(config.JudgeEnvName, "must be one of codex, core, scripted")
}

// newReportedCoreJudge builds the core judge, which reports its own model_call events.
func newReportedCoreJudge(core types.CoreAdapter, judgeProfile sharedmodels.AgentProfile, sink types.EventSink,
	clock func() time.Time, phaseService types.PhaseService, logger *slog.Logger) types.JudgeAdapter {
	return judgeadapters.NewCoreJudgeAdapterWithThinking(core, judgeProfile, sink, phaseService, logger, clock)
}

// newFallbackJudgeAdapter builds the codex judge with the core judge (on the fallback model) behind it. Each of the two
// reports its own calls, so a fallback shows both.
func newFallbackJudgeAdapter(judgeConfig types.JudgeConfig, runner types.ProcessRunner, core types.CoreAdapter,
	judgeProfile sharedmodels.AgentProfile, sink types.EventSink, clock func() time.Time,
	phaseService types.PhaseService, logger *slog.Logger) types.JudgeAdapter {
	var fallback types.JudgeAdapter
	if core != nil {
		fallbackProfile := judgeProfile
		fallbackProfile.Model = judgeConfig.FallbackModel
		fallback = newReportedCoreJudge(core, fallbackProfile, sink, clock, phaseService, logger)
	}
	codexJudge := judgeadapters.NewCodexJudgeAdapter(judgeConfig.CodexCommand, runner)
	return &fallbackJudgeAdapter{
		codexCommand: judgeConfig.CodexCommand,
		runner:       runner,
		primary:      judgeadapters.NewEventEmittingJudgeAdapter(codexJudge, eventadapters.ModelProviderCodex, sink, clock),
		fallback:     fallback,
	}
}

// fallbackJudgeAdapter uses codex when it is installed and the core judge when it is not.
type fallbackJudgeAdapter struct {
	codexCommand string
	runner       types.ProcessRunner
	primary      types.JudgeAdapter
	fallback     types.JudgeAdapter // nil when there is no core
}

// Judge asks codex when it is found, otherwise the core judge, and marks the result FellBack.
func (adapter *fallbackJudgeAdapter) Judge(ctx context.Context, request types.JudgeRequest) (types.JudgeResult, error) {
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
func (adapter *fallbackJudgeAdapter) askCodex(ctx context.Context, request types.JudgeRequest) (types.JudgeResult, error) {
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
func (adapter *fallbackJudgeAdapter) askFallback(ctx context.Context, request types.JudgeRequest, primaryReason string) (types.JudgeResult, error) {
	if adapter.fallback == nil {
		return types.JudgeResult{}, verifyerrors.NewErrNoJudgeAvailable(primaryReason, noCoreForFallbackReason)
	}
	result, err := adapter.fallback.Judge(ctx, request)
	var sidecarUnavailable *sharederrors.ErrSidecarUnavailable
	if errors.As(err, &sidecarUnavailable) {
		return types.JudgeResult{}, verifyerrors.NewErrNoJudgeAvailable(primaryReason, sidecarUnavailable.Error())
	}
	if err != nil {
		return types.JudgeResult{}, err
	}
	result.FellBack = true
	return result, nil
}
