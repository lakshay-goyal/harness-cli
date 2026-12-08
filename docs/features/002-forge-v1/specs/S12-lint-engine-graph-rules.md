# S12 · Lint engine and graph rules

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 2 · **Depends on:** S04, S05, S06
- **Requirements covered:** REQ-F05
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Forge has no static check of a workflow spec. Today the only service is the project service
(`internal/services/project_service.go:24`). `docs/architecture/overview.md:74` only plans `services/spec_lint_service.go`
with "one rule per file in `services/lintrules/`". PRD §10 says L0 spec lint is "deterministic · seconds · every edit".
The two graph rows of PRD §10.1 catch wiring errors "before any code exists":
"The DAG is acyclic except for declared map and loop nodes; every node is reachable from the trigger" and
"Every node input is bound; types match the producer's output schema across each edge".

PRD §8 phase 2 lints every design variant before the user sees it (S38). PRD §17 M0 exit asks that "the hand-written
x-posting spec passes and fails lint correctly". S12 builds three things. The first is the engine, which runs a list of
rules and gives one sorted report. The second is the two graph rules, L0-01 and L0-02. The third is `forge lint`.
S22 (L0-08) and S23 (L0-03…07, L0-09) later add rules to the same engine without changing it.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `LintSpec(specPath)` is called THE SYSTEM SHALL do these steps in order: check the path, load the spec, load the intent and the claims, build one `lintrules.LintInput`, run every rule given to the constructor in ascending rule-id order, and return a `LintReport` with `SpecPath`, `RulesRun` and every finding. Findings SHALL be sorted by rule id, node id, path and message (byte order). |
| R02 | THE SYSTEM SHALL set `LintReport.Passed` to true only when no finding has severity `error`. Warnings never fail. WHEN at least one error finding exists, `LintSpec` SHALL return the full report **and** `ErrLintFailed` (exit 6) with the error count. |
| R03 | IF the constructor received no rules, or two rules with the same id THEN `LintSpec` SHALL return `ErrLintRulesMisconfigured` (exit 1) and an empty report, and SHALL never report a pass. |
| R04 | IF the spec path is blank, absolute, has a path segment equal to `..`, or contains a NUL byte THEN `LintSpec` SHALL return `ErrInvalidInput` with field `file` (exit 2) and SHALL read nothing. A valid path is cleaned (`./spec.yaml` → `spec.yaml`) and is relative to the Forge folder (`FORGE_DIR`, the `.forge` store). |
| R05 | IF no spec file exists at the path THEN `LintSpec` SHALL return `ErrLintSpecNotFound` (exit 3) naming the path. IF `SpecExists` itself fails THEN the error SHALL be handled as a load failure (R06), never as "not found" or a pass. |
| R06 | IF loading the spec, intent or claims fails THEN the service SHALL log the failure and return a typed error that keeps the cause. An error that already carries an exit code (for example S06's `ErrResearchFileCorrupt`) is returned unchanged. A repository decode error (`*repositories.IntentDecodeError`, or S05's spec decode error) becomes `ErrLintInputMalformed` (exit 2). Any other error, and a nil spec with no error, becomes `ErrLoadingLintInput` (exit 1). |
| R07 | WHEN the intent file does not exist THE SYSTEM SHALL lint with `Intent` nil. WHEN the claims file does not exist THE SYSTEM SHALL lint with an empty `Claims` list. Neither case is an error. |
| R08 | WHEN building `LintInput` THE SYSTEM SHALL set `Now` from the injected clock, `TestIndex` to an empty non-nil map and `CostKnown` to false (later specs fill these). |
| R09 | WHEN a rule returns a finding with a severity other than `error` or `warning` THE SYSTEM SHALL treat it as `error`. WHEN a finding's `RuleID` is blank THE SYSTEM SHALL set it to the rule's id. |
| R10 | L0-01: IF the spec has no nodes, a node with a blank id, a node id used twice, or an edge whose end is blank or names no node THEN THE SYSTEM SHALL report one error per problem (path `nodes`, `nodes[i]` or `edges[k]`). |
| R11 | L0-01: IF the spec has no top-level trigger (`trigger.type` is blank), more than one node of kind `trigger`, or a `trigger` node with an incoming edge THEN THE SYSTEM SHALL report one error per problem (path `trigger`, or `nodes[i]` for each extra or fed trigger node). A `trigger` node is optional. |
| R12 | L0-01: THE SYSTEM SHALL treat every node with no incoming edge as an entry node, fed by the top-level trigger. Every node that no entry node can reach along edges SHALL get one error. IF the spec has two or more nodes and a node has no incoming and no outgoing edge THEN that node SHALL get one error (it is not connected to the workflow). IF no entry node exists THEN THE SYSTEM SHALL report one error ("no node can start the workflow") and skip the reachability check. |
| R13 | L0-01: IF a cycle exists that does not pass through a node of kind `map` THEN THE SYSTEM SHALL report one error. The error lists, in byte order, the nodes on such cycles (or between them), and not the nodes only downstream of them. Cycles that pass through a `map` node are allowed. |
| R14 | L0-02: for every input of every node (inputs in name order), IF the binding is blank, does not match `^[a-z][a-z0-9_]*\.out(\.[A-Za-z_][A-Za-z0-9_]*)*$` (the same pattern as S05 rule W21), names an unknown node, or names the node itself THEN THE SYSTEM SHALL report one error at `nodes[i].in.<input>`. |
| R15 | L0-02: IF the producer is not upstream of the consumer (there is no edge path from producer to consumer) THEN THE SYSTEM SHALL report an error. |
| R16 | L0-02: IF the producer declares no output schema, the schema is not in `spec.schemas`, a field step selects inside an array or a non-object, a field is not in the schema's `properties`, or the final schema has no `type` THEN THE SYSTEM SHALL report an error. Each binding gets at most one error, for the first problem found. |
| R17 | L0-02: WHEN a binding passes R14–R16 but some field on its path is not in its parent's `required` list THE SYSTEM SHALL report a `warning` (the consumer may receive no value). |
| R18 | Rules SHALL be pure and SHALL never panic: a nil spec, nil maps, empty edges or a nil schema map give findings or nothing, never a crash. They do no I/O and no logging. The same input SHALL give the same findings in the same order. |
| R19 | Every piece of spec text shown in a message (node ids, input names, bindings, schema and field names) SHALL be plain when it is non-empty and uses only ASCII letters, digits, `_`, `.` and `-`. Otherwise it SHALL be Go-quoted (`strconv.Quote`), so that spec text cannot inject terminal control characters. |
| R20 | WHEN the user runs `forge lint [--file <path>] [--json]` THE SYSTEM SHALL lint `--file` (default `spec.yaml`). It SHALL print the report to stdout, as text or as JSON with `--json`. It SHALL exit 0 when the report passed, and 6 when it failed (after printing the report). When no report was produced (exit 1, 2 or 3), stdout SHALL be empty. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Rules are values in a `[]lintrules.Rule` passed to the service constructor. The wire-wave spec builds the list. S12 adds no registry and no `init()`. | 05-architecture.md §3.7; simple-code.md (no `init()`, no global state) |
| D02 | `Rule`, `LintInput` and shared helpers live in `internal/services/lintrules/rule.go`. Each rule is one unexported struct plus one `New…Rule()` constructor in its own file. | 05-architecture.md §2 row `internal/services/lintrules/`; 08-workflow.md S12 Owns |
| D03 | The trigger is the top-level `trigger:` block. Every node with no incoming edge is an entry node it feeds. A `trigger` node is optional, and there may be at most one. An isolated node (no edges at all, in a spec of 2+ nodes) is a dead node and an L0-01 error. S05 ships `lint_l0_01_unreachable.yaml` (an extra node `archive` with no edges) as an L0-01 failure. | PRD §7.2 example (no trigger node) and §10.1 "no dead nodes"; S05-workflow-spec.md §4.1 `SpecTrigger`, §4.6 rows `lint_l0_01_*`; Q03 |
| D04 | Only `map` may close a cycle. The model has no `loop` kind. The check runs Kahn's algorithm on the graph with `map` nodes removed. A second pass then peels off leftover nodes that have no edge to another leftover node, so downstream nodes are not blamed. Queues are sorted, so the result is always the same. | 06-contracts.md §5 S05 (kind list has no `loop`); research.md #2; Q04 |
| D05 | L0-02 checks "types match" as far as the model allows. The bound field must exist and have a declared `type` in the producer's schema. Consumers declare no input schema, so there is nothing more to compare. | 06-contracts.md §5 S05 (`In map[string]string`, no input schema); research.md #3; Q05 |
| D06 | A bound field that is optional in the producer's schema is a warning, not an error. | research.md #3 (required vs optional is the run-time break) |
| D07 | Warnings never fail. Error findings return `ErrLintFailed` (exit 6). Loading problems use 1, 2 or 3, never 6. | research.md #1 (ESLint exit codes); 06-contracts.md §3 (6 = "a check ran and failed") |
| D08 | Zero rules, or duplicate ids, is a misconfiguration (exit 1), never a pass. | 05-architecture.md §8.1 (fail closed); research.md (D11 there) |
| D09 | The service returns the report together with `ErrLintFailed`. The decision "this report fails" stays in the service, and the command just prints whatever report it got before returning the error. S38 and S54 read the report and use `errors.As` on the error. | .claude/rules/go-layers.md (cli: no business rules); 06-contracts.md §5 S12 (`LintSpec` returns report and error) |
| D10 | The path check is a service guard (`guardLintSpecPath`) built on `validators.RequireNotBlank`, because S12 owns no `requests/` file. `LocalFileStore` joins paths without a containment check, so `..` and absolute paths are refused. | `internal/storage/local_file_store.go:67-69`; `internal/validators/string_validators.go:19`; 08-workflow.md S12 Owns |
| D11 | `--file` is relative to the Forge folder (`FORGE_DIR`), because `spec.yaml` and `variants/<x>/spec.yaml` live in `.forge/`, like the intent and claims. All three repositories use the same `.forge` store. The project folder (`FORGE_PROJECT_DIR`) holds only compiled output. | 06-contracts.md §2 (`.forge/` paths: `spec.yaml`, `variants/<a\|b\|c>/spec.yaml`; *(root)* only for compiled output); 05-architecture.md §7; S05 §4 `show` example (`/work/.forge/spec.yaml`) |
| D12 | Load errors are sorted into three groups (R06). Typed errors pass through. Decode errors become exit 2. Raw errors become exit 1. A missing intent or claims file is not an error, because L0-01 and L0-02 need neither. Rules that need them (S23) report their own findings when they are missing. | S04 spec §4 (`FindIntent` → `fs.ErrNotExist` / `*IntentDecodeError`); S06 spec R05, R06, R08 |
| D13 | `LintFinding` gains `Path`, and `LintReport` gains `SpecPath`. Both refine 06-contracts §5 S12 without renaming anything. | 06-contracts.md §5 S12; brief §3 ("add fields") |
| D14 | Spec text in messages is quoted unless it is a simple name (R19). | 05-architecture.md §8.2 (model-produced text is data); 06-contracts.md §8 id pattern |

