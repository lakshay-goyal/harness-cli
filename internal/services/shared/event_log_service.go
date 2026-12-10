package shared

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"strings"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/repositories/sharedrepositories"
)

// maxEventDataBytes is the largest event data stored as it is; larger data is replaced by a marker.
const maxEventDataBytes = 65536

// Data stored instead of the real data when it cannot be kept.
const (
	emptyEventData           = `{}`
	redactionFailedEventData = `{"redaction_failed":true}`
	truncatedEventDataFormat = `{"truncated":true,"original_bytes":%d}`
)

// EventLogService is the EventSink every run writes to. It logs events, keeps session records and adds build cost.
// It is used by one goroutine at a time; callers that fan out buffer events per worker and forward them afterwards.
type EventLogService interface {
	eventadapters.EventSink
	// ListEvents returns the events of one run in file order (every event when runID is blank).
	ListEvents(runID string) ([]eventadapters.Event, error)
	// FindSession returns the saved record of one agent session.
	FindSession(sessionID string) (*coreadapters.SessionRecord, error)
}

// BuildCostRecorder adds a run's cost to the project's build cost. S03's PhaseService satisfies it.
type BuildCostRecorder interface {
	AddBuildCost(costUSD float64) error
}

// EventRedactor removes secrets from event text. S13 supplies the real one through wiring.
type EventRedactor interface {
	RedactText(text string) string
}

type passThroughEventRedactor struct{}

// NewPassThroughEventRedactor returns a redactor that changes nothing (used until S13 is wired).
func NewPassThroughEventRedactor() EventRedactor {
	return passThroughEventRedactor{}
}

// RedactText returns the text unchanged.
func (passThroughEventRedactor) RedactText(text string) string {
	return text
}

type eventLogService struct {
	eventRepository   sharedrepositories.EventRepository
	sessionRepository sharedrepositories.SessionRepository
	buildCostRecorder BuildCostRecorder
	redactor          EventRedactor
	logger            *slog.Logger
	currentTime       func() time.Time
}

// NewEventLogService builds the service. Every dependency is passed in, so tests can use memory stores and a fixed clock.
func NewEventLogService(
	eventRepository sharedrepositories.EventRepository,
	sessionRepository sharedrepositories.SessionRepository,
	buildCostRecorder BuildCostRecorder,
	redactor EventRedactor,
	logger *slog.Logger,
	currentTime func() time.Time,
) EventLogService {
	return &eventLogService{
		eventRepository:   eventRepository,
		sessionRepository: sessionRepository,
		buildCostRecorder: buildCostRecorder,
		redactor:          redactor,
		logger:            logger,
		currentTime:       currentTime,
	}
}

// Emit stores one event in events.jsonl. For a run_finished event it also saves the session
// record and adds the run's new cost to the build cost, in that order.
func (service *eventLogService) Emit(event eventadapters.Event) error {
	// 1. Check the event, and the run_finished payload, before anything is written.
	if err := service.guardEventIsValid(event); err != nil {
		return err
	}
	finishedRun, err := service.guardRunFinishedIsValid(event)
	if err != nil {
		return err
	}

	// 2. Prepare what is stored: redacted, capped data, the time and the schema version.
	event.Data = service.prepareEventData(event.Data)
	if event.At.IsZero() {
		event.At = service.currentTime()
	}
	event.SchemaVersion = eventadapters.CurrentEventSchemaVersion

	// 3. Append the event as one line. The log is the record of what happened, so it is written first.
	if err := service.eventRepository.AppendEvent(event); err != nil {
		service.logger.Error("appending an event failed", "run_id", event.RunID, "type", event.Type, "error", err)
		return sharederrors.NewErrSavingEvent(err)
	}

	// 4. Only a finished run has a session record and a cost.
	if event.Type != eventadapters.EventTypeRunFinished {
		return nil
	}

	// 5. Load the session's own record and the record of the session it resumed (if any).
	ownRecord, resumedRecord, err := service.findFinishedRunRecords(finishedRun)
	if err != nil {
		return err
	}

	// 6. Work out the new cost before the record is overwritten, then save the record.
	costIncrement := computeCostIncrement(finishedRun.Usage.CostUSD, resumedRecord)
	sessionRecord := service.updatedSessionRecord(ownRecord, event.RunID, finishedRun)
	if err := service.sessionRepository.SaveSession(sessionRecord); err != nil {
		service.logger.Error("saving a session record failed", "session_id", finishedRun.SessionID, "error", err)
		return sharederrors.NewErrSavingSession(finishedRun.SessionID, err)
	}

	// 7. Add the run's new cost to the build cost (an estimate, never billing data).
	return service.addBuildCost(costIncrement)
}

// ListEvents returns the events of one run in file order; a blank runID returns every event.
func (service *eventLogService) ListEvents(runID string) ([]eventadapters.Event, error) {
	allEvents, err := service.eventRepository.ListEvents()
	if err != nil {
		service.logger.Error("loading events failed", "error", err)
		return nil, sharederrors.NewErrLoadingEvents(err)
	}

	if strings.TrimSpace(runID) == "" {
		return allEvents, nil
	}
	runEvents := []eventadapters.Event{}
	for _, event := range allEvents {
		if event.RunID == runID {
			runEvents = append(runEvents, event)
		}
	}
	return runEvents, nil
}

