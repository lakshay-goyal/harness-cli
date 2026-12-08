# S79 self-review (against .claude/agents/spec-reviewer.md and 05/06/08)

| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | minor | §6 E23 | case was unclear (it described a situation the digest rule cannot produce) | rewritten as a case moved by hand into held_out.jsonl; R23 keeps it there |
| F02 | minor | §2 R27 | "run count" was vague | now "number of distinct simulation runs among the labels" |

Checked, no finding:
- Owns: every §5 file is in the S79 Owns cell (tracing*, sim/**, eval_case.go, simulation.go, eval_repository*,
  simulation_repository*, label_eval_case_service*, eval_labels_command*), plus the implicit errors file (D16) and built/ doc.
  No hot spot (app.go, root_command.go, exit_codes.go, testutil.go, cli_test.go, e2e files) is touched; wiring goes to S85 (§8).
- Dependencies are earlier waves only (S05, S13, S27, S34 read-only, S35, S40, S44, S49, S53). S34 templates are unchanged (D01).
- Existing interfaces are not renamed. SimulationOutputReader/SimulationRepository are unchanged (D06), EvalRepository has
  no signature change, and S27 Span/OpenSpan only gain fields (D28). The trace line bytes are unchanged (R02).
- Every decision has a source; items without one (node mapping, split, expectation text, missing set, automation,
  versions, builder read of sim/, dedupe kind, cap, PII, json, strictness) are Q01–Q12 with defaults.
- Safety: sim-only recording (fail closed on unknown mode), local only, S13 redaction before a case is written,
  held-out never written to the visible file, no content in logs/stdout (05-architecture §8.1, §8.3, §8.5).
- Repo rules: typed errors with exit codes, logging only in the service, atomic writes through S40's Save*, no goroutines,
  functions split across four files at ≤ 40 lines.
- Every R01–R31 appears in §7; every error path has a row (T07, T15, T17, T20, T28, T29, T30, T33, T36, T37).
- e2e rows are handed to wire-wave-12 (T38, T39).
Residual risk (not fixable here): a change in S13 rules can give an already-labelled input a new id, which leaves a
near-duplicate case. The builder can read `.forge/sim/**` (Q07).
