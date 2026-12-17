package simulaterepositories_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	simulaterepositories "harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// simulationRepositoryRunID is the run id every simulation repository test uses.
const simulationRepositoryRunID = "run-20261128T090000-0a1b2c"

// simulationRepositoryPlanJSON is the §4.2 example plan file, byte for byte.
const simulationRepositoryPlanJSON = `{
  "schema_version": 1,
  "seed": 1,
  "faults": [
    {
      "kind": "429",
      "probability": 0.2,
      "retry_after_seconds": 30
    },
    {
      "kind": "timeout",
      "probability": 0.05,
      "timeout_seconds": 20
    },
    {
      "kind": "kill",
      "fire": 2,
      "call": 1
    }
  ]
}
`

// simulationRepositorySummaryJSON is a valid S35 summary.json for simulationRepositoryRunID.
const simulationRepositorySummaryJSON = `{"schema_version":1,"run_id":"run-20261128T090000-0a1b2c","status":"completed",` +
	`"window":"7d","fires":{"planned":3,"succeeded":3,"failed":0},"restarts":0,` +
	`"ledger":{"entries":3,"entries_without_key":0,"duplicate_keys":[]},"failures":[]}`

// simulationRepositoryRecordingFileStore is a memory store that remembers the order of its writes.
type simulationRepositoryRecordingFileStore struct {
	*storage.MemoryFileStore
	writtenPaths []string
}

// WriteFile records the path and writes to memory.
func (store *simulationRepositoryRecordingFileStore) WriteFile(relativePath string, data []byte) error {
	store.writtenPaths = append(store.writtenPaths, relativePath)
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// simulationRepositoryLedgerLine returns one valid ledger.jsonl line (no newline) with the given key.
func simulationRepositoryLedgerLine(key string) string {
	return `{"schema_version":1,"at":"2026-11-30T09:00:00Z","run_id":"fire-run","node_id":"publish","connector":"x",` +
		`"operation":"posts.create","effects":"external_write","payload":{"text":"hello"},"idempotency_key":"` + key + `"}`
}

// simulationRepositoryTranscriptLine returns one valid fire_finished transcript line (no newline).
func simulationRepositoryTranscriptLine(fire string) string {
	return `{"schema_version":1,"seq":` + fire + `,"at":"2026-11-30T09:00:01Z","type":"fire_finished",` +
		`"data":{"fire":` + fire + `,"fire_run_id":"fire-run","attempt":1,"status":"succeeded"}}`
}

// simulationRepositoryWriteOutputs writes the given harness files of the test run into the store.
func simulationRepositoryWriteOutputs(t *testing.T, store types.FileStore, files map[string]string) {
	t.Helper()

	for fileName, content := range files {
		if err := store.WriteFile("sim/"+simulationRepositoryRunID+"/"+fileName, []byte(content)); err != nil {
			t.Fatalf("could not write %s: %v", fileName, err)
		}
	}
}

// simulationRepositoryTestRun returns a small saved-run fixture with the given id and creation time.
func simulationRepositoryTestRun(runID string, createdAt time.Time) *verifymodels.SimulationRun {
	return &verifymodels.SimulationRun{
		SchemaVersion:   verifymodels.CurrentSimulationSchemaVersion,
		RunID:           runID,
		Window:          "7d",
		Start:           testutil.FixedTime,
		End:             testutil.FixedTime.Add(7 * 24 * time.Hour),
		TimeZone:        "Europe/London",
		Seed:            1,
		HarnessExitCode: 0,
		Layer: verifymodels.LayerResult{
			Status:     sharedmodels.CheckStatusPass,
			Simulation: &verifymodels.SimulationResult{RunID: runID, Window: "7d", Ledger: map[string]string{"entries": "15"}},
			Notes:      []string{"zone Europe/London · seed 1 · faults off"},
		},
		Assertions: []verifymodels.LedgerAssertionResult{
			{ID: verifymodels.AssertionNoDuplicateEffects, Source: verifymodels.AssertionSourceBuiltIn, Status: sharedmodels.CheckStatusPass, Observed: "0 duplicate keys"},
		},
		Timeline: []verifymodels.TimelineEntry{
			{At: time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC), LocalTime: "Mon 30 Nov 09:00", NodeID: "publish", Connector: "x", Operation: "posts.create", Effects: sharedmodels.EffectExternalWrite, PayloadPreview: `{"text":"hello"}`},
		},
		CreatedAt: createdAt,
	}
}

