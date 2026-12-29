package build

import (
	"context"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// DefaultNodeTestFileTimeout bounds one `node --test` process.
const DefaultNodeTestFileTimeout = 5 * time.Minute

// DefaultMaxNodeTestReportBytes is the largest stdout report that is parsed (16 MiB).
const DefaultMaxNodeTestReportBytes = 16 << 20

// MaxFailureMessageRunes is the longest failure message kept in a report.
const MaxFailureMessageRunes = 2000

// maxStderrSnippetRunes is how much of node's stderr is added to a "report unreadable" message.
const maxStderrSnippetRunes = 300

// cutMessageEnding ends a failure message that was cut.
const cutMessageEnding = "…"

// Names of the checks that appear as failure assertions.
const (
	testFileExistsAssertion   = "test file exists"
	nodeTestRunsAssertion     = "node --test runs"
	nodeTestReportAssertion   = "node --test report"
	nodeTestExitCodeAssertion = "node --test exit code"
	testFileCrashAssertion    = "test file runs"
	testFileNoTestsAssertion  = "test file defines tests"
	noTestsInReportAssertion  = "report lists tests"
)

// DefaultNodeTestFileRunnerSettings returns the default settings.
func DefaultNodeTestFileRunnerSettings() types.NodeTestFileRunnerSettings {
	return types.NodeTestFileRunnerSettings{
		Timeout:        DefaultNodeTestFileTimeout,
		MaxReportBytes: DefaultMaxNodeTestReportBytes,
	}
}

// NodeTestFileRunner runs one TypeScript test file with `node --test` and reads its JUnit report.
type NodeTestFileRunner struct {
	nodeRunner       types.NodeRunner
	projectFileStore types.FileStore
	settings         types.NodeTestFileRunnerSettings
}

// NewNodeTestFileRunner builds a runner that starts node in projectFileStore.RootDirectory().
func NewNodeTestFileRunner(nodeRunner types.NodeRunner, projectFileStore types.FileStore, settings types.NodeTestFileRunnerSettings) *NodeTestFileRunner {
	return &NodeTestFileRunner{
		nodeRunner:       nodeRunner,
		projectFileStore: projectFileStore,
		settings:         settings,
	}
}

// WithProjectFolder returns a copy of the runner whose tests live in one folder of the project.
func (runner *NodeTestFileRunner) WithProjectFolder(folder string) *NodeTestFileRunner {
	scoped := *runner
	scoped.projectFileStore = newPrefixedFileStore(runner.projectFileStore, folder)
	return &scoped
}

// CheckVersion returns node's version text.
func (runner *NodeTestFileRunner) CheckVersion(ctx context.Context) (string, error) {
	return runner.nodeRunner.CheckVersion(ctx)
}

// OfflineGuardPath is the product file that keeps step code away from the network during a test.
const OfflineGuardPath = "src/forge/offline_guard.ts"

// NodeTestArguments returns the node arguments for one test file.
func NodeTestArguments(testFilePath string) []string {
	return []string{"--test", "--test-reporter=junit", "--test-reporter-destination=stdout", testFilePath}
}

// RunTestFile runs one test file (path relative to the project root) and returns its result.
// The result's ID and Kind are empty; callers fill them. The error is non-nil only when ctx is done.
func (runner *NodeTestFileRunner) RunTestFile(ctx context.Context, testFilePath string) (verifymodels.NodeResult, error) {
	// 1. Make sure the test file is there before starting node.
	if checkResult, stop := runner.checkTestFileExists(testFilePath); stop {
		return checkResult, nil
	}

	// 2. Stop early when the run was cancelled.
	if err := ctx.Err(); err != nil {
		return verifymodels.NodeResult{}, err
	}

	// 3. Run node on the file.
	runResult, err := runner.nodeRunner.Run(ctx, runner.buildRunRequest(testFilePath))
	if ctx.Err() != nil {
		return verifymodels.NodeResult{}, ctx.Err()
	}
	if err != nil {
		return nodeResultWithFailure(sharedmodels.CheckStatusErrorInfra, nodeTestRunsAssertion, "node did not finish: "+err.Error()), nil //nolint:nilerr // a node run that did not finish becomes an error_infra result
	}

	// 4. Read node's report and turn it into a result.
	result := runner.buildResultFromRun(testFilePath, runResult)
	if !isTestFileCrash(result) {
		return cutLongFailureMessages(result), nil
	}

	// 5. The report of a crashed file does not say why. Run the file once more without --test to learn the reason.
	plainResult, err := runner.nodeRunner.Run(ctx, runner.buildPlainRunRequest(testFilePath))
	if ctx.Err() != nil {
		return verifymodels.NodeResult{}, ctx.Err()
	}
	if err != nil {
		return cutLongFailureMessages(result), nil //nolint:nilerr // the crash itself is already the result; the second run only explains it
	}
	return explainCrash(result, testFilePath, string(plainResult.Stderr)), nil
}

// checkTestFileExists returns a result and true when the file is missing or cannot be checked.
func (runner *NodeTestFileRunner) checkTestFileExists(testFilePath string) (verifymodels.NodeResult, bool) {
	fileExists, err := runner.projectFileStore.FileExists(testFilePath)
	if err != nil {
		message := "cannot check test file " + testFilePath + ": " + err.Error()
		return nodeResultWithFailure(sharedmodels.CheckStatusErrorInfra, testFileExistsAssertion, message), true
	}
	if !fileExists {
		message := "no test file at " + testFilePath
		return nodeResultWithFailure(sharedmodels.CheckStatusUnknown, testFileExistsAssertion, message), true
	}
	return verifymodels.NodeResult{}, false
}

// buildRunRequest returns the node request for one test file.
func (runner *NodeTestFileRunner) buildRunRequest(testFilePath string) types.NodeRunRequest {
	timeout := runner.settings.Timeout
	if timeout <= 0 {
		timeout = DefaultNodeTestFileTimeout
	}
	return types.NodeRunRequest{
		Directory:   runner.projectFileStore.RootDirectory(),
		Arguments:   append(runner.offlineGuardArguments(), NodeTestArguments(testFilePath)...),
		Environment: nil,
		Timeout:     timeout,
	}
}

// offlineGuardArguments load the offline guard before the test file, so it is on before any step code. A product that an
// older Forge compiled has no guard file yet; it gets one with the next compile.
func (runner *NodeTestFileRunner) offlineGuardArguments() []string {
	guardExists, err := runner.projectFileStore.FileExists(OfflineGuardPath)
	if err == nil && !guardExists {
		return nil
	}
	return []string{"--import", "./" + OfflineGuardPath} // after an error node itself says what is wrong with the file
}

// buildPlainRunRequest is the same request without --test: node then prints a load error to stderr.
func (runner *NodeTestFileRunner) buildPlainRunRequest(testFilePath string) types.NodeRunRequest {
	request := runner.buildRunRequest(testFilePath)
	request.Arguments = append(runner.offlineGuardArguments(), testFilePath)
	return request
}

// buildResultFromRun checks the size of node's report, parses it and classifies it.
func (runner *NodeTestFileRunner) buildResultFromRun(testFilePath string, runResult types.NodeRunResult) verifymodels.NodeResult {
	maxReportBytes := runner.settings.MaxReportBytes
	if maxReportBytes <= 0 {
		maxReportBytes = DefaultMaxNodeTestReportBytes
	}
	if len(runResult.Stdout) > maxReportBytes {
		message := "test report is larger than " + strconv.Itoa(maxReportBytes) + " bytes"
		return nodeResultWithFailure(sharedmodels.CheckStatusErrorInfra, nodeTestReportAssertion, message)
	}

	report, err := ParseNodeTestReport(runResult.Stdout)
	if err != nil {
		message := err.Error() + describeStderr(runResult.Stderr)
		return nodeResultWithFailure(sharedmodels.CheckStatusErrorInfra, nodeTestReportAssertion, message)
	}

	if fileLevelResult, isFileLevel := buildFileLevelResult(report, testFilePath); isFileLevel {
		return fileLevelResult
	}
	result := buildResultFromCases(report)
	return applyExitCodeRule(result, runResult.ExitCode)
}

// buildFileLevelResult handles a report that holds only one case named after the file.
// That means the file crashed before its tests ran, or it defines no tests. It is never a pass.
func buildFileLevelResult(report types.NodeTestReport, testFilePath string) (verifymodels.NodeResult, bool) {
	if len(report.Cases) != 1 {
		return verifymodels.NodeResult{}, false
	}
	onlyCase := report.Cases[0]
	if !onlyCase.AtRoot || onlyCase.Skipped || !namesTestFile(onlyCase.Name, testFilePath) {
		return verifymodels.NodeResult{}, false
	}
	if onlyCase.Failed {
		message := "test file stopped before reporting its tests: " + onlyCase.FailureMessage
		return nodeResultWithFailure(sharedmodels.CheckStatusErrorInfra, testFileCrashAssertion, message), true
	}
	return nodeResultWithFailure(sharedmodels.CheckStatusUnknown, testFileNoTestsAssertion, "test file defines no tests"), true
}

// namesTestFile reports whether a case is named after the file itself. Node reports the bare file name, the path it was
// given or the full path, depending on its version.
func namesTestFile(caseName string, testFilePath string) bool {
	reportedPath := strings.ReplaceAll(caseName, `\`, "/")
	return reportedPath == path.Base(testFilePath) || reportedPath == testFilePath || strings.HasSuffix(reportedPath, "/"+testFilePath)
}

// isTestFileCrash reports a result that says the file stopped before its tests ran.
func isTestFileCrash(result verifymodels.NodeResult) bool {
	return len(result.Failures) == 1 && result.Failures[0].Assertion == testFileCrashAssertion
}

// buildResultFromCases combines the case statuses into one status, the failures and the metrics.
func buildResultFromCases(report types.NodeTestReport) verifymodels.NodeResult {
	result := verifymodels.NodeResult{}
	if len(report.Cases) == 0 {
		return nodeResultWithFailure(sharedmodels.CheckStatusUnknown, noTestsInReportAssertion, "report lists no tests")
	}

	caseStatuses := []sharedmodels.CheckStatus{}
	passedCount := 0
	skippedCount := 0
	for _, testCase := range report.Cases {
		caseStatus := ClassifyNodeTestCase(testCase)
		caseStatuses = append(caseStatuses, caseStatus)
		switch caseStatus {
		case sharedmodels.CheckStatusPass:
			passedCount++
		case sharedmodels.CheckStatusSkipped:
			skippedCount++
			if testCase.SkipReason != "" {
				result.SkipReason = testCase.SkipReason
			}
		case sharedmodels.CheckStatusFail, sharedmodels.CheckStatusErrorInfra:
			result.Failures = append(result.Failures, sharedmodels.CheckFailure{Assertion: testCase.Name, Message: testCase.FailureMessage})
		default:
			// Warn and unknown cases are neither counted nor failures.
		}
	}

	ranCount := len(report.Cases) - skippedCount
	result.Status = shared.CombineCheckStatuses(caseStatuses)
	result.Metrics = map[string]string{"tests": strconv.Itoa(passedCount) + "/" + strconv.Itoa(ranCount)}
	if skippedCount > 0 {
		result.Metrics["skipped"] = strconv.Itoa(skippedCount)
	}
	return result
}

// applyExitCodeRule makes a non-zero exit code without a failing test an infrastructure error.
// When the report shows a failure, the report wins over the exit code.
func applyExitCodeRule(result verifymodels.NodeResult, exitCode int) verifymodels.NodeResult {
	if exitCode == 0 {
		return result
	}
	if result.Status == sharedmodels.CheckStatusFail || result.Status == sharedmodels.CheckStatusErrorInfra {
		return result
	}
	message := fmt.Sprintf("node exited with code %d but reported no failing test", exitCode)
	result.Status = sharedmodels.CheckStatusErrorInfra
	result.Failures = append(result.Failures, sharedmodels.CheckFailure{Assertion: nodeTestExitCodeAssertion, Message: message})
	return result
}

// describeStderr returns " (stderr: <first 300 characters>)", or "" when stderr is blank.
func describeStderr(stderr []byte) string {
	stderrText := strings.TrimSpace(string(stderr))
	if stderrText == "" {
		return ""
	}
	stderrRunes := []rune(stderrText)
	if len(stderrRunes) > maxStderrSnippetRunes {
		stderrRunes = stderrRunes[:maxStderrSnippetRunes]
	}
	return " (stderr: " + string(stderrRunes) + ")"
}

// nodeResultWithFailure returns a result with one status and one failure (the message is cut when too long).
func nodeResultWithFailure(status sharedmodels.CheckStatus, assertion string, message string) verifymodels.NodeResult {
	return verifymodels.NodeResult{
		Status:   status,
		Failures: []sharedmodels.CheckFailure{{Assertion: assertion, Message: cutFailureMessage(message)}},
	}
}

// cutLongFailureMessages cuts every failure message to MaxFailureMessageRunes characters.
func cutLongFailureMessages(result verifymodels.NodeResult) verifymodels.NodeResult {
	for failureIndex := range result.Failures {
		result.Failures[failureIndex].Message = cutFailureMessage(result.Failures[failureIndex].Message)
	}
	return result
}

// cutFailureMessage keeps a short message as it is and cuts a long one on a character boundary, ending with "…".
func cutFailureMessage(message string) string {
	messageRunes := []rune(message)
	if len(messageRunes) <= MaxFailureMessageRunes {
		return message
	}
	keptRunes := messageRunes[:MaxFailureMessageRunes-len([]rune(cutMessageEnding))]
	return string(keptRunes) + cutMessageEnding
}
