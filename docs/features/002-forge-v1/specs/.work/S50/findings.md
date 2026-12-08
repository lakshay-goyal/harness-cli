# S50 findings (code facts, path:line)

- `internal/cli/init_command.go:16` command constructor shape; steps read → Validate → service → map → print at `:24-41`; flag at `:45`. (S02 changes the constructor to take service interfaces, 06-contracts §5 S02 / 05 §3.4.)
- `internal/cli/execute.go:48` errors printed once as `Error: %v`; exit code from `apperrors.ExitCodeFor` (`internal/apperrors/exit_codes.go:16`).
- `internal/apperrors/validation_errors.go:6-21` `ErrInvalidInput{Field, Reason}` → exit 2; constructor `NewErrInvalidInput(field, reason)` at `:12`.
- `internal/apperrors/project_errors.go:39-55` wrapping error pattern (`Err`, `Unwrap`, exit 1).
- `internal/services/project_service.go:39-49` constructor with injected deps; `:59-62` log + typed error on failure.
- `internal/storage/file_store.go:15-21` FileStore interface (S02 adds AppendFile/ListFiles/DeleteFile).
- `internal/storage/local_file_store.go:39` atomic WriteFile (temp + rename).
- `internal/storage/memory_file_store.go:16` `NewMemoryFileStore()` for tests.
- `internal/testutil/testutil.go:14` FixedTime 2026-11-28 09:00 UTC; `:22` DiscardLogger; `:31` FailingFileStore (ReadFile and WriteFile fail with ErrDiskFull, FileExists false).
- `internal/services/project_service_test.go:16` test builds a real service on a memory store.
- `go.mod:3` Go 1.24 → `html/template`, `embed`, `bytes`, `sort`, `strings` available in stdlib; ADR `docs/decisions/0002-cobra-and-standard-library-only.md` forbids new deps.
- `internal/assets/` does not exist yet; S02 creates `internal/assets/assets.go` (08-workflow S02 Owns). One `<area>_assets.go` per area (05 §2).
- No `internal/services/testdata/` exists today; S34 owns `int/services/testdata/golden/typescript/**` only.
- Not in code yet, from contracts only: `models.VerifyReport` and `repositories.ReportRepository` (S21, 06-contracts §5), `ProjectFileStore` (S02).