// T07 (R11, R28, §4.2): the plan is written as the §4.2 bytes to sim/fault-plans/<run-id>.json; a run is written to
// sim/<run-id>/result.json first and then sim/latest.json points at it.
func TestSimulationRepositorySavesFaultPlanAndRunAtomically(t *testing.T) {
	forgeStore := &simulationRepositoryRecordingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
	simulationRepository := simulaterepositories.NewSimulationRepository(forgeStore, storage.NewMemoryFileStore())
	plan := verifymodels.FaultPlan{
		SchemaVersion: 1,
		Seed:          1,
		Faults: []verifymodels.FaultRule{
			{Kind: verifymodels.FaultKindTooManyRequests, Probability: 0.2, RetryAfterSeconds: 30},
			{Kind: verifymodels.FaultKindTimeout, Probability: 0.05, TimeoutSeconds: 20},
			{Kind: verifymodels.FaultKindKill, Fire: 2, Call: 1},
		},
	}
	run := simulationRepositoryTestRun(simulationRepositoryRunID, testutil.FixedTime)

	planPath, planError := simulationRepository.SaveFaultPlan(simulationRepositoryRunID, plan)
	saveError := simulationRepository.SaveRun(run)

	if planError != nil || saveError != nil {
		t.Fatalf("expected no errors, got plan %v and run %v", planError, saveError)
	}
	if planPath != "sim/fault-plans/"+simulationRepositoryRunID+".json" {
		t.Errorf("unexpected plan path %q", planPath)
	}
	planBytes, err := forgeStore.ReadFile(planPath)
	if err != nil || string(planBytes) != simulationRepositoryPlanJSON {
		t.Errorf("expected the §4.2 plan bytes, got %q (%v)", planBytes, err)
	}
	expectedOrder := []string{".gitignore", planPath, "sim/" + simulationRepositoryRunID + "/result.json", "sim/latest.json"}
	if !reflect.DeepEqual(forgeStore.writtenPaths, expectedOrder) {
		t.Errorf("expected writes %v, got %v", expectedOrder, forgeStore.writtenPaths)
	}
	latestBytes, err := forgeStore.ReadFile("sim/latest.json")
	if err != nil {
		t.Fatalf("expected latest.json, got %v", err)
	}
	var latest verifymodels.LatestSimulation
	if err := json.Unmarshal(latestBytes, &latest); err != nil {
		t.Fatalf("latest.json is not JSON: %v", err)
	}
	expectedLatest := verifymodels.LatestSimulation{SchemaVersion: 1, RunID: simulationRepositoryRunID, CreatedAt: testutil.FixedTime}
	if !reflect.DeepEqual(latest, expectedLatest) {
		t.Errorf("expected %+v, got %+v", expectedLatest, latest)
	}
	if !strings.HasSuffix(string(latestBytes), "\n") {
		t.Errorf("expected latest.json to end with a newline")
	}
}

