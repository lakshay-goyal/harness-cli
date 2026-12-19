package verify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/types"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// acceptanceTestRunID is the simulation run every acceptance test reviews.
const acceptanceTestRunID = "run-20261130T000000-a1b2c3"

// acceptanceTestSecret is the text the fake scanner treats as a secret.
const acceptanceTestSecret = "FAKE-SECRET-VALUE"

// acceptanceRecordingStore wraps a store: it records every path read, counts appends and can fail them.
type acceptanceRecordingStore struct {
	types.FileStore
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
	types.PhaseService
	continued      []sharedmodels.ProjectPhase
	simulateStatus sharedmodels.PhaseStatus
	stateError     error
	startError     error
	gateError      error
	completeError  error
	blockError     error
	calls          []string
	gates          []sharedmodels.GateRecord
	blockReasons   []string
}

// CurrentState returns a state whose simulate phase has the canned status.
func (service *acceptanceFakePhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	service.calls = append(service.calls, "CurrentState")
	if service.stateError != nil {
		return nil, service.stateError
	}
	phases := map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{sharedmodels.PhaseSimulate: {Status: service.simulateStatus}}
	return &sharedmodels.ProjectState{Name: "demo", Phases: phases}, nil
}

// ContinuePhase writes the phase down. It is no change of the state, so it is not one of the calls.
func (service *acceptanceFakePhaseService) ContinuePhase(phase sharedmodels.ProjectPhase) error {
	service.continued = append(service.continued, phase)
	return nil
}

// StartPhase records the call and returns the canned error.
func (service *acceptanceFakePhaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	service.calls = append(service.calls, "StartPhase("+string(phase)+")")
	return service.startError
}

// RecordGate records the gate and returns the canned error.
func (service *acceptanceFakePhaseService) RecordGate(gate sharedmodels.GateRecord) error {
	service.calls = append(service.calls, "RecordGate")
	service.gates = append(service.gates, gate)
	return service.gateError
}

// CompletePhase records the call and returns the canned error.
func (service *acceptanceFakePhaseService) CompletePhase(phase sharedmodels.ProjectPhase) error {
	service.calls = append(service.calls, "CompletePhase("+string(phase)+")")
	return service.completeError
}

// BlockPhase records the call and the reason and returns the canned error.
func (service *acceptanceFakePhaseService) BlockPhase(phase sharedmodels.ProjectPhase, reason string) error {
	service.calls = append(service.calls, "BlockPhase("+string(phase)+")")
	service.blockReasons = append(service.blockReasons, reason)
	return service.blockError
}

// acceptanceFakeReportRepository returns a canned latest report or error.
type acceptanceFakeReportRepository struct {
	types.ReportRepository
	report *verifymodels.VerifyReport
	err    error
	calls  int
}

// FindLatestReport counts the call and returns the canned report or error.
func (repository *acceptanceFakeReportRepository) FindLatestReport() (*verifymodels.VerifyReport, error) {
	repository.calls++
	return repository.report, repository.err
}

// acceptanceReportWithRun returns a report whose L3 layer names the run.
func acceptanceReportWithRun(runID string) *verifymodels.VerifyReport {
	return &verifymodels.VerifyReport{
		SchemaVersion: verifymodels.CurrentVerifyReportSchemaVersion,
		Layers:        map[string]verifymodels.LayerResult{verifymodels.LayerL3: {Simulation: &verifymodels.SimulationResult{RunID: runID, Window: "7d"}}},
	}
}

// acceptanceScriptedPrompter answers by question id; it falls back to pass / "fine" / yes.
type acceptanceScriptedPrompter struct {
	answers   map[string]string
	errors    map[string]error
	afterAsk  func(questionID string)
	questions []sharedmodels.Question
}

// Ask records the question, then returns the scripted error or answer.
func (prompter *acceptanceScriptedPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	if scriptedError, found := prompter.errors[question.ID]; found {
		return sharedmodels.Answer{}, scriptedError
	}
	value, found := prompter.answers[question.ID]
	if !found {
		value = acceptanceDefaultAnswer(question.ID)
	}
	if prompter.afterAsk != nil {
		prompter.afterAsk(question.ID)
	}
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{value}}, nil
}

// acceptanceDefaultAnswer is the answer used when a test did not script one.
func acceptanceDefaultAnswer(questionID string) string {
	if strings.HasSuffix(questionID, ".verdict") {
		return verifymodels.AcceptanceVerdictPass
	}
	if strings.HasSuffix(questionID, ".reason") {
		return "fine"
	}
	return sharedmodels.ConfirmAnswerYes
}

// acceptanceFakeScanner marks every acceptanceTestSecret in the text as a secret.
type acceptanceFakeScanner struct{}

