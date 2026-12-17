package deploy_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// pythonEnvironmentPathOf is the python of an export's own environment, as a deploy of that export finds it.
func pythonEnvironmentPathOf(framework string) string {
	return filepath.Join(deployTestProjectDirectory, "exports", framework, ".venv", "bin", "python")
}

// writePythonExportEntry writes exports/<framework>/main.py, so the product's code is there for a live run.
func writePythonExportEntry(t *testing.T, fixture *deployServiceFixture, framework string) {
	t.Helper()

	if err := fixture.projectStore.WriteFile("exports/"+framework+"/main.py", []byte("# python entry\n")); err != nil {
		t.Fatal(err)
	}
}

// deployProgramOf reads the Program field of a run request by name, so a request without that field fails the
// assertion that uses this helper instead of breaking the whole package at compile time. "" when there is none.
func deployProgramOf(request types.NodeRunRequest) string {
	field := reflect.ValueOf(request).FieldByName("Program")
	if !field.IsValid() {
		return ""
	}
	return field.String()
}

// deploymentFileFields reads deploy/deployment.json as plain fields.
func deploymentFileFields(t *testing.T, fixture *deployServiceFixture) map[string]any {
	t.Helper()

	content, err := fixture.forgeMemory.ReadFile("deploy/deployment.json")
	if err != nil {
		t.Fatalf("could not read deployment.json: %v", err)
	}
	fields := map[string]any{}
	if err := json.Unmarshal(content, &fields); err != nil {
		t.Fatalf("deployment.json is not JSON: %v", err)
	}
	return fields
}

// writeDeploymentWithPythonPath saves a canary deployment of a framework, with python_path in the file when
// pythonPath is not blank. The file is written as JSON fields, so an older file without python_path can be tested.
func writeDeploymentWithPythonPath(t *testing.T, fixture *deployServiceFixture, framework string, pythonPath string) {
	t.Helper()

	deployment := fixture.canaryDeployment(t)
	deployment.Framework = framework
	fixture.writeDeployment(t, deployment)
	fields := deploymentFileFields(t, fixture)
	delete(fields, "python_path")
	if pythonPath != "" {
		fields["python_path"] = pythonPath
	}
	content, err := json.Marshal(fields)
	if err != nil {
		t.Fatalf("could not encode the deployment: %v", err)
	}
	if err := fixture.forgeMemory.WriteFile("deploy/deployment.json", content); err != nil {
		t.Fatalf("could not write the deployment: %v", err)
	}
}

// T5 (S01-104, S01-105): a deploy of a CrewAI export hands the environment's python to the scheduler and saves the
// same path in deployment.json. The system python3 is not looked up at all.
func TestDeployOfAPythonExportUsesAndSavesTheEnvironmentPython(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	deployPickFramework(t, fixture, "crewai", "main.py")
	environmentPython := pythonEnvironmentPathOf("crewai")
	fixture.environmentChecker = &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: environmentPython}}

	_, err := fixture.build().Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	if err != nil {
		t.Fatalf("expected the deploy to use the environment python, got %v", err)
	}
	environment := fixture.deployer.installedEntries[0].Environment
	if !deployContains(environment, "FORGE_PYTHON_COMMAND="+environmentPython) {
		t.Errorf("expected FORGE_PYTHON_COMMAND=%s in %q", environmentPython, environment)
	}
	if savedPath := deploymentFileFields(t, fixture)["python_path"]; savedPath != environmentPython {
		t.Errorf("python_path in deployment.json = %v, want %s", savedPath, environmentPython)
	}
	for _, program := range fixture.processRunner.lookPathed {
		if program == "python3" {
			t.Errorf("the system python3 must not be looked up for a python export")
		}
	}
}

