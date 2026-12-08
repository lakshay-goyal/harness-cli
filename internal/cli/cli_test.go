package cli

import (
	"bytes"
	"strings"
	"testing"

	"harness_cli/internal/app"
	"harness_cli/internal/apperrors"
	"harness_cli/internal/config"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// commandResult is what one CLI run printed and returned.
type commandResult struct {
	exitCode       int
	standardOutput string
	errorOutput    string
}

// runForge runs the CLI against the given app, like a user typing `forge <arguments>`.
func runForge(application *app.App, arguments ...string) commandResult {
	var standardOutput, errorOutput bytes.Buffer
	exitCode := RunWithApp(application, arguments, &standardOutput, &errorOutput)
	return commandResult{exitCode: exitCode, standardOutput: standardOutput.String(), errorOutput: errorOutput.String()}
}

// newTestApp builds the whole App on memory stores and fails the test if it cannot be built (E12).
func newTestApp(t *testing.T) *app.App {
	t.Helper()
	application, err := app.NewAppWithDependencies(config.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the test app: %v", err)
	}
	return application
}

// T35 (R18): root wiring through RunWithApp still works (existing test, kept).
func TestInitThenStatusShowsTheProject(t *testing.T) {
	application := newTestApp(t)

	initResult := runForge(application, "init", "demo", "--goal", "post to X")
	statusResult := runForge(application, "status")

	if initResult.exitCode != apperrors.ExitCodeSuccess {
		t.Fatalf("init failed with %d: %s", initResult.exitCode, initResult.errorOutput)
	}
	if !strings.Contains(statusResult.standardOutput, "Project: demo") {
		t.Errorf("status output is missing the project name:\n%s", statusResult.standardOutput)
	}
	if !strings.Contains(statusResult.standardOutput, "Phase:   intake") {
		t.Errorf("status output is missing the phase:\n%s", statusResult.standardOutput)
	}
}

func TestInitWithInvalidNameExitsWithInvalidInput(t *testing.T) {
	result := runForge(newTestApp(t), "init", "Bad Name")

	if result.exitCode != apperrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code %d, got %d", apperrors.ExitCodeInvalidInput, result.exitCode)
	}
	if !strings.Contains(result.errorOutput, "invalid name") {
		t.Errorf("expected a helpful message, got %q", result.errorOutput)
	}
}

func TestStatusWithoutProjectExitsWithNotFound(t *testing.T) {
	result := runForge(newTestApp(t), "status")

	if result.exitCode != apperrors.ExitCodeNotFound {
		t.Errorf("expected exit code %d, got %d", apperrors.ExitCodeNotFound, result.exitCode)
	}
}

func TestVersionPrintsTheVersion(t *testing.T) {
	result := runForge(newTestApp(t), "version")

	if !strings.HasPrefix(result.standardOutput, "forge ") {
		t.Errorf("unexpected version output: %q", result.standardOutput)
	}
}

// T32 (R18): init built from a service alone creates the project and prints the same line as before.
func TestInitCommandBuiltFromAServiceCreatesTheProject(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	projectService := newTestProjectService(fileStore)

	result := runCommandForTest(t, newInitCommand(projectService), "", "demo", "--goal", "post to X")

	if result.ExitCode != apperrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if result.Stdout != "Created forge project \"demo\" (phase: intake)\n" {
		t.Errorf("unexpected output %q", result.Stdout)
	}
	exists, err := fileStore.FileExists("state.json")
	if err != nil || !exists {
		t.Errorf("expected state.json to be saved, got exists=%v err=%v", exists, err)
	}
}

// T33 (R18): status built from a service alone prints the same four lines; with no project it exits 3.
func TestStatusCommandBuiltFromAServiceShowsTheProject(t *testing.T) {
	t.Run("project exists", func(t *testing.T) {
		projectService := newTestProjectService(storage.NewMemoryFileStore())
		if _, err := projectService.InitProject(requests.InitProjectRequest{Name: "demo", Goal: "post to X"}); err != nil {
			t.Fatalf("init failed: %v", err)
		}

		result := runCommandForTest(t, newStatusCommand(projectService), "")

		// S03 D16: the four lines stay word for word at the top; the phase table follows them (status_command_test.go).
		expectedOutput := "Project: demo\nGoal:    post to X\nPhase:   intake\nCreated: 2026-11-28 09:00 UTC\n"
		if result.ExitCode != apperrors.ExitCodeSuccess || !strings.HasPrefix(result.Stdout, expectedOutput) {
			t.Errorf("expected exit 0 and %q, got exit %d and %q (stderr %q)", expectedOutput, result.ExitCode, result.Stdout, result.Stderr)
		}
	})

	t.Run("no project", func(t *testing.T) {
		projectService := newTestProjectService(storage.NewMemoryFileStore())

		result := runCommandForTest(t, newStatusCommand(projectService), "")

		if result.ExitCode != apperrors.ExitCodeNotFound {
			t.Errorf("expected exit code %d, got %d", apperrors.ExitCodeNotFound, result.ExitCode)
		}
		if !strings.HasPrefix(result.Stderr, "Error: ") {
			t.Errorf("expected an error line, got %q", result.Stderr)
		}
	})
}

