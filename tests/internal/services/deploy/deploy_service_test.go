package deploy_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	deploy "harness_cli/internal/services/deploy"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/deployadapters"
	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/testutil"
)

// deployExpectedEntryID is forge-<first 12 hex of sha256(FORGE_DIR)> of the fixture (R08).
func deployExpectedEntryID() string {
	sum := sha256.Sum256([]byte(deployTestForgeDirectory))
	return "forge-" + hex.EncodeToString(sum[:])[:12]
}

// deployRequireExitCode fails the test unless err maps to the exit code.
func deployRequireExitCode(t *testing.T, err error, exitCode int) {
	t.Helper()

	if sharederrors.ExitCodeFor(err) != exitCode {
		t.Errorf("expected exit code %d, got %d (%v)", exitCode, sharederrors.ExitCodeFor(err), err)
	}
}

// deployRequireInvalidField fails the test unless err is ErrInvalidInput for the field (exit 2).
func deployRequireInvalidField(t *testing.T, err error, field string) {
	t.Helper()

	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
	if invalidInputError.Field != field {
		t.Errorf("expected field %q, got %q", field, invalidInputError.Field)
	}
	deployRequireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
}

// deployRequireNothingInstalled fails the test when an entry was installed or deployment.json was written.
func deployRequireNothingInstalled(t *testing.T, fixture *deployServiceFixture) {
	t.Helper()

	if len(fixture.deployer.installedEntries) != 0 {
		t.Errorf("expected nothing installed, got %d entries", len(fixture.deployer.installedEntries))
	}
	if fixture.deploymentFileExists(t) {
		t.Errorf("expected deployment.json not to be written")
	}
}

// T17 (R01, R08, R09, R40): deploy installs one entry (id from sha256 of FORGE_DIR, absolute forge command, project
// folder, FORGE_DIR / FORGE_PROJECT_DIR / FORGE_NODE_COMMAND / PATH, scheduler.log, no secret value), saves the §4.2
// canary deployment, starts phase deploy and appends audit `deployed`.
func TestDeployInstallsEntryAndSavesCanaryDeployment(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	deployService := fixture.build()

	deployment, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(fixture.deployer.installedEntries) != 1 {
		t.Fatalf("expected one installed entry, got %d", len(fixture.deployer.installedEntries))
	}
	deployRequireExpectedEntry(t, fixture.deployer.installedEntries[0])
	deployRequireExpectedDeployment(t, fixture, deployment)
	if !reflect.DeepEqual(fixture.savedDeployment(t), deployment) {
		t.Errorf("expected the returned deployment to be the saved one")
	}
	if fixture.phaseStatus(t, sharedmodels.PhaseDeploy).Status != sharedmodels.PhaseStatusRunning {
		t.Errorf("expected phase deploy running, got %s", fixture.phaseStatus(t, sharedmodels.PhaseDeploy).Status)
	}
	if !deployContains(fixture.auditKinds(t), "deployed") {
		t.Errorf("expected an audit entry deployed, got %v", fixture.auditKinds(t))
	}
	if deploy.DeployEntryID(deployTestForgeDirectory) != deployExpectedEntryID() {
		t.Errorf("expected DeployEntryID %s, got %s", deployExpectedEntryID(), deploy.DeployEntryID(deployTestForgeDirectory))
	}
}

// deployRequireExpectedEntry checks every field of the entry the fixture's deploy installs.
func deployRequireExpectedEntry(t *testing.T, entry types.SchedulerEntry) {
	t.Helper()

	if entry.ID != deployExpectedEntryID() || entry.Schedule != "0 9,13,18 * * 1-5" || entry.ScheduleMode != deploymodels.ScheduleModeCalendar {
		t.Errorf("unexpected id, schedule or mode: %q %q %q", entry.ID, entry.Schedule, entry.ScheduleMode)
	}
	expectedCommand := []string{deployTestForgeExecutable, "runs", "start", "--scheduled"}
	if !reflect.DeepEqual(entry.Command, expectedCommand) {
		t.Errorf("expected command %q, got %q", expectedCommand, entry.Command)
	}
	expectedEnvironment := []string{
		"FORGE_DIR=" + deployTestForgeDirectory,
		"FORGE_INTERNAL_COMMANDS=1",
		"FORGE_NODE_COMMAND=" + deployTestNodePath,
		"FORGE_PROJECT_DIR=" + deployTestProjectDirectory,
		"PATH=/opt/homebrew/bin:/usr/bin:/bin",
	}
	if !reflect.DeepEqual(entry.Environment, expectedEnvironment) {
		t.Errorf("expected environment %q, got %q", expectedEnvironment, entry.Environment)
	}
	if entry.WorkingDirectory != deployTestProjectDirectory || entry.LogPath != deployTestForgeDirectory+"/deploy/scheduler.log" {
		t.Errorf("unexpected folder or log path: %q %q", entry.WorkingDirectory, entry.LogPath)
	}
	for _, value := range entry.Environment {
		if strings.Contains(value, deployTestSecretValue) || strings.Contains(value, "x-token-value") {
			t.Errorf("expected no secret value in the entry, got %q", value)
		}
	}
}

