package monitor_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

const updateTestPythonPath = "/project/exports/crewai/.venv/bin/python"

// newPythonUpdateTestKit is a kit whose live version is a CrewAI product with its own Python.
func newPythonUpdateTestKit(t *testing.T) *updateTestKit {
	t.Helper()

	kit := newUpdateTestKit(t)
	updateTestSetDeployedPython(t, kit, "crewai", updateTestPythonPath)
	kit.forgeStore.resetTracking()
	return kit
}

// updateTestSetDeployedPython writes the framework and the python into deployment.json.
func updateTestSetDeployedPython(t *testing.T, kit *updateTestKit, framework string, pythonPath string) {
	t.Helper()

	deployment, err := kit.dependencies.DeploymentRepository.FindDeployment()
	if err != nil {
		t.Fatal(err)
	}
	deployment.Framework, deployment.PythonPath = framework, pythonPath
	if err := kit.dependencies.DeploymentRepository.SaveDeployment(deployment); err != nil {
		t.Fatal(err)
	}
}

// V01, D76: every way back deploys the version that ran before with the Python it was deployed with, asks nobody, installs
// nothing, and passes on the warning that this Python cannot run it.
func TestEveryWayBackUsesTheOldPythonAndPassesTheWarningOn(t *testing.T) {
	wantRestore := []types.RestoreDeploymentRequest{{Target: deploymodels.DeployTargetLocalCron, Framework: "crewai", PythonPath: updateTestPythonPath}}

	t.Run("--abort during the canary", func(t *testing.T) {
		kit := newPythonUpdateTestKit(t)
		kit.runUpdateToCanary(t)
		updateTestSetDeployedPython(t, kit, "crewai", "/somewhere/else/python") // the candidate's Python does not count
		kit.deployService.restoreWarning = "its .venv is gone"
		kit.environment.AllowError = errors.New("nobody said yes")
		repairsBefore := len(kit.environment.RepairPrompters)

		result, err := kit.service(t).AbortUpdate(kit.ctx)

		if err != nil || result.Status != monitormodels.UpdateStatusAborted || result.Warning != "its .venv is gone" {
			t.Errorf("result = %+v, err = %v; want it aborted with the warning", result, err)
		}
		if !reflect.DeepEqual(kit.deployService.restoreRequests, wantRestore) {
			t.Errorf("restored %+v, want %+v", kit.deployService.restoreRequests, wantRestore)
		}
		if len(kit.environment.RepairPrompters) != repairsBefore || len(kit.environment.AllowFrameworks) != 1 {
			t.Error("the way back installed packages or asked for a yes")
		}
	})

	t.Run("after a failed install", func(t *testing.T) {
		kit := newPythonUpdateTestKit(t)
		kit.deployService.restoreWarning = "its .venv is gone"
		kit.deployService.deployErrors = []error{errors.New("crontab locked")}

		_, err := kit.runUpdate(t, types.UpdateRequest{Change: "Post twice a day"})

		if err == nil || !strings.Contains(err.Error(), "crontab locked") || !strings.Contains(err.Error(), "its .venv is gone") {
			t.Errorf("err = %v, want the install error and the warning", err)
		}
		if !reflect.DeepEqual(kit.deployService.restoreRequests, wantRestore) {
			t.Errorf("restored %+v, want %+v", kit.deployService.restoreRequests, wantRestore)
		}
	})
}

// D87: a missing yes during an update says to start the update again and never offers a build, because a deployed
// product refuses a build; the headless way to record the yes is still named.
func TestUpdateWithoutTheYesNamesTheUpdateRouteNotABuild(t *testing.T) {
	kit := newPythonUpdateTestKit(t)
	kit.environment.AllowError = builderrors.NewErrPythonInstallNotAllowed("crewai", "exports/crewai/.venv",
		"python_environment.crewai", builderrors.InstallAgainByBuildRoute)

	_, err := kit.runUpdate(t, types.UpdateRequest{Change: "Post twice a day"})

	var notAllowed *builderrors.ErrPythonInstallNotAllowed
	if !errors.As(err, &notAllowed) {
		t.Fatalf("err = %v, want ErrPythonInstallNotAllowed", err)
	}
	message := err.Error()
	if strings.Contains(message, "build again") || !strings.Contains(message, "start that update again") {
		t.Errorf("message = %q, want the update route and no build route", message)
	}
	if !strings.Contains(message, `{"id":"python_environment.crewai","values":["yes"]}`) {
		t.Errorf("message = %q, want the headless way to record the yes", message)
	}
}

