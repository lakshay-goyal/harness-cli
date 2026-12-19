package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	cli "harness_cli/internal/cli"
	"harness_cli/internal/types"

	"github.com/spf13/cobra"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/app"
	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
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
	exitCode := cli.RunWithApp(application, arguments, &standardOutput, &errorOutput)
	return commandResult{exitCode: exitCode, standardOutput: standardOutput.String(), errorOutput: errorOutput.String()}
}

// newTestApp builds the whole App on memory stores, with a temporary project folder (004 D26), and fails the test if it cannot be built (E12).
func newTestApp(t *testing.T) *app.App {
	t.Helper()
	application, err := app.NewAppWithDependencies(types.Config{ProjectDirectory: t.TempDir()}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())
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

	if initResult.exitCode != sharederrors.ExitCodeSuccess {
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

	if result.exitCode != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, result.exitCode)
	}
	if !strings.Contains(result.errorOutput, "invalid name") {
		t.Errorf("expected a helpful message, got %q", result.errorOutput)
	}
}

func TestStatusWithoutProjectExitsWithNotFound(t *testing.T) {
	result := runForge(newTestApp(t), "status")

	if result.exitCode != sharederrors.ExitCodeNotFound {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeNotFound, result.exitCode)
	}
}

func TestVersionPrintsTheVersion(t *testing.T) {
	result := runForge(newTestApp(t), "version")

	if !strings.HasPrefix(result.standardOutput, "forge ") {
		t.Errorf("unexpected version output: %q", result.standardOutput)
	}
}

// T32 (R18) and T16 (004 R10): init built from a service alone creates the project and prints the three lines.
func TestInitCommandBuiltFromAServiceCreatesTheProject(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	projectService := newTestProjectService(fileStore)

	result := clitest.RunCommand(t, sharedcommands.NewInitCommand(projectService), "", "demo", "--goal", "post to X")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	expectedStdout := "Created forge project \"demo\" (phase: intake)\nGit: already inside a repository, left alone\nFORGE.md: written (15 lines)\n"
	if result.Stdout != expectedStdout {
		t.Errorf("expected output %q, got %q", expectedStdout, result.Stdout)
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
		if _, err := projectService.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo", Goal: "post to X"}); err != nil {
			t.Fatalf("init failed: %v", err)
		}

		result := clitest.RunCommand(t, sharedcommands.NewStatusCommand(projectService), "")

		// S03 D16: the four lines stay word for word at the top; the phase table follows them (status_command_test.go).
		expectedOutput := "Project: demo\nGoal:    post to X\nPhase:   intake\nCreated: 2026-11-28 09:00 UTC\n"
		if result.ExitCode != sharederrors.ExitCodeSuccess || !strings.HasPrefix(result.Stdout, expectedOutput) {
			t.Errorf("expected exit 0 and %q, got exit %d and %q (stderr %q)", expectedOutput, result.ExitCode, result.Stdout, result.Stderr)
		}
	})

	t.Run("no project", func(t *testing.T) {
		projectService := newTestProjectService(storage.NewMemoryFileStore())

		result := clitest.RunCommand(t, sharedcommands.NewStatusCommand(projectService), "")

		if result.ExitCode != sharederrors.ExitCodeNotFound {
			t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeNotFound, result.ExitCode)
		}
		if !strings.HasPrefix(result.Stderr, "Error: ") {
			t.Errorf("expected an error line, got %q", result.Stderr)
		}
	})
}

// T34 (R17) and T17 (004 R04, R01): init writes state.json into the forge store and FORGE.md into the project store.
func TestInitWritesStateIntoTheForgeStoreNotTheProjectStore(t *testing.T) {
	temporaryFolder := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(temporaryFolder))
	forgeFileStore := storage.NewMemoryFileStore()
	projectFileStore := storage.NewMemoryFileStore()
	testConfig := types.Config{ForgeDirectory: filepath.Join(temporaryFolder, ".forge"), ProjectDirectory: temporaryFolder}
	application, err := app.NewAppWithDependencies(testConfig, forgeFileStore, projectFileStore, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the test app: %v", err)
	}

	result := runForge(application, "init", "demo")

	if result.exitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("init failed with %d: %s", result.exitCode, result.errorOutput)
	}
	if application.ProjectFileStore != types.FileStore(projectFileStore) {
		t.Error("expected App.ProjectFileStore to be the second store")
	}
	if application.ForgeIndexService == nil {
		t.Error("expected App.ForgeIndexService to be built")
	}
	inForgeStore, forgeError := forgeFileStore.FileExists("state.json")
	if forgeError != nil || !inForgeStore {
		t.Errorf("expected state.json in the forge store, got exists=%v err=%v", inForgeStore, forgeError)
	}
	projectFiles, listError := projectFileStore.ListFiles("")
	if listError != nil || len(projectFiles) != 1 || projectFiles[0] != "FORGE.md" {
		t.Fatalf("expected the project store to hold exactly FORGE.md, got %q (err %v)", projectFiles, listError)
	}
	forgeIndexData, readError := projectFileStore.ReadFile("FORGE.md")
	if readError != nil || !strings.Contains(string(forgeIndexData), "- `.forge/state.json`: ") {
		t.Errorf("expected FORGE.md to point at .forge/state.json, got %q (err %v)", forgeIndexData, readError)
	}
	outputLines := strings.Split(result.standardOutput, "\n")
	if len(outputLines) < 2 {
		t.Fatalf("expected at least two output lines, got %q", result.standardOutput)
	}
	if _, lookError := exec.LookPath("git"); lookError != nil {
		if !strings.HasPrefix(outputLines[1], "Warning: git skipped (") {
			t.Errorf("expected a skipped git line without git, got %q", outputLines[1])
		}
		return
	}
	if expectedLine := "Git: initialized a new repository in " + temporaryFolder; outputLines[1] != expectedLine {
		t.Errorf("expected line 2 %q, got %q", expectedLine, outputLines[1])
	}
	if _, statError := os.Stat(filepath.Join(temporaryFolder, ".git")); statError != nil {
		t.Errorf("expected a .git folder in the project folder, got %v", statError)
	}
}

// 004 S04 review F01 (R01.4); no manifest row yet: a relative project folder is made absolute, so git runs in, and the output names, the real folder.
func TestInitMakesARelativeProjectFolderAbsolute(t *testing.T) {
	temporaryFolder := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(temporaryFolder))
	t.Chdir(temporaryFolder)
	workingFolder, getwdError := os.Getwd()
	if getwdError != nil {
		t.Fatalf("could not read the working folder: %v", getwdError)
	}
	forgeFileStore := storage.NewMemoryFileStore()
	projectFileStore := storage.NewMemoryFileStore()
	testConfig := types.Config{ForgeDirectory: ".forge", ProjectDirectory: "."}
	application, err := app.NewAppWithDependencies(testConfig, forgeFileStore, projectFileStore, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the test app: %v", err)
	}

	result := runForge(application, "init", "demo")

	if result.exitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("init failed with %d: %s", result.exitCode, result.errorOutput)
	}
	outputLines := strings.Split(result.standardOutput, "\n")
	if len(outputLines) < 2 {
		t.Fatalf("expected at least two output lines, got %q", result.standardOutput)
	}
	if _, lookError := exec.LookPath("git"); lookError != nil {
		if !strings.HasPrefix(outputLines[1], "Warning: git skipped (") {
			t.Errorf("expected a skipped git line without git, got %q", outputLines[1])
		}
	} else if expectedLine := "Git: initialized a new repository in " + workingFolder; outputLines[1] != expectedLine {
		t.Errorf("expected line 2 %q, got %q", expectedLine, outputLines[1])
	}
	forgeIndexData, readError := projectFileStore.ReadFile("FORGE.md")
	if readError != nil || !strings.Contains(string(forgeIndexData), "- `.forge/state.json`: ") {
		t.Errorf("expected FORGE.md to point at .forge/state.json, got %q (err %v)", forgeIndexData, readError)
	}
}

// T02 (R01, R03, R04, E12): the App builds with an empty config and holds every wave 1 service.
func TestNewAppWithDependenciesBuildsEveryWaveOneService(t *testing.T) {
	application, err := app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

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
	rootCommand := cli.NewRootCommand(newTestApp(t))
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
	application, err := app.NewAppWithDependencies(types.Config{}, forgeFileStore, storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatal(err)
	}

	result := runForge(application, "intent", "validate")

	if result.exitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("exit %d: %s", result.exitCode, result.errorOutput)
	}
	if !strings.Contains(result.standardOutput, "Intent contract is valid") {
		t.Errorf("unexpected output %q", result.standardOutput)
	}
}

// T05 (R01, R02): spec validate works through the whole App; without a spec it exits 3.
func TestSpecValidateRunsThroughTheApp(t *testing.T) {
	forgeFileStore := testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml")
	application, err := app.NewAppWithDependencies(types.Config{}, forgeFileStore, storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatal(err)
	}

	validResult := runForge(application, "spec", "validate")
	missingResult := runForge(newTestApp(t), "spec", "validate")

	if validResult.exitCode != sharederrors.ExitCodeSuccess {
		t.Errorf("expected exit 0, got %d: %s", validResult.exitCode, validResult.errorOutput)
	}
	if missingResult.exitCode != sharederrors.ExitCodeNotFound {
		t.Errorf("expected exit 3 without a spec, got %d", missingResult.exitCode)
	}
}

// T16 (E13): the bare parents print help and exit 0.
func TestBareIntentAndSpecCommandsPrintHelp(t *testing.T) {
	for _, parentName := range []string{"intent", "spec"} {
		result := runForge(newTestApp(t), parentName)

		if result.exitCode != sharederrors.ExitCodeSuccess {
			t.Errorf("%s: expected exit 0, got %d: %s", parentName, result.exitCode, result.errorOutput)
		}
		if !strings.Contains(result.standardOutput, "validate") {
			t.Errorf("%s: help should list validate:\n%s", parentName, result.standardOutput)
		}
	}
}

// T17 (E18): building the App never reads the store, so a failing store cannot break `forge version`.
func TestNewAppWithDependenciesDoesNotTouchTheStore(t *testing.T) {
	application, err := app.NewAppWithDependencies(types.Config{}, testutil.FailingFileStore{}, testutil.FailingFileStore{}, testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected the App to build, got %v", err)
	}
	result := runForge(application, "version")
	if result.exitCode != sharederrors.ExitCodeSuccess {
		t.Errorf("version should work on a failing store, got %d: %s", result.exitCode, result.errorOutput)
	}
}

// wireSyntheticSecret is the S13 example key. It matches rule anthropic_api_key and is not a real key.
const wireSyntheticSecret = "sk-ant-a1B2a1B2a1B2a1B2a1B2a1B2"

// wireRecordingCoreAdapter is a fake core that counts Close calls and can make Close fail.
type wireRecordingCoreAdapter struct {
	closeCalls        int
	closeError        error
	closeContextError error // the Close context's Err(), to prove Close gets a fresh context
}

func (adapter *wireRecordingCoreAdapter) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	return types.AgentRunResult{}, nil
}

func (adapter *wireRecordingCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	return "", nil
}

func (adapter *wireRecordingCoreAdapter) Close(ctx context.Context) error {
	adapter.closeCalls++
	adapter.closeContextError = ctx.Err()
	return adapter.closeError
}

// wireRunAndClose runs runAndClose and captures what it printed, like runForge does for RunWithApp.
func wireRunAndClose(application *app.App, arguments ...string) commandResult {
	var standardOutput, errorOutput bytes.Buffer
	exitCode := cli.RunAndClose(context.Background(), application, arguments, &standardOutput, &errorOutput)
	return commandResult{exitCode: exitCode, standardOutput: standardOutput.String(), errorOutput: errorOutput.String()}
}

// wireAppWithRecordingCore builds a test app whose core is the recording fake.
func wireAppWithRecordingCore(t *testing.T, closeError error) (*app.App, *wireRecordingCoreAdapter) {
	t.Helper()
	application := newTestApp(t)
	recordingCore := &wireRecordingCoreAdapter{closeError: closeError}
	application.CoreAdapter = recordingCore
	return application, recordingCore
}

// wireRequireExitCodeAndText fails the test unless err has the exit code and its message names the text.
func wireRequireExitCodeAndText(t *testing.T, err error, wantExitCode int, wantText string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error naming %s, got nil", wantText)
	}
	if sharederrors.ExitCodeFor(err) != wantExitCode {
		t.Errorf("expected exit code %d, got %d (%v)", wantExitCode, sharederrors.ExitCodeFor(err), err)
	}
	if !strings.Contains(err.Error(), wantText) {
		t.Errorf("expected the error to name %s, got %q", wantText, err.Error())
	}
}

