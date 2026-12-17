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
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// pythonEnvironmentPathOf is the python of an export's own environment, as a deploy of that export finds it.
func pythonEnvironmentPathOf(framework string) string {
	return filepath.Join(deployTestProjectDirectory, "exports", framework, ".venv", "bin", "python")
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

// V09 (S01-105): a deployment.json from before the path was saved runs with the product's own environment when there is
// one, else with the python on PATH. It never falls back to whatever the runner starts.
func TestRunOfADeploymentWithoutASavedPythonFindsItsPython(t *testing.T) {
	for _, testCase := range []struct {
		name           string
		hasEnvironment bool
		wantProgram    string
	}{
		{name: "with .venv", hasEnvironment: true, wantProgram: pythonEnvironmentPathOf("crewai")},
		{name: "without .venv", wantProgram: deployTestPythonPath},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			writeDeploymentWithPythonPath(t, fixture, "crewai", "")
			fixture.processRunner.paths["python3"] = deployTestPythonPath
			if testCase.hasEnvironment {
				if err := fixture.projectStore.WriteFile("exports/crewai/.venv/bin/python", []byte("#!python\n")); err != nil {
					t.Fatal(err)
				}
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