// T08 (R15, R29; finder E22): FindOutputs reads summary.json and the two JSONL files; a missing ledger or transcript is
// empty, a missing summary is fs.ErrNotExist, a bad or blank line or a wrong schema version names the file and the
// 1-based line; CRLF endings, no final newline and lines over 64 KB are read; the output reader reads the same.
func TestSimulationRepositoryFindOutputsReadsTheThreeFiles(t *testing.T) {
	validLedger := simulationRepositoryLedgerLine("post-1") + "\n" + simulationRepositoryLedgerLine("post-2") + "\n" + simulationRepositoryLedgerLine("post-3") + "\n"
	longKey := strings.Repeat("k", 100*1024)
	testCases := []struct {
		name               string
		files              map[string]string
		expectedKeys       []string
		expectedTranscript int
		expectNotExist     bool
		expectedFile       string
		expectedLine       int
	}{
		{name: "three files", files: map[string]string{"summary.json": simulationRepositorySummaryJSON, "ledger.jsonl": validLedger, "transcript.jsonl": simulationRepositoryTranscriptLine("1") + "\n" + simulationRepositoryTranscriptLine("2") + "\n"}, expectedKeys: []string{"post-1", "post-2", "post-3"}, expectedTranscript: 2},
		{name: "missing ledger and transcript", files: map[string]string{"summary.json": simulationRepositorySummaryJSON}, expectedKeys: []string{}},
		{name: "no final newline", files: map[string]string{"summary.json": simulationRepositorySummaryJSON, "ledger.jsonl": strings.TrimSuffix(validLedger, "\n")}, expectedKeys: []string{"post-1", "post-2", "post-3"}},
		{name: "CRLF line endings", files: map[string]string{"summary.json": simulationRepositorySummaryJSON, "ledger.jsonl": strings.ReplaceAll(validLedger, "\n", "\r\n")}, expectedKeys: []string{"post-1", "post-2", "post-3"}},
		{name: "line over 64 KB", files: map[string]string{"summary.json": simulationRepositorySummaryJSON, "ledger.jsonl": simulationRepositoryLedgerLine(longKey) + "\n"}, expectedKeys: []string{longKey}},
		{name: "missing summary", files: map[string]string{"ledger.jsonl": validLedger}, expectNotExist: true},
		{name: "bad line 3", files: map[string]string{"summary.json": simulationRepositorySummaryJSON, "ledger.jsonl": simulationRepositoryLedgerLine("post-1") + "\n" + simulationRepositoryLedgerLine("post-2") + "\nnot json\n"}, expectedFile: "ledger.jsonl", expectedLine: 3},
		{name: "blank middle line", files: map[string]string{"summary.json": simulationRepositorySummaryJSON, "ledger.jsonl": simulationRepositoryLedgerLine("post-1") + "\n\n" + simulationRepositoryLedgerLine("post-3") + "\n"}, expectedFile: "ledger.jsonl", expectedLine: 2},
		{name: "ledger version 2", files: map[string]string{"summary.json": simulationRepositorySummaryJSON, "ledger.jsonl": simulationRepositoryLedgerLine("post-1") + "\n" + strings.Replace(simulationRepositoryLedgerLine("post-2"), `"schema_version":1`, `"schema_version":2`, 1) + "\n"}, expectedFile: "ledger.jsonl", expectedLine: 2},
		{name: "transcript version 2", files: map[string]string{"summary.json": simulationRepositorySummaryJSON, "transcript.jsonl": strings.Replace(simulationRepositoryTranscriptLine("1"), `"schema_version":1`, `"schema_version":2`, 1) + "\n"}, expectedFile: "transcript.jsonl", expectedLine: 1},
		{name: "summary version 2", files: map[string]string{"summary.json": strings.Replace(simulationRepositorySummaryJSON, `"schema_version":1`, `"schema_version":2`, 1)}, expectedFile: "summary.json", expectedLine: 0},
		{name: "summary not JSON", files: map[string]string{"summary.json": "{"}, expectedFile: "summary.json", expectedLine: 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			forgeStore := storage.NewMemoryFileStore()
			simulationRepositoryWriteOutputs(t, forgeStore, testCase.files)
			simulationRepository := simulaterepositories.NewSimulationRepository(forgeStore, storage.NewMemoryFileStore())

			outputs, err := simulationRepository.FindOutputs(simulationRepositoryRunID)

			if testCase.expectNotExist {
				if !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("expected fs.ErrNotExist, got %v", err)
				}
				return
			}
			if testCase.expectedFile != "" {
				simulationRepositoryExpectUnreadable(t, err, testCase.expectedFile, testCase.expectedLine)
				return
			}
			simulationRepositoryExpectOutputs(t, outputs, err, testCase.expectedKeys, testCase.expectedTranscript)
			readerOutputs, readerError := simulaterepositories.NewSimulationOutputReader(forgeStore).FindOutputs(simulationRepositoryRunID)
			if readerError != nil || !reflect.DeepEqual(readerOutputs, outputs) {
				t.Errorf("expected the output reader to return the same outputs, got %v", readerError)
			}
		})
	}
}