// FindLiteralSecrets returns one match per occurrence of the fake secret.
func (acceptanceFakeScanner) FindLiteralSecrets(text string) []sharedmodels.SecretMatch {
	var matches []sharedmodels.SecretMatch
	searchFrom := 0
	for {
		position := strings.Index(text[searchFrom:], acceptanceTestSecret)
		if position < 0 {
			return matches
		}
		start := searchFrom + position
		matches = append(matches, sharedmodels.SecretMatch{Rule: "fake", Start: start, End: start + len(acceptanceTestSecret)})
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
	service     types.AcceptanceService
	// frameworkChangeService checks the framework of a resumed acceptance; nil means a fake that always passes.
	frameworkChangeService types.FrameworkChangeService
}

// newAcceptanceSetup builds the service on a memory store holding the default run (acceptanceDefaultOutputs).
func newAcceptanceSetup(t *testing.T) *acceptanceSetup {
	t.Helper()
	memoryStore := storage.NewMemoryFileStore()
	setup := &acceptanceSetup{
		memoryStore: memoryStore,
		readerStore: &acceptanceRecordingStore{FileStore: memoryStore},
		labelStore:  &acceptanceRecordingStore{FileStore: memoryStore},
		phase:       &acceptanceFakePhaseService{simulateStatus: sharedmodels.PhaseStatusPending},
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
	if setup.frameworkChangeService == nil {
		setup.frameworkChangeService = &testutil.FakeFrameworkChangeService{}
	}
	setup.service = verify.NewAcceptanceService(
		setup.phase,
		setup.reports,
		simulaterepositories.NewSimulationOutputReader(setup.readerStore),
		verifyrepositories.NewAcceptanceRepository(setup.labelStore),
		acceptanceFakeScanner{},
		setup.frameworkChangeService,
		logger,
		testutil.FixedClock(),
	)
}

// collect calls CollectAcceptance with a background context.
func (setup *acceptanceSetup) collect(runID string) (verifymodels.AcceptanceResult, error) {
	return setup.service.CollectAcceptance(context.Background(), runID, setup.prompter)
}

// savedLabels reads every label saved so far.
func (setup *acceptanceSetup) savedLabels(t *testing.T) []verifymodels.AcceptanceLabel {
	t.Helper()
	labels, err := verifyrepositories.NewAcceptanceRepository(setup.memoryStore).FindAcceptanceLabels()
	if err != nil {
		t.Fatalf("could not read the saved labels: %v", err)
	}
	return labels
}

// acceptanceDefaultOutputs is a completed run with 20 ledger entries, a blank key at entry 4 (position 3) and one
// failed fire: 5 representatives and the edges failed_fire and missing_key (7 samples).
func acceptanceDefaultOutputs() verifymodels.SimulationOutputs {
	entries := acceptanceSelectorEntries(20)
	entries[3].IdempotencyKey = ""
	return verifymodels.SimulationOutputs{
		Summary: verifymodels.SimulationSummary{
			SchemaVersion: 1, RunID: acceptanceTestRunID, Workflow: "x_posting", WorkflowVersion: "v0.1.0",
			Status: verifymodels.SimulationStatusCompleted, TimeZone: "UTC",
			Failures: []verifymodels.SimulationFailure{{
				Fire: 7, FireRunID: "fire-7", ScheduledAt: acceptanceDate(2026, 12, 2, 13),
				Reason: "retry_exhausted", Message: "gave up after 4 attempts",
			}},
		},
		Ledger: entries,
	}
}

// acceptanceWriteRun writes summary.json, ledger.jsonl and transcript.jsonl of a run into the store.
func acceptanceWriteRun(t *testing.T, store types.FileStore, runID string, outputs verifymodels.SimulationOutputs) {
	t.Helper()
	summaryBytes, err := json.Marshal(outputs.Summary)
	if err != nil {
		t.Fatalf("could not encode the summary: %v", err)
	}
	acceptanceWriteRunFile(t, store, runID, verifymodels.SimulationSummaryFileName, string(summaryBytes))
	var ledgerValues, transcriptValues []any
	for _, entry := range outputs.Ledger {
		ledgerValues = append(ledgerValues, entry)
	}
	for _, event := range outputs.Transcript {
		transcriptValues = append(transcriptValues, event)
	}
	if len(ledgerValues) > 0 {
		acceptanceWriteRunFile(t, store, runID, verifymodels.SimulationLedgerFileName, acceptanceJSONLines(t, ledgerValues))
	}
	if len(transcriptValues) > 0 {
		acceptanceWriteRunFile(t, store, runID, verifymodels.SimulationTranscriptFileName, acceptanceJSONLines(t, transcriptValues))
	}
}

// acceptanceWriteRunFile writes one file of a run.
func acceptanceWriteRunFile(t *testing.T, store types.FileStore, runID string, fileName string, content string) {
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

func (service *acceptanceFakePhaseService) SetDifficulty(sharedmodels.ComplexityScore) error {
	return nil
}
func (service *acceptanceFakePhaseService) SetThinkingFallback(string, string) error { return nil }
