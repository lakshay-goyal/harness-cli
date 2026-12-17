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
	stdout   string
	err      error
	onRun    func(request types.NodeRunRequest)
}

func (runner *buildServiceFakeSampleRunner) Run(ctx context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	runner.requests = append(runner.requests, request)
	if runner.onRun != nil {
		runner.onRun(request)
	}
	joined := strings.Join(request.Arguments, " ")
	stage := "sample-run"
	if strings.Contains(joined, "preflight") {
		stage = "sample-preflight"
	} else if strings.Contains(joined, "after-build") {
		stage = "sample-after-build"
	} else if marker := strings.Index(joined, "case-after-"); marker >= 0 {
		rest := joined[marker+len("case-"):]
		if end := strings.Index(rest, ".json"); end >= 0 {
			stage = "sample-" + rest[:end]
		}
	}
	if runner.callLog != nil {
		runner.callLog.add("SampleRun " + stage)
	}
	return types.NodeRunResult{ExitCode: runner.exitCode, Stderr: []byte(runner.stderr), Stdout: []byte(runner.stdout)}, runner.err
}

func (runner *buildServiceFakeSampleRunner) CheckVersion(ctx context.Context) (string, error) {
	return "v22.18.0", nil
}
