package deploy

import (
	"errors"
	"io/fs"
	"log/slog"
	"sort"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/services/shared"
)

// The limits of `forge runs --limit`.
const (
	DefaultRunListLimit = 20
	MaxRunListLimit     = 1000
)

// runListLimitReason is the reason given when --limit is out of range.
const runListLimitReason = "must be between 1 and 1000"

// RunQueryService reads the run index and one run's files for `forge runs` and `forge logs`.
type RunQueryService interface {
	// ListRuns returns the latest index entry of each run, newest started_at first, at most limit.
	ListRuns(limit int) ([]deploymodels.RunIndexEntry, error)
	// GetRunLog returns a run's index entries, run.json, trace spans and output, redacted.
	GetRunLog(runID string) (*deploymodels.RunLog, error)
}

type runQueryService struct {
	runRepository deployrepositories.RunRepository
	secretScanner shared.SecretScanner
	logger        *slog.Logger
}

// NewRunQueryService is the factory for RunQueryService.
func NewRunQueryService(runRepository deployrepositories.RunRepository, secretScanner shared.SecretScanner, logger *slog.Logger) RunQueryService {
	return &runQueryService{runRepository: runRepository, secretScanner: secretScanner, logger: logger}
}

// ListRuns is `forge runs`: the current state of each run, newest first.
func (service *runQueryService) ListRuns(limit int) ([]deploymodels.RunIndexEntry, error) {
	// 1. Check the limit.
	if limit < 1 || limit > MaxRunListLimit {
		return nil, sharederrors.NewErrInvalidInput("limit", runListLimitReason)
	}

	// 2. Read the run index (a missing index means no runs yet).
	entries, err := service.runRepository.ListRunIndexEntries()
	if err != nil {
		return nil, shared.LoadingDeployFilesError(service.logger, err)
	}

	// 3. Keep the latest line of each run, newest run first, and cut at the limit.
	latestEntries := latestRunIndexEntryOfEachRun(entries)
	if len(latestEntries) > limit {
		latestEntries = latestEntries[:limit]
	}
	return latestEntries, nil
}

// GetRunLog is `forge logs <run-id>`: everything Forge and the runtime recorded about one run.
func (service *runQueryService) GetRunLog(runID string) (*deploymodels.RunLog, error) {
	// 1. Check the run id before any path is built from it.
	if err := guardLiveRunIDFormat(runID); err != nil {
		return nil, err
	}

	// 2. Find the run's index lines and the runtime's run.json; with neither the run is unknown.
	entries, err := service.indexEntriesOfRun(runID)
	if err != nil {
		return nil, err
	}
	record, err := service.findRuntimeRunRecord(runID)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 && record == nil {
		return nil, deployerrors.NewErrRunNotFound(runID)
	}

	// 3. Read the trace and the output, with every literal secret hidden.
	spans, err := service.runRepository.FindTraceSpans(runID)
	if err != nil {
		return nil, shared.LoadingDeployFilesError(service.logger, err)
	}
	output, err := service.runRepository.FindRunOutput(runID)
	if err != nil {
		return nil, shared.LoadingDeployFilesError(service.logger, err)
	}
	for spanIndex := range spans {
		spans[spanIndex].Output = redactDeployJSONForDisplay(spans[spanIndex].Output, service.secretScanner)
	}
	return &deploymodels.RunLog{RunID: runID, Entries: entries, Record: record, Spans: spans, Output: shared.RedactText(output, service.secretScanner)}, nil
}

// indexEntriesOfRun returns the index lines of one run, in file order.
func (service *runQueryService) indexEntriesOfRun(runID string) ([]deploymodels.RunIndexEntry, error) {
	allEntries, err := service.runRepository.ListRunIndexEntries()
	if err != nil {
		return nil, shared.LoadingDeployFilesError(service.logger, err)
	}
	runEntries := []deploymodels.RunIndexEntry{}
	for _, entry := range allEntries {
		if entry.RunID == runID {
			runEntries = append(runEntries, entry)
		}
	}
	return runEntries, nil
}

// findRuntimeRunRecord returns run.json, or nil when the runtime wrote none.
func (service *runQueryService) findRuntimeRunRecord(runID string) (*deploymodels.RuntimeRunRecord, error) {
	record, err := service.runRepository.FindRuntimeRunRecord(runID)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, shared.LoadingDeployFilesError(service.logger, err)
	}
	return record, nil
}

// latestRunIndexEntryOfEachRun keeps the last index line of every run id and sorts them newest started_at first.
func latestRunIndexEntryOfEachRun(entries []deploymodels.RunIndexEntry) []deploymodels.RunIndexEntry {
	positionOfRun := map[string]int{}
	latestEntries := []deploymodels.RunIndexEntry{}
	for _, entry := range entries {
		position, seen := positionOfRun[entry.RunID]
		if seen {
			latestEntries[position] = entry
			continue
		}
		positionOfRun[entry.RunID] = len(latestEntries)
		latestEntries = append(latestEntries, entry)
	}
	sort.SliceStable(latestEntries, func(first, second int) bool {
		return latestEntries[first].StartedAt.After(latestEntries[second].StartedAt)
	})
	return latestEntries
}
