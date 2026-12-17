package execution_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"unicode/utf8"

	execution "harness_cli/internal/services/execution"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/executionerrors"
	"harness_cli/internal/apperrors/pipelineerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
)

// The ids and goal every exec test uses. execTestRunID is what NewLiveRunID makes from FixedTime and execTestRandomSource.
const (
	execTestRunID         = "run-20261128T090000-a1b2c3"
	execTestPipelineRunID = "run-20261128T090000-0a1b2c"
	execTestGoal          = "Post a weekly summary of my blog to X"
	execTestSecret        = "sk-live-0123456789"
)

// errExecTestNotUsedError is returned by fake methods Exec must never call.
var errExecTestNotUsedError = errors.New("not used by forge exec")

// errExecTestWriteError is what the failing stdout writer returns.
var errExecTestWriteError = errors.New("broken pipe")

// execTestRandomSource returns the three random bytes that make execTestRunID.
func execTestRandomSource() io.Reader {
	return bytes.NewReader([]byte{0xa1, 0xb2, 0xc3})
}

// execFakePipelineService records each RunPipeline call, emits scripted events to the sink, asks scripted questions
// through the prompter, and returns the scripted result and error. A failing Ask ends the run with that error.
type execFakePipelineService struct {
	events    []types.Event
	questions []sharedmodels.Question
	result    pipelinemodels.PipelineResult
	err       error
	calls     int
	requests  []pipelinemodels.PipelineRequest
	prompters []types.Prompter
	contexts  []context.Context
	answers   []sharedmodels.Answer
	askErrors []error
}

// RunNew is never used by forge exec.
func (service *execFakePipelineService) RunNew(ctx context.Context, goal string, prompter types.Prompter, sink types.EventSink) error {
	return errExecTestNotUsedError
}

// Resume is never used by forge exec.
func (service *execFakePipelineService) Resume(ctx context.Context, prompter types.Prompter, sink types.EventSink) error {
	return errExecTestNotUsedError
}

// RunResearch is never used by forge exec.
func (service *execFakePipelineService) RunResearch(ctx context.Context, prompter types.Prompter, sink types.EventSink) error {
	return errExecTestNotUsedError
}

// RunPipeline records the call, emits the events, asks the questions and returns the scripted outcome.
func (service *execFakePipelineService) RunPipeline(ctx context.Context, request pipelinemodels.PipelineRequest, prompter types.Prompter, sink types.EventSink) (pipelinemodels.PipelineResult, error) {
	service.calls++
	service.requests = append(service.requests, request)
	service.prompters = append(service.prompters, prompter)
	service.contexts = append(service.contexts, ctx)
	for _, event := range service.events {
		_ = sink.Emit(event) // S69 logs a sink failure and carries on
	}
	for _, question := range service.questions {
		answer, err := prompter.Ask(question)
		if err != nil {
			service.askErrors = append(service.askErrors, err)
			return service.result, err
		}
		service.answers = append(service.answers, answer)
	}
	return service.result, service.err
}

// execFakePhaseService returns a scripted project state or error from CurrentState.
type execFakePhaseService struct {
	state *sharedmodels.ProjectState
	err   error
	calls int
}

// CurrentState returns the scripted state or error.
func (phase *execFakePhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	phase.calls++
	return phase.state, phase.err
}

// StartPhase is never used by forge exec.
func (phase *execFakePhaseService) StartPhase(projectPhase sharedmodels.ProjectPhase) error {
	return errExecTestNotUsedError
}

// RecordGate is never used by forge exec.
func (phase *execFakePhaseService) RecordGate(gate sharedmodels.GateRecord) error {
	return errExecTestNotUsedError
}

// CompletePhase is never used by forge exec.
func (phase *execFakePhaseService) CompletePhase(projectPhase sharedmodels.ProjectPhase) error {
	return errExecTestNotUsedError
}

// BlockPhase is never used by forge exec.
func (phase *execFakePhaseService) BlockPhase(projectPhase sharedmodels.ProjectPhase, reason string) error {
	return errExecTestNotUsedError
}

// AddBuildCost is never used by forge exec.
func (phase *execFakePhaseService) AddBuildCost(costUSD float64, isEstimate bool) error {
	return errExecTestNotUsedError
}

// AddUnknownCostTokens is the same for tokens without a known price.
func (phase *execFakePhaseService) AddUnknownCostTokens(tokens int) error {
	return errExecTestNotUsedError
}

// AddCodexUsage is the same for one Codex call.
func (phase *execFakePhaseService) AddCodexUsage(tokens int) error {
	return errExecTestNotUsedError
}

// ContinuePhase changes nothing, like the real one.
func (*execFakePhaseService) ContinuePhase(sharedmodels.ProjectPhase) error { return nil }

// CancelPhase is the same as BlockPhase: both stop the phase with a reason.
func (phase *execFakePhaseService) CancelPhase(phaseToCancel sharedmodels.ProjectPhase, reason string) error {
	return phase.BlockPhase(phaseToCancel, reason)
}

// AppendAudit is never used by forge exec.
func (phase *execFakePhaseService) AppendAudit(entry sharedmodels.AuditEntry) error {
	return errExecTestNotUsedError
}

// ListAudit is never used by forge exec.
func (phase *execFakePhaseService) ListAudit() ([]sharedmodels.AuditEntry, error) {
	return nil, errExecTestNotUsedError
}

// execFakeInputOpener returns scripted answer sources, personas and schemas, and records what was opened.
type execFakeInputOpener struct {
	answerSource types.Prompter
	answerError  error
	persona      *sharedmodels.Persona
	personaError error
	schema       designmodels.JSONSchemaSubset
	schemaError  error
	calls        []string
	// S75 R36: what BenchWorkspaceMarkerExists answers.
	benchMarkerExists bool
	benchMarkerError  error
}

// OpenAnswerFile returns the scripted answer source or error.
func (opener *execFakeInputOpener) OpenAnswerFile(path string) (types.Prompter, error) {
	opener.calls = append(opener.calls, "answers "+path)
	if opener.answerError != nil {
		return nil, opener.answerError
	}
	return opener.answerSource, nil
}

// OpenPersona returns the scripted persona or error.
func (opener *execFakeInputOpener) OpenPersona(path string) (*sharedmodels.Persona, error) {
	opener.calls = append(opener.calls, "persona "+path)
	return opener.persona, opener.personaError
}

// ReadOutputSchema returns the scripted schema or error.
func (opener *execFakeInputOpener) ReadOutputSchema(path string) (designmodels.JSONSchemaSubset, error) {
	opener.calls = append(opener.calls, "schema "+path)
	return opener.schema, opener.schemaError
}

// BenchWorkspaceMarkerExists records the folder and returns the scripted answer (S75 R36).
func (opener *execFakeInputOpener) BenchWorkspaceMarkerExists(projectDirectory string) (bool, error) {
	opener.calls = append(opener.calls, "marker "+projectDirectory)
	return opener.benchMarkerExists, opener.benchMarkerError
}

// execScriptedPrompter answers by question id from a map, or returns the scripted error; it records every question asked.
type execScriptedPrompter struct {
	answers map[string]sharedmodels.Answer
	errors  map[string]error
	asked   []string
}

