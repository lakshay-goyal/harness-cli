# S75 research (2 searches, 2026-12-09)

1. https://arxiv.org/pdf/2604.11270 (Evaluating LLM Agents on Automated Software Analysis Tasks), read 2026-12-09 via search summary.
   Takeaway: ablate one principle at a time while holding backend, task set and budget fixed; label the full reference run separately.
   **adopt**: each ablation changes exactly one named thing; the baseline arm stays the unablated reference on the same tasks (S70 pairs).
2. https://arxiv.org/pdf/2507.02825 (Establishing Best Practices for Building Rigorous Agentic Benchmarks, ABC), read 2026-12-09.
   Takeaway: benchmark rigor needs reported configuration so results are not over-read.
   **adopt**: the ablation name is written into every record the run leaves (A/B verdict + reason, S67 run label, child event log).
3. https://docs.aws.amazon.com/appconfig/latest/userguide/appconfig-experimentation-about-running-an-experiment.html, read 2026-12-09.
   Takeaway: record treatment assignment; do not change flag logic mid-experiment; promote a winner only after analysis.
   **adopt**: the ablation is fixed for the whole A/B run (one value per request) and an ablated arm is never "promoted" (never `ship`).
   **reject**: percentage rollout / gradual exposure — not relevant to an offline bench.