// deployRequireExpectedDeployment checks the §4.2 fields of the fixture's canary deployment.
func deployRequireExpectedDeployment(t *testing.T, fixture *deployServiceFixture, deployment *deploymodels.Deployment) {
	t.Helper()

	if deployment == nil {
		t.Fatalf("expected a deployment")
	}
	expectedIntentHash, err := fixture.intentService.IntentHash(fixture.intentService.intent)
	if err != nil {
		t.Fatalf("could not hash the intent: %v", err)
	}
	if deployment.SchemaVersion != 1 || deployment.Target != deploymodels.DeployTargetLocalCron || deployment.Scheduler != "crontab" ||
		deployment.EntryID != deployExpectedEntryID() || deployment.Status != deploymodels.DeploymentStatusCanary {
		t.Errorf("unexpected header %+v", deployment)
	}
	if deployment.SpecHash != fixture.specHash(t) || deployment.IntentHash != expectedIntentHash || deployment.Autonomy != "L2" {
		t.Errorf("unexpected hashes or autonomy %+v", deployment)
	}
	if deployment.CanaryRunsRequired != 3 || deployment.GoodCanaryRuns != 0 {
		t.Errorf("expected 0 of 3 canary runs, got %d of %d", deployment.GoodCanaryRuns, deployment.CanaryRunsRequired)
	}
	if deployment.Schedule != "0 9,13,18 * * 1-5" || deployment.TimeZone != "Europe/Berlin" ||
		deployment.ScheduleMode != deploymodels.ScheduleModeCalendar || deployment.InstalledSchedule != "0 9,13,18 * * 1-5" {
		t.Errorf("unexpected schedule fields %+v", deployment)
	}
	if !reflect.DeepEqual(deployment.Command, []string{deployTestForgeExecutable, "runs", "start", "--scheduled"}) || !deployment.DeployedAt.Equal(testutil.FixedTime) {
		t.Errorf("unexpected command or deploy time %+v", deployment)
	}
	if deployment.LiveAt != nil || deployment.UndeployedAt != nil || deployment.LastFireAt != nil {
		t.Errorf("expected no live, undeployed or last fire time, got %+v", deployment)
	}
	if !reflect.DeepEqual(deployment.RequiredSecrets, []string{"X_API_TOKEN"}) {
		t.Errorf("expected the sorted secret names, got %v", deployment.RequiredSecrets)
	}
}

// T18 (R02, R05; finder E24, E43): a target other than local-cron is field target; webhook and manual triggers are
// ErrDeployTriggerUnsupported; a schedule that does not parse (including none at all) and a zone that does not load
// (including none at all) are S10's errors; all exit 2, install nothing and leave phase deploy untouched.
func TestDeployRejectsBadTargetAndUnsupportedTriggers(t *testing.T) {
	testCases := []struct {
		name          string
		target        string
		changeSpec    func(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract)
		requireResult func(t *testing.T, err error)
	}{
		{name: "target n8n", target: "n8n", requireResult: func(t *testing.T, err error) {
			t.Helper()
			deployRequireInvalidField(t, err, "target")
		}},
		{name: "blank target", target: "", requireResult: func(t *testing.T, err error) {
			t.Helper()
			deployRequireInvalidField(t, err, "target")
		}},
		{name: "target in other case", target: "Local-Cron", requireResult: func(t *testing.T, err error) {
			t.Helper()
			deployRequireInvalidField(t, err, "target")
		}},
		{name: "webhook trigger", target: deploymodels.DeployTargetLocalCron,
			changeSpec: func(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) {
				spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerWebhook}
			},
			requireResult: func(t *testing.T, err error) {
				t.Helper()
				deployRequireUnsupportedTrigger(t, err, "webhook")
			}},
		{name: "manual trigger", target: deploymodels.DeployTargetLocalCron,
			changeSpec: func(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) {
				spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual}
			},
			requireResult: func(t *testing.T, err error) {
				t.Helper()
				deployRequireUnsupportedTrigger(t, err, "manual")
			}},
		{name: "bad cron", target: deploymodels.DeployTargetLocalCron,
			changeSpec: func(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) {
				spec.Trigger.Cron = "61 * * * *"
			},
			requireResult: deployRequireInvalidSchedule},
		{name: "no schedule text (finder E24)", target: deploymodels.DeployTargetLocalCron,
			changeSpec: func(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) {
				spec.Trigger.Cron = ""
				spec.Trigger.Every = ""
			},
			requireResult: deployRequireInvalidSchedule},
		{name: "unknown zone", target: deploymodels.DeployTargetLocalCron,
			changeSpec: func(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) {
				spec.Trigger.Timezone = "Mars/Base"
			},
			requireResult: deployRequireInvalidZone},
		{name: "no zone anywhere (finder E24)", target: deploymodels.DeployTargetLocalCron,
			changeSpec: func(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) {
				spec.Trigger.Timezone = ""
				intent.OwnerTimezone = ""
			},
			requireResult: deployRequireInvalidZone},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			if testCase.changeSpec != nil {
				testCase.changeSpec(fixture.specService.spec, fixture.intentService.intent)
			}
			deployService := fixture.build()

			_, err := deployService.Deploy(context.Background(), testCase.target)

			testCase.requireResult(t, err)
			deployRequireNothingInstalled(t, fixture)
			if fixture.phaseStatus(t, sharedmodels.PhaseDeploy).Status == sharedmodels.PhaseStatusRunning {
				t.Errorf("expected phase deploy not to start")
			}
		})
	}
}