// Ask records the question and returns its scripted answer or error.
func (prompter *execScriptedPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.asked = append(prompter.asked, question.ID)
	if err, found := prompter.errors[question.ID]; found {
		return sharedmodels.Answer{}, err
	}
	if answer, found := prompter.answers[question.ID]; found {
		return answer, nil
	}
	return sharedmodels.Answer{}, errors.New("no scripted answer for " + question.ID)
}

// execRecordingEventSink keeps every event it receives.
type execRecordingEventSink struct {
	events []types.Event
}

// Emit keeps the event.
func (sink *execRecordingEventSink) Emit(event types.Event) error {
	sink.events = append(sink.events, event)
	return nil
}

// execTestFailingWriter accepts allowedBytes bytes in total, then fails.
type execTestFailingWriter struct {
	allowedBytes int
	written      bytes.Buffer
}

// Write keeps what still fits and then returns errExecTestWriteError.
func (writer *execTestFailingWriter) Write(data []byte) (int, error) {
	remaining := writer.allowedBytes - writer.written.Len()
	if len(data) <= remaining {
		writer.written.Write(data)
		return len(data), nil
	}
	if remaining > 0 {
		writer.written.Write(data[:remaining])
		return remaining, errExecTestWriteError
	}
	return 0, errExecTestWriteError
}

// execTestRedactor replaces one word in every text it sees.
type execTestRedactor struct {
	word        string
	replacement string
}

// RedactText replaces every copy of the word.
func (redactor execTestRedactor) RedactText(text string) string {
	return strings.ReplaceAll(text, redactor.word, redactor.replacement)
}

// execTestDependencies returns working dependencies around the fake pipeline: no project state, no inputs.
func execTestDependencies(pipeline *execFakePipelineService) types.ExecDependencies {
	return types.ExecDependencies{
		PipelineService: pipeline,
		PhaseService:    &execFakePhaseService{state: execTestState(nil)},
		EventLog:        &execRecordingEventSink{},
		InputOpener:     &execFakeInputOpener{},
		Redactor:        shared.NewPassThroughEventRedactor(),
		RandomSource:    execTestRandomSource(),
		Logger:          testutil.DiscardLogger(),
		CurrentTime:     testutil.FixedClock(),
	}
}

// execTestRequest is a valid request with only the goal and --json.
func execTestRequest() requests.ExecRequest {
	return requests.ExecRequest{Goal: execTestGoal, JSON: true}
}

// execTestFinishedPipeline is a fake pipeline that finishes with no error.
func execTestFinishedPipeline() *execFakePipelineService {
	return &execFakePipelineService{result: pipelinemodels.PipelineResult{
		RunID: execTestPipelineRunID, Mode: pipelinemodels.PipelineModeNew, Status: pipelinemodels.PipelineStatusFinished,
		LastPhase: sharedmodels.PhaseSimulate, TotalCostUSD: 2.95,
	}}
}

// execTestState builds a project state with the given phase statuses; phases not listed are pending.
func execTestState(statuses map[sharedmodels.ProjectPhase]sharedmodels.PhaseStatus) *sharedmodels.ProjectState {
	phases := map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{}
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		status := sharedmodels.PhaseStatusPending
		if listedStatus, found := statuses[phaseGate.Phase]; found {
			status = listedStatus
		}
		phases[phaseGate.Phase] = sharedmodels.PhaseRecord{Status: status}
	}
	return &sharedmodels.ProjectState{SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: "workflow", Goal: execTestGoal, Phase: sharedmodels.PhaseIntake, Phases: phases}
}

// execTestEvent builds one S07 event with the pipeline run id.
func execTestEvent(t *testing.T, eventType string, data any) types.Event {
	t.Helper()
	encodedData, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("could not encode event data: %v", err)
	}
	return types.Event{At: testutil.FixedTime, RunID: execTestPipelineRunID, Type: eventType, Data: encodedData, SchemaVersion: eventadapters.CurrentEventSchemaVersion}
}

// execTestStepEvent builds a pipeline_step event.
func execTestStepEvent(t *testing.T, step int, phase sharedmodels.ProjectPhase, status pipelinemodels.PipelineStepStatus) types.Event {
	t.Helper()
	data := pipelinemodels.PipelineStepData{Step: step, StepCount: 6, Phase: string(phase), Status: string(status)}
	return execTestEvent(t, pipelinemodels.PipelineEventTypeStep, data)
}

// execTestRun runs Exec with a background context and returns stdout, the result and the error.
func execTestRun(t *testing.T, dependencies types.ExecDependencies, request requests.ExecRequest) (string, types.ExecResult, error) {
	t.Helper()
	var standardOutput bytes.Buffer
	result, err := execution.NewExecService(dependencies).Exec(context.Background(), request, &standardOutput)
	return standardOutput.String(), result, err
}

// execTestLines splits stdout into lines and decodes each as an ExecLine; every line must end with a newline.
func execTestLines(t *testing.T, standardOutput string) ([]string, []types.ExecLine) {
	t.Helper()
	if !strings.HasSuffix(standardOutput, "\n") {
		t.Fatalf("expected stdout to end with a newline, got %q", standardOutput)
	}
	rawLines := strings.Split(strings.TrimSuffix(standardOutput, "\n"), "\n")
	execLines := []types.ExecLine{}
	for _, rawLine := range rawLines {
		var execLine types.ExecLine
		if err := json.Unmarshal([]byte(rawLine), &execLine); err != nil {
			t.Fatalf("expected a JSON line, got %q: %v", rawLine, err)
		}
		execLines = append(execLines, execLine)
	}
	return rawLines, execLines
}

// execTestResultLine checks that the last stdout line is the only result, with the highest seq, and returns it.
func execTestResultLine(t *testing.T, standardOutput string) (types.ExecResult, string) {
	t.Helper()
	rawLines, execLines := execTestLines(t, standardOutput)
	for index, execLine := range execLines {
		isLast := index == len(execLines)-1
		if (execLine.Kind == eventadapters.ExecLineKindResult) != isLast {
			t.Fatalf("expected exactly one result line, last; line %d is %s", index+1, rawLines[index])
		}
		if execLine.Sequence != index+1 {
			t.Errorf("line %d: expected seq %d, got %d", index+1, index+1, execLine.Sequence)
		}
	}
	lastLine := execLines[len(execLines)-1]
	if lastLine.Result == nil {
		t.Fatalf("expected a result in the last line, got %s", rawLines[len(rawLines)-1])
	}
	return *lastLine.Result, rawLines[len(rawLines)-1]
}

// execTestRequireNoNullLists fails when a list field of the raw result line is null instead of [].
func execTestRequireNoNullLists(t *testing.T, rawResultLine string) {
	t.Helper()
	for _, listField := range []string{"phases", "overrides", "revealed_requirement_ids", "persona_approved_gates"} {
		if !strings.Contains(rawResultLine, `"`+listField+`":[`) {
			t.Errorf("expected %s as a list (never null), got %s", listField, rawResultLine)
		}
	}
}

