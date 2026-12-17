package eventadapters

import (
	"time"

	"harness_cli/internal/types"
)

// EmitBestEffort sends one event that only shows what is going on, such as progress or a wait for the user. Losing
// such an event must never stop the work, so a failure is not returned. It is not lost either: the event log writes
// its own failures to the log. Events with a cost or a gate decision do not use this function.
func EmitBestEffort(sink types.EventSink, runID string, eventType string, payload any) {
	_ = EmitPayload(sink, runID, eventType, payload)
}

// EmitPayload builds one event from its payload and sends it. The caller decides what a failure means.
func EmitPayload(sink types.EventSink, runID string, eventType string, payload any) error {
	event, err := NewEvent(runID, eventType, payload)
	if err != nil {
		return err
	}
	return sink.Emit(event)
}

// maxRepairCauseRunes is how much of a problem the cause of a repair event keeps.
const maxRepairCauseRunes = 200

// EmitRepair says that the agent is asked to repair its work: what is wrong and which repair this is, 1 for the first.
func EmitRepair(sink types.EventSink, runID string, cause string, attempt int) {
	causeRunes := []rune(cause)
	if len(causeRunes) > maxRepairCauseRunes {
		cause = string(causeRunes[:maxRepairCauseRunes]) + "…"
	}
	EmitBestEffort(sink, runID, EventTypeRepair, types.RepairData{Cause: cause, Attempt: attempt})
}

// ModelCall is what one finished call of a judge or a helper model looked like.
type ModelCall struct {
	Role           string
	Provider       string
	RequestedModel string // named in the event when the call reported no model
	Usage          types.Usage
	Duration       time.Duration
	Err            error // nil when the call worked
}

// EmitModelCall sends the one model_call event of a finished call.
func EmitModelCall(sink types.EventSink, runID string, call ModelCall) {
	usage := UsageWithModel(call.Usage, call.RequestedModel)
	data := types.ModelCallData{
		Role:           call.Role,
		Provider:       call.Provider,
		Model:          usage.Model,
		InputTokens:    usage.InputTokens,
		OutputTokens:   usage.OutputTokens,
		ThinkingTokens: usage.ThinkingTokens,
		DurationMS:     call.Duration.Milliseconds(),
		Result:         ModelCallResultOK,
		CostUSD:        knownCostOf(usage),
		CostSource:     usage.CostSource,
	}
	if call.Err != nil {
		data.Result = ModelCallResultError
	}
	if data.CostUSD == nil {
		data.CostSource = types.CostSourceUnknown
	}
	EmitBestEffort(sink, runID, EventTypeModelCall, data)
}

// knownCostOf returns the cost of a usage, or nil when nobody knows it. A cost of 0 without a source was never priced
// (Codex, a failed call), so it is unknown too.
func knownCostOf(usage types.Usage) *float64 {
	if usage.CostSource == types.CostSourceUnknown {
		return nil
	}
	if usage.CostSource == "" && usage.CostUSD == 0 {
		return nil
	}
	return &usage.CostUSD
}
