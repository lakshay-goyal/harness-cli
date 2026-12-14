package deploy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	deploy "harness_cli/internal/services/deploy"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/testutil"
)

// deployMondayRunID is the run id of a run started at deployTestMonday with the bytes 0a 1b 2c.
const deployMondayRunID = "run-20261130T090310-0a1b2c"

// deployOtherRunID is the run id of a run that holds the lock in the lock tests.
const deployOtherRunID = "run-20261130T085310-aaaaaa"

// deployDueFixture is a fixture with a canary deployment that fires daily at 09:00 UTC and a Monday clock 3 minutes
// after the fire, so a scheduled tick is due.
func deployDueFixture(t *testing.T) *deployServiceFixture {
	t.Helper()

	fixture := newDeployServiceFixture(t)
	fixture.writeDeployment(t, fixture.canaryDeployment(t))
	fixture.clock.now = deployTestMonday
	return fixture
}

// deployRequireLockReleased fails the test unless the run took the lock and gave it back.
func deployRequireLockReleased(t *testing.T, fixture *deployServiceFixture) {
	t.Helper()

	if fixture.runLock.releaseCalls == 0 || fixture.runLock.holder != nil {
		t.Errorf("expected the run lock released, got %d releases and holder %q", fixture.runLock.releaseCalls, fixture.runLock.holder)
	}
}

// deployLastIndexEntry returns the last index line, failing the test when the index is empty.
func deployLastIndexEntry(t *testing.T, fixture *deployServiceFixture) deploymodels.RunIndexEntry {
	t.Helper()

	entries := fixture.indexEntries(t)
	if len(entries) == 0 {
		t.Fatalf("expected index entries, got none")
	}
	return entries[len(entries)-1]
}

// T27 (R17, R18, D16; E17): a scheduled tick that is not due prints nothing to the store: no file is written, the
// lock is never tried and node never runs; the outcome has no run id ("not a fire time").
func TestStartRunScheduledSkipsWhenNotDueWithoutTouchingFiles(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	fixture.writeDeployment(t, fixture.canaryDeployment(t))
	fixture.clock.now = time.Date(2026, 11, 30, 9, 7, 0, 0, time.UTC)
	deployService := fixture.build()
	fixture.forgeStore.writeCalls = 0

	outcome, err := deployService.StartRun(context.Background(), true)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if outcome.RunID != "" || outcome.Status != "" {
		t.Errorf("expected an empty outcome (not a fire time), got %+v", outcome)
	}
	if fixture.forgeStore.writeCalls != 0 {
		t.Errorf("expected no file written, got %d writes", fixture.forgeStore.writeCalls)
	}
	if fixture.runLock.tryAcquireCalls != 0 || len(fixture.nodeRunner.requests) != 0 {
		t.Errorf("expected no lock try and no node run, got %d and %d", fixture.runLock.tryAcquireCalls, len(fixture.nodeRunner.requests))
	}
}

// T28 (R18, R21, R22, R24): a due scheduled run holds the lock (content names the run), runs
// `node src/main.ts --run-once --run-id <id>` in the project folder with FORGE_DIR and the run timeout, writes a
// running and a final index entry, the output with its header, saves last_fire_at, counts the canary run and releases
// the lock.
func TestStartRunRunsNodeAndRecordsTheOutcome(t *testing.T) {
	fixture := deployDueFixture(t)
	fixture.nodeRunner.steps = []deployNodeStep{{exitCode: 0, stdout: "posting\n" + deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")}}
	deployService := fixture.build()

	outcome, err := deployService.StartRun(context.Background(), true)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if outcome.RunID != deployMondayRunID || outcome.Status != deploymodels.RunStatusSucceeded || outcome.Trigger != deploymodels.RunTriggerSchedule || !outcome.Canary {
		t.Errorf("unexpected outcome %+v", outcome)
	}
	deployRequireNodeRequest(t, fixture, deployMondayRunID)
	deployRequireRunningThenFinal(t, fixture.indexEntries(t), deployMondayRunID, deploymodels.RunStatusSucceeded)
	output := fixture.runOutput(t, deployMondayRunID)
	if !strings.HasPrefix(output, "=== schedule attempt at 2026-11-30T09:03:10Z (exit 0) ===\n") || !strings.Contains(output, "posting") {
		t.Errorf("expected the header and the node output, got %q", output)
	}
	deployRequireLockReleased(t, fixture)
	var lockContent struct {
		RunID     string `json:"run_id"`
		StartedAt string `json:"started_at"`
	}
	if len(fixture.runLock.acquiredContents) != 1 || json.Unmarshal(fixture.runLock.acquiredContents[0], &lockContent) != nil || lockContent.RunID != deployMondayRunID {
		t.Errorf("expected the lock to name the run, got %q", fixture.runLock.acquiredContents)
	}
	saved := fixture.savedDeployment(t)
	if saved.LastFireAt == nil || !saved.LastFireAt.Equal(time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)) || saved.GoodCanaryRuns != 1 {
		t.Errorf("expected last_fire_at 09:00 and one good canary run, got %v and %d", saved.LastFireAt, saved.GoodCanaryRuns)
	}
}

// deployRequireNodeRequest checks the one node run of a run.
func deployRequireNodeRequest(t *testing.T, fixture *deployServiceFixture, runID string) {
	t.Helper()

	if len(fixture.nodeRunner.requests) != 1 {
		t.Fatalf("expected one node run, got %d", len(fixture.nodeRunner.requests))
	}
	request := fixture.nodeRunner.requests[0]
	expectedArguments := []string{"src/main.ts", "--run-once", "--run-id", runID}
	if !reflect.DeepEqual(request.Arguments, expectedArguments) {
		t.Errorf("expected arguments %q, got %q", expectedArguments, request.Arguments)
	}
	if request.Directory != deployTestProjectDirectory || request.Timeout != 30*time.Minute {
		t.Errorf("expected the project folder and 30m, got %q and %v", request.Directory, request.Timeout)
	}
	if !deployContains(request.Environment, "FORGE_DIR="+deployTestForgeDirectory) || !deployContains(request.Environment, "HOME=/Users/ana") {
		t.Errorf("expected the base environment plus the absolute FORGE_DIR, got %q", request.Environment)
	}
}

// deployRequireRunningThenFinal checks a run's two index lines: running first, then the final status.
func deployRequireRunningThenFinal(t *testing.T, entries []deploymodels.RunIndexEntry, runID string, finalStatus string) {
	t.Helper()

	if len(entries) != 2 {
		t.Fatalf("expected two index entries, got %+v", entries)
	}
	if entries[0].RunID != runID || entries[0].Status != deploymodels.RunStatusRunning || !entries[0].Canary || entries[0].SchemaVersion != 1 {
		t.Errorf("unexpected first entry %+v", entries[0])
	}
	if entries[1].RunID != runID || entries[1].Status != finalStatus || entries[1].FinishedAt == nil || entries[1].ExitCode == nil {
		t.Errorf("unexpected final entry %+v", entries[1])
	}
}

// T29 (R22; E23, E24, E25): without a matching summary the status comes from the exit code (0 succeeded, 3
// waiting_approval, else failed runtime_exit_<code>, timeout when the run timed out); a matching summary on the last
// non-blank line wins. A failed workflow run is still exit 0 for Forge (Q03).
func TestStartRunMapsExitCodesWhenSummaryIsMissing(t *testing.T) {
	testCases := []struct {
		name               string
		step               deployNodeStep
		expectedStatus     string
		expectedErrorCode  string
		expectedFailedNode string
	}{
		{name: "timeout (E23)", step: deployNodeStep{err: context.DeadlineExceeded}, expectedStatus: deploymodels.RunStatusFailed, expectedErrorCode: "timeout"},
		{name: "no JSON line, exit 1 (E24)", step: deployNodeStep{exitCode: 1, stdout: "TypeError: boom\n"}, expectedStatus: deploymodels.RunStatusFailed, expectedErrorCode: "runtime_exit_1"},
		{name: "summary of another run (E25)", step: deployNodeStep{exitCode: 0, stdout: `{"run_id":"run-20261128T090000-ffffff","status":"failed","nodes_run":1,"nodes_skipped":0}` + "\n"},
			expectedStatus: deploymodels.RunStatusSucceeded},
		{name: "exit 2", step: deployNodeStep{exitCode: 2}, expectedStatus: deploymodels.RunStatusFailed, expectedErrorCode: "runtime_exit_2"},
		{name: "exit 3", step: deployNodeStep{exitCode: 3}, expectedStatus: deploymodels.RunStatusWaitingApproval},
		{name: "matching summary on the last non-blank line", step: deployNodeStep{exitCode: 1,
			stdout: "log line\n" + deploySummaryLine(deploymodels.RunStatusFailed, "publish", "connector_error") + "\n\n"},
			expectedStatus: deploymodels.RunStatusFailed, expectedErrorCode: "connector_error", expectedFailedNode: "publish"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			fixture.writeDeployment(t, fixture.canaryDeployment(t))
			fixture.nodeRunner.steps = []deployNodeStep{testCase.step}
			deployService := fixture.build()

			outcome, err := deployService.StartRun(context.Background(), false)

			if err != nil {
				t.Fatalf("expected no error (Q03), got %v", err)
			}
			if outcome.Status != testCase.expectedStatus || outcome.ErrorCode != testCase.expectedErrorCode || outcome.FailedNode != testCase.expectedFailedNode {
				t.Errorf("expected %s / %q / %q, got %+v", testCase.expectedStatus, testCase.expectedErrorCode, testCase.expectedFailedNode, outcome)
			}
			final := deployLastIndexEntry(t, fixture)
			if final.Status != testCase.expectedStatus || final.ErrorCode != testCase.expectedErrorCode || final.Trigger != deploymodels.RunTriggerManual {
				t.Errorf("expected the final index entry to match, got %+v", final)
			}
			deployRequireLockReleased(t, fixture)
		})
	}
}

