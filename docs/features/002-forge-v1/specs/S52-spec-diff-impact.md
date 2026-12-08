# S52 · Spec diff, impact analysis and re-verify plan

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 6 · **Depends on:** S05
- **Requirements covered:** REQ-C07
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §8.2 (00-prd.md:487–539) says every change to a deployed workflow goes through one path: diff the spec, work out
which nodes the change affects, re-verify only what needs it, and pick the version bump and whether the user must accept
again. §8.3 (line 555) gives the semver meaning: major = a new external effect or an autonomy change, minor = logic,
prompt or model changes, patch = config tuning. Nothing in Forge compares two specs today. The code has only the
`project` domain (06-context.md "Reference domain"), and S05 gives the spec model and two fixtures meant for this spec:
`x_posting_valid.yaml` and `x_posting_v2_linkedin.yaml` (specs/S05-workflow-spec.md:283–287). The verify ladder (S54),
the version store (S56), the update flow (S63) and claim re-checks (S65) all need one deterministic answer to "what
changed, what does it touch, what must run again".

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `Diff(old, new)` gets two specs THE SYSTEM SHALL return a `SpecDiff` listing added nodes, removed nodes, changed nodes with every changed field path of §4.3, added and removed edges, changed schemas, spec-level field changes, prompt changes, model changes and connector changes. |
| R02 | WHEN the two specs differ only in node order, edge order, duplicate edges, or the order inside `secrets`, `tools`, `data_egress`, `covers` or any schema `required` list (at any depth, including `properties` and `items`) THE SYSTEM SHALL report no change. Equal specs SHALL give `SpecDiffIsEmpty(diff) == true`. |
| R03 | WHEN a node id exists only in the new spec THE SYSTEM SHALL list it in `AddedNodes` with its kind and effects, and WHEN it exists only in the old spec it SHALL list it in `RemovedNodes`. A renamed node SHALL appear as one removal and one addition. |
| R04 | WHEN a node's `prompt` changes THE SYSTEM SHALL add a `PromptChange` with old and new path and version, where the version is the integer after the last `@` (0 when there is none or it is not a whole number). |
| R05 | WHEN a node's `model` changes THE SYSTEM SHALL add a `ModelChange`. WHEN a node's `uses` changes THE SYSTEM SHALL add a `ConnectorChange` with old and new connector names (the text between `mcp:` and `/`, else the whole value). |
| R06 | WHEN `old` is nil THE SYSTEM SHALL treat it as a spec with no nodes, no edges and an empty trigger (every node of `new` is added). WHEN `new` is nil it SHALL treat `new` the same way. |
| R07 | WHEN `Impact(diff, spec)` runs THE SYSTEM SHALL mark as changed: every node with a field change, every added node, every node of `spec` that had an edge from a removed node, the `to` node of every added or removed edge whose ends are both neither added nor removed, every node whose `out.schema` names a changed schema, and every node whose `rate_limit` is `research://claims/<id>` for an id in `diff.ChangedClaims`. Each changed node SHALL carry its reasons. |
| R08 | WHEN `Impact` runs THE SYSTEM SHALL mark as downstream every node of `spec` reachable from a changed node along edges or along `in` bindings (`<node>.out…` makes the binding node a successor of `<node>`), excluding changed nodes, with a visited set so cycles end. |
| R09 | WHEN `Impact` returns THE SYSTEM SHALL give `ImpactedNodes` = changed ∪ downstream in `spec` node order, `ImpactedEdges` = the edges of `spec` with either end impacted in `spec` edge order, `RemovedNodes` from the diff, and a summary (id, kind, effects) of every node of `spec`. |
| R10 | WHEN `PlanReverify(diff, impact)` runs on a non-empty diff THE SYSTEM SHALL classify every change into the classes of §4.4 using the field table of §4.3, and return one `ChangeFinding` per change (class, node id, path, detail). |
| R11 | WHEN the plan has any finding THE SYSTEM SHALL plan L0, L3 and L4 as `full`, plan L1 as `scoped` with the impacted nodes (or `skip` when there are none) and L2 as `scoped` with the impacted edges (or `skip` when there are none), and add the extra checks `regression_tests`, `shadow_run` and `canary`. |
| R12 | WHEN a `model_swap` finding exists THE SYSTEM SHALL add every `llm` and `agent` node of the spec to the L1 nodes. WHEN a `new_external_effect` or `autonomy_change` finding exists THE SYSTEM SHALL plan every layer as `full` (L1 with every node, L2 with every edge). |
| R13 | WHEN a class has an extra check in §4.4 (`trigger_fake_clock_tests` for a trigger field, `compare_with_previous_scores` for `prompt_change`, `live_read_probe` for `connector_change`, `re_research_claims` for `stale_claim`) THE SYSTEM SHALL add it once, and SHALL list in `ClaimsToRecheck` every id from `diff.ChangedClaims` and from changed `rate_limit` values (old and new), sorted. |
| R14 | WHEN the plan is built THE SYSTEM SHALL set `Bump` to the largest bump of its classes (major > minor > patch) and `Reaccept` to the strongest re-accept rule (always > if_limit_tightened > if_outputs_change > never), per §4.4. |
| R15 | WHEN the diff is empty THE SYSTEM SHALL return `NoChanges: true`, every layer `skip`, `Bump: none`, `Reaccept: never`, and no findings or extra checks. |
| R16 | WHEN the caller has set `diff.AutonomyChange` THE SYSTEM SHALL add one `autonomy_change` finding with path `autonomy` and detail `<old> → <new>`. WHEN the caller has set `diff.ChangedClaims` THE SYSTEM SHALL add one `stale_claim` finding per claim id. |
| R17 | WHEN `NextVersion(current, bump)` gets a version `vMAJOR.MINOR.PATCH` (no leading zeros, each part ≤ 999999) THE SYSTEM SHALL return the next version by semver rules: `major` → `v(M+1).0.0`, `minor` → `vM.(m+1).0`, `patch` → `vM.m.(p+1)`, `none` → the same version. |
| R18 | IF `current` is not of that form (missing `v`, two parts, leading zero, a pre-release or build suffix, a part over 999999) or `bump` is not `none`, `patch`, `minor` or `major` THEN `NextVersion` SHALL return `ErrInvalidInput` (exit 2) with field `version` or `bump`. |
| R19 | WHEN any function of this spec runs on the same inputs THE SYSTEM SHALL return the same output: every list in a fixed order (nodes in spec order, removed nodes in old-spec order, edges in spec order, field paths in §4.3 order, findings by class order then node order then path), and it SHALL not change its inputs. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Impact = changed nodes plus everything downstream; over-select rather than under-select. | PRD §8.2 line 516 ("orange dots are nodes the diff touched … amber dots are their downstream nodes"); research.md #1 (dbt `state:modified+`) |
| D02 | L0, L3 and L4 always run in full on any change; L1 and L2 are scoped to impacted nodes and edges. | PRD §8.2 line 516 ("Only these get L1/L2 re-runs. L0, L3 and L4 always run in full"); SPEC-NOTES S52 |
| D03 | Classes, bumps, re-accept rules and extra checks come from the PRD §8.2 table rows, one class per row, plus `logic_change` for "logic" changes from §8.3. | PRD §8.2 lines 532–538; §8.3 line 555 |
| D04 | Shadow run, canary and regression tests are in every non-empty plan, because §8.2 sends every change through the same path. | PRD §8.2 line 488 ("All three go through the same path … shadow … promotes it only after a canary period"), diagram lines 502–504 ("L3+L4 full · regressions"); Q01 |
| D05 | An edge change marks its `to` node as changed only when neither end is added or removed; added nodes and successors of removed nodes are covered by their own rules. This reproduces the PRD example (only `draft` and `publish_linkedin` are "touched"). | PRD §8.2 line 516 and the diff at lines 518–531 |
| D06 | Autonomy and claim values are not in the spec. The caller (S63, S65) sets `SpecDiff.AutonomyChange` and `SpecDiff.ChangedClaims` before `Impact`/`PlanReverify`. | PRD §8.2 table rows "autonomy change", "stale research claim"; 06-contracts §5 S04 (`Autonomy` is an intent field) |
| D07 | Removing a `human` node (or changing its kind away from `human`) is an `autonomy_change` (major): it removes a gate the autonomy level relies on. | PRD §14 lines 807–811; S23 D04 (any human node on the path is the gate); Q02 |
| D08 | A `uses` change on a node whose new effects are `external_write`, an effect that becomes `external_write`, and an added `external_write` node are `new_external_effect` (major). | PRD §8.3 line 555 ("major means a new external effect"); §8.2 row "New node with an external effect" |
| D09 | A stale claim is a `minor` bump with re-accept `if_limit_tightened`. | PRD §8.2 row ("patch or minor"; "If a limit tightened"); fail closed picks the larger bump; Q03 |
| D10 | Specs are compared field by field from a fixed, hand-written field list; values are compared as JSON text (`encoding/json`, map keys sorted) with set-like lists sorted first. No reflection in Forge code. | .claude/rules/simple-code.md (no reflection); research.md #1 (per-kind sub-selectors) |
| D11 | Versions are `vMAJOR.MINOR.PATCH` with semver reset rules; pre-release and build suffixes are refused. | 06-contracts §8; research.md #2 (semver.org rules 7, 8; "v" is a prefix) |
| D12 | The service is pure: no repository, no logger, no clock, no typed errors of its own (it owns no `apperrors` file); `NextVersion` reuses `ErrInvalidInput`. | 08-workflow.md:75 (Owns); internal/apperrors/validation_errors.go:6 |
| D13 | `SpecDiff` is S52's own model; S38 keeps its `VariantDiff`. | specs/S38-design-variants.md D07 |