// V06, D87: an update of a Python product asks for the yes before anything else: without one no architect is paid, no
// record is written and live stays up.
func TestUpdateAsksForTheInstallBeforeAnythingIsTouched(t *testing.T) {
	kit := newPythonUpdateTestKit(t)
	notAllowed := errors.New("stand-in for ErrPythonInstallNotAllowed")
	kit.environment.AllowError = notAllowed

	_, err := kit.runUpdate(t, types.UpdateRequest{Change: "Post twice a day"})

	if !errors.Is(err, notAllowed) {
		t.Errorf("err = %v, want the error about the missing yes", err)
	}
	if len(kit.environment.AllowPrompters) != 1 || kit.environment.AllowPrompters[0] != types.Prompter(kit.prompter) || len(kit.core.requests) != 0 {
		t.Errorf("asked with %v after %d model calls, want the terminal asked before the first one", kit.environment.AllowPrompters, len(kit.core.requests))
	}
	updateTestRequireDeploymentStatus(t, kit, deploymodels.DeploymentStatusLive)
	kit.assertNothingWritten(t)
}

// A TypeScript product has no Python packages, so nobody is asked.
func TestUpdateOfATypeScriptProductAsksNothingAboutPython(t *testing.T) {
	kit := newUpdateTestKit(t)
	kit.runUpdateToCanary(t)

	if len(kit.environment.AllowFrameworks) != 0 || len(kit.environment.RepairPrompters) != 0 {
		t.Errorf("asked for %v, repaired %d times; want neither", kit.environment.AllowFrameworks, len(kit.environment.RepairPrompters))
	}
}

// The environment is repaired while the old version still runs, so an install that fails never takes live down.
func TestUpdateRepairsTheEnvironmentBeforeTheUndeploy(t *testing.T) {
	kit := newPythonUpdateTestKit(t)
	before := kit.liveSnapshot(t)
	repairError := errors.New("no space left")
	kit.environment.RepairError = repairError

	_, err := kit.runUpdate(t, types.UpdateRequest{Change: "Post twice a day"})

	if !errors.Is(err, repairError) || kit.deployService.undeployCalls != 0 {
		t.Errorf("err = %v after %d undeploys, want the install error and live untouched", err, kit.deployService.undeployCalls)
	}
	kit.assertLiveUnchanged(t, before)
}

// V01: forge update --reinstall is the one repair command. With the version already deployed it only installs the Python
// packages again, also during the very first canary, and deploys again only when the Python moved.
func TestReinstallRepairsTheDeployedVersionsPython(t *testing.T) {
	for _, testCase := range []struct {
		name          string
		isFirstCanary bool
		repairedPath  string
		wantRestores  int
	}{
		{name: "same Python", repairedPath: updateTestPythonPath},
		{name: "another Python", repairedPath: "/moved/project/.venv/bin/python", wantRestores: 1},
		{name: "first canary", isFirstCanary: true, repairedPath: updateTestPythonPath},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			kit := newPythonUpdateTestKit(t)
			if testCase.isFirstCanary {
				updateTestDelete(t, kit.forgeStore, "versions/live.json")
			}
			kit.environment.Checked = types.ProductEnvironment{Status: types.ProductEnvironmentNotAllowed, Reason: "its .venv is gone"}
			kit.environment.Repaired = types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: testCase.repairedPath}

			result, err := kit.service(t).ReinstallLiveVersion(kit.ctx, kit.prompter)

			if err != nil || result.Status != monitormodels.UpdateStatusRepaired {
				t.Fatalf("result = %+v, err = %v; want repaired", result, err)
			}
			if len(kit.environment.RepairPrompters) != 1 || kit.environment.RepairPrompters[0] != types.Prompter(kit.prompter) {
				t.Errorf("repaired with %v, want the terminal asked once", kit.environment.RepairPrompters)
			}
			if kit.deployService.undeployCalls != testCase.wantRestores || len(kit.deployService.restoreRequests) != testCase.wantRestores {
				t.Fatalf("calls = %v, want %d new deploys", kit.callOrder, testCase.wantRestores)
			}
			if testCase.wantRestores == 1 && kit.deployService.restoreRequests[0].PythonPath != testCase.repairedPath {
				t.Errorf("deployed with %+v, want %s", kit.deployService.restoreRequests[0], testCase.repairedPath)
			}
		})
	}
}

