package pipelinecommands_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	pipelinecommands "harness_cli/internal/cli/pipelinecommands"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/pipelineerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
)

// pipelineCommandGoal is the goal every forge new test passes.
const pipelineCommandGoal = "Post a weekly summary of my blog to X"

// pipelineCommandDesignHint is the hint of a pipeline paused at design (S69 §4.5).
const pipelineCommandDesignHint = `pick a variant with "forge design pick <a|b|c>", then run "forge resume"`

// pipelineCommandProgressText is the §4.7 output for pipelineCommandProgressEvents.
const pipelineCommandProgressText = "[1/6] intake started · total $0.00\n" +
	"[1/6] intake passed · phase $0.42 · total $0.42\n" +
	"[2/6] research started · total $0.42\n" +
	"[2/6] research passed · phase $0.40 · total $0.82\n" +
	"[3/6] design paused · phase $0.31 · total $1.13 · " + pipelineCommandDesignHint + "\n" +
	"Done: workflow verified and simulated · total $2.95 · next: forge deploy --target local-cron\n"

// pipelineCommandFakeService records which method ran and with what, emits scripted events and returns an error.
type pipelineCommandFakeService struct {
	events        []eventadapters.Event
	err           error
	calledMethods []string
	requests      []pipelinemodels.PipelineRequest
	goals         []string
	prompters     []shared.Prompter
}

// emitEvents sends every scripted event to the sink.
func (service *pipelineCommandFakeService) emitEvents(sink eventadapters.EventSink) error {
	for _, event := range service.events {
		if err := sink.Emit(event); err != nil {
			return err
		}
	}
	return nil
}

// RunNew records the call, emits the events and returns the scripted error.
func (service *pipelineCommandFakeService) RunNew(ctx context.Context, goal string, prompter shared.Prompter, sink eventadapters.EventSink) error {
	service.calledMethods = append(service.calledMethods, "RunNew")
	service.goals = append(service.goals, goal)
	service.prompters = append(service.prompters, prompter)
	if err := service.emitEvents(sink); err != nil {
		return err
	}
	return service.err
}

// Resume records the call, emits the events and returns the scripted error.
func (service *pipelineCommandFakeService) Resume(ctx context.Context, prompter shared.Prompter, sink eventadapters.EventSink) error {
	service.calledMethods = append(service.calledMethods, "Resume")
	service.prompters = append(service.prompters, prompter)
	if err := service.emitEvents(sink); err != nil {
		return err
	}
	return service.err
}

// RunResearch records the call, emits the events and returns the scripted error.
func (service *pipelineCommandFakeService) RunResearch(ctx context.Context, prompter shared.Prompter, sink eventadapters.EventSink) error {
	service.calledMethods = append(service.calledMethods, "RunResearch")
	service.prompters = append(service.prompters, prompter)
	if err := service.emitEvents(sink); err != nil {
		return err
	}
	return service.err
}

// RunPipeline records the request, emits the events and returns the scripted error.
func (service *pipelineCommandFakeService) RunPipeline(ctx context.Context, request pipelinemodels.PipelineRequest, prompter shared.Prompter, sink eventadapters.EventSink) (pipelinemodels.PipelineResult, error) {
	service.calledMethods = append(service.calledMethods, "RunPipeline")
	service.requests = append(service.requests, request)
	service.prompters = append(service.prompters, prompter)
	if err := service.emitEvents(sink); err != nil {
		return pipelinemodels.PipelineResult{}, err
	}
	return pipelinemodels.PipelineResult{}, service.err
}

// pipelineCommandEvent builds one S07 event with the given type and data.
func pipelineCommandEvent(t *testing.T, eventType string, data any) eventadapters.Event {
	t.Helper()
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("could not encode event data: %v", err)
	}
	return eventadapters.Event{At: testutil.FixedTime, RunID: "run-20261128T090000-0a1b2c", Type: eventType, Data: encoded, SchemaVersion: eventadapters.CurrentEventSchemaVersion}
}