// T30 (R22, D14; E29): node stdout and stderr are redacted with S13 before output.log is written.
func TestStartRunRedactsNodeOutputBeforeSaving(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	fixture.writeDeployment(t, fixture.canaryDeployment(t))
	fixture.nodeRunner.steps = []deployNodeStep{{
		exitCode: 0,
		stdout:   "calling with key " + deployTestSecretValue + "\n" + deploySummaryLine(deploymodels.RunStatusSucceeded, "", ""),
		stderr:   "warning: " + deployTestSecretValue + "\n",
	}}
	deployService := fixture.build()

	outcome, err := deployService.StartRun(context.Background(), false)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	output := fixture.runOutput(t, outcome.RunID)
	if strings.Contains(output, deployTestSecretValue) || strings.Count(output, sharedmodels.SecretRedactionMarker) < 2 {
		t.Errorf("expected both copies of the key redacted, got %q", output)
	}
	if !strings.HasPrefix(output, "=== manual attempt at 2026-11-28T09:00:00Z (exit 0) ===\n") {
		t.Errorf("expected the manual header, got %q", output)
	}
}

// T31 (R19, D20; E20, E21, E22, E45, E46; finder E25): a fresh holder makes a scheduled tick `skipped` and a manual run
// ErrRunInProgress (exit 4); an old, unreadable or time-less holder is replaced through ReplaceStale with a warning and
// the run goes on; a holder from the future counts as fresh; a refused takeover is `skipped` with the takeover reason.
// The other run's lock is never released.
func TestStartRunHonoursAndTakesOverTheRunLock(t *testing.T) {
	freshHolder := deployLockHolder(deployOtherRunID, deployTestMonday.Add(-10*time.Minute))
	staleHolder := deployLockHolder(deployOtherRunID, deployTestMonday.Add(-40*time.Minute))
	testCases := []struct {
		name            string
		holder          []byte
		takeoverBlocked bool
		scheduled       bool
		expectRun       bool
		expectedReason  string
	}{
		{name: "fresh holder, scheduled (E20)", holder: freshHolder, scheduled: true, expectedReason: "run " + deployOtherRunID + " is still running"},
		{name: "stale holder (E21)", holder: staleHolder, scheduled: true, expectRun: true},
		{name: "garbage holder (E22)", holder: []byte("garbage"), scheduled: true, expectRun: true},
		{name: "empty holder left by an older forge (review F05)", holder: []byte{}, scheduled: true, expectRun: true},
		{name: "holder without started_at (finder E25)", holder: []byte(`{"run_id":"` + deployOtherRunID + `"}`), scheduled: true, expectRun: true},
		{name: "holder from the future (finder E25)", holder: deployLockHolder(deployOtherRunID, deployTestMonday.Add(time.Hour)), scheduled: true,
			expectedReason: "run " + deployOtherRunID + " is still running"},
		{name: "takeover refused (E45, E46)", holder: staleHolder, takeoverBlocked: true, scheduled: true, expectedReason: "the stale run lock could not be taken over"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := deployDueFixture(t)
			fixture.runLock.holder = testCase.holder
			fixture.runLock.takeoverBlocked = testCase.takeoverBlocked
			deployService := fixture.build()

			outcome, err := deployService.StartRun(context.Background(), testCase.scheduled)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if testCase.expectRun {
				deployRequireTakenOver(t, fixture, testCase.holder, outcome)
				return
			}
			deployRequireSkipped(t, fixture, testCase.holder, outcome, testCase.expectedReason)
			if testCase.takeoverBlocked && !strings.Contains(fixture.logOutput.String(), "run.lock.takeover") {
				t.Errorf("expected a warning naming deploy/run.lock.takeover, got %s", fixture.logOutput.String())
			}
		})
	}

	t.Run("fresh holder, manual (E20)", func(t *testing.T) {
		fixture := deployDueFixture(t)
		fixture.runLock.holder = freshHolder
		deployService := fixture.build()

		_, err := deployService.StartRun(context.Background(), false)

		var inProgressError *deployerrors.ErrRunInProgress
		if !errors.As(err, &inProgressError) || inProgressError.RunID != deployOtherRunID {
			t.Fatalf("expected ErrRunInProgress for %s, got %v", deployOtherRunID, err)
		}
		deployRequireExitCode(t, err, sharederrors.ExitCodeConflict)
		if len(fixture.nodeRunner.requests) != 0 || fixture.runLock.releaseCalls != 0 || !bytes.Equal(fixture.runLock.holder, freshHolder) {
			t.Errorf("expected no node run and the other lock untouched")
		}
	})
}

