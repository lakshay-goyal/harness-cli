# S22 cases

## Design summary
- Asset internal/assets/pricing/model_prices.json (schema_version 1, source URL, prices_as_of 2026-11-03, recheck_after_days 365, default_model claude-opus-5-5, aliases {tier:fast: claude-haiku-5-5}, 3 models, estimates llm_call 2000/500, agent_step 4000/800, default_agent_steps 10). assets.ModelPricesJSON.
- NewCostService(pricingJSON, clock) (CostService, error): decode strict + guard table; pure afterwards, no logger (called inside lint Check, S12 Rule: no logging).
- PriceUsage: guard usage (blank model, negative tokens → ErrInvalidUsage exit 1); resolve exact id then alias; unknown → ErrUnknownModelPrice exit 2; sum 4 token classes / 1e6.
- ProjectMonthlyCost: guard nil spec/intent; trigger schedule|poll → cron.Parse(cron or every); webhook/manual → not projectable; zone = spec tz else owner tz → cron.LoadZone; window [now, now+720h); runs = CountFireTimes; llm = runs × llm_call estimate; agent = runs × step estimate × (step_cap or default 10); blank model → default model + assumption; map present → assumption; API 0 + assumption; stale prices → PricesStale + assumption.
- L0-08 NewCostBudgetRule(projector MonthlyCostProjector) in lintrules (local interface, no import of services). Uses input.CostKnown value first; else projector. Fail closed: nil intent, budget <= 0/NaN/Inf, nil projector, projection error, NaN projected → error finding. Compare in cents: > budget error (node = most expensive), > 80% warning, stale prices warning.

## Edge cases (checklist)
E01 Usage model blank → ErrInvalidUsage model, exit 1.
E02 Usage negative tokens → ErrInvalidUsage field, exit 1.
E03 Usage unknown model "gpt-x" / case "Claude-Opus-5-5" → ErrUnknownModelPrice exit 2, known list sorted.
E04 Usage alias "tier:fast" → haiku price.
E05 all-zero usage → 0, nil.
E06 usage.CostUSD set → ignored.
E07 pricing JSON corrupt / unknown field / trailing data / schema_version 2 / empty models / duplicate model / negative price / alias to unknown / default model unknown / bad date / zero estimates → ErrPricingTableInvalid exit 1.
E08 embedded asset decodes (guards production).
E09 webhook / manual trigger → ErrCostNotProjectable exit 2.
E10 schedule with neither cron nor every → not projectable.
E11 bad cron → not projectable, errors.As *cron.ScheduleError works.
E12 spec tz blank → owner tz; both blank → LoadZone "" rejected → not projectable (ZoneError cause).
E13 tz "Local" → not projectable.
E14 nil spec / nil intent → not projectable.
E15 spec without llm/agent nodes → total 0, PerNode empty non-nil.
E16 agent step_cap 0 → 10 steps + assumption; step_cap 3 → 3.
E17 llm without model → opus + assumption.
E18 llm with unknown model → ErrUnknownModelPrice with node id.
E19 duplicate node ids → costs add under one key; blank id → key nodes[i].
E20 map node present → assumption, no multiplier.
E21 DST: Europe/London across 2027-03-28 with every 15 minutes uses CountFireTimes result (no own math).
E22 FixedClock Saturday: x-posting 60 runs; draft haiku 0.00045/run → 0.027.
E23 prices older than 365 days (clock 2027-11-04) → PricesStale true + assumption; 2027-11-03 not stale (boundary: stale when now > asOf + 365 days).
E24 L0-08 nil intent → error finding path intent.
E25 L0-08 budget 0 / -1 / NaN / +Inf → error finding.
E26 L0-08 CostKnown true → projector not called; NaN projected → error finding.
E27 L0-08 nil projector, CostKnown false → error finding (fail closed).
E28 L0-08 projector error → one error finding with error text (quoted spec text via %q).
E29 L0-08 over budget → error, NodeID most expensive (tie → smaller id), path nodes[i].
E30 L0-08 exactly equal in cents → pass; 15.004 vs 15 → pass (cents); 15.006 → error.
E31 L0-08 > 80% → warning only; exactly 80% → no warning.
E32 L0-08 stale prices → warning.
E33 L0-08 Check does not mutate input / repeatable.
E34 node id with control chars in message → DisplayName.

## Open questions (safe default)
Q01 errors live in internal/services/cost_service_errors.go because S22 owns no apperrors file → recommend moving to apperrors/cost_errors.go (Owns change) in review.
Q02 token estimates per llm call / agent step have no product source → 2000/500 and 4000/800, 10 steps, all printed as assumptions and stored in the asset.
Q03 tier aliases: only tier:fast (S05 example) → claude-haiku-5-5 (D08 helper); others unknown → ErrUnknownModelPrice.
Q04 webhook/manual triggers → not projectable → L0-08 error (fail closed). Product may want an intent field for expected runs.
Q05 map fan-out not modelled (counted once) → assumption line.
Q06 connector/API cost → 0 + assumption.
Q07 Haiku >100K prompt tier, 1h cache writes not modelled → base/5m prices.
Q08 30-day window (720h) from clock(), not calendar month.
