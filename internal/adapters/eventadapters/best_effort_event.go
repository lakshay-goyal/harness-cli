package eventadapters

import (
	"encoding/json"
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

// EmitPayloadAt is EmitPayload with the event time fixed by the caller, so a duration measured at the same
// moment and the event's stored time can never drift apart under load. A failure is best effort, as with
// EmitBestEffort.
func EmitPayloadAt(sink types.EventSink, runID string, eventType string, payload any, at time.Time) {
	event, err := NewEvent(runID, eventType, payload)
	if err != nil {
		return
	}
	event.At = at
	_ = sink.Emit(event)
}

// maxRepairCauseRunes is how much of a problem the cause of a repair event keeps.
const maxRepairCauseRunes = 200

// EmitRepair says that the agent is asked to repair its work: what is wrong and which repair this is, 1 for the first.
// It sends the whole cause. The event log removes the secrets first and then calls ShortenRepairCause (D102).
func EmitRepair(sink types.EventSink, runID string, cause string, attempt int) {
	EmitBestEffort(sink, runID, EventTypeRepair, types.RepairData{Cause: cause, Attempt: attempt})
}

// EmitRepairWithCost sends one repair event with the repair's cost when known.
func EmitRepairWithCost(sink types.EventSink, runID string, cause string, attempt int, costUSD *float64) {
	EmitBestEffort(sink, runID, EventTypeRepair, types.RepairData{Cause: cause, Attempt: attempt, CostUSD: costUSD})
}

// ShortenRepairCause cuts a long cause in the data of a repair event. Data that is not a repair comes back as it is.
func ShortenRepairCause(data json.RawMessage) json.RawMessage {
	var repair types.RepairData
	if err := json.Unmarshal(data, &repair); err != nil {
		return data
	}
	causeRunes := []rune(repair.Cause)
	if len(causeRunes) <= maxRepairCauseRunes {
		return data
	}
	repair.Cause = string(causeRunes[:maxRepairCauseRunes]) + "…"
	shortened, err := json.Marshal(repair)
	if err != nil {
		return data
	}
	return shortened
}

// maxModelCallErrorRunes is how much of its error the event of a failed model call keeps.
const maxModelCallErrorRunes = 500

// ShortenModelCallError cuts a long error in the data of a model_call event. Other data comes back as it is.
func ShortenModelCallError(data json.RawMessage) json.RawMessage {
	var modelCall types.ModelCallData
	if err := json.Unmarshal(data, &modelCall); err != nil {
		return data
	}
	errorRunes := []rune(modelCall.Error)
	if len(errorRunes) <= maxModelCallErrorRunes {
		return data
	}
	modelCall.Error = string(errorRunes[:maxModelCallErrorRunes]) + "…"
	shortened, err := json.Marshal(modelCall)
	if err != nil {
		return data
	}
	return shortened
}

// ModelCall is what one finished call of a judge, a phase task or a helper model looked like.
type ModelCall struct {
	Role           string
	Provider       string
	RequestedModel string // named in the event when the call reported no model
	Usage          types.Usage
	Duration       time.Duration
	Err            error // nil when the call worked
	// ThinkingLevel is the level the call sent: off, low, medium or high. Blank is written as "unknown".
	ThinkingLevel string
	// FinishReason is why the model stopped, or "" when the call does not report it.
	FinishReason string
	// GenerationID is OpenRouter's id of the call, or "" when the call has none.
	GenerationID string
}

// EmitModelCall sends the one model_call event of a finished call. A value nobody measured is "unknown", never 0.
// It sends the whole error text. The event log removes the secrets first and then calls ShortenModelCallError.
func EmitModelCall(sink types.EventSink, runID string, call ModelCall) {
	usage := UsageWithModel(call.Usage, call.RequestedModel)
	thinkingTokens, thinkingKnown := measuredThinkingTokens(usage)
	answerTokens := measuredAnswerTokens(usage, thinkingTokens, thinkingKnown)
	data := types.ModelCallData{
		Role:           call.Role,
		Provider:       call.Provider,
		Model:          usage.Model,
		InputTokens:    usage.InputTokens,
		OutputTokens:   usage.OutputTokens,
		ThinkingTokens: thinkingTokens,
		ThinkingMS:     measuredThinkingMS(usage),
		AnswerTokens:   answerTokens,
		DurationMS:     call.Duration.Milliseconds(),
		Result:         ModelCallResultOK,
		CostUSD:        knownCostOf(usage),
		CostSource:     usage.CostSource,
		ThinkingLevel:  thinkingLevelText(call.ThinkingLevel),
		FinishReason:   call.FinishReason,
		GenerationID:   call.GenerationID,
	}
	if call.Err != nil {
		data.Result = ModelCallResultError
		data.Error = call.Err.Error()
	}
	if data.CostUSD == nil {
		data.CostSource = types.CostSourceUnknown
	}
	EmitBestEffort(sink, runID, EventTypeModelCall, data)
}

// thinkingLevelText writes the level that was sent, or "unknown" when the call named none.
func thinkingLevelText(level string) string {
	if level == "" {
		return types.MeasuredUnknown
	}
	return level
}

// measuredThinkingTokens returns the measured thinking token count, or "unknown" when nobody measured it.
func measuredThinkingTokens(usage types.Usage) (any, bool) {
	if usage.ThinkingTokensKnown || usage.ThinkingTokens > 0 {
		return usage.ThinkingTokens, true
	}
	return types.MeasuredUnknown, false
}

// measuredAnswerTokens returns output tokens minus measured thinking tokens, or "unknown" when either is unknown.
func measuredAnswerTokens(usage types.Usage, thinkingTokens any, thinkingKnown bool) any {
	if !thinkingKnown {
		return types.MeasuredUnknown
	}
	if usage.OutputTokens == 0 && !usage.ThinkingTokensKnown && usage.ThinkingTokens == 0 {
		return types.MeasuredUnknown
	}
	thinking, ok := thinkingTokens.(int)
	if !ok {
		return types.MeasuredUnknown
	}
	answerTokens := usage.OutputTokens - thinking
	if answerTokens < 0 {
		answerTokens = 0
	}
	return answerTokens
}

// measuredThinkingMS returns the measured thinking time in milliseconds, or "unknown" when nobody measured it.
func measuredThinkingMS(usage types.Usage) any {
	if usage.ThinkingMSKnown || usage.ThinkingMS > 0 {
		return usage.ThinkingMS
	}
	return types.MeasuredUnknown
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
