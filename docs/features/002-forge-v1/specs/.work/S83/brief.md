# S83 brief
Task row (08-workflow.md:110): S83 forgebench-seed-expansion · REQ-C23 · depends S59, S66 · wave 12 · standard ·
Owns `int/assets/bench/**`, `int/assets/bench_assets*`, `int/repositories/bench_task_repository_test.go`.
REQ-C23 (02-requirements.md:83): ForgeBench v0 has 20 tasks with personas across the §11.1 categories, easy to hard, incl. under-specified and partly infeasible.
Gap brief (GAP-BRIEF.md S83): fifteen tasks in S59's exact format; persona, hidden reqs, must-catch gaps, reference spec passing S05 CheckSpec, oracle rules S44 parses, persona `gates:` block (D25); table per task is enough; update S59 seed count tests to twenty.
Decisions: D27 (coverage audit), D28 (wave 12 may change earlier files only if Owns lists them; "their count tests"), D25/D26 (persona gates).
Contracts: S59 §4.1 models, §4.3 repository, §4.4 seed table, §4.5 CheckPersona, §4.6 matching. S05 §4.4 W01-W33. S44 §4.3 grammar.
PRD: §11.1 (00-prd.md:666-671), §12 examples, §14 use policy (spam, platform manipulation, scraping), §17 M3.