## 4. Contracts

### 4.1 Service (`internal/services/spec_diff_service.go`)
```go
// SpecDiffService compares two workflow specs and plans what to verify again.
type SpecDiffService interface {
    Diff(oldSpec, newSpec *models.WorkflowSpec) models.SpecDiff
    Impact(diff models.SpecDiff, spec *models.WorkflowSpec) models.ImpactAnalysis
    PlanReverify(diff models.SpecDiff, impact models.ImpactAnalysis) models.ReverifyPlan
    NextVersion(currentVersion string, bump string) (string, error)
}
func NewSpecDiffService() SpecDiffService
```
These are the exact signatures later specs must use: S56's one-method port is `Diff(oldSpec *models.WorkflowSpec, newSpec
*models.WorkflowSpec) models.SpecDiff` (pointer arguments, value result, no error; nil means an empty spec, R06). S54, S63
and S65 call `Impact` and `PlanReverify` with values, not pointers. `NextVersion` is the one place that applies a semver
bump to a version string; other specs reuse it instead of writing their own bump rules.
`Impact` and `PlanReverify` live in `impact_analysis.go` and `reverify_planner.go` as methods of the same unexported
`specDiffService`. Helpers (each ≤ 40 lines): `nodeFieldValues(node models.SpecNode) []fieldValue`,
`specFieldValues(spec *models.WorkflowSpec) []fieldValue`, `jsonText(value any) string`, `sortedCopy(values []string) []string`,
`edgeKey(edge [2]string) string`, `promptPathAndVersion(prompt string) (string, int)`, `connectorName(uses string) string`,
`successorsByNode(spec) map[string][]string`, `classifyNodeField(path string, change models.NodeChange) string`,
`strongestBump`, `strongestReaccept`.

### 4.2 Model (`internal/models/spec_diff.go`)
```go
const CurrentSpecDiffSchemaVersion = 1

