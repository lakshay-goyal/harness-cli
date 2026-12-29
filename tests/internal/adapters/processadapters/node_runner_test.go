package processadapters_test

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/types"
)

// nodeRunnerFakeProcessRunner records every request and answers each Run with the same result or error.
type nodeRunnerFakeProcessRunner struct {
	requests []types.ProcessRequest
	result   types.ProcessResult
	err      error
}

// Run records the request and returns the canned answer.
func (runner *nodeRunnerFakeProcessRunner) Run(ctx context.Context, request types.ProcessRequest) (types.ProcessResult, error) {
	runner.requests = append(runner.requests, request)
	return runner.result, runner.err
}

// LookPath is never used by the node runner.
func (runner *nodeRunnerFakeProcessRunner) LookPath(program string) (string, error) {
	return program, nil
}

// nodeRunnerSteppingClock returns a clock that moves forward by step on every call.
func nodeRunnerSteppingClock(start time.Time, step time.Duration) func() time.Time {
	current := start
	return func() time.Time {
		now := current
		current = current.Add(step)
		return now
	}
}

// T03 (R33): Run passes [nodeCommand, arguments…], the folder, the environment and the timeout to the process
// runner, and a non-zero exit comes back as a result with the duration of the injected clock.
func TestNodeRunnerRunsNodeWithArgumentsDirectoryAndTimeout(t *testing.T) {
	processRunner := &nodeRunnerFakeProcessRunner{result: types.ProcessResult{ExitCode: 1, Stdout: []byte("out"), Stderr: []byte("SyntaxError: bad\n")}}
	clock := nodeRunnerSteppingClock(time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC), 1500*time.Millisecond)
	nodeRunner := processadapters.NewNodeRunner("/opt/my node/bin/node", processRunner, clock)

	result, err := nodeRunner.Run(context.Background(), types.NodeRunRequest{
		Directory:   "/work/my project",
		Arguments:   []string{"src/main.ts", "--check"},
		Environment: []string{"FORGE_DIR=.forge"},
		Timeout:     60 * time.Second,
	})

	if err != nil {
		t.Fatalf("expected a non-zero exit to be a result, got error %v", err)
	}
	if len(processRunner.requests) != 1 {
		t.Fatalf("expected one process run, got %d", len(processRunner.requests))
	}
	request := processRunner.requests[0]
	expectedCommand := []string{"/opt/my node/bin/node", "src/main.ts", "--check"}
	if !reflect.DeepEqual(request.Command, expectedCommand) {
		t.Errorf("expected command %q, got %q", expectedCommand, request.Command)
	}
	if request.WorkingDirectory != "/work/my project" || request.Timeout != 60*time.Second {
		t.Errorf("expected folder and timeout to be passed on, got %q and %v", request.WorkingDirectory, request.Timeout)
	}
	if !reflect.DeepEqual(request.Env, []string{"FORGE_DIR=.forge"}) {
		t.Errorf("expected the environment to be passed on, got %q", request.Env)
	}
	if result.ExitCode != 1 || string(result.Stdout) != "out" || string(result.Stderr) != "SyntaxError: bad\n" {
		t.Errorf("expected exit 1 with the output, got %+v", result)
	}
	if result.Duration != 1500*time.Millisecond {
		t.Errorf("expected the duration measured by the injected clock (1.5s), got %v", result.Duration)
	}
}

// T03 (R33): a nil environment stays nil, so node gets Forge's own environment.
func TestNodeRunnerKeepsANilEnvironment(t *testing.T) {
	processRunner := &nodeRunnerFakeProcessRunner{}
	nodeRunner := processadapters.NewNodeRunner("node", processRunner, time.Now)

	_, err := nodeRunner.Run(context.Background(), types.NodeRunRequest{Directory: "out", Arguments: []string{"src/main.ts"}})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if processRunner.requests[0].Env != nil {
		t.Errorf("expected a nil environment, got %q", processRunner.requests[0].Env)
	}
}

