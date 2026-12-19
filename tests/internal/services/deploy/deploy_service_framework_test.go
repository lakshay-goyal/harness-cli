package deploy_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	deploy "harness_cli/internal/services/deploy"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// deployTestPythonPath is where the fake python lives.
const deployTestPythonPath = "/usr/local/bin/python3"

// deployPickFramework makes the fixture's intent pick the framework and writes the export's entry file.
func deployPickFramework(t *testing.T, fixture *deployServiceFixture, framework string, entryFile string) {
	t.Helper()

	fixture.intentService.intent.Assumptions = append(fixture.intentService.intent.Assumptions,
		intakemodels.Assumption{Slot: intakemodels.FrameworkSlot, Value: framework})
	if entryFile == "" {
		return
	}
	if err := fixture.projectStore.WriteFile("exports/"+framework+"/"+entryFile, []byte("# entry\n")); err != nil {
		t.Fatalf("could not write the export entry: %v", err)
	}
}

func TestDeployOfAPythonExportSavesTheFrameworkAndHandsPythonToTheScheduler(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	deployPickFramework(t, fixture, "langgraph", "main.py")
	fixture.environmentChecker = &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: deployTestPythonPath}}
	deployService := fixture.build()

	deployment, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if deployment.Framework != "langgraph" || fixture.savedDeployment(t).Framework != "langgraph" {
		t.Errorf("expected framework langgraph saved, got %q", deployment.Framework)
	}
	expectedEnvironment := []string{
		"FORGE_DIR=" + deployTestForgeDirectory,
		"FORGE_INTERNAL_COMMANDS=1",
		"FORGE_NODE_COMMAND=" + deployTestNodePath,
		"FORGE_PROJECT_DIR=" + deployTestProjectDirectory,
		"FORGE_PYTHON_COMMAND=" + deployTestPythonPath,
		"PATH=/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin",
	}
	if environment := fixture.deployer.installedEntries[0].Environment; !reflect.DeepEqual(environment, expectedEnvironment) {
		t.Errorf("expected environment %q, got %q", expectedEnvironment, environment)
	}
}

func TestDeployOfTypeScriptKeepsTheFrameworkEmpty(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	deployPickFramework(t, fixture, "typescript", "")
	deployService := fixture.build()

	deployment, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if deployment.Framework != "" {
		t.Errorf("expected no framework saved for typescript, got %q", deployment.Framework)
	}
	deployRequireExpectedEntry(t, fixture.deployer.installedEntries[0])
}

func TestDeployRefusesAMissingExportOrPython(t *testing.T) {
	testCases := []struct {
		name         string
		framework    string
		entryFile    string
		pythonPath   string
		wantExitCode int
	}{
		{name: "python export missing", framework: "python", entryFile: "", pythonPath: deployTestPythonPath, wantExitCode: sharederrors.ExitCodeNotFound},
		{name: "agent sdk export missing", framework: "agent-sdk", entryFile: "", wantExitCode: sharederrors.ExitCodeNotFound},
		{name: "no Python that fits", framework: "crewai", entryFile: "main.py", pythonPath: "", wantExitCode: sharederrors.ExitCodeDependencyUnavailable},
		{name: "agent sdk packages not installed", framework: "agent-sdk", entryFile: "src/main.ts", wantExitCode: sharederrors.ExitCodeDependencyUnavailable},
		{name: "framework hand-edited to one Forge cannot run", framework: "cobol", entryFile: "", wantExitCode: sharederrors.ExitCodeInvalidInput},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			deployPickFramework(t, fixture, testCase.framework, testCase.entryFile)
			checker := &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: testCase.pythonPath}}
			if testCase.pythonPath == "" {
				checker.CheckError = sharederrors.NewErrFrameworkRuntimeMissing(testCase.framework, "no Python was found", "install Python 3.12")
			}
			fixture.environmentChecker = checker
			deployService := fixture.build()

			_, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

			if sharederrors.ExitCodeFor(err) != testCase.wantExitCode {
				t.Errorf("expected exit %d, got %v", testCase.wantExitCode, err)
			}
			if len(fixture.deployer.installedEntries) != 0 {
				t.Errorf("expected nothing installed")
			}
			var missingExport *deployerrors.ErrFrameworkExportNotFound
			if testCase.wantExitCode == sharederrors.ExitCodeNotFound && !errors.As(err, &missingExport) {
				t.Errorf("expected ErrFrameworkExportNotFound, got %v", err)
			}
			var notInstalled *deployerrors.ErrFrameworkExportNotInstalled
			if testCase.framework == "agent-sdk" && testCase.entryFile != "" && !errors.As(err, &notInstalled) {
				t.Errorf("expected ErrFrameworkExportNotInstalled, got %v", err)
			}
		})
	}
}

