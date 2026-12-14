package monitor_test

import (
	"fmt"
	"sort"
	"testing"
	"time"

	monitor "harness_cli/internal/services/monitor"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/testutil"
)

// northStarRunEntry builds one run index line.
func northStarRunEntry(runID string, status string, startedAt time.Time) deploymodels.RunIndexEntry {
	return deploymodels.RunIndexEntry{
		SchemaVersion: deploymodels.CurrentRunIndexSchemaVersion,
		RunID:         runID,
		Status:        status,
		Trigger:       deploymodels.RunTriggerSchedule,
		StartedAt:     startedAt,
		RecordedAt:    startedAt,
	}
}

// northStarRunIDs lists the run ids in the given order.
func northStarRunIDs(runs []deploymodels.RunIndexEntry) []string {
	runIDs := []string{}
	for _, run := range runs {
		runIDs = append(runIDs, run.RunID)
	}
	return runIDs
}

// T13 (R11, E22, E33): the last line of a run id wins, and runs that started before the deployment are dropped.
func TestRunIndexHelpersKeepLastLinePerRunAndOrderFinishedRuns(t *testing.T) {
	deployedAt := testutil.FixedTime.Add(-10 * 24 * time.Hour)
	beforeDeploy := deployedAt.Add(-time.Hour)
	entries := []deploymodels.RunIndexEntry{
		northStarRunEntry("run-a", deploymodels.RunStatusRunning, deployedAt.Add(time.Hour)),
		northStarRunEntry("run-b", deploymodels.RunStatusSucceeded, beforeDeploy),
		northStarRunEntry("run-a", deploymodels.RunStatusFailed, deployedAt.Add(time.Hour)),
		northStarRunEntry("run-c", deploymodels.RunStatusSucceeded, deployedAt.Add(2*time.Hour)),
		northStarRunEntry("run-d", deploymodels.RunStatusRefused, deployedAt.Add(3*time.Hour)),
		northStarRunEntry("run-e", deploymodels.RunStatusWaitingApproval, deployedAt.Add(4*time.Hour)),
		northStarRunEntry("run-f", deploymodels.RunStatusSkipped, deployedAt.Add(5*time.Hour)),
		northStarRunEntry("run-g", deploymodels.RunStatusRunning, deployedAt.Add(6*time.Hour)),
	}

	latestRuns := monitor.LatestRunPerID(entries, deployedAt)

	gotIDs := northStarRunIDs(latestRuns)
	sort.Strings(gotIDs)
	expectedIDs := []string{"run-a", "run-c", "run-d", "run-e", "run-f", "run-g"}
	if fmt.Sprint(gotIDs) != fmt.Sprint(expectedIDs) {
		t.Fatalf("expected run ids %v, got %v", expectedIDs, gotIDs)
	}
	for _, run := range latestRuns {
		if run.RunID == "run-a" && run.Status != deploymodels.RunStatusFailed {
			t.Errorf("expected the last line of run-a (failed), got %q", run.Status)
		}
	}
}

// T13 (R11): finished runs are only succeeded and failed, ordered by start time and then by run id.
func TestRunIndexHelpersOrderFinishedRunsByStartThenID(t *testing.T) {
	baseTime := testutil.FixedTime.Add(-5 * 24 * time.Hour)
	runs := []deploymodels.RunIndexEntry{
		northStarRunEntry("run-3", deploymodels.RunStatusSucceeded, baseTime.Add(2*time.Hour)),
		northStarRunEntry("run-2", deploymodels.RunStatusFailed, baseTime.Add(time.Hour)),
		northStarRunEntry("run-1b", deploymodels.RunStatusSucceeded, baseTime),
		northStarRunEntry("run-1a", deploymodels.RunStatusFailed, baseTime),
		northStarRunEntry("run-skip", deploymodels.RunStatusSkipped, baseTime),
		northStarRunEntry("run-live", deploymodels.RunStatusRunning, baseTime),
		northStarRunEntry("run-wait", deploymodels.RunStatusWaitingApproval, baseTime),
		northStarRunEntry("run-no", deploymodels.RunStatusRefused, baseTime),
	}

	finishedRuns := monitor.FinishedRunsInOrder(runs)

	expectedIDs := []string{"run-1a", "run-1b", "run-2", "run-3"}
	if fmt.Sprint(northStarRunIDs(finishedRuns)) != fmt.Sprint(expectedIDs) {
		t.Errorf("expected order %v, got %v", expectedIDs, northStarRunIDs(finishedRuns))
	}
}

// T13 (E34): a very long index is handled in one pass and keeps one entry per run id.
func TestRunIndexHelpersHandleAHundredThousandLines(t *testing.T) {
	deployedAt := testutil.FixedTime.Add(-30 * 24 * time.Hour)
	entries := []deploymodels.RunIndexEntry{}
	for lineNumber := 0; lineNumber < 100000; lineNumber++ {
		runNumber := lineNumber / 2 // every run has a "running" line and then a final line
		status := deploymodels.RunStatusRunning
		if lineNumber%2 == 1 {
			status = deploymodels.RunStatusSucceeded
		}
		startedAt := deployedAt.Add(time.Duration(runNumber+1) * time.Second)
		entries = append(entries, northStarRunEntry(fmt.Sprintf("run-%06d", runNumber), status, startedAt))
	}

	latestRuns := monitor.LatestRunPerID(entries, deployedAt)
	finishedRuns := monitor.FinishedRunsInOrder(latestRuns)

	if len(latestRuns) != 50000 || len(finishedRuns) != 50000 {
		t.Fatalf("expected 50000 runs, got %d latest and %d finished", len(latestRuns), len(finishedRuns))
	}
	if finishedRuns[len(finishedRuns)-1].RunID != "run-049999" {
		t.Errorf("expected the last finished run to be run-049999, got %q", finishedRuns[len(finishedRuns)-1].RunID)
	}
}
