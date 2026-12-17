package scriptedadapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// scriptedFailureErrorCode is the code of the error event a scripted failure emits.
const scriptedFailureErrorCode = "upstream"

// scriptedCoreAdapter replays the "core" entries of a script file. Tests and e2e runs use it,
// so every agent call is offline and gives the same answer each time.
type scriptedCoreAdapter struct {
	scriptPath string
	script     scriptFile
	// lock guards entryUses and forkCount: research facets call Run from several workers at once.
	lock      sync.Mutex
	entryUses []int
	forkCount int
}

// NewScriptedCoreAdapter loads a script file and returns a core that replays it. Used by tests and e2e runs.
func NewScriptedCoreAdapter(scriptPath string) (types.CoreAdapter, error) {
	script, err := loadScript(scriptPath)
	if err != nil {
		return nil, err
	}
	return &scriptedCoreAdapter{
		scriptPath: scriptPath,
		script:     script,
		entryUses:  make([]int, len(script.Core)),
	}, nil
}

// Run replays the first script entry that matches the request, sending its events to sink.
func (adapter *scriptedCoreAdapter) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	// 1. A run whose context is already cancelled does nothing.
	if err := ctx.Err(); err != nil {
		return types.AgentRunResult{StopReason: coreadapters.StopReasonAborted}, err
	}
	// 2. Find the first matching entry and spend one of its uses.
	entryIndex, err := adapter.findCoreEntry(request)
	if err != nil {
		return types.AgentRunResult{}, err
	}
	entry := adapter.script.Core[entryIndex]

	// 3. Build the events and the result the entry replays.
	run, err := buildScriptedRun(request, entry, entryIndex)
	if err != nil {
		return types.AgentRunResult{}, err
	}

	// 4. Send the events one by one; stop at a cancelled context or a failing sink.
	if err := emitEvents(ctx, sink, run.events); err != nil {
		return stoppedRunResult(ctx, err), err
	}

	// 5. Return the result, plus the upstream error for a failure entry.
	return run.result, run.upstreamError
}

// Fork returns a new session id "<sessionID>-fork-<n>", counting this adapter's forks from 1.
func (adapter *scriptedCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if strings.TrimSpace(sessionID) == "" {
		return "", sharederrors.NewErrInvalidInput("session_id", "is required")
	}

	adapter.lock.Lock()
	adapter.forkCount++
	forkNumber := adapter.forkCount
	adapter.lock.Unlock()

	return fmt.Sprintf("%s-fork-%d", sessionID, forkNumber), nil
}

// findCoreEntry returns the index of the first entry that matches and spends one use of it.
// An entry that would have to invent a structured output is refused, and no use is spent.
func (adapter *scriptedCoreAdapter) findCoreEntry(request types.AgentRunRequest) (int, error) {
	adapter.lock.Lock()
	defer adapter.lock.Unlock()

	for entryIndex, entry := range adapter.script.Core {
		if !adapter.coreEntryMatches(entryIndex, entry, request) {
			continue
		}
		if entryLacksStructuredOutput(entry, request) {
			reason := fmt.Sprintf("core entry %d: request asks for structured output but the entry has none", entryIndex)
			return 0, sharederrors.NewErrCoreScriptInvalid(adapter.scriptPath, reason)
		}
		adapter.entryUses[entryIndex]++
		return entryIndex, nil
	}
	return 0, sharederrors.NewErrScriptedCallUnmatched(adapter.scriptPath, sharederrors.ScriptedKindCore, request.ProfileName, promptExcerpt(request.Prompt))
}

// coreEntryMatches reports whether an entry serves the request: same profile, prompt contains the
// entry's text, and uses left. The caller holds the lock.
func (adapter *scriptedCoreAdapter) coreEntryMatches(entryIndex int, entry scriptCoreEntry, request types.AgentRunRequest) bool {
	if entry.Profile != request.ProfileName {
		return false
	}
	if !strings.Contains(request.Prompt, entry.PromptContains) {
		return false
	}
	return entry.MaxUses == 0 || adapter.entryUses[entryIndex] < entry.MaxUses
}

// entryLacksStructuredOutput reports whether the request asks for structured output that the entry's result does not have.
// A literal JSON null counts as missing, so `"structured_output": null` is refused too.
func entryLacksStructuredOutput(entry scriptCoreEntry, request types.AgentRunRequest) bool {
	if entry.Result == nil || len(request.OutputSchemaJSON) == 0 {
		return false
	}
	structuredOutputText := strings.TrimSpace(string(entry.Result.StructuredOutputJSON))
	return structuredOutputText == "" || structuredOutputText == "null"
}

