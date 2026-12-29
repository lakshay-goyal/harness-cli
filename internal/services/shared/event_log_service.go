package shared

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// maxEventDataBytes is the largest event data stored as it is; larger data is replaced by a marker.
const maxEventDataBytes = 65536

// Data stored instead of the real data when it cannot be kept.
const (
	emptyEventData           = `{}`
	redactionFailedEventData = `{"redaction_failed":true}`
	truncatedEventDataFormat = `{"truncated":true,"original_bytes":%d}`
)

type passThroughEventRedactor struct{}

// NewPassThroughEventRedactor returns a redactor that changes nothing (used until S13 is wired).
func NewPassThroughEventRedactor() types.EventRedactor {
	return passThroughEventRedactor{}
}

// RedactText returns the text unchanged.
func (passThroughEventRedactor) RedactText(text string) string {
	return text
}

type eventLogService struct {
	eventRepository     types.EventRepository
	sessionRepository   types.SessionRepository
	buildCostRecorder   types.BuildCostRecorder
	redactor            types.EventRedactor
	eventTextRepository types.EventTextRepository
	logger              *slog.Logger
	currentTime         func() time.Time
	storageRunID        string // invocation run folder for every event; "" stores each event under its own RunID

	// emitMutex lets one Emit or AppendEvent run at a time, because research workers emit in parallel (ADR 0005). It guards the
	// three fields below, the order of the lines in the file, and the session and cost records.
	emitMutex    sync.Mutex
	lastSequence int64                // the seq of the event this process wrote last
	currentPhase string               // the phase that is open now, "" between phases
	runStartedAt map[string]time.Time // run id to the time of the run's first event
}

// NewEventLogService builds the service. Every dependency is passed in, so tests can use memory stores and a fixed clock.
func NewEventLogService(
	eventRepository types.EventRepository,
	sessionRepository types.SessionRepository,
	buildCostRecorder types.BuildCostRecorder,
	redactor types.EventRedactor,
	eventTextRepository types.EventTextRepository,
	logger *slog.Logger,
	currentTime func() time.Time,
	storageRunID ...string,
) types.EventLogService {
	configuredRunID := ""
	if len(storageRunID) > 0 {
		configuredRunID = strings.TrimSpace(storageRunID[0])
	}
	return &eventLogService{
		eventRepository:     eventRepository,
		sessionRepository:   sessionRepository,
		buildCostRecorder:   buildCostRecorder,
		redactor:            redactor,
		eventTextRepository: eventTextRepository,
		logger:              logger,
		currentTime:         currentTime,
		storageRunID:        configuredRunID,
		runStartedAt:        map[string]time.Time{},
	}
}

// Emit stores one event in events.jsonl. For a run_finished event it also saves the session
// record and adds the run's new cost to the build cost, in that order. A model call of the chat or of Codex has no
// run_finished event, so its model_call event is counted. Many goroutines may call it at once.
func (service *eventLogService) Emit(event types.Event) error {
	// 1. Check the event, and the run_finished payload, before anything is written.
	if err := service.guardEventIsValid(event); err != nil {
		return err
	}
	finishedRun, err := service.guardRunFinishedIsValid(event)
	if err != nil {
		return err
	}

	// 2. From here on one event at a time, so the numbers rise in the order of the lines.
	service.emitMutex.Lock()
	defer service.emitMutex.Unlock()

	// 3. Store it as one line. The log is the record of what happened, so it is written first.
	saveError := service.storeEvent(event)

	// 4. A call of the chat or of Codex is counted, also when the line could not be written: the call did happen, and no
	//    caller sends the event again.
	if event.Type == eventadapters.EventTypeModelCall {
		return firstError(saveError, service.recordModelCall(event))
	}
	if saveError != nil || event.Type != eventadapters.EventTypeRunFinished {
		return saveError
	}

	// 5. A finished run has a session record and a cost.
	return service.recordFinishedRun(event.RunID, finishedRun)
}

// firstError returns the first of two errors that is not nil. The event log has logged both.
func firstError(first error, second error) error {
	if first != nil {
		return first
	}
	return second
}

// AppendEvent stores one event of a run that another program already recorded, such as an agent eval in its sandbox.
// It gets a number like every event, but no session record and no build cost.
func (service *eventLogService) AppendEvent(event types.Event) error {
	if err := service.guardEventIsValid(event); err != nil {
		return err
	}
	service.emitMutex.Lock()
	defer service.emitMutex.Unlock()
	return service.storeEvent(event)
}

