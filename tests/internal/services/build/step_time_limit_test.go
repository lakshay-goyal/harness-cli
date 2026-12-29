package build_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// X-2: a TypeScript step whose own tests reach the time limit, for example an endless loop, is written again by the
// next build. Before, the body kept its marker and every later build stopped at the same time limit.
func TestAStepThatReachesItsTimeLimitIsWrittenAgainInTheNextBuild(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		{ID: "guard", Status: sharedmodels.CheckStatusErrorInfra, Failures: []sharedmodels.CheckFailure{
			{Assertion: "node --test runs", Message: "node did not finish: " + context.DeadlineExceeded.Error(), NodeID: "guard"}}},
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}

	_, firstError := fixture.run()
	firstCalls := len(builderCallsFor(fixture, "guard"))
	result, secondError := fixture.run()

	if firstError == nil || !strings.Contains(firstError.Error(), "time limit") {
		t.Errorf("expected the first build to stop and name the time limit, got %v", firstError)
	}
	if secondError != nil || len(builderCallsFor(fixture, "guard")) != firstCalls+1 {
		t.Fatalf("expected the next build to write the step again, got %v after %d and %d calls", secondError, firstCalls, len(builderCallsFor(fixture, "guard")))
	}
	if action := buildServiceNodeRecord(t, result, "guard").Action; action == buildmodels.NodeBuildReused {
		t.Errorf("expected the step written again, got action %q", action)
	}
}

// X-2: the same for a Python step, and the message does not say that Python did not start.
func TestAPythonStepThatReachesItsTimeLimitIsWrittenAgainInTheNextBuild(t *testing.T) {
	fixture := pythonUnknownFixture(t, "python")
	runner := &directBuildFakePythonRunner{testNodeErrors: map[string]error{"draft": context.DeadlineExceeded}}
	dependencies := directBuildDependencies(fixture, nil, runner)

	_, firstError := directBuildRun(fixture, dependencies)
	firstCalls := len(builderCallsFor(fixture, "draft"))
	runner.testNodeErrors = nil
	_, secondError := directBuildRun(fixture, dependencies)

	if firstError == nil || strings.Contains(firstError.Error(), "did not start") || !strings.Contains(firstError.Error(), "time limit") {
		t.Errorf("expected the first build to stop and name the time limit, got %v", firstError)
	}
	if secondError != nil || len(builderCallsFor(fixture, "draft")) != firstCalls+1 {
		t.Fatalf("expected the next build to write the step again, got %v after %d and %d calls", secondError, firstCalls, len(builderCallsFor(fixture, "draft")))
	}
}
