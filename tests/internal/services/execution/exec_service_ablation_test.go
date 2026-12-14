package execution_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	execution "harness_cli/internal/services/execution"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/executionerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/pipeline"
)

// These tests cover the S75 ablation steps of exec_service.go (there is no exec_service_ablation.go; D39).

// ablationExecProjectDirectory is the FORGE_PROJECT_DIR of the ablated exec tests: a bench task workspace with a space.
const ablationExecProjectDirectory = "/work/bench runs/run-1/job-search-agent/workspace"

// ablationExecWorkspaceReason is the reason of an ablated exec outside a bench workspace (S75 R36).
const ablationExecWorkspaceReason = "is only allowed inside a ForgeBench task workspace"

// ablationExecL1OnlyDescription is the §4.1 description of l1-only.
const ablationExecL1OnlyDescription = "verify runs layers L0 and L1 only; the verify gate decides on L0 and L1, recorded as ablated"

// ablationExecWorld is one ablated exec run: the default pipeline, one fake pipeline per ablation and the opener.
type ablationExecWorld struct {
	defaultPipeline *execFakePipelineService
	ablatedPipeline map[string]*execFakePipelineService
	opener          *execFakeInputOpener
	eventLog        *execRecordingEventSink
	logOutput       *bytes.Buffer
	dependencies    execution.ExecDependencies
}

// newAblationExecWorld builds dependencies with both ablated pipelines wired, inside a bench workspace.
func newAblationExecWorld() *ablationExecWorld {
	world := &ablationExecWorld{
		defaultPipeline: execTestFinishedPipeline(),
		ablatedPipeline: map[string]*execFakePipelineService{
			benchmodels.AblationNoResearch: execTestFinishedPipeline(),
			benchmodels.AblationL1Only:     execTestFinishedPipeline(),
		},
		opener:    &execFakeInputOpener{benchMarkerExists: true},
		eventLog:  &execRecordingEventSink{},
		logOutput: &bytes.Buffer{},
	}
	world.dependencies = execTestDependencies(world.defaultPipeline)
	world.dependencies.InputOpener = world.opener
	world.dependencies.EventLog = world.eventLog
	world.dependencies.Logger = slog.New(slog.NewTextHandler(world.logOutput, nil))
	world.dependencies.ProjectDirectory = ablationExecProjectDirectory
	world.dependencies.AblatedPipelineServices = map[string]pipeline.PipelineService{
		benchmodels.AblationNoResearch: world.ablatedPipeline[benchmodels.AblationNoResearch],
		benchmodels.AblationL1Only:     world.ablatedPipeline[benchmodels.AblationL1Only],
	}
	return world
}

// ablationExecRequest is the exec test request with an ablation.
func ablationExecRequest(ablation string) requests.ExecRequest {
	request := execTestRequest()
	request.Ablation = ablation
	return request
}

// pipelineCalls counts every pipeline call, default and ablated.
func (world *ablationExecWorld) pipelineCalls() int {
	calls := world.defaultPipeline.calls
	for _, ablated := range world.ablatedPipeline {
		calls += ablated.calls
	}
	return calls
}

// markerChecks lists the folders the opener was asked about.
func (world *ablationExecWorld) markerChecks() []string {
	checks := []string{}
	for _, call := range world.opener.calls {
		if strings.HasPrefix(call, "marker ") {
			checks = append(checks, strings.TrimPrefix(call, "marker "))
		}
	}
	return checks
}

// ablationRequireOneFailedResult checks stdout is exactly one failed result line with the exit code.
func ablationRequireOneFailedResult(t *testing.T, standardOutput string, expectedExitCode int) {
	t.Helper()
	rawLines, _ := execTestLines(t, standardOutput)
	if len(rawLines) != 1 {
		t.Fatalf("expected exactly one result line, got %q", standardOutput)
	}
	resultLine, rawResultLine := execTestResultLine(t, standardOutput)
	if resultLine.Status != eventadapters.ExecStatusFailed || resultLine.ExitCode != expectedExitCode {
		t.Errorf("expected a failed result with exit %d, got %s", expectedExitCode, rawResultLine)
	}
}