// deployRequireTakenOver checks a run that replaced a stale lock: ReplaceStale got the holder bytes, a warning was
// logged, node ran once and the lock was released.
func deployRequireTakenOver(t *testing.T, fixture *deployServiceFixture, holder []byte, outcome deploymodels.RunOutcome) {
	t.Helper()

	if fixture.runLock.replaceStaleCalls != 1 || !bytes.Equal(fixture.runLock.expectedHolders[0], holder) {
		t.Errorf("expected ReplaceStale with the holder bytes read, got %d calls %q", fixture.runLock.replaceStaleCalls, fixture.runLock.expectedHolders)
	}
	if len(fixture.nodeRunner.requests) != 1 || outcome.Status != deploymodels.RunStatusSucceeded {
		t.Errorf("expected the run to go on, got %d node runs and %+v", len(fixture.nodeRunner.requests), outcome)
	}
	if !deployLogHasLevel(fixture.logOutput.String(), "WARN") {
		t.Errorf("expected a warning about the stale lock")
	}
	deployRequireLockReleased(t, fixture)
}

// deployRequireSkipped checks a scheduled tick that found the lock held: a skipped index entry with the reason, no
// node run, and the holder's lock untouched.
func deployRequireSkipped(t *testing.T, fixture *deployServiceFixture, holder []byte, outcome deploymodels.RunOutcome, reason string) {
	t.Helper()

	if outcome.Status != deploymodels.RunStatusSkipped || outcome.Reason != reason {
		t.Errorf("expected skipped with %q, got %+v", reason, outcome)
	}
	final := deployLastIndexEntry(t, fixture)
	if final.Status != deploymodels.RunStatusSkipped || final.Reason != reason {
		t.Errorf("expected a skipped index entry with %q, got %+v", reason, final)
	}
	if len(fixture.nodeRunner.requests) != 0 || fixture.runLock.releaseCalls != 0 || !bytes.Equal(fixture.runLock.holder, holder) {
		t.Errorf("expected no node run and the other lock untouched")
	}
}

// T56 (R19, §4.3 ReadHolder; finder E26): when the lock vanishes between a refused TryAcquire and ReadHolder
// (fs.ErrNotExist), the run tries once more to take the lock, runs node once and releases it.
func TestStartRunRetriesWhenTheLockVanishesWhileChecked(t *testing.T) {
	fixture := deployDueFixture(t)
	fixture.runLock.holder = deployLockHolder(deployOtherRunID, deployTestMonday.Add(-time.Minute))
	fixture.runLock.vanishBeforeRead = true
	deployService := fixture.build()

	outcome, err := deployService.StartRun(context.Background(), true)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if fixture.runLock.tryAcquireCalls != 2 || len(fixture.nodeRunner.requests) != 1 || outcome.Status != deploymodels.RunStatusSucceeded {
		t.Errorf("expected two tries and one node run, got %d tries, %d runs, %+v", fixture.runLock.tryAcquireCalls, len(fixture.nodeRunner.requests), outcome)
	}
	deployRequireLockReleased(t, fixture)
}

// T31b (R39, R40, R24; E47): a run whose environment lacks a required secret (or has it blank) never starts node,
// writes a final `failed` entry with error code secret_missing and the missing names as reason, exits 9 with
// ErrRunSecretMissing, releases the lock and resets the canary count; no secret value reaches the index, the output,
// the log or the error. Deploy saves the spec's secret names, sorted and unique; a model node adds no environment
// key, because the model key is the user's own from forge login (ADR 0008).
func TestStartRunRefusesWhenRequiredSecretsAreMissing(t *testing.T) {
	environments := []struct {
		name            string
		baseEnvironment []string
	}{
		{name: "name missing", baseEnvironment: []string{"HOME=/Users/ana", "ANTHROPIC_API_KEY=" + deployTestSecretValue}},
		{name: "name blank", baseEnvironment: []string{"HOME=/Users/ana", "ANTHROPIC_API_KEY=" + deployTestSecretValue, "X_API_TOKEN=  "}},
	}
	for _, environment := range environments {
		t.Run(environment.name, func(t *testing.T) {
			fixture := deployDueFixture(t)
			deployment := fixture.canaryDeployment(t)
			deployment.GoodCanaryRuns = 2
			fixture.writeDeployment(t, deployment)
			fixture.settings.BaseEnvironment = environment.baseEnvironment
			deployService := fixture.build()

			_, err := deployService.StartRun(context.Background(), true)

			var secretError *deployerrors.ErrRunSecretMissing
			if !errors.As(err, &secretError) || !reflect.DeepEqual(secretError.Names, []string{"X_API_TOKEN"}) {
				t.Fatalf("expected ErrRunSecretMissing for X_API_TOKEN, got %v", err)
			}
			deployRequireExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
			if len(fixture.nodeRunner.requests) != 0 {
				t.Errorf("expected node not to start")
			}
			final := deployLastIndexEntry(t, fixture)
			if final.Status != deploymodels.RunStatusFailed || final.ErrorCode != "secret_missing" || final.Reason != "X_API_TOKEN" {
				t.Errorf("expected failed / secret_missing / X_API_TOKEN, got %+v", final)
			}
			deployRequireLockReleased(t, fixture)
			if fixture.savedDeployment(t).GoodCanaryRuns != 0 {
				t.Errorf("expected the canary count reset to 0")
			}
			indexText, _ := fixture.forgeMemory.ReadFile("deploy/runs.jsonl")
			for _, text := range []string{string(indexText), fixture.logOutput.String(), err.Error()} {
				if strings.Contains(text, deployTestSecretValue) {
					t.Errorf("expected no secret value, found it in %q", text)
				}
			}
		})
	}

	deployCases := []struct {
		name            string
		secrets         []string
		nodeKind        string
		expectedSecrets []string
	}{
		{name: "agent node adds no environment key", secrets: []string{"Z_TOKEN", "X_API_TOKEN", "X_API_TOKEN"}, nodeKind: designmodels.NodeKindAgent,
			expectedSecrets: []string{"X_API_TOKEN", "Z_TOKEN"}},
		{name: "no model node and no secrets", secrets: nil, nodeKind: designmodels.NodeKindTransform, expectedSecrets: []string{}},
	}
	for _, deployCase := range deployCases {
		t.Run("deploy: "+deployCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			fixture.specService.spec.Secrets = deployCase.secrets
			fixture.specService.spec.Nodes[0].Kind = deployCase.nodeKind
			deployService := fixture.build()

			deployment, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if len(deployment.RequiredSecrets) != len(deployCase.expectedSecrets) ||
				(len(deployCase.expectedSecrets) > 0 && !reflect.DeepEqual(deployment.RequiredSecrets, deployCase.expectedSecrets)) {
				t.Errorf("expected %v, got %v", deployCase.expectedSecrets, deployment.RequiredSecrets)
			}
		})
	}
}

