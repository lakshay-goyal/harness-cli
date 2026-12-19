package testutil

import (
	"context"
	"os/exec"
	"strings"

	"harness_cli/internal/types"
)

// FakeAnswer is what a scripted program does when it runs.
type FakeAnswer struct {
	Result types.ProcessResult
	Err    error
}

// FakeProcessRunner is a scripted process runner for the Python tests: no program is ever started. LookPath answers
// from Paths. Run records every request, then asks Handler; a nil Handler, or a Handler that returns nil, makes the
// program "not found".
type FakeProcessRunner struct {
	Paths    map[string]string // program name -> full path; a missing name is exec.ErrNotFound
	Handler  func(request types.ProcessRequest) *FakeAnswer
	Requests []types.ProcessRequest
}

// NewFakeProcessRunner returns a runner that knows no program.
func NewFakeProcessRunner() *FakeProcessRunner {
	return &FakeProcessRunner{Paths: map[string]string{}}
}

// LookPath returns the path from the table, or exec's not-found error.
func (runner *FakeProcessRunner) LookPath(program string) (string, error) {
	path, found := runner.Paths[program]
	if !found {
		return "", &exec.Error{Name: program, Err: exec.ErrNotFound}
	}
	return path, nil
}

// Run records the request and returns what the Handler says.
func (runner *FakeProcessRunner) Run(ctx context.Context, request types.ProcessRequest) (types.ProcessResult, error) {
	runner.Requests = append(runner.Requests, request)
	if runner.Handler != nil {
		if answer := runner.Handler(request); answer != nil {
			return answer.Result, answer.Err
		}
	}
	return types.ProcessResult{}, &exec.Error{Name: firstWord(request.Command), Err: exec.ErrNotFound}
}

// CommandLines returns every recorded command as one space-joined line, in order.
func (runner *FakeProcessRunner) CommandLines() []string {
	lines := []string{}
	for _, request := range runner.Requests {
		lines = append(lines, strings.Join(request.Command, " "))
	}
	return lines
}

// firstWord returns the first element of a command, or "".
func firstWord(command []string) string {
	if len(command) == 0 {
		return ""
	}
	return command[0]
}
