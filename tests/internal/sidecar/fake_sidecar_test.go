package sidecar_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	sidecar "harness_cli/internal/sidecar"
	"harness_cli/internal/types"

	"harness_cli/internal/logger"
)

// The fake sidecar (D14): this test binary starts itself again with -test.run=^TestHelperProcess$
// and plays a sidecar on its own stdin and stdout. Go tests never need Node or Python.
//
// Roles:
//   - script: answers hello, then answers the test.* methods below, one message at a time.
//   - transcript: replays the sidecar side of one conformance transcript and checks the Forge side (T24).
//   - sleeper: a child process of the fake that only sleeps while holding the fake's stdout open (T35).

// Environment variables that tell the fake what to do.
const (
	fakeRoleEnvName          = "FORGE_FAKE_SIDECAR_ROLE"
	fakeBeforeHelloEnvName   = "FORGE_FAKE_SIDECAR_BEFORE_HELLO"
	fakeHelloResultEnvName   = "FORGE_FAKE_SIDECAR_HELLO_RESULT"
	fakeShutdownEnvName      = "FORGE_FAKE_SIDECAR_SHUTDOWN"
	fakePIDFileEnvName       = "FORGE_FAKE_SIDECAR_PID_FILE"
	fakeChildPIDFileEnvName  = "FORGE_FAKE_SIDECAR_CHILD_PID_FILE"
	fakeTranscriptEnvName    = "FORGE_FAKE_SIDECAR_TRANSCRIPT"
	fakeReportFileEnvName    = "FORGE_FAKE_SIDECAR_REPORT_FILE"
	fakeProgressFileEnvName  = "FORGE_FAKE_SIDECAR_PROGRESS_FILE"
	fakeStartStderrEnvName   = "FORGE_FAKE_SIDECAR_START_STDERR"
	fakeQuietChildEnvName    = "FORGE_FAKE_SIDECAR_QUIET_CHILD"
	fakeHelperTestRunPattern = "-test.run=^TestHelperProcess$"
	// raceExitWithoutSleepSetting stops a race-built fake from sleeping 1 s before it exits (D13: Env wins).
	raceExitWithoutSleepSetting = "GORACE=atexit_sleep_ms=0"
)

// Roles the fake can play.
const (
	fakeRoleScript     = "script"
	fakeRoleTranscript = "transcript"
	fakeRoleSleeper    = "sleeper"
)

// Values of fakeBeforeHelloEnvName.
const (
	fakeExitOneBeforeHello  = "exit1"
	fakeExitZeroBeforeHello = "exit0"
	fakeSilentBeforeHello   = "silent"
	fakeStrayBeforeHello    = "stray"
	fakeEarlyMessages       = "early_messages"
	fakeHelloError          = "hello_error"
)

// Values of fakeShutdownEnvName.
const (
	fakeIgnoreShutdown = "ignore"
	fakeShutdownError  = "error"
)

// Settings shared by the tests.
const (
	fakeSDKVersion          = "fake-1.0"
	fakeHandshakeTimeout    = 5 * time.Second
	fakeShutdownGrace       = 2 * time.Second
	processGoneTimeout      = 5 * time.Second
	pollInterval            = 20 * time.Millisecond
	fakeSleepForever        = time.Hour
	fakeWriteFailedExitCode = 3
)

// What the fake says and does for agent.run.
const (
	fakeCrashPrompt    = "crash now"
	fakeCrashReason    = "Reached heap limit"
	fakeAgentRunResult = `{"session_id":"sess-1","final_text":"done","structured_output_json":{"score":2},"usage":{"model":"m","input_tokens":1,"output_tokens":1,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0},"stop_reason":"completed"}`
)

// fakeCapabilities lists every test method the scripted fake answers. Hello announces them.
var fakeCapabilities = []string{
	"test.echo", "test.raw_line", "test.slow_echo", "test.hang", "test.crash", "test.notify", "test.ask",
	"test.reply_with", "test.write_stdout_then_reply", "test.huge_line", "test.line_of_size", "test.stderr",
	"test.received", "test.cwd", "test.env", "test.close_stdout",
}

// TestHelperProcess is not a real test: it is the body of the fake sidecar.
// In a normal test run the role variable is empty and it returns at once.
func TestHelperProcess(t *testing.T) {
	role := os.Getenv(fakeRoleEnvName)
	if role == "" {
		return
	}
	os.Exit(runFakeSidecar(role))
}