// T01 (R01, R02, R06): the App builds every wave 2 service and the root command finds the new commands.
func TestNewAppWithDependenciesBuildsEveryWaveTwoService(t *testing.T) {
	application := newTestApp(t)

	if application.SecretScanner == nil || application.SpecLintService == nil || application.RecipeService == nil ||
		application.ProcessRunner == nil || application.CoreAdapter == nil || application.JudgeAdapter == nil {
		t.Fatalf("a wave 2 field of the App is nil: %+v", application)
	}
	rootCommand := cli.NewRootCommand(application)
	for _, path := range [][]string{{"lint"}, {"recipes", "list"}, {"recipes", "show"}} {
		foundCommand, _, err := rootCommand.Find(path)
		if err != nil || foundCommand == nil || foundCommand.Name() != path[len(path)-1] {
			t.Errorf("the root command does not resolve %v: %v", path, err)
		}
	}
}

// T02 (R07, E01): a bad FORGE_CORE does not stop the App; the core fails on first use with exit 2.
func TestBadCoreSettingGivesACoreThatFailsOnFirstUse(t *testing.T) {
	t.Setenv("FORGE_CORE", "nope")
	application := newTestApp(t)

	_, runError := application.CoreAdapter.Run(context.Background(), types.AgentRunRequest{}, nil)
	_, forkError := application.CoreAdapter.Fork(context.Background(), "session")

	wireRequireExitCodeAndText(t, runError, sharederrors.ExitCodeInvalidInput, "FORGE_CORE")
	wireRequireExitCodeAndText(t, forkError, sharederrors.ExitCodeInvalidInput, "FORGE_CORE")
	if err := application.CoreAdapter.Close(context.Background()); err != nil {
		t.Errorf("Close of the stand-in core must return nil, got %v", err)
	}
}

// T03 (R08, E02): a bad FORGE_JUDGE does not stop the App; the judge fails on first use with exit 2.
func TestBadJudgeSettingGivesAJudgeThatFailsOnFirstUse(t *testing.T) {
	t.Setenv("FORGE_JUDGE", "gpt")
	application := newTestApp(t)

	_, judgeError := application.JudgeAdapter.Judge(context.Background(), types.JudgeRequest{})

	wireRequireExitCodeAndText(t, judgeError, sharederrors.ExitCodeInvalidInput, "FORGE_JUDGE")
	if result := runForge(application, "version"); result.exitCode != sharederrors.ExitCodeSuccess {
		t.Errorf("version must still work, got exit %d: %s", result.exitCode, result.errorOutput)
	}
}

// T04 (R09, D06, E18): runAndClose closes the core once; RunWithApp never closes.
func TestRunAndCloseClosesTheCoreOnce(t *testing.T) {
	application, recordingCore := wireAppWithRecordingCore(t, nil)

	runForge(application, "version")
	if recordingCore.closeCalls != 0 {
		t.Fatalf("RunWithApp must not close the core, got %d calls", recordingCore.closeCalls)
	}
	result := wireRunAndClose(application, "version")

	if result.exitCode != sharederrors.ExitCodeSuccess {
		t.Errorf("expected exit 0, got %d: %s", result.exitCode, result.errorOutput)
	}
	if recordingCore.closeCalls != 1 {
		t.Errorf("expected one Close call, got %d", recordingCore.closeCalls)
	}
}

// Branch review B04: the command runs with the context Execute gives it (Ctrl-C cancels it), and the core is still
// closed with a fresh context after a cancel.
func TestRunAndClosePassesTheContextAndClosesTheCoreAfterACancel(t *testing.T) {
	application, recordingCore := wireAppWithRecordingCore(t, nil)
	cancelledContext, cancel := context.WithCancel(context.Background())
	cancel()
	var standardOutput, errorOutput bytes.Buffer

	exitCode := cli.RunAndClose(cancelledContext, application, []string{"version"}, &standardOutput, &errorOutput)

	if exitCode != sharederrors.ExitCodeSuccess {
		t.Errorf("expected exit 0, got %d: %s", exitCode, errorOutput.String())
	}
	if recordingCore.closeCalls != 1 || recordingCore.closeContextError != nil {
		t.Errorf("expected one Close with a live context, got %d calls and %v", recordingCore.closeCalls, recordingCore.closeContextError)
	}
}

// T05 (R09, E05): a close failure after a successful command is printed and sets the exit code.
func TestRunAndCloseReportsACloseFailure(t *testing.T) {
	closeError := sharederrors.NewErrBuildingApplication("core", errors.New("stuck"))
	application, _ := wireAppWithRecordingCore(t, closeError)

	result := wireRunAndClose(application, "version")

	if result.exitCode != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit %d, got %d", sharederrors.ExitCodeInternalError, result.exitCode)
	}
	if !strings.Contains(result.errorOutput, "Error: could not start forge: core: stuck") {
		t.Errorf("unexpected stderr %q", result.errorOutput)
	}
}

// T06 (R09, E06, E07): the command's exit code wins when Close also fails; a working Close changes nothing.
func TestRunAndCloseKeepsTheCommandExitCodeWhenCloseAlsoFails(t *testing.T) {
	closeError := sharederrors.NewErrBuildingApplication("core", errors.New("stuck"))
	failingApplication, _ := wireAppWithRecordingCore(t, closeError)

	failingResult := wireRunAndClose(failingApplication, "status")

	if failingResult.exitCode != sharederrors.ExitCodeNotFound {
		t.Errorf("expected exit %d, got %d", sharederrors.ExitCodeNotFound, failingResult.exitCode)
	}
	if strings.Count(failingResult.errorOutput, "Error:") != 1 {
		t.Errorf("expected one Error: block, got %q", failingResult.errorOutput)
	}
	if !strings.Contains(failingResult.errorOutput, "core: stuck") || !strings.Contains(failingResult.errorOutput, "no forge project found") {
		t.Errorf("stderr must hold both messages, got %q", failingResult.errorOutput)
	}

	workingApplication, _ := wireAppWithRecordingCore(t, nil)
	closedResult := wireRunAndClose(workingApplication, "status")
	plainResult := runForge(newTestApp(t), "status")
	if closedResult != plainResult {
		t.Errorf("a working Close must not change the output: %+v vs %+v", closedResult, plainResult)
	}
}

// T07 (R05, E08): the error line never shows a literal secret.
func TestErrorLineRedactsLiteralSecrets(t *testing.T) {
	result := runForge(newTestApp(t), "spec", "validate", "--file", wireSyntheticSecret+".yaml")

	if result.exitCode != sharederrors.ExitCodeNotFound {
		t.Errorf("expected exit %d, got %d", sharederrors.ExitCodeNotFound, result.exitCode)
	}
	if !strings.Contains(result.errorOutput, "[REDACTED]") {
		t.Errorf("expected [REDACTED] in stderr, got %q", result.errorOutput)
	}
	if strings.Contains(result.errorOutput, wireSyntheticSecret) {
		t.Errorf("the key reached stderr: %q", result.errorOutput)
	}
}

// T08 (R04): the App's event log redacts the text of an event.
func TestEventLogThroughTheAppRedactsSecrets(t *testing.T) {
	application := newTestApp(t)
	eventData, marshalError := json.Marshal(map[string]string{"text": "my key is " + wireSyntheticSecret})
	if marshalError != nil {
		t.Fatalf("could not encode the event data: %v", marshalError)
	}
	runID := "run-20261128T090000-a1b2c3"

	emitError := application.EventLogService.Emit(types.Event{RunID: runID, Type: eventadapters.EventTypeAssistantText, Data: eventData})
	events, listError := application.EventLogService.ListEvents(runID)

	if emitError != nil || listError != nil || len(events) != 1 {
		t.Fatalf("emit %v, list %v, events %d", emitError, listError, len(events))
	}
	if strings.Contains(string(events[0].Data), wireSyntheticSecret) || !strings.Contains(string(events[0].Data), "[REDACTED]") {
		t.Errorf("event data was not redacted: %s", events[0].Data)
	}
}

// T19 (E01): with a bad core, the commands that never run an agent still work.
func TestBadCoreSettingDoesNotBreakCommandsThatDoNotRunAnAgent(t *testing.T) {
	t.Setenv("FORGE_CORE", "nope")
	application := newTestApp(t)

	for _, arguments := range [][]string{{"version"}, {"init", "demo", "--goal", "x"}, {"status"}, {"recipes", "list"}} {
		result := runForge(application, arguments...)
		if result.exitCode != sharederrors.ExitCodeSuccess {
			t.Errorf("%v exited %d: %s", arguments, result.exitCode, result.errorOutput)
		}
	}
}

// T20 (E03): a bad FORGE_SIDECAR_TIMEOUT also turns the core into the stand-in, even when FORGE_CORE is valid.
func TestBadSidecarTimeoutGivesACoreThatFailsOnFirstUse(t *testing.T) {
	for _, badTimeout := range []string{"abc", "-5s", "0"} {
		t.Setenv("FORGE_CORE", "sidecar-ts")
		t.Setenv("FORGE_SIDECAR_TIMEOUT", badTimeout)
		application := newTestApp(t)

		_, runError := application.CoreAdapter.Run(context.Background(), types.AgentRunRequest{}, nil)

		wireRequireExitCodeAndText(t, runError, sharederrors.ExitCodeInvalidInput, "FORGE_SIDECAR_TIMEOUT")
	}
}

// T21 (E04): with a bad core and a bad judge together, the judge error still names FORGE_JUDGE.
func TestBadCoreAndBadJudgeTogetherStillNameTheJudgeSetting(t *testing.T) {
	t.Setenv("FORGE_CORE", "nope")
	t.Setenv("FORGE_JUDGE", "gpt")
	application := newTestApp(t)

	_, judgeError := application.JudgeAdapter.Judge(context.Background(), types.JudgeRequest{})

	wireRequireExitCodeAndText(t, judgeError, sharederrors.ExitCodeInvalidInput, "FORGE_JUDGE")
}

// T22 (E06): a corrupt judge profile keeps the App building; the judge returns the profile error on first use.
func TestCorruptJudgeProfileGivesAJudgeThatFailsOnFirstUse(t *testing.T) {
	forgeFileStore := storage.NewMemoryFileStore()
	if err := forgeFileStore.WriteFile("profiles/judge.yaml", []byte("name: [unclosed\n  : :")); err != nil {
		t.Fatal(err)
	}

	application, err := app.NewAppWithDependencies(types.Config{}, forgeFileStore, storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("a corrupt judge profile must not stop the App: %v", err)
	}
	_, judgeError := application.JudgeAdapter.Judge(context.Background(), types.JudgeRequest{})

	if judgeError == nil {
		t.Fatal("expected the judge stand-in to return the profile error")
	}
	if sharederrors.ExitCodeFor(judgeError) != sharederrors.ExitCodeInvalidInput || !strings.Contains(judgeError.Error(), "judge") {
		t.Errorf("expected an invalid-profile error naming judge, got %v", judgeError)
	}
}

// T23 (E12, E13): a failing command (unknown command) still closes the core exactly once.
func TestRunAndCloseClosesTheCoreWhenTheCommandFails(t *testing.T) {
	application, recordingCore := wireAppWithRecordingCore(t, nil)

	result := wireRunAndClose(application, "no-such-command")

	if result.exitCode == sharederrors.ExitCodeSuccess {
		t.Errorf("an unknown command must fail, got exit 0")
	}
	if recordingCore.closeCalls != 1 {
		t.Errorf("expected one Close call, got %d", recordingCore.closeCalls)
	}
}

// T24 (E16): a plain close error (no typed code) exits with the generic code.
func TestRunAndCloseGivesAPlainCloseErrorTheGenericExitCode(t *testing.T) {
	application, _ := wireAppWithRecordingCore(t, errors.New("plain failure"))

	result := wireRunAndClose(application, "version")

	if result.exitCode != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit %d, got %d", sharederrors.ExitCodeInternalError, result.exitCode)
	}
	if !strings.Contains(result.errorOutput, "Error: plain failure") {
		t.Errorf("unexpected stderr %q", result.errorOutput)
	}
}

// T25 (E20): every secret in a multi-line joined error is redacted.
func TestErrorLineRedactsEverySecretInAJoinedError(t *testing.T) {
	otherSecret := "sk-ant-Z9y8Z9y8Z9y8Z9y8Z9y8Z9y8"
	joinedError := errors.Join(errors.New("first "+wireSyntheticSecret), errors.New("second "+otherSecret+" and "+wireSyntheticSecret))
	var errorOutput bytes.Buffer

	sharedcommands.PrintErrorAndGetExitCode(&errorOutput, joinedError)

	if strings.Contains(errorOutput.String(), wireSyntheticSecret) || strings.Contains(errorOutput.String(), otherSecret) {
		t.Errorf("a secret reached stderr: %q", errorOutput.String())
	}
	if strings.Count(errorOutput.String(), "[REDACTED]") != 3 {
		t.Errorf("expected three redactions, got %q", errorOutput.String())
	}
}

