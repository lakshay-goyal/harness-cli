# S06 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | minor | §1 | Said "Five later specs" but lists seven (S23, S30, S31, S33, S37, S38, S65). | Fixed: "Seven later specs". |
| F02 | minor | §2 R15, §9 Q01 | `SaveReference(nil)` / `SaveGaps(nil)` return `ErrInvalidInput` from a repository; go-layers says repositories do no validation. | Kept: it is a nil guard that prevents a panic or a `null` file, not a shape rule, and Q01 records the choice. Services should still never pass nil. |
| F03 | minor | §5 row 8, §9 Q03 | Error-method tests for `apperrors` live in `internal/repositories/research_repository_errors_test.go`. D16 grants `apperrors/<slug>_errors.go` only, so this placement stays inside Owns. | Kept as written (Q03). |
| F04 | minor | §4.1 | `Claim` field order differs from `06-contracts.md` §5 (Status before AppliesTo). | Kept: D07 explains it (byte round-trip of the PRD line); field set matches the contract. |

Checks done: names vs 06-contracts §5 S06 (match, plus D01 refinements); S02 names used (`AppendFile`, `testutil.ErrDiskFull`, `FixedTime`, `ExitCodeFor`, `ErrorCode()`) exist in S02 §4 / today's code; exit codes 1 and 3 match 06-contracts §3; §5 files all inside the S06 Owns cell (+ built doc); no goroutines, no logging in the repository, stdlib only; every requirement has a test row and every error path (R03, R06–R08, R13–R15, R17) has one; REFINEMENTS S06 has no REVIEW FLAG; safety: fixture URLs are example.com, quotes are stored as data.

VERDICT: pass
