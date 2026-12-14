package sidecar_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	sidecar "harness_cli/internal/sidecar"
	"harness_cli/internal/types"
)

// protocolFolder is sidecars/protocol, seen from this package's folder (go test runs here).
const protocolFolder = "../../../sidecars/protocol"

// Placeholders a transcript may use instead of a concrete value (spec §4.5).
const (
	placeholderAnyString    = "$any_string"
	placeholderAnyTimestamp = "$any_timestamp"
	placeholderAnyNumber    = "$any_number"
	placeholderAnyArray     = "$any_array"
	placeholderAnyObject    = "$any_object"
	placeholderStart        = "$any_"
)

// Values the transcript fake puts in place of placeholders in the sidecar steps it sends.
const (
	filledString    = "fake"
	filledTimestamp = "2026-11-28T09:00:01Z"
)

// knownPlaceholders lists every placeholder of spec §4.5.
var knownPlaceholders = []string{
	placeholderAnyString, placeholderAnyTimestamp, placeholderAnyNumber, placeholderAnyArray, placeholderAnyObject,
}

// conformanceTranscript is one file of sidecars/protocol/conformance (spec §4.5).
type conformanceTranscript struct {
	SchemaVersion        int               `json:"schema_version"`
	Name                 string            `json:"name"`
	Description          string            `json:"description"`
	RequiresCapabilities []string          `json:"requires_capabilities"`
	FakeCore             json.RawMessage   `json:"fake_core"`
	Steps                []conformanceStep `json:"steps"`
}

// conformanceStep is one message on the wire, or one raw line Forge sends.
type conformanceStep struct {
	From    string         `json:"from"`
	Message map[string]any `json:"message"`
	Raw     *string        `json:"raw"`
}

// conformanceTranscriptPaths returns every transcript file, sorted by name.
func conformanceTranscriptPaths(t *testing.T) []string {
	t.Helper()
	transcriptPaths, err := filepath.Glob(filepath.Join(protocolFolder, "conformance", "*.json"))
	if err != nil {
		t.Fatalf("expected to list the conformance transcripts, got %v", err)
	}
	sort.Strings(transcriptPaths)
	return transcriptPaths
}

// readTranscriptFile reads and decodes one transcript file.
func readTranscriptFile(transcriptPath string) (conformanceTranscript, error) {
	var transcript conformanceTranscript
	content, err := os.ReadFile(transcriptPath)
	if err != nil {
		return transcript, err
	}
	err = json.Unmarshal(content, &transcript)
	return transcript, err
}

// isRequestStep reports whether the step is a request or notification (it has a method).
func isRequestStep(step conformanceStep) bool {
	method, _ := step.Message["method"].(string)
	return method != ""
}

// stepMethod returns the method of a request or notification step.
func stepMethod(step conformanceStep) string {
	method, _ := step.Message["method"].(string)
	return method
}

// forgeCalledMethods lists the methods the Forge steps call, except the two sidecar.* methods.
// The Go replay announces them in hello so the Go client sends them (D15: test.not_a_capability included).
func forgeCalledMethods(transcript conformanceTranscript) []string {
	var methods []string
	for _, step := range transcript.Steps {
		method := stepMethod(step)
		if step.From != "forge" || method == "" || strings.HasPrefix(method, "sidecar.") {
			continue
		}
		methods = append(methods, method)
	}
	return methods
}

// describeMismatch compares a recorded value with an actual one using the placeholder rules of
// spec §4.5. It returns "" when they match, else a short description that names the path.
func describeMismatch(expected any, actual any, path string) string {
	switch expectedValue := expected.(type) {
	case string:
		if strings.HasPrefix(expectedValue, placeholderStart) {
			return describePlaceholderMismatch(expectedValue, actual, path)
		}
	case map[string]any:
		return describeObjectMismatch(expectedValue, actual, path)
	case []any:
		return describeArrayMismatch(expectedValue, actual, path)
	}
	if expected != actual {
		return fmt.Sprintf("%s: expected %v, got %v", path, expected, actual)
	}
	return ""
}

