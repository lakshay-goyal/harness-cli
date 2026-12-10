package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/models"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// acceptanceTestRunID is the simulation run every acceptance test reviews.
const acceptanceTestRunID = "run-20261130T000000-a1b2c3"

// acceptanceTestSecret is the text the fake scanner treats as a secret.
const acceptanceTestSecret = "FAKE-SECRET-VALUE"

// acceptanceRecordingStore wraps a store: it records every path read, counts appends and can fail them.
type acceptanceRecordingStore struct {
	storage.FileStore
	readPaths   []string
	readError   error
	appendError error
	appendCalls int
}

// ReadFile records the path, then fails or reads from the wrapped store.
func (store *acceptanceRecordingStore) ReadFile(relativePath string) ([]byte, error) {
	store.readPaths = append(store.readPaths, relativePath)
	if store.readError != nil {
		return nil, store.readError
	}
	return store.FileStore.ReadFile(relativePath)
}

// AppendFile counts the call, then fails or appends to the wrapped store.
func (store *acceptanceRecordingStore) AppendFile(relativePath string, data []byte) error {
	store.appendCalls++
	if store.appendError != nil {
		return store.appendError
	}
	return store.FileStore.AppendFile(relativePath, data)
}

// acceptanceFakePhaseService records the calls in order and returns canned state and errors.
type acceptanceFakePhaseService struct {
	shared.PhaseService
	simulateStatus models.PhaseStatus
	stateError     error
	startError     error
	gateError      error
	completeError  error
	blockError     error
	calls          []string
	gates          []models.GateRecord
	blockReasons   []string
}

// CurrentState returns a state whose simulate phase has the canned status.
func (service *acceptanceFakePhaseService) CurrentState() (*models.ProjectState, error) {
	service.calls = append(service.calls, "CurrentState")
	if service.stateError != nil {
		return nil, service.stateError
	}
	phases := map[models.ProjectPhase]models.PhaseRecord{models.PhaseSimulate: {Status: service.simulateStatus}}
	return &models.ProjectState{Name: "demo", Phases: phases}, nil
}

// StartPhase records the call and returns the canned error.
func (service *acceptanceFakePhaseService) StartPhase(phase models.ProjectPhase) error {
	service.calls = append(service.calls, "StartPhase("+string(phase)+")")
	return service.startError
}

// RecordGate records the gate and returns the canned error.
func (service *acceptanceFakePhaseService) RecordGate(gate models.GateRecord) error {
	service.calls = append(service.calls, "RecordGate")
	service.gates = append(service.gates, gate)
	return service.gateError
}

// CompletePhase records the call and returns the canned error.
func (service *acceptanceFakePhaseService) CompletePhase(phase models.ProjectPhase) error {
	service.calls = append(service.calls, "CompletePhase("+string(phase)+")")
	return service.completeError
}

// BlockPhase records the call and the reason and returns the canned error.
func (service *acceptanceFakePhaseService) BlockPhase(phase models.ProjectPhase, reason string) error {
	service.calls = append(service.calls, "BlockPhase("+string(phase)+")")
	service.blockReasons = append(service.blockReasons, reason)
	return service.blockError
}

// acceptanceFakeReportRepository returns a canned latest report or error.
type acceptanceFakeReportRepository struct {
	verifyrepositories.ReportRepository
	report *models.VerifyReport
	err    error
	calls  int
}

// FindLatestReport counts the call and returns the canned report or error.
func (repository *acceptanceFakeReportRepository) FindLatestReport() (*models.VerifyReport, error) {
	repository.calls++
	return repository.report, repository.err
}

// acceptanceReportWithRun returns a report whose L3 layer names the run.
func acceptanceReportWithRun(runID string) *models.VerifyReport {
	return &models.VerifyReport{
		SchemaVersion: models.CurrentVerifyReportSchemaVersion,
		Layers:        map[string]models.LayerResult{models.LayerL3: {Simulation: &models.SimulationResult{RunID: runID, Window: "7d"}}},
	}
}