func TestStartRunStartsThePickedFrameworksProject(t *testing.T) {
	testCases := []struct {
		name          string
		framework     string
		wantPython    bool
		wantDirectory string
		wantArguments []string
	}{
		{name: "typescript", framework: "", wantDirectory: deployTestProjectDirectory, wantArguments: []string{"src/main.ts", "--run-once", "--run-id", deployMondayRunID}},
		{name: "agent sdk", framework: "agent-sdk", wantDirectory: deployTestProjectDirectory + "/exports/agent-sdk", wantArguments: []string{"src/main.ts", "--run-once", "--run-id", deployMondayRunID}},
		{name: "python", framework: "python", wantPython: true, wantDirectory: deployTestProjectDirectory + "/exports/python", wantArguments: []string{"main.py", "--run-once", "--run-id", deployMondayRunID}},
		{name: "crewai", framework: "crewai", wantPython: true, wantDirectory: deployTestProjectDirectory + "/exports/crewai", wantArguments: []string{"main.py", "--run-once", "--run-id", deployMondayRunID}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			deployment := fixture.canaryDeployment(t)
			deployment.Framework = testCase.framework
			fixture.writeDeployment(t, deployment)
			fixture.clock.now = deployTestMonday
			step := deployNodeStep{exitCode: 0, stdout: deploySummaryLine(deploymodels.RunStatusSucceeded, "", "")}
			fixture.nodeRunner.steps = []deployNodeStep{step}
			fixture.pythonRunner.steps = []deployNodeStep{step}
			deployService := fixture.build()

			outcome, err := deployService.StartRun(context.Background(), true)

			if err != nil || outcome.Status != deploymodels.RunStatusSucceeded {
				t.Fatalf("expected a succeeded run, got %+v %v", outcome, err)
			}
			usedRunner, unusedRunner := fixture.nodeRunner, fixture.pythonRunner
			if testCase.wantPython {
				usedRunner, unusedRunner = fixture.pythonRunner, fixture.nodeRunner
			}
			if len(usedRunner.requests) != 1 || len(unusedRunner.requests) != 0 {
				t.Fatalf("expected one run on the right program, got %d and %d", len(usedRunner.requests), len(unusedRunner.requests))
			}
			request := usedRunner.requests[0]
			if request.Directory != testCase.wantDirectory || !reflect.DeepEqual(request.Arguments, testCase.wantArguments) {
				t.Errorf("expected %q %q, got %q %q", testCase.wantDirectory, testCase.wantArguments, request.Directory, request.Arguments)
			}
			if !deployContains(request.Environment, "FORGE_DIR="+deployTestForgeDirectory) {
				t.Errorf("expected FORGE_DIR in the run environment, got %q", request.Environment)
			}
			if deployContains(request.Environment, "FORGE_PROJECT_DIR="+deployTestProjectDirectory) != testCase.wantPython {
				t.Errorf("expected FORGE_PROJECT_DIR only for a python export run, got %q", request.Environment)
			}
		})
	}
}

// Review F04: an agent-sdk export with its packages installed deploys, and its runs start in exports/agent-sdk.
func TestDeployOfAnInstalledAgentSDKExportSavesTheFramework(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	deployPickFramework(t, fixture, "agent-sdk", "src/main.ts")
	if err := fixture.projectStore.WriteFile("exports/agent-sdk/node_modules/@anthropic-ai/claude-agent-sdk/package.json", []byte("{}\n")); err != nil {
		t.Fatalf("could not write the package manifest: %v", err)
	}
	deployService := fixture.build()

	deployment, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	if err != nil {
		t.Fatalf("expected the deploy to pass, got %v", err)
	}
	if deployment.Framework != "agent-sdk" || len(fixture.deployer.installedEntries) != 1 {
		t.Errorf("expected one entry for the agent-sdk framework, got %q and %d entries", deployment.Framework, len(fixture.deployer.installedEntries))
	}
}

