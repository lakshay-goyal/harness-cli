# S33 · Design scoring

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 4 · **Depends on:** S04, S05, S06, S22
- **Requirements covered:** REQ-F11
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
The design phase (PRD §8 phase 2) shows the user 2–3 spec variants. Each variant must carry a weighted design
score built from six criteria (00-prd.md:345-351), so the user can compare them by numbers instead of by prose.
Today Forge has no scoring code at all (`.work/S33/findings.md`: `internal/models/` holds only `project_state.go`,
`internal/services/` only the project service). S38 proposes the variants and needs one deterministic function
that turns `(spec, intent, claims, cost projection)` into a score with a per-criterion breakdown
(06-contracts.md §5, "Later services": `ScoreVariant(spec, intent, claims, cost) models.DesignScore`). It must not
call a model: the same inputs must give the same score on every machine, so tests and `score.json` are stable.

## 2. Requirements
"Points" are whole basis points: 0 means the worst score, 10000 the best. `round` is Go `math.Round` (half away
from zero). "Blank" means empty after `strings.TrimSpace`.

| id | EARS requirement |
|---|---|
| R01 | WHEN `NewDesignScoringService(weights)` is called with six weights that are each ≥ 0 and add up to exactly 100 THE SYSTEM SHALL return a service that uses those weights. `DefaultDesignWeights()` SHALL return intent coverage 30, reliability 20, best practice 15, risk and compliance 15, run cost 10, human effort 10. |
| R02 | IF any weight is negative, or the weights do not add up to 100 THEN `NewDesignScoringService` SHALL return a nil service and `apperrors.NewErrInvalidInput("design weights", <reason of §4.4>)` (exit 2). |
| R03 | WHEN `ScoreVariant` is called THE SYSTEM SHALL return a `DesignScore` with `SchemaVersion` 1, `SpecID` = the spec's `id`, the weights used, and exactly six `Criteria` in this order: `intent_coverage`, `reliability`, `best_practice`, `risk_compliance`, `run_cost`, `human_effort`. Every criterion SHALL carry its weight, its points, `Score` = points / 10000, `WeightedScore` = weight × points / 1 000 000, a `Measured` text in the exact format of §4.3, and a `Notes` list that is never nil. |
| R04 | WHEN intent coverage is measured THE SYSTEM SHALL count the intent's success criteria with a non-blank id (the first one wins when an id repeats) and count as covered each criterion for which at least one spec node lists that id in `covers` **and** has a planned test (a non-empty `verify.fixtures`, `verify.assert`, `verify.contract_tests` or `verify.mutants`, or a non-blank `verify.eval_set` or `verify.rubric`). Points SHALL be `round(10000 × covered / total)`. Uncovered criterion ids SHALL be listed in `UncoveredCriteria` in intent order. |
| R05 | IF the intent has no success criterion with a non-blank id THEN intent coverage SHALL be 0 points with the note `intent has no success criteria`. |
| R06 | WHEN reliability is measured THE SYSTEM SHALL compute four sub-checks, each in points, and set reliability to `round(sum / 4)`: (a) **retries**: of the nodes whose kind is `action`, `llm` or `agent` or whose effects is `read`, `write` or `external_write`, the share with `retry.max` ≥ 1; (b) **idempotency**: of the nodes whose effects is `write` or `external_write`, the share with a non-blank `idempotency_key`; (c) **failure notification**: 10000 when the spec has `on_error` with a non-blank `notify`, else 0; (d) **checked outputs**: of the `llm` and `agent` nodes and the `check` nodes, the share where an `llm`/`agent` node has a non-blank `out.schema` and a `check` node has a non-blank `on_fail`. A sub-check with no nodes to judge SHALL be 10000. For each failed sub-check the criterion SHALL add one note naming the failing node ids in spec order (§4.3). |
| R07 | WHEN best practice is measured THE SYSTEM SHALL take the claims with level `must` and a status other than `rejected` (the first one wins when an id repeats), count as implemented each claim that the spec cites, and set points to `round(10000 × implemented / total)`. A node cites claim `Cn` when its `rate_limit` equals `research://claims/Cn`, or when one of its `rules` entries contains `research://claims/Cn` not followed by another digit. Uncited must-claim ids SHALL be listed in `UnimplementedMustClaims` in claims order. |
| R08 | IF there is no must claim to count THEN best practice SHALL be 10000 points with the note `no must claims to implement`. |
| R09 | WHEN risk and compliance is measured THE SYSTEM SHALL set points to `round((gating + compliance) / 2)`, where **gating** is the share of `external_write` nodes that are gated and **compliance** is the share of counted must claims (R07) with facet `legal` or `platform` that the spec cites. A share with nothing to count SHALL be 10000. An `external_write` node is gated when the intent's autonomy is `L0` or `L1`, or the node's kind is `human`, or it has a `human` block, or no path from a start node (a node with no incoming edge) reaches it without passing through a gate node (a `human`-kind node or a node with a `human` block). Ungated ids SHALL be listed in `UngatedExternalWrites` in spec order. |
| R10 | IF the spec has nodes but none of them is a start node (every node has an incoming edge) THEN every `external_write` node that is not itself a gate node and is not gated by autonomy SHALL count as ungated, with the note `no start node, so no path can be proven gated`. |
| R11 | WHEN run cost is measured with a cost projection and an intent budget above 0 THE SYSTEM SHALL compute `ratio = TotalUSDPerMonth / budget.llm_usd_per_month` and set points to 0 when `ratio > 1`, else `round(10000 − 5000 × ratio)`. It SHALL set `MonthlyCostUSD` and `CostKnown = true`, and add the note `prices may be out of date` when `PricesStale` is true. |
| R12 | IF the cost projection is nil THEN run cost SHALL be 0 points with the note `run cost unknown: no cost projection` and `CostKnown = false`. IF the intent budget is 0 or below THEN run cost SHALL be 0 points with the note `intent has no monthly budget`. |
| R13 | WHEN human effort is measured THE SYSTEM SHALL count per run one approval for each gate node, plus, when the intent's autonomy is not `L2` or `L3`, one approval for each `external_write` node that is not a gate node. It SHALL set `ApprovalsPerWeek` = `round(100 × perRun × RunsPerMonth × 7 / 30) / 100`, `ApprovalsKnown = true`, and points = `max(0, 10000 − 5 × hundredths)` (20 or more approvals per week give 0 points). When the autonomy is `L2` it SHALL set `OneTimeApprovals` = `canary_runs` × the number of ungated `external_write` nodes (R09 without the autonomy rule). |
| R14 | IF the cost projection is nil THEN human effort SHALL be 10000 points with `ApprovalsKnown = true` when the per-run count is 0, else 0 points with `ApprovalsKnown = false` and the note `approvals per week unknown: runs per month unknown`. |
| R15 | WHEN the criteria are scored THE SYSTEM SHALL set `Total` = (Σ weight × points) / 1 000 000, computed as an integer sum and one final division. |
| R16 | IF the spec is nil THEN `ScoreVariant` SHALL return six criteria with 0 points, each with the note `no spec to score`, and `Total` 0. IF the intent is nil THEN it SHALL score against an empty intent and add the note `no intent to score against` to intent coverage, run cost and human effort. |
| R17 | THE SYSTEM SHALL be deterministic: the same inputs SHALL give a `DesignScore` whose JSON encoding is byte-identical, every list in it SHALL be non-nil, and `ScoreVariant` SHALL NOT change the spec, intent, claims or cost it is given. It SHALL do no I/O and no logging. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Six criteria, their default weights and what each measures come from the PRD table. | PRD §8 phase 2 (00-prd.md:345-351); SPEC-NOTES S33 |
| D02 | `ScoreVariant` returns no error; bad or missing inputs lower the score and leave a note instead. | 06-contracts.md §5 "Later services" (`ScoreVariant(…) models.DesignScore`) |
| D03 | Unknown never scores as good: a missing cost projection, a missing budget, no success criteria, a nil spec, an unknown autonomy level and a graph with no start node all score 0 (or count as ungated / more approvals). | 05-architecture.md §8.1 (fail closed) |
| D04 | Every criterion is on one 0..1 scale with an absolute reference (the budget, a fixed approvals cap), never min-max across variants, so a variant's score does not change when S38 adds or drops another variant. | `.work/S33/research.md` #1 |
| D05 | Scores are integer points; the total is an integer sum and one division, so `score.json` is the same on amd64 and arm64 (no fused multiply-add drift). | `.work/S33/research.md` #2 |
| D06 | "Covered" needs a covering node **and** a planned test on that node, the same meaning S23's lint rule uses ("covering nodes without verify"). | 00-prd.md:346; `.work/S23/cases.md:10` |
| D07 | A second path to an external write that skips the human node makes it ungated (gate bypass), as in S23. | `.work/S23/cases.md:10` ("L1/L2 gate bypass via a second path") |
| D08 | Autonomy `L0` (outputs go to a review folder) and `L1` (approve every external effect) gate every external write at run time; `L2` and `L3` do not after the canary. | S04 §4 `AutonomyLevel` comments (specs/S04-intent-contract.md, `AutonomyDraftOnly` … `AutonomyAutomatic`) |
| D09 | Rejected claims are not counted; every other status (verified, single_source, unverified) is, because the claim may still be true. | S06 §4 `ClaimStatus*` consts; 05-architecture.md §8.1 |
| D10 | Bad weights return the existing `apperrors.ErrInvalidInput` (exit 2). S33 owns no apperrors file and needs no new code. | internal/apperrors/validation_errors.go:6-21; 06-contracts.md §3 |
| D11 | The service is pure: no repository, no logger, no clock. S38 loads the inputs and writes `variants/<x>/score.json`. | 06-contracts.md §2 (`variants/<a|b|c>/score.json` owner S38); 08-workflow.md:56 Owns |
| D12 | The cost argument is `*models.CostProjection` (S22). S38 passes nil when `ProjectMonthlyCost` returns `ErrCostNotProjectable` (webhook or manual trigger). | S22 §4.1, R12 (specs/S22-cost-projection-pricing.md:29) |
| D13 | Run cost and approvals use S22's runs per month (720 hours); a week is 7/30 of that month. | S22 D06 (specs/S22-cost-projection-pricing.md:47) |

