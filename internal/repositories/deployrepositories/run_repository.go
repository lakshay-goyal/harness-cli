package deployrepositories

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"strings"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/storage"
)

// The files of the run index and of one run (S51 §4.2, S27 §4.4).
const (
	runIndexFileName      = "deploy/runs.jsonl"
	runsFolderName        = "runs"
	runRecordFileName     = "run.json"
	runTraceFileName      = "trace.jsonl"
	runOutputFileName     = "output.log"
	runTraceSchemaVersion = 1
)

// RunRepository appends to the run index and reads what the runtime wrote for each run.
type RunRepository interface {
	AppendRunIndexEntry(entry deploymodels.RunIndexEntry) error
	// ListRunIndexEntries returns every index line in file order; a missing index is empty.
	ListRunIndexEntries() ([]deploymodels.RunIndexEntry, error)
	// FindRuntimeRunRecord returns an fs.ErrNotExist error when runs/<id>/run.json is missing.
	FindRuntimeRunRecord(runID string) (*deploymodels.RuntimeRunRecord, error)
	// FindTraceSpans returns the run's trace lines; a missing trace is empty.
	FindTraceSpans(runID string) ([]deploymodels.TraceSpan, error)
	AppendRunOutput(runID string, text string) error
	// FindRunOutput returns runs/<id>/output.log; a missing file is "".
	FindRunOutput(runID string) (string, error)
}

type runRepository struct {
	fileStore storage.FileStore
}

// NewRunRepository creates a RunRepository on top of any FileStore.
func NewRunRepository(fileStore storage.FileStore) RunRepository {
	return &runRepository{fileStore: fileStore}
}

// AppendRunIndexEntry adds one JSON line to deploy/runs.jsonl.
func (repository *runRepository) AppendRunIndexEntry(entry deploymodels.RunIndexEntry) error {
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	return repository.fileStore.AppendFile(runIndexFileName, append(data, '\n'))
}

// ListRunIndexEntries reads deploy/runs.jsonl. A bad line is ErrDeployFileCorrupt with its line number.
func (repository *runRepository) ListRunIndexEntries() ([]deploymodels.RunIndexEntry, error) {
	lines, err := repository.readLines(runIndexFileName)
	if err != nil {
		return nil, err
	}
	entries := []deploymodels.RunIndexEntry{}
	for lineIndex, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		lineNumber := lineIndex + 1
		if err := checkDeployFileVersion([]byte(line), runIndexFileName, lineNumber, deploymodels.CurrentRunIndexSchemaVersion); err != nil {
			return nil, err
		}
		var entry deploymodels.RunIndexEntry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			return nil, deployerrors.NewErrDeployFileCorrupt(runIndexFileName, lineNumber, err.Error())
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// FindRuntimeRunRecord reads runs/<id>/run.json, written by the runtime.
func (repository *runRepository) FindRuntimeRunRecord(runID string) (*deploymodels.RuntimeRunRecord, error) {
	recordPath := runFilePath(runID, runRecordFileName)
	data, err := repository.fileStore.ReadFile(recordPath)
	if err != nil {
		return nil, err
	}
	var record deploymodels.RuntimeRunRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return nil, deployerrors.NewErrDeployFileCorrupt(recordPath, 0, err.Error())
	}
	return &record, nil
}

// FindTraceSpans reads runs/<id>/trace.jsonl. A bad line is ErrDeployFileCorrupt with its line number.
func (repository *runRepository) FindTraceSpans(runID string) ([]deploymodels.TraceSpan, error) {
	tracePath := runFilePath(runID, runTraceFileName)
	lines, err := repository.readLines(tracePath)
	if err != nil {
		return nil, err
	}
	spans := []deploymodels.TraceSpan{}
	for lineIndex, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		lineNumber := lineIndex + 1
		if err := checkDeployFileVersion([]byte(line), tracePath, lineNumber, runTraceSchemaVersion); err != nil {
			return nil, err
		}
		var span deploymodels.TraceSpan
		if err := json.Unmarshal([]byte(line), &span); err != nil {
			return nil, deployerrors.NewErrDeployFileCorrupt(tracePath, lineNumber, err.Error())
		}
		spans = append(spans, span)
	}
	return spans, nil
}

// AppendRunOutput adds text to runs/<id>/output.log.
func (repository *runRepository) AppendRunOutput(runID string, text string) error {
	return repository.fileStore.AppendFile(runFilePath(runID, runOutputFileName), []byte(text))
}

// FindRunOutput reads runs/<id>/output.log.
func (repository *runRepository) FindRunOutput(runID string) (string, error) {
	data, err := repository.fileStore.ReadFile(runFilePath(runID, runOutputFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// readLines returns the lines of a file; a missing file has none.
func (repository *runRepository) readLines(filePath string) ([]string, error) {
	data, err := repository.fileStore.ReadFile(filePath)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	return strings.Split(string(data), "\n"), nil
}

// runFilePath is runs/<id>/<file name>.
func runFilePath(runID string, fileName string) string {
	return path.Join(runsFolderName, runID, fileName)
}
