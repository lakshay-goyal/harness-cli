# S21 findings (code at d8d6c6d; read 2026-11-28)

## Reference shapes to copy
- F01 `internal/repositories/project_repository.go:1-5` package doc: repositories only turn models into bytes and back; no logging, no validation.
- F02 `internal/repositories/project_repository.go:15` file name as a named constant (`projectStateFileName`).
- F03 `internal/repositories/project_repository.go:18-24` interface; `:26-33` unexported struct + `NewProjectRepository(fileStore)`.
- F04 `internal/repositories/project_repository.go:36-42` save = `json.MarshalIndent(state, "", "  ")` then `fileStore.WriteFile`. No trailing newline.
- F05 `internal/repositories/project_repository.go:44-57` find = `ReadFile` then `json.Unmarshal`; raw errors returned (an `fs.ErrNotExist` match when missing).
- F06 `internal/models/project_state.go:8-10` `Current…SchemaVersion` constant; `:13-24` typed string enum with constants; `:27-34` struct with json tags only.
- F07 `internal/apperrors/project_errors.go:5-20` one struct per failure, `NewErrXxx` constructor, `Error()`, `ExitCode()`, `ErrorCode()`; wrapping errors add `Unwrap()` (`:53`, `:71`).
- F08 `internal/apperrors/exit_codes.go:6-12` codes 0–4 today; S02 adds 5–10 (06-contracts.md §3). `ExitCodeNotFound = 3`, `ExitCodeInternalError = 1`.
- F09 `internal/apperrors/exit_codes_test.go:9-34` table-driven exit-code test shape.
- F10 `internal/repositories/project_repository_test.go:11-35` repository test on `storage.NewMemoryFileStore()`, arrange/act/assert.
- F11 `internal/testutil/testutil.go:14` `FixedTime` = 2026-11-28 09:00 UTC; `:31-43` `FailingFileStore` (reads and writes fail with `ErrDiskFull`, `FileExists` says false).

## Storage facts
- F12 `internal/storage/file_store.go:15-21` FileStore today: ReadFile, WriteFile, FileExists, RootDirectory. S02 adds `ListFiles` (06-contracts.md §5 S02: sorted relative paths, files only, non-recursive, missing dir → empty) and `AppendFile`, `DeleteFile`.
- F13 `internal/storage/local_file_store.go:37-52` WriteFile is atomic (temp file + rename) and creates folders.
- F14 `internal/storage/memory_file_store.go:25-35` ReadFile returns `fs.ErrNotExist` for a missing path.
- F15 Ambiguity: 06-contracts.md does not say whether `ListFiles("reports")` returns `verify-x.json` or `reports/verify-x.json`. The repository must work with both (use `path.Base`).

## What does not exist yet
- F16 No `internal/models/verify_report.go`, `traceability.go`, no `report_repository.go`, no `report_errors.go` (`find internal -name '*report*'` is empty at d8d6c6d).
- F17 `.claude/skills/migration/SKILL.md` step 3: the repository checks the schema version on load; a newer version than the code knows → typed error (`…UnsupportedSchemaVersion`, exit 1).
- F18 Module path is `harness_cli` (`internal/app/app.go:15-16` imports `harness_cli/internal/...`).

## PRD facts
- F19 PRD §10.6 example JSON: top keys `workflow`, `spec_hash` ("9f2c…"), `verdict` ("pass_with_warnings"), `layers`, `cost{build_usd 1.42, projected_run_usd_month 3.10}`.
  L0 `{status pass, rules 14}`; L1 `nodes[]` with metrics flattened into the node (`schema_valid 1.0`, `rubric_pass 0.92`, `consistency_k5 0.86`, `mutants_killed "9/9"`, `error_paths "6/6"`, `idempotent true`) and **no layer status**;
  L3 `{sim_window "7d", ledger{posts 15, duplicates 0, failures_notified "2/2"}}` and **no layer status**; L4 `{criteria[{SC1 pass},{SC3 warn, note}], judge_human_agreement 0.88}` and **no layer status**. No L2 in the example.
- F20 PRD §10.4: "Unknown is never counted as a pass" (pi harness-evals, missing ≠ 0). §10.5: every result is pass | fail | error(infra); infra errors trigger a retry and never count as a fail or a pass.
- F21 PRD §7 artifact tree: `reports/verify-2026-11-27T10-04.json` (minute precision, `-` between hour and minute).
- F22 PRD §8 phase 4 gate: "All thresholds met; no unknowns on mandatory checks". §18 risks: an L0-only fast path for read-only, low-blast workflows (so the mandatory set varies; S54 chooses it).