// NodeSummary is what the planner needs to know about one node.
type NodeSummary struct {
    ID      string `json:"id"`
    Kind    string `json:"kind"`
    Effects string `json:"effects"` // "none" when blank
}
// FieldChange is one changed field; Old/New are JSON text, "" when absent.
type FieldChange struct {
    Path string `json:"path"` // §4.3 path, e.g. "prompt", "trigger.cron", "schemas.PostRow"
    Old  string `json:"old"`
    New  string `json:"new"`
}
type NodeChange struct {
    NodeID     string        `json:"node_id"`
    OldKind    string        `json:"old_kind"`
    NewKind    string        `json:"new_kind"`
    OldEffects string        `json:"old_effects"`
    NewEffects string        `json:"new_effects"`
    Fields     []FieldChange `json:"fields"`
}
type PromptChange struct {
    NodeID     string `json:"node_id"`
    OldPath    string `json:"old_path"`
    NewPath    string `json:"new_path"`
    OldVersion int    `json:"old_version"`
    NewVersion int    `json:"new_version"`
}
type ModelChange struct {
    NodeID string `json:"node_id"`
    Old    string `json:"old"`
    New    string `json:"new"`
}
type ConnectorChange struct {
    NodeID       string `json:"node_id"`
    OldUses      string `json:"old_uses"`
    NewUses      string `json:"new_uses"`
    OldConnector string `json:"old_connector"`
    NewConnector string `json:"new_connector"`
}
type ValueChange struct {
    Old string `json:"old"`
    New string `json:"new"`
}
type SpecDiff struct {
    SchemaVersion    int               `json:"schema_version"`
    AddedNodes       []NodeSummary     `json:"added_nodes"`
    RemovedNodes     []NodeSummary     `json:"removed_nodes"`
    ChangedNodes     []NodeChange      `json:"changed_nodes"`
    AddedEdges       [][2]string       `json:"added_edges"`
    RemovedEdges     [][2]string       `json:"removed_edges"`
    ChangedSchemas   []string          `json:"changed_schemas"`   // added, removed or changed, sorted
    SpecChanges      []FieldChange     `json:"spec_changes"`
    PromptChanges    []PromptChange    `json:"prompt_changes"`
    ModelChanges     []ModelChange     `json:"model_changes"`
    ConnectorChanges []ConnectorChange `json:"connector_changes"`
    AutonomyChange   *ValueChange      `json:"autonomy_change,omitempty"` // set by the caller (S63)
    ChangedClaims    []string          `json:"changed_claims,omitempty"`  // set by the caller (S63, S65)
}
```
Every list is non-nil (`[]` in JSON) so callers can range without checks. The model has no methods (AGENTS.md §3:
models hold no logic); the emptiness check is a service function:
```go
// internal/services/spec_diff_service.go
// SpecDiffIsEmpty reports whether nothing changed, caller-set AutonomyChange and ChangedClaims included.
func SpecDiffIsEmpty(diff models.SpecDiff) bool
// ChangeClassOrder returns the eight classes, most severe first (the order of the models consts).
func ChangeClassOrder() []string
```

```go
type ChangedNode struct {
    NodeID  string   `json:"node_id"`
    Reasons []string `json:"reasons"` // e.g. "prompt", "added", "input from removed node draft"
}
type ImpactAnalysis struct {
    ChangedNodes    []ChangedNode `json:"changed_nodes"`    // spec order
    DownstreamNodes []string      `json:"downstream_nodes"` // spec order
    ImpactedNodes   []string      `json:"impacted_nodes"`   // changed ∪ downstream, spec order
    ImpactedEdges   [][2]string   `json:"impacted_edges"`   // spec edge order
    RemovedNodes    []NodeSummary `json:"removed_nodes"`
    SpecNodes       []NodeSummary `json:"spec_nodes"`       // every node of the spec, spec order
    SpecEdges       [][2]string   `json:"spec_edges"`       // every edge, spec order, duplicates dropped
}

