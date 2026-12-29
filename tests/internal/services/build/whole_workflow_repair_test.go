package build_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/types"
)

// workflowFailure is one scripted failure of a whole-workflow run.
type workflowFailure struct {
	stage  string // the run that fails: "preflight" or "after-<step>", as in case-<stage>.json
	times  int    // how many of those runs fail
	stdout string
	stderr string
	err    error // the runner's own error, instead of a program that ended
}

// workflowFailingRunner is a node or Python runner whose step tests pass and whose whole-workflow run fails as scripted.
type workflowFailingRunner struct {
	failure   workflowFailure
	testedIDs []string // the steps tested with main.py --test-node
}

// Run fails the scripted whole-workflow run and passes everything else.
func (runner *workflowFailingRunner) Run(ctx context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	if nodeID := testNodeIDOfArguments(request.Arguments); nodeID != "" {
		runner.testedIDs = append(runner.testedIDs, nodeID)
	}
	isScripted := strings.Contains(strings.Join(request.Arguments, " "), "case-"+runner.failure.stage+".json")
	if !isScripted || runner.failure.times == 0 {
		return types.NodeRunResult{}, nil
	}
	runner.failure.times--
	return types.NodeRunResult{ExitCode: 1, Stdout: []byte(runner.failure.stdout), Stderr: []byte(runner.failure.stderr)}, runner.failure.err
}

// CheckVersion returns a fixed version.
func (runner *workflowFailingRunner) CheckVersion(ctx context.Context) (string, error) {
	return "v22.18.0", nil
}

// draftStoppedWorkflow is a run that stops in the draft step; the outputs line shows what the step before it gave.
func draftStoppedWorkflow(times int) workflowFailure {
	return workflowFailure{
		stage: "after-draft", times: times,
		stdout: `{"schema_version":1,"status":"failed","failed_node":"draft","error_code":"node_failed","outputs":{"next_post":{"topic":"a real topic"}}}`,
		stderr: "Error: topic must be a list\n",
	}
}

// workflowRepairFixture is a build of the x_posting workflow for one framework whose draft step reads next_post.
func workflowRepairFixture(t *testing.T, framework string, failure workflowFailure) (*buildServiceFixture, *workflowFailingRunner) {
	t.Helper()

	spec := buildServiceXPostingSpec()
	spec.Nodes[1].In = map[string]string{"post": "next_post.out"}
	fixture := newBuildServiceFixture(t, spec)
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingThisComputer}
	fixture.settings.RandomSource = bytes.NewReader(bytes.Repeat(buildServiceTestRandomBytes, 10))
	return fixture, &workflowFailingRunner{failure: failure}
}

// runWorkflowRepairBuild runs one build where the runner stands for both node and Python.
func runWorkflowRepairBuild(fixture *buildServiceFixture, runner *workflowFailingRunner) (buildmodels.BuildResult, error) {
	dependencies := directBuildDependencies(fixture, nil, runner)
	dependencies.NodeRunner = runner
	return directBuildRun(fixture, dependencies)
}

// builderCallsFor returns the prompts the builder got for one step.
func builderCallsFor(fixture *buildServiceFixture, nodeID string) []string {
	prompts := []string{}
	for index, request := range fixture.coreAdapter.requests {
		if fixture.coreAdapter.requestNodeIDs[index] == nodeID {
			prompts = append(prompts, request.Prompt)
		}
	}
	return prompts
}

// workflowRepairBodyPaths names the draft body of each framework.
var workflowRepairBodyPaths = map[string]string{
	"typescript": "src/nodes/draft/body.ts",
	"agent-sdk":  "exports/agent-sdk/src/nodes/draft/body.ts",
	"python":     "exports/python/nodes/draft_body.py",
	"langgraph":  "exports/langgraph/nodes/draft_body.py",
}

