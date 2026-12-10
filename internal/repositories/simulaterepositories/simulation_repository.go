package simulaterepositories

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/storage"
)

// SimulationOutputReader is the one Go reader of S35's harness files (summary.json, ledger.jsonl,
// transcript.jsonl) and of S44's result.json / latest.json. S48 and S49 reuse it; nobody else decodes these files.
type SimulationOutputReader interface {
	// FindOutputs reads the three harness files of a run. A missing summary is fs.ErrNotExist; a missing
	// ledger or transcript is empty; bad JSON or a wrong version is *apperrors.ErrSimulationOutputUnreadable.
	FindOutputs(runID string) (*verifymodels.SimulationOutputs, error)
	// FindRun reads sim/<run-id>/result.json; a missing file is fs.ErrNotExist.
	FindRun(runID string) (*verifymodels.SimulationRun, error)
	// FindLatestRun reads the run sim/latest.json points at; no latest.json is fs.ErrNotExist.
	FindLatestRun() (*verifymodels.SimulationRun, error)
}

// SimulationRepository is the reader plus the writes only S44 makes.
type SimulationRepository interface {
	SimulationOutputReader
	// CompiledEntryExists reports whether the project store has src/main.ts.
	CompiledEntryExists() (bool, error)
	// SaveFaultPlan writes sim/fault-plans/<run-id>.json and returns that .forge-relative path.
	SaveFaultPlan(runID string, plan verifymodels.FaultPlan) (string, error)
	// SaveRun writes sim/<run-id>/result.json, then sim/latest.json.
	SaveRun(run *verifymodels.SimulationRun) error
}

type simulationRepository struct {
	forgeFileStore   storage.FileStore
	projectFileStore storage.FileStore // nil for the output reader
}

// NewSimulationRepository creates a SimulationRepository on the .forge store and the project root store.
func NewSimulationRepository(forgeFileStore storage.FileStore, projectFileStore storage.FileStore) SimulationRepository {
	return &simulationRepository{forgeFileStore: forgeFileStore, projectFileStore: projectFileStore}
}

// NewSimulationOutputReader reads only the .forge store (same struct, no project store).
func NewSimulationOutputReader(forgeFileStore storage.FileStore) SimulationOutputReader {
	return &simulationRepository{forgeFileStore: forgeFileStore}
}

// FindOutputs reads summary.json, ledger.jsonl and transcript.jsonl of one run.
func (repository *simulationRepository) FindOutputs(runID string) (*verifymodels.SimulationOutputs, error) {
	summaryBytes, err := repository.readRunFile(runID, verifymodels.SimulationSummaryFileName)
	if err != nil {
		return nil, err
	}
	summary, err := decodeSimulationSummary(summaryBytes)
	if err != nil {
		return nil, err
	}
	ledger, err := repository.findLedger(runID)
	if err != nil {
		return nil, err
	}
	transcript, err := repository.findTranscript(runID)
	if err != nil {
		return nil, err
	}
	return &verifymodels.SimulationOutputs{Summary: summary, Ledger: ledger, Transcript: transcript}, nil
}

// FindRun reads and decodes sim/<run-id>/result.json.
func (repository *simulationRepository) FindRun(runID string) (*verifymodels.SimulationRun, error) {
	data, err := repository.readRunFile(runID, verifymodels.SimulationResultFileName)
	if err != nil {
		return nil, err
	}
	var run verifymodels.SimulationRun
	if err := json.Unmarshal(data, &run); err != nil {
		return nil, simulateerrors.NewErrSimulationOutputUnreadable(verifymodels.SimulationResultFileName, 0, err.Error())
	}
	if err := checkSimulationSchemaVersion(verifymodels.SimulationResultFileName, run.SchemaVersion); err != nil {
		return nil, err
	}
	return &run, nil
}

