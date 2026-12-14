package execution

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/executionerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/deploy"
	"harness_cli/internal/services/pipeline"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/services/verify"
)

// Fixed names and texts of forge exec.
const (
	maxExecErrorMessageBytes = 2000
	execOutputSchemaName     = "output_schema" // the name CheckOutputSchema looks the schema up by
	execPersonaFlag          = "persona"
	execAnswerTextSeparator  = ", "
	execOverrideFromNotAsked = "not asked"
	execAblationFlag         = "ablation"
)

// ExecService runs the Forge pipeline headless with JSON lines on stdout.
type ExecService interface {
	// Exec runs the pipeline for request.Goal and writes events and one result to standardOutput.
	// The request must already be validated. It returns the pipeline's error unchanged.
	Exec(ctx context.Context, request requests.ExecRequest, standardOutput io.Writer) (eventadapters.ExecResult, error)
}

// ExecInputOpener opens the files forge exec reads (tests swap it).
type ExecInputOpener interface {
	// OpenAnswerFile opens an S19 answer file; its errors come back unchanged.
	OpenAnswerFile(path string) (shared.Prompter, error)
	// OpenPersona loads and checks a persona file: missing → ErrExecInputNotFound (3), bad → ErrExecPersonaInvalid (2).
	OpenPersona(path string) (*sharedmodels.Persona, error)
	// ReadOutputSchema reads an --output-schema file with adapters.ReadOutputSchemaFile.
	ReadOutputSchema(path string) (designmodels.JSONSchemaSubset, error)
	// BenchWorkspaceMarkerExists says whether <dir>/.forge-bench-workspace is a regular file (S75 R36).
	BenchWorkspaceMarkerExists(projectDirectory string) (bool, error)
}

// ExecDependencies are everything NewExecService needs.
type ExecDependencies struct {
	PipelineService pipeline.PipelineService // S69
	PhaseService    shared.PhaseService      // S03
	EventLog        eventadapters.EventSink  // S07 EventLogService
	InputOpener     ExecInputOpener
	Redactor        shared.EventRedactor // S07 port; S13 in production, NewPassThroughEventRedactor until then
	RandomSource    io.Reader            // crypto/rand.Reader in production
	Logger          *slog.Logger
	CurrentTime     func() time.Time
	// S75: one pipeline per ablation, from NewAblatedPipelineServices; nil = none wired.
	AblatedPipelineServices map[string]pipeline.PipelineService
	ProjectDirectory        string // absolute FORGE_PROJECT_DIR (S75 R36)
}

// execService is the ExecService implementation.
type execService struct {
	dependencies ExecDependencies
}

// NewExecService is the factory for ExecService.
func NewExecService(dependencies ExecDependencies) ExecService {
	return &execService{dependencies: dependencies}
}

// execAnswerSource is where answers come from: the answer file, the persona, or question defaults.
type execAnswerSource struct {
	prompter           shared.Prompter
	persona            *prompteradapters.PersonaPrompter // set only with --persona
	personaEventSink   *execBestEffortEventSink          // set only with --persona; keeps the persona's first event failure
	EmitQuestionEvents bool                              // false for the persona, which emits its own events
}