// T5 (S01-105): a live run starts the python saved in deployment.json, not the current default.
func TestLiveRunStartsTheSavedPythonNotTheDefault(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	savedPython := pythonEnvironmentPathOf("crewai")
	writeDeploymentWithPythonPath(t, fixture, "crewai", savedPython)
	fixture.clock.now = deployTestMonday
	fixture.pythonRunner.steps = []deployNodeStep{{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")}}

	outcome, err := fixture.build().StartRun(context.Background(), true)

	if err != nil || outcome.Status != deploymodels.RunStatusSucceeded {
		t.Fatalf("expected a succeeded run, got %+v %v", outcome, err)
	}
	if len(fixture.pythonRunner.requests) != 1 || deployProgramOf(fixture.pythonRunner.requests[0]) != savedPython {
		t.Errorf("expected the run to start %s, got requests %+v", savedPython, fixture.pythonRunner.requests)
	}
}

// T5 (S01-105): the scheduled tick of the same deployment starts the saved python too.
func TestScheduledRunStartsTheSavedPython(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	savedPython := pythonEnvironmentPathOf("langgraph")
	writeDeploymentWithPythonPath(t, fixture, "langgraph", savedPython)
	fixture.clock.now = deployTestMonday
	fixture.pythonRunner.steps = []deployNodeStep{{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")}}

	_, err := fixture.build().StartRun(context.Background(), false)

	if err != nil {
		t.Fatalf("expected the scheduled run to finish, got %v", err)
	}
	if len(fixture.pythonRunner.requests) == 0 || deployProgramOf(fixture.pythonRunner.requests[0]) != savedPython {
		t.Errorf("expected the scheduled run to start %s, got %+v", savedPython, fixture.pythonRunner.requests)
	}
}

// writePythonEnvironment puts a python into the product's own environment. Only a finished install has the ready mark.
func writePythonEnvironment(t *testing.T, fixture *deployServiceFixture, isFinished bool) {
	t.Helper()

	paths := []string{"exports/crewai/.venv/bin/python"}
	if isFinished {
		paths = append(paths, "exports/crewai/.venv/forge-ready.txt")
	}
	for _, path := range paths {
		if err := fixture.projectStore.WriteFile(path, []byte("x\n")); err != nil {
			t.Fatal(err)
		}
	}
}

// V09 (S01-105), N2: a deployment.json from before the path was saved runs with the product's own environment when its
// install finished, else with the python on PATH. It never falls back to whatever the runner starts.
func TestRunOfADeploymentWithoutASavedPythonFindsItsPython(t *testing.T) {
	for _, testCase := range []struct {
		name           string
		hasEnvironment bool
		isFinished     bool
		wantProgram    string
	}{
		{name: "with .venv", hasEnvironment: true, isFinished: true, wantProgram: pythonEnvironmentPathOf("crewai")},
		{name: "with a .venv that an update installs right now", hasEnvironment: true, wantProgram: deployTestPythonPath},
		{name: "without .venv", wantProgram: deployTestPythonPath},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			writeDeploymentWithPythonPath(t, fixture, "crewai", "")
			fixture.processRunner.paths["python3"] = deployTestPythonPath
			if testCase.hasEnvironment {
				writePythonEnvironment(t, fixture, testCase.isFinished)
			}
			fixture.clock.now = deployTestMonday
			fixture.pythonRunner.steps = []deployNodeStep{{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")}}

			outcome, err := fixture.build().StartRun(context.Background(), true)

			if err != nil || outcome.Status != deploymodels.RunStatusSucceeded {
				t.Fatalf("expected an older deployment to run, got %+v %v", outcome, err)
			}
			if len(fixture.pythonRunner.requests) != 1 || deployProgramOf(fixture.pythonRunner.requests[0]) != testCase.wantProgram {
				t.Errorf("requests = %+v, want %s", fixture.pythonRunner.requests, testCase.wantProgram)
			}
		})
	}
}

// N2: before an update installs anything, the Python the live product uses now is saved, so the run during the install,
// after a killed update and after --abort starts the same one, whatever the folder of the new packages holds by then.
func TestKeepDeployedPythonSavesWhatTheProductUsesNow(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	writeDeploymentWithPythonPath(t, fixture, "crewai", "")
	writePythonExportEntry(t, fixture, "crewai")
	fixture.processRunner.paths["python3"] = deployTestPythonPath

	keptPython, err := fixture.build().KeepDeployedPython(context.Background())

	if err != nil || keptPython != deployTestPythonPath || deploymentFileFields(t, fixture)["python_path"] != deployTestPythonPath {
		t.Fatalf("kept %q, err = %v, saved %v; want %s saved", keptPython, err, deploymentFileFields(t, fixture)["python_path"], deployTestPythonPath)
	}
	deployRequireLockReleased(t, fixture)

	writePythonEnvironment(t, fixture, true) // the install of the update finished
	fixture.clock.now = deployTestMonday
	fixture.pythonRunner.steps = []deployNodeStep{{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")}}
	if _, err := fixture.build().StartRun(context.Background(), true); err != nil || deployProgramOf(fixture.pythonRunner.requests[0]) != deployTestPythonPath {
		t.Errorf("requests = %+v, err = %v; want the kept Python", fixture.pythonRunner.requests, err)
	}
}

// N2: a saved Python stays, one that cannot run the product is not saved, a product without Python has none, and a run
// that is going on keeps its file while the update still gets the path.
func TestKeepDeployedPythonChangesNothingWithoutNeed(t *testing.T) {
	for _, testCase := range []struct {
		name        string
		framework   string
		savedPython string
		status      string
		isRunning   bool
		wantKept    string
	}{
		{name: "already saved", framework: "crewai", savedPython: "/saved/python", wantKept: "/saved/python"},
		{name: "not ready", framework: "crewai", status: types.ProductEnvironmentNotReady},
		{name: "runs on node", framework: "typescript"},
		{name: "a run is going on", framework: "crewai", isRunning: true, wantKept: deployTestPythonPath},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			writeDeploymentWithPythonPath(t, fixture, testCase.framework, testCase.savedPython)
			if testCase.framework != "typescript" {
				writePythonExportEntry(t, fixture, testCase.framework)
			}
			fixture.processRunner.paths["python3"] = deployTestPythonPath
			if testCase.isRunning {
				fixture.runLock.holder = deployLockHolder("run-1", fixture.clock.currentTime())
			}
			if testCase.status != "" {
				fixture.environmentChecker = &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: testCase.status, Reason: "no mcp"}}
			}
			before := deploymentFileFields(t, fixture)

			keptPython, err := fixture.build().KeepDeployedPython(context.Background())

			if err != nil || keptPython != testCase.wantKept {
				t.Errorf("kept %q, err = %v; want %q", keptPython, err, testCase.wantKept)
			}
			if after := deploymentFileFields(t, fixture); !reflect.DeepEqual(before, after) {
				t.Errorf("deployment.json changed from %v to %v", before, after)
			}
		})
	}
}

// N2: forge update --abort says when the live version cannot run, with the command that repairs it.
func TestDeployedProductWarningSaysWhenTheLiveVersionCannotRun(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		checked types.ProductEnvironment
		want    []string
	}{
		{name: "ready"},
		{name: "not ready", checked: types.ProductEnvironment{Status: types.ProductEnvironmentNotReady, Reason: "the install never finished"}, want: []string{"the live version cannot run now (the install never finished)", "forge update --reinstall"}},
		{name: "only the notice", checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady, Warning: "mcp is not installed"}, want: []string{"mcp is not installed. To repair it", "forge update --reinstall"}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			writeDeploymentWithPythonPath(t, fixture, "crewai", "/saved/python")
			fixture.environmentChecker = &testutil.FakeProductEnvironmentService{Checked: testCase.checked}

			warning := fixture.build().DeployedProductWarning(context.Background())

			if len(testCase.want) == 0 && warning != "" {
				t.Errorf("warning = %q, want none", warning)
			}
			for _, want := range testCase.want {
				if !strings.Contains(warning, want) {
					t.Errorf("warning = %q, want %q in it", warning, want)
				}
			}
		})
	}
}