// runFakeSidecar plays one role and returns the exit code of the fake process.
func runFakeSidecar(role string) int {
	switch role {
	case fakeRoleScript:
		return runScriptedFake()
	case fakeRoleTranscript:
		return runTranscriptFake()
	case fakeRoleSleeper:
		time.Sleep(fakeSleepForever)
		return 0
	}
	fmt.Fprintf(os.Stderr, "unknown fake sidecar role %q\n", role)
	return 2
}

// fakeMessage is one JSON-RPC message as the fake reads it.
type fakeMessage struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
}

// fakeParams holds every params field a test.* method of the scripted fake reads.
type fakeParams struct {
	DelayMilliseconds int             `json:"delay_ms"`
	ExitCode          int             `json:"exit_code"`
	PartialLine       string          `json:"partial_line"`
	KillBySignal      bool            `json:"kill_by_signal"`
	Count             int             `json:"count"`
	RequestID         json.RawMessage `json:"request_id"`
	Members           string          `json:"members"`
	Stdout            string          `json:"stdout"`
	LineEnding        string          `json:"line_ending"`
	Size              int             `json:"size"`
	Text              string          `json:"text"`
	Name              string          `json:"name"`
}

// scriptedFake is the state of the scripted fake: its input and every message it has read.
type scriptedFake struct {
	input         *bufio.Reader
	receivedLines []json.RawMessage
}

// runScriptedFake answers messages one at a time until stdin closes or a method ends the process.
func runScriptedFake() int {
	writeFakePIDFile(os.Getenv(fakePIDFileEnvName), os.Getpid())
	startFakeChildIfAsked()

	switch os.Getenv(fakeBeforeHelloEnvName) {
	case fakeExitOneBeforeHello:
		writeFakeStderr(os.Getenv(fakeStartStderrEnvName))
		return 1
	case fakeExitZeroBeforeHello:
		return 0
	case fakeSilentBeforeHello:
		time.Sleep(fakeSleepForever)
		return 0
	}

	fake := &scriptedFake{input: bufio.NewReader(os.Stdin)}
	for {
		line, err := fake.input.ReadBytes('\n')
		if err != nil {
			return exitAtEndOfInput()
		}
		var message fakeMessage
		if json.Unmarshal(line, &message) != nil {
			continue
		}
		fake.receivedLines = append(fake.receivedLines, json.RawMessage(bytes.TrimSpace(line)))
		stop, exitCode := fake.answer(message, line)
		if stop {
			return exitCode
		}
	}
}

// exitAtEndOfInput exits like a host does when stdin closes, unless the fake must ignore shutdown.
func exitAtEndOfInput() int {
	if os.Getenv(fakeShutdownEnvName) == fakeIgnoreShutdown {
		time.Sleep(fakeSleepForever)
	}
	return 0
}

// answer handles one message. It returns stop=true when the fake must exit with exitCode.
func (fake *scriptedFake) answer(message fakeMessage, line []byte) (bool, int) {
	var params fakeParams
	_ = json.Unmarshal(message.Params, &params) // test methods without params just get zero values

	switch message.Method {
	case "sidecar.hello":
		fake.answerHello(message)
	case "sidecar.shutdown":
		return answerShutdown(message)
	case "test.echo":
		writeFakeResult(message.ID, paramsOrEmptyObject(message.Params))
	case "test.raw_line":
		writeFakeResult(message.ID, encodeForFake(map[string]string{"line": string(line)}))
	case "test.slow_echo":
		time.Sleep(time.Duration(params.DelayMilliseconds) * time.Millisecond)
		writeFakeResult(message.ID, paramsOrEmptyObject(message.Params))
	case "test.hang":
		// Never answered: the call stays pending.
	case "test.crash":
		return true, crashFake(params)
	case "test.close_stdout":
		closeFakeStdoutAndHang()
	case "agent.run":
		return fake.answerAgentRun(message)
	case "test.notify":
		notifyFake(message, params)
	case "test.ask":
		fake.askForge(message, params)
	case "test.reply_with":
		writeFakeLine(`{"jsonrpc":"2.0","id":` + string(message.ID) + params.Members + `}`)
	case "test.write_stdout_then_reply":
		writeStdoutThenReply(message, params)
	case "test.huge_line":
		writeFakeLine(strings.Repeat("x", params.Size))
	case "test.line_of_size":
		writeLineOfSize(message, params)
	case "test.stderr":
		writeFakeStderr(params.Text)
		writeFakeResult(message.ID, "{}")
	case "test.received":
		writeFakeResult(message.ID, encodeForFake(map[string][]json.RawMessage{"lines": fake.receivedLines}))
	case "test.cwd":
		writeCurrentDirectory(message)
	case "test.env":
		writeFakeResult(message.ID, encodeForFake(map[string]string{"value": os.Getenv(params.Name)}))
	default:
		writeFakeError(message.ID, -32601, "method not found")
	}
	return false, 0
}

