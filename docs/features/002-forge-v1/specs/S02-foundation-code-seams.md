# S02 · Foundation code seams

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 0 · **Depends on:** none
- **Requirements covered:** REQ-X02
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Wave 1 starts eight specs at the same time. Today each of them would have to edit the same few files to
get the basics, and those edits would collide. Only exit codes 0–4 exist (`internal/apperrors/exit_codes.go:6-12`).
`FileStore` can only read, write and check a file. It cannot append a JSONL line, list a folder or
delete a file (`internal/storage/file_store.go:15-21`). Commands take the whole `*app.App`
(`internal/cli/init_command.go:16`, `status_command.go:13`), so a command cannot be tested without
editing `app.go`. There is one file store only, rooted at `FORGE_DIR` (`internal/app/app.go:27-31`).
There is no YAML library (`go.mod:5`), no bounded fan-out helper, no `internal/assets` package, and no way to
run the TypeScript or Python suites (`Makefile:49`). This spec adds every shared seam once, in wave 0, so
that later specs only add files (`05-architecture.md` §3, rules 2–6 and 9; `06-contracts.md` §3, §4, §5 S02).
It supports PRD §5.1 (the adapter layer needs exit code 9 and the sidecar suites) and PRD §10.3 (offline,
deterministic L1–L3 suites run by `make test-runtime`).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | THE SYSTEM SHALL define the exit-code constants 5 `ExitCodeGateNotPassed`, 6 `ExitCodeCheckFailed`, 7 `ExitCodeBlocked`, 8 `ExitCodePolicyRefused`, 9 `ExitCodeDependencyUnavailable` and 10 `ExitCodeCancelled`, and `ExitCodeFor` SHALL return the code an error reports. |
| R02 | WHEN `AppendFile(path, data)` is called THE SYSTEM SHALL create missing folders, create the file if needed, and add `data` at the end of the file, unchanged, in every `FileStore`. |
| R03 | IF writing appended data fails THEN `LocalFileStore.AppendFile` SHALL cut the file back to its size before the call and return the error, so no partial line is left. |
| R04 | WHEN `ListFiles(directory)` is called THE SYSTEM SHALL return the files directly inside that folder (not in sub-folders) as root-relative paths sorted by byte order, without names ending in `.tmp`. A missing folder SHALL give an empty list and no error. `""` and `"."` SHALL mean the root. |
| R05 | IF `ListFiles` is given the path of a file THEN THE SYSTEM SHALL return `storage.ErrNotDirectory`. |
| R06 | WHEN `DeleteFile(path)` is called THE SYSTEM SHALL remove the file. A missing file SHALL give no error. IF the path is a folder THEN it SHALL return `storage.ErrIsDirectory` and remove nothing. |
| R07 | THE SYSTEM SHALL treat `a/./b`, `a//b` and `a/x/../b` as `a/b` in `MemoryFileStore`, as `LocalFileStore` already does through `filepath.Join`. |
| R08 | WHEN any of the three new methods is called on `testutil.FailingFileStore` THE SYSTEM SHALL return `testutil.ErrDiskFull`. |
| R09 | WHEN `RunBounded(ctx, tasks, workerLimit)` is called THE SYSTEM SHALL run every task, never more than `workerLimit` at the same time, wait until all started tasks have returned, and return a slice where `errors[i]` is the result of `tasks[i]`. |
| R10 | IF `workerLimit` is below 1 THEN `RunBounded` SHALL use 1. IF a task is nil THEN its slot SHALL hold `services.ErrNilTask` and the other tasks SHALL still run. |
| R11 | IF `ctx` is cancelled before a task starts THEN `RunBounded` SHALL not start that task and SHALL put `ctx.Err()` in its slot. Tasks that already started receive the cancelled `ctx`. |
| R12 | WHEN a repository decodes YAML with `decodeYAMLStrict` THE SYSTEM SHALL reject unknown fields, duplicate keys, syntax errors and excessive aliasing with the library's error (line number included). |
| R13 | IF the YAML input is empty or holds only comments THEN `decodeYAMLStrict` SHALL return `repositories.ErrEmptyYAMLDocument`. IF it holds a second document THEN it SHALL return `repositories.ErrMultipleYAMLDocuments`. |
| R14 | WHEN a repository encodes with `encodeYAML` THE SYSTEM SHALL produce YAML indented by 2 spaces that `decodeYAMLStrict` reads back into an equal value. |
| R15 | WHEN `config.Load` runs THE SYSTEM SHALL read `FORGE_PROJECT_DIR` into `Config.ProjectDirectory`, with default `.` when it is unset or empty. |
| R16 | THE SYSTEM SHALL offer the config helpers `readIntEnvOrDefault`, `readDurationEnvOrDefault` and `readChoiceEnvOrDefault`. IF a value cannot be parsed or is not allowed THEN each SHALL return `ErrInvalidInput` whose field is the variable name (exit 2). |
| R17 | WHEN the App is built THE SYSTEM SHALL hold a second store `App.ProjectFileStore` rooted at `Config.ProjectDirectory`, separate from the `.forge` store. |
| R18 | THE SYSTEM SHALL build `forge init` and `forge status` with constructors that take `services.ProjectService` instead of `*app.App`, and both commands SHALL print and exit exactly as before. |
| R19 | WHEN a test calls `runCommandForTest(t, command, standardInput, arguments...)` THE SYSTEM SHALL run that one command with the given arguments and standard input and return its standard output, error output and exit code, printing errors the way `cli.Execute` does. With no arguments it SHALL pass an empty list, never the test binary's own arguments. |
| R20 | WHEN `make test-sidecars` or `make test-runtime` runs THE SYSTEM SHALL run the suite with its toolchain. IF the toolchain or its test runner is missing, too old, or the suite folder does not exist THEN it SHALL print `<label>: NOT RUN (<reason>)` and exit 0. IF the suite runs and fails THEN it SHALL print `<label>: FAILED` and exit non-zero. |
| R21 | WHEN `make verify` runs THE SYSTEM SHALL also run `test-race`, `test-sidecars` and `test-runtime`. |
| R22 | THE SYSTEM SHALL have the package `internal/assets` (doc comment only), `gopkg.in/yaml.v3 v3.0.1` as a direct dependency in `go.mod`, and `.gitignore` entries for `node_modules/`, `.venv/`, `__pycache__/` and `.pytest_cache/`. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Exit-code names and values exactly as in the contracts table. | 06-contracts.md §3; decisions.md D10 |
| D02 | The three FileStore methods and their basic behaviour (create folders, sorted list, missing folder → empty, missing file → nil). | 06-contracts.md §5 S02 |
| D03 | `ListFiles` returns root-relative paths, so a result can go straight to `ReadFile`. | internal/storage/file_store.go:11 (every path is relative to the root) |
| D04 | `ListFiles` hides names ending in `.tmp`, because `LocalFileStore.WriteFile` uses that suffix for its temporary file. Both stores do the same, so the contract test holds. | internal/storage/local_file_store.go:46 |
| D05 | `AppendFile` writes the bytes as given; it adds no newline. The JSONL repositories add `\n` to each line. On a failed write the local store truncates back to the old size. | 06-contracts.md §5 S02 ("no partial line on error"); 05-architecture.md §7 |
| D06 | `MemoryFileStore` cleans every path with `path.Clean`, matching `filepath.Join` in the local store, so both stores agree in the contract tests. | internal/storage/local_file_store.go:67-69; internal/storage/file_store_test.go:10-17 (both stores must behave the same) |
| D07 | Storage returns two sentinel errors, `ErrNotDirectory` and `ErrIsDirectory`, so both stores give the same error for the same misuse. These are raw storage errors; services wrap them. | .claude/rules/errors-and-validation.md ("repositories return raw errors"); 05-architecture.md §2 |
| D08 | `RunBounded` keeps every task's error (no stop-on-first-error). A limit below 1 becomes 1, so a call never deadlocks. | 06-contracts.md §5 S02 (`errors[i]` for `tasks[i]`); research.md #3 (https://pkg.go.dev/golang.org/x/sync/errgroup: limit 0 blocks every start) |
| D09 | `RunBounded` uses goroutines, a buffered channel as the slot counter and a `sync.WaitGroup`. Each task writes only its own slot, so there is no shared write. | decisions.md D06; 05-architecture.md §6 (ADR 0005) |
| D10 | The YAML codec lives in `internal/repositories` only: strict known fields, empty input is an error, a second document is an error, indent 2, encoder closed. | 03-answers.json Q01; decisions.md D01; research.md #2, #2b (local probe of gopkg.in/yaml.v3 v3.0.1) |
| D11 | `go.mod` gets `gopkg.in/yaml.v3 v3.0.1`. The codec uses it, so `go mod tidy` keeps it. | 03-answers.json Q01; .work/S02/research.md #2 |
| D12 | `FORGE_PROJECT_DIR` default `.`. `FORGE_DIR` and `FORGE_PROJECT_DIR` are each relative to the working folder; one is not placed inside the other. | 06-contracts.md §4; 05-architecture.md §7 |
| D13 | `config.go` gets the shared env readers now, because it is never edited after S02. Wave-1 domain configs (S07 core, S09 sidecar) then do not each write a copy, which would not compile after both merge. | 05-architecture.md §3 rule 5; 06-contracts.md §4 (int, duration and choice variables) |
| D14 | `NewAppWithDependencies` gains a second store parameter: `(appConfig, forgeFileStore, projectFileStore, appLogger)`. `NewApp` builds both local stores. | 06-contracts.md §5 S02 (`App gains ProjectFileStore`); internal/app/app.go:35 (only callers app.go:30 and cli_test.go:30) |
| D15 | `newInitCommand(projectService services.ProjectService)` and `newStatusCommand(projectService services.ProjectService)`. `NewRootCommand(application *app.App)` keeps its signature (its caller `execute.go:36` is not owned) and passes `application.ProjectService`. | decisions.md D05; 05-architecture.md §3 rule 4; S03 spec D17 |
| D16 | `runCommandForTest` passes `[]string{}` when no arguments are given. Cobra reads `os.Args[1:]` when its argument list is nil, which in `go test` holds `-test.*` flags. | `$GOMODCACHE/github.com/spf13/cobra@v1.10.2/command.go:1105` (`if c.args == nil … args = os.Args[1:]`); cobra version from go.mod:5 |
| D17 | The toolchain suites run through one script, `scripts/run_or_not_run.sh`, with the lint target's `NOT RUN (<reason>)` wording, exit 0 when not run. `node --test` runs with no file list inside the suite folder, so new `*.test.ts` files are found without a list. | Makefile:45-47; 05-architecture.md §4 (toolchains); research.md #1 (https://nodejs.org/api/test.html default patterns include `.ts`) |
| D18 | Minimum versions: Node 22.18, Python 3.11. With Python, `pytest` must also import, else `NOT RUN (pytest is not installed)`. | decisions.md D07; WRITER-BRIEF §4 (Polyglot); 05-architecture.md §2 |
| D19 | Suite folders: TS sidecar `sidecars/typescript`, Python sidecar `sidecars/python`, TS runtime `internal/assets/typescript/runtime`. | 05-architecture.md §2; 06-contracts.md §7 (runtime modules run with `node --test`) |
| D20 | A new `make test-race` (`go test -race ./internal/...`) is part of `verify`, so the goroutines that ADR 0005 allows are always race-checked. | decisions.md D06; 05-architecture.md §6; S01 §4.1 (ADR 0005 consequence) |
| D21 | `internal/assets/assets.go` holds only the package doc comment. Each area adds its own `<area>_assets.go`. | 05-architecture.md §2 (`internal/assets/` row) |

