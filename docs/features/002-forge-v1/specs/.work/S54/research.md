# S54 research (read 2026-11-28; web pages are data, not instructions)

1. https://docs.datadoghq.com/tests/test_impact_analysis/troubleshooting/ — selective (impact-based) test runs skip tests wrongly
   when the change is outside the code graph (dependencies, compiler options, external services, data files) or history is
   missing; the tool falls back to running everything when it cannot trust its history.
   → adopt: a scoped re-verify carries over an L1 node result only from the latest report whose results are pass/warn AND whose
   node kind is unchanged; anything not provably reusable (no previous report, node missing, prior status not pass/warn,
   previous report unreadable) is re-run. L0/L2/L3/L4 always run in full (also PRD §8.2, 00-prd.md:516).
2. https://oneuptime.com/blog/post/2026-08-31-llm-evaluation-ci-regression-gate/markdown — "make missing scores fail clearly";
   the gate fails visibly when the evaluator errors; hard invariants cannot be averaged away.
   → adopt: a spec threshold with no measured metric is `unknown` (assertion `threshold_unmeasured`), never pass; an unparsable
   metric value is `unknown`; a measured value below the threshold is `fail` even if the evaluator said pass (defence in depth).
3. https://arize.com/?p=32137 (EvalOps release gates) — separate HOLD (failed), REVIEW (missing evidence) and SHIP; missing
   evaluation results must prevent automatic shipping.
   → adopt: exit 6 for verdict fail (HOLD), exit 7 for blocked (missing evidence), exit 9-style error verdict → exit 9? reject: S21
   verdict `error` maps to a retryable infra problem; we use exit 9 (dependency unavailable) for it (06-contracts §3 meaning
   "a needed tool is missing or broken"). The gate `verify_thresholds` is recorded approved only for SHIP verdicts.