// acceptanceScriptedPrompter answers by question id; it falls back to pass / "fine" / yes.
type acceptanceScriptedPrompter struct {
	answers   map[string]string
	errors    map[string]error
	afterAsk  func(questionID string)
	questions []models.Question
}

// Ask records the question, then returns the scripted error or answer.
func (prompter *acceptanceScriptedPrompter) Ask(question models.Question) (models.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	if scriptedError, found := prompter.errors[question.ID]; found {
		return models.Answer{}, scriptedError
	}
	value, found := prompter.answers[question.ID]
	if !found {
		value = acceptanceDefaultAnswer(question.ID)
	}
	if prompter.afterAsk != nil {
		prompter.afterAsk(question.ID)
	}
	return models.Answer{QuestionID: question.ID, Values: []string{value}}, nil
}

// acceptanceDefaultAnswer is the answer used when a test did not script one.
func acceptanceDefaultAnswer(questionID string) string {
	if strings.HasSuffix(questionID, ".verdict") {
		return models.AcceptanceVerdictPass
	}
	if strings.HasSuffix(questionID, ".reason") {
		return "fine"
	}
	return models.ConfirmAnswerYes
}

// acceptanceFakeScanner marks every acceptanceTestSecret in the text as a secret.
type acceptanceFakeScanner struct{}

// FindLiteralSecrets returns one match per occurrence of the fake secret.
func (acceptanceFakeScanner) FindLiteralSecrets(text string) []models.SecretMatch {
	var matches []models.SecretMatch
	searchFrom := 0
	for {
		position := strings.Index(text[searchFrom:], acceptanceTestSecret)
		if position < 0 {
			return matches
		}
		start := searchFrom + position
		matches = append(matches, models.SecretMatch{Rule: "fake", Start: start, End: start + len(acceptanceTestSecret)})
		searchFrom = start + len(acceptanceTestSecret)
	}
}

// acceptanceSetup is one service with every collaborator a test may inspect.
type acceptanceSetup struct {
	memoryStore *storage.MemoryFileStore
	readerStore *acceptanceRecordingStore
	labelStore  *acceptanceRecordingStore
	phase       *acceptanceFakePhaseService
	reports     *acceptanceFakeReportRepository
	prompter    *acceptanceScriptedPrompter
	logBuffer   *bytes.Buffer
	service     AcceptanceService
}

// newAcceptanceSetup builds the service on a memory store holding the default run (acceptanceDefaultOutputs).
func newAcceptanceSetup(t *testing.T) *acceptanceSetup {
	t.Helper()
	memoryStore := storage.NewMemoryFileStore()
	setup := &acceptanceSetup{
		memoryStore: memoryStore,
		readerStore: &acceptanceRecordingStore{FileStore: memoryStore},
		labelStore:  &acceptanceRecordingStore{FileStore: memoryStore},
		phase:       &acceptanceFakePhaseService{simulateStatus: models.PhaseStatusPending},
		reports:     &acceptanceFakeReportRepository{report: acceptanceReportWithRun(acceptanceTestRunID)},
		prompter:    &acceptanceScriptedPrompter{},
		logBuffer:   &bytes.Buffer{},
	}
	acceptanceWriteRun(t, memoryStore, acceptanceTestRunID, acceptanceDefaultOutputs())
	setup.rebuildService()
	return setup
}

