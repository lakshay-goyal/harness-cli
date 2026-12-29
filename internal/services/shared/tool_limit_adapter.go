package shared

import (
	"context"
	"strings"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/types"
)

// toolLimitCoreAdapter adds the one last answer turn without tools when a run reaches its limit or its turn cap.
type toolLimitCoreAdapter struct {
	inner types.CoreAdapter
}

// NewToolLimitCoreAdapter wraps a core so that at a tool limit the model gets one more run in the same session with
// no tools and the prompt "Answer with what you have, or unknown.".
func NewToolLimitCoreAdapter(inner types.CoreAdapter) types.ClosableCoreAdapter {
	return &toolLimitCoreAdapter{inner: inner}
}

// Run runs the request once, and at a limit one more time in the same session without tools. The second run gets only
// the tokens the first one left, and the result holds the usage of both, also when the second run fails.
func (adapter *toolLimitCoreAdapter) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	result, err := adapter.inner.Run(ctx, request, sink)
	if request.ToolBudget == nil || !shouldRunLastAnswerTurn(request.ToolBudget, result, err) {
		return result, err
	}
	if !request.ToolBudget.TakeLastTurn() {
		return result, err
	}
	lastRequest := lastAnswerRequest(request, result)
	if request.TokenBudget > 0 && lastRequest.TokenBudget == 0 {
		return result, err // the first run used all its tokens, so nothing is left for one more turn
	}
	lastResult, lastErr := adapter.inner.Run(ctx, lastRequest, sink)
	lastResult.Usage = addRunUsage(result.Usage, lastResult.Usage)
	return lastResult, lastErr
}

// shouldRunLastAnswerTurn says whether the first run stopped without a usable answer at a limit.
func shouldRunLastAnswerTurn(budget types.ToolCallBudget, result types.AgentRunResult, err error) bool {
	if err != nil {
		return budget.LimitReached()
	}
	if result.StopReason == coreadapters.StopReasonMaxTurns {
		return true
	}
	if !budget.LimitReached() {
		return false
	}
	if result.StopReason != coreadapters.StopReasonCompleted {
		return true
	}
	return strings.TrimSpace(result.FinalText) == "" && strings.TrimSpace(string(result.StructuredOutputJSON)) == ""
}

// lastAnswerRequest builds the last turn: same session, no tools, the exact last-turn prompt and the tokens that are
// left. A request without a token budget (0) keeps none.
func lastAnswerRequest(request types.AgentRunRequest, result types.AgentRunResult) types.AgentRunRequest {
	lastRequest := request
	lastRequest.ResumeSessionID = result.SessionID
	if strings.TrimSpace(lastRequest.ResumeSessionID) == "" {
		lastRequest.ResumeSessionID = request.ResumeSessionID
	}
	lastRequest.AllowedTools = []string{}
	lastRequest.WriteAllowlist = []string{}
	lastRequest.Prompt = ToolBudgetLastTurnPrompt
	lastRequest.TokenBudget = tokensLeft(request.TokenBudget, result.Usage)
	return lastRequest
}

// SupportsCustomTools forwards the wrapped core's hello custom-tools capability; older cores are treated as supporting them.
func (adapter *toolLimitCoreAdapter) SupportsCustomTools(ctx context.Context) bool {
	reporter, canReport := adapter.inner.(interface {
		SupportsCustomTools(context.Context) bool
	})
	if !canReport {
		return true
	}
	return reporter.SupportsCustomTools(ctx)
}

// Fork starts a new session from an existing one, like the wrapped core.
func (adapter *toolLimitCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	return adapter.inner.Fork(ctx, sessionID)
}

// Close stops the wrapped core when it can be closed.
func (adapter *toolLimitCoreAdapter) Close(ctx context.Context) error {
	closable, canClose := adapter.inner.(types.ClosableCoreAdapter)
	if !canClose {
		return nil
	}
	return closable.Close(ctx)
}