// deployRequireUnsupportedTrigger fails the test unless err is ErrDeployTriggerUnsupported naming the type (exit 2).
func deployRequireUnsupportedTrigger(t *testing.T, err error, triggerType string) {
	t.Helper()

	var triggerError *deployerrors.ErrDeployTriggerUnsupported
	if !errors.As(err, &triggerError) || triggerError.TriggerType != triggerType {
		t.Fatalf("expected ErrDeployTriggerUnsupported for %q, got %v", triggerType, err)
	}
	deployRequireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
}

// deployRequireInvalidSchedule fails the test unless err is S10's ErrInvalidSchedule (exit 2).
func deployRequireInvalidSchedule(t *testing.T, err error) {
	t.Helper()

	var scheduleError *sharederrors.ErrInvalidSchedule
	if !errors.As(err, &scheduleError) {
		t.Fatalf("expected ErrInvalidSchedule, got %v", err)
	}
	deployRequireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
}

// deployRequireInvalidZone fails the test unless err is S10's ErrInvalidTimeZone (exit 2).
func deployRequireInvalidZone(t *testing.T, err error) {
	t.Helper()

	var zoneError *sharederrors.ErrInvalidTimeZone
	if !errors.As(err, &zoneError) {
		t.Fatalf("expected ErrInvalidTimeZone, got %v", err)
	}
	deployRequireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
}

// T19 (R03, D03): verify not passed, a rejected latest verify_thresholds decision, or no simulation_accepted approval
// is S03's ErrGateNotApproved naming the first failing gate (exit 5); nothing is installed.
func TestDeployRequiresVerifyAndSimulationGates(t *testing.T) {
	testCases := []struct {
		name         string
		changeState  func(state *sharedmodels.ProjectState)
		expectedGate sharedmodels.GateName
	}{
		{name: "verify not passed", expectedGate: sharedmodels.GateVerifyThresholds, changeState: func(state *sharedmodels.ProjectState) {
			state.Phases[sharedmodels.PhaseVerify] = sharedmodels.PhaseRecord{Status: sharedmodels.PhaseStatusRunning, Attempts: 1}
		}},
		{name: "verify_thresholds rejected last", expectedGate: sharedmodels.GateVerifyThresholds, changeState: func(state *sharedmodels.ProjectState) {
			state.Gates = append(state.Gates, sharedmodels.GateRecord{Gate: sharedmodels.GateVerifyThresholds, Decision: sharedmodels.GateDecisionRejected,
				DecidedBy: sharedmodels.GateDeciderUser, DecidedAt: testutil.FixedTime})
		}},
		{name: "simulation_accepted missing", expectedGate: sharedmodels.GateSimulationAccepted, changeState: func(state *sharedmodels.ProjectState) {
			keptGates := []sharedmodels.GateRecord{}
			for _, gate := range state.Gates {
				if gate.Gate != sharedmodels.GateSimulationAccepted {
					keptGates = append(keptGates, gate)
				}
			}
			state.Gates = keptGates
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			deployEditState(t, fixture, testCase.changeState)
			deployService := fixture.build()

			_, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

			var gateError *sharederrors.ErrGateNotApproved
			if !errors.As(err, &gateError) || gateError.Gate != string(testCase.expectedGate) {
				t.Fatalf("expected ErrGateNotApproved for %s, got %v", testCase.expectedGate, err)
			}
			deployRequireExitCode(t, err, sharederrors.ExitCodeGateNotPassed)
			deployRequireNothingInstalled(t, fixture)
		})
	}
}