// PQ-2: when the whole workflow stops in the step just built, the builder gets one repair with the error text and the
// step's sample input, and the build passes.
func TestWorkflowFailureInTheNewStepGetsOneRepair(t *testing.T) {
	for framework := range workflowRepairBodyPaths {
		t.Run(framework, func(t *testing.T) {
			fixture, runner := workflowRepairFixture(t, framework, draftStoppedWorkflow(1))

			result, err := runWorkflowRepairBuild(fixture, runner)

			if err != nil {
				t.Fatalf("expected one repair and a passed build, got %v", err)
			}
			prompts := builderCallsFor(fixture, "draft")
			if len(prompts) != 2 || len(builderCallsFor(fixture, "guard")) != 1 {
				t.Fatalf("expected draft written and repaired once, got %v", fixture.coreAdapter.requestNodeIDs)
			}
			failuresText, _ := buildPromptBlock(prompts[1], "earlier_failures")
			for _, expected := range []string{"topic must be a list", `{"post":{"topic":"a real topic"}}`, "sample data"} {
				if !strings.Contains(failuresText, expected) {
					t.Errorf("expected %q in the repair prompt, got %q", expected, failuresText)
				}
			}
			if !result.GateApproved || len(fixture.phaseService.blockReasons) != 0 {
				t.Errorf("expected the gate and no block, got %+v %v", result, fixture.phaseService.blockReasons)
			}
		})
	}
}

// PQ-2: when the repairs do not help, the phase is blocked with a reason that names the invented sample data, and the
// next build asks the builder for the step again.
func TestWorkflowFailureThatStaysBlocksAfterTwoRepairs(t *testing.T) {
	for framework, bodyPath := range workflowRepairBodyPaths {
		t.Run(framework, func(t *testing.T) {
			fixture, runner := workflowRepairFixture(t, framework, draftStoppedWorkflow(3))

			result, err := runWorkflowRepairBuild(fixture, runner)

			var stepFailed *builderrors.ErrBuildWorkflowStepFailed
			if !errors.As(err, &stepFailed) || stepFailed.NodeID != "draft" || stepFailed.Repairs != 2 {
				t.Fatalf("expected ErrBuildWorkflowStepFailed for draft after two repairs, got %v", err)
			}
			if len(builderCallsFor(fixture, "draft")) != 3 || result.FailedNodeID != "draft" {
				t.Errorf("expected one answer and two repairs, got %v", fixture.coreAdapter.requestNodeIDs)
			}
			reasons := fixture.phaseService.blockReasons
			if len(reasons) != 1 || !strings.Contains(reasons[0], "topic must be a list") || !strings.Contains(reasons[0], "invented this sample data") {
				t.Errorf("expected one block that names the error and the sample data, got %q", reasons)
			}
			body, readError := fixture.memoryStore.ReadFile(bodyPath)
			if readError != nil || strings.Contains(string(body), "forge:builder") || len(body) == 0 {
				t.Errorf("expected the code kept without its marker, got %q %v", body, readError)
			}

			// The next build writes the step again; this time the workflow passes.
			if _, err := runWorkflowRepairBuild(fixture, runner); err != nil {
				t.Fatalf("expected the next build to pass, got %v", err)
			}
			if len(builderCallsFor(fixture, "draft")) != 4 {
				t.Errorf("expected the next build to ask the builder for draft again, got %v", fixture.coreAdapter.requestNodeIDs)
			}
		})
	}
}

