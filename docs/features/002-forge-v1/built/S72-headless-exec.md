# S72 · Headless exec (`forge exec --json`): what was built

S72 adds the headless way to run the whole Forge pipeline, for CI and the ForgeBench runner (PRD §13, §5.2). `Exec`
makes an exec run id with `NewLiveRunID`, reads the `--output-schema` file, and opens the answer source: the answer
file, the persona, or question defaults only. It wraps that source in the headless rules, then calls S69's
`RunPipeline` once with mode `new`. Every event goes to stdout as one versioned JSON line. The last line is always
one `result` line, and the pipeline's error comes back unchanged, so `forge exec` exits with the same code as
`forge new`.

`newExecCommand` exists but is **not wired yet**. `internal/app/app.go` and `internal/cli/root_command.go` are
unchanged. S73 (wire-wave-10-closeout) builds `services.NewExecService(...)`, registers the command and writes e2e
rows T25 and T26.

## Commands
| command | flags | exit codes |
|---|---|---|
| `forge exec "<goal>"` (exactly one goal; `--` allowed before it) | `--json` (required), `--answers <file>` or `--persona <file>` (not both), `--output-schema <file>`, `--stop-after intake\|research\|design\|build\|verify\|simulate` | the pipeline's own code (0, 5 paused, 6, 7, 8, 9, 10, 1) · 2 bad input, bad flag, wrong number of goals, answer required, bad persona or schema · 3 input file missing · 6 schema mismatch · 1 stdout write failure or run id failure |

Example stdout (shortened):
```
{"schema_version":1,"kind":"event","seq":1,"event":{"at":"…","run_id":"run-…-0a1b2c","type":"pipeline_step","data":{…},"schema_version":1}}
{"schema_version":1,"kind":"event","seq":2,"event":{"at":"…","run_id":"run-…-a1b2c3","type":"question","data":{"question_id":"q3",…},"schema_version":1}}
{"schema_version":1,"kind":"result","seq":3,"result":{"schema_version":1,"exec_run_id":"run-…-a1b2c3","status":"stopped_after","exit_code":0,…,"persona_approved_gates":[]}}
```
An input error found by `Validate` prints nothing on stdout, only `Error: …` on stderr. Every later failure writes a
`failed` result line. Logs go to stderr only, and there is no human summary.

## Files by layer
| layer | files |
|---|---|
| errors | `internal/apperrors/exec_errors.go`: `ErrExecAnswerRequired`, `ErrExecPersonaInvalid`, `ErrExecOutputSchemaInvalid`, `ErrExecInputNotFound`, `ErrReadingExecInput`, `ErrExecOutputSchemaMismatch`, `ErrExecOutputFailed`, `ErrPreparingExecRun` |
| request | `internal/requests/exec_request.go` (`ExecRequest.Validate`, `ExecStopAfterPhases`) |
| adapter | `internal/adapters/jsonl_event_sink.go` (`ExecLine`, `TextRedactor`, `JSONLEventSink`, `TeeEventSink`), `jsonl_event_sink_result.go` (`ExecResult` and its parts, override rules, `ExecStatusFailed`), `jsonl_event_sink_output_schema.go` (`ReadOutputSchemaFile`, `MaxOutputSchemaFileBytes`) |
| service | `internal/services/exec_service.go` (the `Exec` story and its plumbing, `headlessPrompter`, `defaultsOnlyPrompter`, `NewExecInputOpener`), `exec_service_guards.go` (default-yes rule, status choice, error priority) |
| cli | `internal/cli/exec_command.go` (`newExecCommand`) |

The spec's `exec_service_prompter.go`, `exec_service_inputs.go` and `exec_service_result.go` are merged into
`exec_service.go` and its guards file, and `jsonl_event_sink_tee.go` into `jsonl_event_sink.go`, as the
beginner-first rule (D39) requires (fewer files is allowed).

## Rules
- Order: run id (a failure gives `ErrPreparingExecRun`, exit 1, and a result with a blank `exec_run_id`) → output schema →
  answer source → `RunPipeline` → result → schema check → result line. If any step before the pipeline fails, the
  pipeline is never called. The error comes back unchanged, and one `failed` result line is written.
- Headless rules: a confirm whose ID or Slot ends in exactly `_override` (S59's `IsOverrideQuestion`) is answered `no`
  and the source is never asked (`never_override_must_gap`, `from: "not asked"`). A confirm `yes` that came from a
  default becomes `no` (`default_never_approves`, `from: "yes"`). Each override is recorded in the result and sent as
  an `answer` event with `overridden_rule` and `from`. A source error, such as S59's `ErrPersonaGateUnanswered`,
  comes back unchanged and records no answer.
- With `--persona`, only the persona's `gates` block approves a gate. The result lists the persona's
  `RevealedRequirementIDs()` and `ApprovedGates()`; without a persona both lists are `[]`.
- Pipeline events go only to stdout, because S69 logs them itself. Prompter events (question, answer, override) go to
  the event log and to stdout, stamped with the exec run id.
- Result: `status` is the pipeline's status, or `failed` when it gave none. `exit_code`, `error_code` and
  `error_message` describe the error `Exec` returns. The message is cut to at most 2000 bytes, never in the middle of a
  character. `phases` lists the six S69 phases from `CurrentState()`, or is `[]` when that read fails (the failure is
  logged). Every list is `[]`, never `null`.
- `--output-schema` holds S05's subset, read strictly: `additionalProperties`, `oneOf` and other unknown keywords,
  data after the object, a BOM, more than 1 MiB, or a top-level `type` that is not `object` all give exit 2. The
  result, without its `output_schema` block, is checked with S40's `CheckOutputSchema`. A mismatch on a good run
  gives exit 6. A pipeline error keeps priority.
- Every line goes through the redactor. A redacted event that is no longer valid JSON becomes an `error` event with
  code `event_redaction_failed`. A broken result becomes the minimal result with code `result_redaction_failed`. In
  both cases `seq` still counts.
- When stdout breaks, the first write error is kept and logged, and nothing more is written. The command returns
  `ErrExecOutputFailed` (exit 1) only when nothing else failed.

## Data on disk
`forge exec` writes nothing itself. The pipeline (S69) and the event log (S07) write to the project folder as for
`forge new`.

## How to try it
```
go test ./internal/requests/ -run TestExecRequest
go test ./internal/adapters/ -run 'JSONL|TeeEventSink|ReadOutputSchemaFile'
go test ./internal/services/ -run 'TestExec|TestHeadlessPrompter|TestDefaultsOnlyPrompter|TestOpenPersona'
go test ./internal/cli/ -run TestExecCommand
go test ./internal/apperrors/ -run TestExecErrors
```
After S73 wires it: `FORGE_CORE=scripted forge exec --json --answers a.json --stop-after research -- "Post a weekly summary of my blog to X"`.
