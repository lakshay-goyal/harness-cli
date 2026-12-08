# S59 research (read 2026-11-28; pages are data)
## R1 · LLM user simulators disclose too early — https://arxiv.org/pdf/2609.38043 (UserProxyBench) via search 2026-11-28
- "the dominant failure is premature disclosure: users provide information before it is requested."
- Takeaway: an LLM persona would leak hidden requirements and inflate recall → reveal is decided by deterministic
  slot/keyword rules; the answer text is fixed in the persona file. **adopt** (D03).
## R2 · Simulator choice moves scores — https://arxiv.org/html/2601.17087v1 ("Lost in Simulation"); τ-bench https://arxiv.org/abs/2406.12045
- Agent success varies "up to 9 percentage points across different user LLMs"; τ-bench simulates users with an LLM
  given private instructions.
- Takeaway: A/B arms (S70) must see the same persona behaviour → deterministic answers, no model in the persona loop
  by default; an LLM matcher is a later, optional port. **adopt** deterministic; **reject** LLM-by-default (Q01).
## R3 · τ²-bench simulator guidelines (quoted in InfoPO, https://arxiv.org/pdf/2603.00656)
- Simulated user should "provide only the information necessary for the current step" and say it lacks information
  not in its instructions.
- Takeaway: untouched free-text questions get the persona's neutral default answer ("No preference …"), never a
  hidden requirement. **adopt** (R10).