// T13 (R02, R05, E06-E09, E24; finder E-14, E-21, E-22): when the run id, the schema or the answer source fails,
// Exec returns the error unchanged, never calls the pipeline, and writes one failed result line with seq 1.
func TestExecWithBadInputsWritesFailedResultWithoutRunningPipeline(t *testing.T) {
	answerFileMissing := sharederrors.NewErrAnswerFileNotFound("a.json")
	answerFileInvalid := sharederrors.NewErrAnswerFileInvalid("a.json", "is not a JSON object", nil)
	answerFileUnreadable := sharederrors.NewErrReadingAnswerFile("a.json", errors.New("permission denied"))
	personaMissing := executionerrors.NewErrExecInputNotFound("persona", "missing.yaml")
	personaInvalid := executionerrors.NewErrExecPersonaInvalid("p.yaml", errors.New("name is blank"))
	schemaInvalid := executionerrors.NewErrExecOutputSchemaInvalid("s.json", "unknown field additionalProperties", nil)
	schemaMissing := executionerrors.NewErrExecInputNotFound("output-schema", "s.json")
	schemaUnreadable := executionerrors.NewErrReadingExecInput("output-schema", "s.json", errors.New("is a directory"))
	testCases := []struct {
		name              string
		request           requests.ExecRequest
		opener            *execFakeInputOpener
		emptyRandomSource bool
		expectedError     error // nil: only the type and exit code are checked
		expectedExitCode  int
		expectedErrorCode string
	}{
		{name: "answer file missing", request: requests.ExecRequest{Goal: execTestGoal, JSON: true, AnswersPath: "a.json"},
			opener: &execFakeInputOpener{answerError: answerFileMissing}, expectedError: answerFileMissing,
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "answer_file_not_found"},
		{name: "answer file not JSON", request: requests.ExecRequest{Goal: execTestGoal, JSON: true, AnswersPath: "a.json"},
			opener: &execFakeInputOpener{answerError: answerFileInvalid}, expectedError: answerFileInvalid,
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorCode: "answer_file_invalid"},
		{name: "answer file unreadable", request: requests.ExecRequest{Goal: execTestGoal, JSON: true, AnswersPath: "a.json"},
			opener: &execFakeInputOpener{answerError: answerFileUnreadable}, expectedError: answerFileUnreadable,
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "answer_file_read_failed"},
		{name: "persona missing", request: requests.ExecRequest{Goal: execTestGoal, JSON: true, PersonaPath: "missing.yaml"},
			opener: &execFakeInputOpener{personaError: personaMissing}, expectedError: personaMissing,
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "exec_input_not_found"},
		{name: "persona invalid", request: requests.ExecRequest{Goal: execTestGoal, JSON: true, PersonaPath: "p.yaml"},
			opener: &execFakeInputOpener{personaError: personaInvalid}, expectedError: personaInvalid,
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorCode: "exec_persona_invalid"},
		{name: "schema invalid", request: requests.ExecRequest{Goal: execTestGoal, JSON: true, OutputSchemaPath: "s.json"},
			opener: &execFakeInputOpener{schemaError: schemaInvalid}, expectedError: schemaInvalid,
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorCode: "exec_output_schema_invalid"},
		{name: "schema missing", request: requests.ExecRequest{Goal: execTestGoal, JSON: true, OutputSchemaPath: "s.json"},
			opener: &execFakeInputOpener{schemaError: schemaMissing}, expectedError: schemaMissing,
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "exec_input_not_found"},
		{name: "schema unreadable", request: requests.ExecRequest{Goal: execTestGoal, JSON: true, OutputSchemaPath: "s.json"},
			opener: &execFakeInputOpener{schemaError: schemaUnreadable}, expectedError: schemaUnreadable,
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "exec_input_read_failed"},
		{name: "random source empty", request: execTestRequest(), opener: &execFakeInputOpener{}, emptyRandomSource: true,
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "exec_prepare_failed"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			pipeline := execTestFinishedPipeline()
			var logOutput bytes.Buffer
			dependencies := execTestDependencies(pipeline)
			dependencies.InputOpener = testCase.opener
			dependencies.Logger = slog.New(slog.NewTextHandler(&logOutput, nil))
			if testCase.emptyRandomSource {
				dependencies.RandomSource = bytes.NewReader(nil)
			}

			standardOutput, result, err := execTestRun(t, dependencies, testCase.request)

			if testCase.expectedError != nil && !errors.Is(err, testCase.expectedError) {
				t.Errorf("expected the error unchanged (%v), got %v", testCase.expectedError, err)
			}
			if sharederrors.ExitCodeFor(err) != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d (%v)", testCase.expectedExitCode, sharederrors.ExitCodeFor(err), err)
			}
			if pipeline.calls != 0 {
				t.Errorf("expected the pipeline never called, got %d calls", pipeline.calls)
			}
			rawLines, _ := execTestLines(t, standardOutput)
			if len(rawLines) != 1 {
				t.Fatalf("expected exactly one result line, got %q", standardOutput)
			}
			resultLine, rawResultLine := execTestResultLine(t, standardOutput)
			if resultLine.Status != eventadapters.ExecStatusFailed || resultLine.ExitCode != testCase.expectedExitCode || resultLine.ErrorCode != testCase.expectedErrorCode {
				t.Errorf("expected a failed result with exit %d and %q, got %s", testCase.expectedExitCode, testCase.expectedErrorCode, rawResultLine)
			}
			if result.Status != eventadapters.ExecStatusFailed {
				t.Errorf("expected the returned result to be failed, got %q", result.Status)
			}
			execTestRequireNoNullLists(t, rawResultLine)
			unescapedLog := strings.ReplaceAll(logOutput.String(), `\"`, `"`) // the text handler escapes quotes inside values
			if err == nil || !strings.Contains(unescapedLog, "level=ERROR") || !strings.Contains(unescapedLog, err.Error()) {
				t.Errorf("expected the error logged at error level, got %q", logOutput.String())
			}
		})
	}
}

// T13 (R02, E24): when NewLiveRunID fails the error is ErrPreparingExecRun and the result has a blank exec_run_id.
func TestExecWhenTheRunIDFailsReturnsPreparingExecRun(t *testing.T) {
	dependencies := execTestDependencies(execTestFinishedPipeline())
	dependencies.RandomSource = bytes.NewReader([]byte{0xa1})

	standardOutput, _, err := execTestRun(t, dependencies, execTestRequest())

	var preparingError *executionerrors.ErrPreparingExecRun
	if !errors.As(err, &preparingError) {
		t.Fatalf("expected ErrPreparingExecRun, got %T: %v", err, err)
	}
	resultLine, rawResultLine := execTestResultLine(t, standardOutput)
	if resultLine.ExecRunID != "" || !strings.Contains(rawResultLine, `"exec_run_id":""`) {
		t.Errorf("expected a blank exec_run_id, got %s", rawResultLine)
	}
}

// T14 (R03, Q02): Exec calls RunPipeline once with mode new, the goal, AnswersPath only for --answers,
// UseDefaults false and StopAfter, and passes a prompter and the context through.
func TestExecCallsRunPipelineWithNewModeAndRequestFields(t *testing.T) {
	testCases := []struct {
		name                string
		request             requests.ExecRequest
		expectedAnswersPath string
		expectedStopAfter   sharedmodels.ProjectPhase
	}{
		{name: "answers and stop after research", request: requests.ExecRequest{Goal: execTestGoal, JSON: true, AnswersPath: "my answers.json", StopAfter: "research"},
			expectedAnswersPath: "my answers.json", expectedStopAfter: sharedmodels.PhaseResearch},
		{name: "persona", request: requests.ExecRequest{Goal: execTestGoal, JSON: true, PersonaPath: "p.yaml", StopAfter: "simulate"},
			expectedAnswersPath: "", expectedStopAfter: sharedmodels.PhaseSimulate},
		{name: "defaults only", request: execTestRequest(), expectedAnswersPath: "", expectedStopAfter: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			pipeline := execTestFinishedPipeline()
			dependencies := execTestDependencies(pipeline)
			dependencies.InputOpener = &execFakeInputOpener{answerSource: &execScriptedPrompter{}, persona: execTestPersona(nil)}

			_, _, err := execTestRun(t, dependencies, testCase.request)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if pipeline.calls != 1 {
				t.Fatalf("expected one RunPipeline call, got %d", pipeline.calls)
			}
			expectedRequest := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeNew, Goal: execTestGoal, AnswersPath: testCase.expectedAnswersPath, UseDefaults: false, StopAfter: testCase.expectedStopAfter, SkipSecretsWait: true}
			if pipeline.requests[0] != expectedRequest {
				t.Errorf("expected request %#v, got %#v", expectedRequest, pipeline.requests[0])
			}
			if pipeline.prompters[0] == nil || pipeline.contexts[0] == nil {
				t.Errorf("expected a prompter and a context to be passed")
			}
		})
	}
}