// deployEditState loads state.json, lets the test change it and saves it back.
func deployEditState(t *testing.T, fixture *deployServiceFixture, changeState func(state *sharedmodels.ProjectState)) {
	t.Helper()

	projectRepository := sharedrepositories.NewProjectRepository(fixture.forgeMemory)
	state, err := projectRepository.FindProjectState()
	if err != nil {
		t.Fatalf("could not load the state: %v", err)
	}
	changeState(state)
	if err := projectRepository.SaveProjectState(state); err != nil {
		t.Fatalf("could not save the state: %v", err)
	}
}

// T20 (R04, D04; E44): L3 with a financial irreversible action, or L3 without an answered (assumed: false)
// irreversible_actions assumption, is ErrDeployAutonomyRefused (exit 8) and installs nothing; L3 with an answered
// assumption and no financial action deploys.
func TestDeployRefusesL3ForFinancialOrUnansweredIrreversibleActions(t *testing.T) {
	answered := intakemodels.Assumption{Slot: intakemodels.IrreversibleActionsSlot, Value: "post to x", Assumed: false}
	assumedOnly := intakemodels.Assumption{Slot: intakemodels.IrreversibleActionsSlot, Value: "post to x", Assumed: true}
	testCases := []struct {
		name        string
		actions     []intakemodels.IrreversibleAction
		assumptions []intakemodels.Assumption
		expectError bool
	}{
		{name: "financial action (E44)", actions: []intakemodels.IrreversibleAction{{Action: "wire money", Financial: true}}, assumptions: []intakemodels.Assumption{answered}, expectError: true},
		{name: "no assumption", actions: []intakemodels.IrreversibleAction{{Action: "post to x"}}, expectError: true},
		{name: "assumption only assumed", actions: []intakemodels.IrreversibleAction{{Action: "post to x"}}, assumptions: []intakemodels.Assumption{assumedOnly}, expectError: true},
		{name: "answered and not financial", actions: []intakemodels.IrreversibleAction{{Action: "post to x"}}, assumptions: []intakemodels.Assumption{answered}, expectError: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			fixture.intentService.intent.Autonomy = intakemodels.AutonomyAutomatic
			fixture.intentService.intent.IrreversibleActions = testCase.actions
			fixture.intentService.intent.Assumptions = testCase.assumptions
			deployService := fixture.build()

			deployment, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

			if !testCase.expectError {
				if err != nil || deployment == nil || deployment.Autonomy != "L3" {
					t.Errorf("expected an L3 deployment, got %+v (%v)", deployment, err)
				}
				return
			}
			var autonomyError *deployerrors.ErrDeployAutonomyRefused
			if !errors.As(err, &autonomyError) || autonomyError.Autonomy != "L3" {
				t.Fatalf("expected ErrDeployAutonomyRefused for L3, got %v", err)
			}
			deployRequireExitCode(t, err, sharederrors.ExitCodePolicyRefused)
			deployRequireNothingInstalled(t, fixture)
		})
	}
}

// T21 (R06): node not found with LookPath is ErrDeployDependencyUnavailable for node (exit 9); a project without
// src/main.ts is ErrCompiledWorkflowNotFound (exit 3). Neither installs anything.
func TestDeployChecksNodeAndCompiledProject(t *testing.T) {
	t.Run("node missing", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		fixture.processRunner.paths = map[string]string{}
		deployService := fixture.build()

		_, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

		var dependencyError *deployerrors.ErrDeployDependencyUnavailable
		if !errors.As(err, &dependencyError) || dependencyError.Program != "node" {
			t.Fatalf("expected ErrDeployDependencyUnavailable for node, got %v", err)
		}
		deployRequireExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
		deployRequireNothingInstalled(t, fixture)
	})

	t.Run("project not built", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		if err := fixture.projectStore.DeleteFile(verifymodels.CompiledEntryFile); err != nil {
			t.Fatalf("could not delete src/main.ts: %v", err)
		}
		deployService := fixture.build()

		_, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

		var compiledError *deployerrors.ErrCompiledWorkflowNotFound
		if !errors.As(err, &compiledError) {
			t.Fatalf("expected ErrCompiledWorkflowNotFound, got %v", err)
		}
		deployRequireExitCode(t, err, sharederrors.ExitCodeNotFound)
		deployRequireNothingInstalled(t, fixture)
	})
}