// Exec runs the whole pipeline without a person: events and one final result go to stdout as JSON lines.
func (service *execService) Exec(ctx context.Context, request requests.ExecRequest, standardOutput io.Writer) (eventadapters.ExecResult, error) {
	// 1. Start the JSON lines sink and the result, then make the exec run id.
	jsonlSink := eventadapters.NewJSONLEventSink(standardOutput, service.dependencies.Redactor)
	result := service.newExecResult(request)
	runID, err := deploy.NewLiveRunID(result.StartedAt, service.dependencies.RandomSource)
	if err != nil {
		return service.finishWithoutPipeline(jsonlSink, result, executionerrors.NewErrPreparingExecRun(err))
	}
	result.ExecRunID = runID

	// 2. Read the output schema and open the answer source, before anything runs.
	outputSchema, err := service.readOutputSchema(request.OutputSchemaPath)
	if err != nil {
		return service.finishWithoutPipeline(jsonlSink, result, err)
	}
	answerSource, err := service.openAnswerSource(request, runID, jsonlSink)
	if err != nil {
		return service.finishWithoutPipeline(jsonlSink, result, err)
	}
	// An ablation runs only inside a ForgeBench task workspace, and then uses its own pipeline (S75 R36, R08).
	if err := service.checkAblationWorkspace(request); err != nil {
		return service.finishWithoutPipeline(jsonlSink, result, err)
	}
	selectedPipeline, err := service.pipelineForRequest(request)
	if err != nil {
		return service.finishWithoutPipeline(jsonlSink, result, err)
	}

	// 3. Wrap the answer source in the headless rules: no override and no default ever approves.
	prompter := service.newHeadlessPrompter(answerSource, runID, jsonlSink)
	service.emitAblationApplied(service.prompterEventSink(jsonlSink), runID, request.Ablation)

	// 4. Run the pipeline once, as `forge new` would; its events go to stdout only (S69 logs them itself).
	pipelineResult, pipelineError := selectedPipeline.RunPipeline(ctx, toExecPipelineRequest(request), prompter, jsonlSink)
	service.logPrompterEventError(prompter, answerSource)

	// 5. Fill the result from the pipeline, the project state and the answers given.
	result = service.fillExecResult(result, pipelineResult, prompter, answerSource)
	result = withExecError(result, pipelineError)

	// 6. Check the result against the output schema; a pipeline error keeps priority over a mismatch.
	schemaCheck, schemaError := checkExecResultAgainstSchema(result, request.OutputSchemaPath, outputSchema)
	result.OutputSchema = schemaCheck
	returnedError := chooseExecError(pipelineError, schemaError)
	result = withExecError(result, returnedError)

	// 7. Write the result as the last line, and report a broken stdout only when nothing else went wrong; the
	//    returned result then names that error too.
	finalError := service.writeExecResult(jsonlSink, result, returnedError)
	return withExecError(result, finalError), finalError
}

// checkAblationWorkspace refuses an ablation outside a ForgeBench task workspace, so an ablated gate approval can
// never exist in a project that may be deployed (S75 R36). A blank ablation is never checked.
func (service *execService) checkAblationWorkspace(request requests.ExecRequest) error {
	if request.Ablation == "" {
		return nil
	}
	projectDirectory := service.dependencies.ProjectDirectory
	markerExists, err := service.dependencies.InputOpener.BenchWorkspaceMarkerExists(projectDirectory)
	if err != nil {
		return executionerrors.NewErrReadingExecInput(execAblationFlag, projectDirectory, err)
	}
	return guardAblationInsideBenchWorkspace(markerExists)
}

// pipelineForRequest returns the default pipeline, or the one wired for the request's ablation (S75 R08, R09).
func (service *execService) pipelineForRequest(request requests.ExecRequest) (pipeline.PipelineService, error) {
	if request.Ablation == "" {
		return service.dependencies.PipelineService, nil
	}
	ablatedPipeline := service.dependencies.AblatedPipelineServices[request.Ablation]
	if ablatedPipeline == nil {
		return nil, bencherrors.NewErrAblationNotAvailable(request.Ablation, "")
	}
	return ablatedPipeline, nil
}