// answerHello answers sidecar.hello, doing first whatever fakeBeforeHelloEnvName asks for.
func (fake *scriptedFake) answerHello(message fakeMessage) {
	switch os.Getenv(fakeBeforeHelloEnvName) {
	case fakeStrayBeforeHello:
		writeFakeLine("npm WARN deprecated left-pad@1.0.0: use String.prototype.padStart")
	case fakeEarlyMessages:
		fake.sendEarlyMessages()
	case fakeHelloError:
		writeFakeError(message.ID, -32603, "hello failed")
		return
	}

	helloResult := os.Getenv(fakeHelloResultEnvName)
	if helloResult == "" {
		helloResult = defaultFakeHelloResult()
	}
	writeFakeResult(message.ID, helloResult)
}

// sendEarlyMessages sends a notification and a request before hello is answered, and reads Forge's answer.
func (fake *scriptedFake) sendEarlyMessages() {
	writeFakeLine(`{"jsonrpc":"2.0","method":"test.early_note","params":{"order":1}}`)
	writeFakeLine(`{"jsonrpc":"2.0","id":"early-1","method":"test.early_question","params":{}}`)
	answer, err := fake.input.ReadBytes('\n')
	if err != nil {
		os.Exit(fakeWriteFailedExitCode)
	}
	fake.receivedLines = append(fake.receivedLines, json.RawMessage(bytes.TrimSpace(answer)))
}

// defaultFakeHelloResult is a valid typescript hello result that announces every test method.
func defaultFakeHelloResult() string {
	return encodeForFake(map[string]any{
		"protocol_version": 1,
		"language":         "typescript",
		"sdk_version":      fakeSDKVersion,
		"capabilities":     fakeCapabilities,
	})
}

// answerShutdown answers sidecar.shutdown the way fakeShutdownEnvName asks.
func answerShutdown(message fakeMessage) (bool, int) {
	switch os.Getenv(fakeShutdownEnvName) {
	case fakeIgnoreShutdown:
		return false, 0
	case fakeShutdownError:
		writeFakeError(message.ID, -32603, "shutdown failed")
		return true, 0
	}
	writeFakeResult(message.ID, "{}")
	return true, 0
}

// crashFake ends the fake without answering: with an exit code, after a partial line, or by a signal.
func crashFake(params fakeParams) int {
	if params.PartialLine != "" {
		writeFakeStdout(params.PartialLine)
	}
	writeFakeStderr(params.Text)
	if params.KillBySignal {
		killOwnProcess()
	}
	return params.ExitCode
}

// closeFakeStdoutAndHang plays a host that is broken but still alive: nothing can come out of it any more.
func closeFakeStdoutAndHang() {
	if err := os.Stdout.Close(); err != nil {
		os.Exit(fakeWriteFailedExitCode)
	}
	time.Sleep(fakeSleepForever)
}

// answerAgentRun completes a run, or ends the process when the prompt asks for a crash.
func (fake *scriptedFake) answerAgentRun(message fakeMessage) (bool, int) {
	if strings.Contains(string(message.Params), fakeCrashPrompt) {
		writeFakeStderr(fakeCrashReason + "\n")
		return true, 7
	}
	writeFakeResult(message.ID, fakeAgentRunResult)
	return false, 0
}