// scriptedRun is what one matched entry replays: the events in order, the result to return and,
// for a failure entry, the upstream error to return after the events.
type scriptedRun struct {
	events        []types.Event
	result        types.AgentRunResult
	upstreamError error
}

// buildScriptedRun turns the matched entry into the run it replays.
func buildScriptedRun(request types.AgentRunRequest, entry scriptCoreEntry, entryIndex int) (scriptedRun, error) {
	if entry.Failure != nil {
		return buildFailureRun(request, *entry.Failure, entryIndex)
	}
	return buildResultRunWithTools(request, *entry.Result, entry.Events, entry.ToolCalls)
}

// buildResultRun replays a result entry: its scripted events, then its result.
// A blank usage model takes the request's model.
func buildResultRun(request types.AgentRunRequest, scriptedResult types.AgentRunResult, scriptedEvents []scriptEvent) (scriptedRun, error) {
	return buildResultRunWithTools(request, scriptedResult, scriptedEvents, nil)
}

// buildResultRunWithTools replays scripted tool calls through the run's ToolBudget, then the scripted events.
func buildResultRunWithTools(request types.AgentRunRequest, scriptedResult types.AgentRunResult, scriptedEvents []scriptEvent, toolCalls []scriptToolCall) (scriptedRun, error) {
	result := scriptedResult
	result.Usage = eventadapters.UsageWithModel(result.Usage, request.Model)

	middleEvents, err := buildScriptedToolEvents(request, toolCalls)
	if err != nil {
		return scriptedRun{}, err
	}
	for _, scriptedEvent := range scriptedEvents {
		middleEvents = append(middleEvents, types.Event{RunID: request.RunID, Type: scriptedEvent.Type, Data: scriptedEvent.Data})
	}

	events, err := wrapRunEvents(request, result, middleEvents)
	if err != nil {
		return scriptedRun{}, err
	}
	return scriptedRun{events: events, result: result}, nil
}

// buildScriptedToolEvents turns scripted tool calls into gate_decision, tool_call, tool_result and tool_limit events.
func buildScriptedToolEvents(request types.AgentRunRequest, toolCalls []scriptToolCall) ([]types.Event, error) {
	events := []types.Event{}
	for index, toolCall := range toolCalls {
		callEvents, err := buildOneScriptedToolEvent(request, toolCall, index)
		if err != nil {
			return nil, err
		}
		events = append(events, callEvents...)
	}
	return events, nil
}

// buildOneScriptedToolEvent handles one scripted tool call through the request's budget.
func buildOneScriptedToolEvent(request types.AgentRunRequest, toolCall scriptToolCall, index int) ([]types.Event, error) {
	toolUseID := toolCall.ID
	if strings.TrimSpace(toolUseID) == "" {
		toolUseID = fmt.Sprintf("scripted-tool-%d", index+1)
	}
	inputJSON := toolCall.Input
	if strings.TrimSpace(string(inputJSON)) == "" {
		inputJSON = json.RawMessage(`{}`)
	}
	decision, notices := scriptedToolDecision(request, toolCall.Tool, inputJSON)
	events := []types.Event{}
	gateEvent, err := eventadapters.NewEvent(request.RunID, eventadapters.EventTypeGateDecision, types.GateDecisionData{
		ToolName: toolCall.Tool, Decision: scriptedDecisionWord(decision), Reason: decision.Reason,
	})
	if err != nil {
		return nil, err
	}
	events = append(events, gateEvent)
	events, err = appendLimitEvents(request.RunID, events, notices)
	if err != nil {
		return nil, err
	}
	// A refused call never reaches the tool, so it has no tool_call or tool_result event.
	if !decision.Allow {
		return events, nil
	}
	callEvent, err := eventadapters.NewEvent(request.RunID, eventadapters.EventTypeToolCall, types.ToolCallData{
		ToolUseID: toolUseID, ToolName: toolCall.Tool, Input: inputJSON,
	})
	if err != nil {
		return nil, err
	}
	events = append(events, callEvent)
	if request.ToolBudget != nil {
		request.ToolBudget.ObserveToolCall(toolUseID, toolCall.Tool, inputJSON)
	}
	resultEvent, err := eventadapters.NewEvent(request.RunID, eventadapters.EventTypeToolResult, types.ToolResultData{
		ToolUseID: toolUseID, IsError: toolCall.IsError, Text: toolCall.Result,
	})
	if err != nil {
		return nil, err
	}
	events = append(events, resultEvent)
	if request.ToolBudget != nil {
		resultNotices := request.ToolBudget.ObserveToolResult(toolUseID, toolCall.IsError, toolCall.Result)
		events, err = appendLimitEvents(request.RunID, events, resultNotices)
	}
	return events, err
}

