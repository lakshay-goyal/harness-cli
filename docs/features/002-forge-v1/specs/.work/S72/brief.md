# S72 brief · headless-exec
Task row (08-workflow.md:97): S72 | headless-exec | REQ-C10 | depends S07, S19, S59, S69 | wave 10 | deep |
Owns: int/services/exec_service*, int/requests/exec_request*, int/adapters/jsonl_event_sink*, int/cli/exec_command*,
int/apperrors/exec_errors.go. Wiring: S73 (wire-wave-10-closeout).
SPEC-NOTES S72: `forge exec --json [--answers] [--persona] [--output-schema] [--stop-after] "<goal>"`: PipelineService
non-interactively (answer-file or persona prompter; gates approve only where answers say; never must-gap overrides),
versioned JSONL events on stdout, logs on stderr, final result validated against --output-schema, same exit codes.
REQ-C10 (02-requirements.md:66): headless command + non-interactive prompter; PRD §13 (00-prd.md:794), §5.2 headless-rpc-mode
(00-prd.md:121: codex exec approvals forced to never, JSONL events, --output-schema), §6 interfaces (00-prd.md:131).
Contracts: 06 §1 exec line; §2 events.jsonl (S07 writes; S72 reads); §3 exit codes; §5 S07 Event/EventSink, S19 Prompter,
AnswerFilePrompter; PipelineService (S69) RunNew(ctx, goal, prompter, sink) error.
S07 §4.3: Event{At, RunID, Type, Data, SchemaVersion}, 11 types, PhaseChangedData{Phase, Status}; §4.7 EventLogService
(EventSink), EventRedactor{RedactText}. S19 §4.6 NewAnswerFilePrompter(path), errors §4.3 (ErrAnswerMissing 2...).
S59 §4.5 NewPersonaPrompter(persona, sink, runID, clock), CheckPersona, RevealedRequirementIDs; §8 S72 builds
NewBenchTaskRepository(os.DirFS(dir of --persona), ".").FindPersona(base). Persona untouched confirm -> no (S59 Q03).
S37 R19: must-gap override = confirm `<gap id>_override` default no. S49 R21 final confirm default no.
S67 (consumer): runs `[bin, exec, --json, --persona, <abs>, --stop-after, simulate, --, <request>]`; counts completed for
exit 0,5,6,7,8,10 only if stdout non-empty and every line a JSON object (S67 R18).
S03: phases intake..monitor, PhaseService.CurrentState(), statuses passed/blocked/...
S05 JSONSchemaSubset; S40 services.CheckOutputSchema(output, schemaName, schemas) []models.CheckFailure.
S69 NOT WRITTEN (no .work/S69) -> assumptions in §9.
