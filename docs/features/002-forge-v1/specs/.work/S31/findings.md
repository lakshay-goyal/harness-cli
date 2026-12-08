# S31 findings (code at d8d6c6d plus binding contracts of earlier waves)

## Code that exists today
- `internal/storage/file_store.go:15-21` FileStore has ReadFile, WriteFile, FileExists, RootDirectory. S02 adds AppendFile, ListFiles, DeleteFile (06-contracts §5 S02).
- `internal/storage/local_file_store.go:39` WriteFile is atomic (temp file + rename): the page cache gets atomic writes for free.
- `internal/storage/memory_file_store.go:16` in-memory store for tests.
- `internal/repositories/project_repository.go:15` file-name constant; `:18-24` interface; `:31` constructor over FileStore; `:36-42` marshal + WriteFile; `:46-57` ReadFile + unmarshal. The page cache repository copies this shape (text instead of JSON).
- `internal/services/project_service.go:31-49` service struct + constructor with injected logger and clock; `:59-62` log **and** return a typed error.
- `internal/apperrors/project_errors.go:39-55` wrapping error shape: struct with `Err`, constructor, Error(), Unwrap(), ExitCode(), ErrorCode().
- `internal/apperrors/validation_errors.go:6-21` `ErrInvalidInput{Field, Reason}` exit 2 (reused for duplicate or blank claim ids).
- `internal/apperrors/exit_codes.go:6-12` codes 0–4 today; S02 adds 5–10 incl. `ExitCodeDependencyUnavailable` (9) and `ExitCodeCancelled` (10) (06-contracts §3).
- `internal/testutil/testutil.go:14` FixedTime 2026-11-28 09:00 UTC; `:17` FixedClock; `:22` DiscardLogger; `:31-43` FailingFileStore (writes fail, FileExists false).
- `internal/version/version.go:7` `Version` (default "dev"): used in the user agent; no personal data in it.
- `internal/services/project_service_test.go:16-19` test builds the real service on a memory store.
- `go.mod:3` Go 1.24 (stdlib has `net.IP.IsPrivate`, `html.UnescapeString`, `mime.ParseMediaType`, `strings.ToValidUTF8`, `crypto/sha256`, `net/http/httptest`).
- No `internal/adapters/`, `internal/assets/`, `internal/sidecar/` or `sidecars/` yet (06-context.md; created by S02, S07, S09, S16).

## Binding contracts this spec relies on (06-contracts.md)
- §5 S06: `models.Claim{ID, Facet, Claim, Level, Sources, Corroboration, Confidence, Status, AppliesTo, CheckedAt *time.Time, Stale}`; `ClaimSource{URL, Quote, Retrieved, Published, Primary}`; `ResearchRepository.FindClaims() ([]models.Claim, error)`, `ReplaceClaims([]models.Claim) error`.
- §5 S07: `JudgeAdapter.Judge(ctx, JudgeRequest) (JudgeResult, error)`; `JudgeRequest{RunID, RubricText, MaterialsJSON, OutputSchemaJSON, Model}`; `JudgeResult{VerdictJSON, ModelFamily, FellBack, Usage}`. No session field exists in JudgeRequest.
- §5 S09: `sidecar.Client{Call(ctx, method, params, result) error; Capabilities() []string; Close(ctx) error}`.
- §6: `text.extract` (Python only) params `{html, url}` → `{text, title}`; `-32001` capability not supported.
- §2: `research/pages/<sha256>.txt` extracted page text cache, owner S31.
- §8: claim ids `C1…`; run ids `run-<UTC yyyymmddThhmmss>-<6 hex>`.
- 05-architecture §2: adapters return raw errors and never log; §4: capability announced in `sidecar.hello`, routed to the host that has it; helper model `claude-haiku-5-5`; §6: goroutines only in sidecar/adapters/RunBounded; §8: fail closed, fetched text is data.

## Facts S16 must provide (wave 2, not on disk at writing time)
- `sidecars/python/forge_sidecar/capabilities.py` holds the capability list announced in `sidecar.hello` and the method → handler registry (S16 owns `sidecars/python/**`; S31 is the only W4 spec that edits this file per 08-workflow.md).
- S16's error type for JSON-RPC `-32602` invalid params.