// With a ready Python and no live version there is nothing to repair, and the old answer stays.
func TestReinstallDuringTheFirstCanaryWithAReadyPythonSaysNoLiveVersion(t *testing.T) {
	kit := newPythonUpdateTestKit(t)
	updateTestDelete(t, kit.forgeStore, "versions/live.json")

	_, err := kit.service(t).ReinstallLiveVersion(kit.ctx, kit.prompter)

	var noLiveVersion *deployerrors.ErrNoLiveVersion
	if !errors.As(err, &noLiveVersion) || len(kit.environment.RepairPrompters) != 0 {
		t.Errorf("err = %v after %d repairs, want ErrNoLiveVersion", err, len(kit.environment.RepairPrompters))
	}
}

// N2: the Python the live version uses now is saved before anything is installed, and the way back uses it.
func TestUpdateKeepsTheLivePythonBeforeTheInstall(t *testing.T) {
	kit := newUpdateTestKit(t)
	updateTestSetDeployedPython(t, kit, "crewai", "")
	kit.deployService.keptPython = "/outside/python"
	callsBeforeInstall := []string{}
	kit.environment.OnRepair = func() { callsBeforeInstall = append(callsBeforeInstall, kit.callOrder...) }
	kit.runUpdateToCanary(t)

	if len(callsBeforeInstall) == 0 || callsBeforeInstall[0] != "KeepDeployedPython" {
		t.Errorf("calls before the install = %v, want the Python kept first", callsBeforeInstall)
	}
	if _, err := kit.service(t).AbortUpdate(kit.ctx); err != nil {
		t.Fatal(err)
	}
	if len(kit.deployService.restoreRequests) != 1 || kit.deployService.restoreRequests[0].PythonPath != "/outside/python" {
		t.Errorf("restored %+v, want the kept Python", kit.deployService.restoreRequests)
	}
}

// N2: without the saved Python the update does not start.
func TestUpdateStopsWhenTheLivePythonCannotBeSaved(t *testing.T) {
	kit := newPythonUpdateTestKit(t)
	kit.deployService.keepError = errors.New("disk is gone")

	_, err := kit.runUpdate(t, types.UpdateRequest{Change: "Post twice a day"})

	if !errors.Is(err, kit.deployService.keepError) || len(kit.environment.RepairPrompters) != 0 || len(kit.core.requests) != 0 {
		t.Errorf("err = %v after %d installs, want the update stopped first", err, len(kit.environment.RepairPrompters))
	}
	kit.assertNothingWritten(t)
}

// N2: an update that was stopped before it touched live leaves the old version deployed. --abort says when it cannot run.
func TestAbortBeforeTheCanaryWarnsWhenLiveCannotRun(t *testing.T) {
	kit := newPythonUpdateTestKit(t)
	kit.seedRecordWithWorkspaces(t, monitormodels.UpdateStatusPreparing)
	kit.deployService.liveWarning = "the live version cannot run now"

	result, err := kit.service(t).AbortUpdate(kit.ctx)

	if err != nil || result.Status != monitormodels.UpdateStatusAborted || result.Warning != "the live version cannot run now" {
		t.Errorf("result = %+v, err = %v; want it aborted with the warning", result, err)
	}
	if len(kit.deployService.restoreRequests) != 0 {
		t.Errorf("restored %+v, want live left alone", kit.deployService.restoreRequests)
	}
}

// N3: --reinstall also repairs a Python that runs the product but cannot send the notice of a failed run.
func TestReinstallRepairsAPythonThatCannotSendTheNotice(t *testing.T) {
	kit := newPythonUpdateTestKit(t)
	kit.environment.Checked = types.ProductEnvironment{Status: types.ProductEnvironmentReady, Warning: "mcp is not installed"}
	kit.environment.Repaired = types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: updateTestPythonPath}

	result, err := kit.service(t).ReinstallLiveVersion(kit.ctx, kit.prompter)

	if err != nil || result.Status != monitormodels.UpdateStatusRepaired || len(kit.environment.RepairPrompters) != 1 {
		t.Errorf("result = %+v, err = %v; want repaired", result, err)
	}
}