// T32 (R20; E27, E28): a changed spec.yaml writes a `refused` entry and is ErrDeployedSpecChanged (exit 4); an
// undeployed or missing deployment is ErrDeploymentNotFound (exit 3) and writes nothing; node never runs.
func TestStartRunRefusesWhenNotDeployedOrSpecChanged(t *testing.T) {
	t.Run("spec changed (E27)", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		fixture.writeDeployment(t, fixture.canaryDeployment(t))
		fixture.specService.spec.Trigger.Cron = "0 10 * * *"
		deployService := fixture.build()

		_, err := deployService.StartRun(context.Background(), false)

		var changedError *deployerrors.ErrDeployedSpecChanged
		if !errors.As(err, &changedError) {
			t.Fatalf("expected ErrDeployedSpecChanged, got %v", err)
		}
		deployRequireExitCode(t, err, sharederrors.ExitCodeConflict)
		if deployLastIndexEntry(t, fixture).Status != deploymodels.RunStatusRefused || len(fixture.nodeRunner.requests) != 0 {
			t.Errorf("expected a refused entry and no node run")
		}
		deployRequireLockReleased(t, fixture)
	})

	notFoundCases := []struct {
		name       string
		deployment bool
	}{
		{name: "undeployed, old tick fires (E28)", deployment: true},
		{name: "never deployed", deployment: false},
	}
	for _, notFoundCase := range notFoundCases {
		t.Run(notFoundCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			if notFoundCase.deployment {
				deployment := fixture.canaryDeployment(t)
				deployment.Status = deploymodels.DeploymentStatusUndeployed
				fixture.writeDeployment(t, deployment)
			}
			fixture.clock.now = deployTestMonday
			deployService := fixture.build()
			fixture.forgeStore.writeCalls = 0

			_, err := deployService.StartRun(context.Background(), true)

			var notFoundError *deployerrors.ErrDeploymentNotFound
			if !errors.As(err, &notFoundError) {
				t.Fatalf("expected ErrDeploymentNotFound, got %v", err)
			}
			deployRequireExitCode(t, err, sharederrors.ExitCodeNotFound)
			if fixture.forgeStore.writeCalls != 0 || len(fixture.nodeRunner.requests) != 0 {
				t.Errorf("expected nothing written and no node run, got %d writes", fixture.forgeStore.writeCalls)
			}
		})
	}
}

// T33 (R23; E26): node that cannot start writes a final `failed` entry with node_unavailable, releases the lock and is
// ErrDeployDependencyUnavailable for node (exit 9).
func TestStartRunReportsMissingNodeAsDependencyUnavailable(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	fixture.writeDeployment(t, fixture.canaryDeployment(t))
	fixture.nodeRunner.steps = []deployNodeStep{{err: &exec.Error{Name: deployTestNodePath, Err: exec.ErrNotFound}}}
	deployService := fixture.build()

	_, err := deployService.StartRun(context.Background(), false)

	var dependencyError *deployerrors.ErrDeployDependencyUnavailable
	if !errors.As(err, &dependencyError) || dependencyError.Program != "node" {
		t.Fatalf("expected ErrDeployDependencyUnavailable for node, got %v", err)
	}
	deployRequireExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
	final := deployLastIndexEntry(t, fixture)
	if final.Status != deploymodels.RunStatusFailed || final.ErrorCode != "node_unavailable" {
		t.Errorf("expected failed / node_unavailable, got %+v", final)
	}
	deployRequireLockReleased(t, fixture)
}

// T34 (R24, R25; E36; finder E38): three good canary runs in a row record canary_slo approved by verifier, pass phase
// deploy, make the deployment live and append audit canary_passed; a failed canary run resets the count with a warning;
// a waiting_approval run neither counts nor resets.
func TestCanaryRunsCountAndPassTheCanaryGate(t *testing.T) {
	t.Run("three good runs go live", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		fixture.startDeployPhase(t)
		fixture.writeDeployment(t, fixture.canaryDeployment(t))
		deployService := fixture.build()

		outcomes := deployRunManyTimes(t, deployService, 3)

		last := outcomes[2]
		if last.DeploymentStatus != deploymodels.DeploymentStatusLive || last.GoodCanaryRuns != 3 || last.CanaryRunsRequired != 3 || !last.Canary {
			t.Errorf("expected the third run to make the deployment live, got %+v", last)
		}
		saved := fixture.savedDeployment(t)
		if saved.Status != deploymodels.DeploymentStatusLive || saved.LiveAt == nil || !saved.LiveAt.Equal(testutil.FixedTime) {
			t.Errorf("expected live at the fixed time, got %+v", saved)
		}
		deployRequireCanaryGate(t, fixture)
		if fixture.phaseStatus(t, sharedmodels.PhaseDeploy).Status != sharedmodels.PhaseStatusPassed {
			t.Errorf("expected phase deploy passed, got %s", fixture.phaseStatus(t, sharedmodels.PhaseDeploy).Status)
		}
		if !deployContains(fixture.auditKinds(t), "canary_passed") {
			t.Errorf("expected an audit entry canary_passed, got %v", fixture.auditKinds(t))
		}
	})

	countCases := []struct {
		name          string
		secondStep    deployNodeStep
		expectedCount int
		expectWarning bool
	}{
		{name: "failed canary run resets (E36)", secondStep: deployNodeStep{exitCode: 1, stdout: deploySummaryLine(deploymodels.RunStatusFailed, "publish", "connector_error")}, expectedCount: 0, expectWarning: true},
		{name: "waiting run neither counts nor resets (finder E38)", secondStep: deployNodeStep{exitCode: 3, stdout: deploySummaryLine(deploymodels.RunStatusWaitingApproval, "", "")}, expectedCount: 1},
	}
	for _, countCase := range countCases {
		t.Run(countCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			fixture.startDeployPhase(t)
			fixture.writeDeployment(t, fixture.canaryDeployment(t))
			fixture.nodeRunner.steps = []deployNodeStep{{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")}, countCase.secondStep}
			deployService := fixture.build()

			deployRunManyTimes(t, deployService, 2)

			saved := fixture.savedDeployment(t)
			if saved.GoodCanaryRuns != countCase.expectedCount || saved.Status != deploymodels.DeploymentStatusCanary {
				t.Errorf("expected %d good runs and status canary, got %d and %s", countCase.expectedCount, saved.GoodCanaryRuns, saved.Status)
			}
			if countCase.expectWarning && !deployLogHasLevel(fixture.logOutput.String(), "WARN") {
				t.Errorf("expected a warning for the failed canary run")
			}
		})
	}
}