// pipelineCommandStep builds a pipeline_step event.
func pipelineCommandStep(t *testing.T, step int, phase sharedmodels.ProjectPhase, status pipelinemodels.PipelineStepStatus, phaseCost float64, totalCost float64) eventadapters.Event {
	t.Helper()
	data := pipelinemodels.PipelineStepData{Step: step, StepCount: 6, Phase: string(phase), Status: string(status), PhaseCostUSD: phaseCost, TotalCostUSD: totalCost}
	return pipelineCommandEvent(t, pipelinemodels.PipelineEventTypeStep, data)
}

// pipelineCommandProgressEvents are the §4.3 example events, with one phase_changed the printer must ignore.
func pipelineCommandProgressEvents(t *testing.T) []eventadapters.Event {
	t.Helper()
	paused := pipelinemodels.PipelineStepData{Step: 3, StepCount: 6, Phase: "design", Status: "paused", PhaseCostUSD: 0.31, TotalCostUSD: 1.13,
		Hint: pipelineCommandDesignHint, ExitCode: sharederrors.ExitCodeGateNotPassed, ErrorCode: "pipeline_paused"}
	finished := pipelinemodels.PipelineStepData{Step: 6, StepCount: 6, Phase: "simulate", Status: string(pipelinemodels.PipelineStatusFinished), PhaseCostUSD: 0.2, TotalCostUSD: 2.95,
		Hint: "forge deploy --target local-cron"}
	return []eventadapters.Event{
		pipelineCommandStep(t, 1, sharedmodels.PhaseIntake, pipelinemodels.PipelineStepStatusStarted, 0, 0),
		pipelineCommandEvent(t, eventadapters.EventTypePhaseChanged, eventadapters.PhaseChangedData{Phase: "intake", Status: "passed"}),
		pipelineCommandStep(t, 1, sharedmodels.PhaseIntake, pipelinemodels.PipelineStepStatusPassed, 0.42, 0.42),
		pipelineCommandStep(t, 2, sharedmodels.PhaseResearch, pipelinemodels.PipelineStepStatusStarted, 0, 0.42),
		pipelineCommandStep(t, 2, sharedmodels.PhaseResearch, pipelinemodels.PipelineStepStatusPassed, 0.40, 0.82),
		pipelineCommandEvent(t, pipelinemodels.PipelineEventTypeStep, paused),
		pipelineCommandEvent(t, pipelinemodels.PipelineEventTypeFinished, finished),
	}
}

// pipelineCommandWriteAnswerFile writes an empty answer file whose path has a space, and returns the path.
func pipelineCommandWriteAnswerFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "my answers.json")
	if err := os.WriteFile(path, []byte(`{"schema_version":1,"answers":{}}`), 0o600); err != nil {
		t.Fatalf("could not write the answer file: %v", err)
	}
	return path
}