// simulationRepositoryExpectUnreadable checks the ErrSimulationOutputUnreadable fields, message and exit code.
func simulationRepositoryExpectUnreadable(t *testing.T, err error, expectedFile string, expectedLine int) {
	t.Helper()

	var unreadableError *simulateerrors.ErrSimulationOutputUnreadable
	if !errors.As(err, &unreadableError) {
		t.Fatalf("expected ErrSimulationOutputUnreadable, got %v", err)
	}
	if unreadableError.File != expectedFile || unreadableError.Line != expectedLine {
		t.Errorf("expected %s line %d, got %s line %d", expectedFile, expectedLine, unreadableError.File, unreadableError.Line)
	}
	expectedPrefix := "cannot read " + expectedFile + ": "
	if expectedLine > 0 {
		expectedPrefix = "cannot read " + expectedFile + " line " + strconv.Itoa(expectedLine) + ": "
	}
	if !strings.HasPrefix(err.Error(), expectedPrefix) {
		t.Errorf("expected the message to start with %q, got %q", expectedPrefix, err.Error())
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
}

// simulationRepositoryExpectOutputs checks that the ledger keeps file order (Ledger[i] is line i+1).
func simulationRepositoryExpectOutputs(t *testing.T, outputs *verifymodels.SimulationOutputs, err error, expectedKeys []string, expectedTranscript int) {
	t.Helper()

	if err != nil || outputs == nil {
		t.Fatalf("expected outputs, got %v", err)
	}
	if outputs.Summary.RunID != simulationRepositoryRunID || outputs.Summary.Fires.Planned != 3 {
		t.Errorf("unexpected summary %+v", outputs.Summary)
	}
	if len(outputs.Ledger) != len(expectedKeys) {
		t.Fatalf("expected %d ledger entries, got %d", len(expectedKeys), len(outputs.Ledger))
	}
	for index, expectedKey := range expectedKeys {
		if outputs.Ledger[index].IdempotencyKey != expectedKey {
			t.Errorf("expected Ledger[%d] to be line %d", index, index+1)
		}
	}
	if len(outputs.Transcript) != expectedTranscript {
		t.Errorf("expected %d transcript events, got %d", expectedTranscript, len(outputs.Transcript))
	}
}

// T08 (R29): FindRun returns a saved run unchanged and fs.ErrNotExist for a run that was never saved.
func TestSimulationRepositoryFindRunReturnsTheSavedRun(t *testing.T) {
	forgeStore := storage.NewMemoryFileStore()
	simulationRepository := simulaterepositories.NewSimulationRepository(forgeStore, storage.NewMemoryFileStore())
	run := simulationRepositoryTestRun(simulationRepositoryRunID, testutil.FixedTime)
	if err := simulationRepository.SaveRun(run); err != nil {
		t.Fatalf("could not save the run: %v", err)
	}

	foundRun, findError := simulaterepositories.NewSimulationOutputReader(forgeStore).FindRun(simulationRepositoryRunID)
	_, missingError := simulationRepository.FindRun("run-20261128T090000-ffffff")

	if findError != nil || !reflect.DeepEqual(foundRun, run) {
		t.Errorf("expected the saved run back, got %+v and %v", foundRun, findError)
	}
	if !errors.Is(missingError, fs.ErrNotExist) {
		t.Errorf("expected fs.ErrNotExist for a missing run, got %v", missingError)
	}
}

// T09 (R29, R05): FindLatestRun is fs.ErrNotExist before any run and then the newest saved run; CompiledEntryExists
// looks for src/main.ts in the project store only.
func TestSimulationRepositoryFindLatestRunAndCompiledEntry(t *testing.T) {
	forgeStore := storage.NewMemoryFileStore()
	projectStore := storage.NewMemoryFileStore()
	simulationRepository := simulaterepositories.NewSimulationRepository(forgeStore, projectStore)

	_, noneError := simulationRepository.FindLatestRun()
	existsBefore, beforeError := simulationRepository.CompiledEntryExists()
	firstRun := simulationRepositoryTestRun(simulationRepositoryRunID, testutil.FixedTime)
	secondRun := simulationRepositoryTestRun("run-20261128T100000-abcdef", testutil.FixedTime.Add(time.Hour))
	firstError := simulationRepository.SaveRun(firstRun)
	secondError := simulationRepository.SaveRun(secondRun)
	latestRun, latestError := simulaterepositories.NewSimulationOutputReader(forgeStore).FindLatestRun()
	forgeOnlyError := forgeStore.WriteFile("src/main.ts", []byte("// not the project store\n"))
	existsInForgeOnly, _ := simulationRepository.CompiledEntryExists()
	projectError := projectStore.WriteFile("src/main.ts", []byte("// main\n"))
	existsAfter, afterError := simulationRepository.CompiledEntryExists()

	if !errors.Is(noneError, fs.ErrNotExist) {
		t.Errorf("expected fs.ErrNotExist before any run, got %v", noneError)
	}
	if firstError != nil || secondError != nil || forgeOnlyError != nil || projectError != nil {
		t.Fatalf("unexpected setup errors: %v %v %v %v", firstError, secondError, forgeOnlyError, projectError)
	}
	if latestError != nil || !reflect.DeepEqual(latestRun, secondRun) {
		t.Errorf("expected the second run as latest, got %+v and %v", latestRun, latestError)
	}
	if existsBefore || beforeError != nil {
		t.Errorf("expected no compiled entry before, got %v and %v", existsBefore, beforeError)
	}
	if existsInForgeOnly {
		t.Errorf("expected src/main.ts in the .forge store not to count")
	}
	if !existsAfter || afterError != nil {
		t.Errorf("expected the compiled entry after writing it, got %v and %v", existsAfter, afterError)
	}
}

// T08, T09 (R29, §4.1; review F04): FindRun and FindLatestRun refuse result.json and latest.json whose schema_version
// is not 1, naming the file, instead of returning a half-empty run.
func TestSimulationRepositoryRefusesRunAndLatestOfAnotherSchemaVersion(t *testing.T) {
	testCases := []struct {
		name          string
		resultVersion int
		latestVersion int
		readLatest    bool
		expectedFile  string
	}{
		{name: "FindRun with result.json version 2", resultVersion: 2, latestVersion: 1, expectedFile: verifymodels.SimulationResultFileName},
		{name: "FindLatestRun with result.json version 2", resultVersion: 2, latestVersion: 1, readLatest: true, expectedFile: verifymodels.SimulationResultFileName},
		{name: "FindLatestRun with latest.json version 2", resultVersion: 1, latestVersion: 2, readLatest: true, expectedFile: verifymodels.SimulationLatestFile},
		{name: "FindRun with result.json version 0", resultVersion: 0, latestVersion: 1, expectedFile: verifymodels.SimulationResultFileName},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			forgeStore := storage.NewMemoryFileStore()
			simulationRepository := simulaterepositories.NewSimulationRepository(forgeStore, storage.NewMemoryFileStore())
			run := simulationRepositoryTestRun(simulationRepositoryRunID, testutil.FixedTime)
			run.SchemaVersion = testCase.resultVersion
			if err := simulationRepository.SaveRun(run); err != nil {
				t.Fatalf("could not save the run: %v", err)
			}
			latestJSON := `{"schema_version":` + strconv.Itoa(testCase.latestVersion) + `,"run_id":"` + simulationRepositoryRunID + `"}`
			if err := forgeStore.WriteFile(verifymodels.SimulationLatestFile, []byte(latestJSON)); err != nil {
				t.Fatalf("could not write latest.json: %v", err)
			}

			var foundRun *verifymodels.SimulationRun
			var err error
			if testCase.readLatest {
				foundRun, err = simulationRepository.FindLatestRun()
			} else {
				foundRun, err = simulationRepository.FindRun(simulationRepositoryRunID)
			}

			if foundRun != nil {
				t.Errorf("expected no run, got %+v", foundRun)
			}
			simulationRepositoryExpectUnreadable(t, err, testCase.expectedFile, 0)
			if !strings.Contains(err.Error(), "schema_version") {
				t.Errorf("expected the message to name schema_version, got %q", err.Error())
			}
		})
	}
}

