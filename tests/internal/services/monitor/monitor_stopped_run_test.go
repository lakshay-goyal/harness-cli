package monitor_test

import (
	"context"
	"reflect"
	"testing"

	"harness_cli/internal/models/deploymodels"
)

// m4: the monitor report says how many runs were refused since the deploy and why the last one was. A refused run is
// no failed run: it trips no check and writes no alert.
func TestCheckMonitorsNotesTheRunsThatWereRefused(t *testing.T) {
	harness := newMonitorTestHarness(t)
	harness.saveDeployment(t, deploymodels.DeploymentStatusLive, monitorTestStartTime(0))
	harness.addSucceededRuns(1, 5)
	for _, index := range []int{6, 7} {
		run := monitorTestRun(monitorTestRunID(index), deploymodels.RunStatusRefused, monitorTestStartTime(index), 0, "")
		run.ErrorCode = "framework_mismatch"
		run.Reason = "the signed contract is for n8n"
		harness.addRun(run)
	}

	report, err := harness.service(t).CheckMonitors(context.Background())

	if err != nil {
		t.Fatalf("CheckMonitors failed: %v", err)
	}
	expectedNotes := []string{"runs refused before they started: 2; the last one is " + monitorTestRunID(7) + ": the signed contract is for n8n"}
	if !reflect.DeepEqual(report.Notes, expectedNotes) || report.AlertsWritten != 0 {
		t.Errorf("notes = %q, alerts = %d; want %q and none", report.Notes, report.AlertsWritten, expectedNotes)
	}
}
