package sidecar

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/validators"
	"harness_cli/internal/version"
)

// ProtocolVersion is the only protocol version this client speaks.
const ProtocolVersion = 1

// Languages a sidecar may be written in, and the defaults used for zero ProcessSpec values.
const (
	LanguageTypeScript      = "typescript"
	LanguagePython          = "python"
	defaultHandshakeTimeout = 30 * time.Second
	defaultShutdownGrace    = 2 * time.Second
	DefaultMaxLineBytes     = 8 * 1024 * 1024
	MaxStderrLineBytes      = 4 * 1024
)

// Reasons and field names used in the errors of this file.
const (
	invalidHelloResultReason = "invalid hello result"
	methodFieldName          = "method"
	paramsFieldName          = "params"
	protocolVersionFieldName = "protocol_version"
	emptyParams              = "{}"
)

// Client is one running sidecar process.
type Client interface {
	// Call sends a request and decodes the response's result into result.
	// nil params are sent as {}; a nil result means the result is discarded.
	Call(ctx context.Context, method string, params any, result any) error
	// Capabilities returns a copy of the methods the sidecar announced in its hello answer.
	Capabilities() []string
	// Hello returns a copy of the sidecar's full hello answer.
	Hello() HelloResult
	// Close shuts the sidecar down and leaves no process behind. A second Close returns nil.
	Close(ctx context.Context) error
}

// Handlers receive what the sidecar sends on its own. Both run on the reader goroutine, in arrival order, so
// they must be quick and must not call the Client (spec D08).
type Handlers struct {
	// OnNotification receives every notification (such as agent.event). nil drops them.
	OnNotification func(method string, params json.RawMessage)
	// OnRequest answers every sidecar request (such as gate.decide_tool_call). nil answers -32601.
	OnRequest func(method string, params json.RawMessage) (any, error)
}

// ProcessSpec says how to start one sidecar. Zero durations and sizes mean the defaults above.
type ProcessSpec struct {
	Language         string   // typescript | python
	Command          []string // program and arguments, e.g. ["node", "<home>/typescript/src/main.ts"]
	WorkingDirectory string   // "" = Forge's own working directory
	Env              []string // added after os.Environ(), so an entry here wins
	HandshakeTimeout time.Duration
	ShutdownGrace    time.Duration
	MaxLineBytes     int
	Logger           *slog.Logger // stderr lines (debug) and protocol warnings (warn); nil = discard
}

// HelloParams are the params of sidecar.hello.
type HelloParams struct {
	ForgeVersion    string `json:"forge_version"`
	ProtocolVersion int    `json:"protocol_version"`
}

// HelloResult is the sidecar's answer to sidecar.hello.
type HelloResult struct {
	ProtocolVersion int      `json:"protocol_version"`
	Language        string   `json:"language"`
	SDKVersion      string   `json:"sdk_version"`
	Capabilities    []string `json:"capabilities"`
}

// sidecarClient is the Client of one sidecar process.
type sidecarClient struct {
	spec         ProcessSpec
	handlers     Handlers
	startContext context.Context //nolint:containedctx // deliberate: the Start context is the process lifetime, and the reader reads it after Start returns; when it ends, os/exec kills the process group (spec R17)
	command      *exec.Cmd
	stdin        io.WriteCloser
	stdout       io.ReadCloser
	stderr       *stderrWriter
	writeMutex   sync.Mutex // one message is written at a time
	calls        *pendingCalls
	// readerDone is closed once when the reader goroutine exits, so Close can wait for it (see ADR 0005).
	readerDone chan struct{}
	hello      HelloResult // set once, before Start returns
}

// Start spawns the sidecar, runs sidecar.hello and checks protocol_version and language.
func Start(ctx context.Context, spec ProcessSpec, handlers Handlers) (Client, error) {
	// 1. Check the spec and fill in the defaults. Nothing starts when the spec is wrong.
	if err := validateProcessSpec(spec); err != nil {
		return nil, err
	}
	spec = withDefaults(spec)

	// 2. A Start context that is already done starts nothing.
	if ctx.Err() != nil {
		return nil, errorForDoneContext(helloMethod, ctx.Err())
	}

	// 3. Start the process. The reader goroutine starts reading its stdout.
	client, err := startProcess(ctx, spec, handlers)
	if err != nil {
		return nil, sharederrors.NewErrSidecarUnavailable(spec.Language, "could not start "+spec.Command[0]+": "+err.Error(), err)
	}

	// 4. Say hello and wait for the answer, at most HandshakeTimeout.
	hello, err := client.sayHello(ctx)
	if err != nil {
		client.stopProcess(ctx)
		return nil, err
	}

	// 5. Check that the sidecar speaks our protocol version and is the language we asked for.
	if err := guardHelloMatches(spec.Language, hello); err != nil {
		client.stopProcess(ctx)
		return nil, err
	}

	client.hello = hello
	return client, nil
}