// Ids and lines of the S79 node input reader tests.
const (
	nodeInputsRepositorySimulationRunID = "run-20261130T000000-a1b2c3"
	nodeInputsRepositoryFireRunID       = "run-20261204T130000-77ab01"
	nodeInputsRepositoryDraftInputs     = `{"row":{"row_id":"r9","text":"Our release-day meme","link":"https://example.com/r9","status":"queued"}}`
	nodeInputsRepositoryPublishInputs   = `{"text":"lol this meme is us on release day","link":"https://example.com/r9"}`
)

// nodeInputsRepositoryPath is judge/sim-inputs/<simulation run>/<fire run>/inputs.jsonl in the Forge store.
func nodeInputsRepositoryPath() string {
	return "judge/sim-inputs/" + nodeInputsRepositorySimulationRunID + "/" + nodeInputsRepositoryFireRunID + "/inputs.jsonl"
}

// nodeInputsRepositoryLine returns one recorded inputs.jsonl line (no newline) of the §4.1 example.
func nodeInputsRepositoryLine(nodeID string, startedAt string, inputsJSON string) string {
	return `{"schema_version":1,"run_id":"` + nodeInputsRepositoryFireRunID + `","node_id":"` + nodeID + `","started_at":"` + startedAt +
		`","inputs_hash":"` + strings.Repeat("4b", 32) + `","inputs_status":"recorded","inputs":` + inputsJSON + `}`
}

