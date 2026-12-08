package adapters

import (
	"encoding/json"
	"fmt"
	"slices"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
	"harness_cli/internal/sidecar"
)

// What the host may send on its own: agent.event notifications and gate.decide_tool_call requests.
// Both handlers run on the sidecar's reader goroutine. They hold stateMutex while they look at a run and
// while they emit to its sink, so the events of one run never overlap (R23). They never take startMutex.

// Gate decision words in gate_decision events, and the reasons of the adapter's own denies.
const (
	gateDecisionAllow            = "allow"
	gateDecisionDeny             = "deny"
	gateDecisionCapture          = "capture"
	methodField                  = "method"
	unknownRequestReason         = "is not a request Forge answers"
	unreadableGateRequestReason  = "the gate request could not be read"
	inactiveRunGateReason        = "the run is not active"
	decisionNotRecordedReason    = "the decision could not be recorded"
	gateMisconfiguredReason      = "no tool-call gate is configured"
	toolNotAllowedReasonTemplate = "%s is not one of the run's allowed tools"
	rejectedEventMessageTemplate = "dropped a %q event from the sidecar: %s"
)

// handlers returns the adapter's own handlers, given to the sidecar when it starts.
func (adapter *sidecarCoreAdapter) handlers() sidecar.Handlers {
	return sidecar.Handlers{OnNotification: adapter.handleNotification, OnRequest: adapter.handleRequest}
}

// handleNotification forwards one host event to its run's sink, or drops or rejects it (R10 to R13).
func (adapter *sidecarCoreAdapter) handleNotification(method string, params json.RawMessage) {
	// 1. Only agent.event notifications that can be read are looked at; anything else is dropped (R11).
	if method != notificationAgentEvent {
		return
	}
	var eventParams agentEventParams
	if err := json.Unmarshal(params, &eventParams); err != nil {
		return
	}

	// 2. Find the run. An unknown run, or one whose sink already failed, gets nothing (R11, R17).
	adapter.stateMutex.Lock()
	defer adapter.stateMutex.Unlock()
	run := adapter.activeRuns[eventParams.RunID]
	if run == nil || run.sinkError != nil {
		return
	}

	// 3. The host's own gate_decision is dropped: Forge records the decision it made itself (R13).
	if eventParams.Event.Type == EventTypeGateDecision {
		return
	}

	// 4. Forward the event, or emit one rejection error instead (R10, R12).
	event, err := hostEventFor(run.runID, eventParams.Event)
	if err != nil {
		stopRunAfterSinkFailure(run, err)
		return
	}
	// A failed emit has already stopped the run, so there is nothing more to do with the error here.
	if err := emitForRun(run, event); err != nil {
		return
	}
}

// handleRequest answers one sidecar request. Only gate.decide_tool_call is answered; it never returns an error.
func (adapter *sidecarCoreAdapter) handleRequest(method string, params json.RawMessage) (any, error) {
	if method != requestGateDecideToolCall {
		return nil, apperrors.NewErrInvalidInput(methodField, fmt.Sprintf("%q %s", method, unknownRequestReason))
	}
	return adapter.handleGateRequest(params), nil
}

// handleGateRequest answers one tool call the agent wants to make (R14 to R16). Every problem is a deny.
func (adapter *sidecarCoreAdapter) handleGateRequest(params json.RawMessage) models.ToolCallDecision {
	// 1. A request that cannot be read is denied.
	var gateParams gateRequestParams
	if err := json.Unmarshal(params, &gateParams); err != nil {
		return denyDecision(models.RuleInvalidRequest, unreadableGateRequestReason)
	}

	// 2. A request for a run that is not active is denied. Nothing is recorded: there is no run to record it in.
	adapter.stateMutex.Lock()
	defer adapter.stateMutex.Unlock()
	run := adapter.activeRuns[gateParams.RunID]
	if run == nil {
		return denyDecision(models.RuleInvalidRequest, inactiveRunGateReason)
	}
	if run.sinkError != nil {
		return denyDecision(models.RuleInvalidRequest, decisionNotRecordedReason)
	}

	// 3. Decide, using the run's own phase and profile.
	decision := adapter.decideForRun(run, gateParams)

	// 4. Record the decision before answering. A decision that cannot be recorded becomes a deny, and the run stops.
	if err := emitGateDecision(run, gateParams.ToolName, decision); err != nil {
		return denyDecision(models.RuleInvalidRequest, decisionNotRecordedReason)
	}
	return decision
}