## 4. Contracts

```go
// internal/models/lint.go
const (
    LintSeverityError   = "error"
    LintSeverityWarning = "warning"
)

// LintFinding is one problem a lint rule found in a workflow spec.
type LintFinding struct {
    RuleID   string `json:"rule_id"`  // L0-01 …
    Severity string `json:"severity"` // error | warning
    NodeID   string `json:"node_id"`  // "" when the problem is not about one node
    Path     string `json:"path"`     // nodes[4].in.link, edges[5], nodes, edges
    Message  string `json:"message"`
}

// LintReport is the result of linting one spec.
type LintReport struct {
    SpecPath string        `json:"spec_path"`
    Findings []LintFinding `json:"findings"`
    RulesRun int           `json:"rules_run"`
    Passed   bool          `json:"passed"`
}
```

```go
// internal/services/lintrules/rule.go
type LintInput struct {
    Spec                    *models.WorkflowSpec
    Intent                  *models.IntentContract // nil when intent.yaml does not exist
    Claims                  []models.Claim         // empty when claims.jsonl does not exist
    Now                     time.Time
    ProjectedMonthlyCostUSD float64
    CostKnown               bool
    TestIndex               map[string][]string // SC id → test ids; empty before build
}

// Rule is one L0 lint rule. Check must be pure: no I/O, no logging, no panics.
type Rule interface {
    ID() string    // "L0-01"
    Title() string // "dag-acyclic-and-reachable"
    Check(input LintInput) []models.LintFinding
}

// DisplayName returns text unchanged when it is non-empty and uses only [A-Za-z0-9_.-], otherwise strconv.Quote(text).
func DisplayName(text string) string

// internal/services/lintrules/rule_graph.go  (shared by L0-01 and L0-02; matches Owns `rule*`)
type specGraph struct {
    nodeIndex        map[string]int      // first index of each non-blank id
    successors       map[string][]string // sorted, known nodes only, duplicates removed
    incomingCount    map[string]int
}
func buildSpecGraph(spec *models.WorkflowSpec) specGraph
func (graph specGraph) reachableFrom(start string) map[string]bool // breadth-first, includes start

// internal/services/lintrules/dag_rule.go
const DAGRuleID = "L0-01"; const dagRuleTitle = "dag-acyclic-and-reachable"
func NewDAGRule() Rule
// internal/services/lintrules/bindings_rule.go
const BindingsRuleID = "L0-02"; const bindingsRuleTitle = "inputs-bound-and-types-match"
func NewBindingsRule() Rule
```