// FindLatestRun reads sim/latest.json and then the run it names. A pointer to a run without result.json is
// unreadable, not "not found", so a caller never mistakes it for "no simulation yet".
func (repository *simulationRepository) FindLatestRun() (*verifymodels.SimulationRun, error) {
	data, err := repository.forgeFileStore.ReadFile(verifymodels.SimulationLatestFile)
	if err != nil {
		return nil, err
	}
	var latest verifymodels.LatestSimulation
	if err := json.Unmarshal(data, &latest); err != nil {
		return nil, simulateerrors.NewErrSimulationOutputUnreadable(verifymodels.SimulationLatestFile, 0, err.Error())
	}
	if err := checkSimulationSchemaVersion(verifymodels.SimulationLatestFile, latest.SchemaVersion); err != nil {
		return nil, err
	}
	run, err := repository.FindRun(latest.RunID)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, simulateerrors.NewErrSimulationOutputUnreadable(verifymodels.SimulationLatestFile, 0, fmt.Sprintf("it names run %q, which has no result.json", latest.RunID))
	}
	return run, err
}

// CompiledEntryExists reports whether src/main.ts is in the project store.
func (repository *simulationRepository) CompiledEntryExists() (bool, error) {
	if repository.projectFileStore == nil {
		return false, fs.ErrInvalid
	}
	return repository.projectFileStore.FileExists(verifymodels.CompiledEntryFile)
}

// SaveFaultPlan writes the plan as two-space indented JSON with a final newline.
func (repository *simulationRepository) SaveFaultPlan(runID string, plan verifymodels.FaultPlan) (string, error) {
	if !isSafeSimulationRunFolder(runID) {
		return "", unsafeSimulationRunError(runID)
	}
	planPath := path.Join(verifymodels.SimulationFaultPlanFolder, runID+".json")
	if err := repository.writeIndentedJSON(planPath, plan); err != nil {
		return "", err
	}
	return planPath, nil
}

// SaveRun writes result.json first and latest.json only after it, so latest.json never names a missing run.
func (repository *simulationRepository) SaveRun(run *verifymodels.SimulationRun) error {
	if run == nil {
		return fs.ErrInvalid
	}
	if !isSafeSimulationRunFolder(run.RunID) {
		return unsafeSimulationRunError(run.RunID)
	}
	resultPath := path.Join(verifymodels.SimulationDirectory, run.RunID, verifymodels.SimulationResultFileName)
	if err := repository.writeIndentedJSON(resultPath, run); err != nil {
		return err
	}
	latest := verifymodels.LatestSimulation{SchemaVersion: verifymodels.CurrentSimulationSchemaVersion, RunID: run.RunID, CreatedAt: run.CreatedAt}
	return repository.writeIndentedJSON(verifymodels.SimulationLatestFile, latest)
}

// readRunFile reads one file of sim/<run-id>/, refusing a run id that would leave that folder.
func (repository *simulationRepository) readRunFile(runID string, fileName string) ([]byte, error) {
	if !isSafeSimulationRunFolder(runID) {
		return nil, unsafeSimulationRunError(runID)
	}
	return repository.forgeFileStore.ReadFile(path.Join(verifymodels.SimulationDirectory, runID, fileName))
}

