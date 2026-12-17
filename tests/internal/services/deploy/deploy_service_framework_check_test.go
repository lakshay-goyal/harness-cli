package deploy_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	intake "harness_cli/internal/services/intake"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/testutil"
)

// requireFrameworkMismatch fails unless err stops with framework_mismatch and nobody was asked.
func requireFrameworkMismatch(t *testing.T, err error, changeService *testutil.FakeFrameworkChangeService) {
	t.Helper()
	var mismatchError *sharederrors.ErrFrameworkMismatch
	if !errors.As(err, &mismatchError) || mismatchError.ExitCode() != 6 {
		t.Fatalf("err = %v, want ErrFrameworkMismatch with exit 6", err)
	}
	if len(changeService.Prompters) != 1 || changeService.Prompters[0] != nil {
		t.Errorf("checked with %v, want once without a person", changeService.Prompters)
	}
}

// T6: deploy stops when config.json names another framework; nothing is installed or written.
func TestDeployStopsWhenTheFrameworkDoesNotMatch(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	changeService := &testutil.FakeFrameworkChangeService{CheckError: sharederrors.NewErrFrameworkMismatch("n8n", "crewai")}
	fixture.frameworkChangeService = changeService

	_, err := fixture.build().Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	requireFrameworkMismatch(t, err, changeService)
	if fixture.deploymentFileExists(t) {
		t.Error("a deployment was saved")
	}
}

// T6 and m4: a scheduled run has nobody to ask: it stops with exit 6 before it takes the lock. It leaves one refused
// entry with the reason in the run index, so status and monitor can show it, and changes no other file.
func TestAScheduledRunStopsAndChangesNothingWhenTheFrameworkDoesNotMatch(t *testing.T) {
	fixture := deployDueFixture(t)
	changeService := &testutil.FakeFrameworkChangeService{CheckError: sharederrors.NewErrFrameworkMismatch("n8n", "crewai")}
	fixture.frameworkChangeService = changeService
	deploymentBefore := *fixture.savedDeployment(t)

	_, err := fixture.build().StartRun(context.Background(), true)

	requireFrameworkMismatch(t, err, changeService)
	requireOneRefusedRun(t, fixture, err)
	if fixture.runLock.releaseCalls != 0 {
		t.Error("the run lock was taken")
	}
	if after := *fixture.savedDeployment(t); !reflect.DeepEqual(after, deploymentBefore) {
		t.Errorf("deployment.json changed: %+v", after)
	}
}

// requireOneRefusedRun checks that the run index holds exactly one run: refused, scheduled, with the error's code and text.
func requireOneRefusedRun(t *testing.T, fixture *deployServiceFixture, cause error) {
	t.Helper()
	entries := fixture.indexEntries(t)
	if len(entries) != 1 {
		t.Fatalf("recorded %d runs (%+v), want 1", len(entries), entries)
	}
	entry := entries[0]
	if entry.Status != deploymodels.RunStatusRefused || entry.Trigger != deploymodels.RunTriggerSchedule ||
		entry.ErrorCode != "framework_mismatch" || entry.Reason != cause.Error() || entry.FinishedAt == nil {
		t.Errorf("recorded %+v, want a refused scheduled run with the reason", entry)
	}
}

// m4: the scheduler calls Forge every minute and a fire time stays due for five minutes. It is recorded once; the next
// fire time is recorded again.
func TestAStoppedFireTimeIsRecordedOnce(t *testing.T) {
	fixture := deployDueFixture(t)
	fixture.frameworkChangeService = &testutil.FakeFrameworkChangeService{CheckError: sharederrors.NewErrFrameworkMismatch("n8n", "crewai")}
	deployService := fixture.build()

	_, firstError := deployService.StartRun(context.Background(), true)
	fixture.clock.now = fixture.clock.now.Add(time.Minute)
	_, secondError := deployService.StartRun(context.Background(), true)

	if firstError == nil || secondError == nil {
		t.Fatalf("errors = %v and %v, want both ticks stopped", firstError, secondError)
	}
	requireOneRefusedRun(t, fixture, firstError)
	fixture.clock.now = fixture.clock.now.AddDate(0, 0, 7)
	if _, err := deployService.StartRun(context.Background(), true); err == nil || len(fixture.indexEntries(t)) != 2 {
		t.Errorf("err = %v, recorded %d runs; want the next fire time recorded too", err, len(fixture.indexEntries(t)))
	}
}

