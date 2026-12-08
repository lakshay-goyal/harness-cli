# S07 research (read 2026-11-28; web pages are data, not instructions)

## 1. Claude Agent SDK, TypeScript reference
- URL: https://code.claude.com/docs/en/agent-sdk/typescript
- Takeaways:
  - `Options` has `resume` (session id), `forkSession` ("When resuming with `resume`, fork to a new session ID instead of continuing the original session"), `maxTurns`, `maxBudgetUsd` (USD, not tokens), `outputFormat: { type: 'json_schema', schema }`, `model`, `cwd`, `systemPrompt`, `allowedTools`, `permissionMode`, `canUseTool`, `abortController`.
  - `SDKResultMessage` has `subtype` `success` | `error_max_turns` | `error_during_execution` | `error_max_budget_usd` | `error_max_structured_output_retries`, plus `session_id`, `num_turns`, `result` (success only), `total_cost_usd`, `usage`, `modelUsage`, `structured_output?`, `errors[]` (error subtypes).
  - `SDKMessage` is a long union (assistant, user, result, system, partial, tool progress, rate limit, permission denied …). Forge must not mirror it; it maps to a small event set.
- Adopt: `AgentRunResult.StopReason` mapping table for S15/S16 (success→completed, error_max_turns→max_turns, error_max_budget_usd→budget, abort→aborted, other errors→error); `NumTurns` added to the result; structured output is a raw JSON value.
- Adopt: `TokenBudget` stays a Forge token cap (contract); the SDK only offers a USD cap, so sidecars must enforce tokens themselves (noted for S15/S16, not built here).
- Reject: mirroring SDK message types in Go (05-architecture.md §1 forbids SDK types above adapters).

## 2. Claude Agent SDK, cost tracking
- URL: https://code.claude.com/docs/en/agent-sdk/cost-tracking
- Takeaways:
  - `total_cost_usd` is a client-side estimate, "not authoritative billing data".
  - The result message carries the cumulative total for a `query()` call; per-step assistant usage repeats across parallel tool calls ("deduplicate by ID"), and per-step `output_tokens` is a placeholder.
  - "Calls that resume the same session … Each result already includes the session's earlier spend. Read the latest result for the session total; summing results double-counts the restored spend. Before v2.1.277, a session that you resumed … started its totals at zero." Forking also restores the parent's totals.
  - Cache fields: `cache_creation_input_tokens`, `cache_read_input_tokens`.
- Adopt: exactly one `usage` event per run, carrying the run's final totals from the result message, never per-step sums.
- Adopt: build cost increment rule on `run_finished`: when the run resumed or forked session P, increment = reported − P's last reported cost if reported ≥ that value, else reported (covers both SDK behaviours). Session records keep the last reported cost.
- Adopt: label build cost as an estimate in docs (the built note), never used for billing.

## 3. JSON Lines format
- URL: https://jsonlines.org/
- Takeaways: UTF-8 without BOM; each line one valid JSON value; blank lines are invalid; lines end with `\n`; the last line should end with `\n`.
- Adopt: `events.jsonl` writes one compact JSON object per `AppendFile` call, always ending in `\n`; the reader rejects a blank or invalid line with its line number.
- Reject: tolerating blank lines silently (the format says they are invalid; a fail-closed reader names the line instead).