// storeEvent adds the version, the times, the phase and the number, redacts and caps the data, and appends the line.
// The caller holds emitMutex.
func (service *eventLogService) storeEvent(event types.Event) error {
	event.Seq = service.nextSequence()
	event.Phase = service.phaseOfEvent(event)
	event.Data = service.prepareEventData(event)
	event.SchemaVersion = eventadapters.CurrentEventSchemaVersion
	if event.At.IsZero() {
		event.At = service.currentTime()
	}
	event.ElapsedMS = service.elapsedSinceRunStart(event)

	if err := service.eventRepository.AppendEvent(event); err != nil {
		service.logger.Error("appending an event failed", "run_id", event.RunID, "type", event.Type, "error", err)
		return sharederrors.NewErrSavingEvent(err)
	}
	service.lastSequence = event.Seq
	return nil
}

// nextSequence returns the number of the next event. The log is asked every time, because another Forge process may
// have written to it. When it did, it may also have started or ended a phase, so the open phase is read again. When the
// log cannot be read, the numbers and the phase go on from the last event of this process.
func (service *eventLogService) nextSequence() int64 {
	savedSequence, err := service.eventRepository.FindLastSequence()
	if err != nil {
		service.logger.Warn("could not read the number of the last event", "error", err)
		return service.lastSequence + 1
	}
	if savedSequence != service.lastSequence {
		service.currentPhase = lastOpenPhase(service.FindOpenPhases())
	}
	return max(savedSequence, service.lastSequence) + 1
}

// FindOpenPhases returns the phases that started and did not end, in the order they started.
func (service *eventLogService) FindOpenPhases() []types.OpenPhase {
	events, skippedLines, err := service.eventRepository.ListReadableEvents()
	if err != nil {
		service.logger.Warn("could not read the open phases from the event log", "error", err)
		return []types.OpenPhase{}
	}
	if skippedLines > 0 {
		// Info, because a broken line stays in the log and this runs at every start and end of a phase.
		service.logger.Info("the event log has lines that cannot be read", "skipped_lines", skippedLines)
	}
	return openPhasesOf(events)
}

// openPhasesOf returns the phases that have a phase_started without a later phase_finished. A phase that started twice
// counts from its first start.
func openPhasesOf(events []types.Event) []types.OpenPhase {
	openPhases := []types.OpenPhase{}
	for _, event := range events {
		isSamePhase := func(openPhase types.OpenPhase) bool { return openPhase.Phase == event.Phase }
		switch event.Type {
		case eventadapters.EventTypePhaseStarted:
			if !slices.ContainsFunc(openPhases, isSamePhase) {
				openPhases = append(openPhases, types.OpenPhase{Phase: event.Phase, StartedAt: event.At})
			}
		case eventadapters.EventTypePhaseFinished:
			openPhases = slices.DeleteFunc(openPhases, isSamePhase)
		}
	}
	return openPhases
}

// lastOpenPhase returns the name of the phase that started last, or "" when none is open.
func lastOpenPhase(openPhases []types.OpenPhase) string {
	if len(openPhases) == 0 {
		return ""
	}
	return openPhases[len(openPhases)-1].Phase
}

// phaseOfEvent returns the phase an event belongs to. A phase_started or phase_finished event also changes which
// phase is running for the events after it.
func (service *eventLogService) phaseOfEvent(event types.Event) string {
	isStart := event.Type == eventadapters.EventTypePhaseStarted
	isEnd := event.Type == eventadapters.EventTypePhaseFinished
	if !isStart && !isEnd {
		return service.currentPhase
	}
	var phaseData types.PhaseStartedData // both events name their phase in the same field
	if err := json.Unmarshal(event.Data, &phaseData); err != nil {
		service.logger.Warn("a phase event does not name its phase", "type", event.Type, "error", err)
		return service.currentPhase
	}
	service.currentPhase = phaseData.Phase
	if isEnd {
		service.currentPhase = ""
	}
	return phaseData.Phase
}

// elapsedSinceRunStart returns the milliseconds since the first event of the event's run; the first event gets 0.
func (service *eventLogService) elapsedSinceRunStart(event types.Event) int64 {
	startedAt, hasStarted := service.runStartedAt[event.RunID]
	if !hasStarted {
		service.runStartedAt[event.RunID] = event.At
		return 0
	}
	// Two workers can hand in their events in another order than they stamped them, so never go below 0.
	return max(0, event.At.Sub(startedAt).Milliseconds())
}

