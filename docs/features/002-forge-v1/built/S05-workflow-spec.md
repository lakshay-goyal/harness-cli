# S05 · Workflow spec: what was built

Spec: `specs/S05-workflow-spec.md` · tests: `specs/S05-workflow-spec.tests.md` · built by `feature-execute` on 2026-12-09.

S05 adds the Workflow Spec (`spec.yaml`): its model, a strict YAML repository, structural validation (rules W01–W33),
a stable content hash, an embedded JSON Schema, and the `forge spec show|validate|schema` commands.
The commands are **not registered yet**: wire-wave-1 (S11) builds the service in `internal/app/app.go` and adds
`newSpecCommand(application.SpecService)` to `internal/cli/root_command.go` (spec §8).

## Commands
| command | output | exit codes |
|---|---|---|
| `forge spec` | Cobra help listing `show`, `validate`, `schema` | 0 |
| `forge spec show [--file <path>] [--json]` | The summary block (Spec, ID, Intent, Trigger, Nodes and one line per node, Edges, Hash), or `dtos.SpecDTO` as indented JSON. It does not validate the spec. | 0, 1, 2, 3 |
| `forge spec validate [--file <path>]` | `Spec is valid: <path> (content hash <hash>).`, or one `<path>: <message>` line per problem followed by `Error: … has N problem(s) …` on stderr | 0, 1, 2, 3 |
| `forge spec schema` | The embedded JSON Schema, byte for byte. It needs no project. | 0, 2 |

`--file` defaults to `spec.yaml`, relative to the forge folder. An explicit empty `--file ""` also means `spec.yaml`
(orchestrator decision 2026-12-09). A blank (only spaces), absolute, `..`-containing or non-`.yaml`/`.yml` path, or one
holding a control character, is refused with `invalid file: …` (exit 2) before any file is read. The control-character
reason (`the path must not contain control characters`) never repeats the path. A positional argument gives
`invalid arguments: forge spec <name> takes no arguments` (exit 2).

## Files by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/workflow_spec.go` | `WorkflowSpec` and its parts (trigger, nodes, retry, human gate, verify, JSON-Schema subset), kind/effects/replay/backoff/trigger constants, `SpecDescription`, `SpecCheck{Path, Problems, ContentHash}` |
| model | `internal/models/spec_validation_problem.go` | `SpecValidationProblem{Path, Message}` |
| errors | `internal/apperrors/spec_errors.go` | `ErrSpecNotFound` (3), `ErrLoadingSpec` (1), `ErrSavingSpec` (1), `ErrSpecMalformed` (2), `ErrSpecInvalid` (2), `ErrSpecUnhashable` (2); `printableDecoderReason` cleans the malformed reason |
| asset | `internal/assets/schemas/workflow-spec.schema.json`, `internal/assets/workflow_spec_schema_assets.go` | JSON Schema 2020-12, `$id` `urn:forge:schema:workflow-spec:1`, embedded as `assets.WorkflowSpecSchemaJSON` |
| repository | `internal/repositories/spec_repository.go` | `SpecRepository` (`SaveSpec`, `FindSpec`, `SpecExists`, `StorageLocation`), `SpecDecodeError`, `ErrNoSpecToSave`; it uses S02's `decodeYAMLStrict` / `encodeYAML` |
| service | `internal/services/spec_service.go` | `SpecService`: `GetSpec`, `DescribeSpec`, `ValidateSpec`, `ValidateSpecFile` (the `validate` feature: one read, check, hash of the same spec), `CheckSpec`, `SpecHash`, `SchemaJSON`; `loadExistingSpec` (exists check + load, after one `guardSpecPath`), `checkLoadedSpec` (rules + the `spec validated` log with `path` and `problems`, shared by `ValidateSpec` and `ValidateSpecFile`), `canonicalSpecJSON` |
| service | `internal/services/spec_service_guards.go` | `guardSpecPath` (with `hasControlCharacter`), `guardSpecExists`, `loadSpec` (maps repository errors to typed errors and logs storage failures), and every rule W01–W33 as a small `check…` function |
| dto | `internal/dtos/spec_dto.go` | `SpecDTO`, `SpecNodeDTO`, `SpecCheckDTO`, `SpecValidationProblemDTO` |
| mapper | `internal/mappers/spec_mapper.go` | `ToSpecDTO`, `ToSpecCheckDTO`, `ToSpecValidationProblemDTOs`, `specPrintableText` (control characters → `?`); lists are never nil |
| cli | `internal/cli/spec_command.go` | `newSpecCommand` (parent) with `show` (calls `DescribeSpec`), `validate` (calls only `ValidateSpecFile`), `schema`; `requireNoSpecArguments` |