// N3, D101: a package that only the notice of a failed run needs does not stop a live run. Its outcome carries the
// warning.
func TestLiveRunWithoutTheNoticePackageRunsWithAWarning(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	writeDeploymentWithPythonPath(t, fixture, "crewai", "/outside/python")
	fixture.environmentChecker = &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: "/outside/python", Warning: "mcp is not installed"}}
	fixture.clock.now = deployTestMonday
	fixture.pythonRunner.steps = []deployNodeStep{{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")}}

	outcome, err := fixture.build().StartRun(context.Background(), true)

	if err != nil || outcome.Status != deploymodels.RunStatusSucceeded || len(fixture.pythonRunner.requests) != 1 {
		t.Fatalf("outcome = %+v, err = %v; want the run to succeed", outcome, err)
	}
	if !strings.Contains(outcome.Warning, "mcp is not installed") || !strings.Contains(outcome.Warning, "forge update --reinstall") {
		t.Errorf("warning = %q, want the package and the repair command", outcome.Warning)
	}
}

// D85, V02: a live run asks the same check as a build. A product that is not ready never starts; the run is saved as
// failed with the reason and the command that repairs it.
func TestLiveRunOfAProductThatIsNotReadyFailsWithTheReason(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	writeDeploymentWithPythonPath(t, fixture, "crewai", pythonEnvironmentPathOf("crewai"))
	checker := &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentNotReady, Reason: "pydantic is not installed"}}
	fixture.environmentChecker = checker
	fixture.clock.now = deployTestMonday

	_, err := fixture.build().StartRun(context.Background(), true)

	if err == nil || !strings.Contains(err.Error(), "pydantic is not installed") || !strings.Contains(err.Error(), "forge update --reinstall") {
		t.Errorf("err = %v, want the reason and the repair command", err)
	}
	if len(fixture.pythonRunner.requests) != 0 {
		t.Errorf("started %+v, want nothing started", fixture.pythonRunner.requests)
	}
	entries := fixture.indexEntries(t)
	if len(entries) != 1 || entries[0].Status != deploymodels.RunStatusFailed {
		t.Errorf("run index = %+v, want one failed run", entries)
	}
	if len(checker.CheckRequests) != 1 || checker.CheckRequests[0] != (types.ProductEnvironmentRequest{Framework: "crewai", DeployedPython: pythonEnvironmentPathOf("crewai")}) {
		t.Errorf("asked %+v, want the deployed python checked once", checker.CheckRequests)
	}
	deployRequireLockReleased(t, fixture)
}

