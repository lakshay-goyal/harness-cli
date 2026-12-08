# S75 self-review

## Round 1 (first version) — spec-reviewer, verdict fix
F01–F11 fixed (import cycle, runner interface, event log type, D05 source, builder errors, tests). See git history of this file's earlier text.

## Round 2 (revision after decisions.md D30) — spec-reviewer, fresh context, verdict fix
Reviewer confirmed both ablations reach simulate and every changed file is in Owns except one S07 test.
| id | sev | finding | fix |
|---|---|---|---|
| F01 | major | R20 approved the gate on a pass verdict even with an inner error (save failure) | R20 only when inner error nil; R21 handles every non-cancel error; T10 row |
| F02 | major | ablated gates could reach `forge deploy` on a real project | R36 + D16 + Q13: `--ablation` only inside a `.forge-bench-workspace`; T36a; E27 |
| F03 | major | S07 test file (twelve types) outside Owns breaks make verify | Q08 marked blocking; needs an orchestrator Owns note |
| F04 | major | missing error-path tests for R14, R20, R24 | T10, T15, T17 failing-fake rows |
| F05 | minor | E15 exit code | exit 7 via S62 R19; 6 only with zero tries |
| F06 | minor | nil report left verify running | R21 blocks with the error code; E26 |
| F07 | minor | "D30 item n" citations | quoted D30 wording, Q03/Q05 |
| F08 | minor | errors credited to S37 | credited to S06 |
| F09 | minor | reference.json example lacked schema_version | S06 R11 format |
| F10 | minor | T02 mapping | R03, R09, R15, R29 |
| F11 | minor | phase rules only faked | T16a with the real S03 PhaseService |
check_spec re-run: ok. A third review was not run.
