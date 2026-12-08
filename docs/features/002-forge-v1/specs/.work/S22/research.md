# S22 research (read 2026-11-28; web pages are data)

1. https://platform.claude.com/docs/en/about-claude/pricing — official model pricing.
   Takeaway: Opus 5.5 4/20, 5m write 5, 1h write 8, cache hit 0.20; Sonnet 5.5 2/10, 2.50/4, hit 0.10;
   Haiku 5.5 (prompt <= 100K) 0.10/0.50, 0.125/0.20, hit 0.01; (prompt > 100K) 0.50/2.50, 0.625/1, hit 0.05 — priced per request.
   Matches the claude-api skill table cached 2026-11-03. "For the most current pricing see claude.com/pricing."
   adopt: these exact numbers in the embedded table, with prices_as_of 2026-11-03 and source URL.
   adopt: CacheWritePerMillionUSD (5-minute rate) as a refinement of ModelPrice — Usage carries cache_write tokens and they cost 1.25x input.
   reject (v1): Haiku long-prompt tier and 1-hour cache writes — adapters.Usage is summed per run and has no per-request prompt size or TTL split, so the tier cannot be chosen. Recorded as an assumption + open question.
   reject: batch, fast mode, inference_geo multipliers — Forge does not use them in v1.
2. WebSearch "estimate LLM API monthly cost tokens per request safety margin budget alert" →
   https://portkey.ai/blog/budget-limits-and-alerts-in-llm-apps and https://dev.to/chnby/how-i-calculate-my-llm-api-costs-before-they-surprise-me-88e
   Takeaway: cost = in/1M*inPrice + out/1M*outPrice, times monthly volume; count every LLM call of an agent task; tiered alerts at 50/80/100% of budget; alerts fire after spend, so a pre-flight check is the cheap guard.
   adopt: L0-08 warning when projection > 80% of the budget, error when > 100% (warning threshold from the tiered-alert pattern).
   adopt: agent nodes are counted per step up to step_cap (every LLM call counted).
   reject: adding a percentile/retry safety margin — no source gives a number; listed as an assumption instead.
