# S74 review (fresh-context reviewer, 2026-12-09)

Read: S74 §1–§9, GAP-BRIEF S74, REQ-C15, D27–D36, 08-workflow S74 row, CROSS-SPEC wave-12 lines for S74, S02 §4 FileStore, S03/S21/S49/S51/S55 §4 names (grep), `internal/storage/file_store.go`, `internal/storage/local_file_store.go`.
Dependency names confirmed: `FindLatestReport` (S21:353), `FindDeployment`/`ListRunIndexEntries`/`RunIndexEntry` (S51:142,422,429), `FindAcceptanceLabels`/`Session` (S49:126-174), `CheckSuccessRate`/`DefaultMonitorThresholds`/`MonitorStatusTripped` (S55:75,247,257), `GateSimulationAccepted`/`DecidedBy` (S03:114,174), `ProjectStateExists` (project_repository.go:60), `NewErrInvalidInput` (validation_errors.go:12). All deps are earlier waves. §5 stays inside the Owns cell (+ D16 errors file).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | block | R04, §4.2, E32, T02, T21 | The read-only wrapper refused only `WriteFile` and `AppendFile`. S02's `FileStore` (S02:94-107) also has `DeleteFile`, so a bug could delete a file in a measured project, and the wrapper would not even satisfy the interface as specified. | R04 now names every write method (`WriteFile`, `AppendFile`, `DeleteFile`), refused without calling the inner store; §4.2 cites S02's interface and says a future write method must be refused; E32/T02 cover all three with a counting inner store; T21 counts deletes too. |
| F02 | major | R11, R12, D05, D06 | "Still running" and "outputs accepted" rules read as requirements/decisions with spec sources; they are defaults with no PRD source (CROSS-SPEC wave-12: S74 Q01/Q03). | R11/R12 now start with "Default pending Q01/Q03: the PRD does not define …"; D05/D06 sources now say "default, not a PRD fact (open question Q0x)". Q01/Q03 kept in §9 for the RFC. |
| F03 | minor | R11 (c), E19 | S55's `unknown` (fewer than 5 runs) passing part (c) could be read as an unknown input counted as pass (against R13/D08). | R11 now says S55's `unknown` is "too few runs", not an unreadable input, and parts (a)/(b) still require real successes. Fail-closed for unreadable inputs is unchanged (R13). |
| F04 | minor | §8, §9 | PRD :857 "north-star metric tracked" could mean a stored history; S74 rules it out without a source. | Added Q07 with the safe default (measured on demand, nothing stored). |
| F05 | minor | §4.2 | `NewReadOnlyFileStore` lives in `internal/services`, not `internal/storage` (storage implementations' home). | Not changed: `internal/storage` is outside the Owns cell and the wrapper returns a domain error (`ErrNorthStarReadOnly`), which storage must not know. Acceptable. |
| F06 | minor | R02 | Duplicate check uses `filepath.Clean` only, so `/abs/a` and `a` are not detected as the same folder. | Not changed: a duplicate only double-counts one workflow and is visible in the output; noted for the builder (could use `filepath.Abs`). |

Safety (05 §8): read-only, local, no secrets logged (R19), unknown never kept (R13/D08/R14). Scope: closes REQ-C15 (status rules per condition, aggregate, command); `versions/` deliberately not read (D07, sourced).

Cross-spec: none needed. S85 wiring in §8 is complete (no decorator).

check_spec.sh: ok

VERDICT: pass