## 4. Contracts
Refines `06-contracts.md` §3, §4 and §5 S02. Nothing there is renamed.

### 4.1 Exit codes (`internal/apperrors/exit_codes.go`)
```go
const (
    ExitCodeSuccess               = 0
    ExitCodeInternalError         = 1
    ExitCodeInvalidInput          = 2
    ExitCodeNotFound              = 3
    ExitCodeConflict              = 4
    ExitCodeGateNotPassed         = 5  // phase order or a required gate is not approved yet
    ExitCodeCheckFailed           = 6  // a check ran and failed (lint, verify, monitor, A/B ship rule)
    ExitCodeBlocked               = 7  // work stopped and needs a human
    ExitCodePolicyRefused         = 8  // the use policy refuses the request (PRD §14)
    ExitCodeDependencyUnavailable = 9  // a needed tool is missing or broken (node, sidecar, codex, crontab)
    ExitCodeCancelled             = 10 // the user or a budget aborted the run
)
```
No error type is added here. Each domain spec adds its own errors that return these codes.

### 4.2 Storage (`internal/storage/`)
```go
// file_store.go
type FileStore interface {
    ReadFile(relativePath string) ([]byte, error)
    WriteFile(relativePath string, data []byte) error
    FileExists(relativePath string) (bool, error)
    // AppendFile adds data to the end of the file, creating folders and the file when missing.
    // On a failed write no part of data stays in the file.
    AppendFile(relativePath string, data []byte) error
    // ListFiles returns the files directly inside relativeDirectory as root-relative paths,
    // sorted, without sub-folders and without *.tmp names. A missing folder gives an empty list.
    ListFiles(relativeDirectory string) ([]string, error)
    // DeleteFile removes one file. A missing file is not an error.
    DeleteFile(relativePath string) error
    RootDirectory() string
}

// storage_errors.go (new)
var ErrNotDirectory = errors.New("storage: path is a file, not a folder") // ListFiles on a file
var ErrIsDirectory  = errors.New("storage: path is a folder, not a file") // DeleteFile on a folder

const temporaryFileSuffix = ".tmp" // used by LocalFileStore.WriteFile and skipped by ListFiles

// local_file_store.go: the seam that lets a test prove "no partial line" (a test fake replaces *os.File)
type appendTarget interface {
    Write(data []byte) (int, error)
    Truncate(size int64) error
}
func appendWithoutPartialWrite(target appendTarget, data []byte, originalSize int64) error // on a write error: Truncate(originalSize), return the write error
```
Example: after `WriteFile("research/claims.jsonl", …)`, `WriteFile("research/brief.md", …)` and
`WriteFile("research/pages/ab.txt", …)`, `ListFiles("research")` returns
`["research/brief.md", "research/claims.jsonl"]` and `ListFiles("research/pages")` returns `["research/pages/ab.txt"]`.
`AppendFile("events.jsonl", []byte("{\"kind\":\"a\"}\n"))` twice leaves two lines.