// T19 (S69 R23, R26, E28, §4.7): forge new calls RunPipeline with the intake options and prints one line per event.
func TestNewCommandPrintsProgressLines(t *testing.T) {
	t.Run("progress lines with an answer file", func(t *testing.T) {
		service := &pipelineCommandFakeService{events: pipelineCommandProgressEvents(t)}
		answerFile := pipelineCommandWriteAnswerFile(t)

		result := clitest.RunCommand(t, pipelinecommands.NewNewCommand(service), "", pipelineCommandGoal, "--answers", answerFile, "--use-defaults")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		if result.Stdout != pipelineCommandProgressText {
			t.Errorf("expected\n%s\ngot\n%s", pipelineCommandProgressText, result.Stdout)
		}
		if len(service.calledMethods) != 1 || service.calledMethods[0] != "RunPipeline" {
			t.Fatalf("expected one RunPipeline call, got %v", service.calledMethods)
		}
		expectedRequest := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeNew, Goal: pipelineCommandGoal, AnswersPath: answerFile, UseDefaults: true}
		if service.requests[0] != expectedRequest {
			t.Errorf("expected request %+v, got %+v", expectedRequest, service.requests[0])
		}
		if _, isAnswerFile := service.prompters[0].(*prompteradapters.AnswerFilePrompter); !isAnswerFile {
			t.Errorf("expected an AnswerFilePrompter, got %T", service.prompters[0])
		}
	})

	t.Run("control characters from stored data are replaced (E28)", func(t *testing.T) {
		paused := pipelinemodels.PipelineStepData{Step: 1, StepCount: 6, Phase: "intake", Status: "paused", Hint: "goal \x1b[2J was not signed", ExitCode: 5, ErrorCode: "pipeline_paused"}
		stopped := pipelinemodels.PipelineStepData{Step: 4, StepCount: 6, Phase: "build", Status: "stopped", Message: "phase build is blocked: \x1b]0;title\x07", ExitCode: 7, ErrorCode: "pipeline_phase_blocked"}
		service := &pipelineCommandFakeService{events: []eventadapters.Event{
			pipelineCommandEvent(t, pipelinemodels.PipelineEventTypeStep, paused),
			pipelineCommandEvent(t, pipelinemodels.PipelineEventTypeStep, stopped),
		}}

		result := clitest.RunCommand(t, pipelinecommands.NewNewCommand(service), "", pipelineCommandGoal)

		if !strings.Contains(result.Stdout, "?[2J") {
			t.Errorf("expected the escape shown as ?[2J, got %q", result.Stdout)
		}
		if strings.ContainsAny(result.Stdout, "\x1b\x07") {
			t.Errorf("expected no control character in the output, got %q", result.Stdout)
		}
		if _, isTerminal := service.prompters[0].(*sharedcommands.TerminalPrompter); !isTerminal {
			t.Errorf("expected the terminal prompter without --answers, got %T", service.prompters[0])
		}
	})

	t.Run("stopped and stopped_after lines", func(t *testing.T) {
		stopped := pipelinemodels.PipelineStepData{Step: 4, StepCount: 6, Phase: "build", Status: "stopped", PhaseCostUSD: 0.10, TotalCostUSD: 1.23, ExitCode: 6, ErrorCode: "build_node_failed"}
		stoppedAfter := pipelinemodels.PipelineStepData{Step: 2, StepCount: 6, Phase: "research", Status: string(pipelinemodels.PipelineStatusStoppedAfter), TotalCostUSD: 0.82}
		service := &pipelineCommandFakeService{events: []eventadapters.Event{
			pipelineCommandEvent(t, pipelinemodels.PipelineEventTypeStep, stopped),
			pipelineCommandEvent(t, pipelinemodels.PipelineEventTypeFinished, stoppedAfter),
		}}

		result := clitest.RunCommand(t, pipelinecommands.NewNewCommand(service), "", pipelineCommandGoal)

		expectedText := "[4/6] build stopped · phase $0.10 · total $1.23 · build_node_failed\n" +
			"Stopped after research · total $0.82\n"
		if result.Stdout != expectedText {
			t.Errorf("expected\n%s\ngot\n%s", expectedText, result.Stdout)
		}
	})
}

// T20 (S69 R23, R13): the step error's exit code passes through and Execute prints the error once.
func TestNewCommandExitsWithTheStepErrorCode(t *testing.T) {
	paused := pipelinemodels.PipelineStepData{Step: 3, StepCount: 6, Phase: "design", Status: "paused", PhaseCostUSD: 0.31, TotalCostUSD: 1.13,
		Hint: pipelineCommandDesignHint, ExitCode: 5, ErrorCode: "pipeline_paused"}
	service := &pipelineCommandFakeService{
		events: []eventadapters.Event{pipelineCommandEvent(t, pipelinemodels.PipelineEventTypeStep, paused)},
		err:    pipelineerrors.NewErrPipelinePaused("design", "variant_picked", pipelineCommandDesignHint),
	}

	result := clitest.RunCommand(t, pipelinecommands.NewNewCommand(service), "", pipelineCommandGoal)

	if result.ExitCode != sharederrors.ExitCodeGateNotPassed {
		t.Errorf("expected exit %d, got %d", sharederrors.ExitCodeGateNotPassed, result.ExitCode)
	}
	if strings.Count(result.Stderr, "Error:") != 1 {
		t.Errorf("expected one Error: line on stderr, got %q", result.Stderr)
	}
	if !strings.Contains(result.Stdout, "[3/6] design paused") {
		t.Errorf("expected the paused line on stdout, got %q", result.Stdout)
	}
}