// emitAblationApplied sends one ablation_applied event to the event log and stdout. A failed event is only a
// warning: events are a view of the run, and S72 R13 still decides a broken stdout (S75 R10).
func (service *execService) emitAblationApplied(sink eventadapters.EventSink, runID string, name string) {
	ablation, found := shared.FindAblation(name)
	if !found {
		return
	}
	encodedData, err := json.Marshal(eventadapters.AblationAppliedData{Ablation: ablation.Name, Description: ablation.Description})
	if err != nil {
		service.dependencies.Logger.Warn("could not encode the ablation_applied event", "ablation", name, "error", err)
		return
	}
	event := eventadapters.Event{At: service.dependencies.CurrentTime().UTC(), RunID: runID, Type: eventadapters.EventTypeAblationApplied,
		Data: encodedData, SchemaVersion: eventadapters.CurrentEventSchemaVersion}
	if err := sink.Emit(event); err != nil {
		service.dependencies.Logger.Warn("could not send the ablation_applied event", "ablation", name, "error", err)
	}
}

// newExecResult starts the result: the version, the stop-after phase, the start time and empty lists.
func (service *execService) newExecResult(request requests.ExecRequest) eventadapters.ExecResult {
	return eventadapters.ExecResult{
		SchemaVersion:          eventadapters.CurrentExecResultSchemaVersion,
		Status:                 eventadapters.ExecStatusFailed,
		StopAfter:              request.StopAfter,
		Phases:                 []eventadapters.ExecPhaseStatus{},
		Overrides:              []eventadapters.ExecOverride{},
		RevealedRequirementIDs: []string{},
		PersonaApprovedGates:   []string{},
		StartedAt:              service.dependencies.CurrentTime().UTC(),
	}
}

// finishWithoutPipeline logs err, writes the failed result of a run that stopped before the pipeline, and returns
// err unchanged.
func (service *execService) finishWithoutPipeline(jsonlSink *eventadapters.JSONLEventSink, result eventadapters.ExecResult, err error) (eventadapters.ExecResult, error) {
	service.dependencies.Logger.Error("forge exec stopped before the pipeline", "error", err)
	result.Status = eventadapters.ExecStatusFailed
	result.FinishedAt = service.dependencies.CurrentTime().UTC()
	result = withExecError(result, err)
	return result, service.writeExecResult(jsonlSink, result, err)
}

// readOutputSchema reads the --output-schema file, or returns an empty schema when the flag was not given.
func (service *execService) readOutputSchema(path string) (designmodels.JSONSchemaSubset, error) {
	if path == "" {
		return designmodels.JSONSchemaSubset{}, nil
	}
	return service.dependencies.InputOpener.ReadOutputSchema(path)
}

// openAnswerSource opens the answer file or the persona; with neither, questions get their defaults only.
func (service *execService) openAnswerSource(request requests.ExecRequest, runID string, jsonlSink *eventadapters.JSONLEventSink) (execAnswerSource, error) {
	if request.AnswersPath != "" {
		answerFilePrompter, err := service.dependencies.InputOpener.OpenAnswerFile(request.AnswersPath)
		if err != nil {
			return execAnswerSource{}, err
		}
		return execAnswerSource{prompter: answerFilePrompter, EmitQuestionEvents: true}, nil
	}
	if request.PersonaPath != "" {
		return service.openPersonaSource(request.PersonaPath, runID, jsonlSink)
	}
	return execAnswerSource{prompter: DefaultsOnlyPrompter{}, EmitQuestionEvents: true}, nil
}

// openPersonaSource loads the persona and builds S59's persona prompter, which emits to the event log and stdout.
// The persona stops at the first failed event, so it gets a best-effort sink: like the other answer sources, a
// failed event is only logged and never stops the run (R13).
func (service *execService) openPersonaSource(path string, runID string, jsonlSink *eventadapters.JSONLEventSink) (execAnswerSource, error) {
	persona, err := service.dependencies.InputOpener.OpenPersona(path)
	if err != nil {
		return execAnswerSource{}, err
	}
	personaEventSink := &execBestEffortEventSink{target: service.prompterEventSink(jsonlSink)}
	personaPrompter, err := prompteradapters.NewPersonaPrompter(persona, personaEventSink, runID, service.dependencies.CurrentTime)
	if err != nil {
		return execAnswerSource{}, executionerrors.NewErrExecPersonaInvalid(path, err)
	}
	return execAnswerSource{prompter: personaPrompter, persona: personaPrompter, personaEventSink: personaEventSink, EmitQuestionEvents: false}, nil
}