// T26 (E25): the event log redacts a secret inside a nested, non-text field too.
func TestEventLogThroughTheAppRedactsASecretInANestedField(t *testing.T) {
	application := newTestApp(t)
	eventData := []byte(`{"tool":"Bash","input":{"command":"curl -H ` + wireSyntheticSecret + `"}}`)
	runID := "run-20261128T090000-a1b2c3"

	emitError := application.EventLogService.Emit(types.Event{RunID: runID, Type: eventadapters.EventTypeToolCall, Data: eventData})
	events, listError := application.EventLogService.ListEvents(runID)

	if emitError != nil || listError != nil || len(events) != 1 {
		t.Fatalf("emit %v, list %v, events %d", emitError, listError, len(events))
	}
	if strings.Contains(string(events[0].Data), wireSyntheticSecret) {
		t.Errorf("the nested secret was stored: %s", events[0].Data)
	}
}

// waveThreeNewAppWithXPostingProject builds the App on memory stores seeded like S28 section 4.4:
// the x-posting spec, the x-posting intent with the given budget, and the x-posting claims.
func waveThreeNewAppWithXPostingProject(t *testing.T, budgetUSDPerMonth float64) *app.App {
	t.Helper()

	forgeFileStore := testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml")
	intent := testutil.NewXPostingIntent()
	intent.Budget.LLMUSDPerMonth = budgetUSDPerMonth
	if err := intakerepositories.NewIntentRepository(forgeFileStore).SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
	if err := researchrepositories.NewResearchRepository(forgeFileStore).AppendClaims(testutil.NewXPostingClaims()); err != nil {
		t.Fatalf("could not append the claims: %v", err)
	}
	application, err := app.NewAppWithDependencies(types.Config{}, forgeFileStore, storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the test app: %v", err)
	}
	return application
}

// S28 T01 (R01, R03, R04, E11): the App builds with the cost, slot and use-policy services and an absolute project folder.
func TestNewAppWithDependenciesBuildsEveryWaveThreeService(t *testing.T) {
	application, err := app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if application.CostService == nil || application.SlotEngine == nil || application.UsePolicyService == nil {
		t.Errorf("a wave 3 service is nil: cost %v, slots %v, use policy %v",
			application.CostService, application.SlotEngine, application.UsePolicyService)
	}
	expectedDirectory, absError := filepath.Abs("")
	if absError != nil {
		t.Fatal(absError)
	}
	if !filepath.IsAbs(application.AbsoluteProjectDirectory) || application.AbsoluteProjectDirectory != expectedDirectory {
		t.Errorf("expected %q, got %q", expectedDirectory, application.AbsoluteProjectDirectory)
	}
}

// S28 T02 (R05, D05, E01): a bad FORGE_CORE does not stop start-up; the core stand-in reports it later.
func TestAppBuildsWithBadCoreSettingsAndTheDefaultHelperModel(t *testing.T) {
	t.Setenv("FORGE_CORE", "nope")

	application, err := app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected the app to build, got %v", err)
	}
	if application.UsePolicyService == nil {
		t.Error("expected a use-policy service")
	}
}

// S28 T03 (R02, E03, E04): lint through the App runs all eighteen rules and L0-08 fails an over-budget project.
func TestLintThroughTheAppRunsAllTenRules(t *testing.T) {
	passing := runForge(waveThreeNewAppWithXPostingProject(t, 15), "lint")
	failing := runForge(waveThreeNewAppWithXPostingProject(t, 0.01), "lint")

	if passing.exitCode != sharederrors.ExitCodeSuccess || !strings.Contains(passing.standardOutput, "18 rules") {
		t.Errorf("expected exit 0 and 18 rules, got %d:\n%s%s", passing.exitCode, passing.standardOutput, passing.errorOutput)
	}
	if failing.exitCode != sharederrors.ExitCodeCheckFailed || !strings.Contains(failing.standardOutput, "error L0-08") {
		t.Errorf("expected exit 6 and error L0-08, got %d:\n%s%s", failing.exitCode, failing.standardOutput, failing.errorOutput)
	}
}

// S36 T01 (R01): the App builds the six wave 4 services and one Node runner, and the Node command defaults to node.
func TestNewAppWithDependenciesBuildsWaveFourServices(t *testing.T) {
	t.Setenv("FORGE_NODE_COMMAND", "")
	t.Setenv("FORGE_CORE", "scripted")

	application, err := app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if application.IntakeService == nil || application.ResearchFacetService == nil || application.QuoteVerifierService == nil ||
		application.SpecReviewService == nil || application.DesignScoringService == nil || application.CompileService == nil {
		t.Errorf("a wave 4 service is nil: %+v", application)
	}
	if application.NodeRunner == nil {
		t.Error("expected a node runner")
	}
	if application.NodeConfig.Command != "node" {
		t.Errorf("expected node command %q, got %q", "node", application.NodeConfig.Command)
	}
}

// S36 T02 (R02): intake, compile and intent sign are registered on the root command.
func TestRootCommandRegistersWaveFourCommands(t *testing.T) {
	rootCommand := cli.NewRootCommand(newTestApp(t))

	for _, path := range [][]string{{"intake"}, {"compile"}, {"intent", "sign"}} {
		found, _, err := rootCommand.Find(path)
		wantName := path[len(path)-1]
		if err != nil || found == nil || found.Name() != wantName {
			t.Fatalf("expected command %q for path %v, got %v (error %v)", wantName, path, found, err)
		}
	}
	signCommand, _, _ := rootCommand.Find([]string{"intent", "sign"})
	if signCommand.Parent() == nil || signCommand.Parent().Name() != "intent" {
		t.Errorf("expected sign to be a child of intent, got parent %v", signCommand.Parent())
	}
}

// S36 T03 (R02, E08): intent show and intent validate still resolve after sign is added.
func TestIntentCommandKeepsShowAndValidate(t *testing.T) {
	rootCommand := cli.NewRootCommand(newTestApp(t))

	for _, name := range []string{"show", "validate", "sign"} {
		found, _, err := rootCommand.Find([]string{"intent", name})
		if err != nil || found == nil || found.Name() != name {
			t.Errorf("expected intent %s to resolve, got %v (error %v)", name, found, err)
		}
	}
}

// S45 T01 (R01, R02): the App builds the eight wave 5 services.
func TestNewAppWithDependenciesBuildsWaveFiveServices(t *testing.T) {
	t.Setenv("FORGE_CORE", "scripted")

	application, err := app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if application.GapService == nil || application.DesignService == nil || application.TestGenerationService == nil ||
		application.LLMEvalService == nil || application.TrajectoryEvalService == nil || application.L1RunnerService == nil ||
		application.EdgeTestService == nil || application.SimulationService == nil {
		t.Errorf("a wave 5 service is nil: %+v", application)
	}
}

// S45 T15 (E13): a broken core setting makes the builder model fall back, and start-up still works.
func TestNewAppWithDependenciesBuildsWaveFiveServicesWithABrokenCoreSetting(t *testing.T) {
	t.Setenv("FORGE_CORE", "nope")

	application, err := app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected the wave 5 wiring not to fail start-up, got %v", err)
	}
	if application.LLMEvalService == nil || application.SimulationService == nil {
		t.Errorf("expected the LLM eval and simulation services, got %+v", application)
	}
}

// S45 T02 (R03): gaps, gaps decide, design, design pick, diff and simulate are registered.
func TestRootCommandRegistersWaveFiveCommands(t *testing.T) {
	rootCommand := cli.NewRootCommand(newTestApp(t))

	for _, path := range [][]string{{"gaps"}, {"gaps", "decide"}, {"design"}, {"design", "pick"}, {"diff"}, {"simulate"}} {
		found, _, err := rootCommand.Find(path)
		wantName := path[len(path)-1]
		if err != nil || found == nil || found.Name() != wantName {
			t.Fatalf("expected command %q for path %v, got %v (error %v)", wantName, path, found, err)
		}
	}
	decideCommand, _, _ := rootCommand.Find([]string{"gaps", "decide"})
	if decideCommand.Parent() == nil || decideCommand.Parent().Name() != "gaps" {
		t.Errorf("expected decide to be a child of gaps, got parent %v", decideCommand.Parent())
	}
	pickCommand, _, _ := rootCommand.Find([]string{"design", "pick"})
	if pickCommand.Parent() == nil || pickCommand.Parent().Name() != "design" {
		t.Errorf("expected pick to be a child of design, got parent %v", pickCommand.Parent())
	}
}

// S45 T25 (E35): design has exactly one pick child and the root has exactly one command of each wave 5 name.
func TestRootCommandRegistersEachWaveFiveCommandOnce(t *testing.T) {
	rootCommand := cli.NewRootCommand(newTestApp(t))

	rootNameCounts := map[string]int{}
	for _, child := range rootCommand.Commands() {
		rootNameCounts[child.Name()]++
	}
	for _, name := range []string{"gaps", "design", "diff", "simulate"} {
		if rootNameCounts[name] != 1 {
			t.Errorf("expected exactly one root command %q, got %d", name, rootNameCounts[name])
		}
	}
	designCommand, _, _ := rootCommand.Find([]string{"design"})
	pickCount := 0
	for _, child := range designCommand.Commands() {
		if child.Name() == "pick" {
			pickCount++
		}
	}
	if pickCount != 1 {
		t.Errorf("expected exactly one pick child of design, got %d", pickCount)
	}
}

// S45 T03 (R03): the wave 4 commands still resolve after wave 5 is added.
func TestWaveFourCommandsStillRegisteredAfterWaveFive(t *testing.T) {
	rootCommand := cli.NewRootCommand(newTestApp(t))

	for _, path := range [][]string{{"intake"}, {"intent", "sign"}, {"compile"}} {
		found, _, err := rootCommand.Find(path)
		wantName := path[len(path)-1]
		if err != nil || found == nil || found.Name() != wantName {
			t.Errorf("expected command %q for path %v, got %v (error %v)", wantName, path, found, err)
		}
	}
	_, _, err := rootCommand.Find([]string{"gaps"})
	if err != nil {
		t.Errorf("gaps must resolve for T03 to be meaningful: %v", err)
	}
}

// wireSixNewAppWithDeployer builds the App on memory stores with FORGE_DEPLOYER set (E13: never left to "auto").
func wireSixNewAppWithDeployer(t *testing.T, deployerName string) (*app.App, error) {
	t.Helper()
	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", deployerName)
	return app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())
}

// S53 T03 (R01, R05, E23): the App builds the nine wave 6 services once each.
func TestNewAppWithDependenciesBuildsWaveSixServices(t *testing.T) {
	application, err := wireSixNewAppWithDeployer(t, "fake")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if application.BuildService == nil || application.TraceabilityService == nil || application.HolisticJudgeService == nil ||
		application.AcceptanceService == nil || application.ReportRenderService == nil || application.ApprovalService == nil ||
		application.RunQueryService == nil || application.DeployService == nil || application.SpecDiffService == nil {
		t.Errorf("a wave 6 service is nil: %+v", application)
	}
}

// S53 T04 (R04, E24): the ten wave 6 commands and runs start resolve, each exactly once at the root.
func TestRootCommandRegistersWaveSixCommands(t *testing.T) {
	rootCommand := cli.NewRootCommand(newTestApp(t))

	paths := [][]string{{"build"}, {"accept"}, {"report"}, {"deploy"}, {"undeploy"}, {"runs"}, {"runs", "start"},
		{"logs"}, {"approvals"}, {"approve"}, {"reject"}}
	for _, path := range paths {
		found, _, err := rootCommand.Find(path)
		wantName := path[len(path)-1]
		if err != nil || found == nil || found.Name() != wantName {
			t.Fatalf("expected command %q for path %v, got %v (error %v)", wantName, path, found, err)
		}
	}
	startCommand, _, _ := rootCommand.Find([]string{"runs", "start"})
	if startCommand.Parent() == nil || startCommand.Parent().Name() != "runs" {
		t.Errorf("expected start to be a child of runs, got parent %v", startCommand.Parent())
	}
	rootNameCounts := map[string]int{}
	for _, child := range rootCommand.Commands() {
		rootNameCounts[child.Name()]++
	}
	for _, name := range []string{"build", "accept", "report", "deploy", "undeploy", "runs", "logs", "approvals", "approve", "reject"} {
		if rootNameCounts[name] != 1 {
			t.Errorf("expected exactly one root command %q, got %d", name, rootNameCounts[name])
		}
	}
}

// S53 T05 (R05, E10, E11, E18): a bad FORGE_DEPLOYER does not stop start-up; the four deploy methods fail with exit 2.
func TestNewAppWithABadDeployerUsesAStandInDeployService(t *testing.T) {
	application, err := wireSixNewAppWithDeployer(t, "bogus")

	if err != nil {
		t.Fatalf("expected no start-up error, got %v", err)
	}
	if application.ApprovalService == nil || application.RunQueryService == nil {
		t.Fatal("approvals and runs must stay real")
	}
	if application.DeployService == nil {
		t.Fatal("expected a stand-in deploy service")
	}
	ctx := context.Background()
	_, deployError := application.DeployService.Deploy(ctx, deploymodels.DeployTargetLocalCron)
	_, undeployError := application.DeployService.Undeploy(ctx)
	_, startError := application.DeployService.StartRun(ctx, false)
	_, decideError := application.DeployService.DecideRun(ctx, deploymodels.ApprovalDecision{})
	for name, methodError := range map[string]error{"Deploy": deployError, "Undeploy": undeployError, "StartRun": startError, "DecideRun": decideError} {
		var invalidInput *sharederrors.ErrInvalidInput
		if !errors.As(methodError, &invalidInput) || !strings.Contains(methodError.Error(), "FORGE_DEPLOYER") {
			t.Errorf("%s: expected ErrInvalidInput naming FORGE_DEPLOYER, got %v", name, methodError)
			continue
		}
		if invalidInput.ExitCode() != sharederrors.ExitCodeInvalidInput {
			t.Errorf("%s: expected exit %d, got %d", name, sharederrors.ExitCodeInvalidInput, invalidInput.ExitCode())
		}
	}
	if versionResult := runForge(application, "version"); versionResult.exitCode != 0 {
		t.Errorf("forge version must still work, got exit %d: %s", versionResult.exitCode, versionResult.errorOutput)
	}
}