// V12, D87: CrewAI writes its own files inside the project, for every live run.
func TestLiveRunKeepsCrewAIFilesInTheProject(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	writeDeploymentWithPythonPath(t, fixture, "crewai", pythonEnvironmentPathOf("crewai"))
	fixture.clock.now = deployTestMonday
	fixture.pythonRunner.steps = []deployNodeStep{{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")}}

	if _, err := fixture.build().StartRun(context.Background(), true); err != nil {
		t.Fatal(err)
	}

	wantEntry := "CREWAI_STORAGE_DIR=" + filepath.Join(deployTestProjectDirectory, "exports", "crewai", ".crewai")
	if !deployContains(fixture.pythonRunner.requests[0].Environment, wantEntry) {
		t.Errorf("environment = %q, want %s", fixture.pythonRunner.requests[0].Environment, wantEntry)
	}
}

// V01, D76: the version that ran before comes back with its own Python whatever the check says. The answer is only a
// warning with the one repair command.
func TestRestoreDeploysTheOldPythonEvenWhenItCannotRun(t *testing.T) {
	savedPython := pythonEnvironmentPathOf("crewai")
	for _, testCase := range []struct {
		name        string
		checker     *testutil.FakeProductEnvironmentService
		wantWarning string
	}{
		{name: "ready", checker: &testutil.FakeProductEnvironmentService{}},
		{name: "not ready", wantWarning: "its packages are not installed", checker: &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentNotAllowed, Reason: "its packages are not installed"}}},
		{name: "the check fails", wantWarning: "disk is gone", checker: &testutil.FakeProductEnvironmentService{CheckError: errors.New("disk is gone")}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			deployPickFramework(t, fixture, "crewai", "main.py")
			fixture.environmentChecker = testCase.checker

			restored, err := fixture.build().RestoreDeployment(context.Background(),
				types.RestoreDeploymentRequest{Target: deploymodels.DeployTargetLocalCron, Framework: "crewai", PythonPath: savedPython})

			if err != nil || restored.Deployment.PythonPath != savedPython || len(fixture.deployer.installedEntries) != 1 {
				t.Fatalf("restored = %+v, err = %v; want the old version scheduled with %s", restored, err, savedPython)
			}
			if testCase.wantWarning == "" && restored.Warning != "" {
				t.Errorf("warning = %q, want none", restored.Warning)
			}
			if testCase.wantWarning != "" && (!strings.Contains(restored.Warning, testCase.wantWarning) || !strings.Contains(restored.Warning, "forge update --reinstall")) {
				t.Errorf("warning = %q, want %q and the repair command", restored.Warning, testCase.wantWarning)
			}
		})
	}
}