// execBestEffortEventSink sends each event to its target and never fails; it keeps the first failure for Exec to log.
type execBestEffortEventSink struct {
	target     eventadapters.EventSink
	firstError error
}

// Emit sends the event to the target, keeps the first failure and always returns nil.
func (sink *execBestEffortEventSink) Emit(event eventadapters.Event) error {
	err := sink.target.Emit(event)
	if err != nil && sink.firstError == nil {
		sink.firstError = err
	}
	return nil
}

// prompterEventSink sends prompter events both to the event log and to stdout (D07).
func (service *execService) prompterEventSink(jsonlSink *eventadapters.JSONLEventSink) eventadapters.EventSink {
	if service.dependencies.EventLog == nil {
		return jsonlSink
	}
	return eventadapters.NewTeeEventSink(service.dependencies.EventLog, jsonlSink)
}

// newHeadlessPrompter wraps the answer source in the headless rules, with the exec run id on its events.
func (service *execService) newHeadlessPrompter(answerSource execAnswerSource, runID string, jsonlSink *eventadapters.JSONLEventSink) *HeadlessPrompter {
	return &HeadlessPrompter{
		Source:             answerSource.prompter,
		EventSink:          service.prompterEventSink(jsonlSink),
		EmitQuestionEvents: answerSource.EmitQuestionEvents,
		RunID:              runID,
		Clock:              service.dependencies.CurrentTime,
		Overrides:          []eventadapters.ExecOverride{},
	}
}

// toExecPipelineRequest builds S69's request: mode new, and the answer-file path only for --answers (Q02). exec runs
// unattended, so it never waits for the user to fill .env (feature 006).
func toExecPipelineRequest(request requests.ExecRequest) pipelinemodels.PipelineRequest {
	return pipelinemodels.PipelineRequest{
		Mode:            pipelinemodels.PipelineModeNew,
		Goal:            request.Goal,
		AnswersPath:     request.AnswersPath,
		UseDefaults:     false,
		StopAfter:       sharedmodels.ProjectPhase(request.StopAfter),
		SkipSecretsWait: true,
	}
}

// logPrompterEventError logs the first event the headless prompter or the persona could not send. Events are only
// a view of the run, so a failed event never stops it.
func (service *execService) logPrompterEventError(prompter *HeadlessPrompter, answerSource execAnswerSource) {
	eventError := prompter.firstEventError
	if eventError == nil && answerSource.personaEventSink != nil {
		eventError = answerSource.personaEventSink.firstError
	}
	if eventError == nil {
		return
	}
	service.dependencies.Logger.Warn("could not send a forge exec question or answer event", "error", eventError)
}

// fillExecResult copies what the pipeline, the project state and the prompter know into the result.
func (service *execService) fillExecResult(result eventadapters.ExecResult, pipelineResult pipelinemodels.PipelineResult, prompter *HeadlessPrompter, answerSource execAnswerSource) eventadapters.ExecResult {
	result.PipelineRunID = pipelineResult.RunID
	result.Status = execStatusOf(pipelineResult)
	result.LastPhase = string(pipelineResult.LastPhase)
	result.TotalCostUSD = pipelineResult.TotalCostUSD
	result.Phases = service.readPhaseStatuses()
	result.QuestionsAsked = prompter.QuestionsAsked
	result.AnswersFromDefaults = prompter.AnswersFromDefaults
	result.Overrides = append([]eventadapters.ExecOverride{}, prompter.Overrides...)
	if answerSource.persona != nil {
		result.RevealedRequirementIDs = answerSource.persona.RevealedRequirementIDs()
		result.PersonaApprovedGates = answerSource.persona.ApprovedGates()
	}
	result.FinishedAt = service.dependencies.CurrentTime().UTC()
	return result
}