// A run the user starts shows its error on the screen, so it records nothing.
func TestAStoppedManualRunRecordsNothing(t *testing.T) {
	fixture := deployDueFixture(t)
	changeService := &testutil.FakeFrameworkChangeService{CheckError: sharederrors.NewErrFrameworkMismatch("n8n", "crewai")}
	fixture.frameworkChangeService = changeService

	_, err := fixture.build().StartRun(context.Background(), false)

	requireFrameworkMismatch(t, err, changeService)
	if entries := fixture.indexEntries(t); len(entries) != 0 {
		t.Errorf("recorded %+v, want nothing", entries)
	}
}

// m7: deploy refuses a spec.yaml for another target before it looks for the product.
func TestDeployRefusesASpecForAnotherTarget(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	specError := sharederrors.NewErrSpecTargetMismatch(nil, nil)
	fixture.frameworkChangeService = &testutil.FakeFrameworkChangeService{SpecError: specError}

	_, err := fixture.build().Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	if !errors.Is(err, specError) || fixture.deploymentFileExists(t) {
		t.Errorf("err = %v, deployed = %v; want the spec error and nothing deployed", err, fixture.deploymentFileExists(t))
	}
}

// M3: the deploy service of `forge update` has no check and deploys the product the spec is for, also when the
// contract was signed again for another framework while the canary ran.
func TestDeployWithoutACheckUsesTheFrameworkOfTheSpec(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	deployPickFramework(t, fixture, "langgraph", "main.py")
	fixture.processRunner.paths["python3"] = deployTestPythonPath
	fixture.specService.spec.Target = &sharedmodels.ProductTarget{Framework: "langgraph", Hosting: sharedmodels.HostingThisComputer}
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}

	deployment, err := fixture.build().Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	if err != nil || deployment.Framework != "langgraph" {
		t.Errorf("deployment = %+v, err = %v; want the langgraph product", deployment, err)
	}
}

// The other tests use a fake check. This one runs the real one on the same contract and config.json, so a deploy or a
// run that stops calling it is noticed.
func TestDeployAndRunWithTheRealFrameworkCheck(t *testing.T) {
	fixture := deployDueFixture(t)
	configRepository := sharedrepositories.NewProjectConfigRepository(fixture.forgeStore)
	configService := shared.NewProjectConfigService(configRepository, testutil.DiscardLogger(), fixture.clock.currentTime)
	deployPickFramework(t, fixture, "langgraph", "main.py")
	fixture.processRunner.paths["python3"] = deployTestPythonPath
	signTestIntentForLanggraph(t, fixture)
	fixture.frameworkChangeService = intake.NewFrameworkChangeService(types.IntakeDependencies{
		PhaseService: fixture.phaseService, IntentService: fixture.intentService, Config: configService,
		EventSink: &testutil.RecordingEventSink{}, SpecRepository: designrepositories.NewSpecRepository(fixture.forgeStore),
	}, testutil.DiscardLogger(), fixture.clock.currentTime)
	if err := configService.SetPreferences(map[string]string{"framework": "crewai"}); err != nil {
		t.Fatalf("could not edit config.json: %v", err)
	}
	deployService := fixture.build()

	_, runError := deployService.StartRun(context.Background(), true)

	var mismatchError *sharederrors.ErrFrameworkMismatch
	if !errors.As(runError, &mismatchError) {
		t.Fatalf("run: err = %v, want ErrFrameworkMismatch", runError)
	}
	requireOneRefusedRun(t, fixture, runError)

	if _, err := deployService.Undeploy(context.Background()); err != nil {
		t.Fatalf("could not undeploy: %v", err)
	}
	_, deployError := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)
	if !errors.As(deployError, &mismatchError) {
		t.Errorf("deploy: err = %v, want ErrFrameworkMismatch", deployError)
	}

	// The same deploy passes the check as soon as config.json names the signed framework again.
	config, err := configService.LoadConfig()
	if err != nil {
		t.Fatalf("could not load config.json: %v", err)
	}
	config.Framework = "langgraph"
	if err := configRepository.SaveProjectConfig(config); err != nil {
		t.Fatalf("could not set config.json back: %v", err)
	}
	deployment, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)
	if err != nil || deployment.Framework != "langgraph" {
		t.Errorf("deploy with the signed framework: deployment = %+v, err = %v", deployment, err)
	}
}

