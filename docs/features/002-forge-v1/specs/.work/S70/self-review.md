# S70 self-review (spec-reviewer list + 05/06/08)
| id | sev | section | problem | fix |
|---|---|---|---|---|
| F01 | major | R16/E23 | a started arm cancelled mid-run had no defined status | R16, E23: runner context error -> not_run (reason cancelled) — fixed |
| F02 | major | §7 T16 | concurrent fake recording would need sync in tests | T16 fake records nothing — fixed |
| F03 | minor | §9 Q01 | bench root comes from unwritten S67 | Q01 names the assumed `.forge-bench` root — fixed |
| F04 | minor | §5 | Owns cell lacks request/repo/DTO/mapper | Q05 asks orchestrator for an Owns extension (D18 precedent) — open |
| F05 | minor | §4.4 | OpenTaskRepository is a func field | same pattern as the injected clock; tests swap it — kept |
Checked: no contract renamed (06 §1 command kept, flags added); exit codes match 06 §3; RunBounded only (05 §6);
fail-closed everywhere (05 §8.1); no e2e test written (T31 handed to S71); every R in §7. VERDICT: pass after fixes.
## Second pass (S67 landed while writing)
- F06 major: spec assumed a per-task runner port; S67 §4 exposes `LoadBenchTasks` + `RunTasks(ctx, options, tasks)`. Realigned:
  one `RunTasks` call per arm per pair (one task), S67 filter/guards/errors passed through, results in `<out>/ab/<run-id>/`
  via the project store, R21 for S67 option errors. Removed OpenTaskRepository, bench root, ErrBenchABNoTasks/TaskInvalid. Fixed.
- Only S66 remains assumed (Q02). check_spec re-run: ok.
- F07 major: S66 landed; scoring realigned to ScoreRun per one-task run + BuildScorecardHeadline per arm; ship rule over the 14 ScorecardHeadline fields; S66 infra_blocked rows block the pair. Fixed; check ok.