// readPhaseStatuses lists the six pipeline phases with their status. With no project, or when reading fails,
// the list is empty and the failure is logged: it never turns a good run into a failed one (R16).
func (service *execService) readPhaseStatuses() []eventadapters.ExecPhaseStatus {
	phaseStatuses := []eventadapters.ExecPhaseStatus{}
	state, err := service.dependencies.PhaseService.CurrentState()
	if err != nil {
		service.dependencies.Logger.Warn("could not read the project phases for the forge exec result", "error", err)
		return phaseStatuses
	}
	if state == nil {
		return phaseStatuses
	}
	for _, phase := range pipelinemodels.PipelineStepPhases() {
		status := state.Phases[phase].Status
		if status == "" {
			status = sharedmodels.PhaseStatusPending
		}
		phaseStatuses = append(phaseStatuses, eventadapters.ExecPhaseStatus{Phase: string(phase), Status: string(status)})
	}
	return phaseStatuses
}

// withExecError sets the exit code, error code and (cut) error message of the error Exec returns; nil clears them.
func withExecError(result eventadapters.ExecResult, err error) eventadapters.ExecResult {
	result.ExitCode = sharederrors.ExitCodeFor(err)
	result.ErrorCode = ""
	result.ErrorMessage = ""
	if err == nil {
		return result
	}
	var errorCoder sharederrors.ErrorCoder
	if errors.As(err, &errorCoder) {
		result.ErrorCode = errorCoder.ErrorCode()
	}
	result.ErrorMessage = cutExecErrorMessage(err.Error())
	return result
}

// cutExecErrorMessage keeps at most 2000 bytes of the message, never splitting a character.
func cutExecErrorMessage(message string) string {
	if len(message) <= maxExecErrorMessageBytes {
		return message
	}
	cutAt := maxExecErrorMessageBytes
	for cutAt > 0 && !utf8.RuneStart(message[cutAt]) {
		cutAt--
	}
	return message[:cutAt]
}

// checkExecResultAgainstSchema checks the result (without its output_schema block) against the --output-schema
// file. It returns nil, nil when no schema was given, and ErrExecOutputSchemaMismatch when the check fails.
func checkExecResultAgainstSchema(result eventadapters.ExecResult, schemaPath string, schema designmodels.JSONSchemaSubset) (*eventadapters.ExecOutputSchemaCheck, error) {
	if schemaPath == "" {
		return nil, nil
	}
	result.OutputSchema = nil
	failureMessages := execSchemaFailureMessages(result, schema)
	schemaCheck := &eventadapters.ExecOutputSchemaCheck{Path: schemaPath, Valid: len(failureMessages) == 0, Failures: failureMessages}
	if !schemaCheck.Valid {
		return schemaCheck, executionerrors.NewErrExecOutputSchemaMismatch(schemaPath, len(failureMessages))
	}
	return schemaCheck, nil
}

// execSchemaFailureMessages lists every problem S40's CheckOutputSchema finds in the result, never nil.
func execSchemaFailureMessages(result eventadapters.ExecResult, schema designmodels.JSONSchemaSubset) []string {
	encodedResult, err := json.Marshal(result)
	if err != nil {
		return []string{"the result could not be encoded as JSON: " + err.Error()}
	}
	failureMessages := []string{}
	schemas := map[string]designmodels.JSONSchemaSubset{execOutputSchemaName: schema}
	for _, failure := range verify.CheckOutputSchema(encodedResult, execOutputSchemaName, schemas) {
		failureMessages = append(failureMessages, failure.Message)
	}
	return failureMessages
}