const (
    ChangeClassAutonomy       = "autonomy_change"
    ChangeClassExternalEffect = "new_external_effect"
    ChangeClassModelSwap      = "model_swap"
    ChangeClassPrompt         = "prompt_change"
    ChangeClassConnector      = "connector_change"
    ChangeClassStaleClaim     = "stale_claim"
    ChangeClassLogic          = "logic_change"
    ChangeClassConfigTuning   = "config_tuning"
)
const ( VersionBumpNone = "none"; VersionBumpPatch = "patch"; VersionBumpMinor = "minor"; VersionBumpMajor = "major" )
const ( ReacceptNever = "never"; ReacceptIfOutputsChange = "if_outputs_change"; ReacceptIfLimitTightened = "if_limit_tightened"; ReacceptAlways = "always" )
const ( LayerScopeFull = "full"; LayerScopeScoped = "scoped"; LayerScopeSkip = "skip" )
const (
    ExtraCheckRegressionTests        = "regression_tests"
    ExtraCheckShadowRun              = "shadow_run"
    ExtraCheckCanary                 = "canary"
    ExtraCheckTriggerFakeClockTests  = "trigger_fake_clock_tests"
    ExtraCheckCompareWithPrevious    = "compare_with_previous_scores"
    ExtraCheckLiveReadProbe          = "live_read_probe"
    ExtraCheckReResearchClaims       = "re_research_claims"
)
type ChangeFinding struct {
    Class  string `json:"class"`
    NodeID string `json:"node_id,omitempty"` // "" for spec-level changes
    Path   string `json:"path"`              // §4.3 path, "added", "removed", "edge", "autonomy", "claim"
    Detail string `json:"detail"`            // e.g. "prompts/draft.md@3 → prompts/draft.md@4"
}
type LayerPlan struct {
    Layer   string      `json:"layer"` // L0 L1 L2 L3 L4
    Scope   string      `json:"scope"`
    NodeIDs []string    `json:"node_ids"` // L1 only, spec order
    Edges   [][2]string `json:"edges"`    // L2 only, spec edge order
}
type ReverifyPlan struct {
    SchemaVersion   int             `json:"schema_version"`
    NoChanges       bool            `json:"no_changes"`
    Findings        []ChangeFinding `json:"findings"`
    Classes         []string        `json:"classes"` // distinct classes, ChangeClassOrder
    Bump            string          `json:"bump"`
    Reaccept        string          `json:"reaccept"`
    Layers          []LayerPlan     `json:"layers"` // always 5 entries, L0..L4
    ExtraChecks     []string        `json:"extra_checks"` // order of the const block above
    ClaimsToRecheck []string        `json:"claims_to_recheck"`
}
```

### 4.3 Field paths and their class
Node fields, in this order (the order of `Fields` and of findings): 

| path | compared as | class |
|---|---|---|
| `kind` | text | `autonomy_change` when the old kind is `human`, else `logic_change` |
| `uses` | text | `new_external_effect` when the new effects are `external_write`, else `connector_change` |
| `effects` (blank = `none`) | text | `new_external_effect` when the new value is `external_write`, else `logic_change` |
| `model` | text | `model_swap` |
| `prompt` | text | `prompt_change` |
| `in` | JSON object | `logic_change` |
| `out` | JSON object | `logic_change` |
| `rules` | JSON list, order kept | `logic_change` |
| `on_fail` | text | `logic_change` |
| `human.when` | text | `logic_change` |
| `human.channel` · `human.timeout` | text | `config_tuning` |
| `idempotency_key` · `replay` | text | `logic_change` |
| `retry` | JSON object | `config_tuning` |
| `rate_limit` | text | `stale_claim` |
| `timeout` · `step_cap` | text / number | `config_tuning` |
| `tools` · `data_egress` · `covers` | sorted JSON list | `logic_change` |
| `verify` | JSON object (lists inside kept in order) | `config_tuning` |

Spec fields, in this order: `version`, `id`, `intent` (`logic_change`); `trigger.type` (`logic_change`); `trigger.cron`,
`trigger.every`, `trigger.tz` (`config_tuning`, extra `trigger_fake_clock_tests`); `secrets` (sorted, `config_tuning`);
`on_error` (`config_tuning`); `schemas.<Name>` for each added, removed or changed schema (`logic_change`; schema
`required` lists compared sorted). Added nodes: `new_external_effect` when effects are `external_write`, else
`logic_change`. Removed nodes: `autonomy_change` when kind is `human`, else `logic_change`. Each added or removed edge:
`logic_change`, path `edge`, detail `from → to`.

### 4.4 Classes
| class | bump | re-accept | L1 extra nodes | extra checks | PRD §8.2 row |
|---|---|---|---|---|---|
| `autonomy_change` | major | always | all (every layer full) | — | "New node with an external effect, or an autonomy change" |
| `new_external_effect` | major | always | all (every layer full) | — | same row |
| `model_swap` | minor | always | every `llm` and `agent` node | — | "Model swap" |
| `prompt_change` | minor | if_outputs_change | — | `compare_with_previous_scores` | "Prompt change in an llm node" |
| `connector_change` | minor | never | — | `live_read_probe` | "Connector version bump" |
| `stale_claim` | minor | if_limit_tightened | — | `re_research_claims` | "Stale research claim" |
| `logic_change` | minor | if_outputs_change | — | — | §8.3 "minor means logic … changes" |
| `config_tuning` | patch | never | — | `trigger_fake_clock_tests` (trigger paths only) | "Config tuning" |

Every non-empty plan also has `regression_tests`, `shadow_run`, `canary` (D04).

### 4.5 Worked example (PRD §8.2; S05 fixtures)
`Diff(x_posting_valid.yaml, x_posting_v2_linkedin.yaml)`:
```json
{"schema_version":1,
 "added_nodes":[{"id":"publish_linkedin","kind":"action","effects":"external_write"}],
 "removed_nodes":[],
 "changed_nodes":[{"node_id":"draft","old_kind":"llm","new_kind":"llm","old_effects":"none","new_effects":"none",
   "fields":[{"path":"prompt","old":"\"prompts/draft.md@3\"","new":"\"prompts/draft.md@4\""}]}],
 "added_edges":[["approve","publish_linkedin"],["publish_linkedin","record"]],
 "removed_edges":[], "changed_schemas":[], "spec_changes":[],
 "prompt_changes":[{"node_id":"draft","old_path":"prompts/draft.md","new_path":"prompts/draft.md","old_version":3,"new_version":4}],
 "model_changes":[], "connector_changes":[]}