// T21 (S69 R25, E29): an answer file that cannot be loaded fails before any service call.
func TestNewCommandWithMissingAnswersFileCallsNoService(t *testing.T) {
	service := &pipelineCommandFakeService{}
	missingPath := filepath.Join(t.TempDir(), "missing.yaml")

	result := clitest.RunCommand(t, pipelinecommands.NewNewCommand(service), "", pipelineCommandGoal, "--answers", missingPath)

	if result.ExitCode != sharederrors.ExitCodeNotFound {
		t.Errorf("expected exit %d (answer file not found), got %d with stderr %q", sharederrors.ExitCodeNotFound, result.ExitCode, result.Stderr)
	}
	if len(service.calledMethods) != 0 {
		t.Errorf("expected no service call, got %v", service.calledMethods)
	}
}

// T44 (S69 §4.7; edge case EC43): a missing or extra goal, an unknown flag, a blank --answers and a folder as
// --answers never reach the service.
func TestNewCommandRefusesBadArgumentsAndAnswerPaths(t *testing.T) {
	testCases := []struct {
		name      string
		arguments []string
	}{
		{name: "no goal", arguments: []string{}},
		{name: "two goals", arguments: []string{"one", "two"}},
		{name: "unknown flag", arguments: []string{pipelineCommandGoal, "--nope"}},
		{name: "blank answers path", arguments: []string{pipelineCommandGoal, "--answers", ""}},
		{name: "folder as answers path", arguments: []string{pipelineCommandGoal, "--answers", t.TempDir()}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &pipelineCommandFakeService{}

			result := clitest.RunCommand(t, pipelinecommands.NewNewCommand(service), "", testCase.arguments...)

			if result.ExitCode == sharederrors.ExitCodeSuccess || len(service.calledMethods) != 0 {
				t.Errorf("expected a failure without a service call, got exit %d and calls %v", result.ExitCode, service.calledMethods)
			}
		})
	}
}

// T46 (S69 §4.7; edge case EC48): the printing sink ignores other event types and data it cannot read.
func TestPipelineProgressPrinterIgnoresOtherEventsAndBadData(t *testing.T) {
	testCases := []struct {
		name  string
		event eventadapters.Event
	}{
		{name: "phase_changed", event: eventadapters.Event{Type: eventadapters.EventTypePhaseChanged, Data: json.RawMessage(`{"phase":"build","status":"passed"}`)}},
		{name: "tool_call", event: eventadapters.Event{Type: eventadapters.EventTypeToolCall, Data: json.RawMessage(`{"tool_use_id":"1"}`)}},
		{name: "pipeline_step with an array", event: eventadapters.Event{Type: pipelinemodels.PipelineEventTypeStep, Data: json.RawMessage(`[1,2]`)}},
		{name: "pipeline_step with null", event: eventadapters.Event{Type: pipelinemodels.PipelineEventTypeStep, Data: json.RawMessage(`null`)}},
		{name: "pipeline_finished with no data", event: eventadapters.Event{Type: pipelinemodels.PipelineEventTypeFinished}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var output strings.Builder
			printer := pipelinecommands.NewPipelineProgressPrinter(&output)

			err := printer.Emit(testCase.event)

			if err != nil {
				t.Errorf("expected no error, got %v", err)
			}
			if output.String() != "" {
				t.Errorf("expected nothing printed, got %q", output.String())
			}
		})
	}
}
