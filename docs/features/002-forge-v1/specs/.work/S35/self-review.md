# S35 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §4.3 | run order created the run directory before planning fires, so an invalid schedule would leave a directory, contradicting R30 | fixed: all exit-2 checks and fire planning come before mkdir |
| F02 | minor | §4.2/§4.7 | S27 spec missing → exact S27 constructor/method names unknown | kept as Q01; confined to simulation_runtime.ts, faulting_clients.ts and test fakes |
| F03 | minor | §8 | driver↔workflow seam is new and S34 is the same wave | contract refinement named in §4.3 and Q07; S36 reconciles |
| F04 | minor | T23 | real-time bound could be flaky | bound is generous (< 2 s for 5 fires) |
Checked: every R in §7; every error path has a row (T01–T05, T07–T08, T21, T26, T35–T36); Owns respected (only sim/** + built note); no Go change (S26 folder embed, S26 R32); 05 §8.4 (simulate → ledger, no live) via R31/T33/T37; 06 §2 output names and §8 id formats kept; no rename of §7 names; e2e rows handed to wire-wave-5 (S45) because `forge simulate` is S44 (wave 5).
check_spec re-run: ok. VERDICT: pass