// T22 (R07; finder E40): a canary or live deployment is ErrAlreadyDeployed (exit 4) and changes nothing; an undeployed
// one is replaced by a new canary deployment with counters at 0, even after the deploy phase had passed.
func TestDeployRefusesWhenAlreadyDeployedAndReplacesUndeployed(t *testing.T) {
	for _, status := range []string{deploymodels.DeploymentStatusCanary, deploymodels.DeploymentStatusLive} {
		t.Run("status "+status, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			existing := fixture.canaryDeployment(t)
			existing.Status = status
			fixture.writeDeployment(t, existing)
			before, _ := fixture.forgeMemory.ReadFile("deploy/deployment.json")
			deployService := fixture.build()

			_, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

			var alreadyError *deployerrors.ErrAlreadyDeployed
			if !errors.As(err, &alreadyError) || alreadyError.Status != status || alreadyError.EntryID != existing.EntryID {
				t.Fatalf("expected ErrAlreadyDeployed (%s), got %v", status, err)
			}
			deployRequireExitCode(t, err, sharederrors.ExitCodeConflict)
			after, _ := fixture.forgeMemory.ReadFile("deploy/deployment.json")
			if !bytes.Equal(before, after) || len(fixture.deployer.installedEntries) != 0 {
				t.Errorf("expected nothing changed and nothing installed")
			}
		})
	}

	t.Run("undeployed is replaced", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		fixture.startDeployPhase(t)
		deployPassDeployPhase(t, fixture)
		existing := fixture.canaryDeployment(t)
		existing.Status = deploymodels.DeploymentStatusUndeployed
		existing.GoodCanaryRuns = 2
		existing.LastFireAt = deployTimePointer(testutil.FixedTime.Add(-time.Hour))
		existing.UndeployedAt = deployTimePointer(testutil.FixedTime.Add(-time.Minute))
		fixture.writeDeployment(t, existing)
		deployService := fixture.build()

		deployment, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if deployment.Status != deploymodels.DeploymentStatusCanary || deployment.GoodCanaryRuns != 0 || deployment.LastFireAt != nil || deployment.UndeployedAt != nil {
			t.Errorf("expected a fresh canary deployment, got %+v", deployment)
		}
		if fixture.phaseStatus(t, sharedmodels.PhaseDeploy).Status != sharedmodels.PhaseStatusRunning {
			t.Errorf("expected phase deploy running again, got %s", fixture.phaseStatus(t, sharedmodels.PhaseDeploy).Status)
		}
	})
}

// deployPassDeployPhase approves canary_slo and completes the running deploy phase, as a finished canary does.
func deployPassDeployPhase(t *testing.T, fixture *deployServiceFixture) {
	t.Helper()

	gate := sharedmodels.GateRecord{Gate: sharedmodels.GateCanarySLO, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderVerifier}
	if err := fixture.phaseService.RecordGate(gate); err != nil {
		t.Fatalf("could not approve canary_slo: %v", err)
	}
	if err := fixture.phaseService.CompletePhase(sharedmodels.PhaseDeploy); err != nil {
		t.Fatalf("could not complete deploy: %v", err)
	}
}

// T23 (R12; E07): a newline, carriage return or NUL in the project folder, FORGE_DIR or node path is ErrInvalidInput
// field path (exit 2); nothing is installed and phase deploy is not started.
func TestDeployRejectsPathsWithControlCharacters(t *testing.T) {
	testCases := []struct {
		name          string
		changeFixture func(fixture *deployServiceFixture)
	}{
		{name: "newline in the project folder (E07)", changeFixture: func(fixture *deployServiceFixture) {
			fixture.settings.ProjectDirectory = "/Users/ana/x\nposter"
		}},
		{name: "carriage return in FORGE_DIR", changeFixture: func(fixture *deployServiceFixture) {
			fixture.settings.ForgeDirectory = "/Users/ana/x-poster/.forge\r"
		}},
		{name: "NUL in the node path", changeFixture: func(fixture *deployServiceFixture) {
			fixture.processRunner.paths["node"] = "/opt/homebrew/bin/node\x00"
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			testCase.changeFixture(fixture)
			deployService := fixture.build()

			_, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

			deployRequireInvalidField(t, err, "path")
			deployRequireNothingInstalled(t, fixture)
			if fixture.phaseStatus(t, sharedmodels.PhaseDeploy).Status == sharedmodels.PhaseStatusRunning {
				t.Errorf("expected phase deploy not to start")
			}
		})
	}
}