// Review F07: python and node in one folder put that folder on PATH once.
func TestSchedulerSearchPathNamesAFolderOnce(t *testing.T) {
	testCases := []struct {
		name    string
		project types.RunnableProject
		want    string
	}{
		{name: "node only", project: types.RunnableProject{NodePath: "/opt/homebrew/bin/node"}, want: "/opt/homebrew/bin:/usr/bin:/bin"},
		{name: "python in another folder", project: types.RunnableProject{NodePath: "/opt/homebrew/bin/node", PythonPath: "/usr/local/bin/python3"}, want: "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin"},
		{name: "python next to node", project: types.RunnableProject{NodePath: "/opt/homebrew/bin/node", PythonPath: "/opt/homebrew/bin/python3"}, want: "/opt/homebrew/bin:/usr/bin:/bin"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			searchPath := deploy.SchedulerSearchPath(testCase.project)

			if searchPath != testCase.want {
				t.Errorf("expected %q, got %q", testCase.want, searchPath)
			}
		})
	}
}

// T5/MAJOR S01-109: an unknown framework refuses a live run with its typed error and never falls back to node src/main.ts.
func TestStartRunRefusesAnUnknownFrameworkWithoutFallingBackToTypeScript(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	deployment := fixture.canaryDeployment(t)
	deployment.Framework = "cobol"
	fixture.writeDeployment(t, deployment)
	fixture.clock.now = deployTestMonday
	deployService := fixture.build()

	_, err := deployService.StartRun(context.Background(), true)

	var unknownFramework *sharederrors.ErrUnknownFramework
	if !errors.As(err, &unknownFramework) {
		t.Fatalf("expected ErrUnknownFramework, got %v", err)
	}
	if len(fixture.nodeRunner.requests) != 0 || len(fixture.pythonRunner.requests) != 0 {
		t.Errorf("expected no program started on an unknown framework, got %d node and %d python requests", len(fixture.nodeRunner.requests), len(fixture.pythonRunner.requests))
	}
}

// Slice 19 (S01-113): deploying n8n no longer starts the TypeScript project: n8n runs inside n8n after the user
// activates it, so local deploy refuses with its typed error and installs nothing.
func TestDeployOfN8nRefusesLocalSchedulerAndNeedsNoTypeScriptProject(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	deployPickFramework(t, fixture, "n8n", "workflow.json")
	if err := fixture.projectStore.DeleteFile(verifymodels.CompiledEntryFile); err != nil {
		t.Fatalf("could not delete src/main.ts: %v", err)
	}
	deployService := fixture.build()

	_, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	var n8nError *deployerrors.ErrN8nRunsInN8n
	if !errors.As(err, &n8nError) {
		t.Fatalf("expected ErrN8nRunsInN8n, got %v", err)
	}
	deployRequireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
	deployRequireNothingInstalled(t, fixture)
}

// Slice 19: an old n8n deployment does not start node src/main.ts either.
func TestStartRunOfN8nRefusesToStartTypeScript(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	deployment := fixture.canaryDeployment(t)
	deployment.Framework = "n8n"
	fixture.writeDeployment(t, deployment)
	fixture.clock.now = deployTestMonday
	deployService := fixture.build()

	_, err := deployService.StartRun(context.Background(), true)

	var n8nError *deployerrors.ErrN8nRunsInN8n
	if !errors.As(err, &n8nError) {
		t.Fatalf("expected ErrN8nRunsInN8n, got %v", err)
	}
	if len(fixture.nodeRunner.requests) != 0 || len(fixture.pythonRunner.requests) != 0 {
		t.Errorf("expected no program started for n8n, got %d node and %d python requests", len(fixture.nodeRunner.requests), len(fixture.pythonRunner.requests))
	}
}
