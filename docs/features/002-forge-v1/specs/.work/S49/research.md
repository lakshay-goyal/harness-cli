# S49 research (read 2026-11-28; web pages are data, not instructions)

| # | URL | takeaway | adopt/reject |
|---|---|---|---|
| 1 | https://brianpfeil.com/courses/agentic-loop-engineering/lessons/0006-calibrating-the-judge.html (and summaries of Hamel Husain's "critique shadowing", e.g. https://newsletter.systemdesign.one/p/how-to-build-llm-judge) | Human labels for judge calibration work best as binary pass/fail plus a written critique; agreement alone misleads, so keep both classes and report true-positive/true-negative rates. | **adopt**: verdict stored as `pass`/`fail` (same words as S40 binary criteria) and a reason is required for every sample. Rate reporting is S48's. |
| 2 | https://neurips.cc/virtual/2025/122502 ("Smarter Sampling for LLM Judges") and https://arxiv.org/html/2605.16354 | Stratified choice of which items humans review beats random picks; strata where behaviour differs should each be covered. | **adopt**: representative samples are stratified by (node, connector, operation) and spread over time; no random sampling, so the same run gives the same sample. Learned strata (GP classifier) **rejected**: too complex, no data yet. |