// recordModelCall counts a model call that has no run_finished event: the chat's own calls and the calls of Codex. A call
// of the agent core has both events, and its run_finished event adds the cost, so here it adds nothing.
func (service *eventLogService) recordModelCall(event types.Event) error {
	var modelCall types.ModelCallData
	if err := json.Unmarshal(event.Data, &modelCall); err != nil {
		return nil //nolint:nilerr // data the redactor replaced by a marker names no provider, so there is nothing to count
	}
	switch modelCall.Provider {
	case eventadapters.ModelProviderCodex:
		return service.recordCodexUsage(modelCall)
	case eventadapters.ModelProviderOpenRouter:
		return service.recordChatCall(modelCall)
	default:
		return nil
	}
}

// recordCodexUsage adds a Codex call and its tokens to the project. Codex has no price.
func (service *eventLogService) recordCodexUsage(modelCall types.ModelCallData) error {
	tokens := modelCall.InputTokens + modelCall.OutputTokens
	if err := service.buildCostRecorder.AddCodexUsage(tokens); err != nil {
		service.logger.Error("counting a Codex call failed", "tokens", tokens, "error", err)
		return sharederrors.NewErrRecordingBuildCost(err)
	}
	return nil
}

// recordChatCall adds the cost of a chat call to the project, or its tokens when nobody knows the cost.
func (service *eventLogService) recordChatCall(modelCall types.ModelCallData) error {
	if chatCallWasRefused(modelCall) {
		return nil
	}
	var err error
	if modelCall.CostUSD == nil {
		err = service.buildCostRecorder.AddUnknownCostTokens(modelCall.InputTokens + modelCall.OutputTokens)
	} else if *modelCall.CostUSD > 0 {
		quality := CostQualityOf(types.Usage{CostSource: modelCall.CostSource})
		err = service.buildCostRecorder.AddBuildCost(*modelCall.CostUSD, quality.CostIsEstimate)
	}
	// A person can chat before the folder holds a project. Then there is no total to add to.
	var projectNotFound *sharederrors.ErrProjectNotFound
	if err == nil || errors.As(err, &projectNotFound) {
		return nil
	}
	service.logger.Error("adding the cost of a chat call failed", "error", err)
	return sharederrors.NewErrRecordingBuildCost(err)
}

// chatCallWasRefused reports whether a chat call failed without one counted token, such as a busy provider or no network.
// It cost nothing, so it must not make the cost of the whole project unknown. A call that broke off before the provider
// named its tokens looks the same here; when its cost is unknown, only the chat itself can say so.
func chatCallWasRefused(modelCall types.ModelCallData) bool {
	hasTokens := modelCall.InputTokens+modelCall.OutputTokens > 0
	return modelCall.Result == eventadapters.ModelCallResultError && modelCall.CostUSD == nil && !hasTokens
}

// recordFinishedRun saves the session record of a finished run and adds the run's new cost to the build cost.
func (service *eventLogService) recordFinishedRun(runID string, finishedRun types.RunFinishedData) error {
	if finishedRun.Usage.OverBudgetTokens > 0 {
		service.logger.Warn("a finished run used more tokens than its budget", "run_id", runID, "over_budget_tokens", finishedRun.Usage.OverBudgetTokens)
	}

	// 1. Load the session's own record and the record of the session it resumed (if any).
	ownRecord, resumedRecord, err := service.findFinishedRunRecords(finishedRun)
	if err != nil {
		return err
	}

	// 2. Work out the new cost before the record is overwritten, then save the record.
	costIncrement := computeCostIncrement(finishedRun.Usage, resumedRecord)
	sessionRecord := service.updatedSessionRecord(ownRecord, resumedRecord, runID, finishedRun)
	if err := service.sessionRepository.SaveSession(sessionRecord); err != nil {
		service.logger.Error("saving a session record failed", "session_id", finishedRun.SessionID, "error", err)
		return sharederrors.NewErrSavingSession(finishedRun.SessionID, err)
	}

	// 3. Add the run's new cost to the build cost (an estimate, never billing data), or its tokens when it has no price.
	if finishedRun.Usage.CostSource == types.CostSourceUnknown {
		if err := service.addUnknownCostTokens(UnknownCostTokensOf(finishedRun.Usage)); err != nil {
			return err
		}
	} else if err := service.addBuildCost(costIncrement, CostQualityOf(finishedRun.Usage).CostIsEstimate); err != nil {
		return err
	}
	// 4. Record how much of the run was working time and how much waited for the user.
	service.logRunTimeSplit(runID)
	return nil
}