// writeExecResult writes the result line. A broken stdout is logged, and becomes ErrExecOutputFailed only when
// returnedError is nil; otherwise returnedError comes back unchanged.
func (service *execService) writeExecResult(jsonlSink *eventadapters.JSONLEventSink, result eventadapters.ExecResult, returnedError error) error {
	writeError := jsonlSink.WriteResult(result)
	if writeError == nil {
		return returnedError
	}
	service.dependencies.Logger.Error("could not write forge exec output to stdout", "error", writeError)
	if returnedError != nil {
		return returnedError
	}
	return executionerrors.NewErrExecOutputFailed(writeError)
}

// HeadlessPrompter applies the headless rules (R07–R09) and the question and answer events (R11) around the
// answer source. It is used by one goroutine at a time, like every Prompter.
type HeadlessPrompter struct {
	Source              shared.Prompter
	EventSink           eventadapters.EventSink // tee of event log and JSONL sink
	EmitQuestionEvents  bool                    // false for the persona, which emits its own (S59 R14)
	RunID               string
	Clock               func() time.Time
	QuestionsAsked      int
	AnswersFromDefaults int
	Overrides           []eventadapters.ExecOverride
	firstEventError     error // the first event that could not be sent; Exec logs it
}

// execQuestionEventData is the data of the question event the headless prompter emits.
type execQuestionEventData struct {
	QuestionID string `json:"question_id"`
	Text       string `json:"text"`
	Slot       string `json:"slot"`
	Kind       string `json:"kind"`
}

// execAnswerEventData is the data of the answer event; the last two fields are set only when a rule changed it.
type execAnswerEventData struct {
	QuestionID     string `json:"question_id"`
	Text           string `json:"text"`
	UsedDefault    bool   `json:"used_default"`
	OverriddenRule string `json:"overridden_rule,omitempty"`
	From           string `json:"from,omitempty"`
}

// Ask answers one question by the headless rules: an override is never asked and is always no, a default yes
// becomes no, and every other answer comes from the source unchanged.
func (prompter *HeadlessPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	// 1. Count every question, also one the source cannot answer.
	prompter.QuestionsAsked++
	// 2. Tell the sinks a question was asked (the persona tells them itself).
	if prompter.EmitQuestionEvents {
		prompter.emitEvent(eventadapters.EventTypeQuestion, execQuestionEventData{QuestionID: question.ID, Text: question.Text, Slot: question.Slot, Kind: question.Kind})
	}
	// 3. A must-gap override (a confirm whose ID or Slot ends in "_override") is always no, and the source is
	//    never asked (R07, D05).
	if prompteradapters.IsOverrideQuestion(question) {
		return prompter.overrideAnswer(question, execOverrideFromNotAsked, false, eventadapters.ExecOverrideNeverOverrideMustGap), nil
	}
	// 4. Ask the source. Its error goes back unchanged and no answer is recorded (R19).
	answer, err := prompter.Source.Ask(question)
	if err != nil {
		return sharedmodels.Answer{}, err
	}
	// 5. A yes that came from a default never approves (R08).
	if isDefaultConfirmYes(question, answer) {
		prompter.AnswersFromDefaults++
		return prompter.overrideAnswer(question, sharedmodels.ConfirmAnswerYes, true, eventadapters.ExecOverrideDefaultNeverApproves), nil
	}
	// 6. Keep the answer, count a default, and tell the sinks (the persona tells them itself).
	if answer.UsedDefault {
		prompter.AnswersFromDefaults++
	}
	if prompter.EmitQuestionEvents {
		prompter.emitEvent(eventadapters.EventTypeAnswer, execAnswerEventData{QuestionID: question.ID, Text: strings.Join(answer.Values, execAnswerTextSeparator), UsedDefault: answer.UsedDefault})
	}
	return answer, nil
}

// overrideAnswer answers no in place of the source, records the override and emits an answer event naming the rule.
func (prompter *HeadlessPrompter) overrideAnswer(question sharedmodels.Question, from string, usedDefault bool, rule string) sharedmodels.Answer {
	prompter.Overrides = append(prompter.Overrides, eventadapters.ExecOverride{QuestionID: question.ID, From: from, To: sharedmodels.ConfirmAnswerNo, Rule: rule})
	eventData := execAnswerEventData{QuestionID: question.ID, Text: sharedmodels.ConfirmAnswerNo, UsedDefault: usedDefault, OverriddenRule: rule, From: from}
	prompter.emitEvent(eventadapters.EventTypeAnswer, eventData)
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{sharedmodels.ConfirmAnswerNo}, UsedDefault: usedDefault}
}

