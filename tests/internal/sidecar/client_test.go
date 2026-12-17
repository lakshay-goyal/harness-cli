package sidecar_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sidecar "harness_cli/internal/sidecar"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/version"
)

// ---------------------------------------------------------------------------------------------
// Start: validation, hello and handshake failures
// ---------------------------------------------------------------------------------------------

// T06 (R03, E01, E02, E03, E04): a bad ProcessSpec is ErrInvalidInput naming the field, and starts nothing.
func TestStartRejectsInvalidProcessSpec(t *testing.T) {
	missingFolder := filepath.Join(t.TempDir(), "missing")
	someFile := filepath.Join(t.TempDir(), "not-a-folder.txt")
	if err := os.WriteFile(someFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("expected to write a file, got %v", err)
	}
	testCases := []struct {
		name          string
		changeSpec    func(spec *types.ProcessSpec)
		expectedField string
	}{
		{name: "empty command", changeSpec: func(spec *types.ProcessSpec) { spec.Command = []string{} }, expectedField: "command"},
		{name: "nil command", changeSpec: func(spec *types.ProcessSpec) { spec.Command = nil }, expectedField: "command"},
		{name: "blank command", changeSpec: func(spec *types.ProcessSpec) { spec.Command = []string{" "} }, expectedField: "command"},
		{name: "blank program with arguments", changeSpec: func(spec *types.ProcessSpec) { spec.Command = []string{" ", "main.ts"} }, expectedField: "command"},
		{name: "unknown language", changeSpec: func(spec *types.ProcessSpec) { spec.Language = "ruby" }, expectedField: "language"},
		{name: "language in other letter case", changeSpec: func(spec *types.ProcessSpec) { spec.Language = "TypeScript" }, expectedField: "language"},
		{name: "empty language", changeSpec: func(spec *types.ProcessSpec) { spec.Language = "" }, expectedField: "language"},
		{name: "missing working directory", changeSpec: func(spec *types.ProcessSpec) { spec.WorkingDirectory = missingFolder }, expectedField: "working_directory"},
		{name: "working directory is a file", changeSpec: func(spec *types.ProcessSpec) { spec.WorkingDirectory = someFile }, expectedField: "working_directory"},
		{name: "negative handshake timeout", changeSpec: func(spec *types.ProcessSpec) { spec.HandshakeTimeout = -time.Second }, expectedField: "handshake_timeout"},
		{name: "negative shutdown grace", changeSpec: func(spec *types.ProcessSpec) { spec.ShutdownGrace = -time.Second }, expectedField: "shutdown_grace"},
		{name: "negative max line bytes", changeSpec: func(spec *types.ProcessSpec) { spec.MaxLineBytes = -1 }, expectedField: "max_line_bytes"},
	}
	pidFolder := t.TempDir() // the parent's folder outlives the subtests, so the check below can read it
	var pidFilePaths []string

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			pidFilePath := filepath.Join(pidFolder, testCase.name+".pid")
			pidFilePaths = append(pidFilePaths, pidFilePath)
			spec := newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath)
			testCase.changeSpec(&spec)

			client, err := sidecar.Start(context.Background(), spec, types.Handlers{})

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
			if invalidInputError.Field != testCase.expectedField {
				t.Errorf("expected field %q, got %q", testCase.expectedField, invalidInputError.Field)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
			}
			if client != nil {
				t.Error("expected no client")
			}
		})
	}

	time.Sleep(300 * time.Millisecond) // give a wrongly started fake time to write its pid file
	for _, pidFilePath := range pidFilePaths {
		if _, found := readPIDFile(t, pidFilePath); found {
			t.Errorf("expected no process to start, but %s was written", pidFilePath)
		}
	}
}

// T07 (R02, R08): Start sends hello with forge_version and protocol_version 1 as id 1, and keeps the answer.
func TestStartCompletesHelloAndReportsCapabilities(t *testing.T) {
	client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})

	hello := client.Hello()
	capabilities := client.Capabilities()
	messages := receivedMessages(t, client)

	if hello.ProtocolVersion != sidecar.ProtocolVersion || hello.Language != sidecar.LanguageTypeScript || hello.SDKVersion != fakeSDKVersion {
		t.Errorf("expected hello 1/typescript/%s, got %+v", fakeSDKVersion, hello)
	}
	if strings.Join(capabilities, ",") != strings.Join(fakeCapabilities, ",") {
		t.Errorf("expected capabilities %v, got %v", fakeCapabilities, capabilities)
	}
	if len(messages) == 0 || messages[0].Method != "sidecar.hello" || string(messages[0].ID) != "1" || messages[0].JSONRPC != "2.0" {
		t.Fatalf("expected the first message to be sidecar.hello with id 1, got %+v", messages)
	}
	var helloParams types.HelloParams
	if err := json.Unmarshal(messages[0].Params, &helloParams); err != nil {
		t.Fatalf("expected hello params to decode, got %v", err)
	}
	if helloParams.ForgeVersion != version.Version || helloParams.ProtocolVersion != 1 {
		t.Errorf("expected forge_version %q and protocol_version 1, got %+v", version.Version, helloParams)
	}
}

// T08 (R04, E03, E04, E05, E06, E07, E08, E09, E10): every handshake failure is ErrSidecarUnavailable
// with a reason, and no process is left behind.
func TestStartReturnsUnavailableWhenSidecarFailsHandshake(t *testing.T) {
	notExecutable := filepath.Join(t.TempDir(), "not-executable")
	if err := os.WriteFile(notExecutable, []byte("#!/bin/sh\n"), 0o644); err != nil {
		t.Fatalf("expected to write a file, got %v", err)
	}
	testCases := []struct {
		name           string
		changeSpec     func(spec *types.ProcessSpec)
		extraEnv       string
		expectedReason string
		expectedCause  error
	}{
		{name: "program not on PATH", changeSpec: setCommand("forge-no-such-sidecar-program"), expectedReason: "could not start", expectedCause: exec.ErrNotFound},
		{name: "program not executable", changeSpec: setCommand(notExecutable), expectedReason: "could not start", expectedCause: fs.ErrPermission},
		{name: "exits 1 before hello", extraEnv: fakeBeforeHelloEnvName + "=" + fakeExitOneBeforeHello, expectedReason: "exit status 1"},
		{name: "exits 0 before hello", extraEnv: fakeBeforeHelloEnvName + "=" + fakeExitZeroBeforeHello, expectedReason: "exit status 0"},
		{name: "never answers hello", changeSpec: setHandshakeTimeout(200 * time.Millisecond), extraEnv: fakeBeforeHelloEnvName + "=" + fakeSilentBeforeHello, expectedReason: "sidecar.hello"},
		{name: "answers hello with an error", extraEnv: fakeBeforeHelloEnvName + "=" + fakeHelloError, expectedReason: "sidecar.hello"},
		{name: "capabilities is a string", extraEnv: fakeHelloResultEnvName + `={"protocol_version":1,"language":"typescript","sdk_version":"1","capabilities":"x"}`, expectedReason: "invalid hello result"},
		{name: "protocol_version is a string", extraEnv: fakeHelloResultEnvName + `={"protocol_version":"1","language":"typescript","sdk_version":"1","capabilities":[]}`, expectedReason: "invalid hello result"},
		{name: "result is null", extraEnv: fakeHelloResultEnvName + `=null`, expectedReason: "invalid hello result"},
		{name: "result is an array", extraEnv: fakeHelloResultEnvName + `=[1]`, expectedReason: "invalid hello result"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			pidFilePath := newPIDFilePath(t)
			spec := newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath, testCase.extraEnv)
			if testCase.changeSpec != nil {
				testCase.changeSpec(&spec)
			}
			startedAt := time.Now()

			client, err := sidecar.Start(context.Background(), spec, types.Handlers{})

			var unavailableError *sharederrors.ErrSidecarUnavailable
			if !errors.As(err, &unavailableError) {
				t.Fatalf("expected ErrSidecarUnavailable, got %v", err)
			}
			if !strings.Contains(unavailableError.Reason, testCase.expectedReason) || unavailableError.Language != sidecar.LanguageTypeScript {
				t.Errorf("expected a typescript reason containing %q, got %q / %q", testCase.expectedReason, unavailableError.Language, unavailableError.Reason)
			}
			if testCase.expectedCause != nil && !errors.Is(err, testCase.expectedCause) {
				t.Errorf("expected the cause %v to be kept, got %v", testCase.expectedCause, err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable || client != nil {
				t.Errorf("expected exit code 9 and no client, got %d / %v", sharederrors.ExitCodeFor(err), client)
			}
			if time.Since(startedAt) > 3*time.Second {
				t.Errorf("expected Start to give up quickly, it took %v", time.Since(startedAt))
			}
			requireProcessGone(t, pidFilePath)
		})
	}
}