// T15 (R05, R06, E11, E14; finder time note): the pipeline's error comes back unchanged and the result line holds its
// status, exit code and error code; a missing status is failed; the times are UTC RFC 3339 from the clock.
func TestExecReturnsPipelineErrorUnchangedAndReportsItsExitCode(t *testing.T) {
	pausedError := pipelineerrors.NewErrPipelinePaused("intake", "intent_signed", `run "forge intent sign", then run "forge resume"`)
	blockedError := pipelineerrors.NewErrPipelinePhaseBlocked("research", "blocked", "must gap G3 rejected")
	refusedError := sharederrors.NewErrRequestRefused("weapons", []string{"P1"}, []string{"harm"}, []string{"a safe task"})
	plainError := errors.New("disk on fire")
	testCases := []struct {
		name              string
		status            pipelinemodels.PipelineStatus
		err               error
		expectedStatus    string
		expectedExitCode  int
		expectedErrorCode string
	}{
		{name: "finished", status: pipelinemodels.PipelineStatusFinished, expectedStatus: "finished", expectedExitCode: 0},
		{name: "stopped after research", status: pipelinemodels.PipelineStatusStoppedAfter, expectedStatus: "stopped_after", expectedExitCode: 0},
		{name: "paused at sign", status: pipelinemodels.PipelineStatusPaused, err: pausedError, expectedStatus: "paused", expectedExitCode: 5, expectedErrorCode: "pipeline_paused"},
		{name: "blocked", status: pipelinemodels.PipelineStatusStopped, err: blockedError, expectedStatus: "stopped", expectedExitCode: 7, expectedErrorCode: "pipeline_phase_blocked"},
		{name: "refused without a status", err: refusedError, expectedStatus: "failed", expectedExitCode: 8, expectedErrorCode: "request_refused"},
		{name: "plain error without a code", err: plainError, expectedStatus: "failed", expectedExitCode: 1, expectedErrorCode: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			pipeline := &execFakePipelineService{err: testCase.err, result: pipelinemodels.PipelineResult{
				RunID: execTestPipelineRunID, Status: testCase.status, LastPhase: sharedmodels.PhaseResearch, TotalCostUSD: 0.82,
			}}
			request := execTestRequest()
			request.StopAfter = "research"

			standardOutput, result, err := execTestRun(t, execTestDependencies(pipeline), request)

			if !errors.Is(err, testCase.err) {
				t.Errorf("expected the pipeline error unchanged (%v), got %v", testCase.err, err)
			}
			resultLine, rawResultLine := execTestResultLine(t, standardOutput)
			if resultLine.Status != testCase.expectedStatus || resultLine.ExitCode != testCase.expectedExitCode || resultLine.ErrorCode != testCase.expectedErrorCode {
				t.Errorf("expected status %q exit %d code %q, got %s", testCase.expectedStatus, testCase.expectedExitCode, testCase.expectedErrorCode, rawResultLine)
			}
			if resultLine.SchemaVersion != eventadapters.CurrentExecResultSchemaVersion || resultLine.ExecRunID != execTestRunID || resultLine.PipelineRunID != execTestPipelineRunID {
				t.Errorf("unexpected ids or version in %s", rawResultLine)
			}
			if resultLine.StopAfter != "research" || resultLine.LastPhase != "research" || resultLine.TotalCostUSD != 0.82 {
				t.Errorf("unexpected stop_after, last_phase or cost in %s", rawResultLine)
			}
			if testCase.err != nil && !strings.Contains(resultLine.ErrorMessage, testCase.err.Error()) {
				t.Errorf("expected the error message in the result, got %q", resultLine.ErrorMessage)
			}
			if !strings.Contains(rawResultLine, `"started_at":"2026-11-28T09:00:00Z"`) || !strings.Contains(rawResultLine, `"finished_at":"2026-11-28T09:00:00Z"`) {
				t.Errorf("expected UTC RFC 3339 times from the clock, got %s", rawResultLine)
			}
			if resultLine.FinishedAt.Before(resultLine.StartedAt) {
				t.Errorf("expected finished_at not before started_at, got %s", rawResultLine)
			}
			if result.Status != resultLine.Status || result.ExitCode != resultLine.ExitCode {
				t.Errorf("expected the returned result to match the written one, got %#v", result)
			}
			execTestRequireNoNullLists(t, rawResultLine)
		})
	}
}

// T16 (R10, R11, D07): with --persona the persona answers through a tee of the event log and stdout, the result lists
// the revealed requirement ids, and pipeline events go to stdout only (S69 already logs them).
func TestExecWithPersonaListsRevealedRequirements(t *testing.T) {
	pipeline := execTestFinishedPipeline()
	pipeline.events = []types.Event{execTestStepEvent(t, 1, sharedmodels.PhaseIntake, pipelinemodels.PipelineStepStatusStarted)}
	pipeline.questions = []sharedmodels.Question{
		{ID: "q-preferences", Slot: "preferences", Kind: sharedmodels.QuestionKindFreeText, Text: "Any preferences for the roles?"},
	}
	eventLog := &execRecordingEventSink{}
	dependencies := execTestDependencies(pipeline)
	dependencies.EventLog = eventLog
	dependencies.InputOpener = &execFakeInputOpener{persona: execTestPersona(nil)}
	request := execTestRequest()
	request.PersonaPath = "p.yaml"

	standardOutput, _, err := execTestRun(t, dependencies, request)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	resultLine, rawResultLine := execTestResultLine(t, standardOutput)
	if strings.Join(resultLine.RevealedRequirementIDs, ",") != "H1" {
		t.Errorf("expected revealed H1, got %s", rawResultLine)
	}
	if resultLine.QuestionsAsked != 1 {
		t.Errorf("expected one question asked, got %d", resultLine.QuestionsAsked)
	}
	_, execLines := execTestLines(t, standardOutput)
	stdoutTypes := []string{}
	for _, execLine := range execLines {
		if execLine.Event != nil {
			stdoutTypes = append(stdoutTypes, execLine.Event.Type)
		}
	}
	if strings.Join(stdoutTypes, ",") != "pipeline_step,question,answer" {
		t.Errorf("expected the pipeline event and the persona events on stdout, got %v", stdoutTypes)
	}
	logTypes := []string{}
	for _, event := range eventLog.events {
		logTypes = append(logTypes, event.Type)
		if event.RunID != execTestRunID {
			t.Errorf("expected persona events with the exec run id, got %q", event.RunID)
		}
	}
	if strings.Join(logTypes, ",") != "question,answer" {
		t.Errorf("expected only the persona events in the event log, got %v", logTypes)
	}
}