// T34 (R17): init writes state.json into the forge store only; the App keeps the project store separately.
func TestInitWritesStateIntoTheForgeStoreNotTheProjectStore(t *testing.T) {
	forgeFileStore := storage.NewMemoryFileStore()
	projectFileStore := storage.NewMemoryFileStore()
	application, err := app.NewAppWithDependencies(config.Config{}, forgeFileStore, projectFileStore, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the test app: %v", err)
	}

	result := runForge(application, "init", "demo")

	if result.exitCode != apperrors.ExitCodeSuccess {
		t.Fatalf("init failed with %d: %s", result.exitCode, result.errorOutput)
	}
	if application.ProjectFileStore != storage.FileStore(projectFileStore) {
		t.Error("expected App.ProjectFileStore to be the second store")
	}
	inForgeStore, forgeError := forgeFileStore.FileExists("state.json")
	if forgeError != nil || !inForgeStore {
		t.Errorf("expected state.json in the forge store, got exists=%v err=%v", inForgeStore, forgeError)
	}
	projectFiles, listError := projectFileStore.ListFiles("")
	if listError != nil || len(projectFiles) != 0 {
		t.Errorf("expected the project store to stay empty, got %q (err %v)", projectFiles, listError)
	}
}

// T02 (R01, R03, R04, E12): the App builds with an empty config and holds every wave 1 service.
func TestNewAppWithDependenciesBuildsEveryWaveOneService(t *testing.T) {
	application, err := app.NewAppWithDependencies(config.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if application.PhaseService == nil || application.IntentService == nil || application.SpecService == nil {
		t.Errorf("a phase, intent or spec service is missing")
	}
	if application.EventLogService == nil || application.ProfileService == nil || application.ToolGateService == nil {
		t.Errorf("an event log, profile or tool gate service is missing")
	}
}

// T03 (R02): the real root command knows every wave 1 sub-command.
func TestRootCommandRegistersIntentAndSpecSubCommands(t *testing.T) {
	rootCommand := NewRootCommand(newTestApp(t))
	testCases := [][]string{
		{"intent", "show"}, {"intent", "validate"}, {"spec", "show"}, {"spec", "validate"}, {"spec", "schema"},
	}

	for _, path := range testCases {
		found, _, err := rootCommand.Find(path)
		if err != nil {
			t.Errorf("%v: %v", path, err)
			continue
		}
		if found.Name() != path[1] || found.Parent().Name() != path[0] {
			t.Errorf("%v resolved to %q under %q", path, found.Name(), found.Parent().Name())
		}
	}
}

// T04 (R01, R02): intent validate works through the whole App.
func TestIntentValidateRunsThroughTheApp(t *testing.T) {
	forgeFileStore := storage.NewMemoryFileStore()
	if err := forgeFileStore.WriteFile("intent.yaml", []byte(testutil.JobSearchIntentYAML)); err != nil {
		t.Fatal(err)
	}
	application, err := app.NewAppWithDependencies(config.Config{}, forgeFileStore, storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatal(err)
	}

	result := runForge(application, "intent", "validate")

	if result.exitCode != apperrors.ExitCodeSuccess {
		t.Fatalf("exit %d: %s", result.exitCode, result.errorOutput)
	}
	if !strings.Contains(result.standardOutput, "Intent contract is valid") {
		t.Errorf("unexpected output %q", result.standardOutput)
	}
}

// T05 (R01, R02): spec validate works through the whole App; without a spec it exits 3.
func TestSpecValidateRunsThroughTheApp(t *testing.T) {
	forgeFileStore := testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml")
	application, err := app.NewAppWithDependencies(config.Config{}, forgeFileStore, storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatal(err)
	}

	validResult := runForge(application, "spec", "validate")
	missingResult := runForge(newTestApp(t), "spec", "validate")

	if validResult.exitCode != apperrors.ExitCodeSuccess {
		t.Errorf("expected exit 0, got %d: %s", validResult.exitCode, validResult.errorOutput)
	}
	if missingResult.exitCode != apperrors.ExitCodeNotFound {
		t.Errorf("expected exit 3 without a spec, got %d", missingResult.exitCode)
	}
}

// T16 (E13): the bare parents print help and exit 0.
func TestBareIntentAndSpecCommandsPrintHelp(t *testing.T) {
	for _, parentName := range []string{"intent", "spec"} {
		result := runForge(newTestApp(t), parentName)

		if result.exitCode != apperrors.ExitCodeSuccess {
			t.Errorf("%s: expected exit 0, got %d: %s", parentName, result.exitCode, result.errorOutput)
		}
		if !strings.Contains(result.standardOutput, "validate") {
			t.Errorf("%s: help should list validate:\n%s", parentName, result.standardOutput)
		}
	}
}

// T17 (E18): building the App never reads the store, so a failing store cannot break `forge version`.
func TestNewAppWithDependenciesDoesNotTouchTheStore(t *testing.T) {
	application, err := app.NewAppWithDependencies(config.Config{}, testutil.FailingFileStore{}, testutil.FailingFileStore{}, testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected the App to build, got %v", err)
	}
	result := runForge(application, "version")
	if result.exitCode != apperrors.ExitCodeSuccess {
		t.Errorf("version should work on a failing store, got %d: %s", result.exitCode, result.errorOutput)
	}
}