// T24 (R14, R11): a missing scheduler program is ErrDeployDependencyUnavailable naming it (exit 9); a program that
// ran and failed is ErrSchedulerFailed (exit 9) and a broken block is ErrSchedulerFailed with exit 1; both block phase
// deploy with the reason; deployment.json is never written.
func TestDeployMapsSchedulerFailuresAndBlocksThePhase(t *testing.T) {
	t.Run("scheduler program missing", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		fixture.deployer.installError = &exec.Error{Name: "crontab", Err: exec.ErrNotFound}
		deployService := fixture.build()

		_, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

		var dependencyError *deployerrors.ErrDeployDependencyUnavailable
		if !errors.As(err, &dependencyError) || dependencyError.Program != "crontab" {
			t.Fatalf("expected ErrDeployDependencyUnavailable for crontab, got %v", err)
		}
		deployRequireExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
		if dependencyError.Reason != "not found on PATH" {
			t.Errorf("expected the reason not found on PATH, got %q", dependencyError.Reason)
		}
		if fixture.deploymentFileExists(t) {
			t.Errorf("expected deployment.json not to be written")
		}
	})

	t.Run("scheduler program not executable (review F07)", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		fixture.deployer.installError = &exec.Error{Name: "/opt/tools/crontab", Err: fs.ErrPermission}
		deployService := fixture.build()

		_, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

		var dependencyError *deployerrors.ErrDeployDependencyUnavailable
		if !errors.As(err, &dependencyError) || dependencyError.Program != "/opt/tools/crontab" {
			t.Fatalf("expected ErrDeployDependencyUnavailable for the crontab path, got %v", err)
		}
		if dependencyError.Reason != fs.ErrPermission.Error() {
			t.Errorf("expected the start error's own reason %q, got %q", fs.ErrPermission.Error(), dependencyError.Reason)
		}
		deployRequireExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
	})

	testCases := []struct {
		name             string
		installError     error
		expectedExitCode int
		expectedReason   string
	}{
		{name: "program failed (E09)", installError: &deployadapters.SchedulerProgramError{Program: "crontab", Arguments: []string{"-"}, ExitCode: 1, Stderr: "crontab: bad minute"},
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedReason: "crontab: bad minute"},
		{name: "broken block (E04)", installError: deployadapters.ErrManagedBlockBroken, expectedExitCode: sharederrors.ExitCodeInternalError, expectedReason: "broken"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			fixture.deployer.installError = testCase.installError
			deployService := fixture.build()

			_, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

			var schedulerError *deployerrors.ErrSchedulerFailed
			if !errors.As(err, &schedulerError) || schedulerError.Scheduler != "crontab" || schedulerError.Operation != "install" {
				t.Fatalf("expected ErrSchedulerFailed for crontab install, got %v", err)
			}
			if !errors.Is(err, testCase.installError) {
				t.Errorf("expected the cause kept, got %v", err)
			}
			deployRequireExitCode(t, err, testCase.expectedExitCode)
			phaseRecord := fixture.phaseStatus(t, sharedmodels.PhaseDeploy)
			if phaseRecord.Status != sharedmodels.PhaseStatusBlocked || !strings.Contains(phaseRecord.BlockedReason, testCase.expectedReason) {
				t.Errorf("expected phase deploy blocked with %q, got %s %q", testCase.expectedReason, phaseRecord.Status, phaseRecord.BlockedReason)
			}
			if fixture.deploymentFileExists(t) {
				t.Errorf("expected deployment.json not to be written")
			}
		})
	}
}

// T25 (R15; E43): when deployment.json cannot be saved after the install, the entry is uninstalled, the error is
// logged and the result is ErrSavingDeployment (exit 1) keeping the cause.
func TestDeployUninstallsWhenSavingFails(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	fixture.deploymentStore = &deployPathFailingFileStore{MemoryFileStore: fixture.forgeMemory, failingWritePath: "deploy/deployment.json"}
	deployService := fixture.build()

	_, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	var savingError *deployerrors.ErrSavingDeployment
	if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected ErrSavingDeployment with the cause, got %v", err)
	}
	deployRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
	if len(fixture.deployer.installedEntries) != 1 || !reflect.DeepEqual(fixture.deployer.uninstalledIDs, []string{deployExpectedEntryID()}) {
		t.Errorf("expected one install then an uninstall of %s, got %d installs and %v", deployExpectedEntryID(), len(fixture.deployer.installedEntries), fixture.deployer.uninstalledIDs)
	}
	if !deployLogHasLevel(fixture.logOutput.String(), "ERROR") {
		t.Errorf("expected the error to be logged, got %s", fixture.logOutput.String())
	}
}