// startProcess starts the command with its three pipes and the reader goroutine.
func startProcess(startContext context.Context, spec ProcessSpec, handlers Handlers) (*sidecarClient, error) {
	command := exec.CommandContext(startContext, spec.Command[0], spec.Command[1:]...)
	command.Dir = spec.WorkingDirectory
	command.Env = append(os.Environ(), spec.Env...)
	command.WaitDelay = spec.ShutdownGrace // bounds how long Wait waits for the stderr pipe (spec D05)
	stderr := newStderrWriter(spec.Logger, spec.Language)
	command.Stderr = stderr
	prepareProcessGroup(command)

	stdin, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, errors.Join(err, stdin.Close())
	}
	if err := command.Start(); err != nil {
		return nil, err
	}

	client := &sidecarClient{
		spec: spec, handlers: handlers, startContext: startContext, command: command,
		stdin: stdin, stdout: stdout, stderr: stderr,
		calls: newPendingCalls(spec.Language), readerDone: make(chan struct{}),
	}
	go client.readMessages(newLineScanner(stdout, spec.MaxLineBytes))
	return client, nil
}

// sayHello sends sidecar.hello and decodes the answer. Every failure becomes ErrSidecarUnavailable, except a
// Start context that ended, which gives the same error as a Call would.
func (client *sidecarClient) sayHello(ctx context.Context) (HelloResult, error) {
	handshakeContext, cancel := context.WithTimeout(ctx, client.spec.HandshakeTimeout)
	defer cancel()

	helloParams := HelloParams{ForgeVersion: version.Version, ProtocolVersion: ProtocolVersion}
	var rawHello json.RawMessage
	if err := client.call(handshakeContext, helloMethod, helloParams, &rawHello); err != nil {
		return HelloResult{}, client.handshakeError(err)
	}
	return client.decodeHelloResult(rawHello)
}

// handshakeError explains why sidecar.hello failed, as ErrSidecarUnavailable with the call error as its cause.
func (client *sidecarClient) handshakeError(callError error) error {
	if client.startContext.Err() != nil {
		return errorForDoneContext(helloMethod, client.startContext.Err())
	}

	var crashedError *sharederrors.ErrSidecarCrashed
	var timedOutError *sharederrors.ErrSidecarCallTimedOut
	var tooLargeError *sharederrors.ErrSidecarMessageTooLarge
	reason := "sidecar.hello failed: " + callError.Error()
	switch {
	case errors.As(callError, &crashedError):
		reason = "it exited before answering sidecar.hello (" + describeExitStatus(crashedError.ExitStatus) + ")"
	case errors.As(callError, &timedOutError):
		reason = "it did not answer sidecar.hello within " + client.spec.HandshakeTimeout.String()
	case errors.As(callError, &tooLargeError):
		reason = "the sidecar.hello request is longer than the line limit"
	}
	return sharederrors.NewErrSidecarUnavailable(client.spec.Language, reason, callError)
}

// describeExitStatus turns an exit status into words; -1 means a signal killed the process.
func describeExitStatus(exitStatus int) string {
	if exitStatus < 0 {
		return "killed by a signal"
	}
	return "exit status " + strconv.Itoa(exitStatus)
}

// decodeHelloResult reads the hello answer. It must be a JSON object whose fields have the right JSON types;
// missing fields become zero values and are judged by guardHelloMatches.
func (client *sidecarClient) decodeHelloResult(rawHello json.RawMessage) (HelloResult, error) {
	trimmedHello := bytes.TrimSpace(rawHello)
	if len(trimmedHello) == 0 || trimmedHello[0] != '{' {
		return HelloResult{}, sharederrors.NewErrSidecarUnavailable(client.spec.Language, invalidHelloResultReason, nil)
	}

	var hello HelloResult
	if err := json.Unmarshal(trimmedHello, &hello); err != nil {
		return HelloResult{}, sharederrors.NewErrSidecarUnavailable(client.spec.Language, invalidHelloResultReason+": "+err.Error(), err)
	}
	return hello, nil
}

// guardHelloMatches checks the protocol version first, then the language (spec R05).
func guardHelloMatches(language string, hello HelloResult) error {
	if hello.ProtocolVersion != ProtocolVersion {
		return sharederrors.NewErrSidecarProtocolMismatch(language, protocolVersionFieldName, strconv.Itoa(ProtocolVersion), strconv.Itoa(hello.ProtocolVersion))
	}
	if hello.Language != language {
		return sharederrors.NewErrSidecarProtocolMismatch(language, languageFieldName, language, hello.Language)
	}
	return nil
}