// T17 (R12, E15, E16; finder E-19, E-26): the result is checked against the output schema; a mismatch on a good
// run is ErrExecOutputSchemaMismatch (exit 6), a pipeline error keeps priority, and failures is never null.
func TestExecChecksResultAgainstOutputSchema(t *testing.T) {
	finishedOnlySchema := designmodels.JSONSchemaSubset{
		Type:     "object",
		Required: []string{"status", "exit_code"},
		Properties: map[string]designmodels.JSONSchemaSubset{
			"status":    {Type: "string", Enum: []string{"finished"}},
			"exit_code": {Type: "integer"},
		},
	}
	blockedError := pipelineerrors.NewErrPipelinePhaseBlocked("research", "blocked", "must gap G3 rejected")
	testCases := []struct {
		name             string
		status           pipelinemodels.PipelineStatus
		pipelineError    error
		expectedValid    bool
		expectedExitCode int
	}{
		{name: "valid", status: pipelinemodels.PipelineStatusFinished, expectedValid: true, expectedExitCode: 0},
		{name: "mismatch on a good run", status: pipelinemodels.PipelineStatusStoppedAfter, expectedValid: false, expectedExitCode: 6},
		{name: "mismatch and a pipeline error", status: pipelinemodels.PipelineStatusStopped, pipelineError: blockedError, expectedValid: false, expectedExitCode: 7},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			pipeline := &execFakePipelineService{err: testCase.pipelineError, result: pipelinemodels.PipelineResult{RunID: execTestPipelineRunID, Status: testCase.status}}
			dependencies := execTestDependencies(pipeline)
			dependencies.InputOpener = &execFakeInputOpener{schema: finishedOnlySchema}
			request := execTestRequest()
			request.OutputSchemaPath = "result-schema.json"

			standardOutput, _, err := execTestRun(t, dependencies, request)

			if sharederrors.ExitCodeFor(err) != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d (%v)", testCase.expectedExitCode, sharederrors.ExitCodeFor(err), err)
			}
			resultLine, rawResultLine := execTestResultLine(t, standardOutput)
			if resultLine.OutputSchema == nil || resultLine.OutputSchema.Path != "result-schema.json" || resultLine.OutputSchema.Valid != testCase.expectedValid {
				t.Fatalf("expected output_schema valid=%v, got %s", testCase.expectedValid, rawResultLine)
			}
			if resultLine.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected the result exit code %d, got %d", testCase.expectedExitCode, resultLine.ExitCode)
			}
			if testCase.expectedValid && !strings.Contains(rawResultLine, `"failures":[]`) {
				t.Errorf("expected failures [] for a valid result, got %s", rawResultLine)
			}
			if !testCase.expectedValid && len(resultLine.OutputSchema.Failures) == 0 {
				t.Errorf("expected failures for an invalid result, got %s", rawResultLine)
			}
			if testCase.pipelineError != nil && !errors.Is(err, testCase.pipelineError) {
				t.Errorf("expected the pipeline error first, got %v", err)
			}
			var mismatchError *executionerrors.ErrExecOutputSchemaMismatch
			isMismatch := errors.As(err, &mismatchError)
			if testCase.expectedExitCode == 6 && (!isMismatch || mismatchError.FailureCount != len(resultLine.OutputSchema.Failures) || mismatchError.Path != "result-schema.json") {
				t.Errorf("expected ErrExecOutputSchemaMismatch naming the failure count, got %v", err)
			}
			if testCase.expectedExitCode == 6 && resultLine.ErrorCode != "exec_output_schema_mismatch" {
				t.Errorf("expected error code exec_output_schema_mismatch, got %q", resultLine.ErrorCode)
			}
		})
	}
}

// T18 (R13, E17; finder E-29, E-30): when stdout fails, Exec keeps the first error, logs it, and returns
// ErrExecOutputFailed (exit 1) only when the pipeline succeeded; a pipeline error keeps its own code.
func TestExecWhenStdoutFailsReturnsOutputFailed(t *testing.T) {
	blockedError := pipelineerrors.NewErrPipelinePhaseBlocked("research", "blocked", "must gap G3 rejected")
	testCases := []struct {
		name          string
		allowedBytes  int
		pipelineError error
	}{
		{name: "closed from the start", allowedBytes: 0},
		{name: "closed inside the first line", allowedBytes: 10},
		{name: "closed with a pipeline error", allowedBytes: 0, pipelineError: blockedError},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			pipeline := execTestFinishedPipeline()
			pipeline.err = testCase.pipelineError
			pipeline.events = []types.Event{execTestStepEvent(t, 1, sharedmodels.PhaseIntake, pipelinemodels.PipelineStepStatusStarted)}
			var logOutput bytes.Buffer
			dependencies := execTestDependencies(pipeline)
			dependencies.Logger = slog.New(slog.NewTextHandler(&logOutput, nil))
			writer := &execTestFailingWriter{allowedBytes: testCase.allowedBytes}

			result, err := execution.NewExecService(dependencies).Exec(context.Background(), execTestRequest(), writer)

			if pipeline.calls != 1 {
				t.Errorf("expected the pipeline to run once, got %d", pipeline.calls)
			}
			if result.ExitCode != sharederrors.ExitCodeFor(err) {
				t.Errorf("expected the returned result to carry exit %d like the error, got %d", sharederrors.ExitCodeFor(err), result.ExitCode)
			}
			if testCase.pipelineError == nil && result.ErrorCode != "exec_output_failed" {
				t.Errorf("expected the returned result to carry exec_output_failed, got %q", result.ErrorCode)
			}
			if testCase.pipelineError != nil {
				if !errors.Is(err, testCase.pipelineError) {
					t.Errorf("expected the pipeline error unchanged, got %v", err)
				}
			} else {
				var outputFailed *executionerrors.ErrExecOutputFailed
				if !errors.As(err, &outputFailed) || !errors.Is(err, errExecTestWriteError) {
					t.Errorf("expected ErrExecOutputFailed wrapping the write error, got %T: %v", err, err)
				}
				if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
					t.Errorf("expected exit 1, got %d", sharederrors.ExitCodeFor(err))
				}
			}
			if writer.written.Len() > testCase.allowedBytes {
				t.Errorf("expected nothing written after the failure, got %d bytes", writer.written.Len())
			}
			if !strings.Contains(logOutput.String(), errExecTestWriteError.Error()) {
				t.Errorf("expected the write error logged, got %q", logOutput.String())
			}
		})
	}
}