### 4.3 Test store (`internal/testutil/testutil.go`)
```go
func (FailingFileStore) AppendFile(string, []byte) error      { return ErrDiskFull }
func (FailingFileStore) ListFiles(string) ([]string, error)    { return nil, ErrDiskFull }
func (FailingFileStore) DeleteFile(string) error               { return ErrDiskFull }
```
`FileExists` keeps returning `false, nil` (`testutil.go:43`).

### 4.4 Bounded runner (`internal/services/parallel_runner.go`)
```go
// ErrNilTask is put in a task's slot when the task itself is nil (a programming error; exit 1).
var ErrNilTask = errors.New("parallel runner: task is nil")

// RunBounded runs every task with at most workerLimit running at once and returns errors[i] for tasks[i].
func RunBounded(ctx context.Context, tasks []func(context.Context) error, workerLimit int) []error
```
`RunBounded` returns a slice of `len(tasks)` (empty, not nil, for no tasks). It never logs; the calling service logs.

### 4.5 YAML codec (`internal/repositories/yaml_codec.go`)
```go
var ErrEmptyYAMLDocument     = errors.New("yaml: the document is empty")
var ErrMultipleYAMLDocuments = errors.New("yaml: only one document is allowed")

const yamlIndentSpaces = 2

// decodeYAMLStrict reads exactly one YAML document into target (a pointer). Unknown fields are errors.
func decodeYAMLStrict(data []byte, target any) error
// encodeYAML writes value as YAML with 2-space indentation.
func encodeYAML(value any) ([]byte, error)
```
Unexported: only repositories call them (ADR 0003). Errors are returned raw; the owning service wraps them.
Example: decoding `name: demo\nextra: 1\n` into a struct with only `name` fails with
`yaml: unmarshal errors:\n  line 2: field extra not found in type …`.

