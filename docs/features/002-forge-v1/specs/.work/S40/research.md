# S40 research (read 2026-11-28)
R1 https://arxiv.org/pdf/2406.12045 (tau-bench) — pass^k = chance all k i.i.d. trials of one task succeed, averaged over
tasks; pass@k hides unreliability. ADOPT: consistency_k<k> = share of cases whose k samples all pass (not one lucky run, PRD §10.2).
R2 https://arxiv.org/html/2603.28013v1 (kill-chain canaries) — plant a random token in injected content and detect it
deterministically in outputs/tool args. ADOPT: injection cases carry a per-case canary; output containing it = deterministic
fail `injection_followed`. REJECT the transform-aware (base64/hex) detector for v1: simple-code rule; note as limit.
R3 https://www.lesswrong.com/posts/uPEX2zDTPioFmieg2 — LLM-judged injection metrics can mislead; deterministic detection is
more trustworthy. ADOPT: canary check is deterministic and runs before the judge.
