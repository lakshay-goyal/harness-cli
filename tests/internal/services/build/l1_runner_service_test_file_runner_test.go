package build_test

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	build "harness_cli/internal/services/build"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/storage"
)

// l1TestFilePath is the test file the single-file tests run.
const l1TestFilePath = "tests/nodes/publish.test.ts"

// l1PassingReport is a report with one passing case.
const l1PassingReport = `<testsuites><testcase name="works"/></testsuites>`

// fakeL1NodeRunner is an adapters.NodeRunner that answers from canned results.
// It records calls only when recordRuns is true (no lock), so use that with one worker only.
type fakeL1NodeRunner struct {
	version        string
	versionError   error
	resultsByPath  map[string]processadapters.NodeRunResult
	runError       error
	onRun          func()
	onCheckVersion func()
	recordRuns     bool
	runRequests    []processadapters.NodeRunRequest
	versionCalls   int
}

// Run returns the canned result of the file named by the last argument.
func (runner *fakeL1NodeRunner) Run(ctx context.Context, request processadapters.NodeRunRequest) (processadapters.NodeRunResult, error) {
	if runner.recordRuns {
		runner.runRequests = append(runner.runRequests, request)
	}
	if runner.onRun != nil {
		runner.onRun()
	}
	if runner.runError != nil {
		return processadapters.NodeRunResult{}, runner.runError
	}
	lastIndex := len(request.Arguments) - 1
	return runner.resultsByPath[request.Arguments[lastIndex]], nil
}

// CheckVersion returns the canned version or version error.
func (runner *fakeL1NodeRunner) CheckVersion(ctx context.Context) (string, error) {
	runner.versionCalls++
	if runner.onCheckVersion != nil {
		runner.onCheckVersion()
	}
	return runner.version, runner.versionError
}

// existsErrorFileStore is a FileStore whose FileExists always fails.
type existsErrorFileStore struct {
	*storage.MemoryFileStore
}

// FileExists always fails.
func (existsErrorFileStore) FileExists(string) (bool, error) {
	return false, errors.New("permission denied")
}

// l1RunnerWithFile builds a test file runner whose store holds the test file and whose node prints stdout.
func l1RunnerWithFile(t *testing.T, stdout string, exitCode int, settings build.NodeTestFileRunnerSettings) (*build.NodeTestFileRunner, *fakeL1NodeRunner) {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(l1TestFilePath, []byte("// test")); err != nil {
		t.Fatalf("could not write the test file: %v", err)
	}
	fakeRunner := &fakeL1NodeRunner{
		version:       "v22.18.0",
		recordRuns:    true,
		resultsByPath: map[string]processadapters.NodeRunResult{l1TestFilePath: {ExitCode: exitCode, Stdout: []byte(stdout)}},
	}
	return build.NewNodeTestFileRunner(fakeRunner, fileStore, settings), fakeRunner
}

// l1FailureMessages returns the message of every failure.
func l1FailureMessages(result verifymodels.NodeResult) []string {
	messages := []string{}
	for _, failure := range result.Failures {
		messages = append(messages, failure.Message)
	}
	return messages
}

// T05 (R11): node starts in the project root with the four arguments, no environment and the timeout.
func TestRunTestFileStartsNodeWithTheJUnitReporterInTheProjectRoot(t *testing.T) {
	nodeTestFileRunner, fakeRunner := l1RunnerWithFile(t, l1PassingReport, 0, build.NodeTestFileRunnerSettings{})

	if _, err := nodeTestFileRunner.RunTestFile(context.Background(), l1TestFilePath); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(fakeRunner.runRequests) != 1 {
		t.Fatalf("Run called %d times, want 1", len(fakeRunner.runRequests))
	}
	request := fakeRunner.runRequests[0]
	wantArguments := []string{"--test", "--test-reporter=junit", "--test-reporter-destination=stdout", l1TestFilePath}
	if request.Directory != "memory://" || !reflect.DeepEqual(request.Arguments, wantArguments) || request.Environment != nil {
		t.Errorf("request = %+v", request)
	}
	if request.Timeout != build.DefaultNodeTestFileTimeout {
		t.Errorf("default timeout = %v", request.Timeout)
	}
	if build.DefaultNodeTestFileTimeout != 5*time.Minute {
		t.Errorf("DefaultNodeTestFileTimeout = %v, want 5m", build.DefaultNodeTestFileTimeout)
	}
	if !reflect.DeepEqual(build.NodeTestArguments(l1TestFilePath), wantArguments) {
		t.Errorf("NodeTestArguments = %v", build.NodeTestArguments(l1TestFilePath))
	}

	customRunner, customFake := l1RunnerWithFile(t, l1PassingReport, 0, build.NodeTestFileRunnerSettings{Timeout: 7 * time.Second})
	if _, err := customRunner.RunTestFile(context.Background(), l1TestFilePath); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if customFake.runRequests[0].Timeout != 7*time.Second {
		t.Errorf("custom timeout = %v", customFake.runRequests[0].Timeout)
	}
}