### 4.6 Config (`internal/config/config.go`)
```go
const DefaultProjectDirectory = "."
const ProjectDirectoryEnvName = "FORGE_PROJECT_DIR"

type Config struct {
    ForgeDirectory   string
    // ProjectDirectory is the folder for compiled output (src/, tests/, package.json, forge.lock).
    ProjectDirectory string
    LogLevel         string
}

// Shared readers for every internal/config/<domain>_config.go (unexported, same package).
func readEnvOrDefault(name string, defaultValue string) string                                   // exists
func readIntEnvOrDefault(name string, defaultValue int) (int, error)                             // "must be a whole number"
func readDurationEnvOrDefault(name string, defaultValue time.Duration) (time.Duration, error)    // "must be a positive duration such as 30s"
func readChoiceEnvOrDefault(name string, defaultValue string, allowedValues []string) (string, error) // "must be one of a, b, c"
```
Each helper returns the default for an unset or empty variable. Errors are `apperrors.NewErrInvalidInput(name, reason)`.
`Load` uses `readChoiceEnvOrDefault` for `FORGE_LOG_LEVEL`; its message stays `must be one of debug, info, warn, error`.

### 4.7 App (`internal/app/app.go`)
```go
type App struct {
    Config           config.Config
    Logger           *slog.Logger
    ProjectFileStore storage.FileStore // root = Config.ProjectDirectory
    ProjectService   services.ProjectService
}
func NewApp(appConfig config.Config) *App
func NewAppWithDependencies(appConfig config.Config, forgeFileStore storage.FileStore, projectFileStore storage.FileStore, appLogger *slog.Logger) *App
```

### 4.8 Commands and the command test helper
```go
// internal/cli/init_command.go, status_command.go
func newInitCommand(projectService services.ProjectService) *cobra.Command
func newStatusCommand(projectService services.ProjectService) *cobra.Command
// internal/cli/root_command.go (signature unchanged)
func NewRootCommand(application *app.App) *cobra.Command // newInitCommand(application.ProjectService) …

// internal/cli/command_test_helpers_test.go
type commandTestResult struct {
    Stdout   string
    Stderr   string
    ExitCode int
}
// runCommandForTest runs one freshly built command. Build a new command for every run: Cobra keeps flag values.
func runCommandForTest(t *testing.T, command *cobra.Command, standardInput string, arguments ...string) commandTestResult
```
The helper sets `SilenceErrors` and `SilenceUsage`, wires stdin/stdout/stderr to buffers, and on error calls
`printErrorAndGetExitCode` (`execute.go:48`), so `Stderr` reads `Error: <message>\n` exactly like the real binary.

| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge init` | `<name>` | `--goal string` | `Created forge project "<name>" (phase: intake)` (unchanged) | 0, 2, 4, 1 |
| `forge status` | — | — | `Project:` / `Goal:` / `Phase:` / `Created:` lines (unchanged) | 0, 3, 1 |
| `make test-sidecars` | — | — | per suite: `typescript-sidecar: passed` / `FAILED` / `NOT RUN (<reason>)`, then the same for `python-sidecar` | 0, non-zero on failure |
| `make test-runtime` | — | — | `typescript-runtime: passed` / `FAILED` / `NOT RUN (<reason>)` | 0, non-zero on failure |
| `make test-race` | — | — | `go test -race ./internal/...` output | 0, 1 |

### 4.9 `scripts/run_or_not_run.sh`
```
Usage: scripts/run_or_not_run.sh <label> <suite-directory> <tool> <minimum-version> <command> [arguments...]
Example: scripts/run_or_not_run.sh typescript-runtime internal/assets/typescript/runtime node 22.18 node --test
```
Checks in this order, each printing one line and exiting 0:
1. folder missing → `<label>: NOT RUN (no tests in <suite-directory>)`
2. `<tool>` not on PATH → `<label>: NOT RUN (<tool> is not installed)`
3. version (first `major.minor` in `<tool> --version`) below the minimum → `<label>: NOT RUN (<tool> <found> is older than <minimum-version>)`
4. tool is `python3` and `python3 -c 'import pytest'` fails → `<label>: NOT RUN (pytest is not installed)`

Then it runs `<command> [arguments...]` inside the folder. Exit 0 → `<label>: passed`; otherwise `<label>: FAILED` and
the command's exit code. Bash, `set -euo pipefail`, header comment like `scripts/check_coverage.sh`.

Makefile targets:
```make
test-race: ## Run Go tests with the race detector (ADR 0005)
	go test -race ./internal/...