// T19 (R16, E22; finder E-32): phases come from CurrentState in the six S69 pipeline phases' order (no deploy or
// monitor); with no project they are [] and the failure is logged, never changing the exit code.
func TestExecFillsPhasesInPipelineOrderOrEmptyOnFailure(t *testing.T) {
	state := execTestState(map[sharedmodels.ProjectPhase]sharedmodels.PhaseStatus{
		sharedmodels.PhaseIntake: sharedmodels.PhaseStatusPassed, sharedmodels.PhaseResearch: sharedmodels.PhaseStatusPassed, sharedmodels.PhaseDesign: sharedmodels.PhaseStatusRunning,
		sharedmodels.PhaseDeploy: sharedmodels.PhaseStatusBlocked,
	})
	blockedError := pipelineerrors.NewErrPipelinePhaseBlocked("intake", "blocked", "policy")
	testCases := []struct {
		name             string
		phaseService     *execFakePhaseService
		pipelineError    error
		expectedPhases   string
		expectedExitCode int
		expectLog        bool
	}{
		{name: "state read", phaseService: &execFakePhaseService{state: state},
			expectedPhases: "intake:passed,research:passed,design:running,build:pending,verify:pending,simulate:pending"},
		{name: "no project on a good run", phaseService: &execFakePhaseService{err: sharederrors.NewErrProjectNotFound("/tmp/x")},
			expectedPhases: "", expectLog: true},
		{name: "no project on a failed run", phaseService: &execFakePhaseService{err: sharederrors.NewErrProjectNotFound("/tmp/x")},
			pipelineError: blockedError, expectedPhases: "", expectedExitCode: 7, expectLog: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			pipeline := execTestFinishedPipeline()
			pipeline.err = testCase.pipelineError
			var logOutput bytes.Buffer
			dependencies := execTestDependencies(pipeline)
			dependencies.PhaseService = testCase.phaseService
			dependencies.Logger = slog.New(slog.NewTextHandler(&logOutput, nil))

			standardOutput, _, err := execTestRun(t, dependencies, execTestRequest())

			if sharederrors.ExitCodeFor(err) != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d (%v)", testCase.expectedExitCode, sharederrors.ExitCodeFor(err), err)
			}
			resultLine, rawResultLine := execTestResultLine(t, standardOutput)
			phaseTexts := []string{}
			for _, phaseStatus := range resultLine.Phases {
				phaseTexts = append(phaseTexts, phaseStatus.Phase+":"+phaseStatus.Status)
			}
			if strings.Join(phaseTexts, ",") != testCase.expectedPhases {
				t.Errorf("expected phases %q, got %q", testCase.expectedPhases, strings.Join(phaseTexts, ","))
			}
			if testCase.expectedPhases == "" && !strings.Contains(rawResultLine, `"phases":[]`) {
				t.Errorf("expected phases [], got %s", rawResultLine)
			}
			if testCase.expectLog && logOutput.Len() == 0 {
				t.Errorf("expected the state failure to be logged")
			}
		})
	}
}

// T20 (R18, E19; finder E-35): when the context is cancelled, before or during the run, the pipeline's own cancel
// error comes back (exit 10) and the result line is still written with status stopped.
func TestExecWhenCancelledWritesStoppedResult(t *testing.T) {
	testCases := []struct {
		name               string
		cancelBeforeTheRun bool
	}{
		{name: "cancelled during design"},
		{name: "cancelled before the run", cancelBeforeTheRun: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			cancelError := pipelineerrors.NewErrPipelineCancelled("design")
			pipeline := &execFakePipelineService{err: cancelError, result: pipelinemodels.PipelineResult{RunID: execTestPipelineRunID, Status: pipelinemodels.PipelineStatusStopped, LastPhase: sharedmodels.PhaseResearch}}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if testCase.cancelBeforeTheRun {
				cancel()
			}
			var standardOutput bytes.Buffer

			_, err := execution.NewExecService(execTestDependencies(pipeline)).Exec(ctx, execTestRequest(), &standardOutput)

			if !errors.Is(err, cancelError) {
				t.Errorf("expected the pipeline's cancel error unchanged, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled {
				t.Errorf("expected exit 10, got %d", sharederrors.ExitCodeFor(err))
			}
			if pipeline.calls != 1 || (testCase.cancelBeforeTheRun && pipeline.contexts[0].Err() == nil) {
				t.Errorf("expected the pipeline called once with the caller's context, got %d calls", pipeline.calls)
			}
			resultLine, rawResultLine := execTestResultLine(t, standardOutput.String())
			if resultLine.Status != "stopped" || resultLine.ExitCode != 10 || resultLine.ErrorCode != "pipeline_cancelled" {
				t.Errorf("expected a stopped result with exit 10, got %s", rawResultLine)
			}
		})
	}
}

// T21 (R15; finder E-31): stdout holds only envelope lines of a known kind, even when something is logged;
// the logs go to the logger and never to stdout, and there is no human summary.
func TestExecWritesOnlyEnvelopeLinesToStdout(t *testing.T) {
	pipeline := execTestFinishedPipeline()
	pipeline.events = []types.Event{
		execTestStepEvent(t, 1, sharedmodels.PhaseIntake, pipelinemodels.PipelineStepStatusStarted),
		execTestStepEvent(t, 1, sharedmodels.PhaseIntake, pipelinemodels.PipelineStepStatusPassed),
	}
	pipeline.questions = []sharedmodels.Question{{ID: "q1", Slot: "trigger", Kind: sharedmodels.QuestionKindSingleChoice, Text: "When?",
		Options: []sharedmodels.QuestionOption{{Value: "daily"}, {Value: "weekly"}}, Default: "weekly"}}
	var logOutput bytes.Buffer
	dependencies := execTestDependencies(pipeline)
	dependencies.PhaseService = &execFakePhaseService{err: sharederrors.NewErrProjectNotFound("/tmp/x")}
	dependencies.Logger = slog.New(slog.NewTextHandler(&logOutput, nil))

	standardOutput, _, err := execTestRun(t, dependencies, execTestRequest())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	rawLines, _ := execTestLines(t, standardOutput)
	for index, rawLine := range rawLines {
		decoder := json.NewDecoder(strings.NewReader(rawLine))
		decoder.DisallowUnknownFields()
		var execLine types.ExecLine
		if err := decoder.Decode(&execLine); err != nil {
			t.Fatalf("line %d is not an envelope: %q: %v", index+1, rawLine, err)
		}
		isKnownKind := execLine.Kind == eventadapters.ExecLineKindEvent || execLine.Kind == eventadapters.ExecLineKindResult
		if execLine.SchemaVersion != eventadapters.CurrentExecLineSchemaVersion || !isKnownKind {
			t.Errorf("line %d has an unknown version or kind: %s", index+1, rawLine)
		}
	}
	execTestResultLine(t, standardOutput)
	if logOutput.Len() == 0 {
		t.Errorf("expected the state failure in the logs")
	}
	if strings.Contains(standardOutput, "level=") {
		t.Errorf("expected no log lines on stdout, got %q", standardOutput)
	}
}

