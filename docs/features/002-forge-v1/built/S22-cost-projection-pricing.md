# S22 · Cost projection and pricing: what was built

S22 puts a price on a workflow. It adds an embedded price table, the pricing math, a monthly cost
projection from the trigger schedule, and lint rule L0-08 (projected cost within budget).
It adds no command: S38 (design gate) and S54 (verify) call it, and the wire-wave-3 spec registers it.

## Files by layer
| layer | file |
|---|---|
| model | `internal/models/cost.go` (`PriceTable`, `ModelPrice`, `CostEstimates`, `CostProjection`) |
| asset | `internal/assets/pricing/model_prices.json`, `internal/assets/pricing_assets.go` (`assets.ModelPricesJSON`) |
| errors | `internal/apperrors/cost_errors.go` (`ErrPricingTableInvalid`, `ErrInvalidUsage`, `ErrUnknownModelPrice`, `ErrCostNotProjectable`) |
| service | `internal/services/cost_service.go` (`NewCostService`, `PriceUsage`, `ProjectMonthlyCost` and helpers below them) |
| guards | `internal/services/cost_service_guards.go` (usage guard, projection-input guard, price table rules P02 to P10) |
| lint rule | `internal/services/lintrules/cost_budget_rule.go` (`NewCostBudgetRule`, `MonthlyCostProjector`) |

The spec's section 5 split the service into four files; D39 (beginner-first) merges them into the two above.

## Rules
- The price table is strict JSON; the first broken rule P01 to P10 names the error (exit 1).
- `PriceUsage` adds input, output, cache read and cache write tokens at the model's price and ignores `usage.CostUSD`.
  A model must match an id or the alias `tier:fast` exactly (unknown: exit 2, known names sorted).
- `ProjectMonthlyCost` counts runs with `cron.CountFireTimes` over 720 hours from the clock, in the trigger's zone
  (else the intent's owner zone), prices every `llm` node and `agent` node, and lists its assumptions in a fixed order.
  Webhook and manual triggers are not projectable (exit 2).
- L0-08 compares whole cents: error over budget (naming the most expensive node), warning above 80%,
  warning when prices are older than 365 days. Anything unknown is one error (fail closed).

## Data on disk
None. The price table is embedded in the binary.

## How to try it
```bash
go test ./internal/assets/... ./internal/services/... ./internal/services/lintrules/...
```
The CLI path (`forge lint` with L0-08) is wired and e2e tested by wire-wave-3 (T19).

## Checks
The vet failure in `internal/assets/pricing_assets_test.go` is fixed: the schema-version check is two plain checks.

## Decisions made while building
- The projection window is `[now, now + 720h)`: the cron package counts `(from, until]`, so both ends move back one
  nanosecond. This is what makes the x-posting spec 60 runs (the Monday run exactly at the end is left out).
- `priceNodeForMonth` also takes the node index (it is needed for the `nodes[i]` key of blank ids).
- The stale-price warning in L0-08 states 365 days as a constant, because `CostProjection` does not carry the period.
- The rule's helper is named `costNodePath` because `nodePath(index)` already exists in the package.
- `countRunsPerMonth` also returns the loaded `*time.Location` (instead of `startAssumptions` loading the zone a second time and ignoring the error).
- L0-08 compares whole cents with `cost*100 > budget*80` (`costBudgetWarningPercent`) instead of a 0.8 float ratio, to avoid float error.
- Non-spec helpers in package services carry a `cost` prefix so parallel specs cannot clash.
