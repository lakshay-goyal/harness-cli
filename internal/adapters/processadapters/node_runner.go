package processadapters

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"harness_cli/internal/apperrors/builderrors"
)

// nodeVersionTimeout bounds `node --version`, which answers at once on a healthy install.
const nodeVersionTimeout = 10 * time.Second

// nodeVersionFlag is the argument that makes node print its version.
const nodeVersionFlag = "--version"

// nodeVersionOutputLimit is the most characters of stderr kept when `node --version` fails.
const nodeVersionOutputLimit = 200

// NodeRunRequest is one run of node.
type NodeRunRequest struct {
	Directory   string        // the folder node runs in
	Arguments   []string      // arguments after the node program, for example ["src/main.ts", "--check"]
	Environment []string      // nil = Forge's environment
	Timeout     time.Duration // 0 = only the context limits it
}

// NodeRunResult is what node did. A non-zero exit code is a result, not an error.
type NodeRunResult struct {
	ExitCode int
	Stdout   []byte
	Stderr   []byte
	Duration time.Duration
}

// NodeRunner runs generated TypeScript with node. It holds no business rules (S34 D15).
type NodeRunner interface {
	// Run runs [node, arguments…] and returns what node did; errors from the process runner come back unchanged.
	Run(ctx context.Context, request NodeRunRequest) (NodeRunResult, error)
	// CheckVersion runs `node --version` and returns its stdout trimmed. A non-zero exit is
	// *apperrors.ErrNodeVersionUnreadable; a program that cannot start comes back as the raw error.
	CheckVersion(ctx context.Context) (string, error)
}

// processNodeRunner is the NodeRunner that uses a ProcessRunner (S18).
type processNodeRunner struct {
	nodeCommand   string
	processRunner ProcessRunner
	clock         func() time.Time
}

// NewNodeRunner returns a NodeRunner that starts nodeCommand through processRunner and measures time with clock.
func NewNodeRunner(nodeCommand string, processRunner ProcessRunner, clock func() time.Time) NodeRunner {
	return &processNodeRunner{nodeCommand: nodeCommand, processRunner: processRunner, clock: clock}
}

// Run runs node once and returns its exit code, output and how long it took.
func (runner *processNodeRunner) Run(ctx context.Context, request NodeRunRequest) (NodeRunResult, error) {
	command := append([]string{runner.nodeCommand}, request.Arguments...)
	startedAt := runner.clock()
	processResult, err := runner.processRunner.Run(ctx, ProcessRequest{
		Command:          command,
		WorkingDirectory: request.Directory,
		Env:              request.Environment,
		Timeout:          request.Timeout,
	})
	if err != nil {
		return NodeRunResult{}, err
	}
	finishedAt := runner.clock()
	return NodeRunResult{
		ExitCode: processResult.ExitCode,
		Stdout:   processResult.Stdout,
		Stderr:   processResult.Stderr,
		Duration: finishedAt.Sub(startedAt),
	}, nil
}

// CheckVersion runs `node --version` and returns what it printed, trimmed.
func (runner *processNodeRunner) CheckVersion(ctx context.Context) (string, error) {
	processResult, err := runner.processRunner.Run(ctx, ProcessRequest{
		Command: []string{runner.nodeCommand, nodeVersionFlag},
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
