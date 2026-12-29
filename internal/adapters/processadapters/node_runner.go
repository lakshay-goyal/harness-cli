package processadapters

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/types"
)

// nodeVersionTimeout bounds `node --version`, which answers at once on a healthy install.
const nodeVersionTimeout = 10 * time.Second

// nodeVersionFlag is the argument that makes node print its version.
const nodeVersionFlag = "--version"

// nodeVersionOutputLimit is the most characters of stderr kept when `node --version` fails.
const nodeVersionOutputLimit = 200

// processNodeRunner is the NodeRunner that uses a ProcessRunner (S18).
type processNodeRunner struct {
	nodeCommand   string
	processRunner types.ProcessRunner
	clock         func() time.Time
	environment   []string // for a request without an environment; nil = Forge's whole environment
}

// NewCheckNodeRunner returns a NodeRunner for runs that test generated code: a request that names no environment gets
// only environment, so code nobody has checked yet does not see the secrets of the user's shell.
func NewCheckNodeRunner(nodeCommand string, processRunner types.ProcessRunner, clock func() time.Time, environment []string) types.NodeRunner {
	return &processNodeRunner{nodeCommand: nodeCommand, processRunner: processRunner, clock: clock, environment: environment}
}

// NewNodeRunner returns a NodeRunner that starts nodeCommand through processRunner and measures time with clock.
func NewNodeRunner(nodeCommand string, processRunner types.ProcessRunner, clock func() time.Time) types.NodeRunner {
	return &processNodeRunner{nodeCommand: nodeCommand, processRunner: processRunner, clock: clock}
}

// Run runs node once and returns its exit code, output and how long it took.
func (runner *processNodeRunner) Run(ctx context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	program := request.Program
	if program == "" {
		program = runner.nodeCommand
	}
	environment := request.Environment
	if environment == nil {
		environment = runner.environment
	}
	command := append([]string{program}, request.Arguments...)
	startedAt := runner.clock()
	processResult, err := runner.processRunner.Run(ctx, types.ProcessRequest{
		Command:          command,
		WorkingDirectory: request.Directory,
		Env:              environment,
		Timeout:          request.Timeout,
	})
	if err != nil {
		return types.NodeRunResult{}, err
	}
	finishedAt := runner.clock()
	return types.NodeRunResult{
		ExitCode: processResult.ExitCode,
		Stdout:   processResult.Stdout,
		Stderr:   processResult.Stderr,
		Duration: finishedAt.Sub(startedAt),
	}, nil
}

// CheckVersion runs `node --version` and returns what it printed, trimmed.
func (runner *processNodeRunner) CheckVersion(ctx context.Context) (string, error) {
	processResult, err := runner.processRunner.Run(ctx, types.ProcessRequest{
		Command: []string{runner.nodeCommand, nodeVersionFlag},
		Env:     runner.environment,
		Timeout: nodeVersionTimeout,
	})
	if err != nil {
		return "", err
	}
	if processResult.ExitCode != 0 {
		stderrText := firstCharactersOfNodeOutput(strings.TrimSpace(string(processResult.Stderr)), nodeVersionOutputLimit)
		return "", builderrors.NewErrNodeVersionUnreadable(runner.nodeCommand, stderrText)
	}
	return strings.TrimSpace(string(processResult.Stdout)), nil
}

// firstCharactersOfNodeOutput returns at most limit characters of text, never cutting a character in half.
func firstCharactersOfNodeOutput(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}
