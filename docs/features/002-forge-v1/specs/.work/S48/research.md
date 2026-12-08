# S48 research (read 2026-11-28)
1. https://developers.openai.com/codex/noninteractive — `codex exec --output-schema <file>` constrains the final answer; reports agree the provider needs `additionalProperties: false` on every object and every key in `required`.
   adopt: holistic_verdict.schema.json is strict (all keys required, additionalProperties false, enums), so codex never rejects it; Go re-checks it anyway.
2. https://arize.com/blog/measuring-human-llm-judge-alignment/ — report raw percent agreement with a chance-corrected statistic; kappa has a prevalence paradox.
   adopt: judge_human_agreement = percent agreement (PRD §10.6 field), and the judge record keeps the 2x2 counts so kappa can be computed later. reject: kappa in the report now (not in the PRD).
3. https://arxiv.org/pdf/2606.00093 — how abstentions and invalid outputs are pooled moves agreement a lot.
   adopt: only labelled outputs the judge rated count; the count is shown in the note; zero compared -> agreement absent (unknown), never 0 or 1.
