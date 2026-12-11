# S03 · spec-reviewer round 3 (run by build-feature) · VERDICT: pass (0 block, 0 major, 8 minor)

The rounds 1–2 review notes were not saved to disk (this folder did not exist); progress.md records them.

| id | severity | where | finding | fix (carry into feature-tdd / feature-execute) |
|---|---|---|---|---|
| F01 | minor | R06.2, T08 | `IndexPointsForPhase` input cleaning unstated; T08 cites blank / trailing-slash input | Apply R06.1 cleaning (blank → `.forge`, `path.Clean`) inside `IndexPointsForPhase`; T08 pins blank and `.forge/` inputs |
| F02 | minor | R07.1 | "block at most 18 lines" ignores user point lines kept in block (E14) | Read as "Forge-written points fill at most 18 block lines" |
| F03 | minor | R04.3, R04.4, R12.6 | logging SHALLs untested | Add a log-capture test (one error line on CreateForgeIndex save failure; none for Add/Read failures) |
| F04 | minor | OQ10 | departs from errors-and-validation.md "log and return" without naming it | Cite precedent `internal/services/deploy/versioned_deploy_service.go:49-51,97-99`; confirmed at RFC gate with D18 |
| F05 | minor | R06.4 | forge folder under a denied path: undecided narrowing of D24 | Default: no check, known limit (recorded as D51) |
| F06 | minor | R12.5, T19/T21 | "no separate exists call" unproven | Run T19/T21 with the exists-failing store from T14 |
| F07 | minor | §6 | FORGE_DIR moved between phases not stated | Old points stay (D17), new ones added; no cleanup |
| F08 | minor | §5 | citation `testutil.go:33` → `:28-51`; funlen `statements: 40` | cite correctly; respect the statements limit |
