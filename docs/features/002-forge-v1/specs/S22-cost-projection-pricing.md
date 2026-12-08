# S22 · Cost projection and pricing

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 3 · **Depends on:** S04, S05, S07, S10, S12
- **Requirements covered:** REQ-NF03, REQ-F05
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Forge cannot put a price on anything today. There is no `internal/assets/` package, no pricing data and no cost model
(`.work/S22/findings.md`: `internal/models/` holds only `project_state.go`). The PRD asks for two costs per workflow: the
build cost and the projected run cost, "shown at design approval" (PRD §5.2 usage-cost-accounting, §15 "Cost visibility").
L0 lint must also stop a spec whose projected monthly cost is over the user's budget (PRD §10.1 "Projected monthly cost ≤
budget · No surprise bills"). S12 built the lint engine but always sets `CostKnown` to false (S12 R08), and no rule
L0-08 exists. S22 adds the embedded price table, the pricing math, the monthly projection from the trigger schedule (S10),
and rule L0-08.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | THE SYSTEM SHALL embed `internal/assets/pricing/model_prices.json` (§4.2) as `assets.ModelPricesJSON`, holding schema version 1, the source URL, `prices_as_of` `2026-11-03`, `recheck_after_days` 365, default model `claude-opus-5-5`, alias `tier:fast` → `claude-haiku-5-5`, the prices of `claude-haiku-5-5`, `claude-opus-5-5` and `claude-sonnet-5-5`, and the token estimates. |
| R02 | WHEN `NewCostService` is given pricing JSON THE SYSTEM SHALL decode it strictly (unknown fields, trailing data and a second JSON value are refused) and check every rule of §4.4. |
| R03 | IF the pricing JSON breaks any rule of §4.4 THEN `NewCostService` SHALL return a nil service and `ErrPricingTableInvalid` (exit 1) whose message names the first broken rule. |
| R04 | WHEN `PriceUsage` is called with a usage whose model is a known model id or alias THE SYSTEM SHALL return `(input × input price + output × output price + cache read × cache read price + cache write × cache write price) / 1 000 000` in USD, and SHALL ignore `usage.CostUSD`. |
| R05 | IF the usage's model is blank, or any token count is below 0, THEN `PriceUsage` SHALL return 0 and `ErrInvalidUsage` (exit 1) naming the field. |
| R06 | IF the usage's model is neither a known model id nor an alias (exact, case-sensitive match) THEN `PriceUsage` SHALL return 0 and `ErrUnknownModelPrice` (exit 2) listing the known names in sorted order. |
| R07 | WHEN `ProjectMonthlyCost` runs on a spec with a `schedule` or `poll` trigger THE SYSTEM SHALL parse `trigger.cron` (or `trigger.every` when `cron` is blank) with `cron.Parse`, load the zone named by `trigger.tz` (or the intent's `owner_timezone` when `tz` is blank) with `cron.LoadZone`, and set `RunsPerMonth` to `cron.CountFireTimes` over the half-open window from the clock's now to now + 720 hours. |
| R08 | WHEN `ProjectMonthlyCost` prices the spec THE SYSTEM SHALL add, for every `llm` node, `RunsPerMonth × price(llm_call estimate)` and, for every `agent` node, `RunsPerMonth × steps × price(agent_step estimate)` with `steps` = `step_cap` when it is above 0, else `default_agent_steps`; it SHALL store each node's monthly cost in `PerNode` under the node id (or `nodes[i]` when the id is blank, adding when an id repeats), and set `LLMUSDPerMonth` to the sum, `APIUSDPerMonth` to 0 and `TotalUSDPerMonth` to their sum. |
| R09 | WHEN an `llm` or `agent` node has a blank `model` THE SYSTEM SHALL price it with the table's default model and add an assumption naming the node. |
| R10 | WHEN `ProjectMonthlyCost` succeeds THE SYSTEM SHALL return `Assumptions` in the fixed order of §4.5 (window, prices, estimates, per-node defaults in node order, map nodes in node order, API cost, stale prices), so that the design gate can show them (PRD §15). |
| R11 | WHEN the clock's date is more than `recheck_after_days` days after `prices_as_of` THE SYSTEM SHALL set `PricesStale` to true and add the re-check assumption (PRD §9.2 recency rule). |
| R12 | IF the spec or the intent is nil, the trigger type is `webhook`, `manual` or anything other than `schedule`/`poll`, the trigger has neither `cron` nor `every`, the schedule cannot be parsed, or the zone cannot be loaded THEN `ProjectMonthlyCost` SHALL return an empty projection and `ErrCostNotProjectable` (exit 2) with the reason of §4.6, keeping the S10 error as its cause. |
| R13 | IF an `llm` or `agent` node names a model that is neither a known id nor an alias THEN `ProjectMonthlyCost` SHALL return `ErrUnknownModelPrice` (exit 2) carrying the node id. |
| R14 | THE SYSTEM SHALL provide lint rule L0-08 (`NewCostBudgetRule`, title `projected-cost-within-budget`) that implements `lintrules.Rule` and does no I/O, no logging and no panics. |
| R15 | WHEN L0-08 checks a spec and `input.CostKnown` is true THE SYSTEM SHALL use `input.ProjectedMonthlyCostUSD` and not call the projector; otherwise it SHALL call the projector once with `input.Spec` and `input.Intent`. |
| R16 | IF the intent is nil, its `budget.llm_usd_per_month` is not a finite number above 0, the projector is nil while `CostKnown` is false, the projector returns an error, or the projected cost is not a finite number of 0 or more THEN L0-08 SHALL return exactly one `error` finding with the message of §4.7 (fail closed, 05-architecture §8.1). |
| R17 | WHEN the projected total, rounded to cents, is above the budget rounded to cents THE SYSTEM SHALL return one `error` finding naming the projection, the budget and, when the projector ran, the most expensive node (ties → smaller id) as `NodeID` and its `nodes[i]` as `Path`. |
| R18 | WHEN the projected total in cents is at or below the budget but above 80% of the budget (both rounded to cents) THE SYSTEM SHALL return one `warning` finding; WHEN the projector reports `PricesStale` THE SYSTEM SHALL also return one `warning` finding asking to re-check the prices. |
| R19 | WHEN L0-08 checks S05's `x_posting_valid.yaml` with the PRD job-search intent (budget 15) through the real cost service at `testutil.FixedTime` THE SYSTEM SHALL find 60 runs, a projection of 0.027 USD and return no findings (PRD §17 M0). |
| R20 | Every piece of spec text shown in an error message (model names, node ids, trigger types, zone names) SHALL be Go-quoted with `%q` in service errors and passed through `lintrules.DisplayName` in rule messages, so spec text cannot inject terminal control characters. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Prices are the Anthropic first-party list prices of 2026-11-03: Opus 5.5 4 / 20 / cache read 0.20 / cache write 5; Sonnet 5.5 2 / 10 / 0.10 / 2.50; Haiku 5.5 0.10 / 0.50 / 0.01 / 0.125 (USD per million tokens). | decisions.md D08 (models, claude-api skill table cached 2026-11-03); https://platform.claude.com/docs/en/about-claude/pricing (`.work/S22/research.md` #1) |
| D02 | `ModelPrice` gains `CacheWritePerMillionUSD` (the 5-minute write rate, 1.25× input). `adapters.Usage` counts cache-write tokens, and they are billed. | 06-contracts.md §5 S07 (`CacheWriteTokens`); research.md #1 |
| D03 | The price table is data in an embedded JSON file with `schema_version`, `source`, `prices_as_of` and `recheck_after_days`, so a re-check is a data change and the TS runtime can read the same file later. | SPEC-NOTES S22 ("schema_version, re-check note"); 05-architecture.md §2 (`internal/assets/`: `//go:embed` files only, one `<area>_assets.go`) |
| D04 | Prices older than 365 days are flagged, not refused: `PricesStale` + an assumption + an L0-08 warning. | PRD §9.2 "pricing claims older than 12 months are flagged for re-check" |
| D05 | Default model `claude-opus-5-5`; alias `tier:fast` → `claude-haiku-5-5`. No other alias exists in v1. | decisions.md D08 (default Opus, helper calls Haiku); S05 test data `x_posting_valid.yaml` (`model: tier:fast`); Q03 |
| D06 | Runs per month = `cron.CountFireTimes` over 720 hours from the injected clock, in the spec's `tz`, else the intent's `owner_timezone`. Forge never does its own calendar math. | SPEC-NOTES S22 ("CountFireTimes over 30 days in owner tz"); 06-contracts.md §5 S10; Q08 |
| D07 | The service decodes the embedded JSON itself (with `encoding/json`) at construction. S22 owns no repository, and the bytes come from `embed`, not from a `FileStore`. | 08-workflow.md S22 Owns; REFINEMENTS.md S14 (recipe repo reads embed FS, precedent) |
| D08 | `CostService` is a pure calculator: it has no logger and does no I/O after construction. L0-08 calls it inside `Rule.Check`, which must not log. The callers (S38 design gate, S54 verify) log the failures. | S12 §4 (`Check` must be pure: no I/O, no logging); .claude/rules/go-layers.md |
| D09 | L0-08 depends on a local `lintrules.MonthlyCostProjector` interface. `lintrules` cannot import `services`, because `services` imports `lintrules` (S12 §4). `CostService` satisfies the interface. | S12 §4 (`spec_lint_service.go` takes `[]lintrules.Rule`); simple-code.md (interfaces at layer seams) |
| D10 | L0-08 uses `input.CostKnown`/`ProjectedMonthlyCostUSD` when a later spec fills them, else asks its projector. This keeps S12's engine unchanged. | S12 R08 and Q06 ("later specs fill these"; rules fail closed on zero values) |
| D11 | Unknown is never a pass: a missing intent, a missing or invalid budget, a missing projector, an unprojectable trigger and a non-finite projection are each one `error` finding. | 05-architecture.md §8.1; S12 Q06 |
| D12 | The comparison is in whole cents (`math.Round(value × 100)`). The message shows cents, so the verdict always agrees with the numbers the user reads. | PRD §10.6 report example (`"projected_run_usd_month":3.10`, whole cents); S12 D14 (messages must be readable) |
| D13 | A warning is raised above 80% of the budget, an error above 100%. | https://portkey.ai/blog/budget-limits-and-alerts-in-llm-apps (research.md #2, tiered 50/80/100% alerts) |
| D14 | The total compared with the budget is `TotalUSDPerMonth` (LLM + API). It is never smaller than the LLM part, so the check is the stricter one. | PRD §10.1 "Projected monthly cost ≤ budget"; 05-architecture.md §8.1 |
| D15 | Cost errors live in `internal/apperrors/cost_errors.go` and copy the `apperrors` shape (`Error`, `ExitCode`, `ErrorCode`, `Unwrap`); services build them with the `apperrors.NewErrXxx` constructors. No typed error is defined in `services`. | decisions.md D16 (typed errors only in `internal/apperrors`); 08-workflow.md S22 Owns (`int/apperrors/cost_errors.go`); S10 D07 (same move for `cron_errors.go`) |
| D16 | Token estimates per call are data in the asset (llm call 2 000 in / 500 out; agent step 4 000 in / 800 out; 10 steps when `step_cap` is 0), and every estimate used is printed as an assumption. | research.md #2 (count every LLM call of an agent task); Q02 |
| D17 | Haiku's over-100K-prompt tier and 1-hour cache writes are not modelled. `adapters.Usage` is summed over a run and carries no per-request prompt size or cache TTL. | research.md #1 (tier is per request); 06-contracts.md §5 S07; Q07 |

## 4. Contracts
Refines 06-contracts.md §5 S22 (adds `CacheWritePerMillionUSD`, `PricesAsOf`, `PricesStale`, the table types and the
constructor). Nothing is renamed.

### 4.1 Models — `internal/models/cost.go`
```go
// CurrentPriceTableSchemaVersion is the version of internal/assets/pricing/model_prices.json.
const CurrentPriceTableSchemaVersion = 1

// ModelPrice is what one model costs, in USD per million tokens.
type ModelPrice struct {
    Model                   string  `json:"model"`
    InputPerMillionUSD      float64 `json:"input_per_million_usd"`
    OutputPerMillionUSD     float64 `json:"output_per_million_usd"`
    CacheReadPerMillionUSD  float64 `json:"cache_read_per_million_usd"`
    CacheWritePerMillionUSD float64 `json:"cache_write_per_million_usd"` // 5-minute cache write
}

// TokenEstimate is the number of tokens one model call is expected to use.
type TokenEstimate struct {
    InputTokens  int `json:"input_tokens"`
    OutputTokens int `json:"output_tokens"`
}

// CostEstimates are the token guesses used when a spec does not say how many tokens a node uses.
type CostEstimates struct {
    LLMCall           TokenEstimate `json:"llm_call"`
    AgentStep         TokenEstimate `json:"agent_step"`
    DefaultAgentSteps int           `json:"default_agent_steps"`
}

// PriceTable is the embedded price list.
type PriceTable struct {
    SchemaVersion    int               `json:"schema_version"`
    Source           string            `json:"source"`
    PricesAsOf       string            `json:"prices_as_of"` // YYYY-MM-DD
    RecheckAfterDays int               `json:"recheck_after_days"`
    Currency         string            `json:"currency"` // "USD"
    DefaultModel     string            `json:"default_model"`
    Aliases          map[string]string `json:"aliases"`
    Models           []ModelPrice      `json:"models"`
    Estimates        CostEstimates     `json:"estimates"`
}

// CostProjection is the expected monthly run cost of one workflow spec. It is an estimate, not a bill.
type CostProjection struct {
    RunsPerMonth     int                `json:"runs_per_month"`
    LLMUSDPerMonth   float64            `json:"llm_usd_per_month"`
    APIUSDPerMonth   float64            `json:"api_usd_per_month"`
    TotalUSDPerMonth float64            `json:"total_usd_per_month"`
    PerNode          map[string]float64 `json:"per_node"`    // never nil; llm and agent nodes only
    Assumptions      []string           `json:"assumptions"` // never nil; order of §4.5
    PricesAsOf       string             `json:"prices_as_of"`
    PricesStale      bool               `json:"prices_stale"`
}
```

### 4.2 Asset — `internal/assets/pricing/model_prices.json` and `internal/assets/pricing_assets.go`
```json
{
  "schema_version": 1,
  "source": "https://platform.claude.com/docs/en/about-claude/pricing",
  "prices_as_of": "2026-11-03",
  "recheck_after_days": 365,
  "currency": "USD",
  "default_model": "claude-opus-5-5",
  "aliases": { "tier:fast": "claude-haiku-5-5" },
  "models": [
    { "model": "claude-haiku-5-5", "input_per_million_usd": 0.10, "output_per_million_usd": 0.50,
      "cache_read_per_million_usd": 0.01, "cache_write_per_million_usd": 0.125 },
    { "model": "claude-opus-5-5", "input_per_million_usd": 4.00, "output_per_million_usd": 20.00,
      "cache_read_per_million_usd": 0.20, "cache_write_per_million_usd": 5.00 },
    { "model": "claude-sonnet-5-5", "input_per_million_usd": 2.00, "output_per_million_usd": 10.00,
      "cache_read_per_million_usd": 0.10, "cache_write_per_million_usd": 2.50 }
  ],
  "estimates": {
    "llm_call": { "input_tokens": 2000, "output_tokens": 500 },
    "agent_step": { "input_tokens": 4000, "output_tokens": 800 },
    "default_agent_steps": 10
  }
}
```
```go
// internal/assets/pricing_assets.go
package assets

import _ "embed"

// ModelPricesJSON is the embedded model price table (see docs/features/002-forge-v1/specs/S22-cost-projection-pricing.md §4.2).
//
//go:embed pricing/model_prices.json
var ModelPricesJSON []byte
```
To re-check prices: edit the JSON, set `prices_as_of` to the day the official page was read, and run the T01 test.

### 4.3 Service — `internal/services/cost_service*.go`
```go
// internal/services/cost_service.go
// CostService prices model usage and projects a workflow's monthly run cost. It does no I/O and no logging.
type CostService interface {
    PriceUsage(usage adapters.Usage) (float64, error)
    ProjectMonthlyCost(spec *models.WorkflowSpec, intent *models.IntentContract) (models.CostProjection, error)
}
type costService struct {
    priceTable models.PriceTable
    clock      func() time.Time
}
// NewCostService decodes and checks the price table once. Pass assets.ModelPricesJSON in production.
func NewCostService(pricingJSON []byte, clock func() time.Time) (CostService, error)

// internal/services/cost_service_pricing.go
func decodePriceTable(pricingJSON []byte) (models.PriceTable, error)            // strict decode; ErrPricingTableInvalid
func guardPriceTable(priceTable models.PriceTable) error                         // §4.4 rules in order
func findModelPrice(priceTable models.PriceTable, model string) (models.ModelPrice, bool) // exact id, then alias
func knownPriceNames(priceTable models.PriceTable) []string                      // ids + aliases, sorted
func priceTokens(price models.ModelPrice, input, output, cacheRead, cacheWrite int) float64
func pricesAreStale(priceTable models.PriceTable, now time.Time) bool            // now > asOf + RecheckAfterDays×24h

// internal/services/cost_service_guards.go
func guardUsage(usage adapters.Usage) error                                       // ErrInvalidUsage
func guardProjectionInputs(spec *models.WorkflowSpec, intent *models.IntentContract) error

// internal/services/cost_service_projection.go
const projectionWindow = 720 * time.Hour
func (service *costService) countRunsPerMonth(spec *models.WorkflowSpec, intent *models.IntentContract, now time.Time) (int, string, error) // runs, zone name
func scheduleExpression(trigger models.SpecTrigger) (string, error)               // cron, else every
func (service *costService) priceNodeForMonth(node models.SpecNode, runsPerMonth int) (float64, []string, error) // cost, assumptions
func perNodeKey(node models.SpecNode, index int) string                           // id, or "nodes[i]" when blank
```

`ProjectMonthlyCost` steps (each returns early on error):
1. `guardProjectionInputs`.
2. `now := service.clock()`; `countRunsPerMonth`.
3. For each node in file order with kind `llm` or `agent`: `priceNodeForMonth`; add to `PerNode[perNodeKey]`; collect assumptions.
4. Collect map-node assumptions, the API assumption, and the stale-price assumption.
5. Fill the totals and return.

### 4.4 Price table rules (checked in this order; the first broken rule is the reason)
| # | rule | reason text |
|---|---|---|
| P01 | JSON decodes into `PriceTable` with no unknown field and nothing after the value | `cannot decode: <json error>` (cause kept) |
| P02 | `schema_version` = 1 | `unsupported schema_version 2 (want 1)` |
| P03 | `source` not blank, `currency` = `USD` | `source is empty` / `currency must be USD` |
| P04 | `prices_as_of` parses as `2006-01-02` | `prices_as_of must be a date like 2026-11-03` |
| P05 | `recheck_after_days` > 0 | `recheck_after_days must be above 0` |
| P06 | at least one model; ids not blank and unique | `no models` / `model at models[i] has no id` / `model "x" is listed twice` |
| P07 | input and output prices > 0; cache prices ≥ 0; all finite | `model "x": input_per_million_usd must be above 0` (same form per field) |
| P08 | `default_model` is a listed id | `default_model "x" is not in models` |
| P09 | every alias key is not blank and is not a model id; every target is a listed id | `alias "tier:fast" points to unknown model "x"` / `alias "x" hides a model id` |
| P10 | every estimate token count > 0 and `default_agent_steps` > 0 | `estimates.llm_call.input_tokens must be above 0` (same form per field) |

### 4.5 Assumptions (exact text, in this order; `<…>` filled in)
1. `runs counted over the 720 hours from <now RFC 3339 in zone> in <zone name>: <runs> runs`
2. `prices are list prices as of <prices_as_of> from <source>`
3. `each llm call is estimated at <in> input and <out> output tokens` (only when an `llm` node exists)
4. `each agent step is estimated at <in> input and <out> output tokens` (only when an `agent` node exists)
5. Per node, in node order: `node <id> has no model; priced as <default_model>` and `agent node <id> has no step_cap; counted as <n> steps`
6. Per map node, in node order: `map node <id>: the nodes it repeats are counted once per run; real cost grows with the number of items`
7. `connector and API calls are not priced; api_usd_per_month is 0`
8. Only when stale: `prices are older than <recheck_after_days> days; re-check them at <source>`

Ids in assumptions use `%q` when they are not plain names (R20).

### 4.6 Typed errors — `internal/apperrors/cost_errors.go` (copies `internal/apperrors/project_errors.go`)
| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrPricingTableInvalid` | `Reason`, `Cause` (Unwrap; may be nil) | 1 | `pricing_table_invalid` | `the pricing table is invalid: <reason>` |
| `ErrInvalidUsage` | `Field`, `Reason` | 1 | `invalid_usage` | `invalid usage: input_tokens: must be 0 or more` / `invalid usage: model: is blank` |
| `ErrUnknownModelPrice` | `Model`, `NodeID` (may be ""), `KnownNames []string` | 2 | `unknown_model_price` | `no price for model "gpt-x" (node "draft"); known: claude-haiku-5-5, claude-opus-5-5, claude-sonnet-5-5, tier:fast` (the node part only when `NodeID` is set) |
| `ErrCostNotProjectable` | `Reason`, `Cause` (Unwrap; may be nil) | 2 | `cost_not_projectable` | `cannot project the monthly cost: <reason>` plus `: <cause>` when there is one |

Each has a `NewErrXxx` constructor. `ErrCostNotProjectable` reasons:
`there is no workflow spec` · `there is no intent contract` ·
`a "webhook" trigger has no schedule, so runs per month are unknown` (same for `manual` and any other type) ·
`the "schedule" trigger has neither cron nor every` · `the trigger schedule cannot be read` (cause `*apperrors.ErrInvalidSchedule`, S10 R05/R06) ·
`the time zone cannot be used` (cause `*apperrors.ErrInvalidTimeZone`, S10 R16).

### 4.7 Rule L0-08 — `internal/services/lintrules/cost_budget_rule.go`
```go
const CostBudgetRuleID = "L0-08"
const costBudgetRuleTitle = "projected-cost-within-budget"
const costBudgetWarningRatio = 0.8

// MonthlyCostProjector projects a spec's monthly run cost. services.CostService satisfies it.
type MonthlyCostProjector interface {
    ProjectMonthlyCost(spec *models.WorkflowSpec, intent *models.IntentContract) (models.CostProjection, error)
}
// NewCostBudgetRule returns rule L0-08. A nil projector makes every check fail closed unless CostKnown is set.
func NewCostBudgetRule(projector MonthlyCostProjector) Rule

func toCents(valueUSD float64) int64                                  // int64(math.Round(valueUSD * 100))
func formatUSD(valueUSD float64) string                               // "$%.2f"
func mostExpensiveNode(perNode map[string]float64) (string, bool)     // highest cost; tie → smaller id; false when empty
func nodePath(spec *models.WorkflowSpec, nodeID string) string        // "nodes[i]" of the first node with that id, else "nodes"
```

| case | severity | node / path | message |
|---|---|---|---|
| intent nil | error | "" / `intent` | `cannot check the cost: intent.yaml is missing, so there is no budget` |
| budget ≤ 0, NaN or ±Inf | error | "" / `intent.budget.llm_usd_per_month` | `cannot check the cost: the intent's monthly LLM budget must be a number above 0` |
| `CostKnown` false and projector nil | error | "" / `spec` | `cannot check the cost: no cost projector is configured` |
| projector error | error | "" / `spec` | `cannot check the cost: <err.Error()>` |
| projected total NaN, ±Inf or < 0 | error | "" / `spec` | `cannot check the cost: the projected cost is not a valid amount` |
| over budget (cents) | error | most expensive node / `nodes[i]` (or "" / `budget` when `CostKnown` or `PerNode` is empty) | `projected cost $96.03 per month is over the budget of $15.00 (most expensive node: X at $96.00)` — the part in brackets only when a node is named |
| over 80% (cents), within budget | warning | "" / `budget` | `projected cost $12.50 per month is over 80% of the budget of $15.00` |
| `PricesStale` | warning | "" / `budget` | `the price table is from 2026-11-03, more than 365 days ago; re-check the prices` |

A failing guard (rows 1–5) returns that one finding and stops. Row 6 or 7 and row 8 can appear together (error or warning
first, then the stale warning). `X` is `DisplayName(nodeID)`.

### 4.8 What the wiring spec registers
- `services.NewCostService(assets.ModelPricesJSON, clock)` once in `app.go`; a returned error stops start-up (exit 1).
- `lintrules.NewCostBudgetRule(costService)` in the `[]lintrules.Rule` passed to `NewSpecLintService`.
- No command: S22 adds no CLI surface. S38 (design gate) and S54 (verify) call `ProjectMonthlyCost` and show the projection.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/cost.go | new | model | §4.1 types and the schema-version constant | internal/models/project_state.go |
| 2 | internal/assets/pricing/model_prices.json | new | asset | §4.2 data | — |
| 3 | internal/assets/pricing_assets.go (+ `pricing_assets_test.go`) | new | asset | `//go:embed`, `ModelPricesJSON` | S10's `internal/assets/conformance_assets.go` (06-contracts §5 S10) |
| 4 | internal/apperrors/cost_errors.go | new | errors | §4.6, four errors | internal/apperrors/project_errors.go, validation_errors.go |
| 5 | internal/services/cost_service_pricing.go (+ `_test.go`) | new | service | decode, §4.4 guards, find price, price tokens, staleness | internal/services/project_service_guards.go |
| 6 | internal/services/cost_service_guards.go | new | service | `guardUsage`, `guardProjectionInputs` | internal/services/project_service_guards.go |
| 7 | internal/services/cost_service_projection.go (+ `_test.go`) | new | service | runs per month, per-node price, assumptions | — |
| 8 | internal/services/cost_service.go (+ `_test.go`) | new | service | interface, constructor, `PriceUsage`, `ProjectMonthlyCost` | internal/services/project_service.go |
| 9 | internal/services/lintrules/cost_budget_rule.go (+ `_test.go`) | new | lint rule | §4.7 | S12's `internal/services/lintrules/dag_rule.go` |
| 10 | docs/features/002-forge-v1/built/S22-cost-projection-pricing.md | new | docs | what was built, checks run | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | usage model `""` | `ErrInvalidUsage{Field: "model"}`, exit 1, cost 0 |
| E02 | usage `OutputTokens: -1` | `ErrInvalidUsage{Field: "output_tokens"}`, exit 1 |
| E03 | usage model `gpt-x` or `Claude-Opus-5-5` | `ErrUnknownModelPrice`, exit 2, known names sorted |
| E04 | usage model `tier:fast` | priced as `claude-haiku-5-5` |
| E05 | all token counts 0 | 0, no error |
| E06 | usage `CostUSD: 99` | ignored; the result comes from tokens only |
| E07 | pricing JSON is `{`, has an unknown field, has trailing `{}`, or breaks any P02–P10 rule | `ErrPricingTableInvalid`, exit 1, nil service |
| E08 | the embedded asset | decodes with no error; `PriceUsage` of 1 M input tokens on Opus is 4.00 |
| E09 | trigger `webhook` or `manual` | `ErrCostNotProjectable` "`a "webhook" trigger has no schedule…`", exit 2 |
| E10 | schedule trigger with neither cron nor every | `ErrCostNotProjectable`, exit 2 |
| E11 | cron `61 * * * *` | `ErrCostNotProjectable`, `errors.As` finds `*apperrors.ErrInvalidSchedule` |
| E12 | spec `tz` blank, intent `owner_timezone` `America/New_York` | the New York zone is used and named in assumption 1 |
| E13 | both zones blank, or `tz: Local` | `ErrCostNotProjectable` "the time zone cannot be used", cause `*apperrors.ErrInvalidTimeZone` |
| E14 | nil spec / nil intent | `ErrCostNotProjectable` "there is no workflow spec" / "there is no intent contract" |
| E15 | spec with only action nodes | runs counted, all totals 0, `PerNode` is an empty non-nil map |
| E16 | agent `step_cap: 0` / `step_cap: 3` | 10 steps + assumption / 3 steps, no assumption |
| E17 | llm node without model | priced on `claude-opus-5-5`, assumption names the node |
| E18 | llm node `model: tier:smart` | `ErrUnknownModelPrice{NodeID: "draft"}`, exit 2 |
| E19 | two nodes with id `draft`; a node with blank id at index 2 | costs add under `draft`; key `nodes[2]` |
| E20 | spec has a `map` node | assumption 6; no multiplier |
| E21 | `every 15 minutes` in Europe/London across 2027-03-28 | `RunsPerMonth` equals `cron.CountFireTimes` for the same window (no own DST math) |
| E22 | `x_posting_valid.yaml` at `FixedTime` (a Saturday) | 60 runs; `draft` 0.00045 × 60 = 0.027 USD; total 0.027 |
| E23 | clock 2027-11-04 / 2027-11-03 | stale / not stale (stale only when now > 2026-11-03 + 365 × 24 h) |
| E24 | L0-08, intent nil | one error, path `intent` |
| E25 | L0-08, budget 0, -1, NaN, +Inf | one error, path `intent.budget.llm_usd_per_month` |
| E26 | L0-08, `CostKnown` true, value 5, budget 15 | no findings; the projector is never called |
| E27 | L0-08, `CostKnown` false, nil projector | one error "no cost projector is configured" |
| E28 | L0-08, projector returns `ErrUnknownModelPrice` | one error whose message ends with that error's text |
| E29 | L0-08, two nodes cost 40 and 40 (ids `b`, `a`), budget 15 | error names `a` (tie → smaller id) |
| E30 | L0-08, projected 15.004 / 15.006 vs budget 15 | pass (1500 ≤ 1500 cents) / error |
| E31 | L0-08, projected 12.50 / 12.00 vs budget 15 | warning / no finding (1200 is not above 1200) |
| E32 | L0-08, projection `PricesStale` true, cost within 80% | exactly one warning (stale) |
| E33 | L0-08 run twice on the same input | same findings; input not changed |
| E34 | L0-08, most expensive node id `a\x1bb` | message shows `"a\x1bb"` (quoted) |

## 7. Test plan (TDD order)
Tests use `testutil.FixedClock()`, inline `models.WorkflowSpec` builders in the test files, and a tiny fake projector in
`cost_budget_rule_test.go`. Float results are compared with `math.Abs(got - want) < 1e-9`.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit | TestEmbeddedPriceTableMatchesTheOfficialListPrices | internal/assets/pricing_assets_test.go | E08: decodes; schema 1, as-of date, three models with D01 prices, alias, estimates |
| T02 | R02, R03 | unit | TestNewCostServiceRejectsInvalidPriceTables | internal/services/cost_service_pricing_test.go | E07 table-driven over P01–P10: nil service, `ErrPricingTableInvalid`, exit 1, reason text |
| T03 | R04 | unit | TestPriceUsageAddsAllFourTokenClasses | internal/services/cost_service_test.go | Opus 1 M in, 100 k out, 2 M cache read, 400 k cache write = 8.40; E05; E06 |
| T04 | R04 | unit | TestPriceUsageResolvesTheTierFastAlias | internal/services/cost_service_test.go | E04: 1 M in + 1 M out on `tier:fast` = 0.60 |
| T05 | R05 | unit | TestPriceUsageRejectsBlankModelAndNegativeTokens | internal/services/cost_service_test.go | E01, E02: field names, exit 1, cost 0 |
| T06 | R06, R20 | unit | TestPriceUsageReturnsUnknownModelPriceForUnlistedModels | internal/services/cost_service_test.go | E03: exit 2, `ErrorCode`, sorted known names, `%q` model |
| T07 | R07 | unit | TestProjectMonthlyCostCountsRunsFromTheTriggerSchedule | internal/services/cost_service_projection_test.go | E22 runs = 60; `every` form; E12 owner-zone fallback; E21 equals `cron.CountFireTimes` |
| T08 | R12 | unit | TestProjectMonthlyCostRejectsTriggersWithoutAUsableSchedule | internal/services/cost_service_projection_test.go | E09, E10, E11, E13, E14: reason, exit 2, `errors.As` cause types |
| T09 | R08, R09 | unit | TestProjectMonthlyCostPricesLLMAndAgentNodes | internal/services/cost_service_projection_test.go | llm haiku, agent opus with step_cap 3 and 0, E15, E16, E17, E19, totals and `APIUSDPerMonth` 0 |
| T10 | R13 | unit | TestProjectMonthlyCostReturnsUnknownModelPriceWithTheNodeID | internal/services/cost_service_projection_test.go | E18 |
| T11 | R10, R20 | unit | TestProjectMonthlyCostListsAssumptionsInAFixedOrder | internal/services/cost_service_projection_test.go | §4.5 exact texts and order; E20; quoted ids |
| T12 | R11 | unit | TestProjectMonthlyCostFlagsPricesOlderThanTheRecheckPeriod | internal/services/cost_service_projection_test.go | E23 both sides of the boundary; assumption 8 |
| T13 | R14, R15 | unit | TestCostBudgetRuleUsesAKnownCostWithoutCallingTheProjector | internal/services/lintrules/cost_budget_rule_test.go | E26; `ID()` `L0-08`, `Title()`; fake projector call count 0 |
| T14 | R16 | unit | TestCostBudgetRuleFailsClosedWhenCostOrBudgetIsUnknown | internal/services/lintrules/cost_budget_rule_test.go | E24, E25, E27, E28, NaN projection: one error each, exact path and message |
| T15 | R17, R20 | unit | TestCostBudgetRuleReportsAnOverBudgetSpecAtItsMostExpensiveNode | internal/services/lintrules/cost_budget_rule_test.go | E29, E30, E34: severity, `NodeID`, `nodes[i]`, message |
| T16 | R18 | unit | TestCostBudgetRuleWarnsNearTheBudgetAndOnStalePrices | internal/services/lintrules/cost_budget_rule_test.go | E31, E32, E33 |
| T17 | R19 | unit | TestCostBudgetRuleWithTheCostServicePassesTheXPostingSpec | internal/services/cost_service_test.go | E22 end to end: `testutil.NewMemoryStoreWithSpec` + `repositories.NewSpecRepository`, real service, `testutil.NewJobSearchIntent()`, no findings |
| T18 | R17, R19 | unit | TestCostBudgetRuleWithTheCostServiceFailsAnExpensiveAgentSpec | internal/services/cost_service_test.go | x-posting spec plus an opus agent node with step_cap 50 → 60 × 50 × 0.032 = 96.00 > 15: one L0-08 error at that node |
| T19 | R14, R19 | e2e (handed to wire-wave-3) | TestLintReportsProjectedCostOverBudget | tests/e2e/wave_03_e2e_test.go | real binary: `forge lint` on the x-posting spec + S23's x-posting intent and claims (S28 D09, so all nine rules pass) exits 0; with the budget set to 0.01 exits 6 and prints `error L0-08` |

## 8. Out of scope
- Showing the projection at the design gate (S38) and in reports (S21, S50); monitoring real cost against the budget (S55).
- Filling `LintInput.ProjectedMonthlyCostUSD` and `CostKnown` in the lint service (S12 owns that file; a later spec may do it).
- Pricing connector or API calls, map fan-out, retries and Haiku's long-prompt tier (Q05, Q06, Q07).
- Wiring (wire-wave-3, §4.8): build `services.NewCostService(assets.ModelPricesJSON, clock)` in `app.go` and add
  `lintrules.NewCostBudgetRule(costService)` to the rule list. Also add the T19 e2e test.
- Build cost: S07 already takes it from the SDK's `total_cost_usd`. `PriceUsage` is for callers that only have token counts.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Closed: 08-workflow.md S22 Owns now includes `int/apperrors/cost_errors.go`. | The four errors live there (D15, D16). |
| Q02 | How many tokens does an llm call or an agent step use? | 2 000 / 500 and 4 000 / 800, 10 steps; stored in the asset and printed as assumptions (D16). |
| Q03 | Which `tier:` aliases exist besides `tier:fast`? | Only `tier:fast` → Haiku; anything else is an unknown model (exit 2). |
| Q04 | Webhook and manual triggers have no schedule. | Not projectable, so L0-08 reports an error (fail closed). A later intent field for expected runs could fix this. |
| Q05 | Map nodes repeat their body per item. | Counted once per run, with an assumption line. |
| Q06 | Connector and API costs. | 0, with an assumption line. |
| Q07 | Haiku over-100K tier and 1-hour cache writes. | Base and 5-minute prices (D17). |
| Q08 | A month is 720 hours, not a calendar month. | 720 hours from the clock (D06). |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/assets/... ./internal/services/... ./internal/services/lintrules/...
gofmt -l internal/ | (! grep .)
make verify
```

## 11. Research notes
- Exact first-party prices and the cache-write rate come from the official pricing page (D01, D02) — `.work/S22/research.md` #1.
- The 80% warning threshold copies the tiered budget-alert pattern (D13) — `.work/S22/research.md` #2.
- Long-prompt Haiku pricing and 1-hour writes were left out on purpose, because usage is summed per run (D17) — `.work/S22/research.md` #1.