## 4. Contracts
Refines 06-contracts.md §5 `DesignScoringService`: the cost argument is `*models.CostProjection` (nil = unknown),
and the service gets a constructor with weights. Nothing is renamed.

### 4.1 Model — `internal/models/design_score.go`
```go
// CurrentDesignScoreSchemaVersion is the version of variants/<x>/score.json.
const CurrentDesignScoreSchemaVersion = 1

// Design criteria, in the order they are always reported.
const (
    DesignCriterionIntentCoverage = "intent_coverage"
    DesignCriterionReliability    = "reliability"
    DesignCriterionBestPractice   = "best_practice"
    DesignCriterionRiskCompliance = "risk_compliance"
    DesignCriterionRunCost        = "run_cost"
    DesignCriterionHumanEffort    = "human_effort"
)

// MaxDesignPoints is the best score a criterion can get (basis points).
const MaxDesignPoints = 10000

// DesignWeights are the percentages of each criterion in the total. They add up to 100.
type DesignWeights struct {
    IntentCoverage int `json:"intent_coverage"`
    Reliability    int `json:"reliability"`
    BestPractice   int `json:"best_practice"`
    RiskCompliance int `json:"risk_compliance"`
    RunCost        int `json:"run_cost"`
    HumanEffort    int `json:"human_effort"`
}

// DesignCriterionScore is the score of one criterion.
type DesignCriterionScore struct {
    Criterion     string   `json:"criterion"`
    Weight        int      `json:"weight"`
    Points        int      `json:"points"`         // 0..10000
    Score         float64  `json:"score"`          // Points / 10000
    WeightedScore float64  `json:"weighted_score"` // Weight × Points / 1 000 000
    Measured      string   `json:"measured"`
    Notes         []string `json:"notes"`          // never nil
}

// DesignScore is the weighted design score of one spec variant.
type DesignScore struct {
    SchemaVersion           int                    `json:"schema_version"`
    SpecID                  string                 `json:"spec_id"`
    Total                   float64                `json:"total"` // 0..1
    Weights                 DesignWeights          `json:"weights"`
    Criteria                []DesignCriterionScore `json:"criteria"`
    CostKnown               bool                   `json:"cost_known"`
    MonthlyCostUSD          float64                `json:"monthly_cost_usd"`
    ApprovalsKnown          bool                   `json:"approvals_known"`
    ApprovalsPerWeek        float64                `json:"approvals_per_week"`
    OneTimeApprovals        int                    `json:"one_time_approvals"`
    UncoveredCriteria       []string               `json:"uncovered_criteria"`        // never nil
    UnimplementedMustClaims []string               `json:"unimplemented_must_claims"` // never nil
    UngatedExternalWrites   []string               `json:"ungated_external_writes"`   // never nil
}
```

