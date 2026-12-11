# S02 · forge-index-store · review

- **Worktree:** `../harness_cli-worktrees/004-S02` · **branch:** `feature/004-S02-forge-index-store` · **diff base:** `feature/004-forge-md-index`
- **Round:** 1 of at most 2. The `code-reviewer` ran on commit `39523fe`, then the `code-fixer` fixed F01–F08. No second round was needed.
- **Reviewer's extra checks:**
  - **Changed-line coverage:** 111/112 statements (99.1%; the minimum is 80%). The one uncovered statement is the `errors.Join(err, os.Remove(temporaryPath))` after a `writeAndCloseFile` failure, which D47/E46 accept as untested.
  - **Manifest rows:** all 39 test functions pass, also under `-race`, with 0 skipped.
  - **Tests fail without the change:** checked by mutation with `go test -overlay`. Every mutation was caught except two, which became findings F04 and F05. Both gaps are now closed by tests.

## Findings
| id | severity | file:line | rule | failure scenario | fix | owner | status |
|----|----------|-----------|------|------------------|-----|-------|--------|
| F01 | blocker | internal/storage/link_check_test.go:24,31,40,48; internal/storage/local_file_store_test.go:442,445,448; internal/repositories/sharedrepositories/forge_index_repository_test.go:721 | lint `thelper`; DoD §8.2 | `make lint` failed, so `make verify` failed | `t.Helper()` first in each named-`t` table closure | fixer | fixed |
| F02 | blocker | internal/repositories/sharedrepositories/forge_index_repository_test.go:177 | lint `errorlint` | `make lint` failed. T08 must prove the error comes back unchanged (R04.2); `errors.Unwrap(err)==nil` would miss an `errors.Join` wrap | keep the identity check with `//nolint:errorlint // R04.2: …` (same form as `app.go:881`) | fixer | fixed |
| F03 | blocker | internal/storage/local_file_store_test.go:386 | lint `gocritic` stringXbytes | `make lint` failed | `!bytes.Equal(savedData, newData)` | fixer | fixed |
| F04 | major | internal/repositories/sharedrepositories/forge_index_repository.go:152 (test gap in T20) | spec §4: "When there are no points, `Points` is an empty, non-nil slice"; DoD §8.1 | a `nil` slice for an empty block passed every test; S03 would see `nil` / JSON `null` | T20 X18 case now asserts a non-nil, empty `Points` | fixer | fixed |
| F05 | minor | internal/repositories/sharedrepositories/forge_index_repository.go:146 (test gap in T20) | R12.5 trims only spaces, tabs, `\r`, `\n` | swapping `strings.Trim(…, markerLineSpaces)` for `strings.TrimSpace` survived every test | new T20 case: a start marker led by `\v` is user text | fixer | fixed |
| F06 | minor | forge_index_repository_test.go:900,904,952 | AGENTS.md §2 "Never ignore an error" | T30 hid read errors; T37's cleanup ignored a failed `Chmod` | read errors checked with `t.Fatalf`; cleanup reports with `t.Errorf` | fixer | fixed |
| F07 | nit | forge_index_repository_test.go:826 | testing.md (`t.Run` per case) | a skip on the first link kind silently skipped the second | each kind runs in its own `t.Run` | fixer | fixed |
| F08 | nit | forge_index_repository.go:222,230 | simple-code (obvious beats short) | a ~150-character expression, and a new `strings.Replacer` on every call | named `pointLine`; two `strings.ReplaceAll` calls (same behaviour, T21 still green) | fixer | fixed |
| F09 | nit | internal/storage/local_file_store.go:56-60 | UX of raw errors | an open error now names `.write-<random>.tmp`, not `<file>.tmp`; the typed wrappers (for example `ErrWritingForgeIndex`) still name the target | none needed under D46/D47; mention it in the feature README's user-visible changes at the document stage | human | open (for the docs stage) |
| F10 | minor | internal/storage/local_file_store.go (`AppendFile`) | OQ17 / D49 (open, no default) | not a defect of this diff: `AppendFile` still follows a link planted at a log path (`.forge/events.jsonl`, `research/claims.jsonl` …), the same class of hole D29 closed for `WriteFile` | human decision: an Lstat check before open, or `O_NOFOLLOW` (Unix-only), in a follow-up spec | human | open (D49) |

The reviewer found no correctness defect in the production code. Specifically:
- **`WriteFile` callers:** no caller depends on the old `<file>.tmp` name, on a temporary file staying behind after a failure, or on a file mode after `WriteFile`.
- **Error comparisons:** no caller compares the store's error with `==` or a type assertion.
- **Folder walks:** the one production folder walk (`agent_sdk_eval_runner.go:303`) covers a sidecar sandbox.

## Checks
These come from my own `make verify` with the Go test cache disabled (`GOFLAGS=-count=1 make verify`), run on the worktree after the fixes. An earlier plain `make verify` also exited 0, but it served every Go test from the cache, so it is not used as evidence.

| check | result | evidence (from `GOFLAGS=-count=1 make verify`, exit 0, 0 cached results) |
|---|---|---|
| fmt-check | passed | no output from `gofmt -l`; `make fmt-check` exit 0 |
| vet | passed | `go vet ./...` and `go vet -tags e2e ./...` printed nothing |
| build | passed | `go build … -o bin/forge ./cmd/forge` |
| test | passed | `go test ./...`: no FAIL; `ok harness_cli/internal/storage 3.679s`, `ok harness_cli/internal/repositories/sharedrepositories 4.197s` |
| test-race | passed | `go test -race ./internal/...`: no FAIL; `ok harness_cli/internal/storage 1.550s` |
| test-e2e | passed | `ok harness_cli/tests/e2e 176.757s` |
| test-sidecars (TypeScript) | passed, with 4 subtests NOT RUN | `tests 292 · pass 288 · fail 0 · skipped 4`; `typescript-sidecar: passed (4 skipped: NOT RUN)` |
| test-sidecars (Python) | **not run** | `python-sidecar: NOT RUN (pytest is not installed)` |
| test-runtime | passed | `tests 860 · pass 860 · fail 0`; `typescript-runtime: passed` |
| cover | passed | `coverage: total 93.4% (minimum 60%)`; storage 90.5%, sharedrepositories 91.1% |
| lint | passed | `0 issues.` |
| manifest rows | passed | 39 of 39 test functions PASS (`go test -count=1 -v -run 'ForgeIndex\|IsSymbolicLink\|AsLinkChecking\|TestLocalWriteFile'`), 0 skipped; T31 is e2e, handed to S06, not run here |

The fixer's report matched: every target passed except `python-sidecar` (NOT RUN, pytest not installed).

## Verdict
**ready.** 0 blockers and 0 majors are open, and `make verify` is green except the Python sidecar suite, which is NOT RUN (pytest is not installed, and S02 touches no Python).

Open for the human:
- **F09:** a docs note for the feature README.
- **F10:** the `AppendFile` link hole, already D49 OPEN.

The merge into `feature/004-forge-md-index` is left to the human.