// Call sends one request and waits for its response (spec R08–R11).
func (client *sidecarClient) Call(ctx context.Context, method string, params any, result any) error {
	// 1. Check the method name and that the sidecar offers the method. Nothing is sent otherwise.
	if err := validators.RequireNotBlank(methodFieldName, method); err != nil {
		return err
	}
	if err := client.guardMethodIsOffered(method); err != nil {
		return err
	}

	// 2. Send the request, wait for its response and decode the result.
	return client.call(ctx, method, params, result)
}

// guardMethodIsOffered allows sidecar.hello, sidecar.shutdown and every method the hello answer announced.
func (client *sidecarClient) guardMethodIsOffered(method string) error {
	if method == helloMethod || method == shutdownMethod {
		return nil
	}
	for _, capability := range client.hello.Capabilities {
		if capability == method {
			return nil
		}
	}
	return sharederrors.NewErrCapabilityNotSupported(client.spec.Language, method)
}

// call is Call without the capability check; Start uses it for sidecar.hello.
func (client *sidecarClient) call(ctx context.Context, method string, params any, result any) error {
	encodedParams, err := encodeParams(params)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return errorForDoneContext(method, ctx.Err())
	}

	response, err := client.sendAndWait(ctx, method, encodedParams)
	if err != nil {
		return err
	}
	responseResult, err := client.resultOf(method, response)
	if err != nil {
		return err
	}
	return client.decodeResult(method, responseResult, result)
}

// encodeParams turns the params into JSON; nil (or JSON null) becomes {}.
func encodeParams(params any) (json.RawMessage, error) {
	if params == nil {
		return json.RawMessage(emptyParams), nil
	}
	encodedParams, err := json.Marshal(params)
	if err != nil {
		return nil, sharederrors.NewErrInvalidInput(paramsFieldName, "cannot be encoded as JSON: "+err.Error())
	}
	if string(encodedParams) == jsonNull {
		return json.RawMessage(emptyParams), nil
	}
	return encodedParams, nil
}

// sendAndWait writes the request under its new id and waits for the answer to that id.
func (client *sidecarClient) sendAndWait(ctx context.Context, method string, params json.RawMessage) (wireMessage, error) {
	id, answerChannel, err := client.calls.add(method)
	if err != nil {
		return wireMessage{}, err
	}

	err = client.writeMessage(newRequestMessage(id, method, params), method)
	var tooLargeError *sharederrors.ErrSidecarMessageTooLarge
	if errors.As(err, &tooLargeError) {
		client.calls.remove(id)
		return wireMessage{}, err
	}
	if err != nil && !errors.Is(err, os.ErrClosed) {
		// The sidecar stopped reading its stdin, so it cannot be trusted: stop it. The reader then fails
		// this call with the reason. (os.ErrClosed means Close closed stdin; Close fails the call itself.)
		client.killProcessGroupIfRunning()
	}
	return client.waitForAnswer(ctx, id, method, answerChannel)
}

// writeMessage writes one message as one line, under the write lock.
func (client *sidecarClient) writeMessage(message wireMessage, method string) error {
	line, err := encodeLine(message, method, client.spec.MaxLineBytes)
	if err != nil {
		return err
	}

	client.writeMutex.Lock()
	defer client.writeMutex.Unlock()
	_, err = client.stdin.Write(line)
	return err
}

// waitForAnswer waits for the response, or for the context to end. A response that arrives after the
// context ended is dropped by the reader.
func (client *sidecarClient) waitForAnswer(ctx context.Context, id int64, method string, answerChannel chan callAnswer) (wireMessage, error) {
	select {
	case answer := <-answerChannel:
		return answer.response, answer.err
	case <-ctx.Done():
		client.calls.remove(id)
		return wireMessage{}, errorForDoneContext(method, ctx.Err())
	}
}

// resultOf returns the response's result, or the typed error of its error (spec R10).
func (client *sidecarClient) resultOf(method string, response wireMessage) (json.RawMessage, error) {
	hasResult := len(response.Result) > 0
	hasError := response.Error != nil
	if hasResult == hasError {
		reason := "its answer to " + method + " has both or neither of result and error"
		return nil, sharederrors.NewErrSidecarProtocolViolation(client.spec.Language, reason)
	}
	if hasError {
		return nil, remoteError(client.spec.Language, method, *response.Error)
	}
	return response.Result, nil
}