// PQ-2: a repaired step runs its own tests again before the workflow runs again.
func TestRepairedStepRunsItsOwnTestsAgain(t *testing.T) {
	guardStops := workflowFailure{stage: "after-guard", times: 1, stdout: `{"failed_node":"guard"}`, stderr: "Error: no text\n"}

	typeScriptFixture, typeScriptRunner := workflowRepairFixture(t, "typescript", guardStops)
	if _, err := runWorkflowRepairBuild(typeScriptFixture, typeScriptRunner); err != nil {
		t.Fatalf("expected the TypeScript build to pass, got %v", err)
	}
	if typeScriptFixture.callLog.count("RunNodeTests guard") != 2 {
		t.Errorf("expected guard tested again after its repair, got %v", typeScriptFixture.callLog.calls)
	}

	pythonFixture, pythonRunner := workflowRepairFixture(t, "python", guardStops)
	if _, err := runWorkflowRepairBuild(pythonFixture, pythonRunner); err != nil {
		t.Fatalf("expected the Python build to pass, got %v", err)
	}
	if strings.Count(strings.Join(pythonRunner.testedIDs, ","), "guard") != 2 {
		t.Errorf("expected guard tested again after its repair, got %v", pythonRunner.testedIDs)
	}
}

// PQ-2: a run that stops in another step, or because a package is missing, is not the new body's fault: no repair.
func TestWorkflowFailureOutsideTheNewStepStopsAsBefore(t *testing.T) {
	testCases := map[string]workflowFailure{
		"another step": {stage: "after-guard", times: 1, stdout: `{"failed_node":"draft"}`, stderr: "Error: no text\n"},
		"no step":      {stage: "after-guard", times: 1, stderr: "the program broke\n"},
		"missing package": {stage: "after-guard", times: 1,
			stderr: "Error [ERR_MODULE_NOT_FOUND]: Cannot find package 'zod' imported from /p/src/nodes/guard/body.ts\n"},
		"missing Python package": {stage: "after-guard", times: 1, stdout: `{"failed_node":"guard"}`, stderr: "No module named 'pandas'\n"},
	}
	for name, failure := range testCases {
		t.Run(name, func(t *testing.T) {
			fixture, runner := workflowRepairFixture(t, "typescript", failure)

			_, err := runWorkflowRepairBuild(fixture, runner)

			var workflowFailed *builderrors.ErrBuildPreflightFailed
			if !errors.As(err, &workflowFailed) || workflowFailed.Stage != "after-guard" {
				t.Fatalf("expected the sample run error as before, got %v", err)
			}
			if len(builderCallsFor(fixture, "guard")) != 1 || len(builderCallsFor(fixture, "draft")) != 1 {
				t.Errorf("expected no repair, got %v", fixture.coreAdapter.requestNodeIDs)
			}
		})
	}
}

// stepBodyDoesNotLoad is the error text of a program that stops because the draft body has a syntax error.
var stepBodyDoesNotLoad = map[string]string{
	"typescript": "file:///p/src/nodes/draft/body.ts:4\nSyntaxError [ERR_INVALID_TYPESCRIPT_SYNTAX]: Expected ',', got '{'\n",
	"agent-sdk":  "file:///p/src/nodes/draft/body.ts:4\nSyntaxError [ERR_INVALID_TYPESCRIPT_SYNTAX]: Expected ',', got '{'\n",
	"python":     "nodes/draft_body.py cannot be loaded: '(' was never closed (draft_body.py, line 2)\n",
	"langgraph":  "nodes/draft_body.py cannot be loaded: '(' was never closed (draft_body.py, line 2)\n",
}

// failNextLoadCheck makes the next compile say that the product does not load, as the real one does: Python names the
// body, and node gives only the error line, so the run with sample data has to name it.
func failNextLoadCheck(fixture *buildServiceFixture, runner *workflowFailingRunner, framework string) {
	nextCall := fixture.compileService.calls + 1
	if build.FrameworkFamily(framework) == build.FamilyPython {
		fixture.compileService.errorsByCall[nextCall] = builderrors.NewErrPythonCheckFailed(framework, 1, stepBodyDoesNotLoad[framework])
		return
	}
	fixture.compileService.errorsByCall[nextCall] = builderrors.NewErrCompileCheckFailed(1, "SyntaxError [ERR_INVALID_TYPESCRIPT_SYNTAX]: Expected ',', got '{'")
	runner.failure = workflowFailure{stage: "preflight", times: 1, stderr: stepBodyDoesNotLoad[framework]}
}