// deployRunManyTimes starts that many manual runs and returns their outcomes, failing on any error.
func deployRunManyTimes(t *testing.T, deployService types.DeployService, count int) []deploymodels.RunOutcome {
	t.Helper()

	outcomes := []deploymodels.RunOutcome{}
	for index := 0; index < count; index++ {
		outcome, err := deployService.StartRun(context.Background(), false)
		if err != nil {
			t.Fatalf("run %d: expected no error, got %v", index+1, err)
		}
		outcomes = append(outcomes, outcome)
	}
	return outcomes
}

// deployRequireCanaryGate checks the latest canary_slo record: approved by verifier with the R25 note.
func deployRequireCanaryGate(t *testing.T, fixture *deployServiceFixture) {
	t.Helper()

	state, err := fixture.phaseService.CurrentState()
	if err != nil {
		t.Fatalf("could not load the state: %v", err)
	}
	for index := len(state.Gates) - 1; index >= 0; index-- {
		gate := state.Gates[index]
		if gate.Gate != sharedmodels.GateCanarySLO {
			continue
		}
		if gate.Decision != sharedmodels.GateDecisionApproved || gate.DecidedBy != sharedmodels.GateDeciderVerifier || gate.Note != "3 of 3 canary runs succeeded" {
			t.Errorf("unexpected canary_slo record %+v", gate)
		}
		return
	}
	t.Errorf("expected a canary_slo record, got %+v", state.Gates)
}

// T35 (R25; E37): when the third good canary run cannot record the gate (phase deploy went stale), the error is
// logged, the deployment stays canary and the run is still reported without an error.
func TestCanaryGateFailureKeepsCanaryStatus(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	fixture.startDeployPhase(t)
	if err := fixture.phaseService.StartPhase(sharedmodels.PhaseVerify); err != nil {
		t.Fatalf("could not restart verify: %v", err)
	}
	deployment := fixture.canaryDeployment(t)
	deployment.GoodCanaryRuns = 2
	fixture.writeDeployment(t, deployment)
	deployService := fixture.build()

	outcome, err := deployService.StartRun(context.Background(), false)

	if err != nil {
		t.Fatalf("expected the run reported without an error, got %v", err)
	}
	if outcome.Status != deploymodels.RunStatusSucceeded || outcome.DeploymentStatus != deploymodels.DeploymentStatusCanary {
		t.Errorf("expected succeeded and still canary, got %+v", outcome)
	}
	if fixture.savedDeployment(t).Status != deploymodels.DeploymentStatusCanary {
		t.Errorf("expected the saved status canary")
	}
	if !deployLogHasLevel(fixture.logOutput.String(), "ERROR") {
		t.Errorf("expected the gate failure logged")
	}
	if deployContains(fixture.auditKinds(t), "canary_passed") {
		t.Errorf("expected no canary_passed audit entry")
	}
}

