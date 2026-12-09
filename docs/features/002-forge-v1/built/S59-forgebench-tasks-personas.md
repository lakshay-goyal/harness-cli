# S59 · ForgeBench tasks and personas: what was built

S59 adds the ForgeBench task and persona file formats, five embedded seed tasks, a repository that loads tasks from
any `fs.FS`, and `adapters.PersonaPrompter`, a simulated user that answers typed intake questions and reveals a hidden
requirement only when a question touches it. There is no command and no wiring: `internal/app/app.go` and
`internal/cli/root_command.go` are unchanged. S67 (`forge bench run`), S66 (scorecard) and S72 (`forge exec --persona`)
build on it. The e2e rows T22 and T23 are NOT RUN here: they belong to the specs that wire those commands (S72/S73, S68).

## Library API (for later specs)
- `repositories.NewBenchTaskRepository(taskFiles fs.FS, rootDirectory string) BenchTaskRepository`
  - `ListTaskIDs()`: task folder names under the root, byte order; plain files are ignored.
  - `FindTask(id)`: `task.yaml`, then the persona and reference spec it names, with `Persona` and `ReferenceSpec` filled.
  - `FindPersona(path)`: one persona file at a slash path inside the root.
- `adapters.NewPersonaPrompter(persona, eventSink, runID, clock)`: `Ask`, `Transcript`, `RevealedRequirementIDs`,
  `ApprovedGates`. Satisfies `services.Prompter` by its method set.
- Rule helpers: `CheckPersona`, `NormalizePersonaText`, `TouchedRequirements`, `GateForQuestion`, `AnswerGate`,
  `IsOverrideQuestion`.

## Files by layer
| layer | files |
|---|---|
| models | `internal/models/bench_task.go`, `internal/models/persona.go` |
| errors | `internal/apperrors/forgebench_tasks_personas_errors.go` (`ErrPersonaInvalid` 2, `ErrBenchTaskFileInvalid` 2, `ErrPersonaGateOverride` 2, `ErrPersonaGateUnanswered` 5) |
| assets | `internal/assets/bench_assets.go`, `internal/assets/bench/tasks/<id>/{task,persona,reference_spec}.yaml` for `outreach-follow-up`, `x-scheduled-posts`, `job-search-agent`, `monthly-invoicing`, `weekly-sales-report` |
| repository | `internal/repositories/bench_task_repository.go` |
| adapter | `internal/adapters/persona_prompter.go` (the `Ask` story and its plumbing), `internal/adapters/persona_prompter_rules.go` (checks and matching) |

## Rules
- Repository: a task id or folder name matches `^[a-z0-9][a-z0-9-]*$` and is checked before any file is opened.
  Every file is at most 1 MiB, read strictly (unknown keys, empty and two documents refused), and `schema_version` 1
  (task and persona). The task `id` equals its folder. `persona_file` / `reference_spec_file` are plain `.yaml` names
  in the task folder. A file that exists but cannot be used (including a folder where a file is expected) is
  `ErrBenchTaskFileInvalid` with the exact §4.3 reason; a missing task or persona is a raw `fs.ErrNotExist`; a missing
  referenced file is an error on the `task.yaml` that names it. Enums are not checked here (seed tests, S67 guards).
- Persona: `CheckPersona` rules 1–10 in order (§4.5). Any `_override` gate key is refused first with
  `ErrPersonaGateOverride`; other gate keys are checked in byte order.
- Matching: slots match in any letter case; keywords match as whole words in the normalised question text plus option
  values and labels (`Why` is not read).
- Answering: an `_override` confirm is always `no`; a gate question is answered only from `gates` (unlisted confirm
  gate → `no`, `used_default` true; unlisted or impossible design pick → `ErrPersonaGateUnanswered`, exit 5); otherwise
  the touched requirements answer by kind, or the default / recommendation / neutral answer reveals nothing.
- Events: a `question` event before and an `answer` event after each answer (gate answers add `gate` and
  `persona_approved`). A sink error is returned unchanged and nothing is recorded.

## Data on disk
Read only. Embedded seed tasks under `internal/assets/bench/tasks/`; user task folders use the same layout
(`os.DirFS(<dir>)` with root `"."`). `x-scheduled-posts/reference_spec.yaml` is S05's `x_posting_valid.yaml` byte for byte.

## How to try it
```
go test ./internal/repositories/ -run 'BenchTask|FindPersona|SeedBench|SeedSocial|SeedPersona'
go test ./internal/adapters/ -run 'Persona|TouchedRequirements'
go test ./internal/apperrors/ -run Forgebench
```