// scriptedToolDecision asks the budget, or allows the call when no budget is attached.
func scriptedToolDecision(request types.AgentRunRequest, toolName string, inputJSON json.RawMessage) (sharedmodels.ToolCallDecision, []types.ToolLimitData) {
	if !scriptedToolIsAllowed(request, toolName) {
		return sharedmodels.ToolCallDecision{Allow: false, Rule: sharedmodels.RuleToolNotAllowed,
			Reason: fmt.Sprintf("%s is not one of the run's allowed tools", toolName)}, nil
	}
	if request.ToolBudget == nil {
		return sharedmodels.ToolCallDecision{Allow: true, Rule: sharedmodels.RuleAllowed, Reason: "scripted tool allowed"}, nil
	}
	return request.ToolBudget.CheckToolCall(toolName, inputJSON)
}

// scriptedToolIsAllowed checks the request's allowed tools like the sidecar gate.
func scriptedToolIsAllowed(request types.AgentRunRequest, toolName string) bool {
	for _, allowed := range request.AllowedTools {
		if allowed == toolName {
			return true
		}
	}
	return false
}

// scriptedDecisionWord names a decision for the gate_decision event.
func scriptedDecisionWord(decision sharedmodels.ToolCallDecision) string {
	if decision.Allow {
		return "allow"
	}
	if decision.Capture {
		return "capture"
	}
	return "deny"
}

// appendLimitEvents encodes tool_limit notices and appends them to events.
func appendLimitEvents(runID string, events []types.Event, notices []types.ToolLimitData) ([]types.Event, error) {
	for _, notice := range notices {
		event, err := eventadapters.NewEvent(runID, eventadapters.EventTypeToolLimit, notice)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, nil
}

// buildFailureRun replays a failure entry: one error event, stop reason error and ErrCoreUpstream.
// The session id is the resumed one when there is one, else scripted-failed-<entry index>.
func buildFailureRun(request types.AgentRunRequest, failure scriptFailure, entryIndex int) (scriptedRun, error) {
	sessionID := request.ResumeSessionID
	if sessionID == "" {
		sessionID = fmt.Sprintf("scripted-failed-%d", entryIndex)
	}
	result := types.AgentRunResult{SessionID: sessionID, StopReason: coreadapters.StopReasonError, Usage: eventadapters.UsageWithModel(failure.Usage, request.Model)}

	errorEvent, err := eventadapters.NewEvent(request.RunID, eventadapters.EventTypeError, types.ErrorData{Message: failure.Message, Code: scriptedFailureErrorCode})
	if err != nil {
		return scriptedRun{}, err
	}
	events, err := wrapRunEvents(request, result, []types.Event{errorEvent})
	if err != nil {
		return scriptedRun{}, err
	}
	return scriptedRun{events: events, result: result, upstreamError: sharederrors.NewErrCoreUpstream(failure.Message)}, nil
}

// wrapRunEvents puts run_started before the middle events, and usage and run_finished after them.
func wrapRunEvents(request types.AgentRunRequest, result types.AgentRunResult, middleEvents []types.Event) ([]types.Event, error) {
	runStarted, err := eventadapters.NewEvent(request.RunID, eventadapters.EventTypeRunStarted, types.RunStartedData{
		ProfileName: request.ProfileName, Model: request.Model, ResumeSessionID: request.ResumeSessionID,
	})
	if err != nil {
		return nil, err
	}
	usage, err := eventadapters.NewEvent(request.RunID, eventadapters.EventTypeUsage, types.UsageData{Usage: result.Usage})
	if err != nil {
		return nil, err
	}
	runFinished, err := eventadapters.NewEvent(request.RunID, eventadapters.EventTypeRunFinished, types.RunFinishedData{
		ProfileName: request.ProfileName, SessionID: result.SessionID, ResumedFromSessionID: request.ResumeSessionID,
		StopReason: result.StopReason, NumTurns: result.NumTurns, Usage: result.Usage,
	})
	if err != nil {
		return nil, err
	}

	events := []types.Event{runStarted}
	events = append(events, middleEvents...)
	return append(events, usage, runFinished), nil
}

// emitEvents sends the events in order. It checks the context before each one and stops at the
// first cancelled context or sink error, returning that error unchanged.
func emitEvents(ctx context.Context, sink types.EventSink, events []types.Event) error {
	for _, event := range events {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := sink.Emit(event); err != nil {
			return err
		}
	}
	return nil
}

// stoppedRunResult is the result of a run that stopped early: stop reason aborted when the
// context ended, an empty result when the sink failed.
func stoppedRunResult(ctx context.Context, err error) types.AgentRunResult {
	if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return types.AgentRunResult{StopReason: coreadapters.StopReasonAborted}
	}
	return types.AgentRunResult{}
}
