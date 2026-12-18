package monitor_test

import (
	"errors"
	"reflect"
	"testing"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/types"
)

// updateTestRequireMismatch fails unless the update stopped with framework_mismatch (exit 6), nobody was asked, and
// the live workflow was never undeployed.
func updateTestRequireMismatch(t *testing.T, kit *updateTestKit, err error) {
	t.Helper()
	var mismatchError *sharederrors.ErrFrameworkMismatch
	if !errors.As(err, &mismatchError) {
		t.Fatalf("err = %v, want ErrFrameworkMismatch", err)
	}
	updateTestAssertExit(t, err, sharederrors.ExitCodeCheckFailed)
	for _, prompter := range kit.frameworkChange.Prompters {
		if prompter != nil {
			t.Errorf("the check got the prompter %v, want none", prompter)
		}
	}
	if kit.deployService.undeployCalls != 0 || kit.deployService.deployCalls != 0 {
		t.Errorf("the deployment was touched: %v", kit.callOrder)
	}
	updateTestRequireDeploymentStatus(t, kit, deploymodels.DeploymentStatusLive)
}

// updateTestRequireDeploymentStatus checks the status in deployment.json.
func updateTestRequireDeploymentStatus(t *testing.T, kit *updateTestKit, wantStatus string) {
	t.Helper()
	deployment, err := kit.dependencies.DeploymentRepository.FindDeployment()
	if err != nil || deployment.Status != wantStatus {
		t.Errorf("deployment = %+v (%v), want status %s", deployment, err, wantStatus)
	}
}

// M3: an update is refused before it starts when config.json names another framework: nothing is written.
func TestUpdateStopsBeforeItStartsWhenTheFrameworkDoesNotMatch(t *testing.T) {
	kit := newUpdateTestKit(t)
	kit.frameworkChange.CheckError = sharederrors.NewErrFrameworkMismatch("n8n", "crewai")

	_, err := kit.runUpdate(t, types.UpdateRequest{Change: "Post twice a day"})

	updateTestRequireMismatch(t, kit, err)
	kit.assertNothingWritten(t)
}

// M3: the config is edited while the update builds: the update fails right before the undeploy and live stays up.
func TestUpdateChecksTheFrameworkAgainBeforeTheUndeploy(t *testing.T) {
	kit := newUpdateTestKit(t)
	before := kit.liveSnapshot(t)
	kit.frameworkChange.CheckError = sharederrors.NewErrFrameworkMismatch("n8n", "crewai")
	kit.frameworkChange.PassingChecks = 1

	_, err := kit.runUpdate(t, types.UpdateRequest{Change: "Post twice a day"})

	updateTestRequireMismatch(t, kit, err)
	kit.assertLiveUnchanged(t, before)
	kit.assertFailedHistory(t, "framework_mismatch")
}

// M3: --reinstall undeploys the running version too, so it checks first as well.
func TestReinstallStopsBeforeItStartsWhenTheFrameworkDoesNotMatch(t *testing.T) {
	kit := newUpdateTestKit(t)
	kit.seedRolledBackVersion(t, "")
	kit.frameworkChange.CheckError = sharederrors.NewErrFrameworkMismatch("n8n", "crewai")

	_, err := kit.service(t).ReinstallLiveVersion(kit.ctx, kit.prompter)

	updateTestRequireMismatch(t, kit, err)
	kit.assertNothingWritten(t)
}

// M3 and D38: the version that ran before always comes back, also when config.json names another framework by then.
func TestTheRestoreIsNeverStoppedByTheFrameworkCheck(t *testing.T) {
	mismatch := sharederrors.NewErrFrameworkMismatch("n8n", "crewai")

	t.Run("after a failed install", func(t *testing.T) {
		kit := newUpdateTestKit(t)
		kit.frameworkChange.CheckError = mismatch
		kit.frameworkChange.PassingChecks = 2
		kit.deployService.deployErrors = []error{errors.New("crontab locked")}

		_, err := kit.runUpdate(t, types.UpdateRequest{Change: "Post twice a day"})

		var installFailed *monitorerrors.ErrUpdateInstallFailed
		if !errors.As(err, &installFailed) || kit.deployService.deployCalls != 2 {
			t.Errorf("err = %v after %d deploys, want the install error after the restore", err, kit.deployService.deployCalls)
		}
	})

	t.Run("--abort during the canary", func(t *testing.T) {
		kit := newUpdateTestKit(t)
		kit.runUpdateToCanary(t)
		checksBefore := len(kit.frameworkChange.Prompters)
		kit.frameworkChange.CheckError = mismatch

		result, err := kit.service(t).AbortUpdate(kit.ctx)

		if err != nil || result.Status != monitormodels.UpdateStatusAborted {
			t.Errorf("result = %+v, err = %v; want the update aborted", result, err)
		}
		if len(kit.frameworkChange.Prompters) != checksBefore {
			t.Error("the restore checked the framework")
		}
	})

	t.Run("--check with a tripped monitor", func(t *testing.T) {
		kit := newUpdateTestKit(t)
		kit.runUpdateToCanary(t)
		kit.frameworkChange.CheckError = mismatch
		kit.monitorService.report = updateTestMonitorReport(monitormodels.MonitorStatusTripped)

		_, err := kit.service(t).CheckUpdate(kit.ctx)

		var rolledBack *monitorerrors.ErrUpdateRolledBack
		if !errors.As(err, &rolledBack) {
			t.Errorf("err = %v, want the update rolled back", err)
		}
	})
}

// Every way back deploys the framework saved in the deployment record of the version that ran before the update, never
// the one of the contract that was signed since. A record without a framework means typescript.
func TestTheRestoreDeploysTheFrameworkThatRanBefore(t *testing.T) {
	for deployedFramework, wantFramework := range map[string]string{"langgraph": "langgraph", "": "typescript"} {
		t.Run("--abort, deployed "+wantFramework, func(t *testing.T) {
			kit := newUpdateTestKit(t)
			updateTestSetDeployedFramework(t, kit, deployedFramework)
			kit.runUpdateToCanary(t)
			updateTestSetDeployedFramework(t, kit, "crewai") // the candidate was built for the new contract

			_, err := kit.service(t).AbortUpdate(kit.ctx)

			if err != nil || !reflect.DeepEqual(kit.deployService.restoredFrameworks(), []string{wantFramework}) {
				t.Errorf("restored %v, err = %v; want %s", kit.deployService.restoredFrameworks(), err, wantFramework)
			}
		})
	}

	t.Run("after a failed install", func(t *testing.T) {
		kit := newUpdateTestKit(t)
		updateTestSetDeployedFramework(t, kit, "langgraph")
		kit.deployService.deployErrors = []error{errors.New("crontab locked")}

		_, err := kit.runUpdate(t, types.UpdateRequest{Change: "Post twice a day"})

		if err == nil || !reflect.DeepEqual(kit.deployService.restoredFrameworks(), []string{"langgraph"}) {
			t.Errorf("restored %v, err = %v; want langgraph after the failed install", kit.deployService.restoredFrameworks(), err)
		}
	})
}

// updateTestSetDeployedFramework writes the framework into deployment.json.
func updateTestSetDeployedFramework(t *testing.T, kit *updateTestKit, framework string) {
	t.Helper()
	deployment, err := kit.dependencies.DeploymentRepository.FindDeployment()
	if err != nil {
		t.Fatalf("could not read the deployment: %v", err)
	}
	deployment.Framework = framework
	if err := kit.dependencies.DeploymentRepository.SaveDeployment(deployment); err != nil {
		t.Fatalf("could not save the deployment: %v", err)
	}
}