// S53 T20 (E10, E11): through the root command a bad deploy setting exits 2 on deploy and approve, while approvals still works.
func TestBadDeployerExitsTwoOnDeployCommandsAndKeepsApprovalsWorking(t *testing.T) {
	application, err := wireSixNewAppWithDeployer(t, "bogus")
	if err != nil {
		t.Fatalf("expected no start-up error, got %v", err)
	}

	for _, arguments := range [][]string{{"deploy"}, {"undeploy"}, {"runs", "start"}, {"approve", "run-1"}, {"reject", "run-1", "--reason", "not now"}} {
		result := runForge(application, arguments...)
		if result.exitCode != sharederrors.ExitCodeInvalidInput || !strings.Contains(result.errorOutput, "FORGE_DEPLOYER") {
			t.Errorf("forge %s: expected exit 2 naming FORGE_DEPLOYER, got %d: %s", strings.Join(arguments, " "), result.exitCode, result.errorOutput)
		}
	}
	if approvalsResult := runForge(application, "approvals"); approvalsResult.exitCode != 0 {
		t.Errorf("forge approvals must still work, got exit %d: %s", approvalsResult.exitCode, approvalsResult.errorOutput)
	}
}

// S53 T21 (E13, E12): every deployer name the App accepts builds without touching the machine's scheduler.
func TestNewAppWithDependenciesBuildsWithEachDeployerChoice(t *testing.T) {
	launchAgentsDirectory := t.TempDir()
	t.Setenv("FORGE_LAUNCH_AGENTS_DIR", launchAgentsDirectory)
	t.Setenv("FORGE_CRONTAB_COMMAND", filepath.Join(t.TempDir(), "not-installed-crontab"))
	t.Setenv("FORGE_LAUNCHCTL_COMMAND", filepath.Join(t.TempDir(), "not-installed-launchctl"))

	for _, deployerName := range []string{"crontab", "launchd", "fake"} {
		application, err := wireSixNewAppWithDeployer(t, deployerName)
		if err != nil || application.DeployService == nil {
			t.Errorf("FORGE_DEPLOYER=%s: expected a built App, got %v", deployerName, err)
			continue
		}
		_, deployError := application.DeployService.Undeploy(context.Background())
		var invalidInput *sharederrors.ErrInvalidInput
		if errors.As(deployError, &invalidInput) {
			t.Errorf("FORGE_DEPLOYER=%s must not give the stand-in service, got %v", deployerName, deployError)
		}
	}
	entries, _ := filepath.Glob(filepath.Join(launchAgentsDirectory, "*"))
	if len(entries) != 0 {
		t.Errorf("building the App must not install anything, found %v", entries)
	}
}

// S53 T22 (E14, E17): a relative FORGE_DIR still builds the App.
func TestNewAppWithDependenciesBuildsWithARelativeForgeDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")

	application, err := app.NewAppWithDependencies(types.Config{ForgeDirectory: "relative-forge"}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil || application == nil || application.DeployService == nil {
		t.Fatalf("expected a built App, got %v", err)
	}
}

// S53 T23 (E24): the wave 5 and wave 4 commands still resolve after wave 6 is added.
func TestEarlierWaveCommandsStillRegisteredAfterWaveSix(t *testing.T) {
	rootCommand := cli.NewRootCommand(newTestApp(t))

	for _, path := range [][]string{{"intake"}, {"compile"}, {"gaps", "decide"}, {"design", "pick"}, {"diff"}, {"simulate"}, {"build"}} {
		found, _, err := rootCommand.Find(path)
		if err != nil || found == nil || found.Name() != path[len(path)-1] {
			t.Errorf("expected command for path %v, got %v (error %v)", path, found, err)
		}
	}
}

// waveSevenReadOnlySpecYAML is a two-node read-only transform spec: the S54 fast path takes it (L0 only).
const waveSevenReadOnlySpecYAML = `version: 1
id: read-only-digest
intent: .forge/intent.yaml
trigger: { type: schedule, cron: "0 9 * * 1-5", tz: Europe/London }
schemas:
  Rows:
    type: object
    required: [count]
    properties:
      count: { type: integer }
nodes:
  - id: load
    kind: transform
    effects: none
    out: { schema: Rows }
    covers: [SC1]
    verify:
      fixtures: [tests/fixtures/rows.json]
      assert: ["out.count >= 0"]
  - id: shape
    kind: transform
    effects: none
    in: { rows: load.out }
    out: { schema: Rows }
    covers: [SC1]
    verify:
      fixtures: [tests/fixtures/rows.json]
      assert: ["out.count >= 0"]
edges:
  - [load, shape]
`

// waveSevenNewAppWithBuiltReadOnlyProject builds the App on memory stores holding a read-only spec, a signed intent
// with one criterion and no irreversible action, and every phase up to build passed (S54 fast path, R03).
func waveSevenNewAppWithBuiltReadOnlyProject(t *testing.T) (*app.App, types.FileStore, types.FileStore) {
	t.Helper()

	forgeFileStore := storage.NewMemoryFileStore()
	projectFileStore := storage.NewMemoryFileStore()
	if err := forgeFileStore.WriteFile("spec.yaml", []byte(waveSevenReadOnlySpecYAML)); err != nil {
		t.Fatalf("could not write the spec: %v", err)
	}
	waveSevenWriteTypeScriptProduct(t, forgeFileStore, projectFileStore)
	intentRepository := intakerepositories.NewIntentRepository(forgeFileStore)
	intent := testutil.NewXPostingIntent()
	intent.IrreversibleActions = nil
	intent.SuccessCriteria = intent.SuccessCriteria[:1]
	contentHash, err := intake.NewIntentService(intentRepository, testutil.DiscardLogger()).IntentHash(intent)
	if err != nil {
		t.Fatalf("could not hash the intent: %v", err)
	}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: time.Now().UTC(), ContentHash: contentHash}
	if err := intentRepository.SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
	projectRepository := sharedrepositories.NewProjectRepository(forgeFileStore)
	projectService := shared.NewProjectService(projectRepository, newSeedForgeIndexService(), &testutil.FakeGitRunner{InsideRepository: true},
		"/test/project", testutil.DiscardLogger(), time.Now)
	if _, err := projectService.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo", Goal: "digest rows"}); err != nil {
		t.Fatalf("could not init the project: %v", err)
	}
	phaseService := shared.NewPhaseService(projectRepository, sharedrepositories.NewAuditRepository(forgeFileStore), testutil.DiscardLogger(), time.Now)
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		if phaseGate.Phase == sharedmodels.PhaseVerify {
			break
		}
		waveSevenPassPhase(t, phaseService, phaseGate)
	}
	// A real build writes one generated test per node; S84's test-indexed lint reads them as evidence for SC1.
	for _, testPath := range []string{"tests/nodes/load.test.ts", "tests/nodes/shape.test.ts"} {
		if err := projectFileStore.WriteFile(testPath, []byte("// generated node test\n")); err != nil {
			t.Fatalf("could not write the generated test %s: %v", testPath, err)
		}
	}
	application, err := app.NewAppWithDependencies(types.Config{}, forgeFileStore, projectFileStore, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the test app: %v", err)
	}
	return application, forgeFileStore, projectFileStore
}

// waveSevenWriteTypeScriptProduct writes a valid TypeScript product whose label and spec hash match the spec.
func waveSevenWriteTypeScriptProduct(t *testing.T, forgeFileStore types.FileStore, projectFileStore types.FileStore) {
	t.Helper()

	specRepository := designrepositories.NewSpecRepository(forgeFileStore)
	spec, err := specRepository.FindSpec(designmodels.DefaultSpecPath)
	if err != nil {
		t.Fatalf("could not load the spec for the product: %v", err)
	}
	specHash, err := design.NewSpecService(specRepository, testutil.DiscardLogger()).SpecHash(spec)
	if err != nil {
		t.Fatalf("could not hash the spec for the product: %v", err)
	}
	packageJSON := `{"name":"demo","forge":{"target":"typescript","spec_hash":"` + specHash + `"}}`
	for path, content := range map[string]string{"package.json": packageJSON, "src/main.ts": "// main\n"} {
		if err := projectFileStore.WriteFile(path, []byte(content)); err != nil {
			t.Fatalf("could not write the product file %s: %v", path, err)
		}
	}
}

// waveSevenPassPhase starts a phase, approves its gate as the user and completes it.
func waveSevenPassPhase(t *testing.T, phaseService types.PhaseService, phaseGate sharedmodels.PhaseGate) {
	t.Helper()

	if err := phaseService.StartPhase(phaseGate.Phase); err != nil {
		t.Fatalf("could not start %s: %v", phaseGate.Phase, err)
	}
	gate := sharedmodels.GateRecord{Gate: phaseGate.Gate, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser, DecidedAt: time.Now().UTC()}
	if err := phaseService.RecordGate(gate); err != nil {
		t.Fatalf("could not record gate %s: %v", phaseGate.Gate, err)
	}
	if err := phaseService.CompletePhase(phaseGate.Phase); err != nil {
		t.Fatalf("could not complete %s: %v", phaseGate.Phase, err)
	}
}

// S61 T01 (R01, R02, R06, R07, R08, R10): the App builds the four wave 7 services.
func TestNewAppWithDependenciesBuildsEveryWaveSevenService(t *testing.T) {
	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")

	application, err := app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if application.VerifyService == nil || application.MonitorService == nil ||
		application.VersionService == nil || application.RecipePromotionService == nil {
		t.Errorf("a wave 7 service is nil: verify %v, monitor %v, version %v, promotion %v",
			application.VerifyService, application.MonitorService, application.VersionService, application.RecipePromotionService)
	}
}

// S61 T02 (R06, E04): a bad FORGE_DEPLOY_RUN_TIMEOUT never stops start-up; the monitor service is still built.
func TestAppBuildsWithABadDeployRunTimeoutForMonitors(t *testing.T) {
	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")
	t.Setenv("FORGE_DEPLOY_RUN_TIMEOUT", "abc")

	application, err := app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected the app to build, got %v", err)
	}
	if application.MonitorService == nil {
		t.Error("expected a monitor service")
	}
	if application.VerifyService == nil {
		t.Error("expected a verify service")
	}
}

// S61 T03 (R05, E01): an unknown compile target lists every target in sorted order (python, crewai and langgraph
// were added by D1671).
func TestCompileListsEveryTarget(t *testing.T) {
	application := waveThreeNewAppWithXPostingProject(t, 15)

	result := runForge(application, "compile", "--target", "nope")

	if result.exitCode != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit %d, got %d: %s", sharederrors.ExitCodeInvalidInput, result.exitCode, result.errorOutput)
	}
	if !strings.Contains(result.errorOutput, "known targets: agent-sdk, crewai, langgraph, n8n, python, typescript") {
		t.Errorf("expected the sorted target list in %q", result.errorOutput)
	}
}

// S61 T04 (R09, D10, E34, E35): the four wave 7 commands and recipes promote resolve once; recipes keeps list and show.
func TestRootCommandRegistersWaveSevenCommands(t *testing.T) {
	rootCommand := cli.NewRootCommand(newTestApp(t))

	paths := [][]string{{"verify"}, {"monitor"}, {"history"}, {"rollback"}, {"recipes", "promote"}, {"recipes", "list"}, {"recipes", "show"}}
	for _, path := range paths {
		found, _, err := rootCommand.Find(path)
		wantName := path[len(path)-1]
		if err != nil || found == nil || found.Name() != wantName {
			t.Fatalf("expected command %q for path %v, got %v (error %v)", wantName, path, found, err)
		}
	}
	promoteCommand, _, _ := rootCommand.Find([]string{"recipes", "promote"})
	if promoteCommand.Parent() == nil || promoteCommand.Parent().Name() != "recipes" {
		t.Errorf("expected promote to be a child of recipes, got parent %v", promoteCommand.Parent())
	}
	rootNameCounts := map[string]int{}
	for _, child := range rootCommand.Commands() {
		rootNameCounts[child.Name()]++
	}
	for _, name := range []string{"verify", "monitor", "history", "rollback", "recipes", "compile", "runs"} {
		if rootNameCounts[name] != 1 {
			t.Errorf("expected exactly one root command %q, got %d", name, rootNameCounts[name])
		}
	}
}