// setCommand returns a spec change that replaces the command with one program.
func setCommand(program string) func(spec *types.ProcessSpec) {
	return func(spec *types.ProcessSpec) { spec.Command = []string{program} }
}

// setHandshakeTimeout returns a spec change that waits only this long for the hello answer. Only a sidecar that never
// answers needs a short limit: on a busy machine a sidecar that does answer may need longer than that to start.
func setHandshakeTimeout(timeout time.Duration) func(spec *types.ProcessSpec) {
	return func(spec *types.ProcessSpec) { spec.HandshakeTimeout = timeout }
}

// T09 (R05, E06, E07, E12, E13): a wrong protocol_version or language is ErrSidecarProtocolMismatch;
// the version is checked first; a missing field counts as its zero value.
func TestStartReturnsProtocolMismatchForWrongVersionOrLanguage(t *testing.T) {
	testCases := []struct {
		name             string
		helloResult      string
		expectedField    string
		expectedExpected string
		expectedGot      string
	}{
		{name: "version 2", helloResult: `{"protocol_version":2,"language":"typescript","sdk_version":"1","capabilities":[]}`, expectedField: "protocol_version", expectedExpected: "1", expectedGot: "2"},
		{name: "version 0", helloResult: `{"protocol_version":0,"language":"typescript","sdk_version":"1","capabilities":[]}`, expectedField: "protocol_version", expectedExpected: "1", expectedGot: "0"},
		{name: "version missing", helloResult: `{"language":"typescript","sdk_version":"1","capabilities":[]}`, expectedField: "protocol_version", expectedExpected: "1", expectedGot: "0"},
		{name: "python for a typescript spec", helloResult: `{"protocol_version":1,"language":"python","sdk_version":"1","capabilities":[]}`, expectedField: "language", expectedExpected: "typescript", expectedGot: "python"},
		{name: "language missing", helloResult: `{"protocol_version":1,"sdk_version":"1","capabilities":[]}`, expectedField: "language", expectedExpected: "typescript", expectedGot: ""},
		{name: "both wrong reports the version", helloResult: `{"protocol_version":2,"language":"python","sdk_version":"1","capabilities":[]}`, expectedField: "protocol_version", expectedExpected: "1", expectedGot: "2"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			pidFilePath := newPIDFilePath(t)
			spec := newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath, fakeHelloResultEnvName+"="+testCase.helloResult)

			_, err := sidecar.Start(context.Background(), spec, types.Handlers{})

			var mismatchError *sharederrors.ErrSidecarProtocolMismatch
			if !errors.As(err, &mismatchError) {
				t.Fatalf("expected ErrSidecarProtocolMismatch, got %v", err)
			}
			if mismatchError.Field != testCase.expectedField || mismatchError.Language != sidecar.LanguageTypeScript {
				t.Errorf("expected field %q for typescript, got %q / %q", testCase.expectedField, mismatchError.Field, mismatchError.Language)
			}
			if mismatchError.Expected != testCase.expectedExpected || mismatchError.Got != testCase.expectedGot {
				t.Errorf("expected %q got %q, error says %v / %v", testCase.expectedExpected, testCase.expectedGot, mismatchError.Expected, mismatchError.Got)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
				t.Errorf("expected exit code 9, got %d", sharederrors.ExitCodeFor(err))
			}
			requireProcessGone(t, pidFilePath)
		})
	}
}

// T25 (E05): a MaxLineBytes too small for the hello request fails Start with ErrSidecarUnavailable
// whose cause is ErrSidecarMessageTooLarge, and leaves no process behind.
func TestStartWithTinyMaxLineFailsAndStopsTheProcess(t *testing.T) {
	pidFilePath := newPIDFilePath(t)
	spec := newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath)
	spec.MaxLineBytes = 10

	client, err := sidecar.Start(context.Background(), spec, types.Handlers{})

	var unavailableError *sharederrors.ErrSidecarUnavailable
	if !errors.As(err, &unavailableError) || client != nil {
		t.Fatalf("expected ErrSidecarUnavailable and no client, got %v", err)
	}
	var tooLargeError *sharederrors.ErrSidecarMessageTooLarge
	if !errors.As(err, &tooLargeError) || tooLargeError.Method != "sidecar.hello" || tooLargeError.Limit != 10 {
		t.Errorf("expected the cause ErrSidecarMessageTooLarge for sidecar.hello with limit 10, got %v", err)
	}
	requireProcessGone(t, pidFilePath)
}

