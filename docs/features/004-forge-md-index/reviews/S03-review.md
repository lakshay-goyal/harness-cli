# S03 · forge-index-service · review

Round 1 of 2. Reviewer: `code-reviewer` (diff base `feature/004-forge-md-index`). Fixer: `code-fixer`. Checks re-run by the lead.

## Findings
| id | severity | where | finding | owner | status |
|---|---|---|---|---|---|
| F01 | blocker | `forge_index_service_test.go` (9 call sites) | errcheck: the two `require...Error` helpers returned a value callers ignored | fixer | fixed (helpers return nothing) |
| F02 | blocker | `forge_index_service_test.go:872-873` | staticcheck QF1012 `WriteString(fmt.Sprintf)` | fixer | fixed (`fmt.Fprintf`) |
| F03 | major | T08 | folder `.` and an absolute folder were not pinned; mutant `forgeFolder + "/reports/"` survived | fixer | fixed (T08 cases `.` and `/abs/forge`, hand-written lists) |
| F04 | minor | service constructor, `IndexPointsForPhase`, mapper | the folder is cleaned in three places and the helper exists in two packages; the constructor's clean is unobservable | human | open (spec R06.1 asks for it; accept with a comment, or drop the constructor's clean) |
| F05 | nit | `IndexPointsForPhase` | `case PhaseMonitor` plus the trailing return duplicated | fixer | fixed (one `default:`) |
| F06 | nit | `ForgeFolderPathFromProjectRoot` doc | said "as given", code applies `ToSlash` | fixer | fixed |
| F07 | minor | `progress.md` | three new lines carry a date without `HH:MM` | human | open (append-only file, owner decides) |
| F08 | nit | T28/T30 | closures inside tests | fixer | fixed (file-level helpers) |

Reviewer checks: 30 of 30 manifest rows pass; changed-code coverage 100% (service package 95.2%, mapper 100%); 14 mutants, 12 killed, 1 equivalent, 1 gap (F03, now closed).
Carried from spec review round 3: F01 (T08 blank and `.forge/` inputs), F03 (T28 log capture), F06 (T19/T21 exists-failing store), F07 (T29 folder moved) are tested.
Not covered, recorded: free text inside the Forge block is dropped when the block is rewritten (S02 design, for the human); a create race after the exists check; Windows path behaviour.

## Checks (lead's run: `GOFLAGS=-count=1 make verify`, exit 0)
| check | result |
|---|---|
| fmt-check, vet, build | passed |
| test, test-race | passed |
| test-e2e | passed |
| test-sidecars typescript | passed (4 subtests skipped: NOT RUN) |
| test-sidecars python | NOT RUN (pytest is not installed) |
| test-runtime | passed |
| cover | passed (total 93.4%, minimum 60%) |
| lint | passed (0 issues) |
| Windows path behaviour | NOT RUN (macOS only) |

## Verdict
ready: 0 blockers and 0 majors open; open for the human: F04 (minor), F07 (minor), N01 (S02 design note). The merge into `feature/004-forge-md-index` is for the human to decide.