// killOwnProcess kills the fake itself, so its exit status is "killed by a signal".
func killOwnProcess() {
	ownProcess, err := os.FindProcess(os.Getpid())
	if err != nil {
		os.Exit(fakeWriteFailedExitCode)
	}
	if err := ownProcess.Kill(); err != nil {
		os.Exit(fakeWriteFailedExitCode)
	}
	time.Sleep(fakeSleepForever)
}

// notifyFake sends Count test.note notifications, then answers the call.
func notifyFake(message fakeMessage, params fakeParams) {
	for index := 0; index < params.Count; index++ {
		writeFakeLine(fmt.Sprintf(`{"jsonrpc":"2.0","method":"test.note","params":{"index":%d}}`, index))
	}
	writeFakeResult(message.ID, "{}")
}

// askForge sends Forge a test.question request with the given id and answers the call with Forge's raw answer.
func (fake *scriptedFake) askForge(message fakeMessage, params fakeParams) {
	writeFakeLine(`{"jsonrpc":"2.0","id":` + string(params.RequestID) + `,"method":"test.question","params":{"tool_name":"Write"}}`)
	answer, err := fake.input.ReadBytes('\n')
	if err != nil {
		os.Exit(fakeWriteFailedExitCode)
	}
	writeFakeResult(message.ID, encodeForFake(map[string]string{"answer": strings.TrimSpace(string(answer))}))
}

// writeStdoutThenReply writes raw text to stdout, then answers the call with the asked line ending.
func writeStdoutThenReply(message fakeMessage, params fakeParams) {
	writeFakeStdout(params.Stdout)
	lineEnding := params.LineEnding
	if lineEnding == "" {
		lineEnding = "\n"
	}
	writeFakeStdout(`{"jsonrpc":"2.0","id":` + string(message.ID) + `,"result":{"ok":true}}` + lineEnding)
}

// writeLineOfSize answers the call with a response line of exactly Size bytes (without the "\n").
func writeLineOfSize(message fakeMessage, params fakeParams) {
	prefix := `{"jsonrpc":"2.0","id":` + string(message.ID) + `,"result":{"pad":"`
	suffix := `"}}`
	padLength := params.Size - len(prefix) - len(suffix)
	writeFakeLine(prefix + strings.Repeat("p", padLength) + suffix)
}

// writeCurrentDirectory answers the call with the fake's working directory.
func writeCurrentDirectory(message fakeMessage) {
	currentDirectory, err := os.Getwd()
	if err != nil {
		writeFakeError(message.ID, -32603, err.Error())
		return
	}
	writeFakeResult(message.ID, encodeForFake(map[string]string{"directory": currentDirectory}))
}

// paramsOrEmptyObject returns the params, or {} when there are none.
func paramsOrEmptyObject(params json.RawMessage) string {
	if len(params) == 0 {
		return "{}"
	}
	return string(params)
}

// writeFakeResult writes a result response for the given id.
func writeFakeResult(id json.RawMessage, result string) {
	writeFakeLine(`{"jsonrpc":"2.0","id":` + string(id) + `,"result":` + result + `}`)
}

// writeFakeError writes an error response for the given id.
func writeFakeError(id json.RawMessage, code int, message string) {
	errorObject := encodeForFake(map[string]any{"code": code, "message": message})
	writeFakeLine(`{"jsonrpc":"2.0","id":` + string(id) + `,"error":` + errorObject + `}`)
}

// writeFakeLine writes one line to stdout.
func writeFakeLine(text string) {
	writeFakeStdout(text + "\n")
}

// writeFakeStdout writes raw text to stdout. A failed write means Forge is gone, so the fake exits.
func writeFakeStdout(text string) {
	if _, err := os.Stdout.WriteString(text); err != nil {
		os.Exit(fakeWriteFailedExitCode)
	}
}

// writeFakeStderr writes raw text to stderr.
func writeFakeStderr(text string) {
	if _, err := os.Stderr.WriteString(text); err != nil {
		os.Exit(fakeWriteFailedExitCode)
	}
}

// encodeForFake turns a value into JSON text. The fake only encodes plain maps, so it cannot fail.
func encodeForFake(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		os.Exit(fakeWriteFailedExitCode)
	}
	return string(encoded)
}

