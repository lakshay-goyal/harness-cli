# S02 · Foundation code seams: what was built

Spec: `specs/S02-foundation-code-seams.md` · tests: `specs/S02-foundation-code-seams.tests.md` · built by `feature-execute` on 2026-12-09.

S02 adds the shared seams every wave-1 spec needs, so later specs only add files. No user-visible command changes:
`forge init` and `forge status` print and exit exactly as before.

## Commands
| command | what changed |
|---|---|
| `forge init <name> [--goal]`, `forge status` | Built from `services.ProjectService` instead of `*app.App`; output and exit codes unchanged |
| `make test-race` | New: `go test -race ./internal/...` (ADR 0005 goroutines are always race-checked) |
| `make test-sidecars` | New: TypeScript sidecar (`sidecars/typescript`, node ≥ 22.18, `node --test`) and Python sidecar (`sidecars/python`, python3 ≥ 3.11 with pytest, `python3 -m pytest -q`) |
| `make test-runtime` | New: TypeScript runtime suite (`internal/assets/typescript/runtime`, node ≥ 22.18, `node --test`) |
| `make verify` | Now `fmt-check vet build test test-race test-e2e test-sidecars test-runtime cover lint` |

## Files by layer
| layer | file | what |
|---|---|---|
| errors | `internal/apperrors/exit_codes.go` | Exit codes 5 `GateNotPassed`, 6 `CheckFailed`, 7 `Blocked`, 8 `PolicyRefused`, 9 `DependencyUnavailable`, 10 `Cancelled` |
| storage | `internal/storage/file_store.go` | `FileStore` gains `AppendFile`, `ListFiles`, `DeleteFile` |
| storage | `internal/storage/storage_errors.go` (new) | `ErrNotDirectory`, `ErrIsDirectory`, `temporaryFileSuffix = ".tmp"` |
| storage | `internal/storage/local_file_store.go` | The three methods; `appendWithoutPartialWrite` (the `appendTarget` seam) truncates back on a failed write; `isTemporaryFileName` |
| storage | `internal/storage/memory_file_store.go` | The three methods under the mutex; every path cleaned with `path.Clean` (`cleanPath`), like `filepath.Join` in the local store |
| test helper | `internal/testutil/testutil.go` | `FailingFileStore` implements the three new methods (all return `ErrDiskFull`) |
| repository | `internal/repositories/yaml_codec.go` (new) | `decodeYAMLStrict` (one document, known fields only), `encodeYAML` (indent 2), `ErrEmptyYAMLDocument`, `ErrMultipleYAMLDocuments` |
| service | `internal/services/parallel_runner.go` (new) | `RunBounded(ctx, tasks, workerLimit) []error`, `ErrNilTask` |
| assets | `internal/assets/assets.go` (new) | Package doc comment only |
| config | `internal/config/config.go` | `FORGE_PROJECT_DIR` → `Config.ProjectDirectory` (default `.`); shared readers `readIntEnvOrDefault`, `readDurationEnvOrDefault`, `readChoiceEnvOrDefault`; `FORGE_LOG_LEVEL` now uses the choice reader with the same message |
| wiring | `internal/app/app.go` | `App.ProjectFileStore`; `NewAppWithDependencies(appConfig, forgeFileStore, projectFileStore, appLogger)` |
| cli | `internal/cli/{init,status,root}_command.go` | `newInitCommand(projectService)`, `newStatusCommand(projectService)`; root passes `application.ProjectService` |
| build | `scripts/run_or_not_run.sh` (new), `Makefile`, `.gitignore`, `go.mod`, `go.sum` | Toolchain runner, three targets, four ignore lines, `gopkg.in/yaml.v3 v3.0.1` (direct) |

## Rules
- `AppendFile` writes bytes as given (no newline added) and leaves no partial data on a failed write (the local store truncates to the old size; the write error wins over a truncate error, both are joined).
- `ListFiles` returns direct children as clean root-relative paths, byte-order sorted, without folders and `*.tmp` names. `""`, `"."` and any path that cleans to `.` list the root. A missing folder gives `[]string{}`; a file gives `ErrNotDirectory`; any other error (e.g. unreadable folder) is returned.
- `DeleteFile` on a missing file is `nil`; on a folder it is `ErrIsDirectory` and nothing is removed.
- `RunBounded` keeps every task's error in its own slot, never runs more than `max(1, workerLimit)` at once, skips tasks not yet started once `ctx` is done (slot = `ctx.Err()`), and waits for every started task. It never logs.
- `decodeYAMLStrict` rejects unknown fields, duplicate keys, syntax errors and alias bombs with the library's message (line included). Empty/comment-only input → `ErrEmptyYAMLDocument`; anything after the first document (even a trailing `---`) → `ErrMultipleYAMLDocuments`.
- The env readers return the default for an unset/empty variable; otherwise no trimming or case folding. Bad values are `ErrInvalidInput` with the variable name as the field (exit 2).
- `run_or_not_run.sh`: missing folder → missing tool → too-old version (numeric `major.minor`, leading `v` ignored) → pytest missing (python3 only), each `NOT RUN (<reason>)` and exit 0; otherwise runs the command inside the folder: `passed` (0) or `FAILED` (the command's exit code). Fewer than 5 arguments is a usage error (exit 2).

## Data on disk
No stored format changed. `FORGE_PROJECT_DIR` (default `.`) roots a second local store for compiled output; `.forge/state.json` still goes to `FORGE_DIR`. Neither folder is created until something writes there.

## Tests
49 of 50 manifest rows green (T01–T38, T40–T50). T39 is an e2e row handed to S11 (wire-wave-1) by spec §7/§8.
Coverage: storage 91.2 %, services 88.7 %, repositories 82.9 %, config 100 %; total 81.4 %.

T36 by hand (2026-12-09, node v24.22.0 installed via nvm):
```
$ scripts/run_or_not_run.sh demo /no/such/folder node 22.18 node --test
demo: NOT RUN (no tests in /no/such/folder)          # exit 0
$ PATH=/usr/bin:/bin scripts/run_or_not_run.sh demo . node 22.18 node --test
demo: NOT RUN (node is not installed)                # exit 0
$ scripts/run_or_not_run.sh demo <scratch>/suite node 22.18 node --test   # one failing *.test.ts
… node test output …
demo: FAILED                                         # exit 1
$ (same folder, the test changed to pass)
demo: passed
```
NOT RUN lines seen in `make verify` (no suite folders exist yet; S15, S16, S26 add them):
```
typescript-sidecar: NOT RUN (no tests in sidecars/typescript)
python-sidecar: NOT RUN (no tests in sidecars/python)
typescript-runtime: NOT RUN (no tests in internal/assets/typescript/runtime)
lint: NOT RUN (golangci-lint is not installed)
```

## How to try it
```bash
make test-race test-sidecars test-runtime
FORGE_PROJECT_DIR=/tmp/out ./bin/forge init demo   # state.json still lands in .forge/
go test ./internal/storage/ ./internal/services/ ./internal/repositories/ ./internal/config/ ./internal/cli/ ./tests/scripts/
```

## Guard exception
`.claude/scripts/check_changed_paths.sh production-only 9cb89c7` reports one path: `internal/testutil/testutil.go`.
The guard counts all of `internal/testutil/*` as test code, but spec §4.3 and §5 row 8 (and the S02 Owns cell) require
`FailingFileStore` to gain the three new methods, and the manifest's T15 is red until it does. Without the change the
`storage_test` package does not compile. No test file was changed in this stage.
