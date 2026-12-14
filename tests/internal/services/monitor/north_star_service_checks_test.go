package monitor_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/testutil"
)

// northStarHoursAgoRun builds a run that started the given number of hours before the fixed time.
func northStarHoursAgoRun(runID string, status string, hoursAgo int) deploymodels.RunIndexEntry {
	return northStarRunEntry(runID, status, testutil.FixedTime.Add(-time.Duration(hoursAgo)*time.Hour))
}

// T08 (R08, E11, E12): the verified check follows the verdict of the latest report; unknown words fail closed.
func TestVerifiedCheckByVerdict(t *testing.T) {
	testCases := []struct {
		name           string
		verdict        string
		removeReports  bool
		expectedStatus string
		expectedReason string
	}{
		{name: "pass", verdict: verifymodels.VerdictPass, expectedStatus: monitormodels.NorthStarCheckPass, expectedReason: "verdict pass"},
		{name: "pass with warnings", verdict: verifymodels.VerdictPassWithWarnings, expectedStatus: monitormodels.NorthStarCheckPass, expectedReason: "verdict pass_with_warnings"},
		{name: "fail", verdict: verifymodels.VerdictFail, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "verdict fail"},
		{name: "blocked", verdict: verifymodels.VerdictBlocked, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "verdict blocked"},
		{name: "error", verdict: verifymodels.VerdictError, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "verdict error"},
		{name: "unrecognised word", verdict: "excellent", expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "verdict excellent"},
		{name: "no report", removeReports: true, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "no verify report"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newNorthStarKeptFixture(t, "/work/verdict")
			if testCase.removeReports {
				fixture.setReport(t, verifymodels.VerdictPass, northStarSpecHash)
				listed, _ := fixture.store.ListFiles("reports")
				for _, reportPath := range listed {
					fixture.removeFile(t, reportPath)
				}
			} else {
				fixture.setReport(t, testCase.verdict, northStarSpecHash)
			}

			workflow := northStarMeasureOne(t, fixture)

			check := northStarFindCheck(t, workflow, monitormodels.NorthStarCheckVerified)
			if check.Status != testCase.expectedStatus {
				t.Errorf("expected %s, got %+v", testCase.expectedStatus, check)
			}
			if !strings.Contains(check.Reason, testCase.expectedReason) {
				t.Errorf("expected the reason to contain %q, got %q", testCase.expectedReason, check.Reason)
			}
			if testCase.expectedStatus == monitormodels.NorthStarCheckFail && workflow.Status != monitormodels.NorthStarStatusNotKept {
				t.Errorf("expected not_kept, got %q", workflow.Status)
			}
		})
	}
}