// writeFakePIDFile writes a process id to a file, when the test asked for one.
// It writes a temporary file and renames it, so a reader never sees half a number.
func writeFakePIDFile(pidFilePath string, pid int) {
	if pidFilePath == "" {
		return
	}
	temporaryPath := pidFilePath + ".tmp"
	if err := os.WriteFile(temporaryPath, []byte(strconv.Itoa(pid)), 0o600); err != nil {
		os.Exit(fakeWriteFailedExitCode)
	}
	if err := os.Rename(temporaryPath, pidFilePath); err != nil {
		os.Exit(fakeWriteFailedExitCode)
	}
}

// startFakeChildIfAsked starts a sleeper child that shares the fake's stdout, like an SDK child process does. With
// fakeQuietChildEnvName set the child has no pipe of the fake.
func startFakeChildIfAsked() {
	childPIDFilePath := os.Getenv(fakeChildPIDFileEnvName)
	if childPIDFilePath == "" {
		return
	}
	executablePath, err := os.Executable()
	if err != nil {
		os.Exit(fakeWriteFailedExitCode)
	}
	child := exec.CommandContext(context.Background(), executablePath, fakeHelperTestRunPattern)
	child.Env = append(os.Environ(), fakeRoleEnvName+"="+fakeRoleSleeper)
	if os.Getenv(fakeQuietChildEnvName) == "" {
		child.Stdout = os.Stdout
	}
	if err := child.Start(); err != nil {
		os.Exit(fakeWriteFailedExitCode)
	}
	writeFakePIDFile(childPIDFilePath, child.Process.Pid)
}

// ---------------------------------------------------------------------------------------------
// Helpers the tests use to start and inspect the fake.
// ---------------------------------------------------------------------------------------------

// fakeSidecarCommand returns the command that starts this test binary as the fake sidecar.
func fakeSidecarCommand(t *testing.T) []string {
	t.Helper()
	executablePath, err := os.Executable()
	if err != nil {
		t.Fatalf("expected to find the test binary, got %v", err)
	}
	return []string{executablePath, fakeHelperTestRunPattern}
}

// newFakeProcessSpec returns a ProcessSpec for the scripted fake, plus any extra NAME=value settings
// (empty settings are skipped, so a table may leave its setting blank).
func newFakeProcessSpec(t *testing.T, extraEnvironment ...string) types.ProcessSpec {
	t.Helper()
	return newFakeProcessSpecForRole(t, fakeRoleScript, extraEnvironment...)
}

// newFakeProcessSpecForRole returns a ProcessSpec that starts the fake in the given role.
func newFakeProcessSpecForRole(t *testing.T, role string, extraEnvironment ...string) types.ProcessSpec {
	t.Helper()
	environment := []string{raceExitWithoutSleepSetting, fakeRoleEnvName + "=" + role}
	for _, setting := range extraEnvironment {
		if setting != "" {
			environment = append(environment, setting)
		}
	}
	return types.ProcessSpec{
		Language:         sidecar.LanguageTypeScript,
		Command:          fakeSidecarCommand(t),
		Env:              environment,
		HandshakeTimeout: fakeHandshakeTimeout,
		ShutdownGrace:    fakeShutdownGrace,
		Logger:           slog.New(slog.DiscardHandler), // not testutil: testutil imports adapters, which imports sidecar
	}
}

// startFakeSidecar starts the fake, fails the test when it does not start, and closes it when the test ends.
func startFakeSidecar(t *testing.T, spec types.ProcessSpec, handlers types.Handlers) types.Client {
	t.Helper()
	client, err := sidecar.Start(context.Background(), spec, handlers)
	if err != nil {
		t.Fatalf("expected the fake sidecar to start, got %v", err)
	}
	t.Cleanup(func() { closeClientAtTestEnd(t, client) })
	return client
}

// closeClientAtTestEnd closes a client. Close is idempotent, so a test may already have closed it.
func closeClientAtTestEnd(t *testing.T, client types.Client) {
	t.Helper()

	if err := client.Close(context.Background()); err != nil {
		t.Errorf("expected Close to return nil, got %v", err)
	}
}

// receivedMessage is one message the fake has read from Forge.
type receivedMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   json.RawMessage `json:"error"`
}

// receivedMessages asks the fake for every message it has read so far (including this question).
func receivedMessages(t *testing.T, client types.Client) []receivedMessage {
	t.Helper()
	var answer struct {
		Lines []receivedMessage `json:"lines"`
	}
	if err := client.Call(context.Background(), "test.received", nil, &answer); err != nil {
		t.Fatalf("expected test.received to work, got %v", err)
	}
	return answer.Lines
}