// findLedger reads ledger.jsonl; a missing file is an empty ledger.
func (repository *simulationRepository) findLedger(runID string) ([]verifymodels.LedgerEntry, error) {
	lines, err := repository.readJSONLines(runID, verifymodels.SimulationLedgerFileName)
	if err != nil {
		return nil, err
	}
	entries := []verifymodels.LedgerEntry{}
	for index, line := range lines {
		var entry verifymodels.LedgerEntry
		if err := decodeSimulationLine(verifymodels.SimulationLedgerFileName, index+1, line, &entry); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// findTranscript reads transcript.jsonl; a missing file is an empty transcript.
func (repository *simulationRepository) findTranscript(runID string) ([]verifymodels.TranscriptEvent, error) {
	lines, err := repository.readJSONLines(runID, verifymodels.SimulationTranscriptFileName)
	if err != nil {
		return nil, err
	}
	events := []verifymodels.TranscriptEvent{}
	for index, line := range lines {
		var event verifymodels.TranscriptEvent
		if err := decodeSimulationLine(verifymodels.SimulationTranscriptFileName, index+1, line, &event); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, nil
}

// readJSONLines splits a JSONL file on "\n" and drops the empty piece after the final newline.
// It does not use bufio.Scanner, so a line of any length is read. A missing file has no lines.
func (repository *simulationRepository) readJSONLines(runID string, fileName string) ([]string, error) {
	data, err := repository.readRunFile(runID, fileName)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(data), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines, nil
}

// writeIndentedJSON writes value as two-space indented JSON with a final newline, atomically.
func (repository *simulationRepository) writeIndentedJSON(relativePath string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return repository.forgeFileStore.WriteFile(relativePath, append(data, '\n'))
}

// simulationVersionHeader is the one field read first from every simulation line or file.
type simulationVersionHeader struct {
	SchemaVersion int `json:"schema_version"`
}

// decodeSimulationSummary decodes summary.json and refuses any schema version other than 1.
func decodeSimulationSummary(data []byte) (verifymodels.SimulationSummary, error) {
	var summary verifymodels.SimulationSummary
	if err := json.Unmarshal(data, &summary); err != nil {
		return verifymodels.SimulationSummary{}, simulateerrors.NewErrSimulationOutputUnreadable(verifymodels.SimulationSummaryFileName, 0, err.Error())
	}
	if err := checkSimulationSchemaVersion(verifymodels.SimulationSummaryFileName, summary.SchemaVersion); err != nil {
		return verifymodels.SimulationSummary{}, err
	}
	return summary, nil
}

// checkSimulationSchemaVersion refuses a whole simulation file whose schema_version is not the one Forge knows,
// so a file from a newer Forge is never read as half-empty data.
func checkSimulationSchemaVersion(fileName string, schemaVersion int) error {
	if schemaVersion == verifymodels.CurrentSimulationSchemaVersion {
		return nil
	}
	reason := fmt.Sprintf("schema_version %d is not %d", schemaVersion, verifymodels.CurrentSimulationSchemaVersion)
	return simulateerrors.NewErrSimulationOutputUnreadable(fileName, 0, reason)
}

// decodeSimulationLine decodes one JSONL line into target. A blank line, bad JSON or a version other than 1
// is unreadable, naming the file and the 1-based line.
func decodeSimulationLine(fileName string, lineNumber int, line string, target any) error {
	if strings.TrimSpace(line) == "" {
		return simulateerrors.NewErrSimulationOutputUnreadable(fileName, lineNumber, "the line is blank")
	}
	var header simulationVersionHeader
	if err := json.Unmarshal([]byte(line), &header); err != nil {
		return simulateerrors.NewErrSimulationOutputUnreadable(fileName, lineNumber, err.Error())
	}
	if header.SchemaVersion != verifymodels.CurrentSimulationSchemaVersion {
		reason := fmt.Sprintf("schema_version %d is not %d", header.SchemaVersion, verifymodels.CurrentSimulationSchemaVersion)
		return simulateerrors.NewErrSimulationOutputUnreadable(fileName, lineNumber, reason)
	}
	if err := json.Unmarshal([]byte(line), target); err != nil {
		return simulateerrors.NewErrSimulationOutputUnreadable(fileName, lineNumber, err.Error())
	}
	return nil
}

// isSafeSimulationRunFolder reports whether runID names one folder directly inside sim/. It is a path-safety
// check, not input validation: callers validate user input with requests.ValidateSimulationRunID.
func isSafeSimulationRunFolder(runID string) bool {
	if runID == "" || runID == "." || runID == ".." {
		return false
	}
	return !strings.ContainsAny(runID, `/\`)
}

// unsafeSimulationRunError is the error for a run id that would read or write outside sim/<run-id>/.
func unsafeSimulationRunError(runID string) error {
	return &fs.PathError{Op: "open simulation run", Path: runID, Err: fs.ErrInvalid}
}

// SimulationNodeInputReader reads the node inputs the TS runtime recorded during a simulation (S79 §4.3).
type SimulationNodeInputReader interface {
	// FindNodeInputs reads judge/sim-inputs/<simulationRunID>/<fireRunID>/inputs.jsonl. Missing file → empty, nil.
	// Bad line → *apperrors.ErrSimulationOutputUnreadable{File, Line, Reason}. Callers validate the ids; an id that
	// would leave its folder is still refused here as a path error (the same check S44 uses).
	FindNodeInputs(simulationRunID string, fireRunID string) ([]verifymodels.NodeInputRecord, error)
}

// NewSimulationNodeInputReader reads only the .forge store (same struct as the S44 repository).
func NewSimulationNodeInputReader(forgeFileStore storage.FileStore) SimulationNodeInputReader {
	return &simulationRepository{forgeFileStore: forgeFileStore}
}

// FindNodeInputs reads the recorded inputs of one fire of one simulation, in file order.
func (repository *simulationRepository) FindNodeInputs(simulationRunID string, fireRunID string) ([]verifymodels.NodeInputRecord, error) {
	if !isSafeSimulationRunFolder(simulationRunID) {
		return nil, unsafeSimulationRunError(simulationRunID)
	}
	if !isSafeSimulationRunFolder(fireRunID) {
		return nil, unsafeSimulationRunError(fireRunID)
	}
	inputsPath := path.Join(verifymodels.SimulationNodeInputsFolder, simulationRunID, fireRunID, verifymodels.SimulationNodeInputsFileName)
	data, err := repository.forgeFileStore.ReadFile(inputsPath)
	if errors.Is(err, fs.ErrNotExist) {
		return []verifymodels.NodeInputRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	lines := strings.Split(string(data), "\n")
	// The one empty piece after the final "\n" is not a line.
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	records := []verifymodels.NodeInputRecord{}
	for index, line := range lines {
		record, err := decodeNodeInputLine(inputsPath, index+1, line)
		if err != nil {
			return nil, err
		}
		records = append(records, record)
	}
	return records, nil
}

// decodeNodeInputLine decodes one inputs.jsonl line strictly: a blank line, bad JSON, an unknown field or a
// schema_version other than 1 is unreadable, naming the file and the 1-based line.
func decodeNodeInputLine(inputsPath string, lineNumber int, line string) (verifymodels.NodeInputRecord, error) {
	if strings.TrimSpace(line) == "" {
		return verifymodels.NodeInputRecord{}, simulateerrors.NewErrSimulationOutputUnreadable(inputsPath, lineNumber, "the line is blank")
	}
	decoder := json.NewDecoder(strings.NewReader(line))
	decoder.DisallowUnknownFields()
	var record verifymodels.NodeInputRecord
	if err := decoder.Decode(&record); err != nil {
		return verifymodels.NodeInputRecord{}, simulateerrors.NewErrSimulationOutputUnreadable(inputsPath, lineNumber, err.Error())
	}
	if decoder.More() {
		return verifymodels.NodeInputRecord{}, simulateerrors.NewErrSimulationOutputUnreadable(inputsPath, lineNumber, "the line holds more than one JSON value")
	}
	if record.SchemaVersion != verifymodels.CurrentSimulationSchemaVersion {
		reason := fmt.Sprintf("schema_version %d is not %d", record.SchemaVersion, verifymodels.CurrentSimulationSchemaVersion)
		return verifymodels.NodeInputRecord{}, simulateerrors.NewErrSimulationOutputUnreadable(inputsPath, lineNumber, reason)
	}
	return record, nil
}