### 4.2 Service — `internal/services/design_scoring_service*.go`
```go
// DesignScoringService scores a spec variant on the weighted design rubric (PRD §8 phase 2).
type DesignScoringService interface {
    ScoreVariant(spec *models.WorkflowSpec, intent *models.IntentContract, claims []models.Claim, cost *models.CostProjection) models.DesignScore
}

type designScoringService struct {
    weights models.DesignWeights
}

// DefaultDesignWeights returns the PRD weights: 30, 20, 15, 15, 10, 10.
func DefaultDesignWeights() models.DesignWeights

// NewDesignScoringService checks the weights and builds the service.
func NewDesignScoringService(weights models.DesignWeights) (DesignScoringService, error)

// unexported helpers (one job each, ≤ 40 lines)
func checkDesignWeights(weights models.DesignWeights) error                                  // design_scoring_service_guards.go
func sharePoints(passed int, total int) int                                                    // total 0 → MaxDesignPoints
func scoreIntentCoverage(spec *models.WorkflowSpec, intent *models.IntentContract) (models.DesignCriterionScore, []string)
func scoreReliability(spec *models.WorkflowSpec) models.DesignCriterionScore
func scoreBestPractice(spec *models.WorkflowSpec, mustClaims []models.Claim) (models.DesignCriterionScore, []string)
func scoreRiskCompliance(spec *models.WorkflowSpec, intent *models.IntentContract, mustClaims []models.Claim) (models.DesignCriterionScore, []string)
func scoreRunCost(intent *models.IntentContract, cost *models.CostProjection) (models.DesignCriterionScore, float64, bool)
func scoreHumanEffort(spec *models.WorkflowSpec, intent *models.IntentContract, cost *models.CostProjection) (models.DesignCriterionScore, float64, bool, int)
func countedMustClaims(claims []models.Claim) []models.Claim
func specCitesClaim(spec *models.WorkflowSpec, claimIdentifier string) bool
func ungatedExternalWrites(spec *models.WorkflowSpec) ([]string, bool) // ids in spec order; false = no start node
func isGateNode(node models.SpecNode) bool                              // kind human or Human != nil
```
File split: `design_scoring_service.go` (interface, constructor, `ScoreVariant`, total),
`design_scoring_service_guards.go` (`checkDesignWeights`), `design_scoring_service_criteria.go` (the six
`score…` functions), `design_scoring_service_graph.go` (start nodes, reachability, citations).
Reachability is a plain breadth-first walk over `Edges` with a visited map; it never enters a gate node; edges
naming an unknown node are skipped; when a node id repeats, the first node with that id is used.
`math.Round` is only called on a single division of integers (or of the two cost floats), each in its own statement.
The run-cost product is written `float64(5000 * ratio)` before the subtraction: the explicit conversion stops the Go
compiler from fusing multiply and add on arm64 (Go spec, "Arithmetic operators"), so D05 holds.

