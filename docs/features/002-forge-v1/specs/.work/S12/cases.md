# S12 cases

(The harness refused a separate `findings.md`; the path:line facts the spec relies on are in section 0 below.)

## 0. Code facts relied on (d8d6c6d)
- `internal/cli/init_command.go:16-47` command shape (request → validate → one service call → DTO → print via `OutOrStdout`).
- `internal/cli/execute.go:48-51` the only place errors print (`Error: %v`), exit via `apperrors.ExitCodeFor`.
- `internal/services/project_service.go:31-49` service struct + constructor with logger and clock; `:59-61` log Error and return typed error.
- `internal/services/project_service_guards.go:6-16` guard shape.
- `internal/apperrors/project_errors.go:5-20`, `:39-55` error shapes; `validation_errors.go:6-21` `ErrInvalidInput`.
- `internal/apperrors/exit_codes.go:6-12` codes 0–4 (S02 adds 6 = `ExitCodeCheckFailed`).
- `internal/storage/local_file_store.go:67-69` `filepath.Join(root, path)`: `..` or absolute paths escape `FORGE_DIR`.
- `internal/storage/memory_file_store.go:26-35` missing file → `fs.ErrNotExist`.
- `internal/testutil/testutil.go:14,17,22,31-43` FixedTime, FixedClock, DiscardLogger, FailingFileStore.
- `internal/validators/string_validators.go:19` `RequireNotBlank`.
- `internal/mappers/project_mapper.go:31-38`, `internal/dtos/project_status_dto.go:9-14` mapper/DTO shape.
- `docs/architecture/overview.md:74`, `docs/architecture/naming.md:13` name `spec_lint_service.go` and `services/lintrules/`.

## 1. EARS requirements (draft)
- R01 WHEN `LintSpec(path)` is called THE SYSTEM SHALL load the spec, the intent (if present) and the claims (if present), run every rule given to the constructor in rule-id order, and return a report with all findings sorted by rule id, node id, path, message.
- R02 THE SYSTEM SHALL set `Passed` true only when no finding has severity `error`; warnings never fail.
- R03 IF the constructor received no rules or two rules with the same id THEN LintSpec SHALL return `ErrLintRulesMisconfigured` (exit 1) and never a passing report.
- R04 IF the spec path is blank, absolute, or contains `..` THEN exit 2 (`ErrInvalidInput` field `file`).
- R05 IF the spec file does not exist THEN `ErrLintSpecNotFound` (exit 3).
- R06 IF reading the spec, intent or claims fails THEN `ErrLoadingLintInput` (exit 1), logged, cause kept.
- R07 L0-01: exactly one trigger node (0 → one error; >1 → one error per trigger after the first, sorted by id).
- R08 L0-01: every node reachable from a trigger node; one error per unreachable node.
- R09 L0-01: no cycle unless every cycle passes through a `map` node; one error per cycle set naming the nodes.
- R10 L0-01: an edge naming an unknown node, a blank node id, or a node id used twice is an error.
- R11 L0-02: every input binding non-blank and shaped `<node>.out` or `<node>.out.<field>[.<field>…]`.
- R12 L0-02: the producer exists, is not the consumer, and is upstream (path of edges producer → consumer).
- R13 L0-02: the producer declares an out schema that exists in `spec.schemas`; each field segment exists in an object schema; the final schema has a type. Else error.
- R14 L0-02: a bound field that is not in its parent's `required` list → warning.
- R15 Rules never panic on a malformed spec (nil spec, missing nodes, empty edges) and never do I/O or logging.
- R16 `forge lint [--file path] [--json]` prints the report (text or JSON) to stdout and exits 0 when passed, 6 when any error.
- R17 A rule returning a finding with unknown severity is treated as `error`; a blank RuleID is filled with the rule's id.
- R18 LintInput.Now comes from the injected clock; TestIndex empty; CostKnown false (filled by later specs).

## 2. Edge cases (edge-case-finder checklist)
| id | case | expected | source |
|---|---|---|---|
| E01 | spec with zero nodes | L0-01 error "no trigger node"; no reachability findings | §10.1 |
| E02 | spec nil from repository with no error | treat as load error, exit 1 | fail closed §8.1 |
| E03 | two trigger nodes | one error on the second (sorted) trigger; reachability computed from both | R07 |
| E04 | self-loop `a→a` on a non-map node | cycle error naming `a` | R09 |
| E05 | loop through a map node `map_rows→draft→map_rows` | no finding | §10.1 "except map" |
| E06 | cycle not through map plus a downstream node | cycle error names only cycle nodes, not the downstream node | research #2 |
| E07 | edge to unknown node `ghost` | L0-01 error path `edges[i]` | R10 |
| E08 | duplicate node id | L0-01 error | R10 |
| E09 | input binding `""` | L0-02 error "is not bound" | R11 |
| E10 | binding `next_post.row_id` (missing `out`) | L0-02 error shape | R11 |
| E11 | binding to downstream node | L0-02 error "no edge path" | R12 |
| E12 | binding to itself | L0-02 error | R12 |
| E13 | producer with no out schema / unknown schema name | L0-02 error | R13 |
| E14 | field inside an array (`rows.out.items.title`) | L0-02 error "cannot select a field inside an array" | fail closed |
| E15 | field schema with empty type | L0-02 error "has no declared type" | fail closed |
| E16 | optional field | L0-02 warning; Passed stays true | research #3 |
| E17 | `--file ../outside.yaml`, `/etc/x.yaml`, `"  "` | exit 2, field `file` | local_file_store.go:67-69 |
| E18 | spec file missing | exit 3 "no spec found at spec.yaml" | R05 |
| E19 | spec YAML corrupt | exit 1 ErrLoadingLintInput, cause kept | R06 |
| E20 | intent missing | Intent nil, lint still runs | S12 rules do not need intent |
| E21 | claims missing (fs.ErrNotExist) | Claims empty | — |
| E22 | claims read fails otherwise | exit 1 | R06 |
| E23 | run twice | same bytes of output (deterministic) | R01 |
| E24 | unicode in node ids | ids are compared as bytes; sorting is byte order; no crash | §8 ids |
| E25 | warnings only | exit 0, `PASS` line, warnings listed | research #1 |
| E26 | `--json` with errors | JSON on stdout, exit 6, one `Error:` line on stderr | execute.go:48 |
| E27 | rule returns severity "fatal" | treated as error | R17 |
| E28 | binding `a.out` (whole output) | needs out schema to exist; no field walk | R13 |