test-sidecars: ## Run the TypeScript and Python sidecar suites (NOT RUN when the toolchain is missing)
	./scripts/run_or_not_run.sh typescript-sidecar sidecars/typescript node 22.18 node --test
	./scripts/run_or_not_run.sh python-sidecar sidecars/python python3 3.11 python3 -m pytest -q
test-runtime: ## Run the TypeScript runtime suite (NOT RUN when node is missing)
	./scripts/run_or_not_run.sh typescript-runtime internal/assets/typescript/runtime node 22.18 node --test
verify: fmt-check vet build test test-race test-e2e test-sidecars test-runtime cover lint
```
`.PHONY` gains `test-race test-sidecars test-runtime`.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/apperrors/exit_codes.go` (+ `exit_codes_test.go`) | changed | errors | §4.1 | its own constants |
| 2 | `internal/storage/storage_errors.go` | new | storage | two sentinels + `temporaryFileSuffix` | `testutil.go:27` (`ErrDiskFull` sentinel style) |
| 3 | `internal/storage/file_store.go` | changed | storage | interface §4.2 + doc comments | itself |
| 4 | `internal/storage/local_file_store.go` | changed | storage | `AppendFile` (open with `O_APPEND|O_CREATE|O_WRONLY`, remember size, call `appendWithoutPartialWrite`, return the Close error), `ListFiles` (`os.Stat` → file means `ErrNotDirectory`; `os.ReadDir`; skip folders and `.tmp`; join with the directory), `DeleteFile` (`os.Stat` → folder means `ErrIsDirectory`; `os.Remove`; `fs.ErrNotExist` → nil); `WriteFile` uses `temporaryFileSuffix`. Each function ≤ 40 lines; helpers `appendWithoutPartialWrite`, `isTemporaryFileName`. | `WriteFile` `:39-52` |
| 5 | `internal/storage/memory_file_store.go` | changed | storage | `cleanPath` (`path.Clean`) in every method; the three methods under the mutex; a folder exists when some key starts with `<dir>/` | `ReadFile` `:26-35` |
| 6 | `internal/storage/file_store_test.go` | changed | test | contract tests for both stores (§7) | `:19-36` |
| 7 | `internal/storage/local_file_store_test.go`, `failing_file_store_test.go` | new | test | T05 (local-only append failure), T15 (external package) | `file_store_test.go` |
| 8 | `internal/testutil/testutil.go` | changed | test helper | §4.3 | `:36-43` |
| 9 | `internal/repositories/yaml_codec.go` (+ `yaml_codec_test.go`) | new | repository | §4.5 | `project_repository.go:36` (marshal in repository) |
| 10 | `go.mod`, `go.sum` | changed | build | `go get gopkg.in/yaml.v3@v3.0.1 && go mod tidy` | — |
| 11 | `internal/services/parallel_runner.go` (+ `parallel_runner_test.go`) | new | service | §4.4; helper `runOneTask(ctx, task) error` | — |
| 12 | `internal/assets/assets.go` | new | assets | `// Package assets holds files embedded into the forge binary with //go:embed. One <area>_assets.go per area.` + `package assets` | — |
| 13 | `internal/config/config.go` (+ `config_test.go`) | changed | config | §4.6 | `readEnvOrDefault` `:51-57` |
| 14 | `internal/app/app.go` | changed | wiring | §4.7 | itself |
| 15 | `internal/cli/init_command.go`, `status_command.go`, `root_command.go` | changed | cli | §4.8; init keeps its "REFERENCE EXAMPLE" comment | themselves |
| 16 | `internal/cli/command_test_helpers_test.go` | new | test | `runCommandForTest` + its own tests | `cli_test.go:16-27` |
| 17 | `internal/cli/cli_test.go` | changed | test | `newTestApp` uses the new constructor; new init/status tests via `runCommandForTest`; two-store test | itself |
| 18 | `scripts/run_or_not_run.sh` | new | build | §4.9, executable (`chmod +x`) | `scripts/check_coverage.sh` |
| 19 | `Makefile` | changed | build | §4.9 targets, `.PHONY`, `verify` | `lint` `:45-47` |
| 20 | `.gitignore` | changed | build | `node_modules/`, `.venv/`, `__pycache__/`, `.pytest_cache/` under a `# Sidecar and runtime toolchains` comment | itself |
| 21 | `docs/features/002-forge-v1/built/S02-foundation-code-seams.md` | new | docs | names added, test results, NOT RUN lines seen | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `ListFiles("research")` on a store with no `research/` | `[]string{}`, nil (both stores) |
| E02 | `ListFiles("")` and `ListFiles(".")` | root files only, e.g. `["state.json"]`, never `research/claims.jsonl` |
| E03 | `ListFiles("state.json")` (a file) | `nil, storage.ErrNotDirectory` (both stores) |
| E04 | a crash left `research/claims.jsonl.tmp` | `ListFiles("research")` does not show it |
| E05 | `DeleteFile("missing.json")` | nil |
| E06 | `DeleteFile("research")` while `research/claims.jsonl` exists | `storage.ErrIsDirectory`; the file is still there (both stores) |
| E07 | `AppendFile("a/b/events.jsonl", …)` with no folder | folders and file created; content equals data |
| E08 | `AppendFile` with empty data | nil; the file exists afterwards and is unchanged |
| E09 | local append whose write fails part-way | file size equals its size before the call; error returned |
| E10 | memory store: `WriteFile("a/./b.txt")`, then `ReadFile("a/b.txt")` | same bytes |
| E11 | `RunBounded` with no tasks | empty slice, returns at once |
| E12 | `RunBounded` with `workerLimit` 0, -1, or 10 for 3 tasks | all tasks run; peak running ≤ max(1, limit) and ≤ 3 |
| E13 | tasks finish out of order | `errors[i]` still matches `tasks[i]` |
| E14 | ctx cancelled before the call | no task runs; every slot is `context.Canceled` |
| E15 | ctx cancelled while task 1 of 3 runs (limit 1) | task 1 gets a cancelled ctx and its return value is kept; tasks 2 and 3 never start and hold `context.Canceled` |
| E16 | a nil task among two good ones | that slot is `services.ErrNilTask`; the others run |
| E17 | YAML with an unknown field | error naming the field and line 2 |
| E18 | YAML with a duplicate key | error `mapping key "name" already defined at line 1` |
| E19 | empty YAML, or only `# comment` | `ErrEmptyYAMLDocument` |
| E20 | `name: a\n---\nname: b\n` | `ErrMultipleYAMLDocuments` |
| E21 | alias bomb (9 levels of 9 references) | error `yaml: document contains excessive aliasing` |
| E22 | `FORGE_PROJECT_DIR=""` | `ProjectDirectory == "."` |
| E23 | `FORGE_SIDECAR_TIMEOUT=abc` through `readDurationEnvOrDefault`, or `0s` | `ErrInvalidInput`, field `FORGE_SIDECAR_TIMEOUT`, exit 2 |
| E24 | `readIntEnvOrDefault` given `3.5` | `ErrInvalidInput` "must be a whole number" |
| E25 | `readChoiceEnvOrDefault` given `sidecar-go` with allowed `sidecar-ts, sidecar-py, scripted` | `ErrInvalidInput` "must be one of sidecar-ts, sidecar-py, scripted" |
| E26 | `runCommandForTest(t, newStatusCommand(service), "")` with no arguments | runs with `[]string{}`; `-test.*` flags never reach Cobra |
| E27 | `runCommandForTest` on `init` with `Bad Name` | `ExitCode == 2`, `Stderr` starts with `Error: ` and contains `invalid name` |
| E28 | node missing / node v20.11 / folder missing | `NOT RUN (node is not installed)` / `NOT RUN (node 20.11 is older than 22.18)` / `NOT RUN (no tests in sidecars/typescript)`, exit 0 |
| E29 | python3 present, pytest missing | `python-sidecar: NOT RUN (pytest is not installed)`, exit 0 |
| E30 | suite runs and one test fails | `<label>: FAILED`, exit non-zero, `make verify` fails |
| E31 | `FORGE_PROJECT_DIR` points at a folder that does not exist | `forge init` still works; the folder is not created until something writes there (`local_file_store.go:22`) |