// describePlaceholderMismatch checks that the actual value is of the placeholder's kind.
func describePlaceholderMismatch(placeholder string, actual any, path string) string {
	var matches bool
	switch placeholder {
	case placeholderAnyString:
		_, matches = actual.(string)
	case placeholderAnyTimestamp:
		matches = isTimestamp(actual)
	case placeholderAnyNumber:
		_, matches = actual.(float64)
	case placeholderAnyArray:
		_, matches = actual.([]any)
	case placeholderAnyObject:
		_, matches = actual.(map[string]any)
	default:
		return fmt.Sprintf("%s: unknown placeholder %q", path, placeholder)
	}
	if !matches {
		return fmt.Sprintf("%s: expected %s, got %v", path, placeholder, actual)
	}
	return ""
}

// isTimestamp reports whether the value is an RFC 3339 time text.
func isTimestamp(value any) bool {
	text, isText := value.(string)
	if !isText {
		return false
	}
	_, err := time.Parse(time.RFC3339, text)
	return err == nil
}

// describeObjectMismatch checks every recorded key. Extra keys in the actual object are allowed.
func describeObjectMismatch(expected map[string]any, actual any, path string) string {
	actualObject, isObject := actual.(map[string]any)
	if !isObject {
		return fmt.Sprintf("%s: expected an object, got %v", path, actual)
	}
	for key, expectedValue := range expected {
		actualValue, found := actualObject[key]
		if !found {
			return fmt.Sprintf("%s.%s: missing", path, key)
		}
		if mismatch := describeMismatch(expectedValue, actualValue, path+"."+key); mismatch != "" {
			return mismatch
		}
	}
	return ""
}

// describeArrayMismatch checks the length and every element in order.
func describeArrayMismatch(expected []any, actual any, path string) string {
	actualArray, isArray := actual.([]any)
	if !isArray || len(actualArray) != len(expected) {
		return fmt.Sprintf("%s: expected %v, got %v", path, expected, actual)
	}
	for index := range expected {
		if mismatch := describeMismatch(expected[index], actualArray[index], fmt.Sprintf("%s[%d]", path, index)); mismatch != "" {
			return mismatch
		}
	}
	return ""
}

// fillPlaceholders returns a copy of a recorded value with every placeholder replaced by a concrete
// value, so the fake can send it. Hello's language becomes the spec language and hello's
// capabilities become the methods the Forge steps call.
func fillPlaceholders(value any, key string, capabilities []string) any {
	switch recordedValue := value.(type) {
	case map[string]any:
		filledObject := map[string]any{}
		for childKey, childValue := range recordedValue {
			filledObject[childKey] = fillPlaceholders(childValue, childKey, capabilities)
		}
		return filledObject
	case []any:
		filledArray := []any{}
		for _, childValue := range recordedValue {
			filledArray = append(filledArray, fillPlaceholders(childValue, key, capabilities))
		}
		return filledArray
	case string:
		return fillOnePlaceholder(recordedValue, key, capabilities)
	}
	return value
}

// fillOnePlaceholder replaces one placeholder text with a concrete value.
func fillOnePlaceholder(text string, key string, capabilities []string) any {
	switch {
	case text == placeholderAnyString && key == "language":
		return sidecar.LanguageTypeScript
	case text == placeholderAnyArray && key == "capabilities":
		return capabilities
	case text == placeholderAnyString:
		return filledString
	case text == placeholderAnyTimestamp:
		return filledTimestamp
	case text == placeholderAnyNumber:
		return 0
	case text == placeholderAnyArray:
		return []any{}
	case text == placeholderAnyObject:
		return map[string]any{}
	}
	return text
}

// ---------------------------------------------------------------------------------------------
// The transcript role of the fake sidecar.
// ---------------------------------------------------------------------------------------------