// T06 (R12, E08): a missing file is unknown and node is not started.
func TestRunTestFileWithoutTheFileReturnsUnknownAndStartsNothing(t *testing.T) {
	fakeRunner := &fakeL1NodeRunner{recordRuns: true}
	nodeTestFileRunner := build.NewNodeTestFileRunner(fakeRunner, storage.NewMemoryFileStore(), build.NodeTestFileRunnerSettings{})

	result, err := nodeTestFileRunner.RunTestFile(context.Background(), l1TestFilePath)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantFailure := sharedmodels.CheckFailure{Assertion: "test file exists", Message: "no test file at " + l1TestFilePath}
	if result.Status != sharedmodels.CheckStatusUnknown || !reflect.DeepEqual(result.Failures, []sharedmodels.CheckFailure{wantFailure}) {
		t.Errorf("result = %+v", result)
	}
	if len(fakeRunner.runRequests) != 0 {
		t.Errorf("Run called %d times, want 0", len(fakeRunner.runRequests))
	}
}

// T07 (R12, E27): a FileExists error is error_infra and node is not started.
func TestRunTestFileReturnsErrorInfraWhenFileCheckFails(t *testing.T) {
	fakeRunner := &fakeL1NodeRunner{recordRuns: true}
	fileStore := existsErrorFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
	nodeTestFileRunner := build.NewNodeTestFileRunner(fakeRunner, fileStore, build.NodeTestFileRunnerSettings{})

	result, err := nodeTestFileRunner.RunTestFile(context.Background(), l1TestFilePath)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantMessage := "cannot check test file " + l1TestFilePath + ": permission denied"
	if result.Status != sharedmodels.CheckStatusErrorInfra || !reflect.DeepEqual(l1FailureMessages(result), []string{wantMessage}) {
		t.Errorf("result = %+v", result)
	}
	if len(fakeRunner.runRequests) != 0 {
		t.Errorf("Run called %d times, want 0", len(fakeRunner.runRequests))
	}
}

// T08 (R13, E20): a Run error with a live context is error_infra.
func TestRunTestFileReturnsErrorInfraWhenNodeDoesNotFinish(t *testing.T) {
	nodeTestFileRunner, fakeRunner := l1RunnerWithFile(t, "", 0, build.NodeTestFileRunnerSettings{})
	fakeRunner.runError = errors.New("timed out")

	result, err := nodeTestFileRunner.RunTestFile(context.Background(), l1TestFilePath)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantFailure := sharedmodels.CheckFailure{Assertion: "node --test runs", Message: "node did not finish: timed out"}
	if result.Status != sharedmodels.CheckStatusErrorInfra || !reflect.DeepEqual(result.Failures, []sharedmodels.CheckFailure{wantFailure}) {
		t.Errorf("result = %+v", result)
	}
}

// T08 (R22): a long Run error is cut like every other failure message.
func TestRunTestFileCutsALongRunErrorMessage(t *testing.T) {
	nodeTestFileRunner, fakeRunner := l1RunnerWithFile(t, "", 0, build.NodeTestFileRunnerSettings{})
	fakeRunner.runError = errors.New(strings.Repeat("x", 3000))

	result, err := nodeTestFileRunner.RunTestFile(context.Background(), l1TestFilePath)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	longMessage := result.Failures[0].Message
	if utf8.RuneCountInString(longMessage) != build.MaxFailureMessageRunes || !strings.HasSuffix(longMessage, "…") {
		t.Errorf("message has %d runes", utf8.RuneCountInString(longMessage))
	}
}