The rules read these S05 model fields: `WorkflowSpec.Nodes`, `.Edges [][2]string` and `.Schemas map[string]JSONSchemaSubset`;
`SpecNode.ID`, `.Kind`, `.In map[string]string` and `.Out NodeOutput`. They also need `NodeOutput.Schema string` and
`JSONSchemaSubset{Type string; Properties map[string]JSONSchemaSubset; Required []string; Items *JSONSchemaSubset}`.
If S05's §4 spells any of these differently, use S05's names (Q02).

```go
// internal/services/spec_lint_service.go
type SpecLintService interface {
    LintSpec(specPath string) (models.LintReport, error)
}
func NewSpecLintService(
    specRepository repositories.SpecRepository,         // S05, on the .forge store
    intentRepository repositories.IntentRepository,     // S04, on the .forge store
    researchRepository repositories.ResearchRepository, // S06, on the .forge store
    rules []lintrules.Rule,
    clock func() time.Time,
    logger *slog.Logger,
) SpecLintService

// internal/services/spec_lint_service_guards.go
func guardLintSpecPath(specPath string) (string, error) // cleaned path or ErrInvalidInput{file}
func guardLintRulesConfigured(rules []lintrules.Rule) ([]lintrules.Rule, error) // sorted copy or ErrLintRulesMisconfigured
// internal/services/spec_lint_service_inputs.go
func (service *specLintService) loadLintInput(specPath string) (lintrules.LintInput, error)
func (service *specLintService) loadSpecForLint(specPath string) (*models.WorkflowSpec, error)
func (service *specLintService) loadIntentForLint() (*models.IntentContract, error)
func (service *specLintService) loadClaimsForLint() ([]models.Claim, error)
func classifyLintLoadError(artifact string, err error) error // R06 grouping, no logging
// internal/services/spec_lint_service_report.go
func runLintRules(rules []lintrules.Rule, input lintrules.LintInput) []models.LintFinding // normalises (R09)
func sortLintFindings(findings []models.LintFinding)                                      // sort.SliceStable, 4 keys
func countLintErrors(findings []models.LintFinding) int
```