// nodeInputsRepositoryStoreWith returns a memory store holding the test inputs file with the given text.
func nodeInputsRepositoryStoreWith(t *testing.T, text string) *storage.MemoryFileStore {
	t.Helper()

	store := storage.NewMemoryFileStore()
	if err := store.WriteFile(nodeInputsRepositoryPath(), []byte(text)); err != nil {
		t.Fatalf("could not write the inputs file: %v", err)
	}
	return store
}

// T06 (R06): FindNodeInputs reads judge/sim-inputs/<run>/<fire>/inputs.jsonl in file order; a missing file is empty.
func TestFindNodeInputsReadsRecordsInFileOrder(t *testing.T) {
	truncatedLine := `{"schema_version":1,"run_id":"` + nodeInputsRepositoryFireRunID + `","node_id":"enrich","started_at":"2026-12-04T13:00:01.000Z",` +
		`"inputs_hash":"` + strings.Repeat("9e", 32) + `","inputs_status":"truncated","inputs_bytes":70211}`
	store := nodeInputsRepositoryStoreWith(t, nodeInputsRepositoryLine("draft", "2026-12-04T13:00:00.000Z", nodeInputsRepositoryDraftInputs)+"\n"+
		nodeInputsRepositoryLine("publish", "2026-12-04T13:00:02.000Z", nodeInputsRepositoryPublishInputs)+"\n"+truncatedLine+"\n")
	reader := simulaterepositories.NewSimulationNodeInputReader(store)

	records, err := reader.FindNodeInputs(nodeInputsRepositorySimulationRunID, nodeInputsRepositoryFireRunID)
	missingRecords, missingErr := reader.FindNodeInputs(nodeInputsRepositorySimulationRunID, "run-20261205T090000-88cd02")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if verifymodels.SimulationNodeInputsFolder != "judge/sim-inputs" || verifymodels.SimulationNodeInputsFileName != "inputs.jsonl" {
		t.Errorf("unexpected inputs location %q / %q", verifymodels.SimulationNodeInputsFolder, verifymodels.SimulationNodeInputsFileName)
	}
	if len(records) != 3 || records[0].NodeID != "draft" || records[1].NodeID != "publish" || records[2].NodeID != "enrich" {
		t.Fatalf("expected draft, publish, enrich in file order, got %+v", records)
	}
	first := records[0]
	expectedStart := time.Date(2026, 12, 4, 13, 0, 0, 0, time.UTC)
	if first.SchemaVersion != 1 || first.RunID != nodeInputsRepositoryFireRunID || !first.StartedAt.Equal(expectedStart) ||
		first.InputsHash != strings.Repeat("4b", 32) || first.InputsStatus != verifymodels.NodeInputStatusRecorded {
		t.Errorf("unexpected first record %+v", first)
	}
	if string(first.Inputs) != nodeInputsRepositoryDraftInputs {
		t.Errorf("expected the raw inputs kept, got %s", first.Inputs)
	}
	if records[2].InputsStatus != verifymodels.NodeInputStatusTruncated || records[2].InputsBytes != 70211 || len(records[2].Inputs) != 0 {
		t.Errorf("unexpected truncated record %+v", records[2])
	}
	if missingErr != nil || len(missingRecords) != 0 {
		t.Errorf("expected a missing file to be empty and nil, got %d records and %v", len(missingRecords), missingErr)
	}
	if _, isReader := simulaterepositories.NewSimulationRepository(store, nil).(types.SimulationNodeInputReader); !isReader {
		t.Error("expected the S44 simulation repository to implement SimulationNodeInputReader too")
	}
}