// T5 (S01-103, S01-149): the run's child process gets neither PYTHONPATH nor VIRTUAL_ENV from the user's shell.
func TestPythonRunGetsNeitherPythonPathNorVirtualEnv(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	writeDeploymentWithPythonPath(t, fixture, "crewai", pythonEnvironmentPathOf("crewai"))
	fixture.clock.now = deployTestMonday
	fixture.pythonRunner.steps = []deployNodeStep{{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")}}
	fixture.settings.BaseEnvironment = []string{"PATH=/usr/bin", "PYTHONPATH=/users/stuff", "VIRTUAL_ENV=/users/venv", "X_API_TOKEN=token"}

	_, err := fixture.build().StartRun(context.Background(), true)

	if err != nil {
		t.Fatalf("expected the run to finish, got %v", err)
	}
	for _, entry := range fixture.pythonRunner.requests[0].Environment {
		if strings.HasPrefix(entry, "PYTHONPATH=") || strings.HasPrefix(entry, "VIRTUAL_ENV=") {
			t.Errorf("the run must not get %q", entry)
		}
	}
}

// Behaviour 5: a product whose packages are not ready cannot run, so deploy says what is missing instead of installing
// a schedule whose every run fails.
func TestDeployOfAProductThatIsNotReadySaysWhy(t *testing.T) {
	for _, framework := range []string{"crewai", "langgraph", "python"} {
		for _, status := range []string{types.ProductEnvironmentNotReady, types.ProductEnvironmentNotAllowed} {
			t.Run(framework+" "+status, func(t *testing.T) {
				fixture := newDeployServiceFixture(t)
				deployPickFramework(t, fixture, framework, "main.py")
				fixture.processRunner.paths["python3"] = deployTestPythonPath
				fixture.environmentChecker = &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: status, Reason: "mcp is not installed"}}

				_, err := fixture.build().Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

				var notInstalledError *deployerrors.ErrFrameworkExportNotInstalled
				if !errors.As(err, &notInstalledError) || !strings.Contains(err.Error(), "mcp is not installed") {
					t.Errorf("err = %v, want it to name the missing package", err)
				}
				if len(fixture.deployer.installedEntries) != 0 {
					t.Errorf("expected no scheduler entry")
				}
			})
		}
	}
}

// A forced Python that does not fit stops a deploy with the error of the check (D86), and plain python without packages
// deploys with the Python the check found.
func TestDeployUsesTheAnswerOfTheCheck(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	deployPickFramework(t, fixture, "python", "main.py")
	checkError := errors.New("stand-in for ErrFrameworkRuntimeMissing")
	fixture.environmentChecker = &testutil.FakeProductEnvironmentService{CheckError: checkError}
	if _, err := fixture.build().Deploy(context.Background(), deploymodels.DeployTargetLocalCron); !errors.Is(err, checkError) {
		t.Errorf("err = %v, want the check's error", err)
	}

	fixture.environmentChecker = &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: deployTestPythonPath}}
	deployment, err := fixture.build().Deploy(context.Background(), deploymodels.DeployTargetLocalCron)
	if err != nil || deployment.PythonPath != deployTestPythonPath {
		t.Errorf("deployment = %+v, err = %v; want the Python of the check saved", deployment, err)
	}
}

// A deleted environment fails the run with python, not node, in its error.
func TestRunWhoseSavedPythonIsGoneNamesPython(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	writeDeploymentWithPythonPath(t, fixture, "crewai", pythonEnvironmentPathOf("crewai"))
	fixture.clock.now = deployTestMonday
	fixture.pythonRunner.steps = []deployNodeStep{{err: errors.New("no such file or directory")}}

	_, err := fixture.build().StartRun(context.Background(), true)

	var dependencyError *deployerrors.ErrDeployDependencyUnavailable
	if !errors.As(err, &dependencyError) || !strings.Contains(err.Error(), `"python" is unavailable: cannot be started`) {
		t.Errorf("err = %v, want python cannot be started", err)
	}
}

