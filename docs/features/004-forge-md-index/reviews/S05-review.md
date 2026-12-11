# S05 · forge-index-decorators · review

Round 1 of 2. Reviewer: `code-reviewer` (diff base `feature/004-forge-md-index`). Fixer: `code-fixer`. Checks re-run by the lead.

## Findings
| id | severity | where | finding | owner | status |
|---|---|---|---|---|---|
| F01 | blocker | `forge_index_profile_service_test.go` T17 (2 sub-cases), T19 profile path | test arrange defect: a name-only `AgentProfile{Name: "builder"}` went to the real `ProfileService`, which rejects the empty `SystemPromptFile` (`ErrLoadingSystemPrompt`), so `test`, `test-race` and `cover` failed. Production was correct | fixer | fixed (new helper `forgeDecoratorTestBuilderProfile` passes the profile from `GetProfile`; no assertion changed) |
| F02 | blocker | `forge_index_phase_service_test.go` T04 closures | lint `thelper`: 2 issues | fixer | fixed (`t.Helper()` first in both closures) |
| F03 | nit | T19 phase path | the phase path covered only a link to a file | fixer | fixed (phase path runs for file, dangling and directory links; the target is checked as unchanged or still missing) |
| F04 | nit | T19 warn-line checks | copied the text of `storage.ErrSymbolicLink` as a literal | fixer | fixed (`storage.ErrSymbolicLink.Error()`) |
| F05 | nit | T04 | parallel triple assignments of seven error fields | fixer | fixed (`setAllErrors` on the fake) |

What the reviewer checked:
- **Scope:** only the two production files, their tests, the manifest and `progress.md` changed. `app.go`, `use_policy_service.go`, `forge_index_service.go` and the phase and profile service files are untouched.
- **Spec match:** section 4 names, signatures, constants and helper order match exactly.
- **Copied tag loop:** identical to `neutraliseGoalTags` (`use_policy_service.go:460-482`) apart from the two prefixes.
- **Prompt injection (D21, D71):** no FORGE.md text closed the block early or opened a second tag. The reviewer tried E01–E04, X06, partial prefixes, invalid bytes and NUL, plus a scratch fuzz of 2,000,000 random inputs built from tag pieces. Every prompt held exactly one open and one close tag and ended with the data line. The reason: `[tag removed]` holds no `<`.
- **Judges (D08, D22):** the match is an exact, case-sensitive `switch` on the four names. T08 shows that verifier, judge, spec_reviewer, `""`, `Builder` and `custom` never read FORGE.md.
- **Symlinked FORGE.md (T19, R09.4, R12.8):** on a real `LocalFileStore` in `t.TempDir()`, a link to a file, a dangling link and a link to a directory each give the plain prompt and one warn line on the profile path. On the phase path they give nil, intake `passed` and one warn line. The target's text is in no prompt and no log, the target is unchanged, and `Lstat` still shows a link. All 6 sub-tests ran on this machine; none was skipped.
- **Warn and continue (D18):** a FORGE.md failure gives exactly one warn line. Inner errors come back as the same value and are not logged. FORGE.md text is never logged (T07, T10, T18, T19).
- **Mutation:** 27 mutants, 26 killed. The 1 survivor (repair UTF-8 after matching instead of before) is equivalent: repair never adds or removes an ASCII byte, and the fuzz found 0 differences.
- **Coverage:** every function in `forge_index_phase_service.go` and `forge_index_profile_service.go` is at 100% (lead's `coverage.out`). Package `internal/services/shared` is at 95.3%.
- **Manifest:** all 19 owned rows (T01–T19) pass after F01. T20 and T21 are handed to S06.

Open for the human (not findings of this diff):
- **D73:** the copied tag loop should be merged with `neutraliseGoalTags` in a change that owns `use_policy_service.go`.
- **D71:** spaced, fullwidth, zero-width and dotless-`ı` tag variants are not neutralised, by design. T12 pins this.
- **Edge-case X10:** a user override prompt in `.forge/profiles/` that itself holds a `project_index` tag is trusted and passed through (R08.4).
- **Edge-case X11 and X12:** the decorator keys on `profile.Name`, so S06 must wire it only where builder-side prompts are read.

## Checks (lead's run: `GOFLAGS=-count=1 make verify`, exit 0, last line `verify: all checks above ran`)
| check | result | evidence |
|---|---|---|
| fmt-check | passed | `make fmt-check` exit 0, `gofmt -l` empty |
| vet | passed | `go vet ./...` and `go vet -tags e2e ./...` |
| build | passed | `bin/forge` built |
| test | passed | 81 packages `ok`, 0 FAIL; 19/19 S05 test functions pass |
| test-race | passed | 80 packages `ok`, 0 FAIL, no `DATA RACE` |
| test-e2e | passed | `ok harness_cli/tests/e2e 199.630s` |
| test-sidecars typescript | passed | `typescript-sidecar: passed (4 skipped: NOT RUN)`: 4 subtests NOT RUN |
| test-sidecars python | NOT RUN | `python-sidecar: NOT RUN (pytest is not installed)` |
| test-runtime | passed | `typescript-runtime: passed` |
| cover | passed | `coverage: total 93.4% (minimum 60%)` |
| lint | passed | `0 issues.` |
| Windows symlink behaviour | NOT RUN | macOS only; T19 would `t.Skipf` where `os.Symlink` is not supported |

## Verdict
**Ready.** 0 blockers and 0 majors are open, and `make verify` is green. Merging the spec branch into `feature/004-forge-md-index` is for the human to decide; this stage did not merge.