// S61 T05 (R03, E06 happy path): forge verify through the App writes the HTML page into the Forge store.
func TestVerifyThroughTheAppWritesTheHTMLPage(t *testing.T) {
	application, forgeFileStore, _ := waveSevenNewAppWithBuiltReadOnlyProject(t)

	result := runForge(application, "verify")

	if result.exitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected exit 0, got %d: %s", result.exitCode, result.errorOutput)
	}
	reportFiles, err := forgeFileStore.ListFiles("reports")
	if err != nil {
		t.Fatalf("could not list the Forge reports folder: %v", err)
	}
	pageCount := 0
	for _, reportFile := range reportFiles {
		if strings.HasPrefix(filepath.Base(reportFile), "verify-") && strings.HasSuffix(reportFile, ".html") {
			pageCount++
		}
	}
	if pageCount != 1 {
		t.Errorf("expected one reports/verify-*.html page, got %d in %v", pageCount, reportFiles)
	}
}

// S61 T22 (R14, E13): a bad FORGE_SIDECAR_TIMEOUT leaves the agent eval runner nil; the App and forge version still work.
func TestAppBuildsWithABadSidecarSettingAndNoAgentEvalRunner(t *testing.T) {
	t.Setenv("FORGE_SIDECAR_TIMEOUT", "abc")

	application, err := app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected the app to build, got %v", err)
	}
	if application.VerifyService == nil {
		t.Error("expected a verify service")
	}
	if versionResult := runForge(application, "version"); versionResult.exitCode != 0 {
		t.Errorf("forge version must still work, got exit %d: %s", versionResult.exitCode, versionResult.errorOutput)
	}
}

// waveEightCandidateWorkspace is the S63 candidate workspace of the update named "candidate".
var waveEightCandidateWorkspace = monitormodels.UpdateWorkspace{
	Name:             "candidate",
	ForgeDirectory:   "updates/current/candidate/project/.forge",
	ProjectDirectory: "updates/current/candidate/project",
}

// waveEightNewLiveApp builds the App over a real FORGE_DIR in a temp folder (the factory needs real folders) and
// returns it with the root folder that holds FORGE_DIR and its absolute path.
func waveEightNewLiveApp(t *testing.T) (*app.App, string, string) {
	t.Helper()

	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")
	rootDirectory := t.TempDir()
	forgeDirectory := filepath.Join(rootDirectory, ".forge")
	liveConfig := types.Config{ForgeDirectory: forgeDirectory, ProjectDirectory: filepath.Join(rootDirectory, "project")}
	application, err := app.NewAppWithDependencies(liveConfig, storage.NewLocalFileStore(forgeDirectory),
		storage.NewLocalFileStore(liveConfig.ProjectDirectory), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the live app: %v", err)
	}
	return application, rootDirectory, forgeDirectory
}

// waveEightListTree returns every file and folder under root, sorted, so a test can see that nothing was created.
func waveEightListTree(t *testing.T, root string) []string {
	t.Helper()

	names := []string{}
	walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		names = append(names, path)
		return nil
	})
	if walkError != nil {
		t.Fatalf("could not list %s: %v", root, walkError)
	}
	return names
}

// waveEightRequireWorkspaceRefused fails unless err is an ErrInvalidInput for field "workspace" with exit code 2.
func waveEightRequireWorkspaceRefused(t *testing.T, err error) {
	t.Helper()

	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) || invalidInput.Field != "workspace" {
		t.Fatalf("expected ErrInvalidInput for field workspace, got %T: %v", err, err)
	}
	if invalidInput.ExitCode() != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit %d, got %d", sharederrors.ExitCodeInvalidInput, invalidInput.ExitCode())
	}
}

// newSeedForgeIndexService builds a FORGE.md service on a memory store of its own, for tests that only seed a project.
func newSeedForgeIndexService() types.ForgeIndexService {
	return shared.NewForgeIndexService(
		sharedrepositories.NewForgeIndexRepository(storage.NewMemoryFileStore()), types.ForgeIndexSettings{}, testutil.DiscardLogger())
}

// waveEightSeedCandidateProject writes the x-posting spec and a fresh project state into the workspace folders.
func waveEightSeedCandidateProject(t *testing.T, forgeDirectory string, workspace monitormodels.UpdateWorkspace) {
	t.Helper()

	candidateForgeStore := storage.NewLocalFileStore(filepath.Join(forgeDirectory, workspace.ForgeDirectory))
	if err := candidateForgeStore.WriteFile("spec.yaml", testutil.SpecTestdata(t, "x_posting_valid.yaml")); err != nil {
		t.Fatalf("could not write the candidate spec: %v", err)
	}
	projectService := shared.NewProjectService(sharedrepositories.NewProjectRepository(candidateForgeStore), newSeedForgeIndexService(),
		&testutil.FakeGitRunner{InsideRepository: true}, "/test/project", testutil.DiscardLogger(), testutil.FixedClock())
	if _, err := projectService.InitProject(context.Background(), requests.InitProjectRequest{Name: "candidate", Goal: "post to X"}); err != nil {
		t.Fatalf("could not init the candidate project: %v", err)
	}
}

// S68 T01 (R01, R02, R04, R05, R06, R07, R11): the App builds the wave 8 services and the deploy wrapper.
func TestNewAppWithDependenciesBuildsEveryWaveEightService(t *testing.T) {
	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")

	application, err := app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if application.FixLoopService == nil || application.ClaimRecheckService == nil || application.AdoptService == nil ||
		application.BenchRunnerService == nil || application.BenchScorecardService == nil ||
		application.CandidateServicesFactory == nil || application.UpdateService == nil || application.DeployService == nil {
		t.Errorf("a wave 8 service is nil: %+v", application)
	}
}

// S68 T02 (R03, E01, D08): a bad FORGE_FIX_MAX_TRIES never stops start-up; forge verify reaches the stand-in and exits 2.
func TestAppBuildsWithABadFixBudgetAndVerifyReportsIt(t *testing.T) {
	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")
	t.Setenv("FORGE_FIX_MAX_TRIES", "99")

	application, err := app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected the app to build, got %v", err)
	}
	if versionResult := runForge(application, "version"); versionResult.exitCode != 0 {
		t.Errorf("forge version must still work, got exit %d: %s", versionResult.exitCode, versionResult.errorOutput)
	}
	result := runForge(application, "verify", "--fix-budget", "1")
	if result.exitCode != sharederrors.ExitCodeInvalidInput {
		t.Fatalf("expected exit %d, got %d: %s", sharederrors.ExitCodeInvalidInput, result.exitCode, result.errorOutput)
	}
	if !strings.Contains(result.errorOutput, "FORGE_FIX_MAX_TRIES") || !strings.Contains(result.errorOutput, "must be between 0 and 10") {
		t.Errorf("expected the variable and its range in %q", result.errorOutput)
	}
}

// S68 T03 (R08, R10, E04, E19, E22): the factory opens services on the workspace folders and uses the given clock.
func TestCandidateFactoryOpensServicesOnTheWorkspaceFolders(t *testing.T) {
	application, _, forgeDirectory := waveEightNewLiveApp(t)
	waveEightSeedCandidateProject(t, forgeDirectory, waveEightCandidateWorkspace)

	candidate, err := application.CandidateServicesFactory.OpenWorkspace(waveEightCandidateWorkspace, testutil.FixedClock())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if candidate.PhaseService == nil || candidate.SpecService == nil || candidate.BuildService == nil ||
		candidate.VerifyService == nil || candidate.SimulationService == nil || candidate.SimulationRepository == nil ||
		candidate.LockRepository == nil || candidate.SpecRepository == nil {
		t.Fatalf("a candidate service is nil: %+v", candidate)
	}
	if _, err := candidate.SpecRepository.FindSpec("spec.yaml"); err != nil {
		t.Errorf("expected the candidate spec from the workspace, got %v", err)
	}
	liveSpecRepository := designrepositories.NewSpecRepository(storage.NewLocalFileStore(forgeDirectory))
	if _, err := liveSpecRepository.FindSpec("spec.yaml"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("expected the live store to hold no spec, got %v", err)
	}
	if err := candidate.PhaseService.StartPhase(sharedmodels.PhaseIntake); err != nil {
		t.Fatalf("could not start a phase through the candidate: %v", err)
	}
	candidateForgeStore := storage.NewLocalFileStore(filepath.Join(forgeDirectory, waveEightCandidateWorkspace.ForgeDirectory))
	state, err := sharedrepositories.NewProjectRepository(candidateForgeStore).FindProjectState()
	if err != nil {
		t.Fatalf("could not read the candidate state: %v", err)
	}
	startedAt := state.Phases[sharedmodels.PhaseIntake].StartedAt
	if startedAt == nil || !startedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected the fixed clock time %v in the candidate state, got %v", testutil.FixedTime, startedAt)
	}
	liveStateExists, err := storage.NewLocalFileStore(forgeDirectory).FileExists("state.json")
	if err != nil || liveStateExists {
		t.Errorf("expected no live state.json (exists %v, error %v)", liveStateExists, err)
	}
}

// S68 T04 (R09, E02, E03, D06): blank, absolute and escaping folders in either field are refused and nothing is created.
func TestCandidateFactoryRefusesWorkspaceFoldersOutsideForgeDirectory(t *testing.T) {
	application, rootDirectory, _ := waveEightNewLiveApp(t)
	badFolders := []string{"../outside", "/tmp/x", ""}
	treeBefore := waveEightListTree(t, rootDirectory)

	for _, badFolder := range badFolders {
		for _, badField := range []string{"forge", "project"} {
			workspace := waveEightCandidateWorkspace
			if badField == "forge" {
				workspace.ForgeDirectory = badFolder
			} else {
				workspace.ProjectDirectory = badFolder
			}
			t.Run(badField+" folder "+badFolder, func(t *testing.T) {
				_, err := application.CandidateServicesFactory.OpenWorkspace(workspace, testutil.FixedClock())

				waveEightRequireWorkspaceRefused(t, err)
			})
		}
	}

	if treeAfter := waveEightListTree(t, rootDirectory); strings.Join(treeAfter, "\n") != strings.Join(treeBefore, "\n") {
		t.Errorf("expected no folder to be created, before %v after %v", treeBefore, treeAfter)
	}
}

// S68 T05 (R13, E08, E33): the wave 8 commands resolve, verify keeps its S54 flags and --fix-budget, bench lists run and score only.
func TestRootCommandRegistersWaveEightCommands(t *testing.T) {
	rootCommand := cli.NewRootCommand(newTestApp(t))

	for _, path := range [][]string{{"update"}, {"adopt"}, {"claims", "recheck"}, {"bench", "run"}, {"bench", "score"}} {
		found, _, err := rootCommand.Find(path)
		if err != nil || found == nil || found.Name() != path[len(path)-1] {
			t.Errorf("expected command for path %v, got %v (error %v)", path, found, err)
		}
	}
	verifyCommand, _, _ := rootCommand.Find([]string{"verify"})
	for _, flagName := range []string{"layer", "node", "k", "full", "json", "fix-budget"} {
		if verifyCommand.Flags().Lookup(flagName) == nil {
			t.Errorf("expected forge verify to keep the flag --%s", flagName)
		}
	}
	benchCommand, _, _ := rootCommand.Find([]string{"bench"})
	subCommandNames := []string{}
	for _, child := range benchCommand.Commands() {
		subCommandNames = append(subCommandNames, child.Name())
	}
	sort.Strings(subCommandNames)
	if strings.Join(subCommandNames, ",") != "ab,contribute,run,score" {
		t.Errorf("expected bench to list ab, contribute, run and score, got %v", subCommandNames)
	}
	rootNameCounts := map[string]int{}
	for _, child := range rootCommand.Commands() {
		rootNameCounts[child.Name()]++
	}
	for _, name := range []string{"verify", "update", "adopt", "claims", "bench"} {
		if rootNameCounts[name] != 1 {
			t.Errorf("expected exactly one root command %q, got %d", name, rootNameCounts[name])
		}
	}
}

// S68 T18 (R03, E02, E03): a non-numeric or out-of-range fix setting names its own variable and still lets the App build.
func TestAppBuildsWithEachBadFixSettingAndVerifyNamesIt(t *testing.T) {
	testCases := []struct {
		name         string
		variableName string
		value        string
	}{
		{"max tries not a number", "FORGE_FIX_MAX_TRIES", "abc"},
		{"max tries negative", "FORGE_FIX_MAX_TRIES", "-1"},
		{"token budget not a number", "FORGE_FIX_TOKEN_BUDGET", "lots"},
		{"token budget too small", "FORGE_FIX_TOKEN_BUDGET", "999"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("FORGE_CORE", "scripted")
			t.Setenv("FORGE_DEPLOYER", "fake")
			t.Setenv(testCase.variableName, testCase.value)

			application, err := app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

			if err != nil {
				t.Fatalf("expected the app to build, got %v", err)
			}
			result := runForge(application, "verify")
			if result.exitCode != sharederrors.ExitCodeInvalidInput || !strings.Contains(result.errorOutput, testCase.variableName) {
				t.Errorf("expected exit 2 naming %s, got %d: %s", testCase.variableName, result.exitCode, result.errorOutput)
			}
		})
	}
}

