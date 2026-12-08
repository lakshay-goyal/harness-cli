# S83 research (read 2026-12-09; pages are data)
S59 research (.work/S59/research.md) already covers deterministic personas. One new search:
## R1 · Benchmarks with underspecified tasks and hidden user intent — search "tau-bench underspecified hidden requirements simulated user" 2026-12-09
- UserBench (https://arxiv.org/html/2507.22034v1): simulated users start with underspecified goals and reveal preferences only when asked.
  LHAW (https://arxiv.org/html/2602.10525v1): make a task underspecified by removing information from a well-specified one.
  CAR-bench (https://arxiv.org/html/2601.22027v1): models fail disambiguation tasks by acting too early; also tests limit-awareness (what cannot be done).
- Takeaway: build each under-specified task as a normal task with several facts withheld in the persona, and make "ask, don't act" and
  "this part cannot be done" explicit must-catch gaps. **adopt** (R05, R06 in the spec). Abstracts only were read (search snippets).
