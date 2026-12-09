# S56 built: Immutable version store, promotion rule, history and rollback

Every recorded workflow version is a folder that is written once and never edited. One small file, the live
pointer, says which version is live. A pure promotion rule decides whether a candidate may replace the live
version. Rolling back only moves the pointer. Two commands show the timeline and do the rollback.

## What was built
- `VersionService` with five methods:
  - `RecordVersion(request)`: copy spec, report, `forge.lock` and prompts into `versions/<v>/`, check the
    copies, write `diff.json` (when a version is live), add the number to the index, then write `meta.json` last.
  - `Promote(request)`: re-hash the candidate's files, run the promotion rule, then move the live pointer.
  - `CanPromote(candidate, live)`: delegates to the package-level pure `CanPromote`.
  - `History()`: every indexed version newest first, with status `live`, `retired`, `candidate` or `incomplete`.
  - `Rollback(request)`: move the live pointer to an earlier live version (or `--to`), after re-hashing its files.
- `NewVersionService(versionRepository, specService, reportRepository, specDiffer, logger, currentTime)`.
- Semver helpers: `ParseWorkflowVersion`, `FormatWorkflowVersion`, `CompareWorkflowVersions`,
  `NextWorkflowVersion`. Parsing and bumping reuse S52 (`parseVersionParts`, `NextVersion`), so there is
  one version format in the repo.
- Commands `forge history` and `forge rollback [--to vX.Y.Z]`.
- **Not wired yet.** S61 (wire-wave-7) must build
  `repositories.NewVersionRepository(app.FileStore, app.ProjectFileStore)` and
  `services.NewVersionService(versionRepository, specService, repositories.NewReportRepository(app.FileStore), specDiffService, logger, time.Now)`,
  keep it as `App.VersionService`, register `newHistoryCommand(app.VersionService)` and
  `newRollbackCommand(app.VersionService)` in `root_command.go`, and add the e2e test T34.

## Files by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/workflow_version.go` | meta, index, live pointer, history, promotion structs and their constants |
| errors | `internal/apperrors/version_errors.go` | the 18 errors of spec §4.8 |
| repository | `internal/repositories/version_repository.go` | `VersionRepository`, `NewVersionRepository`, `VersionDecodeError` |
| service | `internal/services/version_service.go` | interface, request structs, constructor, the four feature functions (`RecordVersion`, `Promote`, `History`, `Rollback`), each followed by its plumbing, then the shared store plumbing |
| service | `internal/services/version_service_guards.go` | request shape guards (D17), store guards (R15), record, promote and rollback guards |
| service | `internal/services/version_service_semver.go` | the four semver helpers |
| service | `internal/services/version_service_integrity.go` | `sha256Hex`, `contentHash`, `verifyVersionFiles` |
| service | `internal/services/promotion_rule.go` | the pure `CanPromote` (rules 1–11 of §4.5) |
| command | `internal/cli/history_command.go` | `forge history` |
| command | `internal/cli/rollback_command.go` | `forge rollback [--to vX.Y.Z]` |

The semver, integrity and promotion-rule files are helpers that several features share, so they keep their own
files as the beginner-first rule allows. Every §4 name and signature is unchanged.

## Rules
- **Versions are written once.** `meta.json` is the last file written. A version without it is `incomplete`
  and can never be promoted or rolled back to. A number already in the index is never handed out again.
- **Numbers.** The first version is `v1.0.0`, with bump and trigger `initial`. Later versions need bump
  `major`, `minor` or `patch` and trigger `user_request`, `monitor_alert` or `research_expiry`. They bump the
  highest indexed number, compared as numbers (`v1.10.0` > `v1.9.4`).
- **Input text.** The trigger detail and the rollback note may be at most 500 characters, counted as characters.
  They may not hold any Unicode control character (C0, DEL or C1). They are stored as given and never logged.
- **Checks run on the stored copies.** The stored report must decode (exit 2 otherwise) and must pass
  (`pass` or `pass_with_warnings`, exit 5 otherwise). Its `spec_hash` must equal the stored spec's hash
  exactly (exit 5).
- **Promotion rule.** Rules are checked in a fixed order, and every rule that fails is reported:
  1. report missing;
  2. report not verified;
  3. a metric is missing, cannot be compared, or regressed;
  4. a criterion that passed live no longer passes;
  5. the regression evidence is invalid, or regression tests failed;
  6. the canary is not configured, a monitor tripped, or the canary is incomplete.

  Only quality metrics are compared. Higher is better and equal passes. `tests` fractions are compared
  exactly with big integers.
- **Integrity.** Before the pointer moves, every file listed in `meta.json` must still match. The checks are:
  - the listed path stays inside the version folder;
  - the content hash matches the list;
  - each file exists and has its SHA-256.

  Any failure gives `ErrVersionCorrupt` (exit 1). Files that are not listed are ignored.
- **Rollback.** Without `--to`, the target is the newest version lower than the live one that was ever live. So
  rolling back twice goes v1.3 → v1.2 → v1.1 and never flips back and forth. `--to` may name any version that
  was ever live, including a newer one. A rollback writes only `versions/live.json`. It does not change what the
  deployed schedule runs: `forge update` (S63) installs the target, and the command says so.

## Data on disk (FORGE_DIR)
```
versions/index.json          every number handed out
versions/live.json           live version + every promote/rollback change
versions/<v>/spec.yaml       byte copy of the spec
versions/<v>/report.json     byte copy of the verify report
versions/<v>/forge.lock      byte copy of <project>/forge.lock (only when it exists)
versions/<v>/prompts/<name>  byte copy of every file directly in <project>/prompts/
versions/<v>/diff.json       S52 spec diff from the live parent (only when one was live)
versions/<v>/meta.json       written last
```

## How to try it
```bash
go test ./internal/services/ -run 'Version|Promot|CanPromote|History|Rollback|Record' -v
go test ./internal/repositories/ -run Version -v
go test ./internal/cli/ -run 'History|Rollback' -v
```
The commands reach the binary once S61 wires them. T34 (`tests/e2e/wave_07_e2e_test.go`) is handed to S61.