// T26 (R16, R35; finder E41): undeploy uninstalls the recorded entry, saves status undeployed with undeployed_at and
// appends audit undeployed; no deployment or an undeployed one is ErrDeploymentNotFound (exit 3); another configured
// scheduler is ErrDeploySchedulerMismatch (exit 4); an unreadable file is ErrLoadingDeployment (exit 1, cause kept);
// Branch review B14: undeploying during the canary ends the running deploy phase (blocked, with a reason that
// points to forge deploy), so status no longer says deploy is running; a passed deploy phase is left passed; a
// redeploy starts the phase again without a crash-resume.
func TestUndeployEndsARunningDeployPhase(t *testing.T) {
	t.Run("during the canary", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		fixture.startDeployPhase(t)
		fixture.writeDeployment(t, fixture.canaryDeployment(t))
		deployService := fixture.build()

		_, undeployError := deployService.Undeploy(context.Background())
		_, redeployError := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

		if undeployError != nil || redeployError != nil {
			t.Fatalf("expected undeploy and redeploy to work, got %v and %v", undeployError, redeployError)
		}
		deployRecord := fixture.phaseStatus(t, sharedmodels.PhaseDeploy)
		if deployRecord.Status != sharedmodels.PhaseStatusRunning || deployRecord.ResumedAt != nil {
			t.Errorf("expected the redeploy to start deploy afresh, got %+v", deployRecord)
		}
	})

	t.Run("blocked with the reason", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		fixture.startDeployPhase(t)
		fixture.writeDeployment(t, fixture.canaryDeployment(t))

		_, err := fixture.build().Undeploy(context.Background())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		deployRecord := fixture.phaseStatus(t, sharedmodels.PhaseDeploy)
		if deployRecord.Status != sharedmodels.PhaseStatusBlocked || !strings.Contains(deployRecord.BlockedReason, "deploying again is not available from the chat yet") {
			t.Errorf("expected deploy blocked with a reason saying the chat cannot deploy again yet, got %+v", deployRecord)
		}
	})

	t.Run("after the canary passed", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		fixture.startDeployPhase(t)
		deployPassDeployPhase(t, fixture)
		liveDeployment := fixture.canaryDeployment(t)
		liveDeployment.Status = deploymodels.DeploymentStatusLive
		fixture.writeDeployment(t, liveDeployment)

		_, err := fixture.build().Undeploy(context.Background())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if status := fixture.phaseStatus(t, sharedmodels.PhaseDeploy).Status; status != sharedmodels.PhaseStatusPassed {
			t.Errorf("expected deploy to stay passed, got %s", status)
		}
	})
}