// T07 (R07; E13, finder E20, E21): bad lines are ErrSimulationOutputUnreadable with the 1-based line; a storage
// error comes back unchanged.
func TestFindNodeInputsRejectsBadLines(t *testing.T) {
	goodLine := nodeInputsRepositoryLine("draft", "2026-12-04T13:00:00.000Z", nodeInputsRepositoryDraftInputs)
	testCases := []struct {
		name         string
		text         string
		expectedLine int
	}{
		{name: "not JSON", text: goodLine + "\n{bad\n", expectedLine: 2},
		{name: "a partial last line", text: goodLine + "\n" + goodLine[:40], expectedLine: 2},
		{name: "a blank middle line", text: goodLine + "\n\n" + goodLine + "\n", expectedLine: 2},
		{name: "an unknown field", text: strings.Replace(goodLine, `"schema_version":1,`, `"schema_version":1,"extra":1,`, 1) + "\n", expectedLine: 1},
		{name: "schema_version 2", text: goodLine + "\n" + strings.Replace(goodLine, `"schema_version":1`, `"schema_version":2`, 1) + "\n", expectedLine: 2},
		{name: "no schema_version", text: strings.Replace(goodLine, `"schema_version":1,`, "", 1) + "\n", expectedLine: 1},
		{name: "a started_at that is not a time", text: strings.Replace(goodLine, "2026-12-04T13:00:00.000Z", "yesterday", 1) + "\n", expectedLine: 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			reader := simulaterepositories.NewSimulationNodeInputReader(nodeInputsRepositoryStoreWith(t, testCase.text))

			_, err := reader.FindNodeInputs(nodeInputsRepositorySimulationRunID, nodeInputsRepositoryFireRunID)

			var unreadableError *simulateerrors.ErrSimulationOutputUnreadable
			if !errors.As(err, &unreadableError) {
				t.Fatalf("expected ErrSimulationOutputUnreadable, got %v", err)
			}
			if unreadableError.File != nodeInputsRepositoryPath() || unreadableError.Line != testCase.expectedLine {
				t.Errorf("expected %s line %d, got %s line %d", nodeInputsRepositoryPath(), testCase.expectedLine, unreadableError.File, unreadableError.Line)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("expected exit 1, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}

	t.Run("a storage error comes back unchanged", func(t *testing.T) {
		reader := simulaterepositories.NewSimulationNodeInputReader(testutil.FailingFileStore{})

		_, err := reader.FindNodeInputs(nodeInputsRepositorySimulationRunID, nodeInputsRepositoryFireRunID)

		var unreadableError *simulateerrors.ErrSimulationOutputUnreadable
		if !errors.Is(err, testutil.ErrDiskFull) || errors.As(err, &unreadableError) {
			t.Errorf("expected the disk error unchanged, got %v", err)
		}
	})
}
