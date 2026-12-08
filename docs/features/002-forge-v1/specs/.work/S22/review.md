# S22 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | D15, §4.6, §5 row 4, Q01 | (REFINEMENTS REVIEW FLAG; D16) The four typed errors were placed in `internal/services/cost_service_errors.go`; typed errors live only in `internal/apperrors`, and 08-workflow.md S22 Owns now includes `int/apperrors/cost_errors.go`. | Moved to `internal/apperrors/cost_errors.go` in D15, §4.6 and §5 row 4; services use `apperrors.NewErrXxx`; Q01 closed. |
| F02 | major | §4.6 reasons, E11, E13 | (R2 cross-spec item) Causes named `*cron.ScheduleError` and `*cron.ZoneError`; S10 now returns `*apperrors.ErrInvalidSchedule` (R05/R06) and `*apperrors.ErrInvalidTimeZone` (R16), same exit/error codes. | Replaced everywhere (§4.6, E11, E13); T08's `errors.As` targets follow. |
| F03 | major | T19 | e2e row named `tests/e2e/forge_e2e_test.go`, a hot-spot file no feature or wire spec may edit (05-architecture.md §3.2), and used the job-search intent, which fails other L0 rules once all nine are wired. | Now `tests/e2e/wave_03_e2e_test.go` with S23's x-posting intent and claims, matching S28 D09 and T06. |
| F04 | minor | D07 | The service decodes the embedded pricing JSON itself instead of a repository. Bytes come from `embed`, not a FileStore; sourced precedent (S14). | Left. |
| C01 | check | §4.3, §4.7 | Names from S12 (`lintrules.Rule`, `LintInput{Spec, Intent, ProjectedMonthlyCostUSD, CostKnown}`, `DisplayName`, finding `Severity/NodeID/Path`), S10 (`cron.Parse`, `cron.LoadZone`, `cron.CountFireTimes`), S05 (`SpecTrigger.Cron/Every`, `SpecNode.StepCap`, `testutil.NewMemoryStoreWithSpec`), S04 (`OwnerTimezone`, `Budget.LLMUSDPerMonth`, `testutil.NewJobSearchIntent`) and S07 (`adapters.Usage`) exist; S28 wires `NewCostService(assets.ModelPricesJSON, time.Now)` and `NewCostBudgetRule(costService)` as §4.8 says. | OK. |
| C02 | check | numbers | T03 8.40, T04 0.60, R19/E22 0.027, T18 96.00 recomputed from §4.2 prices: correct. | OK. |
| C03 | check | safety | Unknown cost, budget, projector or trigger is one `error` finding (fail closed); spec text quoted or `DisplayName`d. | OK. |

VERDICT: pass