### 4.3 Measured texts, notes and a worked example
| criterion | `Measured` format |
|---|---|
| intent_coverage | `%d of %d success criteria have a covering node with a planned test` |
| reliability | `retries %d/%d · idempotency keys %d/%d · failure notification yes|no · checked outputs %d/%d` |
| best_practice | `%d of %d must claims are cited by the spec` |
| risk_compliance | `%d of %d external writes gated · %d of %d legal and platform must claims cited` |
| run_cost | `$%.2f per month against a $%.2f budget`, or `run cost unknown` |
| human_effort | `%.2f approvals per week`, or `approvals per week unknown` |

Reliability notes (one per failed sub-check, ids joined with `, `): `no retry: <ids>` · `no idempotency key: <ids>` ·
`no failure notification in on_error` · `unchecked output: <ids>`.

Worked example (it is test T19's fixture). Spec `job-search`, edges `fetch → score → draft → review → send`,
`on_error.notify: email:owner`. Nodes: `fetch` action, effects read, retry max 3 · `score` llm, `out.schema: Score`,
covers SC1, `verify.eval_set: evals/score` · `draft` llm, no schema, covers SC2, no verify · `review` human ·
`send` action, effects external_write, `idempotency_key: "{{run_id}}"`, retry max 2, `rate_limit: research://claims/C14`.
Intent: SC1, SC2, SC3, autonomy L2, canary_runs 10, budget 5.00. Claims: C14 must platform verified, C15 must legal
verified, C3 should. Cost: RunsPerMonth 30, TotalUSDPerMonth 2.10, PricesStale false. Default weights.

```json
{
  "schema_version": 1,
  "spec_id": "job-search",
  "total": 0.58149,
  "weights": {"intent_coverage": 30, "reliability": 20, "best_practice": 15, "risk_compliance": 15, "run_cost": 10, "human_effort": 10},
  "criteria": [
    {"criterion": "intent_coverage", "weight": 30, "points": 3333, "score": 0.3333, "weighted_score": 0.09999,
     "measured": "1 of 3 success criteria have a covering node with a planned test", "notes": []},
    {"criterion": "reliability", "weight": 20, "points": 7500, "score": 0.75, "weighted_score": 0.15,
     "measured": "retries 2/4 · idempotency keys 1/1 · failure notification yes · checked outputs 1/2",
     "notes": ["no retry: score, draft", "unchecked output: draft"]},
    {"criterion": "best_practice", "weight": 15, "points": 5000, "score": 0.5, "weighted_score": 0.075,
     "measured": "1 of 2 must claims are cited by the spec", "notes": []},
    {"criterion": "risk_compliance", "weight": 15, "points": 7500, "score": 0.75, "weighted_score": 0.1125,
     "measured": "1 of 1 external writes gated · 1 of 2 legal and platform must claims cited", "notes": []},
    {"criterion": "run_cost", "weight": 10, "points": 7900, "score": 0.79, "weighted_score": 0.079,
     "measured": "$2.10 per month against a $5.00 budget", "notes": []},
    {"criterion": "human_effort", "weight": 10, "points": 6500, "score": 0.65, "weighted_score": 0.065,
     "measured": "7.00 approvals per week", "notes": []}
  ],
  "cost_known": true,
  "monthly_cost_usd": 2.1,
  "approvals_known": true,
  "approvals_per_week": 7,
  "one_time_approvals": 0,
  "uncovered_criteria": ["SC2", "SC3"],
  "unimplemented_must_claims": ["C15"],
  "ungated_external_writes": []
}
```
Arithmetic: coverage 1/3 → 3333 · reliability (5000 + 10000 + 10000 + 5000) / 4 → 7500 · best practice 1/2 → 5000 ·
risk (10000 + 5000) / 2 → 7500 (send is behind `review`) · run cost 10000 − 5000 × 0.42 → 7900 · human effort
1 × 30 × 7 / 30 = 7.00/week → 10000 − 5 × 700 = 6500 · one-time 10 × 0 ungated = 0 · total
(30×3333 + 20×7500 + 15×5000 + 15×7500 + 10×7900 + 10×6500) / 1 000 000 = 581490 / 1 000 000 = 0.58149.

### 4.4 Errors
| failure | error | exit | reason text |
|---|---|---|---|
| a weight below 0 | `apperrors.NewErrInvalidInput("design weights", …)` | 2 | `weight for <criterion> must not be negative, got <n>` (first negative in criteria order) |
| sum ≠ 100 | `apperrors.NewErrInvalidInput("design weights", …)` | 2 | `weights must add up to 100, got <sum>` |

No command (S38's `forge design` prints the score). No new exit code, env var or file.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/design_score.go | new | model | §4.1 constants and structs | internal/models/project_state.go |
| 2 | internal/services/design_scoring_service_guards.go | new | service | `checkDesignWeights` (R02) | internal/services/project_service_guards.go |
| 3 | internal/services/design_scoring_service_graph.go | new | service | start nodes, gate reachability, `specCitesClaim`, `countedMustClaims` | — (plain loops) |
| 4 | internal/services/design_scoring_service_criteria.go | new | service | the six `score…` functions with §4.3 texts | — |
| 5 | internal/services/design_scoring_service.go | new | service | interface, `DefaultDesignWeights`, constructor, `ScoreVariant`, total | internal/services/project_service.go |
| 6 | internal/services/design_scoring_service_test.go | new | test | T01–T05, T16–T21 | internal/services/project_service_test.go |
| 7 | internal/services/design_scoring_service_criteria_test.go | new | test | T06–T15 | internal/services/project_service_test.go |
| 8 | docs/features/002-forge-v1/built/S33-design-scoring.md | new | docs | what was built | docs/features/001-project-init/ |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | weights 30/20/15/15/10/5 (sum 95) | `ErrInvalidInput` "invalid design weights: weights must add up to 100, got 95", exit 2, nil service |
| E02 | reliability −10, coverage 60 (sum 100) | `ErrInvalidInput` "…weight for reliability must not be negative, got -10" |
| E03 | all weights 0 | sum 0 → "weights must add up to 100, got 0" |
| E04 | weights 100/0/0/0/0/0 | valid; `Total` equals coverage `Score`; zero-weight criteria still reported with their points |
| E05 | SC covered by a node with no verify | uncovered; listed in `UncoveredCriteria` |
| E06 | two SCs share id `SC1` | counted once (first wins) |
| E07 | `covers` names `SC9` not in the intent | ignored; does not raise the count |
| E08 | intent with zero success criteria | coverage 0, note `intent has no success criteria` |
| E09 | spec with only `transform` nodes, no on_error | retries, idempotency, checked outputs 10000 each; notification 0 → reliability 7500 |
| E10 | `retry.max: 0` on an action node | counts as no retry |
| E11 | `idempotency_key: "  "` on an external write | counts as missing |
| E12 | `on_error.notify` blank | notification 0, note `no failure notification in on_error` |
| E13 | claim `C1` and rules entry `research://claims/C12` | C1 not cited (digit follows); C12 cited |
| E14 | claim with status `rejected`, or level `should`/`info` | not counted |
| E15 | no counted must claims | best practice 10000, note `no must claims to implement`; compliance half 10000 |
| E16 | `fetch → review → send` and `fetch → send` | `send` ungated (second path skips `review`) |
| E17 | external write node with no incoming edge | ungated (it is a start node itself) unless it is a gate node |
| E18 | every node in a cycle (no start node) | non-gate external writes ungated, note of R10 |
| E19 | edge `["fetch", "ghost"]` | skipped; no panic |
| E20 | autonomy L1 | every external write gated for risk; each non-gate external write adds one approval per run |
| E21 | autonomy blank or `L9` | not gated by autonomy; approvals counted as for L1 (fail closed) |
| E22 | cost nil (webhook trigger) | run cost 0 `run cost unknown`; human effort 0 unless there are no approvals per run |
| E23 | budget 0 | run cost 0, note `intent has no monthly budget` |
| E24 | cost 7.50 on a 5.00 budget | ratio 1.5 → 0 points; `MonthlyCostUSD` 7.5 |
| E25 | cost exactly at budget | 5000 points |
| E26 | `PricesStale` true | normal points plus note `prices may be out of date` |
| E27 | 2 gates/run, 90 runs/month | 2 × 90 × 7 / 30 = 42 approvals/week → 0 points |
| E28 | autonomy L2, canary_runs 10, two ungated external writes | `OneTimeApprovals` 20; weekly approvals count gate nodes only |
| E29 | nil spec | six criteria at 0 with `no spec to score`, Total 0, lists empty (not nil) |
| E30 | nil intent | empty intent; notes on coverage, run cost and human effort |
| E31 | node ids with unicode | used as given; notes join them in spec order |
| E32 | ScoreVariant called twice with the same inputs | `json.Marshal` outputs equal byte for byte; inputs unchanged (`reflect.DeepEqual` against a copy) |

## 7. Test plan (TDD order)
All rows are unit tests in package `services`. Specs, intents, claims and costs are built as struct literals by
small helpers inside the test files (`newScoringTestSpec`, `newScoringTestIntent`, `newScoringTestClaims`,
`newScoringTestCost` = the §4.3 example). No storage, no clock, no logger. Table-driven where marked.

| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit | TestDefaultDesignWeightsMatchThePRDTable | internal/services/design_scoring_service_test.go | 30/20/15/15/10/10, sum 100 |
| T02 | R01, R02 | unit | TestNewDesignScoringServiceChecksWeights (table: default ok, 100/0/0/0/0/0 ok, sum 95, negative, all zero) | internal/services/design_scoring_service_test.go | E01–E04: `errors.As` `*apperrors.ErrInvalidInput`, exit 2, exact reason, nil service on error |
| T03 | R03 | unit | TestScoreVariantReportsSixCriteriaInRubricOrder | internal/services/design_scoring_service_test.go | order, weights copied, Score = Points/10000, non-nil Notes, SchemaVersion 1, SpecID |
| T04 | R15 | unit | TestScoreVariantTotalIsTheWeightedSumOfPoints | internal/services/design_scoring_service_test.go | with weights 100/0/0/0/0/0 Total = coverage score; with defaults Total = Σ WeightedScore |
| T05 | R16 | unit | TestScoreVariantWithNilSpecScoresZeroOnEveryCriterion | internal/services/design_scoring_service_test.go | E29 |
| T06 | R04 | unit | TestScoreVariantIntentCoverageNeedsCoveringNodeAndPlannedTest (table: each verify field alone counts, no verify, unknown SC, duplicate SC) | internal/services/design_scoring_service_criteria_test.go | E05–E07, `UncoveredCriteria` order |
| T07 | R05 | unit | TestScoreVariantIntentWithoutSuccessCriteriaScoresZeroCoverage | internal/services/design_scoring_service_criteria_test.go | E08 |
| T08 | R06 | unit | TestScoreVariantReliabilityAveragesFourSubChecks (table: retry max 0, blank key, blank notify, llm without schema, check without on_fail, transform-only spec) | internal/services/design_scoring_service_criteria_test.go | E09–E12, exact notes |
| T09 | R07, R08 | unit | TestScoreVariantBestPracticeCountsCitedMustClaims (table: rate_limit cite, rules cite, C1 vs C12, rejected, should, duplicate id, no must claims) | internal/services/design_scoring_service_criteria_test.go | E13–E15, `UnimplementedMustClaims` |
| T10 | R09 | unit | TestScoreVariantRiskTreatsASecondPathAroundTheHumanNodeAsUngated | internal/services/design_scoring_service_criteria_test.go | E16, E17, E19 |
| T11 | R09 | unit | TestScoreVariantRiskCountsAutonomyApprovalAsAGate (table: L0, L1 gated; L2, L3, blank, L9 not) | internal/services/design_scoring_service_criteria_test.go | E20, E21 (risk side) |
| T12 | R10 | unit | TestScoreVariantRiskWithNoStartNodeCountsWritesAsUngated | internal/services/design_scoring_service_criteria_test.go | E18 |
| T13 | R11, R12 | unit | TestScoreVariantRunCostScalesAgainstTheBudget (table: 0 → 10000, half → 7500, at budget → 5000, 1.5× → 0, stale, nil cost, budget 0) | internal/services/design_scoring_service_criteria_test.go | E22–E26, `CostKnown`, `MonthlyCostUSD` |
| T14 | R13 | unit | TestScoreVariantHumanEffortCountsApprovalsPerWeek (table: L3 one gate, L1 two writes, L0, 42/week → 0, blank autonomy) | internal/services/design_scoring_service_criteria_test.go | E20, E21, E27, hundredths rounding |
| T15 | R13, R14 | unit | TestScoreVariantHumanEffortRecordsCanaryApprovalsAndUnknownRuns (L2 canary 10 → 20; nil cost with and without gates) | internal/services/design_scoring_service_criteria_test.go | E22, E28 |
| T16 | R16 | unit | TestScoreVariantWithNilIntentScoresAgainstAnEmptyIntent | internal/services/design_scoring_service_test.go | E30 |
| T17 | R17 | unit | TestScoreVariantIsDeterministicAndLeavesInputsUnchanged | internal/services/design_scoring_service_test.go | E32 |
| T18 | R17 | unit | TestScoreVariantNeverReturnsNilLists | internal/services/design_scoring_service_test.go | empty spec and nil spec marshal `[]`, not `null` |
| T19 | R03, R04, R06, R07, R09, R11, R13, R15 | unit | TestScoreVariantMatchesTheWorkedExample | internal/services/design_scoring_service_test.go | §4.3 JSON byte for byte (compact-compare after `json.Indent` normalisation) |
| T20 | R06 | unit | TestScoreVariantNotesListNodeIdentifiersInSpecOrder | internal/services/design_scoring_service_test.go | E31 |
| T21 | R04, R07 | unit | TestScoreVariantDoesNotDependOnOtherVariants | internal/services/design_scoring_service_test.go | scoring A alone equals scoring A after scoring B and C with the same service (D04) |

## 8. Out of scope
- Writing `score.json`, proposing variants, printing scores and the pick gate: S38.
- Judging whether a design really implements a claim's meaning: S32's spec reviewer (LLM). S33 only checks citations.
- Lint findings for the same graph facts (uncovered SC, ungated external write): S23. S33 scores; it never blocks.
- A user-facing way to override weights (file or env var): no contract exists in 06-contracts.md §2/§4 (Q01).
- e2e tests: S33 has no command; the real-binary scenario belongs to S38's `forge design` rows.
- Wiring (for wire-wave-4): build `services.NewDesignScoringService(services.DefaultDesignWeights())` once in
  `app.go` and keep it on `App`; wire-wave-5 (S45) passes it to S38's `DesignService`; a constructor error is a startup bug (exit 1 path in `app.New…`).
- For S38's architect prompt: ask the architect to cite must claims as `research://claims/Cn` in `rate_limit` or
  `rules`, because citations are what best practice and compliance count.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Where do user weight overrides come from (intent field, config file, env var)? | Constructor argument only; wiring passes `DefaultDesignWeights()`. |
| Q02 | What curve should run cost use inside the budget? | `1 − ratio/2` (free = 1, at budget = 0.5), over budget = 0. |
| Q03 | How many approvals per week mean "no score left"? | 20 per week, linear (named constant `humanEffortZeroAtApprovalsPerWeek = 20`). |
| Q04 | How does Forge know a design "implements" a must claim without a model? | A node cites it in `rate_limit` or `rules`; `applies_to` is not used. |
| Q05 | Score when research found no must claims? | Full points with a note (nothing to implement); all variants get the same. |
| Q06 | Do autonomy L0/L1 count as gating an external write? | Yes (D08); L2/L3 and unknown values do not. |
| Q07 | Runs per week from runs per month? | `RunsPerMonth × 7 / 30`, matching S22's 720-hour month. |
| Q08 | Webhook or manual trigger (no projection)? | Run cost 0 and approvals unknown → 0 unless there are no approvals per run. |
| Q09 | Which spec facts stand for the PRD's reliability words (retries, idempotency, failure notifications, no single points of silent failure)? | The four sub-checks of R06; "silent failure" = an `llm`/`agent` output without a schema or a `check` without `on_fail`. Equal weight each. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/services/... -run 'DesignWeights|DesignScoring|ScoreVariant' -count=1
go test ./internal/models/... ./internal/services/...
gofmt -l internal/ | (! grep .)
make verify
```

## 11. Research notes
- Absolute 0..1 references instead of min-max across variants, so adding a variant never reorders the others (D04) — `.work/S33/research.md` #1.
- Integer basis points and one final division, so the score is identical on every CPU (D05) — `.work/S33/research.md` #2.