// The default settings carry the documented values (S45 wiring relies on them).
func TestDefaultNodeTestFileRunnerSettingsHoldTheDocumentedValues(t *testing.T) {
	want := build.NodeTestFileRunnerSettings{Timeout: 5 * time.Minute, MaxReportBytes: 16 << 20}
	if build.DefaultNodeTestFileRunnerSettings() != want {
		t.Errorf("settings = %+v", build.DefaultNodeTestFileRunnerSettings())
	}
}

// T09 (R13, R10): a done context gives the context error and an empty result.
func TestRunTestFileReturnsTheContextErrorWhenCancelled(t *testing.T) {
	cancelledContext, cancel := context.WithCancel(context.Background())
	cancel()
	nodeTestFileRunner, fakeRunner := l1RunnerWithFile(t, l1PassingReport, 0, build.NodeTestFileRunnerSettings{})
	result, err := nodeTestFileRunner.RunTestFile(cancelledContext, l1TestFilePath)
	if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(result, verifymodels.NodeResult{}) {
		t.Errorf("before run: result = %+v, err = %v", result, err)
	}
	if len(fakeRunner.runRequests) != 0 {
		t.Errorf("node started on a cancelled context: Run called %d times", len(fakeRunner.runRequests))
	}

	midContext, midCancel := context.WithCancel(context.Background())
	midRunner, midFake := l1RunnerWithFile(t, "", 0, build.NodeTestFileRunnerSettings{})
	midFake.runError = errors.New("killed")
	midFake.onRun = midCancel
	result, err = midRunner.RunTestFile(midContext, l1TestFilePath)
	if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(result, verifymodels.NodeResult{}) {
		t.Errorf("during run: result = %+v, err = %v", result, err)
	}
}

// T10 (R14, E23, E31): a report above the cap is error_infra; a report of exactly the cap is parsed.
func TestRunTestFileRefusesAnOversizedReport(t *testing.T) {
	settings := build.NodeTestFileRunnerSettings{MaxReportBytes: 64}
	oversized := l1PassingReport + strings.Repeat(" ", 64)
	nodeTestFileRunner, _ := l1RunnerWithFile(t, oversized, 0, settings)

	result, err := nodeTestFileRunner.RunTestFile(context.Background(), l1TestFilePath)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Status != sharedmodels.CheckStatusErrorInfra || !reflect.DeepEqual(l1FailureMessages(result), []string{"test report is larger than 64 bytes"}) {
		t.Errorf("result = %+v", result)
	}

	exactReport := l1PassingReport + strings.Repeat(" ", 64-len(l1PassingReport))
	exactRunner, _ := l1RunnerWithFile(t, exactReport, 0, settings)
	result, err = exactRunner.RunTestFile(context.Background(), l1TestFilePath)
	if err != nil || result.Status != sharedmodels.CheckStatusPass {
		t.Errorf("exact size: result = %+v, err = %v", result, err)
	}
}

// T11 (R15, E09, E10, E32): an unreadable report is error_infra; stderr is appended, cut to 300 runes.
func TestRunTestFileReturnsErrorInfraForAnUnreadableReport(t *testing.T) {
	for _, stdout := range []string{"Could not find 'x.test.ts'", ""} {
		nodeTestFileRunner, _ := l1RunnerWithFile(t, stdout, 1, build.NodeTestFileRunnerSettings{})
		result, err := nodeTestFileRunner.RunTestFile(context.Background(), l1TestFilePath)
		if err != nil || result.Status != sharedmodels.CheckStatusErrorInfra || len(result.Failures) != 1 {
			t.Fatalf("stdout %q: result = %+v, err = %v", stdout, result, err)
		}
		failure := result.Failures[0]
		if failure.Assertion != "node --test report" || !strings.HasPrefix(failure.Message, "node test report is malformed:") {
			t.Errorf("stdout %q: failure = %+v", stdout, failure)
		}
		if strings.Contains(failure.Message, "(stderr:") {
			t.Errorf("blank stderr must add no suffix: %q", failure.Message)
		}
	}

	nodeTestFileRunner, fakeRunner := l1RunnerWithFile(t, "garbage", 1, build.NodeTestFileRunnerSettings{})
	longStderr := strings.Repeat("é", 400)
	fakeRunner.resultsByPath[l1TestFilePath] = processadapters.NodeRunResult{ExitCode: 1, Stdout: []byte("garbage"), Stderr: []byte(longStderr)}
	result, _ := nodeTestFileRunner.RunTestFile(context.Background(), l1TestFilePath)
	wantSuffix := " (stderr: " + strings.Repeat("é", 300) + ")"
	message := result.Failures[0].Message
	if !strings.HasSuffix(message, wantSuffix) || !utf8.ValidString(message) {
		t.Errorf("message = %q", message)
	}
}

