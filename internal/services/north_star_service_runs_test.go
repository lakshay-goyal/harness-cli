package services

import (
	"fmt"
	"sort"
	"testing"
	"time"

	"harness_cli/internal/models"
	"harness_cli/internal/testutil"
)

// northStarRunEntry builds one run index line.
func northStarRunEntry(runID string, status string, startedAt time.Time) models.RunIndexEntry {
	return models.RunIndexEntry{
		SchemaVersion: models.CurrentRunIndexSchemaVersion,
		RunID:         runID,
		Status:        status,
		Trigger:       models.RunTriggerSchedule,
		StartedAt:     startedAt,
		RecordedAt:    startedAt,
	}
}

// northStarRunIDs lists the run ids in the given order.
func northStarRunIDs(runs []models.RunIndexEntry) []string {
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
	entries := []models.RunIndexEntry{
		northStarRunEntry("run-a", models.RunStatusRunning, deployedAt.Add(time.Hour)),
		northStarRunEntry("run-b", models.RunStatusSucceeded, beforeDeploy),
		northStarRunEntry("run-a", models.RunStatusFailed, deployedAt.Add(time.Hour)),
		northStarRunEntry("run-c", models.RunStatusSucceeded, deployedAt.Add(2*time.Hour)),
		northStarRunEntry("run-d", models.RunStatusRefused, deployedAt.Add(3*time.Hour)),
		northStarRunEntry("run-e", models.RunStatusWaitingApproval, deployedAt.Add(4*time.Hour)),
		northStarRunEntry("run-f", models.RunStatusSkipped, deployedAt.Add(5*time.Hour)),
		northStarRunEntry("run-g", models.RunStatusRunning, deployedAt.Add(6*time.Hour)),
	}

	latestRuns := latestRunPerID(entries, deployedAt)

	gotIDs := northStarRunIDs(latestRuns)
	sort.Strings(gotIDs)
	expectedIDs := []string{"run-a", "run-c", "run-d", "run-e", "run-f", "run-g"}
	if fmt.Sprint(gotIDs) != fmt.Sprint(expectedIDs) {
		t.Fatalf("expected run ids %v, got %v", expectedIDs, gotIDs)
	}
	for _, run := range latestRuns {
		if run.RunID == "run-a" && run.Status != models.RunStatusFailed {
			t.Errorf("expected the last line of run-a (failed), got %q", run.Status)
		}
	}
}

// T13 (R11): finished runs are only succeeded and failed, ordered by start time and then by run id.
func TestRunIndexHelpersOrderFinishedRunsByStartThenID(t *testing.T) {
	baseTime := testutil.FixedTime.Add(-5 * 24 * time.Hour)
	runs := []models.RunIndexEntry{
		northStarRunEntry("run-3", models.RunStatusSucceeded, baseTime.Add(2*time.Hour)),
		northStarRunEntry("run-2", models.RunStatusFailed, baseTime.Add(time.Hour)),
		northStarRunEntry("run-1b", models.RunStatusSucceeded, baseTime),
		northStarRunEntry("run-1a", models.RunStatusFailed, baseTime),
		northStarRunEntry("run-skip", models.RunStatusSkipped, baseTime),
		northStarRunEntry("run-live", models.RunStatusRunning, baseTime),
		northStarRunEntry("run-wait", models.RunStatusWaitingApproval, baseTime),
		northStarRunEntry("run-no", models.RunStatusRefused, baseTime),
	}

	finishedRuns := finishedRunsInOrder(runs)

	expectedIDs := []string{"run-1a", "run-1b", "run-2", "run-3"}
	if fmt.Sprint(northStarRunIDs(finishedRuns)) != fmt.Sprint(expectedIDs) {
		t.Errorf("expected order %v, got %v", expectedIDs, northStarRunIDs(finishedRuns))
	}
}

// T13 (E34): a very long index is handled in one pass and keeps one entry per run id.
func TestRunIndexHelpersHandleAHundredThousandLines(t *testing.T) {
	deployedAt := testutil.FixedTime.Add(-30 * 24 * time.Hour)
	entries := []models.RunIndexEntry{}
	for lineNumber := 0; lineNumber < 100000; lineNumber++ {
		runNumber := lineNumber / 2 // every run has a "running" line and then a final line
		status := models.RunStatusRunning
		if lineNumber%2 == 1 {
			status = models.RunStatusSucceeded
		}
		startedAt := deployedAt.Add(time.Duration(runNumber+1) * time.Second)
		entries = append(entries, northStarRunEntry(fmt.Sprintf("run-%06d", runNumber), status, startedAt))
	}

	latestRuns := latestRunPerID(entries, deployedAt)
	finishedRuns := finishedRunsInOrder(latestRuns)

	if len(latestRuns) != 50000 || len(finishedRuns) != 50000 {
		t.Fatalf("expected 50000 runs, got %d latest and %d finished", len(latestRuns), len(finishedRuns))
	}
	if finishedRuns[len(finishedRuns)-1].RunID != "run-049999" {
		t.Errorf("expected the last finished run to be run-049999, got %q", finishedRuns[len(finishedRuns)-1].RunID)
	}
}