// rebuildService builds the service again, after a test changed a collaborator.
func (setup *acceptanceSetup) rebuildService() {
	logger := slog.New(slog.NewTextHandler(setup.logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	setup.service = NewAcceptanceService(
		setup.phase,
		setup.reports,
		simulaterepositories.NewSimulationOutputReader(setup.readerStore),
		verifyrepositories.NewAcceptanceRepository(setup.labelStore),
		acceptanceFakeScanner{},
		logger,
		testutil.FixedClock(),
	)
}

// collect calls CollectAcceptance with a background context.
func (setup *acceptanceSetup) collect(runID string) (models.AcceptanceResult, error) {
	return setup.service.CollectAcceptance(context.Background(), runID, setup.prompter)
}

// savedLabels reads every label saved so far.
func (setup *acceptanceSetup) savedLabels(t *testing.T) []models.AcceptanceLabel {
	t.Helper()
	labels, err := verifyrepositories.NewAcceptanceRepository(setup.memoryStore).FindAcceptanceLabels()
	if err != nil {
		t.Fatalf("could not read the saved labels: %v", err)
	}
	return labels
}

// acceptanceDefaultOutputs is a completed run with 20 ledger entries, a blank key at entry 4 (position 3) and one
// failed fire: 5 representatives and the edges failed_fire and missing_key (7 samples).
func acceptanceDefaultOutputs() models.SimulationOutputs {
	entries := acceptanceSelectorEntries(20)
	entries[3].IdempotencyKey = ""
	return models.SimulationOutputs{
		Summary: models.SimulationSummary{
			SchemaVersion: 1, RunID: acceptanceTestRunID, Workflow: "x_posting", WorkflowVersion: "v0.1.0",
			Status: models.SimulationStatusCompleted, TimeZone: "UTC",
			Failures: []models.SimulationFailure{{
				Fire: 7, FireRunID: "fire-7", ScheduledAt: acceptanceDate(2026, 12, 2, 13),
				Reason: "retry_exhausted", Message: "gave up after 4 attempts",
			}},
		},
		Ledger: entries,
	}
}

// acceptanceWriteRun writes summary.json, ledger.jsonl and transcript.jsonl of a run into the store.
func acceptanceWriteRun(t *testing.T, store storage.FileStore, runID string, outputs models.SimulationOutputs) {
	t.Helper()
	summaryBytes, err := json.Marshal(outputs.Summary)
	if err != nil {
		t.Fatalf("could not encode the summary: %v", err)
	}
	acceptanceWriteRunFile(t, store, runID, models.SimulationSummaryFileName, string(summaryBytes))
	var ledgerValues, transcriptValues []any
	for _, entry := range outputs.Ledger {
		ledgerValues = append(ledgerValues, entry)
	}
	for _, event := range outputs.Transcript {
		transcriptValues = append(transcriptValues, event)
	}
	if len(ledgerValues) > 0 {
		acceptanceWriteRunFile(t, store, runID, models.SimulationLedgerFileName, acceptanceJSONLines(t, ledgerValues))
	}
	if len(transcriptValues) > 0 {
		acceptanceWriteRunFile(t, store, runID, models.SimulationTranscriptFileName, acceptanceJSONLines(t, transcriptValues))
	}
}

// acceptanceWriteRunFile writes one file of a run.
func acceptanceWriteRunFile(t *testing.T, store storage.FileStore, runID string, fileName string, content string) {
	t.Helper()
	if err := store.WriteFile("sim/"+runID+"/"+fileName, []byte(content)); err != nil {
		t.Fatalf("could not write %s: %v", fileName, err)
	}
}

// acceptanceJSONLines encodes each value as one compact line.
func acceptanceJSONLines(t *testing.T, values []any) string {
	t.Helper()
	var builder strings.Builder
	for _, value := range values {
		lineBytes, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("could not encode a line: %v", err)
		}
		builder.Write(lineBytes)
		builder.WriteString("\n")
	}
	return builder.String()
}

// acceptanceDate returns a UTC time on the full hour.
func acceptanceDate(year int, month time.Month, day int, hour int) time.Time {
	return time.Date(year, month, day, hour, 0, 0, 0, time.UTC)
}

// acceptanceRawLedgerLine builds one ledger line by hand, so a payload can keep its odd spelling.
func acceptanceRawLedgerLine(index int, payloadField string) string {
	return fmt.Sprintf(`{"schema_version":1,"at":"2026-12-04T13:00:00Z","run_id":"fire-%d","node_id":"publish","connector":"x","operation":"create_post","effects":"external_write",%s"idempotency_key":"key-%d"}`,
		index, payloadField, index)
}