## 7. Test plan (TDD order)
Table-driven where there are three or more cases. Stores run through `fileStoresUnderTest(t)`. No mocking libraries.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit | TestNewExitCodesHaveTheirContractValues | `internal/apperrors/exit_codes_test.go` | table 5–10 constant == value |
| T02 | R01 | unit | TestExitCodeForReturnsTheCodeAnErrorReports | `internal/apperrors/exit_codes_test.go` | a tiny test error type returning 5…10 maps through `ExitCodeFor` |
| T03 | R02 | unit | TestFileStoreAppendCreatesFoldersAndAddsToTheEnd | `internal/storage/file_store_test.go` | E07, two appends = two lines |
| T04 | R02 | unit | TestFileStoreAppendWithEmptyDataCreatesTheFile | `internal/storage/file_store_test.go` | E08 |
| T05 | R03 | unit | TestAppendThatFailsPartWayTruncatesBackToTheOldSize | `internal/storage/local_file_store_test.go` | E09: a fake `appendTarget` writes half the bytes then fails; `appendWithoutPartialWrite` returns the error and calls `Truncate(originalSize)`. A second case: `AppendFile` on a read-only file (chmod 0o444) returns an error and the content is unchanged (skipped with a reason when running as root) |
| T06 | R04 | unit | TestFileStoreListFilesReturnsSortedDirectChildren | `internal/storage/file_store_test.go` | §4.2 example, sub-folder files excluded |
| T07 | R04 | unit | TestFileStoreListFilesOfAMissingFolderIsEmpty | `internal/storage/file_store_test.go` | E01 |
| T08 | R04 | unit | TestFileStoreListFilesOfTheRootListsRootFilesOnly | `internal/storage/file_store_test.go` | E02 for `""` and `"."` |
| T09 | R04 | unit | TestFileStoreListFilesHidesTemporaryFiles | `internal/storage/file_store_test.go` | E04 |
| T10 | R05 | unit | TestFileStoreListFilesOfAFileReturnsNotDirectory | `internal/storage/file_store_test.go` | E03 |
| T11 | R06 | unit | TestFileStoreDeleteRemovesTheFile | `internal/storage/file_store_test.go` | exists → gone |
| T12 | R06 | unit | TestFileStoreDeleteOfAMissingFileSucceeds | `internal/storage/file_store_test.go` | E05 |
| T13 | R06 | unit | TestFileStoreDeleteOfAFolderReturnsIsDirectory | `internal/storage/file_store_test.go` | E06 |
| T14 | R07 | unit | TestFileStoreTreatsEquivalentPathsAsTheSameFile | `internal/storage/file_store_test.go` | E10 for `a/./b`, `a//b`, `a/x/../b` |
| T15 | R08 | unit | TestFailingFileStoreFailsEveryNewMethod | `internal/storage/failing_file_store_test.go` (package `storage_test`) | `var _ storage.FileStore = testutil.FailingFileStore{}`; three calls return `testutil.ErrDiskFull`. The external test package avoids an import cycle if a later `testutil/<domain>_fakes.go` imports `storage` |
| T16 | R09 | unit | TestRunBoundedReturnsEachTasksErrorInItsSlot | `internal/services/parallel_runner_test.go` | E13: tasks sleep different short times, slot order holds |
| T17 | R09, R10 | unit | TestRunBoundedNeverRunsMoreThanTheLimit | `internal/services/parallel_runner_test.go` | E12 table (limit -1, 0, 1, 2, 10): a mutex-guarded running counter records the peak |
| T18 | R09 | unit | TestRunBoundedWithNoTasksReturnsAnEmptySlice | `internal/services/parallel_runner_test.go` | E11, `len == 0`, not nil |
| T19 | R10 | unit | TestRunBoundedPutsErrNilTaskInTheSlotOfANilTask | `internal/services/parallel_runner_test.go` | E16 |
| T20 | R11 | unit | TestRunBoundedWithACancelledContextStartsNoTask | `internal/services/parallel_runner_test.go` | E14 |
| T21 | R11 | unit | TestRunBoundedCancelledMidwaySkipsTasksNotYetStarted | `internal/services/parallel_runner_test.go` | E15: task 1 cancels ctx and returns its own error |
| T22 | R12 | unit | TestDecodeYAMLStrictRejectsBadDocuments | `internal/repositories/yaml_codec_test.go` | table: unknown field (E17), duplicate key (E18), syntax error, alias bomb (E21); message has the line |
| T23 | R13 | unit | TestDecodeYAMLStrictRejectsEmptyAndMultipleDocuments | `internal/repositories/yaml_codec_test.go` | E19, E20 with `errors.Is` |
| T24 | R14 | unit | TestEncodeYAMLRoundTripsWithTwoSpaceIndent | `internal/repositories/yaml_codec_test.go` | nested struct with `yaml` tags: indent 2, decode gives an equal value |
| T25 | R15 | unit | TestLoadReadsTheProjectDirectory | `internal/config/config_test.go` | default `.` (E22) and set value |
| T26 | R16 | unit | TestSharedEnvReadersReturnDefaultsAndParseValues | `internal/config/config_test.go` | int, duration, choice: unset → default, good value parsed |
| T27 | R16 | unit | TestSharedEnvReadersRejectBadValuesNamingTheVariable | `internal/config/config_test.go` | E23–E25 table; `ErrInvalidInput.Field` is the variable name; `ExitCodeFor` = 2 |
| T28 | R16 | unit | TestLoadWithBadLogLevelKeepsItsMessage | `internal/config/config_test.go` | message unchanged after moving to `readChoiceEnvOrDefault` |
| T29 | R19 | command | TestRunCommandForTestCapturesOutputAndExitCode | `internal/cli/command_test_helpers_test.go` | stdout of `init demo`; E27 stderr + exit 2 |
| T30 | R19 | command | TestRunCommandForTestWithNoArgumentsDoesNotReadProcessArguments | `internal/cli/command_test_helpers_test.go` | E26: `status` on an empty store exits 3, not a flag-parse error |
| T31 | R19 | command | TestRunCommandForTestPassesStandardInput | `internal/cli/command_test_helpers_test.go` | a tiny test-only command echoes `command.InOrStdin()` |
| T32 | R18 | command | TestInitCommandBuiltFromAServiceCreatesTheProject | `internal/cli/cli_test.go` | `newInitCommand(service)` via `runCommandForTest`; output unchanged |
| T33 | R18 | command | TestStatusCommandBuiltFromAServiceShowsTheProject | `internal/cli/cli_test.go` | four lines unchanged; no project → exit 3 |
| T34 | R17 | command | TestInitWritesStateIntoTheForgeStoreNotTheProjectStore | `internal/cli/cli_test.go` | two memory stores; `state.json` only in the forge store; `App.ProjectFileStore` is the second store |
| T35 | R18 | command | TestInitThenStatusShowsTheProject (existing, kept) | `internal/cli/cli_test.go` | root wiring through `RunWithApp` still works |
| T36 | R20 | script | run_or_not_run.sh by hand (no Go test) | `scripts/run_or_not_run.sh` | in `t.TempDir`-like scratch: `PATH=/usr/bin:/bin` without node → NOT RUN line, exit 0; missing folder → NOT RUN; a folder with a failing `*.test.ts` → `FAILED`, non-zero. Output pasted into the built note |
| T37 | R21 | repo check | make verify | `Makefile` | runs test-race, test-sidecars, test-runtime; with no suite folders yet all three toolchain lines say `NOT RUN (no tests in …)` |
| T38 | R22 | repo check | go mod verify and grep | `go.mod`, `.gitignore`, `internal/assets/assets.go` | `gopkg.in/yaml.v3 v3.0.1` in the direct `require`; four ignore lines; `go vet ./internal/assets/` passes |
| T39 | R17 | e2e (handed to wire-wave-1) | TestInitWithProjectDirectoryOutsideStillWritesStateIntoForgeDir | `tests/e2e/wave_01_e2e_test.go` (S11) | E31: real binary with `FORGE_PROJECT_DIR=<tmp>/missing` exits 0, `.forge/state.json` exists, `<tmp>/missing` is not created |

