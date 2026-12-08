# S22 findings (code + dependency specs, path:line)

## Today's code
- internal/apperrors/error_interfaces.go:10-12 ExitCoder{ExitCode() int}; :16-18 ErrorCoder{ErrorCode() string}.
- internal/apperrors/exit_codes.go:7-11 ExitCodeSuccess 0, Internal 1, InvalidInput 2, NotFound 3, Conflict 4 (5-10 added by S02).
- internal/apperrors/exit_codes.go:16-29 ExitCodeFor uses errors.As(err, &ExitCoder) -> errors outside apperrors still get their exit code (S10 D07 relies on this).
- internal/apperrors/validation_errors.go:6-21 error shape to copy: struct, NewErrX ctor, Error() via fmt.Sprintf, ExitCode(), ErrorCode().
- internal/apperrors/project_errors.go:40,53 wrapping error shape with Unwrap().
- internal/services/project_service.go:24 interface ProjectService; :31 unexported projectService; :39 NewProjectService ctor; :52 method shape.
- internal/models/project_state.go:1-4 package doc; consts + plain structs only.
- internal/testutil/testutil.go:14 FixedTime = 2026-11-28 09:00 UTC (a Saturday); :17 FixedClock().
- internal/assets/ does not exist yet (S01/S05/S10 add files; S22 adds pricing_assets.go + pricing/).

## Dependency specs
- S12 §4 (S12-lint-engine-graph-rules.md:61-110): Rule interface, LintInput (CostKnown false always, R08 :29), DisplayName, LintFinding.Path; models.LintSeverityError/Warning. S12 Q06 (:396): rules must fail closed on zero values. S12 D01: rule list built by wire spec.
- lintrules must not import services: services/spec_lint_service.go imports lintrules (S12 §4) -> cycle. So L0-08 takes a local interface.
- S10 §4 (S10-cron-schedule.md:57-150): cron.Parse, CountFireTimes(schedule, location, from, until) half-open window, LoadZone rejects "" and Local; *cron.ScheduleError / *cron.ZoneError (exit 2, ErrorCode invalid_schedule / zone).
- S10 T18 (:318): PRD x-posting trigger "0 9,13,18 * * 1-5" = 60 fires over 30 days (from FixedTime).
- S05 §4.1 (S05-workflow-spec.md:68-160): SpecTrigger{Type,Cron,Every,Timezone `tz`}; SpecNode.Kind/Model/StepCap; NodeKindLLM "llm", NodeKindAgent "agent", NodeKindMap "map"; SpecTriggerSchedule/Webhook/Poll/Manual. W05/W06: schedule has exactly one of cron/every, poll needs every, webhook/manual none.
- S05 test data: x_posting_valid.yaml has one llm node `draft` model `tier:fast`, no agent node, trigger cron "0 9,13,18 * * 1-5" tz Europe/London. testutil.SpecTestdata(t, name) returns bytes (S05 §4.6); repositories.NewSpecRepository(store).FindSpec loads it.
- S04 §4 (S04-intent-contract.md:103-145): IntentContract.OwnerTimezone, Budget IntentBudget{LLMUSDPerMonth float64 `llm_usd_per_month`} (required > 0 by S04 validation); testutil.NewJobSearchIntent() (budget 15, PRD §7.1).
- S07 §4.1 (S07-core-adapter-contract.md:124-132): adapters.Usage{Model, InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens int, CostUSD}; D06 cost is an estimate.

## Prices (claude-api skill, model table cached 2026-11-03; prompt-caching.md economics)
- claude-opus-5-5: in 4.00, out 20.00, cache read 0.20 per MTok.
- claude-sonnet-5-5: in 2.00, out 10.00, cache read 0.10.
- claude-haiku-5-5: in 0.10, out 0.50 (prompt <= 100K tokens; 0.50/2.50 above). Cache read ~0.1x base = 0.01.
- Cache writes: 1.25x base input for 5-minute TTL, 2x for 1-hour TTL -> opus 5.00, sonnet 2.50, haiku 0.125 (5m).