// FindSession returns the saved record of one agent session.
func (service *eventLogService) FindSession(sessionID string) (*coreadapters.SessionRecord, error) {
	if err := guardSessionIdentifierIsSafe(sessionID); err != nil {
		return nil, err
	}

	record, err := service.sessionRepository.FindSession(sessionID)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, sharederrors.NewErrSessionNotFound(sessionID)
	}
	if err != nil {
		service.logger.Error("loading a session record failed", "session_id", sessionID, "error", err)
		return nil, sharederrors.NewErrLoadingSession(sessionID, err)
	}
	return record, nil
}

// prepareEventData returns the data to store: {} for no data, then the redacted data, or a
// marker when redaction broke the JSON or the data is larger than maxEventDataBytes.
func (service *eventLogService) prepareEventData(data json.RawMessage) json.RawMessage {
	if len(data) == 0 {
		return json.RawMessage(emptyEventData)
	}

	redactedData := []byte(service.redactor.RedactText(string(data)))
	if !eventadapters.IsJSONObject(redactedData) {
		// Never store the raw text: it may still hold the secret the redactor tried to remove.
		return json.RawMessage(redactionFailedEventData)
	}
	if len(redactedData) > maxEventDataBytes {
		return json.RawMessage(fmt.Sprintf(truncatedEventDataFormat, len(redactedData)))
	}
	return redactedData
}

// findFinishedRunRecords loads the record of the run's own session and of the session it resumed.
// Either may be nil when it was never saved. A session resumed in place is read once and returned twice.
func (service *eventLogService) findFinishedRunRecords(finishedRun eventadapters.RunFinishedData) (*coreadapters.SessionRecord, *coreadapters.SessionRecord, error) {
	ownRecord, err := service.findSessionRecordIfSaved(finishedRun.SessionID)
	if err != nil {
		return nil, nil, err
	}
	if finishedRun.ResumedFromSessionID == finishedRun.SessionID {
		return ownRecord, ownRecord, nil
	}

	resumedRecord, err := service.findSessionRecordIfSaved(finishedRun.ResumedFromSessionID)
	if err != nil {
		return nil, nil, err
	}
	return ownRecord, resumedRecord, nil
}

// findSessionRecordIfSaved loads a session record. It returns nil without an error when the id is
// blank or there is no record yet, and ErrLoadingSession when the record cannot be read.
func (service *eventLogService) findSessionRecordIfSaved(sessionID string) (*coreadapters.SessionRecord, error) {
	if sessionID == "" {
		return nil, nil
	}

	record, err := service.sessionRepository.FindSession(sessionID)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		service.logger.Error("loading a session record failed", "session_id", sessionID, "error", err)
		return nil, sharederrors.NewErrLoadingSession(sessionID, err)
	}
	return record, nil
}

// computeCostIncrement returns the cost this run added. When the run resumed a session with a
// record, a report at least as large as that session's last report is a running total, so only
// the difference is new; a smaller report started again from zero and is new as a whole.
func computeCostIncrement(reportedCostUSD float64, resumedRecord *coreadapters.SessionRecord) float64 {
	if resumedRecord == nil {
		return reportedCostUSD
	}
	previousCostUSD := resumedRecord.LastReportedCostUSD
	if reportedCostUSD >= previousCostUSD {
		return reportedCostUSD - previousCostUSD
	}
	return reportedCostUSD
}

// updatedSessionRecord returns the record to save for the finished run: a new record, or the
// existing one with one more run.
func (service *eventLogService) updatedSessionRecord(existingRecord *coreadapters.SessionRecord, runID string, finishedRun eventadapters.RunFinishedData) *coreadapters.SessionRecord {
	now := service.currentTime()
	record := &coreadapters.SessionRecord{
		SchemaVersion: coreadapters.CurrentSessionRecordSchemaVersion,
		SessionID:     finishedRun.SessionID,
		CreatedAt:     now,
	}
	if existingRecord != nil {
		record.CreatedAt = existingRecord.CreatedAt
		record.RunCount = existingRecord.RunCount
	}

	record.RunCount++
	record.RunID = runID
	record.ProfileName = finishedRun.ProfileName
	record.ResumedFromSessionID = finishedRun.ResumedFromSessionID
	record.StopReason = finishedRun.StopReason
	record.Usage = finishedRun.Usage
	record.LastReportedCostUSD = finishedRun.Usage.CostUSD
	record.UpdatedAt = now
	return record
}

// addBuildCost adds a cost to the build cost. A cost of 0 does not call the recorder.
func (service *eventLogService) addBuildCost(costUSD float64) error {
	if costUSD == 0 {
		return nil
	}
	if err := service.buildCostRecorder.AddBuildCost(costUSD); err != nil {
		service.logger.Error("adding the run cost to the build cost failed", "cost_usd", costUSD, "error", err)
		return sharederrors.NewErrRecordingBuildCost(err)
	}
	return nil
}