Spec §5 lists `spec_service_hash.go`, `spec_service_rules.go` and `spec_service_node_rules.go`. Following the beginner-first
rule (D39), that code lives in `spec_service.go` (hash) and `spec_service_guards.go` (rules). Every name, signature and
behaviour is the same as the spec.

## Rules
- Strict decoding: unknown or duplicate keys, wrong types, an edge that is not a two-item list, more than one document,
  an empty file, alias bombs and very deep nesting are all `spec_malformed` (exit 2). The message includes the YAML line.
- Validation is structural only (W01–W33, spec §4.4). The rules run in a fixed order: header, trigger, schemas (sorted),
  secrets, nodes in file order, then edges. Map keys are visited in sorted order. "Blank" means empty after trimming.
  An unknown kind gives W15 and skips W16–W19.
- Content hash: SHA-256 of Forge canonical JSON (sorted keys, `UseNumber`, no HTML escaping, no final newline), 64 lowercase hex.
  Key order, YAML style, comments, and `1.0` versus `1` do not change it. NaN or ±Inf thresholds give `spec_unhashable`.
- The time zone rule (W08) uses `time.LoadLocation`. The binary embeds `time/tzdata`, so the result does not depend on the host.
- Text from the spec file has every Unicode Cc character replaced with `?` wherever Forge prints it: the `show` and
  `validate` output (through the mapper) and the `spec_malformed` error line, whose decoder reason is cleaned by
  `ErrSpecMalformed.Error()` (the decoder's reason list is joined onto one line: the first reason follows the colon
  after a space, and each further reason follows `; `, for example `yaml: unmarshal errors: line 1: …; line 4: …`, so
  the `line N` part stays). `ErrSpecMalformed.Err`
  itself is kept unchanged for `errors.As` / `errors.Is`. Problem messages quote node ids and names from the spec
  with `%q`; problem paths may still hold raw map keys, so a caller that prints them outside the mapper must clean them.

- `forge spec validate` reads the file once through `ValidateSpecFile`, so the printed content hash is always the hash of
  the content that was validated, even if the file changes during the run (review F02, orchestrator decision 2026-12-09).
  `ValidateSpecFile` is an addition to the spec §4.5 interface. `ValidateSpec` and `DescribeSpec` keep their signatures
  and behaviour. An `ErrSpecUnhashable` after a clean check cannot happen with today's model: W31 rejects NaN/±Inf thresholds first.

## Data on disk
- Reads `<forge folder>/spec.yaml` (or the `--file` path). `show`, `validate` and `schema` never write a file.
- `SaveSpec` (used by later specs, such as S38) writes the spec with one atomic `FileStore.WriteFile`, as 2-space YAML
  in model field order, with edges as two-item lists.
- Test data: the 25 files of spec §4.6 in `internal/testutil/testdata/specs/`, available through `testutil.SpecTestdata`.

## How to try it
After wire-wave-1 registers the command:
```bash
cp internal/testutil/testdata/specs/x_posting_valid.yaml "$FORGE_DIR/spec.yaml"
forge spec show
forge spec show --json
forge spec validate
forge spec validate --file broken.yaml   # exit 2, one line per problem
forge spec schema | head
```
Before wiring, run the tests: `go test -run 'Spec' ./internal/...`.

## Test status
42 of the 44 manifest rows pass (T01–T27, T30–T44). T28 and T29 are e2e rows handed to wire-wave-1 (S11).
Review round 1 added two more tests, and both pass: TestSpecErrorsHaveTheirExitCodesCodesAndMessages and
TestSpecCommandsReplaceControlCharactersInMalformedErrors.
Review round 4 (orchestrator decision 2026-12-09) added eight more tests, and all pass:
TestValidateSpecFileReadsTheSpecOnceAndHashesTheCheckedContent, TestValidateSpecFileReturnsProblemsWithInvalidError,
TestValidateSpecFileUsesTheDefaultPathAndReturnsLoadErrors, TestSpecServiceRejectsControlCharactersInFilePaths,
TestSpecValidatePrintsTheHashOfTheContentItChecked, TestSpecCommandsTreatAnEmptyFileFlagAsTheDefaultPath,
TestSpecCommandsRejectControlCharactersInTheFileFlag and TestToSpecCheckDTOCopiesThePathHashAndProblems
(fake: `testutil.ChangingSpecFileStore`).
`make verify` exits 0. fmt-check, vet, build, test, test-race, e2e and cover (84.3%) passed. The sidecar and runtime suites
are NOT RUN because there are no tests in those folders yet. `lint` is NOT RUN because golangci-lint is not installed.
