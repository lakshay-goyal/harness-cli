# S06 · Research artifacts: what was built

Spec: `specs/S06-research-artifacts.md` · tests: `specs/S06-research-artifacts.tests.md`

No command, flag or exit code is added. This spec adds the data shapes and the repository that later research specs (S23, S30, S31, S33, S37, S38, S65) read and write.

## Files by layer
- Models: `internal/models/claim.go`, `reference_workflow.go`, `gap.go` (structs, version and enum constants).
- Errors: `internal/apperrors/research_errors.go` (corrupt file, unsupported version, artifact not found, saving, loading).
- Repository: `internal/repositories/research_repository.go` (`ResearchRepository`, 8 methods, private encode/decode helpers).
- Tests and fixtures (from the test stage): `research_repository_test.go`, `research_repository_errors_test.go`, `internal/testutil/research_fakes.go`.

## Rules
- Claims: one JSON line each in `research/claims.jsonl`, one `AppendFile` per batch; read with `ReadFile` and a split on `\n` (no 64 KiB line limit). A bad line is never skipped: it gives `ErrResearchFileCorrupt` with the file and line number.
- `reference.json` and `gaps.json`: atomic 2-space JSON, `schema_version` 1, nil lists written as `[]`; a missing version is corrupt, a newer one is unsupported. Missing file matches `fs.ErrNotExist`.
- `brief.md`: bytes stored unchanged. Raw storage errors are returned as they are; services wrap them.

## Data on disk
`.forge/research/claims.jsonl`, `reference.json`, `gaps.json`, `brief.md`.

## How to try it
`go test ./internal/repositories/... ./internal/apperrors/...`

## Wiring
Not done here (spec says the wiring spec builds `NewResearchRepository`).

## Test results
- T01-T33 pass (33/33). Changed-line coverage is about 95%.
- `make verify` exit 0: fmt-check, vet, build, test, test-race, test-e2e and cover (79.0%) passed.
- Sidecars and runtime: NOT RUN (no tests). Lint: NOT RUN (golangci-lint not installed).