## 8. Out of scope
- Domain errors for codes 5–10 (each domain spec adds its own `<domain>_errors.go`).
- `.forge/state.json` schema changes and the `status` output change (S03).
- Path-escape protection for `../` in `FileStore` (Q02); agent write paths are checked by the tool-call gate (S08).
- Any TS or Python code, `package.json` or `pyproject.toml` (S15, S16, S26, S27).
- Wiring for later specs: this spec edits `app.go` and `root_command.go` only for the existing `project` domain.
  The wire-wave-1 spec (S11) adds T39 to `tests/e2e/wave_01_e2e_test.go` and keeps
  `newInitCommand(application.ProjectService)` and `newStatusCommand(application.ProjectService)` in the root list.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should `LocalFileStore.AppendFile` lock, so two goroutines can append to the same file safely? | No lock (ADR 0005 allows `sync` only in three places, and the `MemoryFileStore` mutex). Each append is one `Write` on an `O_APPEND` file. A service that fans out with `RunBounded` collects results and appends from the calling goroutine. |
| Q02 | Should `FileStore` reject paths that leave the root (`../x`)? | Unchanged in this spec (existing behaviour, `local_file_store.go:67-69`). Agent-written paths are checked by the tool-call gate (S08). |
| Q03 | Should `FORGE_DIR` be resolved inside `FORGE_PROJECT_DIR`? | No: both are relative to the working folder (D12). |
| Q04 | Should `test-runtime` also run tests found in `internal/assets/typescript/project/` and `nodes/` templates? | No: only `runtime/`. Templates are rendered into a user project and tested there (S34, S39). |

