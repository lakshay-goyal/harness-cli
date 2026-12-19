package testutil

import (
	"strings"
	"sync"

	"harness_cli/internal/types"
)

// Text the fake redactor writes in place of a secret, and the broken text it returns on request.
const (
	redactedSecretMarker = "[REDACTED]"
	brokenRedactionText  = "not json"
)

// RecordingEventSink keeps every event it is given. When FailOnCall > 0, that call (1-based)
// returns ErrDiskFull and the event is not kept.
type RecordingEventSink struct {
	mutex      sync.Mutex
	Events     []types.Event
	FailOnCall int
	calls      int
}

// Emit keeps the event, or fails on the call named by FailOnCall.
func (sink *RecordingEventSink) Emit(event types.Event) error {
	sink.mutex.Lock()
	defer sink.mutex.Unlock()
	sink.calls++
	if sink.FailOnCall > 0 && sink.calls == sink.FailOnCall {
		return ErrDiskFull
	}
	sink.Events = append(sink.Events, event)
	return nil
}

// RecordingBuildCostRecorder keeps every cost it is given and returns Err when Err is set.
type RecordingBuildCostRecorder struct {
	AddedCostsUSD     []float64
	EstimateFlags     []bool // the isEstimate given with every cost
	Err               error
	UnknownCostTokens []int // every token count given to AddUnknownCostTokens
	UnknownCostErr    error // returned by AddUnknownCostTokens when set
	CodexTokens       []int // every token count given to AddCodexUsage
}

// AddCodexUsage keeps the token count of one Codex call.
func (recorder *RecordingBuildCostRecorder) AddCodexUsage(tokens int) error {
	recorder.CodexTokens = append(recorder.CodexTokens, tokens)
	return nil
}

// AddUnknownCostTokens keeps the token count of a run whose cost is unknown, or returns UnknownCostErr without keeping it.
func (recorder *RecordingBuildCostRecorder) AddUnknownCostTokens(tokens int) error {
	if recorder.UnknownCostErr != nil {
		return recorder.UnknownCostErr
	}
	recorder.UnknownCostTokens = append(recorder.UnknownCostTokens, tokens)
	return nil
}

// AddBuildCost keeps the cost, or returns Err without keeping it.
func (recorder *RecordingBuildCostRecorder) AddBuildCost(costUSD float64, isEstimate bool) error {
	if recorder.Err != nil {
		return recorder.Err
	}
	recorder.AddedCostsUSD = append(recorder.AddedCostsUSD, costUSD)
	recorder.EstimateFlags = append(recorder.EstimateFlags, isEstimate)
	return nil
}

// ReplacingEventRedactor replaces every Secret with "[REDACTED]"; with BreakJSON set it returns "not json".
type ReplacingEventRedactor struct {
	Secret    string
	BreakJSON bool
}

// RedactText returns the text with the secret replaced, or broken text when BreakJSON is set.
func (redactor ReplacingEventRedactor) RedactText(text string) string {
	if redactor.BreakJSON {
		return brokenRedactionText
	}
	if redactor.Secret == "" {
		return text
	}
	return strings.ReplaceAll(text, redactor.Secret, redactedSecretMarker)
}