// T26 (R02, R09, E11, E14): Capabilities and Hello return copies; null or missing capabilities mean
// none; an empty sdk_version is accepted.
func TestHelloCapabilitiesAreCopiedAndMayBeEmpty(t *testing.T) {
	t.Run("callers cannot change the client's capabilities", func(t *testing.T) {
		client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})

		firstCopy := client.Capabilities()
		firstCopy[0] = "changed"
		helloCopy := client.Hello()
		helloCopy.Capabilities[0] = "changed too"

		if client.Capabilities()[0] != fakeCapabilities[0] || client.Hello().Capabilities[0] != fakeCapabilities[0] {
			t.Errorf("expected the client's capabilities to stay %q, got %v / %v", fakeCapabilities[0], client.Capabilities(), client.Hello().Capabilities)
		}
	})

	testCases := []struct {
		name        string
		helloResult string
	}{
		{name: "null capabilities and empty sdk_version", helloResult: `{"protocol_version":1,"language":"typescript","sdk_version":"","capabilities":null}`},
		{name: "missing capabilities and sdk_version", helloResult: `{"protocol_version":1,"language":"typescript"}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			client := startFakeSidecar(t, newFakeProcessSpec(t, fakeHelloResultEnvName+"="+testCase.helloResult), types.Handlers{})

			capabilities := client.Capabilities()
			err := client.Call(context.Background(), "test.echo", nil, nil)

			if len(capabilities) != 0 {
				t.Errorf("expected no capabilities, got %v", capabilities)
			}
			var notSupportedError *sharederrors.ErrCapabilityNotSupported
			if !errors.As(err, &notSupportedError) {
				t.Errorf("expected ErrCapabilityNotSupported, got %v", err)
			}
		})
	}
}

// T27 (E15): a Start context that is done before or during the handshake gives the same errors as a
// Call (cancelled → ErrSidecarCallCancelled, deadline → ErrSidecarCallTimedOut), and no process is left.
func TestStartContextDoneDuringHandshakeReturnsTypedError(t *testing.T) {
	testCases := []struct {
		name              string
		makeContext       func() (context.Context, context.CancelFunc)
		expectedErrorCode string
		expectedExitCode  int
	}{
		{name: "cancelled before Start", makeContext: alreadyCancelledContext, expectedErrorCode: "sidecar_call_cancelled", expectedExitCode: sharederrors.ExitCodeCancelled},
		{name: "cancelled during the handshake", makeContext: contextCancelledAfter100Milliseconds, expectedErrorCode: "sidecar_call_cancelled", expectedExitCode: sharederrors.ExitCodeCancelled},
		{name: "deadline during the handshake", makeContext: contextWithDeadlineIn100Milliseconds, expectedErrorCode: "sidecar_call_timed_out", expectedExitCode: sharederrors.ExitCodeDependencyUnavailable},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			pidFilePath := newPIDFilePath(t)
			spec := newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath, fakeBeforeHelloEnvName+"="+fakeSilentBeforeHello)
			startContext, cancel := testCase.makeContext()
			defer cancel()
			startedAt := time.Now()

			client, err := sidecar.Start(startContext, spec, types.Handlers{})

			if errorCodeOf(err) != testCase.expectedErrorCode || client != nil {
				t.Fatalf("expected %s and no client, got %v", testCase.expectedErrorCode, err)
			}
			if sharederrors.ExitCodeFor(err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(err))
			}
			if time.Since(startedAt) > 3*time.Second {
				t.Errorf("expected Start to stop at once, it took %v", time.Since(startedAt))
			}
			requireProcessGone(t, pidFilePath)
		})
	}
}

// alreadyCancelledContext returns a context that is cancelled before it is used.
func alreadyCancelledContext() (context.Context, context.CancelFunc) {
	cancelledContext, cancel := context.WithCancel(context.Background())
	cancel()
	return cancelledContext, cancel
}

// contextCancelledAfter100Milliseconds returns a context that is cancelled 100 ms from now.
func contextCancelledAfter100Milliseconds() (context.Context, context.CancelFunc) {
	cancellableContext, cancel := context.WithCancel(context.Background())
	time.AfterFunc(100*time.Millisecond, cancel)
	return cancellableContext, cancel
}

// contextWithDeadlineIn100Milliseconds returns a context whose deadline is 100 ms from now.
func contextWithDeadlineIn100Milliseconds() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 100*time.Millisecond)
}

// T28 (R07, R12, R13, E16, E38): a stray stdout line before hello is skipped, and a notification and a
// request that arrive before hello is answered reach the handlers.
func TestStartSkipsStrayLinesAndServesHandlersBeforeHello(t *testing.T) {
	t.Run("stray line before hello", func(t *testing.T) {
		spec := newFakeProcessSpec(t, fakeBeforeHelloEnvName+"="+fakeStrayBeforeHello)

		client, err := sidecar.Start(context.Background(), spec, types.Handlers{})

		if err != nil {
			t.Fatalf("expected Start to skip the stray line, got %v", err)
		}
		closeClientAtTestEnd(t, client)
	})

	t.Run("messages before hello reach the handlers", func(t *testing.T) {
		recorder := &handlerRecorder{requestResult: map[string]string{"answer": "yes"}}
		spec := newFakeProcessSpec(t, fakeBeforeHelloEnvName+"="+fakeEarlyMessages)
		client := startFakeSidecar(t, spec, types.Handlers{OnNotification: recorder.recordNotification, OnRequest: recorder.answerRequest})

		messages := receivedMessages(t, client)

		if strings.Join(recorder.methods(), ",") != "test.early_note,test.early_question" {
			t.Errorf("expected the early notification then the early request, got %v", recorder.methods())
		}
		answer := findReceivedByID(messages, `"early-1"`)
		if answer == nil || string(answer.Result) != `{"answer":"yes"}` {
			t.Errorf("expected Forge to answer early-1 with the handler's result, got %+v", answer)
		}
	})
}

// handlerRecorder is a tiny OnNotification/OnRequest pair that records what arrived.
type handlerRecorder struct {
	mutex         sync.Mutex
	arrived       []string
	requestResult any
	requestError  error
}

// recordNotification records a notification method.
func (recorder *handlerRecorder) recordNotification(method string, params json.RawMessage) {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	recorder.arrived = append(recorder.arrived, method)
}

// answerRequest records a request method and returns the configured answer.
func (recorder *handlerRecorder) answerRequest(method string, params json.RawMessage) (any, error) {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	recorder.arrived = append(recorder.arrived, method)
	return recorder.requestResult, recorder.requestError
}

// methods returns a copy of the methods that arrived, in order.
func (recorder *handlerRecorder) methods() []string {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	return append([]string{}, recorder.arrived...)
}

// findReceivedByID finds the message the fake read with exactly this raw id.
func findReceivedByID(messages []receivedMessage, rawID string) *receivedMessage {
	for index := range messages {
		if string(messages[index].ID) == rawID {
			return &messages[index]
		}
	}
	return nil
}

// T42 (E64): two Starts are two independent processes, each numbering its ids from 1.
func TestTwoStartsAreIndependentProcesses(t *testing.T) {
	firstPIDFile := newPIDFilePath(t)
	secondPIDFile := newPIDFilePath(t)
	firstClient := startFakeSidecar(t, newFakeProcessSpec(t, fakePIDFileEnvName+"="+firstPIDFile), types.Handlers{})
	secondClient := startFakeSidecar(t, newFakeProcessSpec(t, fakePIDFileEnvName+"="+secondPIDFile), types.Handlers{})

	firstMessages := receivedMessages(t, firstClient)
	secondMessages := receivedMessages(t, secondClient)
	closeErr := firstClient.Close(context.Background())
	echoErr := secondClient.Call(context.Background(), "test.echo", nil, nil)

	if string(firstMessages[0].ID) != "1" || string(secondMessages[0].ID) != "1" {
		t.Errorf("expected both hellos to use id 1, got %s and %s", firstMessages[0].ID, secondMessages[0].ID)
	}
	if waitForPIDFile(t, firstPIDFile) == waitForPIDFile(t, secondPIDFile) {
		t.Error("expected two different processes")
	}
	if closeErr != nil || echoErr != nil {
		t.Errorf("expected closing one client to leave the other working, got %v / %v", closeErr, echoErr)
	}
	requireProcessGone(t, firstPIDFile)
}

// ---------------------------------------------------------------------------------------------
// Calls
// ---------------------------------------------------------------------------------------------

// T11 (R06, E11): a message larger than MaxLineBytes is refused before anything is written, and the
// client stays usable.
func TestCallRejectsMessageLargerThanMaxLine(t *testing.T) {
	client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})
	hugeText := strings.Repeat("x", sidecar.DefaultMaxLineBytes+1)

	err := client.Call(context.Background(), "test.echo", map[string]string{"text": hugeText}, nil)

	var tooLargeError *sharederrors.ErrSidecarMessageTooLarge
	if !errors.As(err, &tooLargeError) {
		t.Fatalf("expected ErrSidecarMessageTooLarge, got %v", err)
	}
	if tooLargeError.Method != "test.echo" || tooLargeError.Limit != sidecar.DefaultMaxLineBytes || tooLargeError.Size <= sidecar.DefaultMaxLineBytes {
		t.Errorf("expected method test.echo, limit %d and a larger size, got %+v", sidecar.DefaultMaxLineBytes, tooLargeError)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
	if count := countReceivedMethod(receivedMessages(t, client), "test.echo"); count != 0 {
		t.Errorf("expected nothing to be written, the fake read %d test.echo messages", count)
	}
}

// T12 (R07, E09, E12, E13, E17, E18, E19): stray lines, JSON that is not an object, arrays and
// responses with unknown or non-integer ids are each logged at warn and ignored; blank lines and
// "\r\n" are accepted; the call still gets its own answer.
func TestReaderIgnoresStrayLinesAndAcceptsCRLF(t *testing.T) {
	bufferLogger, logBuffer := newBufferLogger()
	spec := newFakeProcessSpec(t)
	spec.Logger = bufferLogger
	client := startFakeSidecar(t, spec, types.Handlers{})
	ignoredLines := []string{
		"npm WARN deprecated left-pad@1.0.0",
		"[1,2]",
		`"just a string"`,
		"42",
		"null",
		`{"jsonrpc":"2.0","id":99,"result":{}}`,
		`{"jsonrpc":"2.0","id":"abc","result":{}}`,
		`{"jsonrpc":"2.0","id":1.5,"result":{}}`,
		`{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"Parse error"}}`,
	}
	strayText := "\n\r\n" + strings.Join(ignoredLines, "\r\n") + "\r\n\n"
	var answer struct {
		OK bool `json:"ok"`
	}

	err := client.Call(context.Background(), "test.write_stdout_then_reply", map[string]string{"stdout": strayText, "line_ending": "\r\n"}, &answer)
	echoErr := client.Call(context.Background(), "test.echo", nil, nil)

	if err != nil || !answer.OK {
		t.Fatalf("expected the call to get its own answer, got %v / %+v", err, answer)
	}
	if echoErr != nil {
		t.Errorf("expected the client to stay usable, got %v", echoErr)
	}
	warnCount := len(logLinesContaining(logBuffer.String(), "level=WARN"))
	if warnCount != len(ignoredLines) {
		t.Errorf("expected %d warnings (one per ignored line, none for blank lines), got %d:\n%s", len(ignoredLines), warnCount, logBuffer.String())
	}
}

// T13 (R07, E10, E22): a stdout line longer than MaxLineBytes breaks the client: the pending call and
// every later call get ErrSidecarProtocolViolation, and the process is killed.
func TestOverlongLineBreaksTheClient(t *testing.T) {
	pidFilePath := newPIDFilePath(t)
	client := startFakeSidecar(t, newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath), types.Handlers{})

	pendingErr := client.Call(context.Background(), "test.huge_line", map[string]int{"size": sidecar.DefaultMaxLineBytes + 1024*1024}, nil)
	laterErr := client.Call(context.Background(), "test.echo", nil, nil)

	for _, err := range []error{pendingErr, laterErr} {
		var violationError *sharederrors.ErrSidecarProtocolViolation
		if !errors.As(err, &violationError) {
			t.Errorf("expected ErrSidecarProtocolViolation, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
			t.Errorf("expected exit code 9, got %d", sharederrors.ExitCodeFor(err))
		}
	}
	requireProcessGone(t, pidFilePath)
}

// T14 (R08, E15, E60): 50 Calls at the same time each get the answer to their own params (run with -race).
func TestConcurrentCallsGetTheirOwnResults(t *testing.T) {
	const callCount = 50
	client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})
	results := make([]int, callCount)
	callErrors := make([]error, callCount)
	var waitGroup sync.WaitGroup

	for index := 0; index < callCount; index++ {
		waitGroup.Add(1)
		go func(callIndex int) {
			defer waitGroup.Done()
			var echoed struct {
				Index int `json:"index"`
			}
			callErrors[callIndex] = client.Call(context.Background(), "test.echo", map[string]int{"index": callIndex}, &echoed)
			results[callIndex] = echoed.Index
		}(index)
	}
	waitGroup.Wait()

	for index := 0; index < callCount; index++ {
		if callErrors[index] != nil || results[index] != index {
			t.Errorf("call %d: expected its own index back, got %d / %v", index, results[index], callErrors[index])
		}
	}
}

// T15 (R09, E26, E28): a method missing from the capabilities is ErrCapabilityNotSupported, not sent.
func TestCallToMissingCapabilityFailsWithoutSending(t *testing.T) {
	client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})

	err := client.Call(context.Background(), "text.extract", map[string]string{"html": "<p>x</p>", "url": "https://example.com"}, nil)

	var notSupportedError *sharederrors.ErrCapabilityNotSupported
	if !errors.As(err, &notSupportedError) {
		t.Fatalf("expected ErrCapabilityNotSupported, got %v", err)
	}
	if notSupportedError.Capability != "text.extract" || notSupportedError.Language != sidecar.LanguageTypeScript {
		t.Errorf("expected capability text.extract for typescript, got %+v", notSupportedError)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
		t.Errorf("expected exit code 9, got %d", sharederrors.ExitCodeFor(err))
	}
	if count := countReceivedMethod(receivedMessages(t, client), "text.extract"); count != 0 {
		t.Errorf("expected nothing sent, the fake read %d text.extract messages", count)
	}
}

// T33 (R09, E27): sidecar.hello and sidecar.shutdown may be called without being in the capabilities.
func TestHelloAndShutdownCanBeCalledWithoutCapability(t *testing.T) {
	client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})
	var helloAgain types.HelloResult

	helloErr := client.Call(context.Background(), "sidecar.hello", types.HelloParams{ForgeVersion: version.Version, ProtocolVersion: sidecar.ProtocolVersion}, &helloAgain)
	shutdownErr := client.Call(context.Background(), "sidecar.shutdown", nil, nil)
	closeErr := client.Close(context.Background())

	if helloErr != nil || helloAgain.Language != sidecar.LanguageTypeScript {
		t.Errorf("expected a second hello to work, got %v / %+v", helloErr, helloAgain)
	}
	if shutdownErr != nil {
		t.Errorf("expected sidecar.shutdown to be sent, got %v", shutdownErr)
	}
	if closeErr != nil {
		t.Errorf("expected Close after a shutdown to return nil, got %v", closeErr)
	}
}

// T16 (R10, E14, E20, E29, E30, E31): error responses become typed errors with their exit codes;
// ErrorData keeps error.data exactly (nil when absent or null) and Error() never contains it; a
// response with both or neither of result and error fails only that call.
func TestRemoteErrorsBecomeTypedErrors(t *testing.T) {
	client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})
	budgetData := `{"session_id":"s1-secret-session","usage":{"input_tokens":3,"cost_usd":0.5}}`
	testCases := []struct {
		name              string
		members           string
		expectedErrorCode string
		expectedExitCode  int
		expectedData      string
	}{
		{name: "-32001", members: `,"error":{"code":-32001,"message":"no"}`, expectedErrorCode: "capability_not_supported", expectedExitCode: 9},
		{name: "-32002 with data", members: `,"error":{"code":-32002,"message":"aborted","data":{"session_id":"s2"}}`, expectedErrorCode: "sidecar_run_aborted", expectedExitCode: 10, expectedData: `{"session_id":"s2"}`},
		{name: "-32003 without data", members: `,"error":{"code":-32003,"message":"sdk broke"}`, expectedErrorCode: "sidecar_upstream_error", expectedExitCode: 9},
		{name: "-32004 with data", members: `,"error":{"code":-32004,"message":"over budget","data":` + budgetData + `}`, expectedErrorCode: "sidecar_budget_exceeded", expectedExitCode: 10, expectedData: budgetData},
		{name: "-32603", members: `,"error":{"code":-32603,"message":"internal"}`, expectedErrorCode: "sidecar_call_failed", expectedExitCode: 1},
		{name: "unknown code 7", members: `,"error":{"code":7,"message":"odd"}`, expectedErrorCode: "sidecar_call_failed", expectedExitCode: 1},
		{name: "missing message", members: `,"error":{"code":-32602}`, expectedErrorCode: "sidecar_call_failed", expectedExitCode: 1},
		{name: "null data", members: `,"error":{"code":-32603,"message":"x","data":null}`, expectedErrorCode: "sidecar_call_failed", expectedExitCode: 1},
		{name: "string data", members: `,"error":{"code":-32603,"message":"x","data":"oops"}`, expectedErrorCode: "sidecar_call_failed", expectedExitCode: 1, expectedData: `"oops"`},
		{name: "both result and error", members: `,"result":{},"error":{"code":-32603,"message":"x"}`, expectedErrorCode: "sidecar_protocol_violation", expectedExitCode: 9},
		{name: "neither result nor error", members: ``, expectedErrorCode: "sidecar_protocol_violation", expectedExitCode: 9},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := client.Call(context.Background(), "test.reply_with", map[string]string{"members": testCase.members}, nil)

			if errorCodeOf(err) != testCase.expectedErrorCode || sharederrors.ExitCodeFor(err) != testCase.expectedExitCode {
				t.Fatalf("expected %s with exit %d, got %v (exit %d)", testCase.expectedErrorCode, testCase.expectedExitCode, err, sharederrors.ExitCodeFor(err))
			}
			requireErrorData(t, err, testCase.expectedData)
			if echoErr := client.Call(context.Background(), "test.echo", nil, nil); echoErr != nil {
				t.Errorf("expected the client to stay usable, got %v", echoErr)
			}
		})
	}
}

// requireErrorData checks ErrorData on the remote errors that carry it, and that Error() never shows it.
func requireErrorData(t *testing.T, err error, expectedData string) {
	t.Helper()
	var dataCarrier errorDataCarrier
	if !errors.As(err, &dataCarrier) {
		if expectedData != "" {
			t.Errorf("expected an error with ErrorData, got %v", err)
		}
		return
	}
	actualData := dataCarrier.ErrorData()
	if expectedData == "" && actualData != nil {
		t.Errorf("expected ErrorData nil, got %s", actualData)
	}
	if expectedData != "" && string(actualData) != expectedData {
		t.Errorf("expected ErrorData %s exactly, got %s", expectedData, actualData)
	}
	if expectedData != "" && strings.Contains(err.Error(), expectedData) {
		t.Errorf("expected Error() not to contain the data, got %q", err.Error())
	}
	if strings.Contains(err.Error(), "s1-secret-session") {
		t.Errorf("expected Error() not to contain the data, got %q", err.Error())
	}
}

// T17 (R11, E20, E21, E31, E32, E33): a cancelled call is ErrSidecarCallCancelled (exit 10), a passed
// deadline is ErrSidecarCallTimedOut (exit 9); a late response is dropped and the next call works; a
// context that is already done sends nothing.
func TestCallCancelledOrTimedOutReturnsTypedError(t *testing.T) {
	t.Run("cancelled mid-call, response arrives later", func(t *testing.T) {
		client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})
		callContext, cancel := context.WithCancel(context.Background())
		defer cancel()
		time.AfterFunc(50*time.Millisecond, cancel)

		err := client.Call(callContext, "test.slow_echo", map[string]any{"delay_ms": 400, "text": "late"}, nil)
		var nextAnswer struct {
			Text string `json:"text"`
		}
		nextErr := client.Call(context.Background(), "test.echo", map[string]string{"text": "next"}, &nextAnswer)

		var cancelledError *sharederrors.ErrSidecarCallCancelled
		if !errors.As(err, &cancelledError) || cancelledError.Method != "test.slow_echo" || !errors.Is(err, context.Canceled) {
			t.Errorf("expected ErrSidecarCallCancelled for test.slow_echo wrapping context.Canceled, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled {
			t.Errorf("expected exit code 10, got %d", sharederrors.ExitCodeFor(err))
		}
		if nextErr != nil || nextAnswer.Text != "next" {
			t.Errorf("expected the next call to get its own answer, got %v / %q", nextErr, nextAnswer.Text)
		}
	})

	t.Run("deadline passes", func(t *testing.T) {
		client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})
		callContext, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()

		err := client.Call(callContext, "test.slow_echo", map[string]any{"delay_ms": 400}, nil)

		var timedOutError *sharederrors.ErrSidecarCallTimedOut
		if !errors.As(err, &timedOutError) || timedOutError.Method != "test.slow_echo" || !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("expected ErrSidecarCallTimedOut wrapping context.DeadlineExceeded, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
			t.Errorf("expected exit code 9, got %d", sharederrors.ExitCodeFor(err))
		}
	})

	t.Run("context already done sends nothing", func(t *testing.T) {
		client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})
		cancelledContext, cancel := alreadyCancelledContext()
		defer cancel()
		expiredContext, cancelExpired := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancelExpired()

		cancelledErr := client.Call(cancelledContext, "test.echo", nil, nil)
		expiredErr := client.Call(expiredContext, "test.echo", nil, nil)

		if errorCodeOf(cancelledErr) != "sidecar_call_cancelled" || errorCodeOf(expiredErr) != "sidecar_call_timed_out" {
			t.Errorf("expected cancelled and timed out, got %v / %v", cancelledErr, expiredErr)
		}
		if count := countReceivedMethod(receivedMessages(t, client), "test.echo"); count != 0 {
			t.Errorf("expected nothing sent, the fake read %d test.echo messages", count)
		}
	})
}

// T30 (E23, E26): a blank method or params that cannot be encoded are ErrInvalidInput; nothing is
// sent and the client stays usable.
func TestCallRejectsBlankMethodAndUnencodableParams(t *testing.T) {
	client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})
	testCases := []struct {
		name          string
		method        string
		params        any
		expectedField string
	}{
		{name: "empty method", method: "", params: nil, expectedField: "method"},
		{name: "blank method", method: "   ", params: nil, expectedField: "method"},
		{name: "channel params", method: "test.echo", params: make(chan int), expectedField: "params"},
		{name: "function params", method: "test.echo", params: map[string]any{"callback": func() {}}, expectedField: "params"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := client.Call(context.Background(), testCase.method, testCase.params, nil)

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) || invalidInputError.Field != testCase.expectedField {
				t.Errorf("expected ErrInvalidInput for %q, got %v", testCase.expectedField, err)
			}
		})
	}
	messages := receivedMessages(t, client)
	if len(messages) != 2 {
		t.Errorf("expected only hello and test.received on the wire, got %+v", messages)
	}
}

// T32 (E24): a result that does not fit the caller's value is ErrSidecarProtocolViolation for that
// call only.
func TestCallWithResultThatDoesNotFitReturnsProtocolViolation(t *testing.T) {
	client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})
	var answer struct {
		Text string `json:"text"`
	}

	err := client.Call(context.Background(), "test.reply_with", map[string]string{"members": `,"result":"not an object"`}, &answer)
	echoErr := client.Call(context.Background(), "test.echo", nil, nil)

	var violationError *sharederrors.ErrSidecarProtocolViolation
	if !errors.As(err, &violationError) {
		t.Errorf("expected ErrSidecarProtocolViolation, got %v", err)
	}
	if echoErr != nil {
		t.Errorf("expected the client to stay usable, got %v", echoErr)
	}
}

// ---------------------------------------------------------------------------------------------
// Notifications and sidecar requests
// ---------------------------------------------------------------------------------------------

// T18 (R12): notifications reach OnNotification in arrival order; with no handler they are dropped.
func TestNotificationsArriveInOrder(t *testing.T) {
	t.Run("in order", func(t *testing.T) {
		const notificationCount = 100
		collector := &notificationCollector{}
		client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{OnNotification: collector.collect})

		err := client.Call(context.Background(), "test.notify", map[string]int{"count": notificationCount}, nil)

		if err != nil {
			t.Fatalf("expected test.notify to work, got %v", err)
		}
		indexes := collector.collected()
		if len(indexes) != notificationCount {
			t.Fatalf("expected %d notifications before the answer, got %d", notificationCount, len(indexes))
		}
		for position, index := range indexes {
			if index != position {
				t.Fatalf("expected notification %d at position %d, got %d", position, position, index)
			}
		}
	})

	t.Run("nil handler drops them", func(t *testing.T) {
		client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})

		err := client.Call(context.Background(), "test.notify", map[string]int{"count": 5}, nil)

		if err != nil {
			t.Errorf("expected the call to work with no handler, got %v", err)
		}
	})
}

// notificationCollector records the index of every test.note notification.
type notificationCollector struct {
	mutex   sync.Mutex
	indexes []int
}

// collect records one notification.
func (collector *notificationCollector) collect(method string, params json.RawMessage) {
	var note struct {
		Index int `json:"index"`
	}
	if method != "test.note" || json.Unmarshal(params, &note) != nil {
		return
	}
	collector.mutex.Lock()
	defer collector.mutex.Unlock()
	collector.indexes = append(collector.indexes, note.Index)
}

// collected returns a copy of the indexes in arrival order.
func (collector *notificationCollector) collected() []int {
	collector.mutex.Lock()
	defer collector.mutex.Unlock()
	return append([]int{}, collector.indexes...)
}

// forgeAnswer is Forge's answer to a sidecar request, as the fake read it.
type forgeAnswer struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code int `json:"code"`
	} `json:"error"`
}

// askForgeThroughFake makes the fake send Forge a request with this raw id and returns Forge's answer.
func askForgeThroughFake(t *testing.T, client types.Client, rawRequestID string) forgeAnswer {
	t.Helper()
	var fakeAnswer struct {
		Answer string `json:"answer"`
	}
	params := map[string]json.RawMessage{"request_id": json.RawMessage(rawRequestID)}
	if err := client.Call(context.Background(), "test.ask", params, &fakeAnswer); err != nil {
		t.Fatalf("expected test.ask to work, got %v", err)
	}
	var answer forgeAnswer
	if err := json.Unmarshal([]byte(fakeAnswer.Answer), &answer); err != nil {
		t.Fatalf("expected Forge's answer to be JSON, got %q", fakeAnswer.Answer)
	}
	return answer
}

// T19 (R13, E23, E24, E36, E37): sidecar requests are answered with OnRequest's result, -32603 when it
// fails or its result cannot be encoded, -32601 when there is no OnRequest; the id is echoed exactly
// and a nil result is sent as {}.
func TestSidecarRequestsAreAnsweredByHandler(t *testing.T) {
	testCases := []struct {
		name           string
		recorder       *handlerRecorder
		rawRequestID   string
		expectedResult string
		expectedCode   int
	}{
		{name: "result, string id", recorder: &handlerRecorder{requestResult: map[string]any{"allow": false, "rule": "read_denied"}}, rawRequestID: `"gate-1"`, expectedResult: `{"allow":false,"rule":"read_denied"}`},
		{name: "result, integer id", recorder: &handlerRecorder{requestResult: map[string]bool{"allow": true}}, rawRequestID: `7`, expectedResult: `{"allow":true}`},
		{name: "result, integer id beyond float precision", recorder: &handlerRecorder{requestResult: map[string]bool{"allow": true}}, rawRequestID: `9007199254740993`, expectedResult: `{"allow":true}`},
		{name: "nil result becomes an empty object", recorder: &handlerRecorder{}, rawRequestID: `8`, expectedResult: `{}`},
		{name: "handler error", recorder: &handlerRecorder{requestError: errors.New("gate broke")}, rawRequestID: `9`, expectedCode: -32603},
		{name: "result that cannot be encoded", recorder: &handlerRecorder{requestResult: make(chan int)}, rawRequestID: `10`, expectedCode: -32603},
		{name: "no handler", recorder: nil, rawRequestID: `"gate-2"`, expectedCode: -32601},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			handlers := types.Handlers{}
			if testCase.recorder != nil {
				handlers.OnRequest = testCase.recorder.answerRequest
			}
			client := startFakeSidecar(t, newFakeProcessSpec(t), handlers)

			answer := askForgeThroughFake(t, client, testCase.rawRequestID)

			if string(answer.ID) != testCase.rawRequestID || answer.JSONRPC != "2.0" {
				t.Errorf("expected id %s echoed exactly with jsonrpc 2.0, got %s / %q", testCase.rawRequestID, answer.ID, answer.JSONRPC)
			}
			requireForgeAnswer(t, answer, testCase.expectedResult, testCase.expectedCode)
			if testCase.recorder != nil && strings.Join(testCase.recorder.methods(), ",") != "test.question" {
				t.Errorf("expected OnRequest to get test.question, got %v", testCase.recorder.methods())
			}
		})
	}
}

// requireForgeAnswer checks that Forge answered with exactly the result, or with the error code.
func requireForgeAnswer(t *testing.T, answer forgeAnswer, expectedResult string, expectedCode int) {
	t.Helper()
	if expectedCode != 0 {
		if answer.Error == nil || answer.Error.Code != expectedCode || answer.Result != nil {
			t.Errorf("expected error %d and no result, got %+v", expectedCode, answer)
		}
		return
	}
	if answer.Error != nil || string(answer.Result) != expectedResult {
		t.Errorf("expected result %s and no error, got %s / %+v", expectedResult, answer.Result, answer.Error)
	}
}

// ---------------------------------------------------------------------------------------------
// Crash, Close and the Start context
// ---------------------------------------------------------------------------------------------

// T21 (R15, E16, E39, E40, E41): when the sidecar dies the pending call and every later call get
// ErrSidecarCrashed with the exit status.
func TestCrashFailsPendingAndLaterCalls(t *testing.T) {
	testCases := []struct {
		name               string
		params             map[string]any
		expectedExitStatus int
		expectedText       string
	}{
		{name: "exit 3", params: map[string]any{"exit_code": 3}, expectedExitStatus: 3, expectedText: "exit status 3"},
		{name: "exit 0 while open", params: map[string]any{"exit_code": 0}, expectedExitStatus: 0, expectedText: "exit status 0"},
		{name: "partial last line then exit 4", params: map[string]any{"exit_code": 4, "partial_line": `{"jsonrpc":"2.0","id":2,"res`}, expectedExitStatus: 4, expectedText: "exit status 4"},
		{name: "killed by a signal", params: map[string]any{"kill_by_signal": true}, expectedExitStatus: -1, expectedText: "signal"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			pidFilePath := newPIDFilePath(t)
			client := startFakeSidecar(t, newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath), types.Handlers{})

			pendingErr := client.Call(context.Background(), "test.crash", testCase.params, nil)
			laterErr := client.Call(context.Background(), "test.echo", nil, nil)

			for _, err := range []error{pendingErr, laterErr} {
				var crashedError *sharederrors.ErrSidecarCrashed
				if !errors.As(err, &crashedError) {
					t.Fatalf("expected ErrSidecarCrashed, got %v", err)
				}
				if crashedError.ExitStatus != testCase.expectedExitStatus || !strings.Contains(err.Error(), testCase.expectedText) {
					t.Errorf("expected exit status %d and %q in the message, got %d / %q", testCase.expectedExitStatus, testCase.expectedText, crashedError.ExitStatus, err.Error())
				}
				if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
					t.Errorf("expected exit code 9, got %d", sharederrors.ExitCodeFor(err))
				}
			}
			requireProcessGone(t, pidFilePath)
		})
	}
}