// S68 T19 (R03, E04): the stand-in fix loop returns the same ErrInvalidInput (exit 2) from both methods.
func TestStandInFixLoopServiceReturnsTheConfigErrorFromBothMethods(t *testing.T) {
	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")
	t.Setenv("FORGE_FIX_MAX_TRIES", "99")
	application, err := app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("expected the app to build, got %v", err)
	}

	_, _, verifyError := application.FixLoopService.VerifyUntilGreen(context.Background(), requests.VerifyRequest{})
	_, loopError := application.FixLoopService.RunFixLoop(context.Background(), types.FixLoopRequest{})

	for name, methodError := range map[string]error{"VerifyUntilGreen": verifyError, "RunFixLoop": loopError} {
		var invalidInput *sharederrors.ErrInvalidInput
		if !errors.As(methodError, &invalidInput) || invalidInput.Field != "FORGE_FIX_MAX_TRIES" {
			t.Errorf("%s: expected ErrInvalidInput for FORGE_FIX_MAX_TRIES, got %T: %v", name, methodError, methodError)
			continue
		}
		if invalidInput.ExitCode() != sharederrors.ExitCodeInvalidInput {
			t.Errorf("%s: expected exit %d, got %d", name, sharederrors.ExitCodeInvalidInput, invalidInput.ExitCode())
		}
	}
}

// S68 T20 (R13, E07, E11): forge verify --fix-budget out of range exits 2 for the fix-budget field, from the fix loop command.
func TestVerifyFixBudgetOutOfRangeExitsTwoThroughTheWiredCommand(t *testing.T) {
	for _, flagArgument := range []string{"--fix-budget=11", "--fix-budget=-1"} {
		t.Run(flagArgument, func(t *testing.T) {
			result := runForge(newTestApp(t), "verify", flagArgument)

			if result.exitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit %d, got %d: %s", sharederrors.ExitCodeInvalidInput, result.exitCode, result.errorOutput)
			}
			if !strings.Contains(result.errorOutput, "fix-budget") {
				t.Errorf("expected the fix-budget field in %q", result.errorOutput)
			}
			if strings.Contains(result.errorOutput, "not available in this build") {
				t.Errorf("expected the fix loop command, not the plain S54 command: %q", result.errorOutput)
			}
		})
	}
}

// S68 T21 (R09, E12, D06): folders that clean to FORGE_DIR itself (".", "x/..", "./") are refused: a candidate must never open the live folder.
func TestCandidateFactoryRefusesFoldersThatCleanToTheForgeDirectoryItself(t *testing.T) {
	application, rootDirectory, _ := waveEightNewLiveApp(t)
	treeBefore := waveEightListTree(t, rootDirectory)

	for _, rootFolder := range []string{".", "x/..", "./", "updates/.."} {
		t.Run(rootFolder, func(t *testing.T) {
			workspace := monitormodels.UpdateWorkspace{Name: "candidate", ForgeDirectory: rootFolder, ProjectDirectory: "updates/current/candidate/project"}

			_, err := application.CandidateServicesFactory.OpenWorkspace(workspace, testutil.FixedClock())

			waveEightRequireWorkspaceRefused(t, err)
		})
	}

	if treeAfter := waveEightListTree(t, rootDirectory); strings.Join(treeAfter, "\n") != strings.Join(treeBefore, "\n") {
		t.Errorf("expected no folder to be created, before %v after %v", treeBefore, treeAfter)
	}
}

// S68 T22 (E14): workspace folders with spaces and non-ASCII letters open, and the candidate writes inside them.
func TestCandidateFactoryOpensWorkspaceFoldersWithSpacesAndUnicode(t *testing.T) {
	application, _, forgeDirectory := waveEightNewLiveApp(t)
	workspace := monitormodels.UpdateWorkspace{
		Name:             "candidate",
		ForgeDirectory:   "updates/current/my candidate/projet été/.forge",
		ProjectDirectory: "updates/current/my candidate/projet été",
	}
	waveEightSeedCandidateProject(t, forgeDirectory, workspace)

	candidate, err := application.CandidateServicesFactory.OpenWorkspace(workspace, testutil.FixedClock())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if _, err := candidate.SpecRepository.FindSpec("spec.yaml"); err != nil {
		t.Errorf("expected the candidate spec, got %v", err)
	}
	if err := candidate.PhaseService.StartPhase(sharedmodels.PhaseIntake); err != nil {
		t.Errorf("expected the candidate phase service to work, got %v", err)
	}
}

// S68 T23 (D11, E15): a relative FORGE_DIR is made absolute when the App is built, so a later change of the working folder
// does not move the candidate.
func TestCandidateFactoryWithARelativeForgeDirectoryKeepsTheBuildTimeFolder(t *testing.T) {
	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")
	buildFolder := t.TempDir()
	t.Chdir(buildFolder)
	application, err := app.NewAppWithDependencies(types.Config{ForgeDirectory: "relative-forge"},
		storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("expected the app to build, got %v", err)
	}
	otherFolder := t.TempDir()
	t.Chdir(otherFolder)

	candidate, err := application.CandidateServicesFactory.OpenWorkspace(waveEightCandidateWorkspace, testutil.FixedClock())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	spec, err := designrepositories.NewSpecRepository(testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml")).FindSpec("spec.yaml")
	if err != nil {
		t.Fatalf("could not load the fixture spec: %v", err)
	}
	if err := candidate.SpecRepository.SaveSpec("spec.yaml", spec); err != nil {
		t.Fatalf("could not save through the candidate: %v", err)
	}
	expectedPath := filepath.Join(buildFolder, "relative-forge", waveEightCandidateWorkspace.ForgeDirectory, "spec.yaml")
	if _, err := os.Stat(expectedPath); err != nil {
		t.Errorf("expected the spec under the build-time folder at %s: %v", expectedPath, err)
	}
	if _, err := os.Stat(filepath.Join(otherFolder, "relative-forge")); err == nil {
		t.Error("expected nothing under the folder the process moved to")
	}
}

// S68 T24 (R08, E18, E26): opening a workspace that does not exist yet does no I/O, and opening it twice is fine.
func TestCandidateFactoryOpensAMissingWorkspaceTwiceWithoutCreatingFolders(t *testing.T) {
	application, rootDirectory, _ := waveEightNewLiveApp(t)
	treeBefore := waveEightListTree(t, rootDirectory)

	for attempt := 1; attempt <= 2; attempt++ {
		_, err := application.CandidateServicesFactory.OpenWorkspace(waveEightCandidateWorkspace, testutil.FixedClock())
		if err != nil {
			t.Fatalf("attempt %d: expected no error, got %v", attempt, err)
		}
	}

	if treeAfter := waveEightListTree(t, rootDirectory); strings.Join(treeAfter, "\n") != strings.Join(treeBefore, "\n") {
		t.Errorf("expected building a candidate to create nothing, before %v after %v", treeBefore, treeAfter)
	}
}

// S68 T25 (D04, E22): a clock in another time zone reaches the candidate state as the same instant.
func TestCandidateFactoryUsesTheGivenClockInAnyTimeZone(t *testing.T) {
	application, _, forgeDirectory := waveEightNewLiveApp(t)
	waveEightSeedCandidateProject(t, forgeDirectory, waveEightCandidateWorkspace)
	clockTime := time.Date(2026, 11, 28, 14, 30, 0, 0, time.FixedZone("IST", 5*60*60+30*60))
	candidate, err := application.CandidateServicesFactory.OpenWorkspace(waveEightCandidateWorkspace, func() time.Time { return clockTime })
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if err := candidate.PhaseService.StartPhase(sharedmodels.PhaseIntake); err != nil {
		t.Fatalf("could not start a phase: %v", err)
	}

	candidateForgeStore := storage.NewLocalFileStore(filepath.Join(forgeDirectory, waveEightCandidateWorkspace.ForgeDirectory))
	state, err := sharedrepositories.NewProjectRepository(candidateForgeStore).FindProjectState()
	if err != nil {
		t.Fatalf("could not read the candidate state: %v", err)
	}
	startedAt := state.Phases[sharedmodels.PhaseIntake].StartedAt
	if startedAt == nil || !startedAt.Equal(clockTime) {
		t.Errorf("expected the instant %v in the candidate state, got %v", clockTime, startedAt)
	}
}

// S68 T26 (R12, E36): the deploy wrapper does not block a project that has no research claims.
func TestDeployWrapperDoesNotBlockAProjectWithoutClaims(t *testing.T) {
	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")
	application := newTestApp(t)
	if result := runForge(application, "init", "demo", "--goal", "post to X"); result.exitCode != 0 {
		t.Fatalf("could not init: %s", result.errorOutput)
	}

	_, deployError := application.DeployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	var blocked *monitorerrors.ErrClaimsBlockDeploy
	if errors.As(deployError, &blocked) {
		t.Errorf("a project without claims must not be blocked by claims, got %v", deployError)
	}
	if application.ClaimRecheckService == nil {
		t.Error("expected the claim re-check service behind the deploy wrapper")
	}
}

// waveNineNewScriptedApp builds the App on memory stores with the scripted core and the fake deployer.
func waveNineNewScriptedApp(t *testing.T) *app.App {
	t.Helper()

	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")
	projectDirectory := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(projectDirectory))
	application, err := app.NewAppWithDependencies(types.Config{ProjectDirectory: projectDirectory}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	return application
}

// waveNineRequireFailure fails the test unless the run failed (not exit 0) and its error text holds wantText.
func waveNineRequireFailure(t *testing.T, result commandResult, wantText string) {
	t.Helper()

	if result.exitCode == 0 {
		t.Fatalf("expected a failure, got exit 0:\n%s", result.standardOutput)
	}
	if !strings.Contains(result.errorOutput, wantText) {
		t.Errorf("expected %q in the error output, got %q", wantText, result.errorOutput)
	}
}

// S71 T01 (R01, R02, R04, D02, E08): the App builds the pipeline and the A/B service, and every wave 8 service they
// need is still there (a nil one captured by value would only fail later).
func TestNewAppWithDependenciesBuildsEveryWaveNineService(t *testing.T) {
	application := waveNineNewScriptedApp(t)

	if application.PipelineService == nil || application.BenchABService == nil {
		t.Errorf("a wave 9 service is nil: pipeline %v, bench ab %v", application.PipelineService, application.BenchABService)
	}
	if application.FixLoopService == nil || application.BenchRunnerService == nil || application.BenchScorecardService == nil ||
		application.ProcessRunner == nil || application.EventLogService == nil || application.GapService == nil ||
		application.DesignService == nil || application.BuildService == nil || application.SimulationService == nil ||
		application.AcceptanceService == nil || application.QuoteVerifierService == nil || application.ResearchFacetService == nil {
		t.Errorf("a service the wave 9 services depend on is nil: %+v", application)
	}
	if application.AbsoluteProjectDirectory == "" {
		t.Error("expected the absolute project directory to be set before wave 9 (E04)")
	}
}

// S71 T02 (R05, E01, E27): the root command registers new, resume, research and bench ab, and bench lists ab, run, score.
func TestRootCommandRegistersWaveNineCommands(t *testing.T) {
	rootCommand := cli.NewRootCommand(newTestApp(t))

	for _, path := range [][]string{{"new"}, {"resume"}, {"research"}, {"bench", "ab"}} {
		found, _, err := rootCommand.Find(path)
		if err != nil || found == nil || found.Name() != path[len(path)-1] {
			t.Errorf("expected command for path %v, got %v (error %v)", path, found, err)
		}
	}
	benchCommand, _, _ := rootCommand.Find([]string{"bench"})
	subCommandNames := []string{}
	for _, child := range benchCommand.Commands() {
		subCommandNames = append(subCommandNames, child.Name())
	}
	sort.Strings(subCommandNames)
	if strings.Join(subCommandNames, ",") != "ab,contribute,run,score" {
		t.Errorf("expected bench to list ab, contribute, run and score, got %v", subCommandNames)
	}
	helpResult := runForge(newTestApp(t), "bench", "--help")
	for _, name := range []string{"ab", "run", "score"} {
		if !strings.Contains(helpResult.standardOutput, name) {
			t.Errorf("expected forge bench --help to list %q:\n%s", name, helpResult.standardOutput)
		}
	}
}

// S71 T03 (R06, E03): a bad FORGE_FIX_MAX_TRIES lets the App build; forge resume reaches verify and exits 2 naming it.
func TestNewStopsAtVerifyWithABadFixBudget(t *testing.T) {
	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")
	t.Setenv("FORGE_FIX_MAX_TRIES", "99")
	application, _, _ := waveSevenNewAppWithBuiltReadOnlyProject(t)

	result := runForge(application, "resume")

	if result.exitCode != sharederrors.ExitCodeInvalidInput {
		t.Fatalf("expected exit %d, got %d: %s", sharederrors.ExitCodeInvalidInput, result.exitCode, result.errorOutput)
	}
	if !strings.Contains(result.errorOutput, "FORGE_FIX_MAX_TRIES") {
		t.Errorf("expected FORGE_FIX_MAX_TRIES in %q", result.errorOutput)
	}
}

// S71 T12 (R05, E10; new row, source edge case E10): forge new takes exactly one goal argument.
func TestNewCommandThroughTheRootRefusesAWrongArgumentCount(t *testing.T) {
	application := waveNineNewScriptedApp(t)

	waveNineRequireFailure(t, runForge(application, "new"), "accepts 1 arg(s), received 0")
	waveNineRequireFailure(t, runForge(application, "new", "one goal", "another goal"), "accepts 1 arg(s), received 2")
}

// S71 T13 (R05, E11; new row): the flag sets differ per command, and a missing required flag is a usage failure.
func TestWaveNineCommandsRefuseFlagsTheyDoNotHave(t *testing.T) {
	application := waveNineNewScriptedApp(t)

	waveNineRequireFailure(t, runForge(application, "resume", "--use-defaults"), "unknown flag: --use-defaults")
	waveNineRequireFailure(t, runForge(application, "research", "--use-defaults"), "unknown flag: --use-defaults")
	waveNineRequireFailure(t, runForge(application, "bench", "ab", "--baseline", "A"), "candidate")
}

// S71 T14 (R05, E15; new row): forge resume and forge research in a folder without a project exit 3 (not found).
func TestResumeAndResearchWithoutAProjectExitNotFound(t *testing.T) {
	application := waveNineNewScriptedApp(t)

	for _, commandName := range []string{"resume", "research"} {
		result := runForge(application, commandName)
		if result.exitCode != sharederrors.ExitCodeNotFound {
			t.Errorf("forge %s: expected exit %d, got %d: %s", commandName, sharederrors.ExitCodeNotFound, result.exitCode, result.errorOutput)
		}
	}
}

// S71 T15 (R05, E27; new row): every wave 9 command is registered once, and forge --help still works.
func TestRootCommandRegistersEachWaveNineCommandOnce(t *testing.T) {
	rootCommand := cli.NewRootCommand(newTestApp(t))

	rootNameCounts := map[string]int{}
	for _, child := range rootCommand.Commands() {
		rootNameCounts[child.Name()]++
	}
	for _, name := range []string{"new", "resume", "research", "bench"} {
		if rootNameCounts[name] != 1 {
			t.Errorf("expected exactly one root command %q, got %d", name, rootNameCounts[name])
		}
	}
	benchCommand, _, _ := rootCommand.Find([]string{"bench"})
	benchNameCounts := map[string]int{}
	for _, child := range benchCommand.Commands() {
		benchNameCounts[child.Name()]++
	}
	if benchNameCounts["ab"] != 1 {
		t.Errorf("expected exactly one bench ab command, got %d", benchNameCounts["ab"])
	}
	helpResult := runForge(newTestApp(t), "--help")
	if helpResult.exitCode != 0 || !strings.Contains(helpResult.standardOutput, "research") {
		t.Errorf("expected forge --help to exit 0 and list research, got %d:\n%s", helpResult.exitCode, helpResult.standardOutput)
	}
}

// S71 T16 (R05, E23; new row): forge bench ab with --workers 0 exits 2 and names the flag instead of running.
func TestBenchABWithZeroWorkersExitsInvalidInput(t *testing.T) {
	application := waveNineNewScriptedApp(t)

	result := runForge(application, "bench", "ab", "--baseline", "A", "--candidate", "B", "--workers", "0")

	if result.exitCode != sharederrors.ExitCodeInvalidInput {
		t.Fatalf("expected exit %d, got %d: %s", sharederrors.ExitCodeInvalidInput, result.exitCode, result.errorOutput)
	}
	if !strings.Contains(result.errorOutput, "workers") {
		t.Errorf("expected the error to name workers, got %q", result.errorOutput)
	}
}

// S71 T11 and T17 (R08, E30): the feature README records wave 9 as wired and S31 T34 as NOT RUN with its reason.
func TestFeatureReadmeRecordsWaveNineWiringAndTheNotRunRow(t *testing.T) {
	readmeBytes, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "features", "002-forge-v1", "README.md"))
	if err != nil {
		t.Fatalf("could not read the feature README: %v", err)
	}
	readmeText := string(readmeBytes)

	if !strings.Contains(readmeText, "wire-wave-9") {
		t.Error("expected a wire-wave-9 row in the Wiring status")
	}
	notRunLine := ""
	for _, line := range strings.Split(readmeText, "\n") {
		if strings.Contains(line, "S31 T34") {
			notRunLine = line
		}
	}
	if !strings.Contains(notRunLine, "NOT RUN") || !strings.Contains(notRunLine, "no lazy Python sidecar client is specified") {
		t.Errorf("expected S31 T34 recorded NOT RUN with its reason, got %q", notRunLine)
	}
	for _, command := range []string{"forge new", "forge resume", "forge research", "forge bench ab"} {
		if !strings.Contains(readmeText, command) {
			t.Errorf("expected the README to list %q", command)
		}
	}
}

