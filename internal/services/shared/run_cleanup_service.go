package shared

import (
	"fmt"
	"sort"
	"strings"

	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// retainedRunCount is how many recent runs keep their full logs and work (S08-036).
const retainedRunCount = 10

type runCleanupService struct {
	fileStore types.FileStore
}

// NewRunCleanupService builds the retention service on the forge FileStore.
func NewRunCleanupService(forgeFileStore types.FileStore) types.RunCleanupService {
	return &runCleanupService{fileStore: forgeFileStore}
}

// Clean removes work/ and saved step outputs/ of runs older than the last ten runs, keeping their summary.json
// and never touching a deployed run. It reports what it removed.
func (service *runCleanupService) Clean() (types.RunCleanupResult, error) {
	result := types.RunCleanupResult{RemovedWork: []string{}, KeptRuns: []string{}, Protected: []string{}}
	runIDs, err := sharedrepositories.ListProjectRunIDs(service.fileStore)
	if err != nil {
		return result, err
	}
	deployedIDs, err := sharedrepositories.DeployedRunIDs(service.fileStore)
	if err != nil {
		return result, err
	}
	result.Protected = deployedIDs
	if len(runIDs) <= retainedRunCount {
		result.KeptRuns = append(result.KeptRuns, runIDs...)
		return result, nil
	}
	older := runIDs[:len(runIDs)-retainedRunCount]
	result.KeptRuns = append(result.KeptRuns, runIDs[len(runIDs)-retainedRunCount:]...)
	protectedSet := map[string]bool{}
	for _, runID := range deployedIDs {
		protectedSet[runID] = true
	}
	for _, runID := range older {
		if protectedSet[runID] {
			continue
		}
		removed, cleanErr := service.cleanRun(runID)
		if cleanErr != nil {
			return result, cleanErr
		}
		result.RemovedWork = append(result.RemovedWork, removed...)
	}
	result.Message = cleanupMessage(result.RemovedWork, result.KeptRuns, result.Protected)
	return result, nil
}

// cleanRun removes the work and saved outputs of one old run and returns the removed paths.
func (service *runCleanupService) cleanRun(runID string) ([]string, error) {
	removedWork, err := sharedrepositories.ListRunWorkFiles(service.fileStore, runID)
	if err != nil {
		return nil, err
	}
	removedOutputs, err := sharedrepositories.ListRunOutputFiles(service.fileStore, runID)
	if err != nil {
		return nil, err
	}
	if len(removedWork) == 0 && len(removedOutputs) == 0 {
		return nil, nil
	}
	if err := sharedrepositories.DeleteRunWork(service.fileStore, runID); err != nil {
		return nil, err
	}
	if err := sharedrepositories.DeleteRunOutputs(service.fileStore, runID); err != nil {
		return nil, err
	}
	return append(removedWork, removedOutputs...), nil
}

// ClearCache removes cache/ and reports what it removed.
func (service *runCleanupService) ClearCache() (types.RunCleanupResult, error) {
	result := types.RunCleanupResult{RemovedWork: []string{}, RemovedCache: []string{}, KeptRuns: []string{}, Protected: []string{}}
	removed, err := sharedrepositories.ClearCache(service.fileStore)
	if err != nil {
		return result, err
	}
	result.RemovedCache = removed
	if len(removed) > 0 {
		result.Message = fmt.Sprintf("removed %d cache file(s) from .forge/cache", len(removed))
	}
	return result, nil
}

func cleanupMessage(removedPaths []string, keptRuns []string, protectedRuns []string) string {
	if len(removedPaths) == 0 {
		return ""
	}
	removedRuns := sortedOldRuns(removedPaths)
	return fmt.Sprintf("removed old run work: %d file(s) from run(s) %s; kept the last %d runs and %d deployed run(s)",
		len(removedPaths), strings.Join(removedRuns, ", "), len(keptRuns), len(protectedRuns))
}

func sortedOldRuns(paths []string) []string {
	seen := map[string]bool{}
	runIDs := []string{}
	for _, item := range paths {
		parts := strings.Split(item, "/")
		if len(parts) >= 2 && parts[0] == "runs" && !seen[parts[1]] {
			seen[parts[1]] = true
			runIDs = append(runIDs, parts[1])
		}
	}
	sort.Strings(runIDs)
	return runIDs
}
