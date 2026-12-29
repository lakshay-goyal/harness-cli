package app_test

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	app "harness_cli/internal/app"
	"harness_cli/internal/logger"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// OB-5: all projects write to one session log, so every line names its run and its project folder. The name is forge_run,
// because many services already log their own run_id, for example the run of a design.
func TestEveryLogLineNamesTheRunAndTheProjectFolder(t *testing.T) {
	// A made-up folder: the folder name of t.TempDir is so random that the logger hides it like a key.
	projectDirectory := "/forge-test/news-digest"
	logOutput := &bytes.Buffer{}
	application, err := app.NewAppWithLogWriter(types.Config{ForgeDirectory: filepath.Join(projectDirectory, ".forge"),
		ProjectDirectory: projectDirectory, LogLevel: "warn"}, logOutput)
	if err != nil {
		t.Fatalf("could not build the application: %v", err)
	}

	application.Logger.Warn("something went wrong", "run_id", "run-of-a-design")

	logLine := logOutput.String()
	if strings.Count(logLine, " run_id=") != 1 {
		t.Errorf("expected only the run_id of the service in %q", logLine)
	}
	if application.EventRunID == "" || !strings.Contains(logLine, "forge_run="+application.EventRunID) {
		t.Errorf("expected forge_run=%s in %q", application.EventRunID, logLine)
	}
	if !strings.Contains(logLine, "project="+projectDirectory) {
		t.Errorf("expected project=%s in %q", projectDirectory, logLine)
	}
}

// OB-5: an update candidate logs through the live project's logger, so its lines name the live run and folder once.
func TestACandidateKeepsTheRunAndTheFolderOfTheLiveProject(t *testing.T) {
	liveProjectDirectory := t.TempDir()
	logOutput := &bytes.Buffer{}
	live, err := app.NewApplication(types.Config{ProjectDirectory: liveProjectDirectory}, storage.NewMemoryFileStore(),
		storage.NewMemoryFileStore(), logger.NewWithWriter(logOutput, "warn"), nil, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the live application: %v", err)
	}
	liveAdapters := &types.AgentAdapters{ProcessRunner: live.ProcessRunner, CoreAdapter: live.CoreAdapter,
		JudgeAdapter: live.JudgeAdapter, LoginService: live.LoginService}
	candidate, err := app.NewApplication(types.Config{ProjectDirectory: t.TempDir()}, storage.NewMemoryFileStore(),
		storage.NewMemoryFileStore(), live.Logger, liveAdapters, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the candidate application: %v", err)
	}
	logOutput.Reset()

	candidate.Logger.Warn("something went wrong")

	logLine := logOutput.String()
	if strings.Count(logLine, "forge_run=") != 1 || !strings.Contains(logLine, "forge_run="+live.EventRunID) {
		t.Errorf("expected only the live run id %s in %q", live.EventRunID, logLine)
	}
	if strings.Count(logLine, "project=") != 1 || !strings.Contains(logLine, "project="+liveProjectDirectory) {
		t.Errorf("expected only the live project folder in %q", logLine)
	}
}