// T28 (R20, R14, E25, E27, E30; finder E-25): persona_approved_gates lists the persona's approved gates in byte
// order; it is [] for an --answers run and in the minimal result of a failed redaction, never null.
func TestExecResultListsThePersonaApprovedGates(t *testing.T) {
	signQuestion := execTestSignQuestion()
	designPickQuestion := execTestDesignPickQuestion()

	t.Run("seed persona approves sign and design pick", func(t *testing.T) {
		pipeline := execTestFinishedPipeline()
		pipeline.questions = []sharedmodels.Question{signQuestion, designPickQuestion}
		dependencies := execTestDependencies(pipeline)
		dependencies.InputOpener = &execFakeInputOpener{persona: execTestPersona(map[string]string{
			sharedmodels.PersonaGateSignIntent: sharedmodels.PersonaGateApprove, sharedmodels.PersonaGateDesignPick: sharedmodels.PersonaGatePickRecommended,
		})}
		request := execTestRequest()
		request.PersonaPath = "p.yaml"

		standardOutput, _, err := execTestRun(t, dependencies, request)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		resultLine, rawResultLine := execTestResultLine(t, standardOutput)
		if !strings.Contains(rawResultLine, `"persona_approved_gates":["design_pick","sign_intent"]`) {
			t.Errorf("expected both gates in byte order, got %s", rawResultLine)
		}
		if len(resultLine.Overrides) != 0 {
			t.Errorf("expected no overrides, got %v", resultLine.Overrides)
		}
	})

	t.Run("persona approves sign only and cannot pick", func(t *testing.T) {
		pipeline := &execFakePipelineService{result: pipelinemodels.PipelineResult{RunID: execTestPipelineRunID, Status: pipelinemodels.PipelineStatusStopped, LastPhase: sharedmodels.PhaseDesign}}
		pipeline.questions = []sharedmodels.Question{signQuestion, designPickQuestion}
		dependencies := execTestDependencies(pipeline)
		dependencies.InputOpener = &execFakeInputOpener{persona: execTestPersona(map[string]string{sharedmodels.PersonaGateSignIntent: sharedmodels.PersonaGateApprove})}
		request := execTestRequest()
		request.PersonaPath = "p.yaml"

		standardOutput, _, err := execTestRun(t, dependencies, request)

		var gateUnanswered *bencherrors.ErrPersonaGateUnanswered
		if !errors.As(err, &gateUnanswered) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeGateNotPassed {
			t.Fatalf("expected ErrPersonaGateUnanswered (exit 5), got %T: %v", err, err)
		}
		resultLine, rawResultLine := execTestResultLine(t, standardOutput)
		if resultLine.Status != "stopped" || resultLine.ExitCode != 5 || resultLine.ErrorCode != "persona_gate_unanswered" {
			t.Errorf("expected a stopped result with exit 5, got %s", rawResultLine)
		}
		if !strings.Contains(rawResultLine, `"persona_approved_gates":["sign_intent"]`) {
			t.Errorf("expected only sign_intent approved, got %s", rawResultLine)
		}
	})

	t.Run("answers run", func(t *testing.T) {
		dependencies := execTestDependencies(execTestFinishedPipeline())
		dependencies.InputOpener = &execFakeInputOpener{answerSource: &execScriptedPrompter{}}
		request := execTestRequest()
		request.AnswersPath = "a.json"

		standardOutput, _, err := execTestRun(t, dependencies, request)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if _, rawResultLine := execTestResultLine(t, standardOutput); !strings.Contains(rawResultLine, `"persona_approved_gates":[]`) {
			t.Errorf("expected persona_approved_gates [], got %s", rawResultLine)
		}
	})

	t.Run("minimal result after a failed redaction", func(t *testing.T) {
		pipeline := &execFakePipelineService{err: errors.New("token " + execTestSecret + " was refused")}
		dependencies := execTestDependencies(pipeline)
		dependencies.Redactor = execTestRedactor{word: execTestSecret, replacement: `"broken`}

		standardOutput, _, _ := execTestRun(t, dependencies, execTestRequest())

		resultLine, rawResultLine := execTestResultLine(t, standardOutput)
		if resultLine.ErrorCode != "result_redaction_failed" {
			t.Fatalf("expected the minimal result, got %s", rawResultLine)
		}
		execTestRequireNoNullLists(t, rawResultLine)
		if !strings.Contains(rawResultLine, `"persona_approved_gates":[]`) || strings.Contains(standardOutput, execTestSecret) {
			t.Errorf("expected [] and no secret, got %s", rawResultLine)
		}
	})
}

// T32 (§4.4 error_message, E21; finder E-27): an error message longer than 2000 bytes is cut to at most 2000 bytes,
// on a rune boundary, so the result stays valid UTF-8.
func TestExecResultCutsLongErrorMessagesAtARuneBoundary(t *testing.T) {
	testCases := []struct {
		name          string
		message       string
		expectedBytes int // exact length after the cut, or 0 to check only the bounds
	}{
		{name: "5000 ASCII bytes", message: strings.Repeat("a", 5000), expectedBytes: 2000},
		{name: "three-byte runes across the limit", message: strings.Repeat("€", 2000)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			pipeline := &execFakePipelineService{err: errors.New(testCase.message)}

			standardOutput, _, _ := execTestRun(t, execTestDependencies(pipeline), execTestRequest())

			resultLine, rawResultLine := execTestResultLine(t, standardOutput)
			messageLength := len(resultLine.ErrorMessage)
			if messageLength > 2000 || messageLength < 1997 {
				t.Errorf("expected a message cut to at most 2000 bytes, got %d", messageLength)
			}
			if testCase.expectedBytes != 0 && messageLength != testCase.expectedBytes {
				t.Errorf("expected %d bytes, got %d", testCase.expectedBytes, messageLength)
			}
			if !utf8.ValidString(resultLine.ErrorMessage) || strings.ContainsRune(resultLine.ErrorMessage, utf8.RuneError) {
				t.Errorf("expected whole runes only, got a broken rune in %q", rawResultLine[len(rawResultLine)-80:])
			}
			if !strings.HasPrefix(testCase.message, resultLine.ErrorMessage) {
				t.Errorf("expected the message to be a prefix of the error")
			}
		})
	}
}

// T33 (R14, §4.4 "redacted"; finder E-28): a secret in an event or in the error message never reaches stdout.
func TestExecRedactsSecretsInEventsAndTheErrorMessage(t *testing.T) {
	pipeline := &execFakePipelineService{err: errors.New("token " + execTestSecret + " was refused")}
	pipeline.events = []types.Event{execTestEvent(t, eventadapters.EventTypeAssistantText, types.AssistantTextData{Text: "using " + execTestSecret})}
	dependencies := execTestDependencies(pipeline)
	dependencies.Redactor = execTestRedactor{word: execTestSecret, replacement: "[REDACTED]"}

	standardOutput, _, _ := execTestRun(t, dependencies, execTestRequest())

	if strings.Contains(standardOutput, execTestSecret) {
		t.Errorf("expected no secret on stdout, got %q", standardOutput)
	}
	resultLine, rawResultLine := execTestResultLine(t, standardOutput)
	if !strings.Contains(resultLine.ErrorMessage, "[REDACTED]") || resultLine.ErrorCode == "result_redaction_failed" {
		t.Errorf("expected the redacted full result, got %s", rawResultLine)
	}
	if !strings.Contains(standardOutput, "using [REDACTED]") {
		t.Errorf("expected the redacted event on stdout, got %q", standardOutput)
	}
}

// execTestTriggerQuestion is a plain single-choice question with a default.
func execTestTriggerQuestion() sharedmodels.Question {
	return sharedmodels.Question{ID: "q-trigger", Slot: "trigger", Kind: sharedmodels.QuestionKindSingleChoice, Text: "When?",
		Options: []sharedmodels.QuestionOption{{Value: "daily"}, {Value: "weekly"}}, Default: "weekly"}
}

// execTestOverrideQuestion is a must-gap override confirm, which the headless rules always answer no.
func execTestOverrideQuestion() sharedmodels.Question {
	return sharedmodels.Question{ID: "G3_override", Kind: sharedmodels.QuestionKindConfirm, Text: "Override gap G3?", Default: sharedmodels.ConfirmAnswerNo}
}