`LintSpec` steps (each step returns early on error):
1. `guardLintRulesConfigured`.
2. `guardLintSpecPath`.
3. `SpecExists`. If it returns false → `ErrLintSpecNotFound`. If it returns an error → log it and return `classifyLintLoadError(specPath, err)` (R06).
4. `loadLintInput`.
5. `runLintRules`, then `sortLintFindings`.
6. Build the report (`Findings` is never nil).
7. Log `Info` with spec, rules, errors and warnings.
8. If `countLintErrors` > 0, return the report and `ErrLintFailed`.

**Typed errors** (`internal/apperrors/lint_errors.go`, copies `project_errors.go`):

| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrLintFailed` | `SpecPath`, `ErrorCount` | 6 | `lint_failed` | `lint found 2 errors in spec.yaml` (`1 error` singular) |
| `ErrLintSpecNotFound` | `SpecPath` | 3 | `lint_spec_not_found` | `no workflow spec at spec.yaml` |
| `ErrLintInputMalformed` | `Artifact`, `Cause` (Unwrap) | 2 | `lint_input_malformed` | `cannot lint: intent.yaml is malformed: <cause>` |
| `ErrLoadingLintInput` | `Artifact`, `Cause` (Unwrap; may be nil) | 1 | `loading_lint_input_failed` | `cannot lint: loading spec.yaml failed: <cause or "no data returned">` |
| `ErrLintRulesMisconfigured` | `Reason` | 1 | `lint_rules_misconfigured` | `lint is misconfigured: no rules were given` / `… rule L0-01 is registered twice` |
| `ErrInvalidInput` (existing) | `Field: "file"` | 2 | `invalid_input` | `file: must stay inside the .forge folder` |

The artifact names are `specPath`, `intent.yaml` and `research/claims.jsonl`.

**Rule messages** (exact. `X` means `DisplayName(id)`, and `<b>` means the binding passed through `DisplayName`):

| rule | path | severity | message |
|---|---|---|---|
| L0-01 | `nodes` | error | `the spec has no nodes` |
| L0-01 | `nodes[i]` | error | `node at nodes[i] has no id` |
| L0-01 | `nodes[j]` | error | `node id X is used twice (first at nodes[i])` |
| L0-01 | `edges[k]` | error | `edge k points to unknown node X` / `edge k has a blank end` |
| L0-01 | `trigger` | error | `the spec has no trigger` |
| L0-01 | `nodes[j]` | error | `only one trigger node is allowed; X is another (first is Y)` |
| L0-01 | `nodes[i]` | error | `trigger node X has an incoming edge` |
| L0-01 | `edges` | error | `no node can start the workflow: every node has an incoming edge` |
| L0-01 | `nodes[i]` | error | `X is not reachable from the trigger: no entry node leads to it` |
| L0-01 | `nodes[i]` | error | `X has no edges, so it is not connected to the workflow` |
| L0-01 | `edges` | error | `nodes A, B, C form a cycle that does not pass through a map node` (NodeID = A) |
| L0-02 | `nodes[i].in.<input>` | error | `input <input> of X is not bound` |
| L0-02 | same | error | `input <input> of X binds <b>, which is not <node>.out or <node>.out.<field>` |
| L0-02 | same | error | `input <input> of X binds unknown node P` / `… binds its own output` |
| L0-02 | same | error | `input <input> of X binds P, but P is not upstream of X (no edge path)` |
| L0-02 | same | error | `input <input> of X binds P, which declares no output schema` / `… whose schema S is not in schemas` |
| L0-02 | same | error | `input <input> of X binds <b>: S has no field f` / `…: cannot select f inside an array` / `…: <b> has no declared type` |
| L0-02 | same | warning | `input <input> of X binds <b>, which S does not require; X may receive no value` |

**Command**

| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge lint` | none | `--file string` (default `spec.yaml`), `--json` | text report or JSON report on stdout | 0 passed · 6 error findings · 2 bad `--file` · 3 no spec · 1 load failure or misconfigured rules |

```go
// internal/cli/lint_command.go
func newLintCommand(specLintService services.SpecLintService) *cobra.Command
```

The command prints a report only when `report.RulesRun > 0`, and then returns the service error unchanged.
No report means stdout stays empty.