// decideForRun checks the request against the run, then asks the decider (R14, R15).
// A capture never allows the tool to run.
func (adapter *sidecarCoreAdapter) decideForRun(run *activeRun, gateParams gateRequestParams) models.ToolCallDecision {
	if problem := gateRequestProblem(run, gateParams); problem != "" {
		return denyDecision(models.RuleInvalidRequest, problem)
	}
	if !slices.Contains(run.allowedTools, gateParams.ToolName) {
		return denyDecision(models.RuleToolNotAllowed, fmt.Sprintf(toolNotAllowedReasonTemplate, gateParams.ToolName))
	}
	if adapter.decider == nil {
		return denyDecision(models.RuleGateMisconfigured, gateMisconfiguredReason)
	}
	decision := adapter.decider.DecideToolCall(models.ToolCallRequest{
		Phase:       run.phase,
		ProfileName: run.profileName,
		ToolName:    gateParams.ToolName,
		InputJSON:   gateParams.InputJSON,
		TargetPath:  gateParams.TargetPath,
		EffectClass: gateParams.EffectClass,
	})
	if decision.Capture {
		decision.Allow = false
	}
	return decision
}

// denyDecision is a deny with a rule and a reason. It never captures.
func denyDecision(rule string, reason string) models.ToolCallDecision {
	return models.ToolCallDecision{Allow: false, Capture: false, Rule: rule, Reason: reason}
}

// emitGateDecision records the answer as one gate_decision event. The tool input is never put in the event.
// The caller holds stateMutex.
func emitGateDecision(run *activeRun, toolName string, decision models.ToolCallDecision) error {
	event, err := newEvent(run.runID, EventTypeGateDecision, GateDecisionData{
		ToolName: toolName, Decision: gateDecisionWord(decision), Reason: decision.Reason,
	})
	if err != nil {
		stopRunAfterSinkFailure(run, err)
		return err
	}
	return emitForRun(run, event)
}

// gateDecisionWord is capture, allow or deny.
func gateDecisionWord(decision models.ToolCallDecision) string {
	if decision.Capture {
		return gateDecisionCapture
	}
	if decision.Allow {
		return gateDecisionAllow
	}
	return gateDecisionDeny
}

// hostEventFor returns the host event to forward, or the rejection error event that replaces it (R10, R12).
// Missing or null data is forwarded as {}. The run id and a zero At come from Forge, not the host.
func hostEventFor(runID string, wireEvent agentWireEvent) (Event, error) {
	problem := hostEventProblem(runID, wireEvent)
	if problem != "" {
		message := fmt.Sprintf(rejectedEventMessageTemplate, firstRunes(wireEvent.Type, maxRejectedTypeRunes), problem)
		return newEvent(runID, EventTypeError, ErrorData{Message: message, Code: SidecarEventRejectedCode})
	}
	data := wireEvent.Data
	if isMissingJSON(data) {
		data = json.RawMessage("{}")
	}
	return Event{RunID: runID, Type: wireEvent.Type, Data: data}, nil
}

// firstRunes cuts text to at most limit runes, so a long host value never floods the event log.
func firstRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// emitForRun sends one event to the run's sink. On failure it stops the run (R17). The caller holds stateMutex.
func emitForRun(run *activeRun, event Event) error {
	if err := run.sink.Emit(event); err != nil {
		stopRunAfterSinkFailure(run, err)
		return err
	}
	return nil
}

// stopRunAfterSinkFailure keeps the first failure and cancels the pending agent.run call. The caller holds stateMutex.
func stopRunAfterSinkFailure(run *activeRun, err error) {
	if run.sinkError == nil {
		run.sinkError = err
	}
	run.cancelCall()
}