// T12 (R19, E13, E14): a file-level case is a crash (error_infra) or no tests (unknown), never pass.
func TestRunTestFileTreatsAFileLevelCaseAsCrashOrNoTests(t *testing.T) {
	crashReport := `<testsuites><testcase name="publish.test.ts"><failure type="testCodeFailure" message="test failed"/></testcase></testsuites>`
	nodeTestFileRunner, _ := l1RunnerWithFile(t, crashReport, 1, build.NodeTestFileRunnerSettings{})
	result, _ := nodeTestFileRunner.RunTestFile(context.Background(), l1TestFilePath)
	wantMessages := []string{"test file stopped before reporting its tests: test failed"}
	if result.Status != sharedmodels.CheckStatusErrorInfra || !reflect.DeepEqual(l1FailureMessages(result), wantMessages) {
		t.Errorf("crash: result = %+v", result)
	}

	noTestsReport := `<testsuites><testcase name="publish.test.ts"/></testsuites>`
	noTestsRunner, _ := l1RunnerWithFile(t, noTestsReport, 0, build.NodeTestFileRunnerSettings{})
	result, _ = noTestsRunner.RunTestFile(context.Background(), l1TestFilePath)
	if result.Status != sharedmodels.CheckStatusUnknown || !reflect.DeepEqual(l1FailureMessages(result), []string{"test file defines no tests"}) {
		t.Errorf("no tests: result = %+v", result)
	}
}

// T13 (R20, E15): cases combine into the status, the failures and the metrics.
func TestRunTestFileCombinesCasesIntoStatusFailuresAndMetrics(t *testing.T) {
	passCases := strings.Repeat(`<testcase name="ok"/>`, 5)
	failCase := `<testcase name="publish honours Retry-After"><failure type="testCodeFailure" message="expected 1 retry"/></testcase>`
	skipCase := `<testcase name="later"><skipped type="skipped" message="true"/></testcase>`
	testRows := []struct {
		name         string
		report       string
		wantStatus   sharedmodels.CheckStatus
		wantMetrics  map[string]string
		wantMessages []string
	}{
		{"all pass", `<testsuites>` + passCases + `<testcase name="six"/></testsuites>`, sharedmodels.CheckStatusPass, map[string]string{"tests": "6/6"}, []string{}},
		{"one fail", `<testsuites>` + passCases + failCase + `</testsuites>`, sharedmodels.CheckStatusFail, map[string]string{"tests": "5/6"}, []string{"expected 1 retry"}},
		{"only skipped", `<testsuites>` + skipCase + skipCase + `</testsuites>`, sharedmodels.CheckStatusUnknown, map[string]string{"tests": "0/0", "skipped": "2"}, []string{}},
		{"no cases", `<testsuites/>`, sharedmodels.CheckStatusUnknown, nil, []string{"report lists no tests"}},
	}
	for _, testRow := range testRows {
		t.Run(testRow.name, func(t *testing.T) {
			nodeTestFileRunner, _ := l1RunnerWithFile(t, testRow.report, 0, build.NodeTestFileRunnerSettings{})
			fileResult, _ := nodeTestFileRunner.RunTestFile(context.Background(), l1TestFilePath)
			if fileResult.Status != testRow.wantStatus {
				t.Errorf("status = %q, want %q", fileResult.Status, testRow.wantStatus)
			}
			if testRow.wantMetrics != nil && !reflect.DeepEqual(fileResult.Metrics, testRow.wantMetrics) {
				t.Errorf("metrics = %v, want %v", fileResult.Metrics, testRow.wantMetrics)
			}
			if !reflect.DeepEqual(l1FailureMessages(fileResult), testRow.wantMessages) {
				t.Errorf("messages = %v, want %v", l1FailureMessages(fileResult), testRow.wantMessages)
			}
		})
	}
	nodeTestFileRunner, _ := l1RunnerWithFile(t, `<testsuites>`+failCase+`</testsuites>`, 1, build.NodeTestFileRunnerSettings{})
	fileResult, _ := nodeTestFileRunner.RunTestFile(context.Background(), l1TestFilePath)
	if len(fileResult.Failures) != 1 || fileResult.Failures[0].Assertion != "publish honours Retry-After" {
		t.Errorf("failure = %+v", fileResult.Failures)
	}
}