// T11, T16 (R07, R11, D07; review F01): with --answers or with no answer source, the question and answer events,
// the override answer included, go to the event log as well as stdout, all with the exec run id.
func TestExecSendsPrompterEventsToTheEventLog(t *testing.T) {
	testCases := []struct {
		name         string
		answersPath  string
		answerSource types.Prompter
		expectedText string
	}{
		{name: "answer file", answersPath: "a.json", expectedText: "daily", answerSource: &execScriptedPrompter{answers: map[string]sharedmodels.Answer{
			"q-trigger": {QuestionID: "q-trigger", Values: []string{"daily"}},
		}}},
		{name: "defaults only", expectedText: "weekly"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			pipeline := execTestFinishedPipeline()
			pipeline.questions = []sharedmodels.Question{execTestTriggerQuestion(), execTestOverrideQuestion()}
			eventLog := &execRecordingEventSink{}
			dependencies := execTestDependencies(pipeline)
			dependencies.EventLog = eventLog
			dependencies.InputOpener = &execFakeInputOpener{answerSource: testCase.answerSource}
			request := execTestRequest()
			request.AnswersPath = testCase.answersPath

			_, _, err := execTestRun(t, dependencies, request)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			logTypes := []string{}
			for _, event := range eventLog.events {
				logTypes = append(logTypes, event.Type)
				if event.RunID != execTestRunID {
					t.Errorf("expected the exec run id on every event, got %q", event.RunID)
				}
			}
			if strings.Join(logTypes, ",") != "question,answer,question,answer" {
				t.Fatalf("expected question, answer, question, answer in the event log, got %v", logTypes)
			}
			answerEvents := execTestAnswerEvents(t, eventLog)
			if answerEvents[0].QuestionID != "q-trigger" || answerEvents[0].Text != testCase.expectedText {
				t.Errorf("expected the answer %q to q-trigger, got %#v", testCase.expectedText, answerEvents[0])
			}
			if answerEvents[1].QuestionID != "G3_override" || answerEvents[1].OverriddenRule != eventadapters.ExecOverrideNeverOverrideMustGap {
				t.Errorf("expected the override answer naming never_override_must_gap, got %#v", answerEvents[1])
			}
		})
	}
}

// errExecTestEventLogError is what the failing event log returns.
var errExecTestEventLogError = errors.New("event log disk full")

// execTestFailingEventSink fails every event.
type execTestFailingEventSink struct{}

// Emit always returns errExecTestEventLogError.
func (sink execTestFailingEventSink) Emit(event types.Event) error {
	return errExecTestEventLogError
}

// T18 (R13, E17; review F03, F07): with --persona and a broken stdout, the persona still answers every question,
// the run is not stopped by the raw write error, and Exec returns ErrExecOutputFailed with a result that says so.
func TestExecWithPersonaWhenStdoutFailsStillAnswersAndReturnsOutputFailed(t *testing.T) {
	pipeline := execTestFinishedPipeline()
	pipeline.events = []types.Event{execTestStepEvent(t, 1, sharedmodels.PhaseIntake, pipelinemodels.PipelineStepStatusStarted)}
	pipeline.questions = []sharedmodels.Question{
		{ID: "q-preferences", Slot: "preferences", Kind: sharedmodels.QuestionKindFreeText, Text: "Any preferences for the roles?"},
	}
	var logOutput bytes.Buffer
	dependencies := execTestDependencies(pipeline)
	dependencies.InputOpener = &execFakeInputOpener{persona: execTestPersona(nil)}
	dependencies.Logger = slog.New(slog.NewTextHandler(&logOutput, nil))
	request := execTestRequest()
	request.PersonaPath = "p.yaml"
	writer := &execTestFailingWriter{allowedBytes: 0}

	result, err := execution.NewExecService(dependencies).Exec(context.Background(), request, writer)

	if len(pipeline.askErrors) != 0 || len(pipeline.answers) != 1 {
		t.Fatalf("expected the persona to answer the question, got answers %v and errors %v", pipeline.answers, pipeline.askErrors)
	}
	if !strings.Contains(strings.Join(pipeline.answers[0].Values, ","), "Remote only") {
		t.Errorf("expected the persona's hidden answer, got %v", pipeline.answers[0].Values)
	}
	var outputFailed *executionerrors.ErrExecOutputFailed
	if !errors.As(err, &outputFailed) || !errors.Is(err, errExecTestWriteError) {
		t.Errorf("expected ErrExecOutputFailed wrapping the write error, got %T: %v", err, err)
	}
	if result.ExitCode != sharederrors.ExitCodeInternalError || result.ErrorCode != "exec_output_failed" {
		t.Errorf("expected the returned result to carry exit 1 and exec_output_failed, got %d and %q", result.ExitCode, result.ErrorCode)
	}
	if !strings.Contains(logOutput.String(), "could not send a forge exec question or answer event") {
		t.Errorf("expected the failed persona event logged, got %q", logOutput.String())
	}
}

// T18 (R13; review F03, F04): when the event log fails, the question and answer events are lost but the run goes
// on: the question is answered, Exec returns no error, and the failure is logged.
func TestExecWhenTheEventLogFailsLogsAndKeepsRunning(t *testing.T) {
	testCases := []struct {
		name    string
		request requests.ExecRequest
		opener  *execFakeInputOpener
	}{
		{name: "answer file", request: requests.ExecRequest{Goal: execTestGoal, JSON: true, AnswersPath: "a.json"},
			opener: &execFakeInputOpener{answerSource: &execScriptedPrompter{answers: map[string]sharedmodels.Answer{
				"q-trigger": {QuestionID: "q-trigger", Values: []string{"daily"}},
			}}}},
		{name: "persona", request: requests.ExecRequest{Goal: execTestGoal, JSON: true, PersonaPath: "p.yaml"},
			opener: &execFakeInputOpener{persona: execTestPersona(nil)}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			pipeline := execTestFinishedPipeline()
			pipeline.questions = []sharedmodels.Question{execTestTriggerQuestion()}
			var logOutput bytes.Buffer
			dependencies := execTestDependencies(pipeline)
			dependencies.EventLog = execTestFailingEventSink{}
			dependencies.InputOpener = testCase.opener
			dependencies.Logger = slog.New(slog.NewTextHandler(&logOutput, nil))

			_, _, err := execTestRun(t, dependencies, testCase.request)

			if err != nil {
				t.Fatalf("expected the run not to stop, got %v", err)
			}
			if len(pipeline.answers) != 1 {
				t.Errorf("expected the question answered, got %v (errors %v)", pipeline.answers, pipeline.askErrors)
			}
			if !strings.Contains(logOutput.String(), "could not send a forge exec question or answer event") || !strings.Contains(logOutput.String(), errExecTestEventLogError.Error()) {
				t.Errorf("expected the event log failure logged, got %q", logOutput.String())
			}
		})
	}
}

func (phase *execFakePhaseService) SetDifficulty(sharedmodels.ComplexityScore) error { return nil }
func (phase *execFakePhaseService) SetThinkingFallback(string, string) error         { return nil }

// SetUserDifficulty records the user's difficulty number for this fake.
func (service *execFakePhaseService) SetUserDifficulty(number int) (sharedmodels.ComplexityScore, error) {
	score := sharedmodels.ComplexityScore{Number: number, SetBy: sharedmodels.ComplexitySetByUser}
	return score, service.SetDifficulty(score)
}

// RecordThinkingFallback reports a changed fallback for this fake.
func (service *execFakePhaseService) RecordThinkingFallback(model string, level string) (bool, error) {
	return false, nil
}
