# S47 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | problem | resolution |
|---|---|---|---|---|
| F01 | major | §5 row 1 | apperrors file outside Owns | kept as new per-domain file, flagged Q01 for orchestrator (same fix as S22) |
| F02 | minor | §8 | wiring named only S61; S53 (wire-wave-6) builds wave-6 services | fixed: S53 builds, S61 passes to verify + T20 |
| F03 | minor | §4.3 | ScoreMatrix added to 06-contracts service | refinement, not rename (D01); BuildMatrix kept exactly |
| F04 | ok | §2 | every behaviour/error EARS; every R in §7 | check_spec ok |
| F05 | ok | safety | fail-closed: missing/skipped -> unknown, no-node-test -> unknown, infra kept as error_infra | 05-arch §8.1 |
| F06 | ok | parallel | depends only on S04/S05/S06/S21 (earlier waves); no hot spots | 05-arch §3.2 |
| F07 | minor | §3 D08 | gap->node mapping is a convention, not a spec field | recorded Q03 with safe default |
VERDICT: pass (F01 needs orchestrator Owns extension)