// countReceivedMethod counts the messages with the given method.
func countReceivedMethod(messages []receivedMessage, method string) int {
	count := 0
	for _, message := range messages {
		if message.Method == method {
			count++
		}
	}
	return count
}

// waitUntilFakeReceived polls the fake until it has read count messages with the given method.
func waitUntilFakeReceived(t *testing.T, client types.Client, method string, count int) {
	t.Helper()
	deadline := time.Now().Add(processGoneTimeout)
	for countReceivedMethod(receivedMessages(t, client), method) < count {
		if time.Now().After(deadline) {
			t.Fatalf("expected the fake to receive %d %s messages in time", count, method)
		}
		time.Sleep(pollInterval)
	}
}

// newPIDFilePath returns a path where the fake writes its process id.
func newPIDFilePath(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "sidecar.pid")
}

// readPIDFile reads a process id file. found is false when the file does not exist yet.
func readPIDFile(t *testing.T, pidFilePath string) (int, bool) {
	t.Helper()
	content, err := os.ReadFile(pidFilePath)
	if errors.Is(err, os.ErrNotExist) {
		return 0, false
	}
	if err != nil {
		t.Fatalf("expected to read %s, got %v", pidFilePath, err)
	}
	pid, err := strconv.Atoi(string(content))
	if err != nil {
		t.Fatalf("expected a process id in %s, got %q", pidFilePath, content)
	}
	return pid, true
}

// waitForPIDFile waits until the fake has written a process id file and returns the id.
func waitForPIDFile(t *testing.T, pidFilePath string) int {
	t.Helper()
	deadline := time.Now().Add(processGoneTimeout)
	for {
		pid, found := readPIDFile(t, pidFilePath)
		if found {
			return pid
		}
		if time.Now().After(deadline) {
			t.Fatalf("expected the fake to write %s in time", pidFilePath)
		}
		time.Sleep(pollInterval)
	}
}

// requireProcessGone fails the test unless the process in the file is gone: killed and waited for,
// so no zombie is left. A missing file means the process never got far enough to write it.
func requireProcessGone(t *testing.T, pidFilePath string) {
	t.Helper()
	pid, found := readPIDFile(t, pidFilePath)
	if !found {
		return
	}
	deadline := time.Now().Add(processGoneTimeout)
	for processIsRunning(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("expected process %d to be gone (killed and waited for), it is still there", pid)
		}
		time.Sleep(pollInterval)
	}
}

// lockedBuffer is a bytes.Buffer that the logger and the test may use at the same time.
type lockedBuffer struct {
	mutex  sync.Mutex
	buffer bytes.Buffer
}

// Write adds bytes to the buffer.
func (lockedBuffer *lockedBuffer) Write(data []byte) (int, error) {
	lockedBuffer.mutex.Lock()
	defer lockedBuffer.mutex.Unlock()
	return lockedBuffer.buffer.Write(data)
}

// String returns everything written so far.
func (lockedBuffer *lockedBuffer) String() string {
	lockedBuffer.mutex.Lock()
	defer lockedBuffer.mutex.Unlock()
	return lockedBuffer.buffer.String()
}

// newBufferLogger returns a debug logger that writes into a buffer the test can read.
func newBufferLogger() (*slog.Logger, *lockedBuffer) {
	logBuffer := &lockedBuffer{}
	return logger.NewWithWriter(logBuffer, "debug"), logBuffer
}

// logLinesContaining returns every log line that contains the marker.
func logLinesContaining(logText string, marker string) []string {
	var matchingLines []string
	for _, line := range strings.Split(logText, "\n") {
		if strings.Contains(line, marker) {
			matchingLines = append(matchingLines, line)
		}
	}
	return matchingLines
}

// errorCodeOf returns the ErrorCode of a typed error, or "" when the error has none.
func errorCodeOf(err error) string {
	var errorCoder types.ErrorCoder
	if errors.As(err, &errorCoder) {
		return errorCoder.ErrorCode()
	}
	return ""
}

// errorDataCarrier is implemented by the four remote errors that keep the response's error.data.
type errorDataCarrier interface {
	ErrorData() json.RawMessage
}
