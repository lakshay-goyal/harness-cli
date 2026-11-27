package cli

import (
	"bytes"
	"strings"
	"testing"

	"harness_cli/internal/app"
	"harness_cli/internal/apperrors"
	"harness_cli/internal/config"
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
	return app.NewAppWithDependencies(config.Config{}, storage.NewMemoryFileStore(), testutil.DiscardLogger())
}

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
