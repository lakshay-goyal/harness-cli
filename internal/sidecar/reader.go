package sidecar

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
)

// Messages of the protocol warnings the reader logs. They never contain the line itself (spec D12).
const (
	warnNotAJSONObject      = "ignored a sidecar stdout line that is not a JSON object"
	warnNotAMessage         = "ignored a sidecar stdout line that is not a JSON-RPC message"
	warnNonIntegerID        = "ignored a sidecar response whose id is not an integer"
	warnUnknownID           = "ignored a sidecar response for an id nobody waits for"
	warnAnswerNotSent       = "could not answer a sidecar request"
	overlongLineReasonStart = "it wrote a stdout line longer than"
)

// readMessages is the reader goroutine: the only code that reads the sidecar's stdout and the only code that
// calls cmd.Wait (spec D05). When stdout ends it waits for the process, flushes the stderr log and fails every
// call that still waits.
func (client *sidecarClient) readMessages(scanner *bufio.Scanner) {
	defer close(client.readerDone)

	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) > client.spec.MaxLineBytes {
			client.breakOnOverlongLine()
			break
		}
		client.handleLine(line)
	}
	if errors.Is(scanner.Err(), bufio.ErrTooLong) {
		client.breakOnOverlongLine()
	}

	waitError := client.waitForExit()
	client.stderr.flush()
	client.calls.failAll(client.failureAfterExit(waitError))
}

// waitForExit waits for a process whose stdout ended, and leaves nothing of its process group behind.
func (client *sidecarClient) waitForExit() error {
	// A process that closed its stdout can never answer again. If it does not exit by itself, it is killed after the
	// grace; otherwise this wait, and every call that waits for an answer, would never end.
	killTimer := time.AfterFunc(client.spec.ShutdownGrace, client.killProcessGroupIfRunning)
	waitError := client.command.Wait()
	killTimer.Stop()

	// The programs the sidecar started may still run (spec D06). Their group keeps its id while one of them is alive,
	// and an empty group is not an error.
	if err := killProcessGroup(client.command.Process); err != nil {
		client.spec.Logger.Warn("could not stop the programs the sidecar started", "language", client.spec.Language, "error", err.Error())
	}
	return waitError
}

// breakOnOverlongLine treats the sidecar as broken: the stream can no longer be trusted (spec R07, D03).
// Every waiting and later call fails with ErrSidecarProtocolViolation, then the process group is killed.
func (client *sidecarClient) breakOnOverlongLine() {
	reason := fmt.Sprintf("%s %d bytes", overlongLineReasonStart, client.spec.MaxLineBytes)
	client.calls.failAll(clientFailure{err: sharederrors.NewErrSidecarProtocolViolation(client.spec.Language, reason)})
	client.killProcessGroupIfRunning()
}

// failureAfterExit says why calls fail once the process has exited: the Start context ended, or it crashed.
func (client *sidecarClient) failureAfterExit(waitError error) clientFailure {
	if client.startContext.Err() != nil {
		return clientFailure{startContextError: client.startContext.Err()}
	}
	exitStatus := -1 // what ProcessState reports for a process killed by a signal
	if client.command.ProcessState != nil {
		exitStatus = client.command.ProcessState.ExitCode()
	}
	return clientFailure{err: sharederrors.NewErrSidecarCrashedWithOutput(client.spec.Language, exitStatus, client.stderr.lastOutput(), waitError)}
}

// handleLine classifies one stdout line as a response, a notification or a request (spec R07).
// Blank lines are skipped; anything that is not a JSON-RPC object is logged and ignored.
func (client *sidecarClient) handleLine(line []byte) {
	trimmedLine := bytes.TrimSpace(line)
	if len(trimmedLine) == 0 {
		return
	}
	if trimmedLine[0] != '{' {
		client.warn(warnNotAJSONObject, len(line))
		return
	}

	var message wireMessage
	if err := json.Unmarshal(trimmedLine, &message); err != nil {
		client.warn(warnNotAMessage, len(line))
		return
	}
	if message.Method != "" {
		client.handleSidecarMessage(message)
		return
	}
	client.handleResponse(message, len(line))
}

// handleResponse hands a response to the call that waits for its id.
func (client *sidecarClient) handleResponse(message wireMessage, lineLength int) {
	id, err := strconv.ParseInt(string(message.ID), 10, 64)
	if err != nil {
		client.warn(warnNonIntegerID, lineLength)
		return
	}
	if !client.calls.deliver(id, message) {
		client.warn(warnUnknownID, lineLength)
	}
}

// handleSidecarMessage passes a notification to OnNotification, or answers a request with OnRequest.
// Both handlers run here, on the reader goroutine, so they see messages in arrival order (spec D08).
func (client *sidecarClient) handleSidecarMessage(message wireMessage) {
	isNotification := len(message.ID) == 0
	if isNotification {
		if client.handlers.OnNotification != nil {
			client.handlers.OnNotification(message.Method, message.Params)
		}
		return
	}

	answer := client.answerSidecarRequest(message)
	err := client.writeMessage(answer, message.Method)
	var tooLargeError *sharederrors.ErrSidecarMessageTooLarge
	if errors.As(err, &tooLargeError) {
		answer = newErrorMessage(message.ID, ErrorCodeInternalError, "forge's answer to "+message.Method+" is longer than the line limit")
		err = client.writeMessage(answer, message.Method)
	}
	if err != nil {
		// The sidecar is going away; a host denies the tool when it gets no answer (spec §4.1 Gate).
		client.warn(warnAnswerNotSent, 0)
	}
}

// answerSidecarRequest builds Forge's answer to a sidecar request (spec R13): the handler's result,
// -32601 when there is no handler, -32603 when the handler fails or its result cannot be encoded.
func (client *sidecarClient) answerSidecarRequest(request wireMessage) wireMessage {
	if client.handlers.OnRequest == nil {
		return newErrorMessage(request.ID, ErrorCodeMethodNotFound, "method not found: "+request.Method)
	}

	result, err := client.handlers.OnRequest(request.Method, request.Params)
	if err != nil {
		return newErrorMessage(request.ID, ErrorCodeInternalError, "forge could not answer "+request.Method+": "+err.Error())
	}
	if result == nil {
		return newResultMessage(request.ID, json.RawMessage("{}"))
	}
	encodedResult, err := json.Marshal(result)
	if err != nil {
		return newErrorMessage(request.ID, ErrorCodeInternalError, "forge could not encode its answer to "+request.Method)
	}
	return newResultMessage(request.ID, encodedResult)
}

// warn logs a protocol warning with the sidecar's language and the size of the line, never its text.
func (client *sidecarClient) warn(message string, lineLength int) {
	client.spec.Logger.Warn(message, "language", client.spec.Language, "line_bytes", lineLength)
}
