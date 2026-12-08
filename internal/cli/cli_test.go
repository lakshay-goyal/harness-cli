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

func newTestApp() *app.App {
	return app.NewAppWithDependencies(config.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())
}

// T35 (R18): root wiring through RunWithApp still works (existing test, kept).
func TestInitThenStatusShowsTheProject(t *testing.T) {
	application := newTestApp()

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
	result := runForge(newTestApp(), "init", "Bad Name")

	if result.exitCode != apperrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code %d, got %d", apperrors.ExitCodeInvalidInput, result.exitCode)
	}
	if !strings.Contains(result.errorOutput, "invalid name") {
		t.Errorf("expected a helpful message, got %q", result.errorOutput)
	}
}

func TestStatusWithoutProjectExitsWithNotFound(t *testing.T) {
	result := runForge(newTestApp(), "status")

	if result.exitCode != apperrors.ExitCodeNotFound {
		t.Errorf("expected exit code %d, got %d", apperrors.ExitCodeNotFound, result.exitCode)
	}
}

func TestVersionPrintsTheVersion(t *testing.T) {
	result := runForge(newTestApp(), "version")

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
	application := app.NewAppWithDependencies(config.Config{}, forgeFileStore, projectFileStore, testutil.DiscardLogger())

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