// T36 (R26, D12, D13; E38, E39; finder E35): after the canary, L2 and L3 decide every pending entry `approved` by
// `autonomy` and run the same run id again; L0, L1, a canary deployment and an expired entry decide nothing.
func TestAutoApprovalOnlyAfterCanaryForL2AndL3(t *testing.T) {
	testCases := []struct {
		name           string
		autonomy       intakemodels.AutonomyLevel
		status         string
		timeoutAt      string
		expectDecision bool
	}{
		{name: "L2 live", autonomy: intakemodels.AutonomyApproveFirstRuns, status: deploymodels.DeploymentStatusLive, expectDecision: true},
		{name: "L3 live", autonomy: intakemodels.AutonomyAutomatic, status: deploymodels.DeploymentStatusLive, expectDecision: true},
		{name: "L1 live (E39)", autonomy: intakemodels.AutonomyApproveEach, status: deploymodels.DeploymentStatusLive},
		{name: "L0 live", autonomy: intakemodels.AutonomyDraftOnly, status: deploymodels.DeploymentStatusLive},
		{name: "L2 canary", autonomy: intakemodels.AutonomyApproveFirstRuns, status: deploymodels.DeploymentStatusCanary},
		{name: "L2 live, entry expired (finder E35)", autonomy: intakemodels.AutonomyApproveFirstRuns, status: deploymodels.DeploymentStatusLive, timeoutAt: deployTestNowTimeout},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			deployment := fixture.canaryDeployment(t)
			deployment.Autonomy = string(testCase.autonomy)
			deployment.Status = testCase.status
			fixture.writeDeployment(t, deployment)
			fixture.nodeRunner.steps = []deployNodeStep{
				{exitCode: 3, stdout: deploySummaryLine(deploymodels.RunStatusWaitingApproval, "", ""), pendingNodeID: "approve", pendingTimout: testCase.timeoutAt},
				{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")},
			}
			deployService := fixture.build()

			outcome, err := deployService.StartRun(context.Background(), false)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			entry := fixture.approvalEntry(t, outcome.RunID, "approve")
			if !testCase.expectDecision {
				if entry.Status != deploymodels.ApprovalStatusPending || len(fixture.nodeRunner.requests) != 1 || outcome.Status != deploymodels.RunStatusWaitingApproval {
					t.Errorf("expected nothing decided and the run waiting, got %+v, %d runs, %+v", entry, len(fixture.nodeRunner.requests), outcome)
				}
				return
			}
			expectedReason := "auto-approved after the canary (" + string(testCase.autonomy) + ")"
			if entry.Status != deploymodels.ApprovalStatusApproved || entry.DecidedBy != deploymodels.ApprovalDeciderAutonomy || entry.Reason != expectedReason ||
				entry.DecidedAt != "2026-11-28T09:00:00.000Z" {
				t.Errorf("expected an autonomy approval, got %+v", entry)
			}
			if len(fixture.nodeRunner.requests) != 2 || deployArgumentAfter(fixture.nodeRunner.requests[1].Arguments, "--run-id") != outcome.RunID {
				t.Errorf("expected the same run id run again")
			}
			if outcome.Status != deploymodels.RunStatusSucceeded || outcome.AutoApproved != 1 {
				t.Errorf("expected succeeded with one auto-approval, got %+v", outcome)
			}
		})
	}

	t.Run("two human nodes in turn (E38)", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		deployment := fixture.canaryDeployment(t)
		deployment.Status = deploymodels.DeploymentStatusLive
		fixture.writeDeployment(t, deployment)
		fixture.nodeRunner.steps = []deployNodeStep{
			{exitCode: 3, stdout: deploySummaryLine(deploymodels.RunStatusWaitingApproval, "", ""), pendingNodeID: "approve"},
			{exitCode: 3, stdout: deploySummaryLine(deploymodels.RunStatusWaitingApproval, "", ""), pendingNodeID: "approve_li"},
			{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")},
		}
		deployService := fixture.build()

		outcome, err := deployService.StartRun(context.Background(), false)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if outcome.Status != deploymodels.RunStatusSucceeded || outcome.AutoApproved != 2 || len(fixture.nodeRunner.requests) != 3 {
			t.Errorf("expected succeeded after two rounds, got %+v and %d runs", outcome, len(fixture.nodeRunner.requests))
		}
		for _, nodeID := range []string{"approve", "approve_li"} {
			if fixture.approvalEntry(t, outcome.RunID, nodeID).DecidedBy != deploymodels.ApprovalDeciderAutonomy {
				t.Errorf("expected %s decided by autonomy", nodeID)
			}
		}
	})

	t.Run("each round refreshes the run lock (review F03)", func(t *testing.T) {
		fixture := deployLiveTwoRoundFixture(t)
		fixture.nodeRunner.clock = fixture.clock
		fixture.nodeRunner.runDuration = 20 * time.Minute
		deployService := fixture.build()

		outcome, err := deployService.StartRun(context.Background(), false)

		if err != nil || outcome.Status != deploymodels.RunStatusSucceeded || outcome.AutoApproved != 2 {
			t.Fatalf("expected succeeded after two rounds, got %+v (%v)", outcome, err)
		}
		expectedContents := [][]byte{
			deployLockHolder(outcome.RunID, testutil.FixedTime),
			deployLockHolder(outcome.RunID, testutil.FixedTime.Add(20*time.Minute)),
			deployLockHolder(outcome.RunID, testutil.FixedTime.Add(40*time.Minute)),
		}
		if !reflect.DeepEqual(fixture.runLock.acquiredContents, expectedContents) {
			t.Errorf("expected the lock refreshed with the time of each round, got %q", fixture.runLock.acquiredContents)
		}
		if !reflect.DeepEqual(fixture.runLock.expectedHolders, expectedContents[:2]) {
			t.Errorf("expected each refresh to replace our own last content, got %q", fixture.runLock.expectedHolders)
		}
		deployRequireLockReleased(t, fixture)
	})

	t.Run("a lock that cannot be refreshed stops the rounds (review F03)", func(t *testing.T) {
		fixture := deployLiveTwoRoundFixture(t)
		fixture.runLock.takeoverBlocked = true
		deployService := fixture.build()

		outcome, err := deployService.StartRun(context.Background(), false)

		if err != nil || outcome.Status != deploymodels.RunStatusWaitingApproval || outcome.AutoApproved != 0 || len(fixture.nodeRunner.requests) != 1 {
			t.Errorf("expected the run to stop waiting with no auto-approval, got %+v, %d runs (%v)", outcome, len(fixture.nodeRunner.requests), err)
		}
		if fixture.approvalEntry(t, outcome.RunID, "approve").Status != deploymodels.ApprovalStatusPending {
			t.Errorf("expected the approval left pending")
		}
		if !deployLogHasLevel(fixture.logOutput.String(), "WARN") {
			t.Errorf("expected a warning that the lock could not be refreshed")
		}
	})

	t.Run("release leaves a lock another run took over (review F03)", func(t *testing.T) {
		fixture := deployLiveTwoRoundFixture(t)
		otherHolder := deployLockHolder(deployOtherRunID, testutil.FixedTime)
		fixture.runLock.takenOverBy = otherHolder
		fixture.nodeRunner.steps = []deployNodeStep{{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")}}
		deployService := fixture.build()

		outcome, err := deployService.StartRun(context.Background(), false)

		if err != nil || outcome.Status != deploymodels.RunStatusSucceeded {
			t.Fatalf("expected the run to succeed, got %+v (%v)", outcome, err)
		}
		if fixture.runLock.releaseCalls != 0 || !bytes.Equal(fixture.runLock.holder, otherHolder) {
			t.Errorf("expected the other run's lock kept, got %d releases and holder %q", fixture.runLock.releaseCalls, fixture.runLock.holder)
		}
	})
}

// deployLiveTwoRoundFixture is a live L2 deployment whose run waits at approve, then at approve_li, then succeeds.
func deployLiveTwoRoundFixture(t *testing.T) *deployServiceFixture {
	t.Helper()

	fixture := newDeployServiceFixture(t)
	deployment := fixture.canaryDeployment(t)
	deployment.Status = deploymodels.DeploymentStatusLive
	fixture.writeDeployment(t, deployment)
	fixture.nodeRunner.steps = []deployNodeStep{
		{exitCode: 3, stdout: deploySummaryLine(deploymodels.RunStatusWaitingApproval, "", ""), pendingNodeID: "approve"},
		{exitCode: 3, stdout: deploySummaryLine(deploymodels.RunStatusWaitingApproval, "", ""), pendingNodeID: "approve_li"},
		{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")},
	}
	return fixture
}

// T61 (R26, §4.4 maxAutoApprovalRounds; finder E36): a run that keeps asking stops after 10 auto-approval rounds,
// ends `waiting_approval` with 10 auto-approvals and logs a warning.
func TestAutoApprovalStopsAfterTenRounds(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	deployment := fixture.canaryDeployment(t)
	deployment.Status = deploymodels.DeploymentStatusLive
	fixture.writeDeployment(t, deployment)
	fixture.nodeRunner.steps = []deployNodeStep{
		{exitCode: 3, stdout: deploySummaryLine(deploymodels.RunStatusWaitingApproval, "", ""), pendingNodeID: "approve", numberPending: true},
	}
	deployService := fixture.build()

	outcome, err := deployService.StartRun(context.Background(), false)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(fixture.nodeRunner.requests) != 11 || outcome.AutoApproved != 10 || outcome.Status != deploymodels.RunStatusWaitingApproval {
		t.Errorf("expected 11 node runs, 10 auto-approvals and waiting_approval, got %d, %+v", len(fixture.nodeRunner.requests), outcome)
	}
	if !deployLogHasLevel(fixture.logOutput.String(), "WARN") {
		t.Errorf("expected a warning that the rounds ran out")
	}
	deployRequireLockReleased(t, fixture)
}

// deployWaitingRunFixture is a canary deployment with a run waiting at node approve: index running + waiting
// (canary), and a pending approval file.
func deployWaitingRunFixture(t *testing.T) *deployServiceFixture {
	t.Helper()

	fixture := newDeployServiceFixture(t)
	fixture.writeDeployment(t, fixture.canaryDeployment(t))
	runRepository := deployrepositories.NewRunRepository(fixture.forgeMemory)
	exitCode := 3
	for _, status := range []string{deploymodels.RunStatusRunning, deploymodels.RunStatusWaitingApproval} {
		entry := deploymodels.RunIndexEntry{SchemaVersion: 1, RunID: deployTestRunID, Status: status, Trigger: deploymodels.RunTriggerManual, Canary: true,
			StartedAt: testutil.FixedTime.Add(-time.Hour), RecordedAt: testutil.FixedTime.Add(-time.Hour)}
		if status == deploymodels.RunStatusWaitingApproval {
			entry.ExitCode = &exitCode
		}
		if err := runRepository.AppendRunIndexEntry(entry); err != nil {
			t.Fatalf("could not write the index: %v", err)
		}
	}
	if err := deployAddPendingApproval(fixture.forgeMemory, deployTestRunID, "approve", deployTestFutureTimeout); err != nil {
		t.Fatalf("could not write the approval: %v", err)
	}
	return fixture
}

// deployRewriteFirstStart rewrites the waiting run's index so it first started at startedAt.
func deployRewriteFirstStart(t *testing.T, fixture *deployServiceFixture, startedAt time.Time) {
	t.Helper()

	if err := fixture.forgeMemory.DeleteFile("deploy/runs.jsonl"); err != nil {
		t.Fatalf("could not clear the index: %v", err)
	}
	runRepository := deployrepositories.NewRunRepository(fixture.forgeMemory)
	exitCode := 3
	for _, status := range []string{deploymodels.RunStatusRunning, deploymodels.RunStatusWaitingApproval} {
		entry := deploymodels.RunIndexEntry{SchemaVersion: 1, RunID: deployTestRunID, Status: status, Trigger: deploymodels.RunTriggerManual, Canary: true,
			StartedAt: startedAt, RecordedAt: startedAt}
		if status == deploymodels.RunStatusWaitingApproval {
			entry.ExitCode = &exitCode
		}
		if err := runRepository.AppendRunIndexEntry(entry); err != nil {
			t.Fatalf("could not write the index: %v", err)
		}
	}
}

// deployApproveDecision is `forge approve <run> --node approve`.
func deployApproveDecision() deploymodels.ApprovalDecision {
	return deploymodels.ApprovalDecision{RunID: deployTestRunID, NodeID: "approve", Decision: deploymodels.ApprovalStatusApproved, DecidedBy: deploymodels.ApprovalDeciderCLI}
}

// T40 (R28, R31, R20, R24; E49; finder E38): approve/reject hold the lock (held → ErrRunInProgress, file unchanged),
// check the spec hash before deciding (changed → exit 4, file unchanged), decide the entry as cli, run the same run id
// again with trigger resume and count the resumed canary run.
func TestDecideRunHoldsTheLockAndResumesTheRun(t *testing.T) {
	t.Run("lock held", func(t *testing.T) {
		fixture := deployWaitingRunFixture(t)
		fixture.runLock.holder = deployLockHolder(deployOtherRunID, testutil.FixedTime.Add(-time.Minute))
		before := fixture.approvalFileText(deployTestRunID)
		deployService := fixture.build()

		_, err := deployService.DecideRun(context.Background(), deployApproveDecision())

		var inProgressError *deployerrors.ErrRunInProgress
		if !errors.As(err, &inProgressError) {
			t.Fatalf("expected ErrRunInProgress, got %v", err)
		}
		deployRequireExitCode(t, err, sharederrors.ExitCodeConflict)
		if fixture.approvalFileText(deployTestRunID) != before || len(fixture.nodeRunner.requests) != 0 {
			t.Errorf("expected the file unchanged and no node run")
		}
	})

	t.Run("approve resumes", func(t *testing.T) {
		fixture := deployWaitingRunFixture(t)
		deployService := fixture.build()

		outcome, err := deployService.DecideRun(context.Background(), deployApproveDecision())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		entry := fixture.approvalEntry(t, deployTestRunID, "approve")
		if entry.Status != deploymodels.ApprovalStatusApproved || entry.DecidedBy != deploymodels.ApprovalDeciderCLI || entry.DecidedAt != "2026-11-28T09:00:00.000Z" {
			t.Errorf("expected a cli approval, got %+v", entry)
		}
		if outcome.RunID != deployTestRunID || outcome.Status != deploymodels.RunStatusSucceeded || outcome.Trigger != deploymodels.RunTriggerResume || !outcome.Canary {
			t.Errorf("expected the same run resumed and succeeded as a canary run, got %+v", outcome)
		}
		if len(fixture.nodeRunner.requests) != 1 || deployArgumentAfter(fixture.nodeRunner.requests[0].Arguments, "--run-id") != deployTestRunID {
			t.Errorf("expected one node run of the same run id")
		}
		if fixture.savedDeployment(t).GoodCanaryRuns != 1 {
			t.Errorf("expected the resumed canary run to count")
		}
		deployRequireLockReleased(t, fixture)
	})

	t.Run("resumed run's lock starts now (review F02)", func(t *testing.T) {
		fixture := deployWaitingRunFixture(t)
		deployRewriteFirstStart(t, fixture, testutil.FixedTime.Add(-2*time.Hour))
		deployService := fixture.build()

		_, err := deployService.DecideRun(context.Background(), deployApproveDecision())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		expectedHolder := deployLockHolder(deployTestRunID, testutil.FixedTime)
		if len(fixture.runLock.acquiredContents) == 0 || !bytes.Equal(fixture.runLock.acquiredContents[0], expectedHolder) {
			t.Fatalf("expected the lock to start at the clock's now %s, got %q", expectedHolder, fixture.runLock.acquiredContents)
		}

		// A minute tick while the resumed run still holds that lock must give way, not take the lock over.
		fixture.runLock.holder = fixture.runLock.acquiredContents[0]
		fixture.clock.advance(time.Minute)
		nodeRunsBefore := len(fixture.nodeRunner.requests)

		outcome, err := deployService.StartRun(context.Background(), true)

		if err != nil || outcome.Status != deploymodels.RunStatusSkipped || outcome.Reason != "run "+deployTestRunID+" is still running" {
			t.Errorf("expected the tick skipped because the resumed run is still running, got %+v (%v)", outcome, err)
		}
		if fixture.runLock.replaceStaleCalls != 0 || len(fixture.nodeRunner.requests) != nodeRunsBefore || !bytes.Equal(fixture.runLock.holder, expectedHolder) {
			t.Errorf("expected no takeover, no node run and the resumed run's lock untouched")
		}
	})

	t.Run("reject resumes and fails", func(t *testing.T) {
		fixture := deployWaitingRunFixture(t)
		fixture.nodeRunner.steps = []deployNodeStep{{exitCode: 1, stdout: deploySummaryLine(deploymodels.RunStatusFailed, "approve", "approval_rejected")}}
		deployService := fixture.build()
		decision := deployApproveDecision()
		decision.Decision = deploymodels.ApprovalStatusRejected
		decision.Reason = "bad tone"

		outcome, err := deployService.DecideRun(context.Background(), decision)

		if err != nil {
			t.Fatalf("expected no error (Q03), got %v", err)
		}
		entry := fixture.approvalEntry(t, deployTestRunID, "approve")
		if entry.Status != deploymodels.ApprovalStatusRejected || entry.Reason != "bad tone" {
			t.Errorf("expected a rejection with the reason, got %+v", entry)
		}
		if outcome.Status != deploymodels.RunStatusFailed || outcome.ErrorCode != "approval_rejected" || len(fixture.nodeRunner.requests) != 1 {
			t.Errorf("expected the resumed run to fail with approval_rejected, got %+v", outcome)
		}
	})

	t.Run("spec changed (E49)", func(t *testing.T) {
		fixture := deployWaitingRunFixture(t)
		fixture.specService.spec.Trigger.Cron = "0 10 * * *"
		before := fixture.approvalFileText(deployTestRunID)
		deployService := fixture.build()

		_, err := deployService.DecideRun(context.Background(), deployApproveDecision())

		var changedError *deployerrors.ErrDeployedSpecChanged
		if !errors.As(err, &changedError) {
			t.Fatalf("expected ErrDeployedSpecChanged, got %v", err)
		}
		if fixture.approvalFileText(deployTestRunID) != before || len(fixture.nodeRunner.requests) != 0 {
			t.Errorf("expected the file unchanged and no node run")
		}
		deployRequireLockReleased(t, fixture)
	})
}

// T60 (R28, R39; finder E34): a required secret missing at approve time is found before the decision is written, so
// the approval stays pending (a retry still works), node does not start and the error is ErrRunSecretMissing (exit 9).
func TestDecideRunChecksRequiredSecretsBeforeDeciding(t *testing.T) {
	fixture := deployWaitingRunFixture(t)
	fixture.settings.BaseEnvironment = []string{"HOME=/Users/ana", "ANTHROPIC_API_KEY=" + deployTestSecretValue}
	before := fixture.approvalFileText(deployTestRunID)
	deployService := fixture.build()

	_, err := deployService.DecideRun(context.Background(), deployApproveDecision())

	var secretError *deployerrors.ErrRunSecretMissing
	if !errors.As(err, &secretError) {
		t.Fatalf("expected ErrRunSecretMissing, got %v", err)
	}
	deployRequireExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
	if fixture.approvalFileText(deployTestRunID) != before || len(fixture.nodeRunner.requests) != 0 {
		t.Errorf("expected the approval still pending and no node run")
	}
	deployRequireLockReleased(t, fixture)
}

// T55 (R18, R35; finder E23): when last_fire_at cannot be saved after the lock is taken, the run fails closed:
// ErrSavingDeployment (exit 1), node never runs and the lock is released.
func TestStartRunFailsClosedWhenLastFireCannotBeSaved(t *testing.T) {
	fixture := deployDueFixture(t)
	fixture.deploymentStore = &deployPathFailingFileStore{MemoryFileStore: fixture.forgeMemory, failingWritePath: "deploy/deployment.json"}
	deployService := fixture.build()

	_, err := deployService.StartRun(context.Background(), true)

	var savingError *deployerrors.ErrSavingDeployment
	if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected ErrSavingDeployment with the cause, got %v", err)
	}
	deployRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
	if len(fixture.nodeRunner.requests) != 0 {
		t.Errorf("expected node not to run")
	}
	deployRequireLockReleased(t, fixture)
}

// T57 (R21, 06-contracts §8; finder E27, E46): run ids are run-<UTC yyyymmddThhmmss>-<6 hex> whatever the clock's zone;
// a failing or short random source is an error, and StartRun then runs nothing and leaves no lock behind.
func TestNewLiveRunIDUsesUTCAndFailsOnBadRandomSource(t *testing.T) {
	tokyoTime := testutil.FixedTime.In(time.FixedZone("JST", 9*60*60))

	runID, err := deploy.NewLiveRunID(tokyoTime, bytes.NewReader([]byte{0x0a, 0x1b, 0x2c}))
	_, readError := deploy.NewLiveRunID(testutil.FixedTime, iotest.ErrReader(errors.New("no entropy")))
	_, shortError := deploy.NewLiveRunID(testutil.FixedTime, bytes.NewReader([]byte{0x0a, 0x1b}))

	if err != nil || runID != deployTestRunID {
		t.Errorf("expected %s, got %q (%v)", deployTestRunID, runID, err)
	}
	if !regexp.MustCompile(deploy.LiveRunIDPattern).MatchString(runID) || deploy.LiveRunIDPattern != `^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$` {
		t.Errorf("expected the run id to match the pattern %s", deploy.LiveRunIDPattern)
	}
	if readError == nil || shortError == nil {
		t.Errorf("expected errors for a failing and a short source, got %v and %v", readError, shortError)
	}

	t.Run("StartRun with a failing source", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		fixture.writeDeployment(t, fixture.canaryDeployment(t))
		fixture.randomSource = iotest.ErrReader(errors.New("no entropy"))
		deployService := fixture.build()

		_, startError := deployService.StartRun(context.Background(), false)

		if startError == nil || len(fixture.nodeRunner.requests) != 0 || fixture.runLock.holder != nil {
			t.Errorf("expected an error, no node run and no lock left, got %v", startError)
		}
	})
}