// S73 T01 (R01, R02): the App builds the exec service.
func TestNewAppWithDependenciesBuildsTheExecService(t *testing.T) {
	application, err := app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if application.ExecService == nil {
		t.Fatal("the ExecService field of the App is nil")
	}
}

// S73 T02 (R03, E01): the root command has exec with its five flags; exec without --json exits 2 with no stdout.
func TestRootCommandRegistersExec(t *testing.T) {
	application := newTestApp(t)
	rootCommand := cli.NewRootCommand(application)

	execCommand, _, findError := rootCommand.Find([]string{"exec"})

	if findError != nil || execCommand == nil || execCommand.Name() != "exec" {
		t.Fatalf("the root command does not resolve exec: %v", findError)
	}
	for _, flagName := range []string{"json", "answers", "persona", "output-schema", "stop-after"} {
		if execCommand.Flags().Lookup(flagName) == nil {
			t.Errorf("exec has no --%s flag", flagName)
		}
	}
	result := runForge(application, "exec", "goal")
	if result.exitCode != 2 {
		t.Errorf("expected exit 2 without --json, got %d (stderr %q)", result.exitCode, result.errorOutput)
	}
	if result.standardOutput != "" {
		t.Errorf("expected empty stdout, got %q", result.standardOutput)
	}
}

// waveTwelveNewScriptedApp builds the App on memory stores with the scripted core and the fake deployer.
func waveTwelveNewScriptedApp(t *testing.T) *app.App {
	t.Helper()

	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")
	projectDirectory := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(projectDirectory))
	application, err := app.NewAppWithDependencies(types.Config{ProjectDirectory: projectDirectory}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the test app: %v", err)
	}
	return application
}

// S85 T01 (R01, R13, E11): the App builds with no error; every wave 12 field is set; one ablated pipeline per ablation name.
func TestNewAppWithDependenciesBuildsEveryWaveTwelveService(t *testing.T) {
	application := waveTwelveNewScriptedApp(t)

	if application.NorthStarService == nil || application.NoResearchSpecLintService == nil || application.AblatedBenchRunnerService == nil ||
		application.BenchContributionService == nil || application.LiveProbeService == nil || application.ProbeDeployService == nil ||
		application.SpecDiagramService == nil || application.LabelEvalCaseService == nil || application.DisclosingDesignService == nil ||
		application.FailureNotificationQueryService == nil || application.FailureNotificationService == nil {
		t.Errorf("a wave 12 service is nil: %+v", application)
	}
	if len(application.AblatedPipelineServices) != len(benchmodels.Ablations) {
		t.Fatalf("expected %d ablated pipelines, got %d", len(benchmodels.Ablations), len(application.AblatedPipelineServices))
	}
	for _, ablation := range benchmodels.Ablations {
		if application.AblatedPipelineServices[ablation.Name] == nil {
			t.Errorf("no ablated pipeline for %q", ablation.Name)
		}
	}
}

// S85 T02 (R02, R12, E10): an unsourced rate_limit is an L0-06 error for the live lint and an
// "ablated (no-research):" warning for the no-research lint; forge lint before any build prints what S12 printed.
func TestLintBeforeBuildIsUnchangedAndNoResearchLintWarnsOnlyOnRuleL006(t *testing.T) {
	forgeFileStore := testutil.NewMemoryStoreWithSpec(t, "lint_l0_06_rate_limit_unknown_claim.yaml", "spec.yaml")
	if err := intakerepositories.NewIntentRepository(forgeFileStore).SaveIntent(testutil.NewXPostingIntent()); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
	application, err := app.NewAppWithDependencies(types.Config{}, forgeFileStore, storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the test app: %v", err)
	}

	liveReport, liveError := application.SpecLintService.LintSpec("spec.yaml")
	ablatedReport, ablatedError := application.NoResearchSpecLintService.LintSpec("spec.yaml")

	if liveError == nil {
		t.Error("expected the live lint to fail on rule L0-06")
	}
	liveRuleSix := waveTwelveFindingsOfRule(liveReport, "L0-06")
	if len(liveRuleSix) == 0 || liveRuleSix[0].Severity != "error" {
		t.Errorf("expected an L0-06 error from the live lint, got %+v", liveReport.Findings)
	}
	ablatedRuleSix := waveTwelveFindingsOfRule(ablatedReport, "L0-06")
	if len(ablatedRuleSix) == 0 || ablatedRuleSix[0].Severity != "warning" || !strings.HasPrefix(ablatedRuleSix[0].Message, "ablated (no-research):") {
		t.Errorf("expected an L0-06 ablated warning, got %+v (error %v)", ablatedReport.Findings, ablatedError)
	}
	if len(liveReport.Findings) != len(ablatedReport.Findings) {
		t.Errorf("expected the same number of findings, live %d, no-research %d", len(liveReport.Findings), len(ablatedReport.Findings))
	}
	before := runForge(waveThreeNewAppWithXPostingProject(t, 15), "lint")
	if before.exitCode != 0 || !strings.Contains(before.standardOutput, "18 rules") {
		t.Errorf("expected forge lint before a build to print what S12 printed, got %d:\n%s", before.exitCode, before.standardOutput)
	}
}

// waveTwelveFindingsOfRule returns the findings of one rule id.
func waveTwelveFindingsOfRule(report designmodels.LintReport, ruleID string) []designmodels.LintFinding {
	found := []designmodels.LintFinding{}
	for _, finding := range report.Findings {
		if finding.RuleID == ruleID {
			found = append(found, finding)
		}
	}
	return found
}

// S85 T03 (R03, R06, E15, E16, E20): the design service is the disclosing decorator; the deploy service is the probe chain.
func TestDesignServiceIsTheDisclosingDecoratorAndDeployServiceIsTheProbeChain(t *testing.T) {
	application := waveTwelveNewScriptedApp(t)

	if application.DisclosingDesignService == nil || application.DesignService != types.DesignService(application.DisclosingDesignService) {
		t.Error("expected App.DesignService to be App.DisclosingDesignService")
	}
	if application.ProbeDeployService == nil || application.DeployService == nil ||
		application.DeployService != types.DeployService(application.ProbeDeployService) {
		t.Error("expected App.DeployService to be App.ProbeDeployService")
	}
}

// waveTwelveSeedAblatedVerifyApproval passes every phase before verify and records the verify gate with a note.
func waveTwelveSeedAblatedVerifyApproval(t *testing.T, forgeFileStore types.FileStore, notes ...string) {
	t.Helper()

	phaseService := shared.NewPhaseService(sharedrepositories.NewProjectRepository(forgeFileStore),
		sharedrepositories.NewAuditRepository(forgeFileStore), testutil.DiscardLogger(), time.Now)
	if err := phaseService.StartPhase(sharedmodels.PhaseVerify); err != nil {
		t.Fatalf("could not start verify: %v", err)
	}
	for _, note := range notes {
		gate := sharedmodels.GateRecord{Gate: sharedmodels.GateVerifyThresholds, Decision: sharedmodels.GateDecisionApproved,
			DecidedBy: sharedmodels.GateDeciderVerifier, DecidedAt: time.Now().UTC(), Note: note}
		if err := phaseService.RecordGate(gate); err != nil {
			t.Fatalf("could not record the verify gate: %v", err)
		}
	}
	if err := phaseService.CompletePhase(sharedmodels.PhaseVerify); err != nil {
		t.Fatalf("could not complete verify: %v", err)
	}
}