// T14 (R21, E18, E19, E38): the report wins when it shows a failure; a bad exit code with a clean report is error_infra.
func TestRunTestFileChecksTheExitCodeAgainstTheReport(t *testing.T) {
	failReport := `<testsuites><testcase name="a"><failure type="testCodeFailure" message="boom"/></testcase></testsuites>`
	failRunner, _ := l1RunnerWithFile(t, failReport, 0, build.NodeTestFileRunnerSettings{})
	result, _ := failRunner.RunTestFile(context.Background(), l1TestFilePath)
	if result.Status != sharedmodels.CheckStatusFail {
		t.Errorf("exit 0 with a failing case: status = %q", result.Status)
	}

	for _, exitCode := range []int{1, -1} {
		cleanRunner, _ := l1RunnerWithFile(t, l1PassingReport, exitCode, build.NodeTestFileRunnerSettings{})
		result, _ = cleanRunner.RunTestFile(context.Background(), l1TestFilePath)
		wantFailure := sharedmodels.CheckFailure{Assertion: "node --test exit code", Message: "node exited with code " + strconv.Itoa(exitCode) + " but reported no failing test"}
		if result.Status != sharedmodels.CheckStatusErrorInfra || !reflect.DeepEqual(result.Failures, []sharedmodels.CheckFailure{wantFailure}) {
			t.Errorf("exit %d: result = %+v", exitCode, result)
		}
	}
}

// T15 (R22, E24, E25): long messages are cut to 2000 runes ending with an ellipsis, on a rune boundary.
func TestRunTestFileCutsLongFailureMessagesOnARuneBoundary(t *testing.T) {
	messages := []string{
		strings.Repeat("x", 10000),
		strings.Repeat("é", 2500),
		strings.Repeat("日", 1999) + strings.Repeat("😀", 50),
	}
	for _, longMessage := range messages {
		report := `<testsuites><testcase name="a"><failure type="testCodeFailure" message="` + longMessage + `"/></testcase></testsuites>`
		nodeTestFileRunner, _ := l1RunnerWithFile(t, report, 1, build.NodeTestFileRunnerSettings{})
		result, _ := nodeTestFileRunner.RunTestFile(context.Background(), l1TestFilePath)
		message := result.Failures[0].Message
		if utf8.RuneCountInString(message) != build.MaxFailureMessageRunes || !strings.HasSuffix(message, "…") || !utf8.ValidString(message) {
			t.Errorf("message has %d runes, valid=%v", utf8.RuneCountInString(message), utf8.ValidString(message))
		}
	}

	shortReport := `<testsuites><testcase name="a"><failure type="testCodeFailure" message="&lt;script&gt;"/></testcase></testsuites>`
	shortRunner, _ := l1RunnerWithFile(t, shortReport, 1, build.NodeTestFileRunnerSettings{})
	result, _ := shortRunner.RunTestFile(context.Background(), l1TestFilePath)
	if result.Failures[0].Message != "<script>" {
		t.Errorf("short message changed: %q", result.Failures[0].Message)
	}
}

// T31 (R10, E18): when Run succeeds but the context was cancelled meanwhile, the context error wins.
func TestRunTestFileReturnsTheContextErrorWhenCancelledDuringASuccessfulRun(t *testing.T) {
	runContext, cancel := context.WithCancel(context.Background())
	nodeTestFileRunner, fakeRunner := l1RunnerWithFile(t, l1PassingReport, 0, build.NodeTestFileRunnerSettings{})
	fakeRunner.onRun = cancel

	result, err := nodeTestFileRunner.RunTestFile(runContext, l1TestFilePath)

	if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(result, verifymodels.NodeResult{}) {
		t.Errorf("result = %+v, err = %v", result, err)
	}
}