// logRunTimeSplit reads the run's events and logs its working and waiting milliseconds separately.
func (service *eventLogService) logRunTimeSplit(runID string) {
	events, skippedLines, err := service.eventRepository.ListReadableEvents()
	if err != nil {
		service.logger.Warn("could not read the event log for the run time", "run_id", runID, "error", err)
		return
	}
	if skippedLines > 0 {
		service.logger.Info("the event log has lines that cannot be read", "skipped_lines", skippedLines)
	}
	split := SplitRunTime(events, runID)
	service.logger.Info("run time split", "run_id", runID, "working_ms", split.WorkingMS, "waiting_ms", split.WaitingMS)
}

// ListEvents returns the events of one run in file order; a blank runID returns every event. It is strict: one line that
// cannot be read is an error that names the line.
func (service *eventLogService) ListEvents(runID string) ([]types.Event, error) {
	if service.storageRunID != "" && strings.TrimSpace(runID) == service.storageRunID {
		if lister, canList := service.eventRepository.(interface {
			ListEventsInRun(string) ([]types.Event, error)
		}); canList {
			runEvents, listErr := lister.ListEventsInRun(runID)
			if listErr != nil {
				service.logger.Error("loading events failed", "error", listErr)
				return nil, sharederrors.NewErrLoadingEvents(listErr)
			}
			return runEvents, nil
		}
	}
	allEvents, err := service.eventRepository.ListEvents()
	if err != nil {
		service.logger.Error("loading events failed", "error", err)
		return nil, sharederrors.NewErrLoadingEvents(err)
	}

	if strings.TrimSpace(runID) == "" {
		return allEvents, nil
	}
	runEvents := []types.Event{}
	for _, event := range allEvents {
		if event.RunID == runID {
			runEvents = append(runEvents, event)
		}
	}
	return runEvents, nil
}

