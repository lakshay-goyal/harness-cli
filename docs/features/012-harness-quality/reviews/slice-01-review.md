# Review of slice 1 (e9f1652..427162a): 1 blocker, 3 majors, 10 minors

The price calculation is one piece of code, and all 16 mutations in it were caught. The problems are at the edges.

| Id | Severity | Place | Problem | Fix |
|---|---|---|---|---|
| F01 | blocker | `sidecars/typescript/package-lock.json:1400` | ac20584 changed one character of the hash of typescript 5.9.3, without a version change. A clean `npm ci` fails | Restore the file from e9f1652. Find out how it happened |
| F02 | major | `verify_mapper.go:27`, `verify_dto.go:12` | `HasUnknownCost` and `CostIsEstimate` are not copied: `forge verify --json` shows an estimate as exact and unknown as 0 | Both fields, a mapper test for all four |
| F03 | major | `monitor_service.go:531-546` | A run without priced spans gives "$0.00 of $15.00" and ok. Agent SDK products write no trace, so their limit never trips | D73 |
| F04 | major | tests | Untested rules: `monitor_service_guards.go:306`, `ship_rule.go:70`, `agent_service.go:129`, `build_service.go:508`, `pipeline_service.go:621`, `model_price_fetcher.go:117` | One short test each, red when the rule is removed |
| M1 | minor | `monitor_service_guards.go:297` | Known cost and unpriced tokens are each compared with the whole budget, together up to twice the budget | D74 |
| M2 | minor | `run_cost_service.go` `savedModelsOf` | A session of an older Forge counts earlier runs again when it is resumed | Start from the saved tokens, or say unknown for the session |
| M3 | minor | `model_price_service.go:110` | A date in the future blocks every refresh; an answer with one model replaces the whole list | A future date is stale; refuse a list that is much smaller |
| M4 | minor | `span_cost.go` `PriceSpan` | A failed call without tokens disappears behind a successful one | Keep the unknown mark |
| M5 | minor | `pipeline_service.go:621` | A second unknown phase shows "$0.00" | Judge each phase by itself |
| M6 | minor | `research_facet_service.go:720,850`, `design_service.go:934`, `spec_review_service.go:174`, `update_service.go:785`, `build_service.go:517` | Saved records and log lines lose the marks | Keep them |
| M7 | minor | `adapters_event_adapters.go:179` | `CostSourceLegacySDK` is never used | Old events with a blank source get it when they are loaded |
| M8 | minor | `cost_service.go:114,242` | The projection shows the date of the built-in table for a price of the OpenRouter list | Date of the source that was used |
| M9 | minor | cost files, `PriceUsage`, four `NewLoginService*`, `Run`, `Emit` | Hard to read, unused code, long functions | Tidy up without a change of behaviour |
| M10 | minor | `001-project-init/README.md:46`, docs | Wrong sentence; `model_prices_not_refreshed` is in no doc; redirect refusal and missing fetcher untested | Correct, document, test |