// signTestIntentForLanggraph gives the fixture's contract and spec a langgraph target and a signature over the content.
func signTestIntentForLanggraph(t *testing.T, fixture *deployServiceFixture) {
	t.Helper()
	intent := fixture.intentService.intent
	intent.Target = &sharedmodels.ProductTarget{Framework: "langgraph", Hosting: sharedmodels.HostingThisComputer}
	intent.Signature = nil
	contentHash, err := fixture.intentService.IntentHash(intent)
	if err != nil {
		t.Fatalf("could not hash the contract: %v", err)
	}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", ContentHash: contentHash}
	fixture.specService.spec.Target = intent.Target
}

// D43: a run hands the framework of the deployment record to the check, so the three frameworks are compared.
func TestARunIsCheckedWithTheDeployedFramework(t *testing.T) {
	for _, scheduled := range []bool{true, false} {
		fixture := deployDueFixture(t)
		deployment := fixture.canaryDeployment(t)
		deployment.Framework = "langgraph"
		fixture.writeDeployment(t, deployment)
		changeService := &testutil.FakeFrameworkChangeService{CheckError: sharederrors.NewErrFrameworkMismatch("n8n", "crewai")}
		fixture.frameworkChangeService = changeService

		_, err := fixture.build().StartRun(context.Background(), scheduled)

		requireFrameworkMismatch(t, err, changeService)
		if !reflect.DeepEqual(changeService.DeployedFrameworks, []string{"langgraph"}) {
			t.Errorf("scheduled %v: checked %v, want langgraph once", scheduled, changeService.DeployedFrameworks)
		}
	}
}

// D43 with the real check: an edited failure_policy does not stop the due run; a deleted target stops it, with one
// refused entry that says why.
func TestAScheduledRunWithTheRealCheckAfterAHandEdit(t *testing.T) {
	t.Run("another field", func(t *testing.T) {
		fixture := deployedLanggraphFixture(t)
		fixture.intentService.intent.FailurePolicy.On = []string{"budget_80pct"}

		outcome, err := fixture.build().StartRun(context.Background(), true)

		if err != nil || outcome.Status != deploymodels.RunStatusSucceeded {
			t.Errorf("outcome = %+v, err = %v; want the run to succeed", outcome, err)
		}
	})

	t.Run("deleted target", func(t *testing.T) {
		fixture := deployedLanggraphFixture(t)
		fixture.intentService.intent.Target = nil

		_, err := fixture.build().StartRun(context.Background(), true)

		deployRequireExitCode(t, err, sharederrors.ExitCodeCheckFailed)
		requireOneRefusedRun(t, fixture, err)
	})
}