// T22 (R16, E17, E18, E19, E43, E46): Close shuts down gracefully, or kills after ShutdownGrace when
// the sidecar ignores shutdown; later calls are ErrSidecarClosed (exit 1); a second Close is nil.
func TestCloseShutsDownGracefullyThenKills(t *testing.T) {
	t.Run("graceful", func(t *testing.T) {
		pidFilePath := newPIDFilePath(t)
		spec := newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath)
		spec.ShutdownGrace = 10 * time.Second
		client := startFakeSidecar(t, spec, types.Handlers{})
		startedAt := time.Now()

		firstCloseErr := client.Close(context.Background())
		closeDuration := time.Since(startedAt)
		secondCloseErr := client.Close(context.Background())
		callErr := client.Call(context.Background(), "test.echo", nil, nil)

		if firstCloseErr != nil || secondCloseErr != nil {
			t.Errorf("expected both Close calls to return nil, got %v / %v", firstCloseErr, secondCloseErr)
		}
		if closeDuration > 5*time.Second {
			t.Errorf("expected a sidecar that exits on shutdown not to wait for the grace, took %v", closeDuration)
		}
		var closedError *sharederrors.ErrSidecarClosed
		if !errors.As(callErr, &closedError) || closedError.Language != sidecar.LanguageTypeScript {
			t.Errorf("expected ErrSidecarClosed for typescript, got %v", callErr)
		}
		if sharederrors.ExitCodeFor(callErr) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(callErr))
		}
		requireProcessGone(t, pidFilePath)
	})

	t.Run("sidecar ignores shutdown", func(t *testing.T) {
		pidFilePath := newPIDFilePath(t)
		spec := newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath, fakeShutdownEnvName+"="+fakeIgnoreShutdown)
		spec.ShutdownGrace = 300 * time.Millisecond
		client := startFakeSidecar(t, spec, types.Handlers{})
		startedAt := time.Now()

		closeErr := client.Close(context.Background())
		closeDuration := time.Since(startedAt)

		if closeErr != nil {
			t.Errorf("expected Close to return nil, got %v", closeErr)
		}
		if closeDuration < spec.ShutdownGrace || closeDuration > spec.ShutdownGrace+3*time.Second {
			t.Errorf("expected Close to wait the grace (%v) and then kill, took %v", spec.ShutdownGrace, closeDuration)
		}
		requireProcessGone(t, pidFilePath)
	})
}

