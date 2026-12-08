# S04 · Intent contract: what was built

Spec: `specs/S04-intent-contract.md` · tests: `specs/S04-intent-contract.tests.md` · built by `feature-execute` on 2026-12-09.

S04 adds the Intent Contract (`.forge/intent.yaml`): the model, a strict YAML repository that also reads the PRD §7.1
short forms, the published JSON Schema, the 36 validation rules, the canonical content hash that intake (S29) signs,
and `forge intent show|validate`. The commands are built but **not registered yet**: wiring is S11 (wire-wave-1).

## Commands
| command | output | exit codes |
|---|---|---|
| `forge intent` | Cobra help listing `show` and `validate` | 0 |
| `forge intent show [--json]` | The labelled text block of spec §4.6, or the indented `dtos.IntentDTO` JSON (lists are `[]`, never `null`). Does not validate. | 0; 1 storage; 2 malformed / unhashable / extra argument; 3 no file |
| `forge intent validate` | `Intent contract is valid (content hash <hash>).`, or one `<path>: <message>` line per problem on stdout plus `Error: the intent contract has <n> problem(s)…` on stderr | 0; 1; 2 problems / malformed / extra argument; 3 |

## Files by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/intent_contract.go` | `IntentContract` and its parts, `AutonomyLevel` L0–L3, trigger and check constants, `IrreversibleActionsSlot`, `IntentDescription`, `IntentCheck{Problems, ContentHash}` |
| model | `internal/models/validation_problem.go` | `ValidationProblem{Path, Message}` |
| errors | `internal/apperrors/intent_errors.go` | `ErrIntentNotFound` (3), `ErrLoadingIntent` (1), `ErrSavingIntent` (1, for S29), `ErrIntentMalformed` (2), `ErrIntentInvalid` (2), `ErrIntentUnhashable` (2) |
| assets | `internal/assets/schemas/intent.schema.json`, `internal/assets/intent_schema_assets.go` | JSON Schema 2020-12, `$id` `urn:forge:schema:intent:1`, embedded as `assets.IntentSchemaJSON` |
| repository | `internal/repositories/intent_repository.go` | `IntentRepository` (`SaveIntent`, `FindIntent`, `IntentExists`, `StorageLocation`), `IntentDecodeError` (control characters in the decoder's reason become `?`; each `yaml.TypeError` reason is cleaned on its own, so a newline inside a key cannot start a new stderr line); strict decode through S02's `decodeYAMLStrict`, written with `encodeYAML` |
| service | `internal/services/intent_service.go` | `IntentService`: `GetIntent`, `DescribeIntent`, `CheckIntentFile` (the feature function for `validate`: one load, rules and hash of that same contract, returns `models.IntentCheck`), `ValidateIntent` (spec signature, delegates to `CheckIntentFile`), `CheckIntent` (pure rule run for S29/S64), `IntentHash`; canonical JSON + SHA-256 helpers below them |
| service | `internal/services/intent_service_guards.go` | `guardIntentExists`, `loadIntent` (not found / malformed / storage → typed errors, logged), `checkIntentRules` and one small function per rule V01–V36 |
| dto | `internal/dtos/intent_dto.go` | `IntentDTO`, `SuccessCriterionDTO`, `ValidationProblemDTO` |
| mapper | `internal/mappers/intent_mapper.go` | `ToIntentDTO`, `ToValidationProblemDTOs`, `intentPrintableText` (control characters → `?`), lists never nil, `signed_at` in RFC 3339 UTC |
| cli | `internal/cli/intent_command.go` | `newIntentCommand(intentService)` (parent) with `show` (calls `DescribeIntent`) and `validate` (calls only `CheckIntentFile`, D06); `requireNoIntentArguments` → `ErrInvalidInput{Field: "arguments"}` |
| test helper | `internal/testutil/intent_fakes.go` (feature-tdd) | `JobSearchIntentYAML`, `NewJobSearchIntent()`, `UnreadableIntentFileStore`, `ChangingIntentFileStore` (review F01: counts reads, serves other bytes after the first) |

## Rules
- **Reading**: unknown or duplicate keys, a second document, an empty file, wrong value types and alias bombs are
  `ErrIntentMalformed` (exit 2) with the decoder's reason and line. `inputs`/`outputs` entries are one-key mappings whose
  value is text (`Value`) or a mapping whose keys are text at every depth (`Settings`); anything else is malformed. `check: judge(x)` becomes
  `check: judge` + `rubric: x`; an explicit rubric that differs is malformed.
- **Writing**: one atomic `WriteFile`; checks always in long form; a source with both a value and settings is refused
  before anything is written. The same contract always gives the same bytes.
- **Validation** (`forge intent validate` → `CheckIntentFile`, which reads `intent.yaml` once; `CheckIntent` for a contract in memory): every problem, in the §4.4 row order, entry by entry inside a
  list. Highlights: the owner time zone must load with `time.LoadLocation` and must not be blank, `Local` or a `${…}`
  template; L2 needs `canary_runs ≥ 1`; L3 is refused for each irreversible financial action and when the user never
  answered the `irreversible_actions` slot (`assumed: false`); a `judge` check needs a relative rubric path without `..`;
  the budget must be a finite number above 0; the failure policy needs a channel and at least one event.
- **Content hash**: SHA-256 of Forge canonical JSON without `signature` (sorted keys, no HTML escaping, no trailing
  newline), 64 lowercase hex. YAML key order, comments, flow/block style and short/long check form do not change it.
  A contract that cannot be encoded (a NaN anywhere) is `ErrIntentUnhashable` for `show` and the `(intent)` problem for `validate`.
- **Signature**: when present, `signed_by`, `signed_at` and a 64-hex `content_hash` are required, and the hash must
  still match; `show` prints `(changed since signing)` when it does not.
- **Printing**: every text that came from `intent.yaml` has its control characters (Unicode Cc) replaced with `?`, in text
  and JSON output and in problem lines.

## Data on disk
`.forge/intent.yaml` (in `FORGE_DIR`), YAML, schema version 1. S04 only reads it from the commands; nothing in S04
writes it except `SaveIntent`, which intake (S29) will call. Written key order is the model's field order with
`inputs` and `outputs` last.

## How to try it
After S11 registers the command:
```bash
mkdir -p .forge && cat > .forge/intent.yaml   # paste the PRD §7.1 example (testutil.JobSearchIntentYAML)
forge intent show
forge intent show --json
forge intent validate          # Intent contract is valid (content hash …).
sed -i '' 's/autonomy: L1/autonomy: L9/' .forge/intent.yaml && forge intent validate; echo $?   # 2
```
Until then: `go test -run 'Intent' ./internal/...`.

## Tests
38 of 40 manifest rows green (T01–T28, T31–T40). T29 and T30 are e2e rows handed to S11 (wire-wave-1) by spec §7/§8.

Review round 4 (orchestrator decision 2026-12-09: CheckIntent): `forge intent validate` used to call `ValidateIntent` and
then `DescribeIntent`, reading the file twice. It now calls the single method `CheckIntentFile() (models.IntentCheck, error)`.
The method was decided as `CheckIntent()`, but that name already belongs to the spec §4 method
`CheckIntent(intent) []ValidationProblem` that S29 and S64 call, and Go has no overloading, so it is named `CheckIntentFile`.
New tests: `TestCheckIntentFileReadsTheFileOnceAndHashesWhatItChecked`, `TestCheckIntentFileReturnsProblemsWithInvalidError`,
`TestCheckIntentFileLogsTheProblemCount`, `TestIntentValidateReadsTheFileOnce`; `CheckIntentFile` added to T19–T21.