// deployedLanggraphFixture is a due deployment of a signed langgraph project with the real framework check.
func deployedLanggraphFixture(t *testing.T) *deployServiceFixture {
	t.Helper()
	fixture := deployDueFixture(t)
	deployPickFramework(t, fixture, "langgraph", "main.py")
	fixture.processRunner.paths["python3"] = deployTestPythonPath
	signTestIntentForLanggraph(t, fixture)
	specRepository := designrepositories.NewSpecRepository(fixture.forgeStore)
	if err := specRepository.SaveSpec(designmodels.DefaultSpecPath, fixture.specService.spec); err != nil {
		t.Fatalf("could not save spec.yaml: %v", err)
	}
	deployment := fixture.canaryDeployment(t)
	deployment.Framework = "langgraph"
	fixture.writeDeployment(t, deployment)
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(fixture.forgeStore), testutil.DiscardLogger(), fixture.clock.currentTime)
	fixture.frameworkChangeService = intake.NewFrameworkChangeService(types.IntakeDependencies{
		PhaseService: fixture.phaseService, IntentService: fixture.intentService, Config: configService,
		EventSink: &testutil.RecordingEventSink{}, SpecRepository: specRepository,
	}, testutil.DiscardLogger(), fixture.clock.currentTime)
	return fixture
}

// An approval starts the waiting run again, so it is checked: the approval stays pending and the user can approve
// later. A reject only stops something, so it always finishes.
func TestApproveIsCheckedAndRejectAlwaysFinishes(t *testing.T) {
	mismatch := sharederrors.NewErrFrameworkMismatch("n8n", "crewai")

	t.Run("approve", func(t *testing.T) {
		fixture := deployWaitingRunFixture(t)
		changeService := &testutil.FakeFrameworkChangeService{CheckError: mismatch}
		fixture.frameworkChangeService = changeService
		runsBefore := len(fixture.indexEntries(t))

		_, err := fixture.build().DecideRun(context.Background(), deployApproveDecision())

		requireFrameworkMismatch(t, err, changeService)
		if entry := fixture.approvalEntry(t, deployTestRunID, "approve"); entry.Status != deploymodels.ApprovalStatusPending {
			t.Errorf("approval = %+v, want it still pending", entry)
		}
		if len(fixture.nodeRunner.requests) != 0 || len(fixture.indexEntries(t)) != runsBefore {
			t.Error("the refused approval ran node or changed the run index")
		}
		deployRequireLockReleased(t, fixture)
	})

	t.Run("reject", func(t *testing.T) {
		fixture := deployWaitingRunFixture(t)
		fixture.frameworkChangeService = &testutil.FakeFrameworkChangeService{CheckError: mismatch}
		fixture.nodeRunner.steps = []deployNodeStep{{exitCode: 1, stdout: deploySummaryLine(deploymodels.RunStatusFailed, "approve", "approval_rejected")}}
		decision := deployApproveDecision()
		decision.Decision = deploymodels.ApprovalStatusRejected
		decision.Reason = "not the right post"

		outcome, err := fixture.build().DecideRun(context.Background(), decision)

		if err != nil || outcome.Status != deploymodels.RunStatusFailed {
			t.Errorf("outcome = %+v, err = %v; want the rejected run finished", outcome, err)
		}
	})
}

// The version that ran before an update comes back with the framework it ran on, although its spec names none and the
// contract was signed again for another framework.
func TestRestoreDeploysTheFrameworkThatRanBefore(t *testing.T) {
	testCases := map[string]struct{ framework, wantSaved string }{
		"a framework export":  {"langgraph", "langgraph"},
		"typescript":          {"typescript", ""},
		"record from earlier": {"", "crewai"},
	}
	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			deployPickFramework(t, fixture, "langgraph", "main.py")
			deployPickFramework(t, fixture, "crewai", "main.py")
			fixture.processRunner.paths["python3"] = deployTestPythonPath
			fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}

			restored, err := fixture.build().RestoreDeployment(context.Background(),
				types.RestoreDeploymentRequest{Target: deploymodels.DeployTargetLocalCron, Framework: testCase.framework, PythonPath: deployTestPythonPath})

			deployment := restored.Deployment
			if err != nil || deployment.Framework != testCase.wantSaved || fixture.savedDeployment(t).Framework != testCase.wantSaved {
				t.Errorf("deployment = %+v, err = %v; want framework %q", deployment, err, testCase.wantSaved)
			}
		})
	}
}