// T34 (E34): Close while calls are in flight fails them with ErrSidecarClosed; nothing hangs (run with -race).
func TestCloseDuringInFlightCallsFailsThemWithClosed(t *testing.T) {
	const callCount = 20
	client := startFakeSidecar(t, newFakeProcessSpec(t), types.Handlers{})
	callErrors := make(chan error, callCount)
	for index := 0; index < callCount; index++ {
		go func() { callErrors <- client.Call(context.Background(), "test.hang", nil, nil) }()
	}
	waitUntilFakeReceived(t, client, "test.hang", callCount)

	closeErr := client.Close(context.Background())

	if closeErr != nil {
		t.Errorf("expected Close to return nil, got %v", closeErr)
	}
	for index := 0; index < callCount; index++ {
		select {
		case err := <-callErrors:
			var closedError *sharederrors.ErrSidecarClosed
			if !errors.As(err, &closedError) {
				t.Errorf("expected ErrSidecarClosed, got %v", err)
			}
		case <-time.After(processGoneTimeout):
			t.Fatal("expected every in-flight call to return after Close")
		}
	}
}

// T35 (D06, E42): Close also kills child processes that keep the sidecar's stdout open.
func TestCloseKillsChildProcessesThatHoldTheOutput(t *testing.T) {
	pidFilePath := newPIDFilePath(t)
	childPIDFilePath := filepath.Join(t.TempDir(), "child.pid")
	spec := newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath, fakeChildPIDFileEnvName+"="+childPIDFilePath)
	spec.ShutdownGrace = 300 * time.Millisecond
	client := startFakeSidecar(t, spec, types.Handlers{})
	waitForPIDFile(t, childPIDFilePath)
	startedAt := time.Now()

	closeErr := client.Close(context.Background())

	if closeErr != nil {
		t.Errorf("expected Close to return nil, got %v", closeErr)
	}
	if time.Since(startedAt) > 5*time.Second {
		t.Errorf("expected Close not to hang on the child's open stdout, took %v", time.Since(startedAt))
	}
	requireProcessGone(t, pidFilePath)
	requireProcessGone(t, childPIDFilePath)
}

