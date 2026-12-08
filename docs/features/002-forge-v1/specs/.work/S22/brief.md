# S22 brief · cost-projection-pricing

## Task row (08-workflow.md:45)
| S22 | cost-projection-pricing | REQ-NF03, REQ-F05 | depends S04, S05, S07, S10, S12 | wave 3 | standard |
Owns: `internal/models/cost.go`, `internal/assets/pricing/*`, `internal/assets/pricing_assets.go`, `internal/services/cost_service*`, `internal/services/lintrules/cost_budget_rule*`
NOTE: no apperrors file, no testutil file, no cli file owned.

## REQ cards (02-requirements.md)
- REQ-NF03 (§15, §5.2): build cost live; projected run cost at design gate. Usage accounting, pricing table, projection from schedule. Pricing math tests.
- REQ-F05 (§10.1): L0 lint every rule; one test per rule (pass+fail spec). L0-08 "Projected monthly cost <= budget — no surprise bills".

## SPEC-NOTES S22
Embedded pricing table (D08 models, prices from claude-api model table cached 2026-11-03, schema_version, re-check note); PriceUsage; ProjectMonthlyCost = CountFireTimes over 30 days in owner tz x llm/agent token estimates; L0-08 in cost_budget_rule.go.

## Decisions / answers
- decisions.md D08: builder/architect/researcher/interviewer claude-opus-5-5; helper calls claude-haiku-5-5; judge fallback claude-sonnet-5-5.
- 05-architecture §8.1 fail closed (unknown != pass). §2: internal/assets = go:embed only, one <area>_assets.go per area. lintrules: one rule per file, no I/O/logging.
- PRD §9.2 recency: pricing claims older than 12 months flagged for re-check.

## Contracts (06-contracts §5)
- S22: ModelPrice{Model; InputPerMillionUSD, OutputPerMillionUSD, CacheReadPerMillionUSD}; CostProjection{RunsPerMonth int; LLMUSDPerMonth, APIUSDPerMonth, TotalUSDPerMonth float64; PerNode map[string]float64; Assumptions []string}; CostService{PriceUsage(adapters.Usage)(float64,error); ProjectMonthlyCost(spec,intent)(models.CostProjection,error)}
- S12: Rule{ID,Title,Check(LintInput)[]models.LintFinding}; LintInput{Spec, Intent(nil if missing), Claims, Now, ProjectedMonthlyCostUSD, CostKnown(always false from S12 R08), TestIndex}. LintFinding{RuleID,Severity,NodeID,Path,Message}; LintSeverityError/Warning. DisplayName(text). Rule ids L0-08 projected-cost-within-budget. S12 Q06: rules fail closed on zero values. lintrules cannot import services (services imports lintrules).
- S10: cron.Parse(expr) (Schedule, error) accepts 5-field, "daily HH:MM", "weekday HH:MM", "every N minutes|hours"; CountFireTimes(schedule, loc, from, until) int; LoadZone(name) (*time.Location, error) rejects "" and Local; errors *cron.ScheduleError / *cron.ZoneError exit 2 (S10 D07, callers wrap).
- S07: adapters.Usage{Model; InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens int; CostUSD float64} in internal/adapters. Build cost uses SDK total_cost_usd (S07 D06: estimate).
- S04: IntentContract.OwnerTimezone, .Budget.LLMUSDPerMonth (required > 0), .Trigger.
- S05: WorkflowSpec.Trigger{Type, Cron, Every, Timezone(tz)}; SpecNode.Kind (llm, agent, map...), .Model ("tier:fast" in x_posting_valid), .StepCap; trigger types schedule/webhook/poll/manual; poll uses every.
- Exit codes: 1 internal, 2 invalid input, 6 check failed.
