package adapters

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"

	"harness_cli/internal/apperrors/sharederrors"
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
func NewScriptedCoreAdapter(scriptPath string) (CoreAdapter, error) {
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
func (adapter *scriptedCoreAdapter) Run(ctx context.Context, request AgentRunRequest, sink EventSink) (AgentRunResult, error) {
	// 1. A run whose context is already cancelled does nothing.
	if err := ctx.Err(); err != nil {
		return AgentRunResult{StopReason: StopReasonAborted}, err
	}
	// 2. Find the first matching entry and spend one of its uses.
	entryIndex, err := adapter.findCoreEntry(request)
	if err != nil {
		return AgentRunResult{}, err
	}
	entry := adapter.script.Core[entryIndex]

	// 3. Build the events and the result the entry replays.
	run, err := buildScriptedRun(request, entry, entryIndex)
	if err != nil {
		return AgentRunResult{}, err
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
func (adapter *scriptedCoreAdapter) findCoreEntry(request AgentRunRequest) (int, error) {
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
func (adapter *scriptedCoreAdapter) coreEntryMatches(entryIndex int, entry scriptCoreEntry, request AgentRunRequest) bool {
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
func entryLacksStructuredOutput(entry scriptCoreEntry, request AgentRunRequest) bool {
	if entry.Result == nil || len(request.OutputSchemaJSON) == 0 {
		return false
	}
	structuredOutputText := strings.TrimSpace(string(entry.Result.StructuredOutputJSON))
	return structuredOutputText == "" || structuredOutputText == "null"
}

// scriptedRun is what one matched entry replays: the events in order, the result to return and,
// for a failure entry, the upstream error to return after the events.
type scriptedRun struct {
	events        []Event
	result        AgentRunResult
	upstreamError error
}

// buildScriptedRun turns the matched entry into the run it replays.
func buildScriptedRun(request AgentRunRequest, entry scriptCoreEntry, entryIndex int) (scriptedRun, error) {
	if entry.Failure != nil {
		return buildFailureRun(request, *entry.Failure, entryIndex)
	}
	return buildResultRun(request, *entry.Result, entry.Events)
}

// buildResultRun replays a result entry: its scripted events, then its result.
// A blank usage model takes the request's model.
func buildResultRun(request AgentRunRequest, scriptedResult AgentRunResult, scriptedEvents []scriptEvent) (scriptedRun, error) {
	result := scriptedResult
	result.Usage = usageWithModel(result.Usage, request.Model)

	middleEvents := []Event{}
	for _, scriptedEvent := range scriptedEvents {
		middleEvents = append(middleEvents, Event{RunID: request.RunID, Type: scriptedEvent.Type, Data: scriptedEvent.Data})
	}

	events, err := wrapRunEvents(request, result, middleEvents)
	if err != nil {
		return scriptedRun{}, err
	}
	return scriptedRun{events: events, result: result}, nil
}

// buildFailureRun replays a failure entry: one error event, stop reason error and ErrCoreUpstream.
// The session id is the resumed one when there is one, else scripted-failed-<entry index>.
func buildFailureRun(request AgentRunRequest, failure scriptFailure, entryIndex int) (scriptedRun, error) {
	sessionID := request.ResumeSessionID
	if sessionID == "" {
		sessionID = fmt.Sprintf("scripted-failed-%d", entryIndex)
	}
	result := AgentRunResult{SessionID: sessionID, StopReason: StopReasonError, Usage: usageWithModel(failure.Usage, request.Model)}

	errorEvent, err := newEvent(request.RunID, EventTypeError, ErrorData{Message: failure.Message, Code: scriptedFailureErrorCode})
	if err != nil {
		return scriptedRun{}, err
	}
	events, err := wrapRunEvents(request, result, []Event{errorEvent})
	if err != nil {
		return scriptedRun{}, err
	}
	return scriptedRun{events: events, result: result, upstreamError: sharederrors.NewErrCoreUpstream(failure.Message)}, nil
}

// wrapRunEvents puts run_started before the middle events, and usage and run_finished after them.
func wrapRunEvents(request AgentRunRequest, result AgentRunResult, middleEvents []Event) ([]Event, error) {
	runStarted, err := newEvent(request.RunID, EventTypeRunStarted, RunStartedData{
		ProfileName: request.ProfileName, Model: request.Model, ResumeSessionID: request.ResumeSessionID,
	})
	if err != nil {
		return nil, err
	}
	usage, err := newEvent(request.RunID, EventTypeUsage, UsageData{Usage: result.Usage})
	if err != nil {
		return nil, err
	}
	runFinished, err := newEvent(request.RunID, EventTypeRunFinished, RunFinishedData{
		ProfileName: request.ProfileName, SessionID: result.SessionID, ResumedFromSessionID: request.ResumeSessionID,
		StopReason: result.StopReason, NumTurns: result.NumTurns, Usage: result.Usage,
	})
	if err != nil {
		return nil, err
	}

	events := []Event{runStarted}
	events = append(events, middleEvents...)
	return append(events, usage, runFinished), nil
}

// newEvent encodes a payload into an event of the run. At stays zero: the event log stamps it.
func newEvent(runID string, eventType string, payload any) (Event, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return Event{}, err
	}
	return Event{RunID: runID, Type: eventType, Data: data}, nil
}

// usageWithModel fills a blank usage model with the request's model.
func usageWithModel(usage Usage, requestModel string) Usage {
	if usage.Model == "" {
		usage.Model = requestModel
	}
	return usage
}

// emitEvents sends the events in order. It checks the context before each one and stops at the
// first cancelled context or sink error, returning that error unchanged.
func emitEvents(ctx context.Context, sink EventSink, events []Event) error {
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
func stoppedRunResult(ctx context.Context, err error) AgentRunResult {
	if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return AgentRunResult{StopReason: StopReasonAborted}
	}
	return AgentRunResult{}
}