// T36 (S75 R08, R09, E22; finder E25): a non-blank ablation runs the pipeline of AblatedPipelineServices instead of
// the default one, with the same pipeline request; a nil map, a missing key or a nil pipeline under the key writes
// one failed result, calls no pipeline and returns ErrAblationNotAvailable (exit 1); a blank ablation uses the
// default pipeline.
func TestExecPicksTheAblatedPipeline(t *testing.T) {
	t.Run("l1-only runs the l1-only pipeline once", func(t *testing.T) {
		world := newAblationExecWorld()
		plainWorld := newAblationExecWorld()
		_, _, plainError := execTestRun(t, plainWorld.dependencies, ablationExecRequest(""))

		_, result, err := execTestRun(t, world.dependencies, ablationExecRequest("l1-only"))

		if err != nil || plainError != nil {
			t.Fatalf("expected no error, got %v and %v", err, plainError)
		}
		if world.ablatedPipeline[benchmodels.AblationL1Only].calls != 1 || world.defaultPipeline.calls != 0 || world.ablatedPipeline[benchmodels.AblationNoResearch].calls != 0 {
			t.Errorf("expected only the l1-only pipeline called, got default %d, l1-only %d, no-research %d",
				world.defaultPipeline.calls, world.ablatedPipeline[benchmodels.AblationL1Only].calls, world.ablatedPipeline[benchmodels.AblationNoResearch].calls)
		}
		if !reflect.DeepEqual(world.ablatedPipeline[benchmodels.AblationL1Only].requests, plainWorld.defaultPipeline.requests) {
			t.Errorf("expected the same pipeline request as without an ablation, got %+v want %+v", world.ablatedPipeline[benchmodels.AblationL1Only].requests, plainWorld.defaultPipeline.requests)
		}
		if result.Status != string(pipelinemodels.PipelineStatusFinished) {
			t.Errorf("expected a finished result, got %q", result.Status)
		}
	})

	t.Run("blank ablation runs the default pipeline", func(t *testing.T) {
		world := newAblationExecWorld()

		_, _, err := execTestRun(t, world.dependencies, ablationExecRequest(""))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if world.defaultPipeline.calls != 1 || world.pipelineCalls() != 1 {
			t.Errorf("expected only the default pipeline called, got %d calls in total", world.pipelineCalls())
		}
	})

	missingCases := []struct {
		name   string
		change func(world *ablationExecWorld)
	}{
		{name: "nil map (E22)", change: func(world *ablationExecWorld) { world.dependencies.AblatedPipelineServices = nil }},
		{name: "map without the key (E22)", change: func(world *ablationExecWorld) {
			world.dependencies.AblatedPipelineServices = map[string]pipeline.PipelineService{benchmodels.AblationNoResearch: world.ablatedPipeline[benchmodels.AblationNoResearch]}
		}},
		{name: "nil pipeline under the key (finder E25)", change: func(world *ablationExecWorld) {
			world.dependencies.AblatedPipelineServices = map[string]pipeline.PipelineService{benchmodels.AblationL1Only: nil}
		}},
	}
	for _, testCase := range missingCases {
		t.Run(testCase.name, func(t *testing.T) {
			world := newAblationExecWorld()
			testCase.change(world)

			standardOutput, result, err := execTestRun(t, world.dependencies, ablationExecRequest("l1-only"))

			var notAvailableError *bencherrors.ErrAblationNotAvailable
			if !errors.As(err, &notAvailableError) || notAvailableError.Ablation != "l1-only" {
				t.Fatalf("expected ErrAblationNotAvailable naming l1-only, got %v", err)
			}
			requireExitCode(t, err, sharederrors.ExitCodeInternalError)
			if world.pipelineCalls() != 0 {
				t.Errorf("expected no pipeline called, got %d", world.pipelineCalls())
			}
			ablationRequireOneFailedResult(t, standardOutput, sharederrors.ExitCodeInternalError)
			if result.Status != eventadapters.ExecStatusFailed {
				t.Errorf("expected a failed result, got %q", result.Status)
			}
		})
	}
}