Text output (example for `lint_l0_01_unreachable.yaml`). One line per finding has the form
`<severity> <rule_id> <path>: <message>`.
```
Lint spec.yaml: FAIL · 2 errors · 1 warning · 2 rules
error L0-01 nodes[6]: archive has no edges, so it is not connected to the workflow
error L0-02 nodes[6].in.row: input row of archive binds next_post, but next_post is not upstream of archive (no edge path)
warning L0-02 nodes[4].in.link: input link of publish binds draft.out.link, which DraftPost does not require; publish may receive no value
```
On stderr, through `internal/cli/execute.go:48-51`: `Error: lint found 2 errors in spec.yaml`. Exit code 6.
A passing run prints `Lint spec.yaml: PASS · 0 errors · 1 warning · 2 rules` and the warning lines, then exits 0.

JSON output (`--json`, from `json.MarshalIndent(dto, "", "  ")`):
```json
{
  "spec_path": "spec.yaml",
  "passed": false,
  "rules_run": 2,
  "error_count": 2,
  "warning_count": 1,
  "findings": [
    { "rule_id": "L0-01", "severity": "error", "node_id": "archive", "path": "nodes[6]",
      "message": "archive has no edges, so it is not connected to the workflow" }
  ]
}
```

```go
// internal/dtos/lint_dto.go
type LintReportDTO struct {
    SpecPath     string           `json:"spec_path"`
    Passed       bool             `json:"passed"`
    RulesRun     int              `json:"rules_run"`
    ErrorCount   int              `json:"error_count"`
    WarningCount int              `json:"warning_count"`
    Findings     []LintFindingDTO `json:"findings"` // never nil: [] when empty
}
type LintFindingDTO struct { RuleID, Severity, NodeID, Path, Message string } // json: rule_id severity node_id path message
// internal/mappers/lint_mapper.go
func ToLintReportDTO(report models.LintReport) dtos.LintReportDTO
```

```go
// internal/testutil/lint_fakes.go  (models only, so lintrules tests cannot hit an import cycle)
func LintLinearSpec() *models.WorkflowSpec  // read_rows(action, out Row) → draft(llm, in row: read_rows.out, out Draft) → publish(action, in text: draft.out.text)
func LintMapLoopSpec() *models.WorkflowSpec // read_rows → each_row(map) → draft → each_row: a cycle through a map node
// Fixture YAML comes from S05's helpers: testutil.SpecTestdata(t, name), testutil.NewMemoryStoreWithSpec(t, name, path),
// testutil.UnreadableSpecFileStore (S05-workflow-spec.md §4.6). S12 adds no file helper of its own.
```

**Expected results on S05's test data** (`internal/testutil/testdata/specs/`, PRD §17 M0):