// T36 (E44, E45): Close returns nil and leaves no process after a crash, after a failed shutdown, and
// with a cancelled context (which skips the grace and kills at once).
func TestCloseAfterCrashOrFailedShutdownOrCancelledContextReturnsNil(t *testing.T) {
	t.Run("after a crash", func(t *testing.T) {
		pidFilePath := newPIDFilePath(t)
		client := startFakeSidecar(t, newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath), types.Handlers{})
		_ = client.Call(context.Background(), "test.crash", map[string]int{"exit_code": 3}, nil) // the crash itself is T21

		closeErr := client.Close(context.Background())

		if closeErr != nil {
			t.Errorf("expected Close after a crash to return nil, got %v", closeErr)
		}
		requireProcessGone(t, pidFilePath)
	})

	t.Run("shutdown answered with an error", func(t *testing.T) {
		pidFilePath := newPIDFilePath(t)
		spec := newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath, fakeShutdownEnvName+"="+fakeShutdownError)
		client := startFakeSidecar(t, spec, types.Handlers{})

		closeErr := client.Close(context.Background())

		if closeErr != nil {
			t.Errorf("expected Close to return nil, got %v", closeErr)
		}
		requireProcessGone(t, pidFilePath)
	})

	t.Run("cancelled context kills without waiting the grace", func(t *testing.T) {
		pidFilePath := newPIDFilePath(t)
		spec := newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath, fakeShutdownEnvName+"="+fakeIgnoreShutdown)
		spec.ShutdownGrace = 10 * time.Second
		client := startFakeSidecar(t, spec, types.Handlers{})
		cancelledContext, cancel := alreadyCancelledContext()
		defer cancel()
		startedAt := time.Now()

		closeErr := client.Close(cancelledContext)

		if closeErr != nil {
			t.Errorf("expected Close to return nil, got %v", closeErr)
		}
		if time.Since(startedAt) > 5*time.Second {
			t.Errorf("expected a cancelled context to skip the 10 s grace, took %v", time.Since(startedAt))
		}
		requireProcessGone(t, pidFilePath)
	})
}