// newWaitingPythonRunFixture is a CrewAI product whose run waits for an answer, and whose Python broke meanwhile.
func newWaitingPythonRunFixture(t *testing.T) *deployServiceFixture {
	t.Helper()

	fixture := deployWaitingRunFixture(t)
	writeDeploymentWithPythonPath(t, fixture, "crewai", pythonEnvironmentPathOf("crewai"))
	fixture.environmentChecker = &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentNotReady, Reason: "pydantic is not installed"}}
	fixture.clock.now = deployTestMonday
	return fixture
}

// F12: a reject needs no working Python. The answer is saved, and the person reads that the product cannot go on after
// it and what repairs it.
func TestARejectIsSavedWhenThePythonIsBroken(t *testing.T) {
	fixture := newWaitingPythonRunFixture(t)
	decision := deployApproveDecision()
	decision.Decision = deploymodels.ApprovalStatusRejected
	decision.Reason = "bad tone"

	outcome, err := fixture.build().DecideRun(context.Background(), decision)

	if err != nil || outcome.Status != deploymodels.RunStatusFailed {
		t.Fatalf("outcome = %+v, err = %v; want the rejected run ended", outcome, err)
	}
	if entry := fixture.approvalEntry(t, deployTestRunID, "approve"); entry.Status != deploymodels.ApprovalStatusRejected || entry.Reason != "bad tone" {
		t.Errorf("approval = %+v, want the saved reject with its reason", entry)
	}
	for _, want := range []string{"the reject is saved", "pydantic is not installed", "forge update --reinstall"} {
		if !strings.Contains(outcome.Warning, want) {
			t.Errorf("warning = %q, want %q in it", outcome.Warning, want)
		}
	}
	if len(fixture.pythonRunner.requests) != 0 {
		t.Errorf("started %+v, want nothing started", fixture.pythonRunner.requests)
	}
	if entries := fixture.indexEntries(t); entries[len(entries)-1].Status != deploymodels.RunStatusFailed {
		t.Errorf("run index = %+v, want the run ended as failed", entries)
	}
	deployRequireLockReleased(t, fixture)
}

// F12: an approval starts the product, so it is still refused before it is saved.
func TestAnApprovalIsRefusedWhenThePythonIsBroken(t *testing.T) {
	fixture := newWaitingPythonRunFixture(t)

	_, err := fixture.build().DecideRun(context.Background(), deployApproveDecision())

	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable || !strings.Contains(err.Error(), "forge update --reinstall") {
		t.Errorf("err = %v, want exit 9 and the repair", err)
	}
	if entry := fixture.approvalEntry(t, deployTestRunID, "approve"); entry.Status != deploymodels.ApprovalStatusPending {
		t.Errorf("approval = %+v, want it still pending", entry)
	}
}

// F16: a FORGE_PYTHON_COMMAND that is relative to the current folder is kept with its full path, because the scheduler
// starts the product from another folder.
func TestKeepDeployedPythonSavesAFullPath(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	writeDeploymentWithPythonPath(t, fixture, "crewai", "")
	writePythonExportEntry(t, fixture, "crewai")
	fixture.processRunner.paths["python3"] = "./env/bin/python"
	wantPath, err := filepath.Abs("env/bin/python")
	if err != nil {
		t.Fatal(err)
	}

	keptPython, err := fixture.build().KeepDeployedPython(context.Background())

	if err != nil || keptPython != wantPath {
		t.Errorf("kept %q, err = %v; want %s", keptPython, err, wantPath)
	}
}

// V1: a link above exports/<framework> may have taken the product's code with it. Keeping the Python refuses when
// main.py is gone, so --reinstall cannot say the next run can start.
func TestKeepDeployedPythonRefusesWhenTheProductCodeIsGone(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	writeDeploymentWithPythonPath(t, fixture, "crewai", "/saved/python")

	_, err := fixture.build().KeepDeployedPython(context.Background())

	var notFound *deployerrors.ErrFrameworkExportNotFound
	if !errors.As(err, &notFound) || !strings.Contains(err.Error(), "exports/crewai/main.py") || !strings.Contains(err.Error(), "forge build") {
		t.Errorf("err = %v, want ErrFrameworkExportNotFound naming main.py and forge build", err)
	}
}