```
`Impact`: changed `draft` (`prompt`), `publish_linkedin` (`added`); downstream `guard`, `approve`, `publish`, `record`;
`next_post` is not impacted. `PlanReverify`: classes `[new_external_effect, prompt_change, logic_change]`, bump `major`,
re-accept `always`, every layer `full`, extra checks `[regression_tests, shadow_run, canary, compare_with_previous_scores]`.
`NextVersion("v1.2.0", "major")` = `v2.0.0` (PRD §8.3 "v2.0 + LinkedIn").

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/spec_diff.go | new | model | §4.2 types and consts | internal/models/project_state.go |
| 2 | internal/services/spec_diff_service.go | new | service | interface, constructor, `Diff`, `NextVersion`, `SpecDiffIsEmpty`, `ChangeClassOrder` | internal/services/project_service.go |
| 3 | internal/services/spec_diff_service_fields.go | new | service | the §4.3 field lists and value helpers | — |
| 4 | internal/services/impact_analysis.go | new | service | `Impact`, successor map, reachability | — |
| 5 | internal/services/reverify_planner.go | new | service | `PlanReverify`, classification, layer plan | — |
| 6 | internal/services/reverify_planner_rules.go | new | service | the §4.4 table as data (class → bump, re-accept, extra check) | internal/requests/init_project_request.go (named constants) |
| 7 | internal/services/spec_diff_service_test.go | new | test | T01–T09, T21, T22 | internal/services/project_service_test.go |
| 8 | internal/services/impact_analysis_test.go | new | test | T10–T14 | internal/services/project_service_test.go |
| 9 | internal/services/reverify_planner_test.go | new | test | T15–T20, T23 | internal/services/project_service_test.go |
| 10 | docs/features/002-forge-v1/built/S52-spec-diff-impact.md | new | docs | what was built | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `x_posting_valid.yaml` vs `x_posting_valid_reordered.yaml` | empty diff; plan `NoChanges` |
| E02 | nodes listed in another order, edges reversed in the list, an edge listed twice | empty diff |
| E03 | `tools: [Read, Grep]` → `[Grep, Read]` | no change; `rules` reordered → `rules` change |
| E04 | node `draft` renamed `write_draft` | `draft` removed, `write_draft` added; successors of `draft` that remain are changed ("input from removed node draft") |
| E05 | prompt `prompts/draft.md` → `prompts/draft.md@2` | `PromptChange` versions 0 → 2 |
| E06 | prompt `p.md@x` | version 0, path `p.md@x` |
| E07 | `uses: mcp:x/create_post` → `mcp:x/create_thread` on an external_write node | `new_external_effect`, major |
| E08 | `uses` change on a read node | `connector_change`, `live_read_probe`, minor |
| E09 | effects `read` → `external_write` | `new_external_effect` |
| E10 | effects `external_write` → `none` | `logic_change`, minor |
| E11 | human node `approve` removed | `autonomy_change`, major, every layer full |
| E12 | only `trigger.cron` changed | `config_tuning`, patch, never; L1 and L2 `skip`; extras include `trigger_fake_clock_tests` |
| E13 | only `retry.max` of `publish` changed | `config_tuning`, patch; L1 scoped to `publish`, `record` (downstream) |
| E14 | schema `PostRow` changed | `ChangedSchemas [PostRow]`; nodes with `out.schema: PostRow` changed |
| E15 | `ChangedClaims [C7]` set, spec unchanged | `stale_claim` finding; `publish` (rate_limit C7) changed; `ClaimsToRecheck [C7]`; minor, if_limit_tightened |
| E16 | `AutonomyChange {L1, L2}` set, spec unchanged | `autonomy_change`, major, every layer full |
| E17 | `old` nil | every node added; plan as for added nodes |
| E18 | both nil | empty diff |
| E19 | `map` node closes a cycle | reachability ends; each node listed once |
| E20 | node `b` binds `a.out.text` with no edge `a → b`; `a` changed | `b` downstream |
| E21 | model change on an `action` node | `model_swap` (path `model`); L1 adds every llm and agent node |
| E22 | `NextVersion("v1.2.3", "minor")` | `v1.3.0`; `patch` → `v1.2.4`; `none` → `v1.2.3` |
| E23 | `NextVersion("1.2.3", …)`, `"v1.2"`, `"v01.2.3"`, `"v1.2.3-rc.1"`, `"v1000000.0.0"` | `ErrInvalidInput` field `version` |
| E24 | `NextVersion("v1.2.3", "huge")` | `ErrInvalidInput` field `bump` |
| E25 | caller passes the same spec value twice and then reads it | inputs unchanged (sorting works on copies) |

## 7. Test plan (TDD order)
Pure unit tests; specs come from S05 fixtures (`testutil.NewMemoryStoreWithSpec` + `repositories.NewSpecRepository(...).FindSpec`)
or are built in Go in the test file. Table-driven for 3+ cases. No fakes needed.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R03, R04 | unit | TestDiffOfThePRDLinkedInChangeMatchesTheWorkedExample | internal/services/spec_diff_service_test.go | §4.5 diff for the two S05 fixtures, field by field |
| T02 | R02 | unit | TestDiffIgnoresOrderOnlyChanges | internal/services/spec_diff_service_test.go | table: E01, E02, E03 (tools), secrets, data_egress, covers, schema `required`; `SpecDiffIsEmpty` true |
| T03 | R01 | unit | TestDiffListsEveryChangedNodeFieldInContractOrder | internal/services/spec_diff_service_test.go | table: one row per §4.3 node path; `rules` reorder is a change; old/new JSON text |
| T04 | R01 | unit | TestDiffListsSpecLevelAndSchemaChanges | internal/services/spec_diff_service_test.go | trigger paths, secrets, on_error, id/intent/version, schema added/removed/changed |
| T05 | R03 | unit | TestDiffTreatsARenameAsRemoveAndAdd | internal/services/spec_diff_service_test.go | E04 summaries carry kind and effects (`none` for blank) |
| T06 | R04 | unit | TestDiffParsesPromptVersions | internal/services/spec_diff_service_test.go | table: `@3→@4`, E05, E06, path change |
| T07 | R05 | unit | TestDiffRecordsModelAndConnectorChanges | internal/services/spec_diff_service_test.go | connector names from `mcp:<c>/<op>`; value without `mcp:` kept whole |
| T08 | R06 | unit | TestDiffTreatsNilSpecsAsEmpty | internal/services/spec_diff_service_test.go | E17, E18, new nil → all removed |
| T09 | R19 | unit | TestDiffDoesNotChangeItsInputs | internal/services/spec_diff_service_test.go | E25: deep-equal before/after; two calls give equal output |
| T10 | R07, R09 | unit | TestImpactOfThePRDChangeMarksChangedAndDownstreamNodes | internal/services/impact_analysis_test.go | §4.5: changed draft + publish_linkedin, downstream guard/approve/publish/record, next_post not impacted, impacted edges |
| T11 | R07 | unit | TestImpactMarksNodesForRemovedNodesEdgesSchemasAndClaims | internal/services/impact_analysis_test.go | table: E04, rewired edge (D05), E14, E15 with reasons |
| T12 | R08 | unit | TestImpactFollowsEdgesAndInputBindings | internal/services/impact_analysis_test.go | E20; transitive chain a→b→c |
| T13 | R08 | unit | TestImpactStopsOnCycles | internal/services/impact_analysis_test.go | E19 |
| T14 | R09, R19 | unit | TestImpactListsAreInSpecOrder | internal/services/impact_analysis_test.go | changed/downstream/impacted/edges/spec nodes ordering; duplicate edges dropped |
| T15 | R10, R11, R14 | unit | TestPlanForThePRDChangeIsMajorAndFull | internal/services/reverify_planner_test.go | §4.5 plan exactly |
| T16 | R10, R14 | unit | TestPlanClassifiesEachKindOfChange | internal/services/reverify_planner_test.go | table: E07–E13, E21; class, bump, re-accept per §4.4 |
| T17 | R11, R12, R13 | unit | TestPlanScopesLayersAndAddsExtraChecks | internal/services/reverify_planner_test.go | L0/L3/L4 full; L1/L2 scoped vs skip (E12); model swap adds llm+agent nodes; major → all full; extras once each, in order |
| T18 | R13, R16 | unit | TestPlanUsesCallerSetAutonomyAndClaims | internal/services/reverify_planner_test.go | E15, E16; `ClaimsToRecheck` sorted from claims + old/new rate_limit ids |
| T19 | R15 | unit | TestPlanForAnEmptyDiffDoesNothing | internal/services/reverify_planner_test.go | NoChanges, 5 layers skip, bump none, never, empty lists (non-nil) |
| T20 | R19 | unit | TestPlanFindingsAreOrderedByClassNodeAndPath | internal/services/reverify_planner_test.go | mixed diff; order stable across two calls |
| T21 | R17 | unit | TestNextVersionAppliesSemverResets | internal/services/spec_diff_service_test.go | E22 + `major` from v1.2.3 → v2.0.0, v0.9.9 patch → v0.9.10 |
| T22 | R18 | unit | TestNextVersionRejectsBadVersionsAndBumps | internal/services/spec_diff_service_test.go | E23, E24 via `errors.As` on `*apperrors.ErrInvalidInput` with the right `Field`; exit code 2 |
| T23 | R10 | unit | TestEveryFieldPathHasAClass | internal/services/reverify_planner_test.go | every path of the field lists maps to one of `services.ChangeClassOrder()` (guards against a new field with no class) |

No e2e rows: S52 has no command. Its first real-binary use is `forge update` (S63) and scoped `forge verify` (S54).

## 8. Out of scope
- Reading specs from disk, hashing, storing diffs or versions (S05, S56). Running the plan (S54), shadow runs, canary
  and promotion (S63). Re-researching claims (S65).
- Diffing `forge.lock` connector versions: the spec has no connector version, so a lock-only bump is S63's to add to the
  plan (it may append a `connector_change` finding itself) (Q04).
- Judging whether "sampled outputs change noticeably" or a limit "tightened": the plan only names the rule
  (`if_outputs_change`, `if_limit_tightened`); S63 decides with data.
- Comparing prompt file contents: a prompt change is a change of the `prompt` reference.
- **Wiring (S53):** nothing to register for a command. S53 may build `services.NewSpecDiffService()` once in `app.go`
  for S54, S56 and S63 to receive; it has no dependencies.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | The §8.2 table lists shadow run and canary only for major changes, but the flow text sends every change through them. Which applies? | Every non-empty plan has `shadow_run` and `canary` (D04); S63 may relax it. |
| Q02 | Is removing a `human` node an autonomy change? | Yes: major, every layer full (D07). |
| Q03 | Stale claim: patch or minor? | minor (D09). |
| Q04 | Who reports connector version bumps from `forge.lock`? | S63 appends a `connector_change` finding; S52 sees only `uses`. |
| Q05 | Which class for `verify` block, `covers` and `data_egress` changes (not in the PRD table)? | `verify` → config_tuning; `covers`, `data_egress` → logic_change (larger bump, data may go to a new host). |

## 10. Verification
```bash
go test ./internal/services/... -run 'Diff|Impact|Plan|NextVersion|EveryFieldPath'
make test
make verify
```
No TypeScript or Python changes, so `make test-runtime` and `make test-sidecars` are unaffected.

## 11. Research notes
- Impact = changed plus downstream, over-select, per-kind change classes (`.work/S52/research.md` #1).
- Semver reset rules and the `v` prefix; no pre-release suffixes (#2).