// T23 (R17, E47): cancelling the Start context kills the sidecar; the pending call gets ErrSidecarCallCancelled.
func TestStartContextCancelKillsSidecar(t *testing.T) {
	pidFilePath := newPIDFilePath(t)
	startContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	client, err := sidecar.Start(startContext, newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath), types.Handlers{})
	if err != nil {
		t.Fatalf("expected the fake to start, got %v", err)
	}
	t.Cleanup(func() { closeClientAtTestEnd(t, client) })
	pendingErrors := make(chan error, 1)
	go func() { pendingErrors <- client.Call(context.Background(), "test.hang", nil, nil) }()
	waitUntilFakeReceived(t, client, "test.hang", 1)

	cancel()

	select {
	case pendingErr := <-pendingErrors:
		var cancelledError *sharederrors.ErrSidecarCallCancelled
		if !errors.As(pendingErr, &cancelledError) {
			t.Errorf("expected ErrSidecarCallCancelled, got %v", pendingErr)
		}
	case <-time.After(processGoneTimeout):
		t.Fatal("expected the pending call to return after the Start context was cancelled")
	}
	requireProcessGone(t, pidFilePath)
}

// ---------------------------------------------------------------------------------------------
// Environment and working directory
// ---------------------------------------------------------------------------------------------