// F10: a redeploy after changing the Python passes the warning of the restored version on.
func TestReinstallPassesTheRestoredWarningOn(t *testing.T) {
	kit := newPythonUpdateTestKit(t)
	kit.environment.Checked = types.ProductEnvironment{Status: types.ProductEnvironmentNotAllowed, Reason: "its .venv is gone"}
	kit.environment.Repaired = types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: "/moved/project/.venv/bin/python"}
	kit.deployService.restoreWarning = "its Python environment is not ready"

	result, err := kit.service(t).ReinstallLiveVersion(kit.ctx, kit.prompter)

	if err != nil || result.Status != monitormodels.UpdateStatusRepaired || result.Warning != kit.deployService.restoreWarning {
		t.Errorf("result = %+v, err = %v; want repaired with the restored warning", result, err)
	}
}

// X-5: a deploy needs verify and simulate passed, so a reinstall that would undeploy first asks for that before it
// touches the running workflow. Without them the old deployment stays up.
func TestReinstallKeepsTheDeploymentWhenVerifyDidNotPass(t *testing.T) {
	kit := newPythonUpdateTestKit(t)
	kit.environment.Checked = types.ProductEnvironment{Status: types.ProductEnvironmentNotAllowed, Reason: "its .venv is gone"}
	kit.environment.Repaired = types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: "/moved/project/.venv/bin/python"}
	kit.livePhase.state = &sharedmodels.ProjectState{}

	_, err := kit.service(t).ReinstallLiveVersion(kit.ctx, kit.prompter)

	var notApproved *sharederrors.ErrGateNotApproved
	if !errors.As(err, &notApproved) {
		t.Errorf("err = %v, want ErrGateNotApproved", err)
	}
	if kit.deployService.undeployCalls != 0 || len(kit.deployService.restoreRequests) != 0 {
		t.Errorf("calls = %v, want the running workflow untouched", kit.callOrder)
	}
	updateTestRequireDeploymentStatus(t, kit, deploymodels.DeploymentStatusLive)
}

// F10: when the restore fails after the undeploy, the error says the workflow is not deployed now and to run forge
// deploy.
func TestReinstallRestoreFailureSaysTheWorkflowIsNotDeployed(t *testing.T) {
	kit := newPythonUpdateTestKit(t)
	kit.environment.Checked = types.ProductEnvironment{Status: types.ProductEnvironmentNotAllowed, Reason: "its .venv is gone"}
	kit.environment.Repaired = types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: "/moved/project/.venv/bin/python"}
	restoreError := errors.New("crontab locked")
	kit.deployService.deployErrors = []error{restoreError}

	_, err := kit.service(t).ReinstallLiveVersion(kit.ctx, kit.prompter)

	var deployFailed *monitorerrors.ErrReinstallDeployFailed
	if !errors.As(err, &deployFailed) || !errors.Is(err, restoreError) || !strings.Contains(err.Error(), "not deployed now") || !strings.Contains(err.Error(), "forge deploy") {
		t.Errorf("err = %v, want ErrReinstallDeployFailed with the cause, not deployed now and forge deploy", err)
	}
}

// cleanupFailingWorkspaceRepository makes DeleteWorkspace fail.
type cleanupFailingWorkspaceRepository struct {
	types.UpdateWorkspaceRepository
	deleteError error
}

func (repository *cleanupFailingWorkspaceRepository) DeleteWorkspace(monitormodels.UpdateWorkspace) error {
	return repository.deleteError
}

// V2: when .forge/updates leaves the Forge folder through a link, the update record is saved but the files stay, and
// the error says so clearly instead of saying the record could not be saved.
func TestAbortSaysWhenTheWorkFilesStayUnderALink(t *testing.T) {
	kit := newUpdateTestKit(t)
	kit.seedRecordWithWorkspaces(t, monitormodels.UpdateStatusPreparing)
	kit.dependencies.WorkspaceRepository = &cleanupFailingWorkspaceRepository{
		UpdateWorkspaceRepository: kit.dependencies.WorkspaceRepository, deleteError: storage.ErrNotInsideStore}

	_, err := kit.service(t).AbortUpdate(kit.ctx)

	var filesLeft *monitorerrors.ErrUpdateFilesLeft
	if !errors.As(err, &filesLeft) || !errors.Is(err, storage.ErrNotInsideStore) {
		t.Fatalf("err = %v, want ErrUpdateFilesLeft keeping the cause", err)
	}
	for _, want := range []string{"recorded as aborted", ".forge/updates/current", "left behind", "remove them yourself"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %q, want %q", err, want)
		}
	}
}