// emitEvent sends one event stamped with the exec run id and the clock, and keeps the first failure for Exec to log.
func (prompter *HeadlessPrompter) emitEvent(eventType string, data any) {
	encodedData, err := json.Marshal(data)
	if err != nil {
		prompter.keepEventError(err)
		return
	}
	event := eventadapters.Event{At: prompter.Clock(), RunID: prompter.RunID, Type: eventType, Data: encodedData, SchemaVersion: eventadapters.CurrentEventSchemaVersion}
	prompter.keepEventError(prompter.EventSink.Emit(event))
}

// keepEventError remembers the first event failure; later ones add nothing new.
func (prompter *HeadlessPrompter) keepEventError(err error) {
	if err != nil && prompter.firstEventError == nil {
		prompter.firstEventError = err
	}
}

// DefaultsOnlyPrompter answers from question defaults only (R09).
type DefaultsOnlyPrompter struct{}

// Ask returns the question's default, or ErrExecAnswerRequired when it has none.
func (prompter DefaultsOnlyPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	answer, hasDefault := prompteradapters.DefaultAnswer(question)
	if !hasDefault {
		return sharedmodels.Answer{}, executionerrors.NewErrExecAnswerRequired(question.ID, question.Slot)
	}
	return answer, nil
}

// execInputOpener is the ExecInputOpener over the real file system.
type execInputOpener struct{}

// NewExecInputOpener returns the opener over the real file system.
func NewExecInputOpener() ExecInputOpener {
	return execInputOpener{}
}

// OpenAnswerFile opens an S19 answer file; its errors come back unchanged.
func (opener execInputOpener) OpenAnswerFile(path string) (shared.Prompter, error) {
	answerFilePrompter, err := prompteradapters.NewAnswerFilePrompter(path)
	if err != nil {
		return nil, err
	}
	return answerFilePrompter, nil
}

// OpenPersona loads the persona with S59's repository rooted at the file's folder, then checks it (R10).
func (opener execInputOpener) OpenPersona(path string) (*sharedmodels.Persona, error) {
	personaRepository := benchrepositories.NewBenchTaskRepository(os.DirFS(filepath.Dir(path)), ".")
	persona, err := personaRepository.FindPersona(filepath.Base(path))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, executionerrors.NewErrExecInputNotFound(execPersonaFlag, path)
	}
	if err != nil {
		return nil, executionerrors.NewErrExecPersonaInvalid(path, err)
	}
	if err := prompteradapters.CheckPersona(persona); err != nil {
		return nil, executionerrors.NewErrExecPersonaInvalid(path, err)
	}
	return persona, nil
}

// ReadOutputSchema reads an --output-schema file with adapters.ReadOutputSchemaFile.
func (opener execInputOpener) ReadOutputSchema(path string) (designmodels.JSONSchemaSubset, error) {
	return eventadapters.ReadOutputSchemaFile(path)
}

// BenchWorkspaceMarkerExists says whether <projectDirectory>/.forge-bench-workspace is a regular file. A blank or
// relative folder, a missing marker, a marker that is a folder and a dangling link are all false (fail closed).
func (opener execInputOpener) BenchWorkspaceMarkerExists(projectDirectory string) (bool, error) {
	if projectDirectory == "" || !filepath.IsAbs(projectDirectory) {
		return false, nil
	}
	markerInfo, err := os.Stat(filepath.Join(projectDirectory, benchrepositories.BenchWorkspaceMarkerFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return markerInfo.Mode().IsRegular(), nil
}