// T09 (R13, E13): a corrupt or newer-schema report makes verified unknown, never a pass.
func TestVerifiedCheckWithCorruptReportIsUnknown(t *testing.T) {
	testCases := []struct {
		name       string
		reportText string
	}{
		{name: "corrupt json", reportText: "{not json"},
		{name: "newer schema version", reportText: `{"schema_version":99,"verdict":"pass","spec_hash":"abc"}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newNorthStarKeptFixture(t, "/work/bad-report")
			fixture.writeRaw(t, "reports/verify-2026-12-01T10-00.json", testCase.reportText)

			workflow := northStarMeasureOne(t, fixture)

			check := northStarFindCheck(t, workflow, monitormodels.NorthStarCheckVerified)
			if check.Status != monitormodels.NorthStarCheckUnknown {
				t.Fatalf("expected unknown, got %+v", check)
			}
			if !strings.HasPrefix(check.Reason, "could not read the verify report:") {
				t.Errorf("expected the cause in the reason, got %q", check.Reason)
			}
			if workflow.Status != monitormodels.NorthStarStatusNotKept {
				t.Errorf("expected not_kept, got %q", workflow.Status)
			}
		})
	}
}

// T10 (R09, E14): the report hash must equal the deployed hash; the reason shows both 12-character prefixes.
func TestDeployedSpecMatchesComparesReportAndDeploymentHashes(t *testing.T) {
	otherHash := "aaaaaaaaaaaabbbbbbbbbbbbccccccccccccddddddddddddeeeeeeeeeeeeffff"
	testCases := []struct {
		name           string
		deploymentHash string
		expectedStatus string
		expectedReason string
	}{
		{name: "same hash", deploymentHash: northStarSpecHash, expectedStatus: monitormodels.NorthStarCheckPass, expectedReason: "spec hash " + northStarSpecHash[:12]},
		{name: "different hash", deploymentHash: otherHash, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "report spec " + northStarSpecHash[:12] + " differs from deployed spec " + otherHash[:12]},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newNorthStarKeptFixture(t, "/work/hash")
			fixture.setDeployment(t, deploymodels.DeploymentStatusLive, testCase.deploymentHash, fixture.deployedAt)

			workflow := northStarMeasureOne(t, fixture)

			check := northStarFindCheck(t, workflow, monitormodels.NorthStarCheckDeployedSpecMatches)
			if check.Status != testCase.expectedStatus || check.Reason != testCase.expectedReason {
				t.Errorf("expected %s %q, got %+v", testCase.expectedStatus, testCase.expectedReason, check)
			}
		})
	}
}

// T11 (R10, E15, E16, E25): only the status live passes; canary, undeployed and any other word fail with the status named.
func TestDeploymentLiveOnlyForLiveStatus(t *testing.T) {
	testCases := []struct {
		name           string
		status         string
		expectedStatus string
		expectedReason string
	}{
		{name: "live", status: deploymodels.DeploymentStatusLive, expectedStatus: monitormodels.NorthStarCheckPass, expectedReason: "status live"},
		{name: "canary", status: deploymodels.DeploymentStatusCanary, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "status canary, not live"},
		{name: "undeployed", status: deploymodels.DeploymentStatusUndeployed, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "status undeployed, not live"},
		{name: "unknown word", status: "paused", expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "status paused, not live"},
		{name: "empty status", status: "", expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "not live"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newNorthStarKeptFixture(t, "/work/live")
			fixture.setDeployment(t, testCase.status, northStarSpecHash, testutil.FixedTime.Add(-30*24*time.Hour))

			workflow := northStarMeasureOne(t, fixture)

			check := northStarFindCheck(t, workflow, monitormodels.NorthStarCheckDeploymentLive)
			if check.Status != testCase.expectedStatus || !strings.Contains(check.Reason, testCase.expectedReason) {
				t.Errorf("expected %s containing %q, got %+v", testCase.expectedStatus, testCase.expectedReason, check)
			}
			if testCase.expectedStatus == monitormodels.NorthStarCheckFail && workflow.Status != monitormodels.NorthStarStatusNotKept {
				t.Errorf("expected not_kept, got %q", workflow.Status)
			}
		})
	}
}

// northStarManyRuns builds count runs, one per hour, newest last; every run in failedPositions (0-based) failed.
func northStarManyRuns(count int, failedPositions map[int]bool) []deploymodels.RunIndexEntry {
	runs := []deploymodels.RunIndexEntry{}
	for position := 0; position < count; position++ {
		status := deploymodels.RunStatusSucceeded
		if failedPositions[position] {
			status = deploymodels.RunStatusFailed
		}
		runs = append(runs, northStarHoursAgoRun(fmt.Sprintf("run-%04d", position+1), status, count-position))
	}
	return runs
}

// T12 (R11, E17-E22, E27, E28, E29): still_running needs a finished run, a latest success, a recent success and a healthy rate.
func TestStillRunningRequiresRecentSuccessLatestSuccessAndHealthyRate(t *testing.T) {
	testCases := []struct {
		name           string
		runs           []deploymodels.RunIndexEntry
		rawIndex       string
		removeIndex    bool
		expectedStatus string
		expectedReason string // exact when it does not start with "contains:"
	}{
		{name: "no index file", removeIndex: true, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "no finished run since deploy"},
		{name: "corrupt line", rawIndex: "this is not json\n", expectedStatus: monitormodels.NorthStarCheckUnknown, expectedReason: "contains:could not read the run index:"},
		{name: "30 runs with 18 of the last 20 succeeded", runs: northStarManyRuns(30, map[int]bool{14: true, 20: true}), expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "contains:success rate"},
		{name: "exactly 0.95 in 20 runs", runs: northStarManyRuns(20, map[int]bool{4: true}), expectedStatus: monitormodels.NorthStarCheckPass, expectedReason: "contains:latest run run-0020 succeeded"},
		{name: "4 of 5 succeeded", runs: northStarManyRuns(5, map[int]bool{1: true}), expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "contains:is below the minimum"},
		{name: "2 finished runs both succeeded", runs: []deploymodels.RunIndexEntry{
			northStarHoursAgoRun("run-0001", deploymodels.RunStatusSucceeded, 96),
			northStarHoursAgoRun("run-0002", deploymodels.RunStatusSucceeded, 72),
		}, expectedStatus: monitormodels.NorthStarCheckPass, expectedReason: "contains:latest run run-0002 succeeded"},
		{name: "latest failed after older successes", runs: []deploymodels.RunIndexEntry{
			northStarHoursAgoRun("run-0001", deploymodels.RunStatusSucceeded, 96),
			northStarHoursAgoRun("run-0002", deploymodels.RunStatusSucceeded, 72),
			northStarHoursAgoRun("run-0003", deploymodels.RunStatusFailed, 48),
		}, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "the latest finished run run-0003 failed"},
		{name: "only success is 15 days old", runs: []deploymodels.RunIndexEntry{
			northStarHoursAgoRun("run-0001", deploymodels.RunStatusSucceeded, 15*24),
		}, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "no succeeded run in the last 14 days"},
		{name: "only run started before the deployment", runs: []deploymodels.RunIndexEntry{
			northStarHoursAgoRun("run-0001", deploymodels.RunStatusSucceeded, 25*24),
		}, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "no finished run since deploy"},
		{name: "only refused skipped running and waiting runs", runs: []deploymodels.RunIndexEntry{
			northStarHoursAgoRun("run-0001", deploymodels.RunStatusRefused, 10),
			northStarHoursAgoRun("run-0002", deploymodels.RunStatusSkipped, 9),
			northStarHoursAgoRun("run-0003", deploymodels.RunStatusRunning, 8),
			northStarHoursAgoRun("run-0004", deploymodels.RunStatusWaitingApproval, 7),
		}, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "no finished run since deploy"},
		{name: "a running line is replaced by the finished line of the same run", runs: []deploymodels.RunIndexEntry{
			northStarHoursAgoRun("run-0001", deploymodels.RunStatusRunning, 10),
			northStarHoursAgoRun("run-0001", deploymodels.RunStatusSucceeded, 10),
		}, expectedStatus: monitormodels.NorthStarCheckPass, expectedReason: "contains:latest run run-0001 succeeded"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newNorthStarKeptFixture(t, "/work/runs")
			fixture.setRuns(t, testCase.runs)
			if testCase.removeIndex {
				fixture.removeFile(t, "deploy/runs.jsonl")
			}
			if testCase.rawIndex != "" {
				fixture.writeRaw(t, "deploy/runs.jsonl", testCase.rawIndex)
			}

			workflow := northStarMeasureOne(t, fixture)

			check := northStarFindCheck(t, workflow, monitormodels.NorthStarCheckStillRunning)
			if check.Status != testCase.expectedStatus {
				t.Errorf("expected %s, got %+v", testCase.expectedStatus, check)
			}
			if strings.HasPrefix(testCase.expectedReason, "contains:") {
				if !strings.Contains(check.Reason, strings.TrimPrefix(testCase.expectedReason, "contains:")) {
					t.Errorf("expected the reason to contain %q, got %q", testCase.expectedReason, check.Reason)
				}
			} else if check.Reason != testCase.expectedReason {
				t.Errorf("expected the reason %q, got %q", testCase.expectedReason, check.Reason)
			}
			if testCase.expectedStatus != monitormodels.NorthStarCheckPass && workflow.Status != monitormodels.NorthStarStatusNotKept {
				t.Errorf("expected not_kept, got %q", workflow.Status)
			}
		})
	}
}

// T14 (R12, E23-E27, E36): the latest user gate decides; the latest label session must hold a label; thumbs-down alone does not fail.
func TestOutputsAcceptedUsesLatestUserGateAndLatestLabelSession(t *testing.T) {
	up := verifymodels.AcceptanceVerdictPass
	down := verifymodels.AcceptanceVerdictFail
	otherGate := sharedmodels.GateRecord{Gate: sharedmodels.GateBuildCompiled, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser, DecidedAt: testutil.FixedTime.Add(-31 * 24 * time.Hour)}
	testCases := []struct {
		name           string
		gates          []sharedmodels.GateRecord
		labels         []verifymodels.AcceptanceLabel
		expectedStatus string
		expectedReason string // substring
	}{
		{name: "rejected then approved", gates: []sharedmodels.GateRecord{northStarGate(sharedmodels.GateDecisionRejected, sharedmodels.GateDeciderUser, 1), northStarGate(sharedmodels.GateDecisionApproved, sharedmodels.GateDeciderUser, 2)},
			labels: []verifymodels.AcceptanceLabel{northStarLabel(1, up)}, expectedStatus: monitormodels.NorthStarCheckPass, expectedReason: "gate simulation_accepted approved by user"},
		{name: "approved then rejected", gates: []sharedmodels.GateRecord{northStarGate(sharedmodels.GateDecisionApproved, sharedmodels.GateDeciderUser, 1), northStarGate(sharedmodels.GateDecisionRejected, sharedmodels.GateDeciderUser, 2)},
			labels: []verifymodels.AcceptanceLabel{northStarLabel(1, up)}, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "gate simulation_accepted was rejected"},
		{name: "approved by verifier", gates: []sharedmodels.GateRecord{northStarGate(sharedmodels.GateDecisionApproved, sharedmodels.GateDeciderVerifier, 1)},
			labels: []verifymodels.AcceptanceLabel{northStarLabel(1, up)}, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "gate simulation_accepted was decided by verifier, not by the user"},
		{name: "no gate record", gates: []sharedmodels.GateRecord{},
			labels: []verifymodels.AcceptanceLabel{northStarLabel(1, up)}, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "no simulation_accepted gate decision"},
		{name: "only another gate", gates: []sharedmodels.GateRecord{otherGate},
			labels: []verifymodels.AcceptanceLabel{northStarLabel(1, up)}, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "no simulation_accepted gate decision"},
		{name: "approved but no labels file", gates: []sharedmodels.GateRecord{northStarGate(sharedmodels.GateDecisionApproved, sharedmodels.GateDeciderUser, 1)},
			labels: []verifymodels.AcceptanceLabel{}, expectedStatus: monitormodels.NorthStarCheckFail, expectedReason: "no acceptance labels"},
		{name: "one thumbs-down of five", gates: []sharedmodels.GateRecord{northStarGate(sharedmodels.GateDecisionApproved, sharedmodels.GateDeciderUser, 1)},
			labels:         []verifymodels.AcceptanceLabel{northStarLabel(1, up), northStarLabel(1, up), northStarLabel(1, up), northStarLabel(1, up), northStarLabel(1, down)},
			expectedStatus: monitormodels.NorthStarCheckPass, expectedReason: "4 of 5 labels thumbs up"},
		{name: "all thumbs-down still passes", gates: []sharedmodels.GateRecord{northStarGate(sharedmodels.GateDecisionApproved, sharedmodels.GateDeciderUser, 1)},
			labels:         []verifymodels.AcceptanceLabel{northStarLabel(1, down), northStarLabel(1, down), northStarLabel(1, down)},
			expectedStatus: monitormodels.NorthStarCheckPass, expectedReason: "0 of 3 labels thumbs up"},
		{name: "two sessions use the latest", gates: []sharedmodels.GateRecord{northStarGate(sharedmodels.GateDecisionApproved, sharedmodels.GateDeciderUser, 1)},
			labels:         []verifymodels.AcceptanceLabel{northStarLabel(1, up), northStarLabel(1, up), northStarLabel(1, up), northStarLabel(2, up), northStarLabel(2, down)},
			expectedStatus: monitormodels.NorthStarCheckPass, expectedReason: "1 of 2 labels thumbs up (session 2)"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newNorthStarKeptFixture(t, "/work/accepted")
			fixture.setState(t, "accepted", testCase.gates)
			fixture.setLabels(t, testCase.labels)

			workflow := northStarMeasureOne(t, fixture)

			check := northStarFindCheck(t, workflow, monitormodels.NorthStarCheckOutputsAccepted)
			if check.Status != testCase.expectedStatus {
				t.Errorf("expected %s, got %+v", testCase.expectedStatus, check)
			}
			if !strings.Contains(check.Reason, testCase.expectedReason) {
				t.Errorf("expected the reason to contain %q, got %q", testCase.expectedReason, check.Reason)
			}
		})
	}
}

// T15 (R13, E28, E30): a bad labels line or a corrupt state file makes outputs_accepted unknown; the other checks still run.
func TestOutputsAcceptedWithCorruptLabelsOrStateIsUnknown(t *testing.T) {
	testCases := []struct {
		name           string
		breakFixture   func(t *testing.T, fixture *northStarFixture)
		expectedReason string
		expectedName   string
	}{
		{name: "bad labels line", breakFixture: func(t *testing.T, fixture *northStarFixture) {
			t.Helper()

			fixture.writeRaw(t, verifymodels.AcceptanceLabelsFile, "not json at all\n")
		}, expectedReason: "could not read the acceptance labels:", expectedName: "corrupt"},
		{name: "one good and one bad labels line", breakFixture: func(t *testing.T, fixture *northStarFixture) {
			t.Helper()

			fixture.writeRaw(t, verifymodels.AcceptanceLabelsFile, `{"schema_version":1,"session":1,"verdict":"pass","accepted":true}`+"\nbad line\n")
		}, expectedReason: "could not read the acceptance labels:", expectedName: "corrupt"},
		{name: "corrupt state.json", breakFixture: func(t *testing.T, fixture *northStarFixture) {
			t.Helper()

			fixture.writeRaw(t, "state.json", "{broken")
		}, expectedReason: "could not read the project state:", expectedName: "corrupt"},
		{name: "newer state schema", breakFixture: func(t *testing.T, fixture *northStarFixture) {
			t.Helper()

			fixture.writeRaw(t, "state.json", `{"schema_version":99,"name":"future"}`)
		}, expectedReason: "could not read the project state:", expectedName: "corrupt"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newNorthStarKeptFixture(t, "/work/corrupt")
			testCase.breakFixture(t, fixture)

			workflow := northStarMeasureOne(t, fixture)

			check := northStarFindCheck(t, workflow, monitormodels.NorthStarCheckOutputsAccepted)
			if check.Status != monitormodels.NorthStarCheckUnknown {
				t.Fatalf("expected unknown, got %+v", check)
			}
			if !strings.Contains(check.Reason, testCase.expectedReason) {
				t.Errorf("expected the reason to contain %q, got %q", testCase.expectedReason, check.Reason)
			}
			if workflow.Status != monitormodels.NorthStarStatusNotKept {
				t.Errorf("expected not_kept, got %q", workflow.Status)
			}
			if workflow.Name != testCase.expectedName {
				t.Errorf("expected the name %q (the folder name), got %q", testCase.expectedName, workflow.Name)
			}
			for _, otherName := range []string{monitormodels.NorthStarCheckVerified, monitormodels.NorthStarCheckDeploymentLive, monitormodels.NorthStarCheckStillRunning} {
				if other := northStarFindCheck(t, workflow, otherName); other.Status != monitormodels.NorthStarCheckPass {
					t.Errorf("expected %s to still run and pass, got %+v", otherName, other)
				}
			}
		})
	}
}