// decodeResult decodes the result into the caller's value; a nil value discards it.
func (client *sidecarClient) decodeResult(method string, responseResult json.RawMessage, result any) error {
	if result == nil {
		return nil
	}
	if err := json.Unmarshal(responseResult, result); err != nil {
		reason := "its result for " + method + " does not fit the expected shape: " + err.Error()
		return sharederrors.NewErrSidecarProtocolViolation(client.spec.Language, reason)
	}
	return nil
}

// Capabilities returns a copy of the hello capabilities.
func (client *sidecarClient) Capabilities() []string {
	return append([]string{}, client.hello.Capabilities...)
}

// Hello returns a copy of the hello answer.
func (client *sidecarClient) Hello() HelloResult {
	helloCopy := client.hello
	helloCopy.Capabilities = client.Capabilities()
	return helloCopy
}

// Close sends sidecar.shutdown, closes stdin, waits up to ShutdownGrace and then kills the process group
// (spec R16). It always returns nil: whatever happens, no process is left behind.
func (client *sidecarClient) Close(ctx context.Context) error {
	// 1. Only the first Close does the work. Calls that still wait get ErrSidecarClosed.
	if alreadyClosing := client.calls.beginClosing(); alreadyClosing {
		return nil
	}

	// 2. Ask the sidecar to stop: send sidecar.shutdown (skipped when ctx is already done), then close stdin.
	if ctx.Err() == nil {
		client.sendShutdown()
	}
	client.closeStdin()

	// 3. Give it ShutdownGrace to exit by itself.
	if client.waitForReader(ctx, client.spec.ShutdownGrace) {
		return nil
	}

	// 4. Then kill its whole process group and wait until the reader has collected it.
	client.stopProcess(ctx)
	return nil
}

// sendShutdown writes sidecar.shutdown without waiting for the answer. Close does not need the answer: it
// watches the process exit instead. When the write lock is busy, a Call is stuck writing to a sidecar that
// stopped reading, so the polite request is skipped and the kill in Close frees that Call.
func (client *sidecarClient) sendShutdown() {
	if client.readerIsDone() || !client.writeMutex.TryLock() {
		return
	}
	defer client.writeMutex.Unlock()

	id := client.calls.addShutdown()
	line, err := encodeLine(newRequestMessage(id, shutdownMethod, json.RawMessage(emptyParams)), shutdownMethod, client.spec.MaxLineBytes)
	if err != nil {
		return // a tiny MaxLineBytes; closing stdin asks the sidecar to stop just as well
	}
	// A failed write means the sidecar is already gone; Close goes on to collect it, so the error is not needed.
	_, _ = client.stdin.Write(line)
}

// closeStdin closes the sidecar's stdin, which also asks a host to exit.
func (client *sidecarClient) closeStdin() {
	// A failed close means cmd.Wait already closed stdin after the process exited; nothing is left to do.
	_ = client.stdin.Close()
}

// waitForReader waits until the reader has collected the process, the grace has passed or ctx ends.
// It reports whether the reader finished.
func (client *sidecarClient) waitForReader(ctx context.Context, grace time.Duration) bool {
	graceTimer := time.NewTimer(grace)
	defer graceTimer.Stop()

	select {
	case <-client.readerDone:
		return true
	case <-graceTimer.C:
		return false
	case <-ctx.Done():
		return false
	}
}

// stopProcess kills the process group and waits until the reader has collected the process. If something
// outside the group still holds stdout open after the grace, closing Forge's end stops the reader.
func (client *sidecarClient) stopProcess(ctx context.Context) {
	client.killProcessGroupIfRunning()
	// WithoutCancel: the wait must run its full grace even when ctx has already ended.
	if client.waitForReader(context.WithoutCancel(ctx), client.spec.ShutdownGrace) {
		return
	}
	if err := client.stdout.Close(); err != nil {
		client.spec.Logger.Warn("could not close the sidecar's stdout", "language", client.spec.Language, "error", err.Error())
	}
	<-client.readerDone
}

// killProcessGroupIfRunning kills the process group unless the reader already collected the process: after
// that, its process id may belong to another process.
func (client *sidecarClient) killProcessGroupIfRunning() {
	if client.readerIsDone() {
		return
	}
	if err := killProcessGroup(client.command.Process); err != nil {
		client.spec.Logger.Warn("could not kill the sidecar", "language", client.spec.Language, "error", err.Error())
	}
}

// readerIsDone reports whether the reader goroutine has finished.
func (client *sidecarClient) readerIsDone() bool {
	select {
	case <-client.readerDone:
		return true
	default:
		return false
	}
}
