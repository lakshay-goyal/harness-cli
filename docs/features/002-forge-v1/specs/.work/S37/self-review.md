# S37 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §3 D10 | cases.md planned `AddBuildCost`; S07 R19 already adds the cost from `run_finished` → double counting | fixed: cost flows through the EventSink only |
| F02 | major | §6/§7 | crash after the last decision save but before the gate had no case | fixed: E29, T27 |
| F03 | minor | header | spec also uses S04 `IntentService` and S08 `ProfileService` (earlier waves, not in the Depends cell) | kept; both are earlier-wave contracts (D11, D12); flagged in the final report |
| F04 | minor | §4.1 | `LoadOrAnalyzeGaps` and `--refresh` are additions to 06-contracts | allowed refinement (adds, renames nothing), D13 |
| F05 | minor | §7 T13 | testutil.FailingFileStore fails every write | test-file store wrapper failing one path (testutil not owned) |
Checked: every R in §7; every error path has a row; Owns respected (services gap_service*/brief_renderer*, schema json, gap_schema_assets.go, gap_errors.go, gap_dto.go, gap_mapper*, gaps_command*) + built note; no hot spots touched; exit codes from 06 §3 (7 ErrMustGapRejected, 4 conflict); gate/phase names from S03; S06 file formats unchanged; untrusted text as data (05 §8.2); e2e rows handed to wire-wave-5 (S45).
check_spec re-run: ok. VERDICT: pass