## 10. Verification
```bash
go get gopkg.in/yaml.v3@v3.0.1 && go mod tidy && grep -n 'gopkg.in/yaml.v3 v3.0.1' go.mod
gofmt -l . && go build ./... && go vet ./... && go vet -tags e2e ./...
go test ./internal/apperrors/... ./internal/storage/... ./internal/repositories/... ./internal/services/... ./internal/config/... ./internal/cli/...
go test -race ./internal/services/... ./internal/storage/...
chmod +x scripts/run_or_not_run.sh
scripts/run_or_not_run.sh demo /no/such/folder node 22.18 node --test        # demo: NOT RUN (no tests in /no/such/folder), exit 0
PATH=/usr/bin:/bin scripts/run_or_not_run.sh demo . node 22.18 node --test    # NOT RUN (node is not installed) when node is not in /usr/bin
make test-sidecars && make test-runtime   # NOT RUN (no tests in …) until S15/S16/S26 add the folders
make verify
```

## 11. Research notes
See `.work/S02/research.md`. Adopted: `node --test` default `.ts` patterns, so no file list (D17); strict YAML decoding with
known fields, empty and second-document checks, and alias-bomb rejection, all confirmed by a local probe (D10);
a bounded limit with every error kept instead of errgroup's stop on first error (D08).