// T38 (D13, E50): the sidecar inherits Forge's environment, and a ProcessSpec.Env entry wins over an
// inherited one with the same name.
func TestSpecEnvironmentWinsOverInheritedEnvironment(t *testing.T) {
	t.Setenv("FORGE_FAKE_SIDECAR_MARKER", "inherited")
	t.Setenv("FORGE_FAKE_SIDECAR_ONLY_INHERITED", "yes")
	client := startFakeSidecar(t, newFakeProcessSpec(t, "FORGE_FAKE_SIDECAR_MARKER=from-spec"), types.Handlers{})

	markerValue := fakeEnvironmentValue(t, client, "FORGE_FAKE_SIDECAR_MARKER")
	inheritedValue := fakeEnvironmentValue(t, client, "FORGE_FAKE_SIDECAR_ONLY_INHERITED")

	if markerValue != "from-spec" {
		t.Errorf("expected the spec's value to win, got %q", markerValue)
	}
	if inheritedValue != "yes" {
		t.Errorf("expected Forge's environment to be inherited, got %q", inheritedValue)
	}
}

// fakeEnvironmentValue asks the fake for one of its environment variables.
func fakeEnvironmentValue(t *testing.T, client types.Client, name string) string {
	t.Helper()
	var answer struct {
		Value string `json:"value"`
	}
	if err := client.Call(context.Background(), "test.env", map[string]string{"name": name}, &answer); err != nil {
		t.Fatalf("expected test.env to work, got %v", err)
	}
	return answer.Value
}

// T39 (E51): the sidecar runs in WorkingDirectory, also with spaces in it and when it is relative to
// Forge's own working directory.
func TestWorkingDirectoryWithSpacesAndRelativePath(t *testing.T) {
	baseFolder := t.TempDir()
	folderWithSpaces := filepath.Join(baseFolder, "my sidecar folder")
	if err := os.Mkdir(folderWithSpaces, 0o755); err != nil {
		t.Fatalf("expected to make a folder, got %v", err)
	}
	t.Chdir(baseFolder)
	testCases := []struct {
		name             string
		workingDirectory string
	}{
		{name: "absolute with spaces", workingDirectory: folderWithSpaces},
		{name: "relative to Forge's directory", workingDirectory: "my sidecar folder"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := newFakeProcessSpec(t)
			spec.WorkingDirectory = testCase.workingDirectory
			client := startFakeSidecar(t, spec, types.Handlers{})
			var answer struct {
				Directory string `json:"directory"`
			}

			err := client.Call(context.Background(), "test.cwd", nil, &answer)

			if err != nil {
				t.Fatalf("expected test.cwd to work, got %v", err)
			}
			if resolvedPath(t, answer.Directory) != resolvedPath(t, folderWithSpaces) {
				t.Errorf("expected the sidecar to run in %q, got %q", folderWithSpaces, answer.Directory)
			}
		})
	}
}

// resolvedPath follows symbolic links (macOS temp folders live behind /var → /private/var).
func resolvedPath(t *testing.T, path string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("expected to resolve %s, got %v", path, err)
	}
	return resolved
}
