# S01 · Git runner: review

One round: code-reviewer, then code-fixer, then the lead's own `make verify`.

## Findings
| id | severity | where | finding | status |
|---|---|---|---|---|
| F01 | blocker (lint) | git_runner_test.go:273 | `errorlint` flagged `err != expectedError` | fixed: `//nolint:errorlint` with the reason, as in verify/acceptance_human_label_source_test.go:101; both checks kept |
| F02 | blocker (lint) | git_runner_test.go:405-447 | `thelper`: five `prepare` closures lacked `t.Helper()` | fixed |
| F03 | major | git_runner_test.go:20,162,224 | no test checked `Command` of the rev-parse error (a mutation survived) | fixed: callers pass `gitTestInsideCommand`, the empty-string escape is gone |
| F04 | minor | git_runner_test.go:130,158 | AnswerVariants overrode the expected Stderr silently | fixed: expected Stderr written in each row; the test name was not changed (a rename goes through feature-tdd) |
| F05 | nit | git_runner.go `firstGitCharacters` | same body as `firstCharactersOfNodeOutput` | open (human): outside S01's Owns cell; a shared helper can come later |
| F06 | nit | git_runner.go:80-82 | for stdout over about 480 characters the cut removes the closing quote of `unexpected output "..."` | open (not fixed on purpose): the spec cuts the whole Stderr text to 500 characters and the tests pin that |
| F07 | nit | progress.md | the three earlier progress lines have no `HH:MM` | open (human): the file is append-only |

Reviewer's other checks: spec R01-R04 and E01-E15 built; no extra methods (D10); all 13 manifest tests pass, T09 ran against real git; changed-line coverage 98.3% of production lines (git_runner.go 100%); 21 mutations tried, 20 killed before the F03 fix (the survivor was F03).

## Checks (lead's run of `make verify` after the fixes, exit 0)
| check | result |
|---|---|
| fmt-check, vet (also `-tags e2e`) | passed |
| build | passed |
| test (unit and command) | passed |
| test-race | passed |
| test-e2e | passed |
| test-sidecars: typescript | passed, 4 transcript tests skipped inside the suite (NOT RUN) |
| test-sidecars: python | NOT RUN (pytest is not installed) |
| test-runtime | passed |
| cover | passed, total 93.3% (minimum 60%) |
| lint | passed, 0 issues |

## Verdict
ready. 0 blockers and 0 majors open. Open: F05, F06, F07 (nits). The spec branch has not been merged; that is the human's step.
