# Slice 1: true cost

Ledger: S08-001 to S08-009, S08-011 to S08-013, S08-068, S08-069, S08-070, S08-076 (S08-010 moves to slice 2, with the judge event sink).
Spec: S08 Part B, section 1 and Tests. Rules: `AGENTS.md`, `.claude/rules/*`, the `migration` skill for stored files.

## Facts found (cause of the wrong numbers)
- SDK `total_cost_usd` uses Claude prices and is cumulative for a resumed session (`sdk.d.ts:6396`).
- SDK `usage` is the MAIN LOOP ONLY, per run. `modelUsage` has every helper call (web page reading, subagents), per model,
  cumulative over a resumed session, and has `thinkingTokens` (`sdk.d.ts:1566`, `:6400`). This explains S08-007.
- `computeCostIncrement` (`internal/services/shared/event_log_service.go:210`) compares SDK totals. `PriceUsage`
  (`cost_service.go:50`) has no production caller. Sidecar usage: `sidecars/typescript/src/result_mapper.ts:72`,
  `sidecars/python/forge_sidecar/result_mapper.py:75`. Adapter: `coreadapters/sidecar_core_adapter.go:401`.

## Design (binding)
1. **Sidecars + protocol schema + conformance:** usage gets optional `session_models`: a list of `{model, input_tokens,
   output_tokens, thinking_tokens, cache_read_tokens, cache_write_tokens}` from `modelUsage` (session totals). Absent when the
   SDK gives none. Also send `num_turns` now if trivial (else slice 2).
2. **`types.Usage`** keeps `CostUSD float64` and gets `CostSource string` (`openrouter_list_price`, `claude_list_price`,
   `unknown`, `legacy_sdk`), `ThinkingTokens`, `SessionCostUSD`, `SessionModels`. Fallback of the spec, because a pointer
   touches 13 production readers. `run_finished` data gets `run_cost_usd` and `session_cost_usd` as `*float64`: null when unknown.
3. **One pricer**, interface in `internal/types`, implementation in `internal/services/shared/run_cost_service.go`,
   injected into the sidecar core adapter in `app.go`: run tokens per model = session totals − totals saved in the resumed
   session's record (a smaller total = started again, take it whole); no `session_models` = use `usage` as it is; price every
   model; one unknown model or zero tokens in all = `unknown`, cost 0. A non-Claude model never gets the SDK figure.
4. `computeCostIncrement`: a usage with a source uses its own run cost. A blank source keeps the old rule (legacy data).
   `SessionRecord` saves session models and session cost.
5. **Prices:** `GET https://openrouter.ai/api/v1/models`, no key, no project data, 15 s timeout, adapter next to
   `openrouteradapters/key_checker.go`. Saved by a repository in `<FORGE_HOME or ~/.forge>/cache/model_prices.json`
   (`config/memory_config.go:47`): id, input, output, cache prices, date. Fetched at `forge login`; refreshed when older than 7
   days at session start. A failed fetch logs a warning, keeps the old list, never fails login. Order: OpenRouter list,
   then embedded Claude list for Claude ids. `ToOpenRouterModel` maps ids. Cost projection uses the same lookup.
6. **Legacy:** old events and an old `build_cost_usd` in `state.json` are `legacy_sdk`, kept in their own field and shown
   on their own line, never added to new totals.
7. **Unknown price:** totals show "unknown (N tokens)" beside the known sum in status, `/cost`, build and bench output.
   Monitor `llm_cost` (`monitor_service.go:446`, `monitor_service_guards.go:250`): spans with unknown cost count against a token
   limit = budget in USD / highest known price per token. Find every other USD limit and treat it the same way.
8. **Products:** trace spans of both runtimes carry `cost_source`; a CrewAI step with 0 tokens is `unknown`
   (`assets/python/project/crewai/orchestrator.py:82`).

## Tests (red first)
| Row | Test |
|---|---|
| T1 | Demo numbers: `a` = 55093/11879/62208 tokens, SDK 0.4703936; `a-lint-repair` resumes it, 66921/18086/0, SDK 1.0997976. With Opus list price the run costs 0.629404 and the session 1.0997976 |
| T2 | Qwen tokens with a known Qwen price give that price. Unknown model: source `unknown`, event fields null, build total unchanged and shown as unknown |
| T3 | Session models: helper model tokens are counted; a resumed run subtracts the saved totals; a smaller total is taken whole |
| T4 | Both sidecars map `modelUsage`; missing or odd values are safe; conformance case passes in both |
| T5 | Price fetch: request has no Authorization header and no project data; saved file; refresh after 7 days only; failure keeps the old list; login still exits 0 |
| T6 | Old `state.json` and old events load; legacy cost is separate |
| T7 | Monitor: unknown cost over the token limit alerts; under it does not; never counted as free |
| T8 | CrewAI 0 tokens gives `unknown` in the span; TypeScript and Python runtimes agree |

## Live proof (validator, at most 1 USD)
Five small live runs through the real sidecar with the key of `../forge-live` (never print it). Compare with the change of
`usage` in `GET /api/v1/key`, or with `/api/v1/generation`. Within 5%. Write the finding into S08 section 1 step 3.

## Out of scope
Judge events, `model_call` events, heartbeat (slice 2). The `.forge` layout (slice 31). Thinking levels (slice 11).
