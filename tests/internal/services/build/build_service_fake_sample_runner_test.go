package build_test

import (
	"context"
	"strings"

	"harness_cli/internal/types"
)

// buildServiceFakeSampleRunner records whole-workflow sample runs and returns a fixed result.
type buildServiceFakeSampleRunner struct {
	callLog  *buildServiceCallLog
	requests []types.NodeRunRequest
	exitCode int
	stderr   string
	err      error
}

func (runner *buildServiceFakeSampleRunner) Run(ctx context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	runner.requests = append(runner.requests, request)
	stage := "sample-run"
	if strings.Contains(strings.Join(request.Arguments, " "), "preflight") {
		stage = "sample-preflight"
	} else if strings.Contains(strings.Join(request.Arguments, " "), "after-build") {
		stage = "sample-after-build"
	}
	if runner.callLog != nil {
		runner.callLog.add("SampleRun " + stage)
	}
	return types.NodeRunResult{ExitCode: runner.exitCode, Stderr: []byte(runner.stderr)}, runner.err
}

func (runner *buildServiceFakeSampleRunner) CheckVersion(ctx context.Context) (string, error) {
	return "v22.18.0", nil
}