// T58 (R18, R22; finder E29): a cancelled run (Ctrl-C) comes back as the context error, but the lock is released and
// the run gets a final `failed` entry with error code cancelled, so it is never left `running`.
func TestStartRunReleasesTheLockWhenCancelled(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	fixture.writeDeployment(t, fixture.canaryDeployment(t))
	runContext, cancelRun := context.WithCancel(context.Background())
	defer cancelRun()
	fixture.nodeRunner.cancelRun = cancelRun
	fixture.nodeRunner.steps = []deployNodeStep{{cancelContext: true}}
	deployService := fixture.build()

	_, err := deployService.StartRun(runContext, false)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	final := deployLastIndexEntry(t, fixture)
	if final.Status != deploymodels.RunStatusFailed || final.ErrorCode != "cancelled" {
		t.Errorf("expected failed / cancelled, got %+v", final)
	}
	deployRequireLockReleased(t, fixture)
}

// T59 (R21, R35; finder E30): when the index cannot be appended, the run stops before node with ErrSavingDeployment
// (exit 1, cause kept) and the lock is released.
func TestStartRunStopsWhenTheIndexCannotBeWritten(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	fixture.writeDeployment(t, fixture.canaryDeployment(t))
	fixture.runStore = &deployPathFailingFileStore{MemoryFileStore: fixture.forgeMemory, failingAppendPath: "deploy/runs.jsonl"}
	deployService := fixture.build()

	_, err := deployService.StartRun(context.Background(), false)

	var savingError *deployerrors.ErrSavingDeployment
	if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected ErrSavingDeployment with the cause, got %v", err)
	}
	deployRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
	if len(fixture.nodeRunner.requests) != 0 {
		t.Errorf("expected node not to run")
	}
	deployRequireLockReleased(t, fixture)
}