// T04 (R33, E10, E13): CheckVersion runs [node, --version] with a 10 s timeout and returns stdout trimmed;
// a non-zero exit is *apperrors.ErrNodeVersionUnreadable with the trimmed stderr (at most 200 characters);
// a start failure comes back as the raw error.
func TestNodeRunnerCheckVersionTrimsOutputAndReportsFailures(t *testing.T) {
	startError := &exec.Error{Name: "node", Err: exec.ErrNotFound}
	longStderr := strings.Repeat("x", 300)
	testCases := []struct {
		name            string
		result          types.ProcessResult
		runError        error
		expectedVersion string
		expectedOutput  string
		expectUnread    bool
		expectStartErr  bool
	}{
		{name: "ok", result: types.ProcessResult{Stdout: []byte("v22.18.0\n")}, expectedVersion: "v22.18.0"},
		{name: "ok with CRLF and a blank line", result: types.ProcessResult{Stdout: []byte("  v24.1.0\r\n\r\n")}, expectedVersion: "v24.1.0"},
		{name: "exit 1", result: types.ProcessResult{ExitCode: 1, Stderr: []byte("  bad option\n")}, expectUnread: true, expectedOutput: "bad option"},
		{name: "exit 1 with a long stderr", result: types.ProcessResult{ExitCode: 1, Stderr: []byte(longStderr)}, expectUnread: true, expectedOutput: strings.Repeat("x", 200)},
		{name: "not found", runError: startError, expectStartErr: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			processRunner := &nodeRunnerFakeProcessRunner{result: testCase.result, err: testCase.runError}
			nodeRunner := processadapters.NewNodeRunner("node", processRunner, time.Now)

			version, err := nodeRunner.CheckVersion(context.Background())

			request := processRunner.requests[0]
			if !reflect.DeepEqual(request.Command, []string{"node", "--version"}) || request.Timeout != 10*time.Second {
				t.Errorf("expected [node --version] with a 10s timeout, got %q and %v", request.Command, request.Timeout)
			}
			if testCase.expectStartErr {
				if !errors.Is(err, startError) {
					t.Fatalf("expected the raw start error, got %v", err)
				}
				var unreadableError *builderrors.ErrNodeVersionUnreadable
				if errors.As(err, &unreadableError) {
					t.Error("expected a start failure not to be ErrNodeVersionUnreadable")
				}
				return
			}
			if testCase.expectUnread {
				var unreadableError *builderrors.ErrNodeVersionUnreadable
				if !errors.As(err, &unreadableError) {
					t.Fatalf("expected ErrNodeVersionUnreadable, got %v", err)
				}
				if unreadableError.Output != testCase.expectedOutput || unreadableError.Command != "node" {
					t.Errorf("expected command node and output %q, got %q and %q", testCase.expectedOutput, unreadableError.Command, unreadableError.Output)
				}
				return
			}
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if version != testCase.expectedVersion {
				t.Errorf("expected version %q, got %q", testCase.expectedVersion, version)
			}
		})
	}
}

// T48 (R26, R33, E14): a timeout from the process runner comes back from Run as the raw error, unchanged,
// so the compile service can tell "timed out" (exit 6) from "cannot start" (exit 9).
func TestNodeRunnerRunReturnsTimeoutErrorsUnchanged(t *testing.T) {
	processRunner := &nodeRunnerFakeProcessRunner{err: context.DeadlineExceeded}
	nodeRunner := processadapters.NewNodeRunner("node", processRunner, time.Now)

	_, err := nodeRunner.Run(context.Background(), types.NodeRunRequest{Directory: "out", Arguments: []string{"src/main.ts", "--check"}, Timeout: time.Minute})

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded to come back unchanged, got %v", err)
	}
}

// Slice 012-06: a request may name its own program, for example the python saved in deployment.json.
func TestNodeRunnerStartsTheProgramOfTheRequest(t *testing.T) {
	processRunner := &nodeRunnerFakeProcessRunner{}
	pythonRunner := processadapters.NewNodeRunner("python3", processRunner, time.Now)

	for _, program := range []string{"/work/exports/crewai/.venv/bin/python", ""} {
		if _, err := pythonRunner.Run(context.Background(), types.NodeRunRequest{Program: program, Arguments: []string{"main.py"}}); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	}

	wantCommands := [][]string{{"/work/exports/crewai/.venv/bin/python", "main.py"}, {"python3", "main.py"}}
	for index, wantCommand := range wantCommands {
		if !reflect.DeepEqual(processRunner.requests[index].Command, wantCommand) {
			t.Errorf("command = %v, want %v", processRunner.requests[index].Command, wantCommand)
		}
	}
}

// SI-6: a check runner gives its own environment to a request that names none, and keeps the one a request names.
func TestCheckNodeRunnerFillsInItsEnvironment(t *testing.T) {
	processRunner := &nodeRunnerFakeProcessRunner{}
	nodeRunner := processadapters.NewCheckNodeRunner("node", processRunner, time.Now, []string{"PATH=/bin"})

	for _, environment := range [][]string{nil, {"FORGE_DIR=.forge"}} {
		if _, err := nodeRunner.Run(context.Background(), types.NodeRunRequest{Environment: environment}); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	}

	if got := processRunner.requests[0].Env; !reflect.DeepEqual(got, []string{"PATH=/bin"}) {
		t.Errorf("expected the check environment, got %v", got)
	}
	if got := processRunner.requests[1].Env; !reflect.DeepEqual(got, []string{"FORGE_DIR=.forge"}) {
		t.Errorf("expected the request's own environment, got %v", got)
	}
}