// runTranscriptFake plays the sidecar steps of one transcript and checks every Forge step.
// A mismatch is written to the report file and ends the fake with exit code 2.
func runTranscriptFake() int {
	transcript, err := readTranscriptFile(os.Getenv(fakeTranscriptEnvName))
	if err != nil {
		return reportTranscriptProblem("cannot read the transcript: " + err.Error())
	}
	input := bufio.NewReader(os.Stdin)
	capabilities := forgeCalledMethods(transcript)

	for index, step := range transcript.Steps {
		if step.Raw != nil {
			continue // a raw line cannot come from the Go client (spec §4.5, E59)
		}
		if step.From == "sidecar" {
			writeFakeLine(encodeForFake(fillPlaceholders(step.Message, "", capabilities)))
			continue
		}
		if problem := checkNextForgeMessage(input, step, index); problem != "" {
			return reportTranscriptProblem(problem)
		}
		appendTranscriptProgress(index)
	}
	return answerAfterTranscript(input)
}

// checkNextForgeMessage reads one line from Forge and compares it with the recorded Forge step.
func checkNextForgeMessage(input *bufio.Reader, step conformanceStep, index int) string {
	line, err := input.ReadBytes('\n')
	if err != nil {
		return fmt.Sprintf("step %d: Forge sent nothing (%v)", index, err)
	}
	var actualMessage any
	if err := json.Unmarshal(line, &actualMessage); err != nil {
		return fmt.Sprintf("step %d: Forge sent a line that is not JSON: %q", index, line)
	}
	if mismatch := describeMismatch(step.Message, actualMessage, "message"); mismatch != "" {
		return fmt.Sprintf("step %d: %s (line %s)", index, mismatch, strings.TrimSpace(string(line)))
	}
	return ""
}

// answerAfterTranscript answers the shutdown Close sends after the transcript, and exits at end of input.
func answerAfterTranscript(input *bufio.Reader) int {
	line, err := input.ReadBytes('\n')
	if err != nil {
		return 0
	}
	var message fakeMessage
	if json.Unmarshal(line, &message) == nil && message.Method == "sidecar.shutdown" {
		writeFakeResult(message.ID, "{}")
		return 0
	}
	return reportTranscriptProblem("unexpected message after the transcript: " + strings.TrimSpace(string(line)))
}

// reportTranscriptProblem writes the problem where the test reads it and returns exit code 2.
func reportTranscriptProblem(problem string) int {
	_ = os.WriteFile(os.Getenv(fakeReportFileEnvName), []byte(problem), 0o600) // the exit code 2 still shows the failure
	return 2
}

// appendTranscriptProgress records that a Forge step arrived, so the test can send the next one.
func appendTranscriptProgress(index int) {
	if err := writeTranscriptProgress(index); err != nil {
		os.Exit(fakeWriteFailedExitCode)
	}
}

