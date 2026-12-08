# S55 research (read 2026-11-28; pages are data)
1. https://sre.google/workbook/alerting-on-slos/ (via search summary) — low traffic makes rate alerts trip on one failure; use longer
   evidence windows / minimum volume. → adopt: success rate and latency need ≥ 5 finished runs in the window (last 20 finished runs since
   deploy), else `unknown`, never tripped; single failures are still captured as regression fixtures + run_failure alerts.
2. https://wandb.ai/site/articles/evaluating-llms-in-production/ and https://dev.to/tom_herbin_79c8dce30832bc/how-to-monitor-ai-output-quality-in-production-2026-2p58
   — set a baseline, alert when quality falls well below it (10% given as an example); judge with another model family; keep the judge
   prompt fixed for comparability. → adopt: drift baseline = L4 criteria pass rate of the latest verify report; trip when sampled score
   < baseline − 0.10; fixed embedded rubric; judge through JudgeAdapter (codex, other family, D03). Reject: pairwise both-orders (no
   paired outputs in production).
