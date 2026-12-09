package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters"
	"harness_cli/internal/app"
	"harness_cli/internal/apperrors"
	"harness_cli/internal/config"
	"harness_cli/internal/models"
	"harness_cli/internal/repositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services"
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

// wireSyntheticSecret is the S13 example key. It matches rule anthropic_api_key and is not a real key.
const wireSyntheticSecret = "sk-ant-a1B2a1B2a1B2a1B2a1B2a1B2"

// wireRecordingCoreAdapter is a fake core that counts Close calls and can make Close fail.
type wireRecordingCoreAdapter struct {
	closeCalls int
	closeError error
}

func (adapter *wireRecordingCoreAdapter) Run(ctx context.Context, request adapters.AgentRunRequest, sink adapters.EventSink) (adapters.AgentRunResult, error) {
	return adapters.AgentRunResult{}, nil
}

func (adapter *wireRecordingCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	return "", nil
}

func (adapter *wireRecordingCoreAdapter) Close(ctx context.Context) error {
	adapter.closeCalls++
	return adapter.closeError
}

// wireRunAndClose runs runAndClose and captures what it printed, like runForge does for RunWithApp.
func wireRunAndClose(application *app.App, arguments ...string) commandResult {
	var standardOutput, errorOutput bytes.Buffer
	exitCode := runAndClose(application, arguments, &standardOutput, &errorOutput)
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
	if apperrors.ExitCodeFor(err) != wantExitCode {
		t.Errorf("expected exit code %d, got %d (%v)", wantExitCode, apperrors.ExitCodeFor(err), err)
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
	rootCommand := NewRootCommand(application)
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

	_, runError := application.CoreAdapter.Run(context.Background(), adapters.AgentRunRequest{}, nil)
	_, forkError := application.CoreAdapter.Fork(context.Background(), "session")

	wireRequireExitCodeAndText(t, runError, apperrors.ExitCodeInvalidInput, "FORGE_CORE")
	wireRequireExitCodeAndText(t, forkError, apperrors.ExitCodeInvalidInput, "FORGE_CORE")
	if err := application.CoreAdapter.Close(context.Background()); err != nil {
		t.Errorf("Close of the stand-in core must return nil, got %v", err)
	}
}

// T03 (R08, E02): a bad FORGE_JUDGE does not stop the App; the judge fails on first use with exit 2.
func TestBadJudgeSettingGivesAJudgeThatFailsOnFirstUse(t *testing.T) {
	t.Setenv("FORGE_JUDGE", "gpt")
	application := newTestApp(t)

	_, judgeError := application.JudgeAdapter.Judge(context.Background(), adapters.JudgeRequest{})

	wireRequireExitCodeAndText(t, judgeError, apperrors.ExitCodeInvalidInput, "FORGE_JUDGE")
	if result := runForge(application, "version"); result.exitCode != apperrors.ExitCodeSuccess {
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

	if result.exitCode != apperrors.ExitCodeSuccess {
		t.Errorf("expected exit 0, got %d: %s", result.exitCode, result.errorOutput)
	}
	if recordingCore.closeCalls != 1 {
		t.Errorf("expected one Close call, got %d", recordingCore.closeCalls)
	}
}

// T05 (R09, E05): a close failure after a successful command is printed and sets the exit code.
func TestRunAndCloseReportsACloseFailure(t *testing.T) {
	closeError := apperrors.NewErrBuildingApplication("core", errors.New("stuck"))
	application, _ := wireAppWithRecordingCore(t, closeError)

	result := wireRunAndClose(application, "version")

	if result.exitCode != apperrors.ExitCodeInternalError {
		t.Errorf("expected exit %d, got %d", apperrors.ExitCodeInternalError, result.exitCode)
	}
	if !strings.Contains(result.errorOutput, "Error: could not start forge: core: stuck") {
		t.Errorf("unexpected stderr %q", result.errorOutput)
	}
}

// T06 (R09, E06, E07): the command's exit code wins when Close also fails; a working Close changes nothing.
func TestRunAndCloseKeepsTheCommandExitCodeWhenCloseAlsoFails(t *testing.T) {
	closeError := apperrors.NewErrBuildingApplication("core", errors.New("stuck"))
	failingApplication, _ := wireAppWithRecordingCore(t, closeError)

	failingResult := wireRunAndClose(failingApplication, "status")

	if failingResult.exitCode != apperrors.ExitCodeNotFound {
		t.Errorf("expected exit %d, got %d", apperrors.ExitCodeNotFound, failingResult.exitCode)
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

	if result.exitCode != apperrors.ExitCodeNotFound {
		t.Errorf("expected exit %d, got %d", apperrors.ExitCodeNotFound, result.exitCode)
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
	eventData, _ := json.Marshal(map[string]string{"text": "my key is " + wireSyntheticSecret})
	runID := "run-20261128T090000-a1b2c3"

	emitError := application.EventLogService.Emit(adapters.Event{RunID: runID, Type: adapters.EventTypeAssistantText, Data: eventData})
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
		if result.exitCode != apperrors.ExitCodeSuccess {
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

		_, runError := application.CoreAdapter.Run(context.Background(), adapters.AgentRunRequest{}, nil)

		wireRequireExitCodeAndText(t, runError, apperrors.ExitCodeInvalidInput, "FORGE_SIDECAR_TIMEOUT")
	}
}

// T21 (E04): with a bad core and a bad judge together, the judge error still names FORGE_JUDGE.
func TestBadCoreAndBadJudgeTogetherStillNameTheJudgeSetting(t *testing.T) {
	t.Setenv("FORGE_CORE", "nope")
	t.Setenv("FORGE_JUDGE", "gpt")
	application := newTestApp(t)

	_, judgeError := application.JudgeAdapter.Judge(context.Background(), adapters.JudgeRequest{})

	wireRequireExitCodeAndText(t, judgeError, apperrors.ExitCodeInvalidInput, "FORGE_JUDGE")
}

// T22 (E06): a corrupt judge profile keeps the App building; the judge returns the profile error on first use.
func TestCorruptJudgeProfileGivesAJudgeThatFailsOnFirstUse(t *testing.T) {
	forgeFileStore := storage.NewMemoryFileStore()
	if err := forgeFileStore.WriteFile("profiles/judge.yaml", []byte("name: [unclosed\n  : :")); err != nil {
		t.Fatal(err)
	}

	application, err := app.NewAppWithDependencies(config.Config{}, forgeFileStore, storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("a corrupt judge profile must not stop the App: %v", err)
	}
	_, judgeError := application.JudgeAdapter.Judge(context.Background(), adapters.JudgeRequest{})

	if judgeError == nil {
		t.Fatal("expected the judge stand-in to return the profile error")
	}
	if apperrors.ExitCodeFor(judgeError) != apperrors.ExitCodeInvalidInput || !strings.Contains(judgeError.Error(), "judge") {
		t.Errorf("expected an invalid-profile error naming judge, got %v", judgeError)
	}
}

// T23 (E12, E13): a failing command (unknown command) still closes the core exactly once.
func TestRunAndCloseClosesTheCoreWhenTheCommandFails(t *testing.T) {
	application, recordingCore := wireAppWithRecordingCore(t, nil)

	result := wireRunAndClose(application, "no-such-command")

	if result.exitCode == apperrors.ExitCodeSuccess {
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

	if result.exitCode != apperrors.ExitCodeInternalError {
		t.Errorf("expected exit %d, got %d", apperrors.ExitCodeInternalError, result.exitCode)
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

	printErrorAndGetExitCode(&errorOutput, joinedError)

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

	emitError := application.EventLogService.Emit(adapters.Event{RunID: runID, Type: adapters.EventTypeToolCall, Data: eventData})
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
	if err := repositories.NewIntentRepository(forgeFileStore).SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
	if err := repositories.NewResearchRepository(forgeFileStore).AppendClaims(testutil.NewXPostingClaims()); err != nil {
		t.Fatalf("could not append the claims: %v", err)
	}
	application, err := app.NewAppWithDependencies(config.Config{}, forgeFileStore, storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the test app: %v", err)
	}
	return application
}

// S28 T01 (R01, R03, R04, E11): the App builds with the cost, slot and use-policy services and an absolute project folder.
func TestNewAppWithDependenciesBuildsEveryWaveThreeService(t *testing.T) {
	application, err := app.NewAppWithDependencies(config.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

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

	application, err := app.NewAppWithDependencies(config.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected the app to build, got %v", err)
	}
	if application.UsePolicyService == nil {
		t.Error("expected a use-policy service")
	}
}

// S28 T03 (R02, E03, E04): lint through the App runs all nine rules and L0-08 fails an over-budget project.
func TestLintThroughTheAppRunsAllNineRules(t *testing.T) {
	passing := runForge(waveThreeNewAppWithXPostingProject(t, 15), "lint")
	failing := runForge(waveThreeNewAppWithXPostingProject(t, 0.01), "lint")

	if passing.exitCode != apperrors.ExitCodeSuccess || !strings.Contains(passing.standardOutput, "9 rules") {
		t.Errorf("expected exit 0 and 9 rules, got %d:\n%s%s", passing.exitCode, passing.standardOutput, passing.errorOutput)
	}
	if failing.exitCode != apperrors.ExitCodeCheckFailed || !strings.Contains(failing.standardOutput, "error L0-08") {
		t.Errorf("expected exit 6 and error L0-08, got %d:\n%s%s", failing.exitCode, failing.standardOutput, failing.errorOutput)
	}
}

// S36 T01 (R01): the App builds the six wave 4 services and one Node runner, and the Node command defaults to node.
func TestNewAppWithDependenciesBuildsWaveFourServices(t *testing.T) {
	t.Setenv("FORGE_NODE_COMMAND", "")
	t.Setenv("FORGE_CORE", "scripted")

	application, err := app.NewAppWithDependencies(config.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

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
	rootCommand := NewRootCommand(newTestApp(t))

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
	rootCommand := NewRootCommand(newTestApp(t))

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

	application, err := app.NewAppWithDependencies(config.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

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

	application, err := app.NewAppWithDependencies(config.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil {
		t.Fatalf("expected the wave 5 wiring not to fail start-up, got %v", err)
	}
	if application.LLMEvalService == nil || application.SimulationService == nil {
		t.Errorf("expected the LLM eval and simulation services, got %+v", application)
	}
}

// S45 T02 (R03): gaps, gaps decide, design, design pick, diff and simulate are registered.
func TestRootCommandRegistersWaveFiveCommands(t *testing.T) {
	rootCommand := NewRootCommand(newTestApp(t))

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
	rootCommand := NewRootCommand(newTestApp(t))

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
	rootCommand := NewRootCommand(newTestApp(t))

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
	return app.NewAppWithDependencies(config.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())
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
	rootCommand := NewRootCommand(newTestApp(t))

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
	_, deployError := application.DeployService.Deploy(ctx, models.DeployTargetLocalCron)
	_, undeployError := application.DeployService.Undeploy(ctx)
	_, startError := application.DeployService.StartRun(ctx, false)
	_, decideError := application.DeployService.DecideRun(ctx, models.ApprovalDecision{})
	for name, methodError := range map[string]error{"Deploy": deployError, "Undeploy": undeployError, "StartRun": startError, "DecideRun": decideError} {
		var invalidInput *apperrors.ErrInvalidInput
		if !errors.As(methodError, &invalidInput) || !strings.Contains(methodError.Error(), "FORGE_DEPLOYER") {
			t.Errorf("%s: expected ErrInvalidInput naming FORGE_DEPLOYER, got %v", name, methodError)
			continue
		}
		if invalidInput.ExitCode() != apperrors.ExitCodeInvalidInput {
			t.Errorf("%s: expected exit %d, got %d", name, apperrors.ExitCodeInvalidInput, invalidInput.ExitCode())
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
		if result.exitCode != apperrors.ExitCodeInvalidInput || !strings.Contains(result.errorOutput, "FORGE_DEPLOYER") {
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
		var invalidInput *apperrors.ErrInvalidInput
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

	application, err := app.NewAppWithDependencies(config.Config{ForgeDirectory: "relative-forge"}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	if err != nil || application == nil || application.DeployService == nil {
		t.Fatalf("expected a built App, got %v", err)
	}
}

// S53 T23 (E24): the wave 5 and wave 4 commands still resolve after wave 6 is added.
func TestEarlierWaveCommandsStillRegisteredAfterWaveSix(t *testing.T) {
	rootCommand := NewRootCommand(newTestApp(t))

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
func waveSevenNewAppWithBuiltReadOnlyProject(t *testing.T) (*app.App, storage.FileStore, storage.FileStore) {
	t.Helper()

	forgeFileStore := storage.NewMemoryFileStore()
	projectFileStore := storage.NewMemoryFileStore()
	if err := forgeFileStore.WriteFile("spec.yaml", []byte(waveSevenReadOnlySpecYAML)); err != nil {
		t.Fatalf("could not write the spec: %v", err)
	}
	intentRepository := repositories.NewIntentRepository(forgeFileStore)
	intent := testutil.NewXPostingIntent()
	intent.IrreversibleActions = nil
	intent.SuccessCriteria = intent.SuccessCriteria[:1]
	contentHash, err := services.NewIntentService(intentRepository, testutil.DiscardLogger()).IntentHash(intent)
	if err != nil {
		t.Fatalf("could not hash the intent: %v", err)
	}
	intent.Signature = &models.IntentSignature{SignedBy: "user", SignedAt: time.Now().UTC(), ContentHash: contentHash}
	if err := intentRepository.SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
	projectRepository := repositories.NewProjectRepository(forgeFileStore)
	projectService := services.NewProjectService(projectRepository, testutil.DiscardLogger(), time.Now)
	if _, err := projectService.InitProject(requests.InitProjectRequest{Name: "demo", Goal: "digest rows"}); err != nil {
		t.Fatalf("could not init the project: %v", err)
	}
	phaseService := services.NewPhaseService(projectRepository, repositories.NewAuditRepository(forgeFileStore), testutil.DiscardLogger(), time.Now)
	for _, phaseGate := range models.PipelinePhases() {
		if phaseGate.Phase == models.PhaseVerify {
			break
		}
		waveSevenPassPhase(t, phaseService, phaseGate)
	}
	application, err := app.NewAppWithDependencies(config.Config{}, forgeFileStore, projectFileStore, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the test app: %v", err)
	}
	return application, forgeFileStore, projectFileStore
}

// waveSevenPassPhase starts a phase, approves its gate as the user and completes it.
func waveSevenPassPhase(t *testing.T, phaseService services.PhaseService, phaseGate models.PhaseGate) {
	t.Helper()

	if err := phaseService.StartPhase(phaseGate.Phase); err != nil {
		t.Fatalf("could not start %s: %v", phaseGate.Phase, err)
	}
	gate := models.GateRecord{Gate: phaseGate.Gate, Decision: models.GateDecisionApproved, DecidedBy: models.GateDeciderUser, DecidedAt: time.Now().UTC()}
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

	application, err := app.NewAppWithDependencies(config.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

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

	application, err := app.NewAppWithDependencies(config.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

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

// S61 T03 (R05, E01): an unknown compile target lists the three targets in sorted order.
func TestCompileListsEveryTarget(t *testing.T) {
	application := waveThreeNewAppWithXPostingProject(t, 15)

	result := runForge(application, "compile", "--target", "nope")

	if result.exitCode != apperrors.ExitCodeInvalidInput {
		t.Errorf("expected exit %d, got %d: %s", apperrors.ExitCodeInvalidInput, result.exitCode, result.errorOutput)
	}
	if !strings.Contains(result.errorOutput, "known targets: agent-sdk, n8n, typescript") {
		t.Errorf("expected the sorted target list in %q", result.errorOutput)
	}
}

// S61 T04 (R09, D10, E34, E35): the four wave 7 commands and recipes promote resolve once; recipes keeps list and show.
func TestRootCommandRegistersWaveSevenCommands(t *testing.T) {
	rootCommand := NewRootCommand(newTestApp(t))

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

// S61 T05 (R03, E06 happy path): forge verify through the App writes the HTML page into the project store.
func TestVerifyThroughTheAppWritesTheHTMLPage(t *testing.T) {
	application, _, projectFileStore := waveSevenNewAppWithBuiltReadOnlyProject(t)

	result := runForge(application, "verify")

	if result.exitCode != apperrors.ExitCodeSuccess {
		t.Fatalf("expected exit 0, got %d: %s", result.exitCode, result.errorOutput)
	}
	reportFiles, err := projectFileStore.ListFiles("reports")
	if err != nil {
		t.Fatalf("could not list the project reports folder: %v", err)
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

	application, err := app.NewAppWithDependencies(config.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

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