| file | errors | warnings |
|---|---|---|
| `x_posting_valid.yaml` | none, so it passes | L0-02 `publish` `nodes[4].in.link` (DraftPost requires only `text`) |
| `lint_l0_01_cycle.yaml` | L0-01 `edges` "no node can start…"; L0-01 `edges` cycle `approve, draft, guard, next_post, publish, record` | the same link warning |
| `lint_l0_01_unreachable.yaml` | L0-01 `archive` `nodes[6]` has no edges; L0-02 `archive` `nodes[6].in.row` not upstream | the same link warning |
| `lint_l0_02_binding_not_upstream.yaml` | L0-02 `draft` `nodes[1].in.row` (publish is not upstream of draft) | the same link warning |
| `lint_l0_02_unknown_field.yaml` | L0-02 `publish` `nodes[4].in.text` (DraftPost has no field body) | the same link warning |
| `broken_bindings.yaml` | L0-02 `draft` `nodes[1].in.row` unknown node ghost; L0-02 `publish` `nodes[4].in.text` shape (`draft.text`) | the same link warning |

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/lint.go | new | model | `LintFinding`, `LintReport`, severity constants | internal/models/project_state.go |
| 2 | internal/apperrors/lint_errors.go | new | errors | the five lint errors | internal/apperrors/project_errors.go |
| 3 | internal/testutil/lint_fakes.go | new | test helper | Go spec builders (YAML fixtures come from S05's `SpecTestdata`) | internal/testutil/testutil.go |
| 4 | internal/services/lintrules/rule.go | new | rules | `Rule`, `LintInput`, `DisplayName` | — |
| 5 | internal/services/lintrules/rule_graph.go | new | rules | `specGraph`, `buildSpecGraph`, `reachableFrom` | — |
| 6 | internal/services/lintrules/dag_rule.go | new | rules | L0-01 (structure → triggers → entry/reachability → cycles), each check its own function | — |
| 7 | internal/services/lintrules/bindings_rule.go | new | rules | L0-02 (`checkBinding`, `walkSchemaFields`) | — |
| 8 | internal/services/spec_lint_service_guards.go | new | service | path and rules guards | internal/services/project_service_guards.go |
| 9 | internal/services/spec_lint_service_inputs.go | new | service | loading + `classifyLintLoadError` | internal/services/project_service.go:59-61 (log + typed error) |
| 10 | internal/services/spec_lint_service_report.go | new | service | run, normalise, sort, count | — |
| 11 | internal/services/spec_lint_service.go | new | service | interface, constructor, `LintSpec` | internal/services/project_service.go |
| 12 | internal/dtos/lint_dto.go | new | dto | `LintReportDTO`, `LintFindingDTO` | internal/dtos/project_status_dto.go |
| 13 | internal/mappers/lint_mapper.go | new | mapper | `ToLintReportDTO` | internal/mappers/project_mapper.go |
| 14 | internal/cli/lint_command.go | new | cli | `newLintCommand`, `printLintReportText`, `printLintReportJSON` | internal/cli/init_command.go (constructor takes the service, D05 in decisions.md) |
| 15 | tests (see §7) | new | tests | rule, service, mapper and command tests | internal/services/project_service_test.go |
| 16 | docs/features/002-forge-v1/built/S12-lint-engine-graph-rules.md | new | docs | what was built | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | spec with zero nodes | one L0-01 error `nodes` "the spec has no nodes"; no other L0-01 findings |
| E02 | repository returns a nil spec and no error | `ErrLoadingLintInput` (exit 1, "no data returned"); logged |
| E03 | two `trigger` nodes `t1`, `t2`; top-level `trigger.type` blank | one error on `t2`; one error at path `trigger` |
| E04 | two entry nodes `read_a`, `read_b` that both feed `merge` (with or without a `trigger` node in front) | no finding: the trigger may feed several entry nodes |
| E05 | self-loop `a→a` on a non-map node | cycle error naming `a`. The self-loop counts as an incoming edge, so `a` is not an entry node |
| E06 | cycle `a→b→a` with downstream node `c` (`b→c`) | cycle error names `a, b` only |
| E07 | loop `each_row→draft→each_row` where `each_row` is `map` | no cycle finding |
| E08 | map loop plus an inner cycle `draft↔check` that skips the map | one cycle error naming `check, draft` |
| E09 | edge `[draft, ghost]`; edge `["", draft]` | error at `edges[k]` for each; the edge is ignored by later checks |
| E10 | duplicate node id `draft` at nodes[1] and nodes[3] | error at `nodes[3]`; graph uses nodes[1] |
| E11 | binding `""`, `draft.text`, `draft.out.`, `.out`, `draft.output` | L0-02 errors (not bound / shape) |
| E12 | binding to downstream node (`draft.in.row = publish.out`) | L0-02 "not upstream" |
| E13 | binding to itself | L0-02 "binds its own output" |
| E14 | producer without `out`, or `out.schema: Missing` | L0-02 "declares no output schema" / "not in schemas" |
| E15 | `rows.out.items.title` where `rows` schema is an array | L0-02 "cannot select items inside an array" |
| E16 | final field schema with empty `type` | L0-02 "has no declared type" |
| E17 | optional field (`draft.out.link`) | warning; `Passed` stays true; exit 0 |
| E18 | `--file ../outside.yaml`, `--file /etc/x.yaml`, `--file "  "`, `--file "a\x00b"` | exit 2, `Error: file: …`, stdout empty, nothing read |
| E19 | `--file ./variants/a/spec.yaml` | linted as `variants/a/spec.yaml` |
| E20 | spec file missing | exit 3, `Error: no workflow spec at spec.yaml`, stdout empty |
| E21 | spec YAML malformed | exit 2 (`ErrLintInputMalformed`, artifact = spec path); intent malformed → exit 2 (artifact `intent.yaml`) |
| E22 | `claims.jsonl` corrupt | S06's `ErrResearchFileCorrupt` returned unchanged (its own exit code) |
| E23 | storage read fails (FailingFileStore) for spec, intent or claims | exit 1 `ErrLoadingLintInput`, cause kept (`errors.Unwrap`) |
| E24 | intent or claims missing | lint runs; `Intent` nil, `Claims` empty |
| E25 | rule returns severity `fatal` or `""` | counted as `error`; report fails |
| E26 | node id with ESC byte or newline | message shows it quoted (`"a\x1bb"`); no raw control bytes in output |
| E27 | `In` map iteration order | findings identical across 50 runs |
| E28 | binding `next_post.out` (whole output) | needs the schema to exist; no field walk; no warning |
| E29 | lint the same spec twice | `reflect.DeepEqual` reports and byte-equal printed output |

## 7. Test plan (TDD order)
Rule tests use package `lintrules_test` and import `internal/testutil` (models only). Service tests use real S05, S04
and S06 repositories. The `.forge` store comes from `testutil.NewMemoryStoreWithSpec(t, name, "spec.yaml")` and is shared by all three
repositories (intent and claims files are written into it when a row needs them), and read failures use `testutil.UnreadableSpecFileStore` (S05 §4.6).
They use `testutil.FixedClock()`, `testutil.DiscardLogger()`, `testutil.FailingFileStore`, and a `fakeLintRule` defined in
the test file. Command tests use `runCommandForTest` (S02) with a `fakeSpecLintService` in the test file.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R19 | unit | TestDisplayNameQuotesAnythingThatIsNotASimpleName | internal/services/lintrules/rule_test.go | `draft`, `draft.out.link`, `DraftPost`, `L0-01` plain; `a b`, `a\x1bb`, `é`, `""` quoted |
| T02 | R10, R12, R13 | unit | TestDAGRuleAcceptsAValidLinearSpecAndAMapLoop | internal/services/lintrules/dag_rule_test.go | no findings; E07 |
| T03 | R10 | unit | TestDAGRuleReportsStructuralGraphProblems | internal/services/lintrules/dag_rule_test.go | E01, E09, E10, blank id; path and message |
| T04 | R11 | unit | TestDAGRuleChecksTheTriggerBlockAndTriggerNodes | internal/services/lintrules/dag_rule_test.go | E03, trigger node with an incoming edge, optional trigger node |
| T05 | R12 | unit | TestDAGRuleReportsDeadAndUnreachableNodes | internal/services/lintrules/dag_rule_test.go | isolated node, island cycle, no entry node, E04 passes, single-node spec passes |
| T06 | R13 | unit | TestDAGRuleReportsCyclesThatSkipMapNodes | internal/services/lintrules/dag_rule_test.go | E05, E06, E08 |
| T07 | R14, R15, R16 | unit | TestBindingsRuleAcceptsBoundTypedRequiredFields | internal/services/lintrules/bindings_rule_test.go | linear spec, E28, nested object field |
| T08 | R14 | unit | TestBindingsRuleRejectsBlankMalformedUnknownAndSelfBindings | internal/services/lintrules/bindings_rule_test.go | E11, E13, unknown node |
| T09 | R15 | unit | TestBindingsRuleRejectsProducersThatAreNotUpstream | internal/services/lintrules/bindings_rule_test.go | E12, producer with no edges at all |
| T10 | R16 | unit | TestBindingsRuleRejectsMissingSchemasFieldsAndTypes | internal/services/lintrules/bindings_rule_test.go | E14, E15, E16, non-object, one error per binding |
| T11 | R17 | unit | TestBindingsRuleWarnsWhenABoundFieldIsOptional | internal/services/lintrules/bindings_rule_test.go | E17, warning severity |
| T12 | R18 | unit | TestGraphRulesNeverPanicOnPartialSpecs | internal/services/lintrules/rule_test.go | nil spec, nil `In`, nil `Schemas`, nil `Properties`, nil `Items`, for both rules |
| T13 | R18 | unit | TestGraphRulesReturnTheSameFindingsEveryRun | internal/services/lintrules/rule_test.go | E27 (50 runs, several inputs) |
| T14 | R03 | unit | TestLintSpecWithNoRulesOrDuplicateRuleIDsReturnsMisconfigured | internal/services/spec_lint_service_test.go | exit 1, report has `Passed` false, nothing loaded |
| T15 | R04 | unit | TestLintSpecRejectsPathsOutsideTheProject | internal/services/spec_lint_service_test.go | E18, E19 (cleaned path reaches the repository) |
| T16 | R05 | unit | TestLintSpecWithoutASpecFileReturnsNotFound | internal/services/spec_lint_service_test.go | E20, exit 3; a store whose existence check fails gives `ErrLoadingLintInput` (exit 1), not exit 3 |
| T17 | R06 | unit | TestLintSpecClassifiesLoadFailures | internal/services/spec_lint_service_test.go | E02, E21, E22, E23: exit code, artifact, `errors.Unwrap` |
| T18 | R07, R08 | unit | TestLintSpecBuildsTheRuleInputFromTheProject | internal/services/spec_lint_service_test.go | capturing rule sees FixedTime, intent, claims, empty TestIndex, CostKnown false; E24 |
| T19 | R01, R09 | unit | TestLintSpecRunsRulesInIDOrderAndSortsFindings | internal/services/spec_lint_service_test.go | rules given as L0-02, L0-01; sorted findings; `RulesRun` 2; E25; blank RuleID filled |
| T20 | R02 | unit | TestLintSpecWithOnlyWarningsPasses | internal/services/spec_lint_service_test.go | `Passed` true, nil error |
| T21 | R02 | unit | TestLintSpecWithAnErrorFindingReturnsReportAndLintFailed | internal/services/spec_lint_service_test.go | report filled and `ErrLintFailed` exit 6, `ErrorCount` |
| T22 | R01, R02, R12, R13, R15, R16, R17 | unit | TestLintSpecOnTheXPostingExamplesPassesAndFailsCorrectly | internal/services/spec_lint_service_test.go | the §4 fixture table, with real lint rules (PRD §17 M0) |
| T23 | R18 | unit | TestLintSpecTwiceGivesIdenticalReports | internal/services/spec_lint_service_test.go | E29 |
| T24 | R20 | unit | TestToLintReportDTOCountsErrorsAndWarnings | internal/mappers/lint_mapper_test.go | counts, fields, empty findings → `[]` in JSON |
| T25 | R20 | command | TestLintCommandPrintsAPassingReportAndExitsZero | internal/cli/lint_command_test.go | header line, warning line, exit 0, default `--file spec.yaml` |
| T26 | R20 | command | TestLintCommandWithErrorFindingsPrintsReportAndExitsSix | internal/cli/lint_command_test.go | §4 text example, `Error: lint found 2 errors…` on stderr, exit 6 |
| T27 | R20 | command | TestLintCommandJSONOutputMatchesTheReport | internal/cli/lint_command_test.go | stdout parses into `LintReportDTO`, exit 6 and 0 cases |
| T28 | R20 | command | TestLintCommandPassesTheFileFlagToTheService | internal/cli/lint_command_test.go | `--file variants/a/spec.yaml` reaches the fake |
| T29 | R20 | command | TestLintCommandWithoutAReportPrintsOnlyTheError | internal/cli/lint_command_test.go | fake returns exit 2, 3 and 1 errors with an empty report → stdout empty |
| T30 | R20 | e2e (handed to wire-wave-2) | TestUserCanLintTheXPostingSpec | tests/e2e/wave_02_e2e_test.go | copy `x_posting_valid.yaml` to `<FORGE_DIR>/spec.yaml` (`<tmp>/.forge/spec.yaml`); `forge lint` exits 0 and prints `PASS` |
| T31 | R20 | e2e (handed to wire-wave-2) | TestLintOfACyclicSpecExitsWithCheckFailed | tests/e2e/wave_02_e2e_test.go | `lint_l0_01_cycle.yaml` → exit 6, `--json` parses, stderr has one `Error:` line |
| T32 | R05 | e2e (handed to wire-wave-2) | TestLintWithoutASpecExitsNotFound | tests/e2e/wave_02_e2e_test.go | empty project → exit 3, stdout empty |

## 8. Out of scope
- Rules L0-03…L0-07 and L0-09 (S23) and L0-08 (S22). They implement `lintrules.Rule` and are added to the rule list
  by their wire-wave spec. They do not change S12 files.
- Filling `ProjectedMonthlyCostUSD`, `CostKnown` and `TestIndex`. Later specs add that to the input building, or compute
  it inside their own rule.
- S05 structural validation (`forge spec validate`). Lint does not run it again. The verify ladder (S54) runs both.
- Writing `variants/<x>/lint.json` (S38 calls `LintSpec` and saves the report itself).
- **Wiring for wire-wave-2 (S20):** in `app.go`, build `services.NewSpecLintService(specRepository, intentRepository, researchRepository` (all on the
  `.forge` store)`, []lintrules.Rule{lintrules.NewDAGRule(),
  lintrules.NewBindingsRule()}, time.Now, logger)` and expose it as `App.SpecLintService`. In `root_command.go`, register
  `newLintCommand(application.SpecLintService)`. Add T30–T32 to `tests/e2e/wave_02_e2e_test.go`.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | File names of S05's test data | Resolved by S05 §4.6: `x_posting_valid.yaml`, `lint_l0_01_cycle.yaml`, `lint_l0_01_unreachable.yaml`, `lint_l0_02_binding_not_upstream.yaml`, `lint_l0_02_unknown_field.yaml`, `broken_bindings.yaml`, loaded with `testutil.SpecTestdata`. |
| Q02 | Field names inside `NodeOutput` and `JSONSchemaSubset`, and the spec decode error type | Resolved by S05 §4.1/§4.2: `NodeOutput.Schema`; `JSONSchemaSubset{Type, Properties, Required, Items, …}`; `*repositories.SpecDecodeError`. `$ref` does not exist in the subset. |
| Q03 | Graph root: a `trigger` node or the top-level `trigger` block? | The top-level block feeds every node with no incoming edge. A `trigger` node is optional, and there is at most one (D03). |
| Q04 | PRD §10.1 says "map and loop nodes" | There is no `loop` kind in 06-contracts, so only `map` may close a cycle (D04). |
| Q05 | "Types match across each edge" when consumers declare no input types | L0-02 checks that the field exists, is typed, is required, and flows along edges (D05). A later spec may add consumer input schemas. |
| Q06 | Who fills cost and test-index fields of `LintInput` | S12 leaves `CostKnown` false and `TestIndex` empty (R08). Rules that need them must fail closed on the zero values. |
| Q07 | Base folder of `--file` | The Forge folder `FORGE_DIR` (D11, 06-contracts §2). |
| Q08 | No `requests/` file in Owns | The path check is a service guard (D10). |
| Q09 | Should a binding to `trigger.out…` (a top-level trigger output) be allowed? | No. `trigger` is not a node id in the spec, so this is "unknown node" (fail closed). |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/services/lintrules/... ./internal/services/... ./internal/mappers/... ./internal/cli/...
go test -count=50 -run 'TestGraphRulesReturnTheSameFindingsEveryRun' ./internal/services/lintrules/...
make verify
```

## 11. Research notes
- Warnings never fail; loading problems never use the "check failed" code; `--json` prints the same report → research.md #1 (D07).
- Deterministic Kahn's algorithm plus a peel pass, so only nodes on cycles are blamed → research.md #2 (D04).
- Optional producer field → warning; no full schema-subset check without consumer schemas → research.md #3 (D05, D06).
- See `.work/S12/research.md`.