// a failed save after the uninstall is ErrSavingDeployment and a retry then works.
func TestUndeployRemovesEntryAndMarksUndeployed(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		fixture.writeDeployment(t, fixture.canaryDeployment(t))
		deployService := fixture.build()

		deployment, err := deployService.Undeploy(context.Background())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if !reflect.DeepEqual(fixture.deployer.uninstalledIDs, []string{deployExpectedEntryID()}) {
			t.Errorf("expected the entry uninstalled, got %v", fixture.deployer.uninstalledIDs)
		}
		saved := fixture.savedDeployment(t)
		if saved.Status != deploymodels.DeploymentStatusUndeployed || saved.UndeployedAt == nil || !saved.UndeployedAt.Equal(testutil.FixedTime) {
			t.Errorf("expected undeployed at the fixed time, got %+v", saved)
		}
		if deployment == nil || deployment.Status != deploymodels.DeploymentStatusUndeployed {
			t.Errorf("expected the undeployed deployment returned, got %+v", deployment)
		}
		if !deployContains(fixture.auditKinds(t), "undeployed") {
			t.Errorf("expected an audit entry undeployed, got %v", fixture.auditKinds(t))
		}
	})

	notFoundCases := []struct {
		name   string
		status string
	}{
		{name: "nothing deployed", status: ""},
		{name: "already undeployed", status: deploymodels.DeploymentStatusUndeployed},
	}
	for _, notFoundCase := range notFoundCases {
		t.Run(notFoundCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			if notFoundCase.status != "" {
				existing := fixture.canaryDeployment(t)
				existing.Status = notFoundCase.status
				fixture.writeDeployment(t, existing)
			}
			deployService := fixture.build()

			_, err := deployService.Undeploy(context.Background())

			var notFoundError *deployerrors.ErrDeploymentNotFound
			if !errors.As(err, &notFoundError) {
				t.Fatalf("expected ErrDeploymentNotFound, got %v", err)
			}
			deployRequireExitCode(t, err, sharederrors.ExitCodeNotFound)
			if len(fixture.deployer.uninstalledIDs) != 0 {
				t.Errorf("expected no uninstall")
			}
		})
	}

	t.Run("scheduler mismatch", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		existing := fixture.canaryDeployment(t)
		existing.Scheduler = "launchd"
		fixture.writeDeployment(t, existing)
		deployService := fixture.build()

		_, err := deployService.Undeploy(context.Background())

		var mismatchError *deployerrors.ErrDeploySchedulerMismatch
		if !errors.As(err, &mismatchError) || mismatchError.Recorded != "launchd" || mismatchError.Configured != "crontab" {
			t.Fatalf("expected ErrDeploySchedulerMismatch launchd → crontab, got %v", err)
		}
		deployRequireExitCode(t, err, sharederrors.ExitCodeConflict)
	})

	t.Run("unreadable deployment", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		fixture.deploymentStore = deployUnreadableFileStore{MemoryFileStore: fixture.forgeMemory}
		deployService := fixture.build()

		_, err := deployService.Undeploy(context.Background())

		var loadingError *deployerrors.ErrLoadingDeployment
		if !errors.As(err, &loadingError) || !errors.Is(err, testutil.ErrDiskFull) {
			t.Fatalf("expected ErrLoadingDeployment with the cause, got %v", err)
		}
		deployRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
	})

	t.Run("save fails after the uninstall, retry works (finder E41)", func(t *testing.T) {
		fixture := newDeployServiceFixture(t)
		fixture.writeDeployment(t, fixture.canaryDeployment(t))
		fixture.deploymentStore = &deployPathFailingFileStore{MemoryFileStore: fixture.forgeMemory, failingWritePath: "deploy/deployment.json"}
		failingService := fixture.build()

		_, firstError := failingService.Undeploy(context.Background())
		fixture.deploymentStore = nil
		_, retryError := fixture.build().Undeploy(context.Background())

		var savingError *deployerrors.ErrSavingDeployment
		if !errors.As(firstError, &savingError) {
			t.Fatalf("expected ErrSavingDeployment, got %v", firstError)
		}
		if retryError != nil || fixture.savedDeployment(t).Status != deploymodels.DeploymentStatusUndeployed {
			t.Errorf("expected the retry to undeploy, got %v", retryError)
		}
	})
}

// T53 (R13, R14, R01; finder E10, E40): after a scheduler failure blocked phase deploy (no deployment.json), deploying
// again recovers: the entry is installed again, phase deploy runs and the canary deployment is saved.
func TestDeployAgainAfterASchedulerFailureRecovers(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	fixture.deployer.installError = &deployadapters.SchedulerProgramError{Program: "launchctl", ExitCode: 5, Stderr: "Bootstrap failed: 5: Input/output error"}
	_, firstError := fixture.build().Deploy(context.Background(), deploymodels.DeployTargetLocalCron)
	fixture.deployer.installError = nil

	deployment, err := fixture.build().Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	if firstError == nil {
		t.Fatalf("expected the first deploy to fail")
	}
	if err != nil {
		t.Fatalf("expected the second deploy to work, got %v", err)
	}
	if len(fixture.deployer.installedEntries) != 2 || deployment.Status != deploymodels.DeploymentStatusCanary {
		t.Errorf("expected two installs and a canary deployment, got %d and %+v", len(fixture.deployer.installedEntries), deployment)
	}
	if fixture.phaseStatus(t, sharedmodels.PhaseDeploy).Status != sharedmodels.PhaseStatusRunning {
		t.Errorf("expected phase deploy running, got %s", fixture.phaseStatus(t, sharedmodels.PhaseDeploy).Status)
	}
}

// T63 (D05, Q01; finder E39): the canary length is the intent's canary_runs when it is at least 1, else 1; there is
// no upper clamp.
func TestCanaryRunsRequiredUsesTheIntentValueOrOne(t *testing.T) {
	testCases := []struct {
		canaryRuns int
		expected   int
	}{
		{canaryRuns: 0, expected: 1},
		{canaryRuns: -2, expected: 1},
		{canaryRuns: 1, expected: 1},
		{canaryRuns: 3, expected: 3},
		{canaryRuns: 25, expected: 25},
	}
	for _, testCase := range testCases {
		intent := testutil.NewJobSearchIntent()
		intent.CanaryRuns = testCase.canaryRuns

		required := deploy.CanaryRunsRequired(intent)

		if required != testCase.expected {
			t.Errorf("canary_runs %d: expected %d, got %d", testCase.canaryRuns, testCase.expected, required)
		}
	}
	if deploy.CanaryRunsRequired(nil) != 1 {
		t.Errorf("expected 1 for a nil intent")
	}
}
