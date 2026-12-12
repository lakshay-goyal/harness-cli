# 009 · Stop the research rerun loop

## Description (as given)

Stop the research rerun loop with three fixes.

1. **Judge model mismatch.** The quote verifier passes `HelperModel` (the OpenRouter login model, for example
   `deepseek/deepseek-v4.1-flash`) to the codex judge as `codex --model <id>`
   (`internal/adapters/judgeadapters/codex_judge_adapter.go:183`, `internal/services/research/quote_verifier_service.go:414`).
   Codex cannot serve that model, so the judge fails three times in a row and quote verification aborts.
   Do not pass a non-codex model id to codex: give the judge its own model setting, or let codex use its default.
2. **Fail-soft quote verifier.** Today one abort (three judge failures in a row, `quote_verifier_service.go:393`)
   loses every check, because claims are saved only at the end (`quote_verifier_service.go:181`). Mark the claim
   `judge_error` / unverified and carry on, save progress per claim, and still let the research phase go on to the
   gap analysis.
3. **Honest `run_research` result.** In `internal/services/agent/agent_tools.go:165`, when the facets are done and only
   verification or the gap analysis failed, the result must say so and tell the agent to retry without
   `from_scratch`. The agent must not use `from_scratch` to recover from a failure (require the user's confirmation,
   or drop it from the agent tool). The agent system prompt (`internal/assets/agent/system_prompt.md`) must say:
   never re-run a step that already produced results, and stop and tell the person when the same tool fails twice.

### Evidence (project `gmail_agents/.forge`, 2026-12-13)

- Research ran three full times (6 researchers each): 118 WebSearch + 201 WebFetch calls, $13.75 spent against a
  $2/month budget; the phase is still `running`.
- All 96 claims in `research/claims.jsonl` are `unverified`; `research/pages/` gained only 1–2 pages per batch.
- Claim ids restart at C1 each batch, so every re-run used `from_scratch` and wiped the earlier claims.
- The user asked the agent to focus on implementation; it kept calling `run_research` instead.

## Source

Typed by the human on 2026-12-13 (after an analysis of `gmail_agents/.forge` events and state in a Claude Code session).