// T36a (S75 R36, D16, E27, Q13): a non-blank ablation outside a ForgeBench task workspace writes one failed result,
// calls no pipeline and returns ErrInvalidInput field "ablation" (exit 2); with the marker the run goes on; a failed
// check is ErrReadingExecInput for "ablation" (exit 1); a blank ablation never asks; the check gets
// ExecDependencies.ProjectDirectory unchanged (spaces kept) and runs before the pipeline is picked.
func TestExecWithAblationOutsideABenchWorkspaceIsRefused(t *testing.T) {
	t.Run("no marker (E27)", func(t *testing.T) {
		world := newAblationExecWorld()
		world.opener.benchMarkerExists = false

		standardOutput, _, err := execTestRun(t, world.dependencies, ablationExecRequest("no-research"))

		var invalidInputError *sharederrors.ErrInvalidInput
		if !errors.As(err, &invalidInputError) || invalidInputError.Field != "ablation" || invalidInputError.Reason != ablationExecWorkspaceReason {
			t.Fatalf("expected ablation: %s, got %v", ablationExecWorkspaceReason, err)
		}
		requireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
		if world.pipelineCalls() != 0 {
			t.Errorf("expected no pipeline called, got %d", world.pipelineCalls())
		}
		ablationRequireOneFailedResult(t, standardOutput, sharederrors.ExitCodeInvalidInput)
		if len(world.eventLog.events) != 0 {
			t.Errorf("expected no event logged, got %d", len(world.eventLog.events))
		}
	})

	t.Run("no marker beats a missing ablated pipeline", func(t *testing.T) {
		world := newAblationExecWorld()
		world.opener.benchMarkerExists = false
		world.dependencies.AblatedPipelineServices = nil

		_, _, err := execTestRun(t, world.dependencies, ablationExecRequest("l1-only"))

		requireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
	})

	t.Run("marker present", func(t *testing.T) {
		world := newAblationExecWorld()

		_, _, err := execTestRun(t, world.dependencies, ablationExecRequest("no-research"))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if world.ablatedPipeline[benchmodels.AblationNoResearch].calls != 1 {
			t.Errorf("expected the no-research pipeline called once, got %d", world.ablatedPipeline[benchmodels.AblationNoResearch].calls)
		}
		if !reflect.DeepEqual(world.markerChecks(), []string{ablationExecProjectDirectory}) {
			t.Errorf("expected one check of %q, got %v", ablationExecProjectDirectory, world.markerChecks())
		}
	})

	t.Run("the check fails", func(t *testing.T) {
		world := newAblationExecWorld()
		world.opener.benchMarkerError = errors.New("permission denied")

		standardOutput, _, err := execTestRun(t, world.dependencies, ablationExecRequest("l1-only"))

		var readingError *executionerrors.ErrReadingExecInput
		if !errors.As(err, &readingError) || readingError.Flag != "ablation" {
			t.Fatalf("expected ErrReadingExecInput for ablation, got %v", err)
		}
		requireExitCode(t, err, sharederrors.ExitCodeInternalError)
		if world.pipelineCalls() != 0 {
			t.Errorf("expected no pipeline called, got %d", world.pipelineCalls())
		}
		ablationRequireOneFailedResult(t, standardOutput, sharederrors.ExitCodeInternalError)
	})

	t.Run("blank ablation never asks", func(t *testing.T) {
		world := newAblationExecWorld()
		world.opener.benchMarkerExists = false

		_, _, err := execTestRun(t, world.dependencies, ablationExecRequest(""))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(world.markerChecks()) != 0 || world.defaultPipeline.calls != 1 {
			t.Errorf("expected no marker check and the default pipeline, got checks %v", world.markerChecks())
		}
	})
}

// ablationDecodeAppliedData decodes the data of an ablation_applied event.
func ablationDecodeAppliedData(t *testing.T, event eventadapters.Event) eventadapters.AblationAppliedData {
	t.Helper()
	var data eventadapters.AblationAppliedData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		t.Fatalf("could not decode ablation_applied data %s: %v", event.Data, err)
	}
	return data
}

