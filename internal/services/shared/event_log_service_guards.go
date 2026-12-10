package shared

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/pipelinemodels"
)

// sessionIdentifierPattern is what a session id must look like before it becomes a file name,
// so an id such as "../state" can never escape sessions/.
const sessionIdentifierPattern = "^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"

// safeSessionIdentifier is sessionIdentifierPattern, compiled once.
var safeSessionIdentifier = regexp.MustCompile(sessionIdentifierPattern)

// Reasons given by the event and session id checks.
const (
	requiredReason             = "is required"
	notAJSONObjectReason       = "must be a JSON object"
	unsafeSessionIDReason      = "must match " + sessionIdentifierPattern
	badCostReason              = "must be a finite number of 0 or more"
	undecodableRunFinishedText = "is not a valid run_finished payload"
)

// guardEventIsValid checks the run id, the type and the data of an event. Nothing is written when it fails.
func (service *eventLogService) guardEventIsValid(event eventadapters.Event) error {
	if strings.TrimSpace(event.RunID) == "" {
		return service.rejectEvent("run_id", requiredReason)
	}
	if !isKnownEventType(event.Type) {
		return service.rejectEvent("type", fmt.Sprintf("%q is not a known event type", event.Type))
	}
	// No data at all is stored as {}; anything else must already be one JSON object.
	if len(event.Data) > 0 && !eventadapters.IsJSONObject(event.Data) {
		return service.rejectEvent("data", notAJSONObjectReason)
	}
	return nil
}

// guardRunFinishedIsValid decodes and checks the payload of a run_finished event: safe session
// ids and a cost of 0 or more. For any other event type it returns an empty payload and no error.
func (service *eventLogService) guardRunFinishedIsValid(event eventadapters.Event) (eventadapters.RunFinishedData, error) {
	if event.Type != eventadapters.EventTypeRunFinished {
		return eventadapters.RunFinishedData{}, nil
	}

	var finishedRun eventadapters.RunFinishedData
	if err := json.Unmarshal(event.Data, &finishedRun); err != nil {
		return eventadapters.RunFinishedData{}, service.rejectEvent("data", undecodableRunFinishedText)
	}
	if !isSafeSessionIdentifier(finishedRun.SessionID) {
		return eventadapters.RunFinishedData{}, service.rejectEvent("session_id", unsafeSessionIDReason)
	}
	if finishedRun.ResumedFromSessionID != "" && !isSafeSessionIdentifier(finishedRun.ResumedFromSessionID) {
		return eventadapters.RunFinishedData{}, service.rejectEvent("resumed_from_session_id", unsafeSessionIDReason)
	}
	if !isValidCost(finishedRun.Usage.CostUSD) {
		return eventadapters.RunFinishedData{}, service.rejectEvent("usage.cost_usd", badCostReason)
	}
	return finishedRun, nil
}

// guardSessionIdentifierIsSafe checks a session id given to FindSession.
func guardSessionIdentifierIsSafe(sessionID string) error {
	if !isSafeSessionIdentifier(sessionID) {
		return sharederrors.NewErrInvalidInput("session_id", unsafeSessionIDReason)
	}
	return nil
}

// rejectEvent logs and returns ErrInvalidEvent for one field.
func (service *eventLogService) rejectEvent(field string, reason string) error {
	service.logger.Error("an invalid event was refused", "field", field, "reason", reason)
	return sharederrors.NewErrInvalidEvent(field, reason)
}

// isKnownEventType reports whether eventType is exactly one of the twelve event types.
func isKnownEventType(eventType string) bool {
	// The pipeline's own two event types are known too (S69), so its progress is not refused.
	if eventType == pipelinemodels.PipelineEventTypeStep || eventType == pipelinemodels.PipelineEventTypeFinished {
		return true
	}
	for _, knownEventType := range eventadapters.EventTypes {
		if eventType == knownEventType {
			return true
		}
	}
	return false
}

// isSafeSessionIdentifier reports whether a session id may be used as a file name.
func isSafeSessionIdentifier(sessionID string) bool {
	return safeSessionIdentifier.MatchString(sessionID)
}

// isValidCost reports whether a cost is a real number of 0 or more.
func isValidCost(costUSD float64) bool {
	return costUSD >= 0 && !math.IsInf(costUSD, 0) && !math.IsNaN(costUSD)
}