// PQ-2: a body that does not load and that two repairs did not fix never blocks the next build: that build deletes the
// body and asks the builder for the step again.
func TestBodyThatDoesNotLoadIsWrittenAgainByTheNextBuild(t *testing.T) {
	for framework, errorText := range stepBodyDoesNotLoad {
		t.Run(framework, func(t *testing.T) {
			fixture, runner := workflowRepairFixture(t, framework, workflowFailure{stage: "after-draft", times: 3, stderr: errorText})
			_, err := runWorkflowRepairBuild(fixture, runner)
			var stepFailed *builderrors.ErrBuildWorkflowStepFailed
			if !errors.As(err, &stepFailed) || stepFailed.Repairs != 2 {
				t.Fatalf("expected the step to fail after two repairs, got %v", err)
			}

			failNextLoadCheck(fixture, runner, framework)
			result, err := runWorkflowRepairBuild(fixture, runner)

			if err != nil || !result.GateApproved {
				t.Fatalf("expected the next build to pass, got %+v %v", result, err)
			}
			if len(builderCallsFor(fixture, "draft")) != 4 || len(builderCallsFor(fixture, "guard")) != 1 {
				t.Errorf("expected draft asked once more, got %v", fixture.coreAdapter.requestNodeIDs)
			}
		})
	}
}

// PQ-2: only a body the builder wrote is deleted. Code a person wrote stays, and the build says what is wrong with it.
func TestBodyAPersonWroteIsNeverDeleted(t *testing.T) {
	for _, framework := range []string{"typescript", "python"} {
		t.Run(framework, func(t *testing.T) {
			fixture, runner := workflowRepairFixture(t, framework, workflowFailure{})
			bodyPath := workflowRepairBodyPaths[framework]
			if err := fixture.memoryStore.WriteFile(bodyPath, []byte("my own code (\n")); err != nil {
				t.Fatalf("could not write the body: %v", err)
			}
			failNextLoadCheck(fixture, runner, framework)

			_, err := runWorkflowRepairBuild(fixture, runner)

			if err == nil || !strings.Contains(err.Error(), "does not load") || len(fixture.coreAdapter.requests) != 0 {
				t.Errorf("expected the load error and no builder call, got %v %v", err, fixture.coreAdapter.requestNodeIDs)
			}
			if body, readError := fixture.memoryStore.ReadFile(bodyPath); readError != nil || string(body) != "my own code (\n" {
				t.Errorf("expected the body kept, got %q %v", body, readError)
			}
		})
	}
}

// PQ-2: a body that loads but asks for a missing package while it runs gets no repair, and the next build writes the
// step again, so it does not stop at the same place for ever.
func TestStepThatNeedsAMissingPackageIsWrittenAgainByTheNextBuild(t *testing.T) {
	for framework := range workflowRepairBodyPaths {
		t.Run(framework, func(t *testing.T) {
			fixture, runner := workflowRepairFixture(t, framework, workflowFailure{stage: "after-draft", times: 1,
				stdout: `{"failed_node":"draft"}`, stderr: "step draft failed: No module named 'pandas'\n"})
			if _, err := runWorkflowRepairBuild(fixture, runner); err == nil || !strings.Contains(err.Error(), "pandas") {
				t.Fatalf("expected the build to stop and name the package, got %v", err)
			}
			if len(builderCallsFor(fixture, "draft")) != 1 {
				t.Errorf("expected no repair, got %v", fixture.coreAdapter.requestNodeIDs)
			}

			if _, err := runWorkflowRepairBuild(fixture, runner); err != nil {
				t.Fatalf("expected the next build to pass, got %v", err)
			}
			if len(builderCallsFor(fixture, "draft")) != 2 {
				t.Errorf("expected the next build to ask for draft again, got %v", fixture.coreAdapter.requestNodeIDs)
			}
		})
	}
}