## 3. Test plan (TDD order)
1. mapper/model-free rule tests first (dag rule table, bindings rule table) on Go fixtures from `testutil/lint_fakes.go`.
2. service tests: ordering, passed flag, misconfigured rules, path guard, not found, load errors, x-posting YAML fixture (M0).
3. mapper test, command tests (text, json, exit 6, exit 2, exit 3).
4. e2e rows handed to wire-wave-2 (S20).

## 4. Open questions
- Q01 file name of S05's x-posting fixture → default `internal/testutil/testdata/specs/x-posting.yaml`.
- Q02 field names inside `NodeOutput` / `JSONSchemaSubset` → default `NodeOutput.Schema string`; `JSONSchemaSubset{Type string; Properties map[string]JSONSchemaSubset; Required []string; Items *JSONSchemaSubset}`; S05 §4 wins.
- Q03 graph root: trigger node vs top-level `trigger` block → default the single node of kind `trigger`.
- Q04 "loop" nodes: 06-contracts §5 has no `loop` kind → only `map` may close a cycle.
- Q05 consumer-side input types: SpecNode has none → L0-02 checks the field exists, is typed, and flows along edges.
- Q06 who fills ProjectedMonthlyCostUSD / TestIndex → S12 leaves CostKnown false and TestIndex empty; `RunRules(input)` lets later callers pass a richer input.
- Q07 `--file` path base → relative to FORGE_DIR (S05 convention `variants/<x>/spec.yaml`).
- Q08 no `requests/` file in Owns → the `--file` shape check is a service guard using `validators.RequireNotBlank`.

## 5. Amendments (2026-11-28, second writer, after reading S04/S06 specs and S05 test data — see findings.md)
- Q03 changed: S05's x_posting_valid has no `trigger` node, so "single trigger node" would fail the M0 example. New rule:
  the entry node is the node of kind `trigger` if one exists, else the first node in `nodes` order that has no incoming
  edge. Every node must be reachable from it. At most one `trigger` node; a trigger node with an incoming edge is an error.
  If no node can start (every node has an incoming edge, no trigger node) → one error, reachability skipped.
- Cycle findings: one finding for the whole leftover set (NodeID = first id in byte order, message lists all ids).
- Map rule implemented as "Kahn on the graph without map nodes": every cycle must pass through a map node.
- Q07 changed: `--file` is relative to the project folder (FORGE_PROJECT_DIR), where spec.yaml lives (06-contracts:26, :136).
- Load errors: typed (implements ExitCoder) → returned unchanged; `*repositories.IntentDecodeError` / S05's decode error →
  `ErrLintInputMalformed` exit 2; anything else → `ErrLoadingLintInput` exit 1. Missing intent → nil intent, lint still runs.
- Service returns the report **and** `ErrLintFailed` (exit 6) when an error finding exists; the command prints the report
  before returning the error.
- Expected fixture results: valid → 0 errors, 1 warning (publish.in.link optional); cycle → 2 L0-01 errors + warning;
  unreachable → L0-01 archive unreachable + L0-02 archive.in.row not upstream + warning; binding_not_upstream → L0-02
  draft.in.row + warning; unknown_field → L0-02 publish.in.text (DraftPost has no body) + warning.
- LintFinding gains `Path`; LintReport gains `SpecPath`. `lintrules.DisplayName` quotes ids that do not match
  `[a-z][a-z0-9_]*` (untrusted text, 05-architecture §8.2).

## 6. Amendment 2 (after S05-workflow-spec.md was written)
- Entry rule replaced (S05 §4.1 SpecTrigger, §4.6): the top-level `trigger:` block feeds **every** node with no incoming
  edge; a `trigger` node is optional (at most one, no incoming edge); blank `trigger.type` → L0-01 error at `trigger`.
  The isolated `archive` node of `lint_l0_01_unreachable.yaml` fails L0-01 as a dead node (no edges at all, spec of 2+ nodes).
- Names confirmed: `NodeOutput.Schema`, `JSONSchemaSubset{Type, Properties, Required, Items, Enum, Format, MinLength, MaxLength}`,
  `*repositories.SpecDecodeError`, `testutil.SpecTestdata`, `NewMemoryStoreWithSpec`, `UnreadableSpecFileStore`.
- L0-02 shape check reuses S05 W21's regex.