// FindSession returns the saved record of one agent session.
func (service *eventLogService) FindSession(sessionID string) (*types.SessionRecord, error) {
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

// eventStorageRunID returns the run folder for the event's side files (long texts).
func (service *eventLogService) eventStorageRunID(event types.Event) string {
	if service.storageRunID != "" {
		return service.storageRunID
	}
	return event.RunID
}

// prepareEventData returns the data to store: {} for no data, then the data without secrets, or a marker when it is
// larger than maxEventDataBytes. A long text event saves its full text once before the event is capped.
func (service *eventLogService) prepareEventData(event types.Event) json.RawMessage {
	if len(event.Data) == 0 {
		return json.RawMessage(emptyEventData)
	}
	if preparedData, isLongText := service.prepareLongTextData(event); isLongText {
		return capEventData(redactedEventData(service.redactor, types.Event{Type: event.Type, Data: preparedData}))
	}
	return capEventData(redactedEventData(service.redactor, event))
}

// capEventData replaces data that is larger than maxEventDataBytes by a marker.
func capEventData(data json.RawMessage) json.RawMessage {
	if len(data) > maxEventDataBytes {
		return json.RawMessage(fmt.Sprintf(truncatedEventDataFormat, len(data)))
	}
	return data
}

// redactedEventData removes the secrets from the data of an event and then shortens a long text in it. In the other
// order half a secret could stay, because a half one is not recognized any more. Data that is no JSON object after that
// is replaced by a marker: the raw text may still hold the secret.
func redactedEventData(redactor types.EventRedactor, event types.Event) json.RawMessage {
	withoutText := eventTextForRedaction(redactor, event)
	redactedData := []byte(redactor.RedactText(string(withoutText)))
	if !eventadapters.IsJSONObject(redactedData) {
		return json.RawMessage(redactionFailedEventData)
	}
	switch event.Type {
	case eventadapters.EventTypeRepair:
		return eventadapters.ShortenRepairCause(redactedData)
	case eventadapters.EventTypeModelCall:
		return eventadapters.ShortenModelCallError(redactedData)
	default:
		return redactedData
	}
}

// findFinishedRunRecords loads the record of the run's own session and of the session it resumed.
// Either may be nil when it was never saved. A session resumed in place is read once and returned twice.
func (service *eventLogService) findFinishedRunRecords(finishedRun types.RunFinishedData) (*types.SessionRecord, *types.SessionRecord, error) {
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
func (service *eventLogService) findSessionRecordIfSaved(sessionID string) (*types.SessionRecord, error) {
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

// computeCostIncrement returns the cost this run added. A usage with a cost source was priced by Forge and holds the
// cost of this run alone. A usage without one holds the Agent SDK's own figure: when the run resumed a session with a
// record, a report at least as large as that session's last report is a running total, so only
// the difference is new; a smaller report started again from zero and is new as a whole.
func computeCostIncrement(usage types.Usage, resumedRecord *types.SessionRecord) float64 {
	if usage.CostSource == types.CostSourceUnknown {
		return 0
	}
	reportedCostUSD := usage.CostUSD
	if usage.CostSource != "" || resumedRecord == nil {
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
func (service *eventLogService) updatedSessionRecord(existingRecord *types.SessionRecord, resumedRecord *types.SessionRecord, runID string, finishedRun types.RunFinishedData) *types.SessionRecord {
	now := service.currentTime()
	record := &types.SessionRecord{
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
	record.SessionModels, record.SessionCostUSD = sessionTotalsAfterRun(finishedRun.Usage, resumedRecord)
	record.SessionCostSource = finishedRun.Usage.SessionCostSource
	record.UpdatedAt = now
	return record
}

// sessionTotalsAfterRun returns the session's token totals and cost to save. A run that was stopped early reported no
// totals, but the Agent SDK does count its tokens in the session, so they are added to the totals saved before.
// Otherwise the next run of the session would count them again.
func sessionTotalsAfterRun(usage types.Usage, resumedRecord *types.SessionRecord) ([]types.SessionModelUsage, float64) {
	if len(usage.SessionModels) > 0 || usage.CostSource == "" {
		return usage.SessionModels, usage.SessionCostUSD
	}
	sessionCostUSD := usage.SessionCostUSD
	if usage.CostSource == types.CostSourceUnknown && resumedRecord != nil {
		sessionCostUSD = resumedRecord.SessionCostUSD
	}
	if UsageTokens(usage) == 0 {
		return savedModelsOf(resumedRecord), sessionCostUSD
	}
	return addTokens(savedModelsOf(resumedRecord), countedModelOf(usage)), sessionCostUSD
}

// sumTokens returns the model with the tokens and searches of the addition.
func sumTokens(model types.SessionModelUsage, addition types.SessionModelUsage) types.SessionModelUsage {
	model.InputTokens += addition.InputTokens
	model.OutputTokens += addition.OutputTokens
	model.ThinkingTokens += addition.ThinkingTokens
	model.CacheReadTokens += addition.CacheReadTokens
	model.CacheWriteTokens += addition.CacheWriteTokens
	model.WebSearchRequests += addition.WebSearchRequests
	return model
}

// addTokens returns the totals with the tokens of one model added to them.
func addTokens(totals []types.SessionModelUsage, addition types.SessionModelUsage) []types.SessionModelUsage {
	newTotals := []types.SessionModelUsage{}
	wasAdded := false
	for _, total := range totals {
		if isSameModel(total.Model, addition.Model) && !wasAdded {
			total = sumTokens(total, addition)
			wasAdded = true
		}
		newTotals = append(newTotals, total)
	}
	if !wasAdded {
		newTotals = append(newTotals, addition)
	}
	return newTotals
}

// addBuildCost adds a cost to the build cost. A cost of 0 does not call the recorder.
func (service *eventLogService) addBuildCost(costUSD float64, isEstimate bool) error {
	if costUSD == 0 {
		return nil
	}
	if err := service.buildCostRecorder.AddBuildCost(costUSD, isEstimate); err != nil {
		service.logger.Error("adding the run cost to the build cost failed", "cost_usd", costUSD, "error", err)
		return sharederrors.NewErrRecordingBuildCost(err)
	}
	return nil
}

// addUnknownCostTokens adds the tokens of a run with an unknown cost to the project. A count of 0 is recorded too:
// the run may have cost money before its first token was counted.
func (service *eventLogService) addUnknownCostTokens(tokens int) error {
	if err := service.buildCostRecorder.AddUnknownCostTokens(tokens); err != nil {
		service.logger.Error("adding the tokens without a price failed", "tokens", tokens, "error", err)
		return sharederrors.NewErrRecordingBuildCost(err)
	}
	return nil
}