// PQ-2: a step that makes the workflow run without end is repaired like a step that fails.
func TestStepThatHangsTheWorkflowGetsARepair(t *testing.T) {
	for framework := range workflowRepairBodyPaths {
		t.Run(framework, func(t *testing.T) {
			fixture, runner := workflowRepairFixture(t, framework, workflowFailure{stage: "after-draft", times: 1, err: context.DeadlineExceeded})

			if _, err := runWorkflowRepairBuild(fixture, runner); err != nil {
				t.Fatalf("expected one repair and a passed build, got %v", err)
			}

			prompts := builderCallsFor(fixture, "draft")
			if len(prompts) != 2 {
				t.Fatalf("expected draft repaired once, got %v", fixture.coreAdapter.requestNodeIDs)
			}
			failuresText, _ := buildPromptBlock(prompts[1], "earlier_failures")
			if !strings.Contains(failuresText, "the workflow did not finish within 5 minutes after step draft was added") {
				t.Errorf("expected the time limit in the repair prompt, got %q", failuresText)
			}
		})
	}
}

// PQ-2: a program that cannot start is not the new step's fault.
func TestProgramThatCannotStartGetsNoRepair(t *testing.T) {
	fixture, runner := workflowRepairFixture(t, "typescript", workflowFailure{stage: "after-draft", times: 1, err: errors.New("no such program")})

	_, err := runWorkflowRepairBuild(fixture, runner)

	if err == nil || !strings.Contains(err.Error(), "the product did not start: no such program") || len(builderCallsFor(fixture, "draft")) != 1 {
		t.Errorf("expected the start error and no repair, got %v %v", err, fixture.coreAdapter.requestNodeIDs)
	}
}

// PQ-2: the error of the failed step comes first, also when the body printed many lines before it.
func TestWorkflowErrorIsFoundBehindOtherOutput(t *testing.T) {
	failure := draftStoppedWorkflow(1)
	failure.stderr = strings.Repeat("Warning: reading a row\n", 30) + "step draft failed: ValueError: topic must be a list\n"
	fixture, runner := workflowRepairFixture(t, "python", failure)

	result, err := runWorkflowRepairBuild(fixture, runner)

	if err != nil || len(builderCallsFor(fixture, "draft")) != 2 {
		t.Fatalf("expected one repair and a passed build, got %v %v", err, fixture.coreAdapter.requestNodeIDs)
	}
	stepLine := "step draft failed: ValueError: topic must be a list"
	failuresText, _ := buildPromptBlock(builderCallsFor(fixture, "draft")[1], "earlier_failures")
	if !strings.Contains(failuresText, stepLine) {
		t.Errorf("expected the error in the repair prompt, got %q", failuresText)
	}
	if result.Failure == nil || result.Failure.Evidence != stepLine {
		t.Errorf("expected the error as evidence, got %+v", result.Failure)
	}
}

// PQ-1: a stop because the tests could not run says why, not only which node version ran them.
func TestStopForAnEnvironmentProblemNamesTheProblem(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.layersByNode["guard"] = verifymodels.LayerResult{
		Status: sharedmodels.CheckStatusErrorInfra, Notes: []string{"node v22.18.0"},
		Nodes: []verifymodels.NodeResult{{ID: "guard", Status: sharedmodels.CheckStatusErrorInfra,
			Failures: []sharedmodels.CheckFailure{{Assertion: "test file", Message: "Cannot find package 'axios'", NodeID: "guard"}}}},
	}

	_, err := fixture.run()

	var infrastructure *builderrors.ErrBuildInfrastructure
	if !errors.As(err, &infrastructure) || !strings.Contains(infrastructure.Reason, "Cannot find package 'axios'") {
		t.Errorf("expected the missing package in the reason, got %v", err)
	}
}
