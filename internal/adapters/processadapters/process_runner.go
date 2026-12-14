package processadapters

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

const (
	defaultMaxOutputBytes = 16 * 1024 * 1024
	processWaitDelay      = 2 * time.Second
)

// osProcessRunner is the ProcessRunner that uses os/exec.
type osProcessRunner struct{}

// NewProcessRunner returns the os/exec runner.
func NewProcessRunner() types.ProcessRunner {
	return &osProcessRunner{}
}

// LookPath returns the program's path, or the error exec.LookPath gives.
func (runner *osProcessRunner) LookPath(program string) (string, error) {
	return exec.LookPath(program)
}

// Run runs one program to the end and returns what it did.
func (runner *osProcessRunner) Run(ctx context.Context, request types.ProcessRequest) (types.ProcessResult, error) {
	// 1. Check the request and that the caller still wants the program to run.
	if err := checkProcessRequest(request); err != nil {
		return types.ProcessResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return types.ProcessResult{}, err
	}

	// 2. Limit the run by the timeout, when there is one.
	runContext, stopRunContext := contextWithOptionalTimeout(ctx, request.Timeout)
	defer stopRunContext()

	// 3. Build the command with capped output buffers.
	command := exec.CommandContext(runContext, request.Command[0], request.Command[1:]...)
	command.Dir = request.WorkingDirectory
	command.Env = request.Env
	command.WaitDelay = processWaitDelay
	if request.Stdin != nil {
		command.Stdin = bytes.NewReader(request.Stdin)
	}
	outputLimit := outputLimitFor(request)
	stdoutBuffer := &cappedBuffer{limit: outputLimit}
	stderrBuffer := &cappedBuffer{limit: outputLimit}
	command.Stdout = stdoutBuffer
	command.Stderr = stderrBuffer
	configureProcessGroup(command)

	// 4. Start it, wait for it, and say why it stopped.
	if err := command.Start(); err != nil {
		return types.ProcessResult{}, err
	}
	waitError := command.Wait()
	if err := whyRunStopped(ctx, runContext); err != nil {
		return types.ProcessResult{}, err
	}
	exitCode, err := exitCodeOf(command, waitError)
	if err != nil {
		return types.ProcessResult{}, err
	}
	return types.ProcessResult{
		ExitCode:        exitCode,
		Stdout:          stdoutBuffer.data.Bytes(),
		Stderr:          stderrBuffer.data.Bytes(),
		StdoutTruncated: stdoutBuffer.truncated,
		StderrTruncated: stderrBuffer.truncated,
	}, nil
}

// checkProcessRequest rejects an empty command or a blank program name.
func checkProcessRequest(request types.ProcessRequest) error {
	if len(request.Command) == 0 || strings.TrimSpace(request.Command[0]) == "" {
		return sharederrors.NewErrInvalidInput("command", "must name a program")
	}
	return nil
}

// contextWithOptionalTimeout limits ctx by timeout when timeout is above zero.
func contextWithOptionalTimeout(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	if timeout > 0 {
		return context.WithTimeout(ctx, timeout)
	}
	return context.WithCancel(ctx)
}

// outputLimitFor returns the per-stream output cap of a request.
func outputLimitFor(request types.ProcessRequest) int {
	if request.MaxOutputBytes > 0 {
		return request.MaxOutputBytes
	}
	return defaultMaxOutputBytes
}

// whyRunStopped returns the caller's context error first, then the timeout, or nil when neither ended the run.
func whyRunStopped(callerContext context.Context, runContext context.Context) error {
	if err := callerContext.Err(); err != nil {
		return err
	}
	return runContext.Err()
}

// exitCodeOf turns the result of Wait into an exit code. A non-zero exit is data, not an error.
// WaitDelay expiring only means a child the program left behind still holds the pipes open;
// the program itself has finished, so its exit code and output still count.
func exitCodeOf(command *exec.Cmd, waitError error) (int, error) {
	if waitError == nil {
		return 0, nil
	}
	if errors.Is(waitError, exec.ErrWaitDelay) && command.ProcessState != nil {
		return command.ProcessState.ExitCode(), nil
	}
	var exitError *exec.ExitError
	if errors.As(waitError, &exitError) {
		return exitError.ExitCode(), nil
	}
	return 0, waitError
}

// cappedBuffer keeps the first limit bytes written to it and throws the rest away.
type cappedBuffer struct {
	limit     int
	data      bytes.Buffer
	truncated bool
}

// Write keeps what fits and always reports the full length, so the program is never blocked.
func (buffer *cappedBuffer) Write(bytesToWrite []byte) (int, error) {
	room := buffer.limit - buffer.data.Len()
	if room >= len(bytesToWrite) {
		buffer.data.Write(bytesToWrite)
		return len(bytesToWrite), nil
	}
	if room > 0 {
		buffer.data.Write(bytesToWrite[:room])
	}
	buffer.truncated = true
	return len(bytesToWrite), nil
}