// S85 T03a (R06, E13): the S75 guard is inside the App's deploy chain: an ablated verify approval makes deploy exit 5
// naming verify_thresholds and writes no deployment.json; a newer plain approval is no longer refused by the guard.
func TestDeployThroughTheAppRefusesAnAblatedVerifyApproval(t *testing.T) {
	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")
	ablatedNote := "ablated (l1-only): verdict pass on mandatory layers L0, L1; L2, L3, L4 skipped (ablation)"
	application, forgeFileStore, _ := waveSevenNewAppWithBuiltReadOnlyProject(t)
	waveTwelveSeedAblatedVerifyApproval(t, forgeFileStore, ablatedNote)

	refused := runForge(application, "deploy")

	if refused.exitCode != sharederrors.ExitCodeGateNotPassed || !strings.Contains(refused.errorOutput, "verify_thresholds") {
		t.Errorf("expected exit 5 naming verify_thresholds, got %d: %s", refused.exitCode, refused.errorOutput)
	}
	deploymentExists, err := forgeFileStore.FileExists("deploy/deployment.json")
	if err != nil || deploymentExists {
		t.Errorf("expected no deployment.json (exists %v, error %v)", deploymentExists, err)
	}
	cleanApplication, cleanFileStore, _ := waveSevenNewAppWithBuiltReadOnlyProject(t)
	waveTwelveSeedAblatedVerifyApproval(t, cleanFileStore, ablatedNote, "reviewed by the user")

	cleared := runForge(cleanApplication, "deploy")

	if strings.Contains(cleared.errorOutput, "ablated") {
		t.Errorf("expected a newer plain approval to clear the S75 guard, got: %s", cleared.errorOutput)
	}
}

// S85 T04 (R04): forge report through the App adds the workflow diagram section when the report holds the spec hash.
func TestReportPageHasTheDiagramThroughTheApp(t *testing.T) {
	forgeFileStore := testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml")
	application, err := app.NewAppWithDependencies(types.Config{}, forgeFileStore, storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the test app: %v", err)
	}
	spec, err := application.SpecService.GetSpec("spec.yaml")
	if err != nil {
		t.Fatalf("could not load the spec: %v", err)
	}
	specHash, err := application.SpecService.SpecHash(spec)
	if err != nil {
		t.Fatalf("could not hash the spec: %v", err)
	}
	report := testutil.NewTestVerifyReport()
	report.SpecHash = specHash
	reportPath, err := verifyrepositories.NewReportRepository(forgeFileStore).SaveReport(report)
	if err != nil {
		t.Fatalf("could not save the report: %v", err)
	}

	result := runForge(application, "report")

	if result.exitCode != 0 {
		t.Fatalf("expected exit 0, got %d: %s", result.exitCode, result.errorOutput)
	}
	pageBytes, err := forgeFileStore.ReadFile(strings.TrimSuffix(reportPath, ".json") + ".html")
	if err != nil || !strings.Contains(string(pageBytes), "Workflow diagram") {
		t.Errorf("expected the page to hold Workflow diagram (error %v)", err)
	}
}

// S85 T05 (R05, R15, E04): the live probe service and the update service are built; a candidate App builds too.
func TestLiveProbeServiceIsBuiltAndCandidateAppsBuildToo(t *testing.T) {
	application, _, forgeDirectory := waveEightNewLiveApp(t)
	waveEightSeedCandidateProject(t, forgeDirectory, waveEightCandidateWorkspace)

	_, openError := application.CandidateServicesFactory.OpenWorkspace(waveEightCandidateWorkspace, testutil.FixedClock())

	if application.UpdateService == nil || application.LiveProbeService == nil {
		t.Errorf("expected the update and live probe services, got %v and %v", application.UpdateService, application.LiveProbeService)
	}
	if openError != nil {
		t.Errorf("expected the candidate App to build, got %v", openError)
	}
}

// S85 T06 (R07, R14): the root command has every new command and flag.
func TestRootCommandRegistersWaveTwelveCommands(t *testing.T) {
	rootCommand := cli.NewRootCommand(newTestApp(t))

	for _, path := range [][]string{{"probe"}, {"diagram"}, {"metrics", "north-star"}, {"eval", "labels"},
		{"bench", "contribute"}, {"design", "pick"}, {"design", "data-handling"}} {
		found, _, err := rootCommand.Find(path)
		if err != nil || found == nil || found.Name() != path[len(path)-1] {
			t.Errorf("expected command for path %v, got %v (error %v)", path, found, err)
		}
	}
	for _, flagCase := range []struct {
		path []string
		flag string
	}{{[]string{"deploy"}, "probe"}, {[]string{"exec"}, "ablation"}, {[]string{"bench", "ab"}, "ablation"}} {
		found, _, _ := rootCommand.Find(flagCase.path)
		if found == nil || found.Flags().Lookup(flagCase.flag) == nil {
			t.Errorf("expected %v to have the flag --%s", flagCase.path, flagCase.flag)
		}
	}
}

// S85 T07 (R14, E02): at every level of the command tree each name appears once.
func TestNoCommandNameIsRegisteredTwice(t *testing.T) {
	rootCommand := cli.NewRootCommand(newTestApp(t))

	waveTwelveCountNames(t, rootCommand, "forge")
}

// waveTwelveCountNames fails when a command has two children with one name, then walks the children.
func waveTwelveCountNames(t *testing.T, parent *cobra.Command, path string) {
	t.Helper()

	counts := map[string]int{}
	for _, child := range parent.Commands() {
		counts[child.Name()]++
		if counts[child.Name()] == 2 {
			t.Errorf("the command %q is registered twice under %q", child.Name(), path)
		}
	}
	for _, child := range parent.Commands() {
		waveTwelveCountNames(t, child, path+" "+child.Name())
	}
}

// S85 T08 (R08, E28): an unseen notification shows once in forge runs; a second runs and forge monitor show no block.
func TestRunsAndMonitorShowAnUnseenNotificationOnce(t *testing.T) {
	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")
	forgeFileStore := storage.NewMemoryFileStore()
	application, err := app.NewAppWithDependencies(types.Config{}, forgeFileStore, storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the test app: %v", err)
	}
	notification := monitormodels.Notification{SchemaVersion: monitormodels.CurrentNotificationSchemaVersion, Key: "auth_error:run-1",
		Event: monitormodels.NotificationEventAuthError, Channel: "email", Delivery: monitormodels.NotificationDeliveryLocalFile,
		RunID: "run-1", At: testutil.FixedTime, Message: "credentials stopped working in run-1 (unauthorized)"}
	if err := monitorrepositories.NewNotificationRepository(forgeFileStore).AppendNotification(notification); err != nil {
		t.Fatalf("could not append the notification: %v", err)
	}

	first := runForge(application, "runs")
	second := runForge(application, "runs")
	monitor := runForge(application, "monitor")

	if !strings.Contains(first.standardOutput, "Notifications (1 new):") {
		t.Errorf("expected the first runs to show the notification, got %d:\n%s%s", first.exitCode, first.standardOutput, first.errorOutput)
	}
	if strings.Contains(second.standardOutput, "Notifications (") || strings.Contains(monitor.standardOutput, "Notifications (") {
		t.Errorf("expected no block the second time:\n%s\n%s", second.standardOutput, monitor.standardOutput)
	}
}

// S85 T09 (R06, R08, E03, E29): approve and reject go through the decorated chain; a run that waits for no
// approval gives S51's error and exit code and writes no notification.
func TestApproveAndRejectUseTheDecoratedChain(t *testing.T) {
	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")
	forgeFileStore := storage.NewMemoryFileStore()
	application, err := app.NewAppWithDependencies(types.Config{}, forgeFileStore, storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the test app: %v", err)
	}

	rejected := runForge(application, "reject", "run-20261209T010000-a1b2c3", "--node", "publish")

	if rejected.exitCode == 0 {
		t.Fatalf("expected a failure for a run that waits for no approval:\n%s", rejected.standardOutput)
	}
	if rejected.exitCode == sharederrors.ExitCodeInternalError {
		t.Errorf("expected S51's typed error and exit code, got the generic exit: %s", rejected.errorOutput)
	}
	notificationsExist, err := forgeFileStore.FileExists("notifications.jsonl")
	if err != nil || notificationsExist {
		t.Errorf("expected no notifications.jsonl (exists %v, error %v)", notificationsExist, err)
	}
	if application.FailureNotificationService == nil || application.DeployService == nil {
		t.Error("expected the notification service and the decorated deploy service")
	}
}

// S85 T10 (R09, D13, E24): metrics north-star with no argument measures the project folder; a missing folder exits 3.
func TestMetricsNorthStarDefaultsToTheProjectFolder(t *testing.T) {
	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")
	// D13: the forge folder sits inside the project folder, which is the default layout.
	projectDirectory := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(projectDirectory))
	forgeDirectory := filepath.Join(projectDirectory, ".forge")
	liveConfig := types.Config{ForgeDirectory: forgeDirectory, ProjectDirectory: projectDirectory}
	application, err := app.NewAppWithDependencies(liveConfig, storage.NewLocalFileStore(forgeDirectory),
		storage.NewLocalFileStore(projectDirectory), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the live app: %v", err)
	}
	if result := runForge(application, "init", "demo", "--goal", "post to X"); result.exitCode != 0 {
		t.Fatalf("could not init: %s", result.errorOutput)
	}

	measured := runForge(application, "metrics", "north-star")
	missing := runForge(application, "metrics", "north-star", filepath.Join(t.TempDir(), "nope"))

	if measured.exitCode != 0 || !strings.Contains(measured.standardOutput, "North star:") {
		t.Errorf("expected exit 0 and North star:, got %d:\n%s%s", measured.exitCode, measured.standardOutput, measured.errorOutput)
	}
	if missing.exitCode != sharederrors.ExitCodeNotFound {
		t.Errorf("expected exit 3 for a missing folder, got %d: %s", missing.exitCode, missing.errorOutput)
	}
}

// S85 T11 (R10, E26): eval labels is registered, an unknown flag exits 2, and eval --help lists labels.
func TestEvalLabelsIsRegisteredAndRejectsUnknownFlags(t *testing.T) {
	application := newTestApp(t)

	flagResult := runForge(application, "eval", "labels", "--nope")
	helpResult := runForge(application, "eval", "--help")

	if flagResult.exitCode != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit 2 for an unknown flag, got %d: %s", flagResult.exitCode, flagResult.errorOutput)
	}
	if helpResult.exitCode != 0 || !strings.Contains(helpResult.standardOutput, "labels") {
		t.Errorf("expected eval --help to list labels, got %d:\n%s", helpResult.exitCode, helpResult.standardOutput)
	}
}

// S85 T12 (R11, E32): bench lists run, score, ab and contribute; contribute without --consent exits 5 and writes nothing.
func TestBenchHelpListsContribute(t *testing.T) {
	forgeFileStore := storage.NewMemoryFileStore()
	application, err := app.NewAppWithDependencies(types.Config{}, forgeFileStore, storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the test app: %v", err)
	}

	helpResult := runForge(application, "bench", "--help")
	contributeResult := runForge(application, "bench", "contribute", "run-20261209T010000-a1b2c3", "--category", "social_posting", "--difficulty", "medium")

	for _, name := range []string{"run", "score", "ab", "contribute"} {
		if !strings.Contains(helpResult.standardOutput, name) {
			t.Errorf("expected forge bench --help to list %q:\n%s", name, helpResult.standardOutput)
		}
	}
	if contributeResult.exitCode != sharederrors.ExitCodeGateNotPassed {
		t.Errorf("expected exit 5 without --consent, got %d: %s", contributeResult.exitCode, contributeResult.errorOutput)
	}
	written, err := forgeFileStore.ListFiles("contributions")
	if err != nil || len(written) != 0 {
		t.Errorf("expected nothing written (files %v, error %v)", written, err)
	}
}

// S85 T13 (R12, E05, E11): an unknown ablation exits 2 before any run; with a bad fix budget the ablated and the
// plain exec fail the same way.
func TestExecWithAnUnknownAblationExitsTwoAndABadFixBudgetFailsTheSameWay(t *testing.T) {
	application := waveTwelveNewScriptedApp(t)

	unknown := runForge(application, "exec", "--json", "--ablation", "bogus", "--", "post to X")

	if unknown.exitCode != sharederrors.ExitCodeInvalidInput || !strings.Contains(unknown.errorOutput, "invalid ablation") {
		t.Errorf("expected exit 2 with an invalid ablation message, got %d: %s", unknown.exitCode, unknown.errorOutput)
	}
	t.Setenv("FORGE_FIX_MAX_TRIES", "99")
	badBudgetApp := waveTwelveNewScriptedApp(t)
	plain := runForge(badBudgetApp, "exec", "--json", "--", "post to X")
	ablated := runForge(badBudgetApp, "exec", "--json", "--ablation", "no-research", "--", "post to X")
	if plain.exitCode != ablated.exitCode {
		t.Errorf("expected the same exit code, plain %d, ablated %d", plain.exitCode, ablated.exitCode)
	}
	// An ablated exec outside a ForgeBench task workspace is refused first (S75 R36), so the bad budget itself
	// is proven in internal/app (TestABadFixBudgetGivesBothFixLoopsTheSameStandIn).
	if !strings.Contains(ablated.errorOutput, "invalid ablation") {
		t.Errorf("expected the ablated run to be refused outside a bench workspace, got %q", ablated.errorOutput)
	}
}
