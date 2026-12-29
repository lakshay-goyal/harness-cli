package shared

import (
	"fmt"
	"sort"
	"strings"

	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// retainedRunCount is how many recent runs keep all their work and saved outputs (S08-036).
const retainedRunCount = 10

type runCleanupService struct {
	fileStore types.FileStore
}

// NewRunCleanupService builds the retention service on the forge FileStore.
func NewRunCleanupService(forgeFileStore types.FileStore) types.RunCleanupService {
	return &runCleanupService{fileStore: forgeFileStore}
}

// Clean removes the saved step outputs/ of runs older than the last ten runs, and those of their work/ files that a newer
// run also has. The newest copy of a work file stays, however old its run is, because later runs still read it: a chat
// is a run too, and it writes no research or design. Summaries and deployed runs are never touched. It reports what it
// removed.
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
	newestRuns, err := sharedrepositories.NewestRunByWorkFile(service.fileStore)
	if err != nil {
		return result, err
	}
	for _, runID := range older {
		if protectedSet[runID] {
			continue
		}
		removed, cleanErr := service.cleanRun(runID, newestRuns)
		if cleanErr != nil {
			return result, cleanErr
		}
		result.RemovedWork = append(result.RemovedWork, removed...)
	}
	result.Message = cleanupMessage(result.RemovedWork, result.KeptRuns, result.Protected)
	return result, nil
}

// cleanRun removes the replaced work files and the saved outputs of one old run and returns the removed paths.
func (service *runCleanupService) cleanRun(runID string, newestRuns map[string]string) ([]string, error) {
	removed, err := service.deleteReplacedWorkFiles(runID, newestRuns)
	if err != nil {
		return nil, err
	}
	removedOutputs, err := sharedrepositories.ListRunOutputFiles(service.fileStore, runID)
	if err != nil {
		return nil, err
	}
	if len(removedOutputs) == 0 {
		return removed, nil
	}
	if err := sharedrepositories.DeleteRunOutputs(service.fileStore, runID); err != nil {
		return nil, err
	}
	return append(removed, removedOutputs...), nil
}

// deleteReplacedWorkFiles deletes the work files of one old run that a newer run also has, so a reader gets the same
// answer before and after. It returns the deleted paths.
func (service *runCleanupService) deleteReplacedWorkFiles(runID string, newestRuns map[string]string) ([]string, error) {
	workFiles, err := sharedrepositories.ListRunWorkFiles(service.fileStore, runID)
	if err != nil {
		return nil, err
	}
	deleted := []string{}
	for _, workFile := range workFiles {
		if newestRuns[sharedrepositories.PathInsideRunWork(runID, workFile)] == runID {
			continue
		}
		if err := service.fileStore.DeleteFile(workFile); err != nil {
			return nil, err
		}
		deleted = append(deleted, workFile)
	}
	return deleted, nil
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