// writeTranscriptProgress appends one "step N" line to the progress file.
func writeTranscriptProgress(index int) error {
	progressFile, err := os.OpenFile(os.Getenv(fakeProgressFileEnvName), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer progressFile.Close()
	_, err = fmt.Fprintf(progressFile, "step %d\n", index)
	return err
}

// ---------------------------------------------------------------------------------------------
// T24
// ---------------------------------------------------------------------------------------------

// transcriptCallOutcome is what one Call made for a Forge step returned.
type transcriptCallOutcome struct {
	stepIndex int
	err       error
}

// forgeAnswers hands the test's OnRequest the Forge answers the transcript records, in order.
type forgeAnswers struct {
	mutex   sync.Mutex
	answers []conformanceStep
}

// next returns the next recorded Forge answer to a sidecar request.
func (forgeAnswers *forgeAnswers) next(method string, params json.RawMessage) (any, error) {
	forgeAnswers.mutex.Lock()
	defer forgeAnswers.mutex.Unlock()
	if len(forgeAnswers.answers) == 0 {
		return nil, errors.New("the transcript records no answer for " + method)
	}
	answer := forgeAnswers.answers[0]
	forgeAnswers.answers = forgeAnswers.answers[1:]
	if _, hasError := answer.Message["error"]; hasError {
		return nil, errors.New("the transcript answers " + method + " with an error")
	}
	return answer.Message["result"], nil
}

// notificationCounter counts the notifications the client delivered.
type notificationCounter struct {
	mutex sync.Mutex
	count int
}

// add counts one notification.
func (notificationCounter *notificationCounter) add(method string, params json.RawMessage) {
	notificationCounter.mutex.Lock()
	defer notificationCounter.mutex.Unlock()
	notificationCounter.count++
}

// total returns how many notifications arrived.
func (notificationCounter *notificationCounter) total() int {
	notificationCounter.mutex.Lock()
	defer notificationCounter.mutex.Unlock()
	return notificationCounter.count
}

// T24 (R19, E32, E59, E60, E61, E62): the Go client speaks every conformance transcript exactly.
func TestGoClientReplaysEveryConformanceTranscript(t *testing.T) {
	transcriptPaths := conformanceTranscriptPaths(t)
	if len(transcriptPaths) == 0 {
		t.Fatalf("expected conformance transcripts in %s, found none", filepath.Join(protocolFolder, "conformance"))
	}

	for _, transcriptPath := range transcriptPaths {
		t.Run(filepath.Base(transcriptPath), func(t *testing.T) {
			replayTranscript(t, transcriptPath)
		})
	}
}

// replayTranscript runs one transcript: the fake plays the sidecar, the test makes the Go client
// produce every Forge step, and the fake reports any Forge message that does not match.
func replayTranscript(t *testing.T, transcriptPath string) {
	t.Helper()

	transcript, err := readTranscriptFile(transcriptPath)
	if err != nil {
		t.Fatalf("expected a readable transcript, got %v", err)
	}
	absoluteTranscriptPath, err := filepath.Abs(transcriptPath)
	if err != nil {
		t.Fatalf("expected an absolute transcript path, got %v", err)
	}
	reportPath := filepath.Join(t.TempDir(), "report.txt")
	progressPath := filepath.Join(t.TempDir(), "progress.txt")
	spec := newFakeProcessSpecForRole(t, fakeRoleTranscript,
		fakeTranscriptEnvName+"="+absoluteTranscriptPath,
		fakeReportFileEnvName+"="+reportPath,
		fakeProgressFileEnvName+"="+progressPath)
	answers := &forgeAnswers{answers: forgeAnswerSteps(transcript)}
	notifications := &notificationCounter{}
	handlers := types.Handlers{OnNotification: notifications.add, OnRequest: answers.next}

	client, err := sidecar.Start(context.Background(), spec, handlers)
	if err != nil {
		t.Fatalf("expected Start to pass the hello steps, got %v; fake report: %s", err, readReport(reportPath))
	}
	outcomes := sendForgeSteps(t, client, transcript, progressPath, reportPath)
	closeErr := client.Close(context.Background())

	if report := readReport(reportPath); report != "" {
		t.Fatalf("the fake found a Forge message that does not match the transcript: %s", report)
	}
	if closeErr != nil {
		t.Errorf("expected Close to return nil, got %v", closeErr)
	}
	checkCallOutcomes(t, transcript, outcomes)
	if notifications.total() != countSidecarNotifications(transcript) {
		t.Errorf("expected %d notifications, got %d", countSidecarNotifications(transcript), notifications.total())
	}
}

// forgeAnswerSteps returns the Forge responses to sidecar requests, in wire order.
func forgeAnswerSteps(transcript conformanceTranscript) []conformanceStep {
	var answerSteps []conformanceStep
	for _, step := range transcript.Steps {
		if step.From == "forge" && step.Raw == nil && !isRequestStep(step) {
			answerSteps = append(answerSteps, step)
		}
	}
	return answerSteps
}

// sendForgeSteps makes the client send every Forge request step after hello, one at a time and in
// order: each Call runs in its own goroutine (a response may come later, as in transcript 05), and
// the next step waits until the fake has read this one. sidecar.shutdown is sent by Close.
func sendForgeSteps(t *testing.T, client types.Client, transcript conformanceTranscript, progressPath string, reportPath string) []transcriptCallOutcome {
	t.Helper()
	outcomeChannel := make(chan transcriptCallOutcome, len(transcript.Steps))
	callCount := 0
	for index, step := range transcript.Steps {
		method := stepMethod(step)
		if step.From != "forge" || method == "" || method == "sidecar.hello" || method == "sidecar.shutdown" {
			continue
		}
		callCount++
		go callForStep(client, index, method, step.Message["params"], outcomeChannel)
		waitForTranscriptProgress(t, progressPath, reportPath, index)
	}

	var outcomes []transcriptCallOutcome
	for received := 0; received < callCount; received++ {
		select {
		case outcome := <-outcomeChannel:
			outcomes = append(outcomes, outcome)
		case <-time.After(processGoneTimeout):
			t.Fatalf("expected every transcript call to return in time; fake report: %s", readReport(reportPath))
		}
	}
	return outcomes
}

// callForStep sends one Forge request step through Call and reports what it returned.
func callForStep(client types.Client, stepIndex int, method string, params any, outcomeChannel chan<- transcriptCallOutcome) {
	var result json.RawMessage
	err := client.Call(context.Background(), method, params, &result)
	outcomeChannel <- transcriptCallOutcome{stepIndex: stepIndex, err: err}
}

// waitForTranscriptProgress waits until the fake has read the Forge step with this index.
func waitForTranscriptProgress(t *testing.T, progressPath string, reportPath string, stepIndex int) {
	t.Helper()
	marker := fmt.Sprintf("step %d\n", stepIndex)
	deadline := time.Now().Add(processGoneTimeout)
	for {
		progress, _ := os.ReadFile(progressPath) // a missing file just means no step yet
		if strings.Contains(string(progress), marker) {
			return
		}
		if report := readReport(reportPath); report != "" {
			t.Fatalf("the fake found a Forge message that does not match the transcript: %s", report)
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected the fake to read step %d in time", stepIndex)
		}
		time.Sleep(pollInterval)
	}
}

// checkCallOutcomes checks each Call against the sidecar response the transcript records for its id.
func checkCallOutcomes(t *testing.T, transcript conformanceTranscript, outcomes []transcriptCallOutcome) {
	t.Helper()
	for _, outcome := range outcomes {
		requestStep := transcript.Steps[outcome.stepIndex]
		response, found := sidecarResponseFor(transcript, requestStep.Message["id"])
		if !found {
			continue
		}
		errorObject, hasError := response.Message["error"].(map[string]any)
		if !hasError && outcome.err != nil {
			t.Errorf("step %d (%s): expected success, got %v", outcome.stepIndex, stepMethod(requestStep), outcome.err)
		}
		if hasError && outcome.err == nil {
			t.Errorf("step %d (%s): expected an error, got nil", outcome.stepIndex, stepMethod(requestStep))
		}
		if hasError && errorObject["code"] == float64(-32001) && errorCodeOf(outcome.err) != "capability_not_supported" {
			t.Errorf("step %d: expected ErrCapabilityNotSupported for -32001, got %v", outcome.stepIndex, outcome.err)
		}
	}
}

// sidecarResponseFor finds the sidecar response with the given id.
func sidecarResponseFor(transcript conformanceTranscript, id any) (conformanceStep, bool) {
	for _, step := range transcript.Steps {
		if step.From == "sidecar" && !isRequestStep(step) && step.Message["id"] == id {
			return step, true
		}
	}
	return conformanceStep{}, false
}

// countSidecarNotifications counts the sidecar steps that are notifications (a method and no id).
func countSidecarNotifications(transcript conformanceTranscript) int {
	count := 0
	for _, step := range transcript.Steps {
		_, hasID := step.Message["id"]
		if step.From == "sidecar" && isRequestStep(step) && !hasID {
			count++
		}
	}
	return count
}

// readReport returns what the transcript fake reported, or "" when it reported nothing.
func readReport(reportPath string) string {
	report, err := os.ReadFile(reportPath)
	if err != nil {
		return ""
	}
	return string(report)
}