// T37 (S75 R10, E23; finder E23, E24): with an ablation the first stdout envelope and the first event-log event are
// one ablation_applied event with the exec run id and {ablation, description}; a failing event log is only a warning
// and the pipeline still runs; when the inputs fail first no ablation_applied event is written; a blank ablation
// emits none.
func TestExecWithAblationEmitsAblationAppliedFirst(t *testing.T) {
	t.Run("first on stdout and in the event log", func(t *testing.T) {
		world := newAblationExecWorld()
		world.ablatedPipeline[benchmodels.AblationL1Only].events = []eventadapters.Event{execTestStepEvent(t, 1, sharedmodels.PhaseIntake, pipelinemodels.PipelineStepStatusStarted)}

		standardOutput, _, err := execTestRun(t, world.dependencies, ablationExecRequest("l1-only"))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		_, execLines := execTestLines(t, standardOutput)
		if len(execLines) != 3 || execLines[0].Kind != eventadapters.ExecLineKindEvent || execLines[0].Event == nil {
			t.Fatalf("expected the ablation event, the step event and the result, got %q", standardOutput)
		}
		firstEvent := *execLines[0].Event
		if firstEvent.Type != "ablation_applied" || firstEvent.RunID != execTestRunID {
			t.Errorf("expected ablation_applied with the exec run id first, got %+v", firstEvent)
		}
		data := ablationDecodeAppliedData(t, firstEvent)
		if data.Ablation != "l1-only" || data.Description != ablationExecL1OnlyDescription {
			t.Errorf("expected the l1-only data, got %+v", data)
		}
		if len(world.eventLog.events) == 0 || world.eventLog.events[0].Type != "ablation_applied" {
			t.Fatalf("expected ablation_applied first in the event log, got %+v", world.eventLog.events)
		}
		count := 0
		for _, execLine := range execLines {
			if execLine.Event != nil && execLine.Event.Type == "ablation_applied" {
				count++
			}
		}
		if count != 1 {
			t.Errorf("expected exactly one ablation_applied event, got %d", count)
		}
	})

	t.Run("a failing event log is only a warning (E23)", func(t *testing.T) {
		world := newAblationExecWorld()
		world.dependencies.EventLog = execTestFailingEventSink{}

		standardOutput, _, err := execTestRun(t, world.dependencies, ablationExecRequest("no-research"))

		if err != nil {
			t.Fatalf("expected the run to go on, got %v", err)
		}
		if world.ablatedPipeline[benchmodels.AblationNoResearch].calls != 1 {
			t.Errorf("expected the pipeline still called, got %d", world.ablatedPipeline[benchmodels.AblationNoResearch].calls)
		}
		_, execLines := execTestLines(t, standardOutput)
		if execLines[0].Event == nil || execLines[0].Event.Type != "ablation_applied" {
			t.Errorf("expected the event still on stdout, got %q", standardOutput)
		}
		ablationRequireLogLine(t, world.logOutput, "level=WARN")
	})

	t.Run("no event when the inputs fail first (finder E23)", func(t *testing.T) {
		world := newAblationExecWorld()
		world.opener.schemaError = executionerrors.NewErrExecInputNotFound("output-schema", "s.json")
		request := ablationExecRequest("l1-only")
		request.OutputSchemaPath = "s.json"

		standardOutput, _, err := execTestRun(t, world.dependencies, request)

		requireExitCode(t, err, sharederrors.ExitCodeNotFound)
		ablationRequireOneFailedResult(t, standardOutput, sharederrors.ExitCodeNotFound)
		if len(world.eventLog.events) != 0 || world.pipelineCalls() != 0 {
			t.Errorf("expected no event and no pipeline, got %d events and %d calls", len(world.eventLog.events), world.pipelineCalls())
		}
	})

	t.Run("blank ablation emits none", func(t *testing.T) {
		world := newAblationExecWorld()

		standardOutput, _, err := execTestRun(t, world.dependencies, ablationExecRequest(""))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if strings.Contains(standardOutput, "ablation_applied") || len(world.eventLog.events) != 0 {
			t.Errorf("expected no ablation_applied event, got %q", standardOutput)
		}
	})

	t.Run("stdout failure is decided by S72 R13 (finder E24)", func(t *testing.T) {
		world := newAblationExecWorld()
		writer := &execTestFailingWriter{allowedBytes: 0}

		_, err := execution.NewExecService(world.dependencies).Exec(context.Background(), ablationExecRequest("l1-only"), writer)

		var outputError *executionerrors.ErrExecOutputFailed
		if !errors.As(err, &outputError) {
			t.Fatalf("expected ErrExecOutputFailed, got %v", err)
		}
		if world.ablatedPipeline[benchmodels.AblationL1Only].calls != 1 {
			t.Errorf("expected the pipeline still called, got %d", world.ablatedPipeline[benchmodels.AblationL1Only].calls)
		}
	})
}
