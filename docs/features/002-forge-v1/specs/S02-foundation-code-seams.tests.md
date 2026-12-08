# S02 · Foundation code seams: test manifest

Written by `feature-tdd` on 2026-12-09, on branch `feature/002-S02-foundation-code-seams` (base `feature/002-forge-v1`).
Rows T01–T39 come from spec §7. Rows T40–T50 are new; they come from the edge-case-finder list (step 2, below).
"red: compile" means the package does not build, so every test in it fails. The missing name is given in brackets.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | TestNewExitCodesHaveTheirContractValues | `internal/apperrors/exit_codes_test.go` | red: compile (undefined: ExitCodeGateNotPassed …ExitCodeCancelled) |
| T02 | R01 | TestExitCodeForReturnsTheCodeAnErrorReports | `internal/apperrors/exit_codes_test.go` | red: compile (undefined: ExitCodeGateNotPassed …) |
| T03 | R02 | TestFileStoreAppendCreatesFoldersAndAddsToTheEnd | `internal/storage/file_store_test.go` | red: compile (FileStore has no method AppendFile) |
| T04 | R02 | TestFileStoreAppendWithEmptyDataCreatesTheFile | `internal/storage/file_store_test.go` | red: compile (FileStore has no method AppendFile) |
| T05 | R03 | TestAppendThatFailsPartWayTruncatesBackToTheOldSize | `internal/storage/local_file_store_test.go` | red: compile (undefined: appendWithoutPartialWrite; LocalFileStore has no AppendFile). The read-only case skips when running as root |
| T06 | R04 | TestFileStoreListFilesReturnsSortedDirectChildren | `internal/storage/file_store_test.go` | red: compile (FileStore has no method ListFiles) |
| T07 | R04 | TestFileStoreListFilesOfAMissingFolderIsEmpty | `internal/storage/file_store_test.go` | red: compile (FileStore has no method ListFiles) |
| T08 | R04 | TestFileStoreListFilesOfTheRootListsRootFilesOnly | `internal/storage/file_store_test.go` | red: compile (FileStore has no method ListFiles) |
| T09 | R04 | TestFileStoreListFilesHidesTemporaryFiles | `internal/storage/file_store_test.go` | red: compile (undefined: temporaryFileSuffix; no ListFiles) |
| T10 | R05 | TestFileStoreListFilesOfAFileReturnsNotDirectory | `internal/storage/file_store_test.go` | red: compile (undefined: ErrNotDirectory; no ListFiles) |
| T11 | R06 | TestFileStoreDeleteRemovesTheFile | `internal/storage/file_store_test.go` | red: compile (FileStore has no method DeleteFile) |
| T12 | R06 | TestFileStoreDeleteOfAMissingFileSucceeds | `internal/storage/file_store_test.go` | red: compile (FileStore has no method DeleteFile) |
| T13 | R06 | TestFileStoreDeleteOfAFolderReturnsIsDirectory | `internal/storage/file_store_test.go` | red: compile (undefined: ErrIsDirectory; no DeleteFile) |
| T14 | R07 | TestFileStoreTreatsEquivalentPathsAsTheSameFile | `internal/storage/file_store_test.go` | red: compile (no AppendFile). When it compiles, the memory store fails the assertion until `cleanPath` exists |
| T15 | R08 | TestFailingFileStoreFailsEveryNewMethod | `internal/storage/failing_file_store_test.go` (package `storage_test`) | red: compile (testutil.FailingFileStore has no AppendFile/ListFiles/DeleteFile) |
| T16 | R09 | TestRunBoundedReturnsEachTasksErrorInItsSlot | `internal/services/parallel_runner_test.go` | red: compile (undefined: RunBounded) |
| T17 | R09, R10 | TestRunBoundedNeverRunsMoreThanTheLimit | `internal/services/parallel_runner_test.go` | red: compile (undefined: RunBounded) |
| T18 | R09 | TestRunBoundedWithNoTasksReturnsAnEmptySlice | `internal/services/parallel_runner_test.go` | red: compile (undefined: RunBounded) |
| T19 | R10 | TestRunBoundedPutsErrNilTaskInTheSlotOfANilTask | `internal/services/parallel_runner_test.go` | red: compile (undefined: RunBounded, ErrNilTask) |
| T20 | R11 | TestRunBoundedWithACancelledContextStartsNoTask | `internal/services/parallel_runner_test.go` | red: compile (undefined: RunBounded) |
| T21 | R11 | TestRunBoundedCancelledMidwaySkipsTasksNotYetStarted | `internal/services/parallel_runner_test.go` | red: compile (undefined: RunBounded) |
| T22 | R12 | TestDecodeYAMLStrictRejectsBadDocuments | `internal/repositories/yaml_codec_test.go` | red: compile (undefined: decodeYAMLStrict) |
| T23 | R13 | TestDecodeYAMLStrictRejectsEmptyAndMultipleDocuments | `internal/repositories/yaml_codec_test.go` | red: compile (undefined: ErrEmptyYAMLDocument, ErrMultipleYAMLDocuments) |
| T24 | R14 | TestEncodeYAMLRoundTripsWithTwoSpaceIndent | `internal/repositories/yaml_codec_test.go` | red: compile (undefined: encodeYAML) |
| T25 | R15 | TestLoadReadsTheProjectDirectory | `internal/config/config_test.go` | red: compile (undefined: DefaultProjectDirectory, ProjectDirectoryEnvName; Config has no ProjectDirectory) |
| T26 | R16 | TestSharedEnvReadersReturnDefaultsAndParseValues | `internal/config/config_test.go` | red: compile (undefined: readIntEnvOrDefault, readDurationEnvOrDefault, readChoiceEnvOrDefault) |
| T27 | R16 | TestSharedEnvReadersRejectBadValuesNamingTheVariable | `internal/config/config_test.go` | red: compile (undefined: the three readers) |
| T28 | R16 | TestLoadWithBadLogLevelKeepsItsMessage | `internal/config/config_test.go` | red: compile (package). Guards existing behaviour: the message already matches today (`config.go:41`) |
| T29 | R19 | TestRunCommandForTestCapturesOutputAndExitCode | `internal/cli/command_test_helpers_test.go` | red: compile (newInitCommand takes *app.App, not services.ProjectService) |
| T30 | R19 | TestRunCommandForTestWithNoArgumentsDoesNotReadProcessArguments | `internal/cli/command_test_helpers_test.go` | red: compile (newStatusCommand takes *app.App) |
| T31 | R19 | TestRunCommandForTestPassesStandardInput | `internal/cli/command_test_helpers_test.go` | red: compile (package). Tests the helper itself; it needs no production change |
| T32 | R18 | TestInitCommandBuiltFromAServiceCreatesTheProject | `internal/cli/cli_test.go` | red: compile (newInitCommand takes *app.App) |
| T33 | R18 | TestStatusCommandBuiltFromAServiceShowsTheProject | `internal/cli/cli_test.go` | red: compile (newStatusCommand takes *app.App) |
| T34 | R17 | TestInitWritesStateIntoTheForgeStoreNotTheProjectStore | `internal/cli/cli_test.go` | red: compile (NewAppWithDependencies has 3 parameters; App has no ProjectFileStore; no ListFiles) |
| T35 | R18 | TestInitThenStatusShowsTheProject (existing, kept) | `internal/cli/cli_test.go` | red: compile (`newTestApp` now passes two stores to NewAppWithDependencies). Guards existing behaviour |
| T36 | R20 | run_or_not_run.sh by hand (no Go test) | `scripts/run_or_not_run.sh` | red: the script does not exist. Run by hand in feature-execute; its cases are also automated in T49 |
| T37 | R21 | make verify | `Makefile` | red: `make -n test-race` gives "No rule to make target `test-race'" |
| T38 | R22 | go mod verify and grep | `go.mod`, `.gitignore`, `internal/assets/assets.go` | red: no `gopkg.in/yaml.v3 v3.0.1` in go.mod, 0 of 4 ignore lines, no `internal/assets/` |
| T39 | R17 | TestInitWithProjectDirectoryOutsideStillWritesStateIntoForgeDir | `tests/e2e/wave_01_e2e_test.go` (S11) | not written here: handed to wire-wave-1 (S11) per spec §7 and §8 |
| T40 | R04, R07 | TestFileStoreListFilesCleansTheFolderPath | `internal/storage/file_store_test.go` | red: compile (FileStore has no method ListFiles) |
| T41 | R04 | TestFileStoreListFilesSortsByByteOrder | `internal/storage/file_store_test.go` | red: compile (FileStore has no method ListFiles) |
| T42 | R04 | TestLocalListFilesOfAnUnreadableFolderReturnsTheError | `internal/storage/local_file_store_test.go` | red: compile (LocalFileStore has no ListFiles). Skips when running as root |
| T43 | R02 | TestLocalAppendIntoAReadOnlyFolderFailsAndCreatesNoFile | `internal/storage/local_file_store_test.go` | red: compile (LocalFileStore has no AppendFile). Skips when running as root |
| T44 | R03 | TestAppendWithoutPartialWriteKeepsTheWriteErrorAndOnlyTruncatesOnFailure | `internal/storage/local_file_store_test.go` | red: compile (undefined: appendWithoutPartialWrite) |
| T45 | R02 | TestFileStoreAppendKeepsACopyOfTheData | `internal/storage/file_store_test.go` | red: compile (FileStore has no method AppendFile) |
| T46 | R11 | TestRunBoundedWithAnExpiredDeadlineStartsNoTask | `internal/services/parallel_runner_test.go` | red: compile (undefined: RunBounded) |
| T47 | R12, R13 | TestDecodeYAMLStrictHandlesRealWorldInputForms | `internal/repositories/yaml_codec_test.go` | red: compile (undefined: decodeYAMLStrict, ErrMultipleYAMLDocuments) |
| T48 | R16 | TestSharedEnvReadersRejectBoundaryValues | `internal/config/config_test.go` | red: compile (undefined: the three readers) |
| T49 | R20 | TestRunOrNotRunReportsEachOutcome | `tests/scripts/run_or_not_run_test.go` | red: assertion (all 11 cases: "could not start …/scripts/run_or_not_run.sh: no such file or directory") |
| T50 | R20 | TestRunOrNotRunWithTooFewArgumentsFails | `tests/scripts/run_or_not_run_test.go` | red: assertion ("could not start …/scripts/run_or_not_run.sh") |

Commands run (2026-12-09): `go test` on `./internal/apperrors/`, `./internal/storage/`, `./internal/services/`,
`./internal/repositories/`, `./internal/config/`, `./internal/cli/` (all fail to build, missing names as above) and
`./tests/scripts/` (13 FAIL lines: 11 subtests, their parent and T50). `go vet ./tests/scripts/` and
`go vet -tags e2e ./tests/...` pass. `gofmt -l .` prints nothing.
`.claude/scripts/check_changed_paths.sh tests-only feature/002-forge-v1` prints `check_changed_paths: ok (tests-only)`.
Not run: `make verify`, `make test-race`, `make lint` (golangci-lint is not installed, so it would print NOT RUN). These are for feature-execute.

Side effect for feature-execute: the existing tests in `internal/services`, `internal/storage`, `internal/config`, `internal/cli`,
`internal/repositories` and `internal/apperrors` cannot build until the production names exist, so `make test` is red as a whole.

## Edge cases found in step 1 and not in spec §7 (step 2)

Covered by §7 already, so no change: E01–E10, E23–E28, E32, E33, E37, E39 (the finder marked them covered).

| edge case | decision | row / reason |
|---|---|---|
| E11 `AppendFile` onto a folder path, or under a parent that is a file | out of scope | The spec does not define it. The memory store has no folder concept (D06 cleans paths only). Making both stores agree would mean adding folder tracking that no spec asks for. The local store returns the OS error, which is never ignored |
| E12 `WriteFile`/`AppendFile`/`ReadFile` on a folder path | out of scope | Same reason as E11. Existing methods are unchanged by this spec |
| E13 memory key `a` next to key `a/b` | out of scope | That state cannot happen on a real disk, and it is not tested. Expected: an exact key match counts as a file first (T10, spec §5 row 5) |
| E14 `research/`, `./research`, `a/..` | new row | T40 |
| E15 byte order with upper case, spaces, digits, non-ASCII | new row | T41 |
| E16 a real file ending in `.tmp` is hidden | covered | T09. This is by design (D04): `.tmp` is reserved for `WriteFile` |
| E17 `DeleteFile` also removing a leftover `x.tmp` | out of scope | Unspecified. Default: `DeleteFile` removes only the named path |
| E18 unreadable folder | new row | T42 (the error is returned, not an empty list). A dangling symlink is out of scope: `ReadDir` lists it as a non-folder entry, so it shows as a file name |
| E19 read-only folder where the file is new | new row | T43 (T05 already covers the read-only file) |
| E20 write and truncate both fail; Stat or Close fail | new row + out of scope | T44: the write error wins, and a good write never truncates. Stat and Close failures cannot be faked through the `appendTarget` seam without faking `*os.File`, so they are out of scope |
| E21 concurrent `AppendFile` | out of scope | Q01 default: no lock. Services append from the calling goroutine |
| E22 the memory store must copy the appended slice | new row | T45 (both stores) |
| E29 a task that panics | out of scope | A panic is a programming error, and D09 does not recover. Go's default (crash with a stack trace) is kept |
| E30 a deadline instead of a cancel | new row | T46 |
| E31 a task that returns `ctx.Err()` itself; a nil `ctx` | covered + out of scope | The slot keeps whatever the task returns (T21). A nil `ctx` breaks the Go convention (`context` package docs) |
| E34 BOM, CRLF, tabs, invalid UTF-8 | new row | T47 covers CRLF, BOM and tab indentation (syntax error naming line 2). Invalid UTF-8 returns the library's error raw, like the T22 syntax case |
| E35 non-pointer target; encoding a chan or func | out of scope | A probe of yaml.v3 v3.0.1 on 2026-12-09 shows `Marshal` panics on a `chan`. Repositories encode only plain model structs (models hold data only), and adding `recover` would be clever code (simple-code.md) |
| E36 trailing `a: 1\n---\n`; very large input | new row + out of scope | T47: a trailing `---` counts as a second document (probe: the second `Decode` returns a document node, not `io.EOF`). Large input is out of scope because the alias limit (T22) bounds expansion |
| E38 absolute `FORGE_PROJECT_DIR` with a space; a path that is a file; nesting | covered + out of scope | T25 has an absolute path with a space, taken as given. A path that is a file fails at the first write (out of scope). Nesting is decided by D12/Q03 (no nesting) |
| E40 boundary values for the readers | new row | T48: no trimming, no case folding, `-5s` rejected, int overflow rejected. Negative ints are left to each domain's range check (out of scope) |
| Script: the suite path is a file | new row | T49 "suite path is a file" (counts as missing) |
| Script: no `major.minor` in the version output | out of scope | Real `node` and `python3` always print one. Wording is unspecified |
| Script: leading `v` in `v22.18.0` | new row | T49 "node older major with a leading v" |
| Script: `22.9` is below `22.18` | new row | T49 "minor version compared as a number", plus "newer major with a lower minor passes" |
| Script: a suite path with spaces | new row | T49 "suite folder with spaces" |
| Script: fewer than 5 arguments | new row | T50 |
| Script: under `set -e`, FAILED keeps the exit code | new row | T49 "suite fails and keeps the exit code" (exit 3) |
| Script: relative or absolute suite directory | covered | T49 uses absolute paths. The Makefile's relative paths are checked by T37 |
| `make verify` order when `test-race` fails | covered | T37 (make stops at the first failing prerequisite) |
| `NewAppWithDependencies` callers; a nil `ProjectFileStore` | covered + out of scope | T34 and `newTestApp` in `cli_test.go` use the 4-parameter constructor. A nil store is a wiring bug: `NewApp` always builds both stores |
| `FailingFileStore.FileExists` stays `false, nil` | out of scope | Spec §4.3 keeps it on purpose |
| `go.sum` and `go mod tidy` keeping yaml.v3 | covered | T38 (the codec imports it, D11) |
| `runCommandForTest` called twice on one command, or a command that panics | out of scope | The helper's doc comment says to build a new command for every run (§4.8). A panic fails the test, which is the right outcome |

## Decisions taken in this stage

- D?? · 2026-12-09 · `ListFiles` cleans the folder path in both stores: `research/` and `./research` mean `research`, and a path that cleans to `.` (such as `a/..`) lists the root. Returned paths are clean root-relative paths · source: spec R04, R07, D06 · by: feature-tdd
- D?? · 2026-12-09 · `ListFiles` sorts by plain byte order (upper case before lower case, no case folding), in both stores · source: spec R04 · by: feature-tdd
- D?? · 2026-12-09 · Only a missing folder gives the empty list. Any other `ListFiles` error (for example an unreadable folder) is returned as is · source: spec R04; AGENTS.md §2 (never ignore an error) · by: feature-tdd
- D?? · 2026-12-09 · `appendWithoutPartialWrite` returns the write error even when `Truncate` also fails, and never truncates after a good write · source: spec §4.2 (on a write error: Truncate, return the write error); D05 · by: feature-tdd
- D?? · 2026-12-09 · `decodeYAMLStrict` treats a trailing `---` with nothing after it as a second document (`ErrMultipleYAMLDocuments`). CRLF and a UTF-8 BOM decode normally · source: .work/S02/research.md #2 (the second Decode must return io.EOF); local probe of yaml.v3 v3.0.1 on 2026-12-09 · by: feature-tdd
- D?? · 2026-12-09 · The shared env readers do not trim spaces or fold case (`" "`, `SCRIPTED` and `" scripted "` are rejected). `-5s` and int overflow are rejected. A negative int is left to each domain's range check · source: spec §4.6 reasons; exact match today at internal/config/config.go:41 · by: feature-tdd
- D?? · 2026-12-09 · `scripts/run_or_not_run.sh`: a suite path that is not a folder counts as missing (`NOT RUN (no tests in …)`). The version is the first `major.minor` with any leading `v` ignored, compared as numbers (major first, then minor). Fewer than 5 arguments is a usage error with a non-zero exit · source: spec §4.9; `node --version` prints `v22.18.0` · by: feature-tdd
- D?? · 2026-12-09 · The script is tested automatically by `tests/scripts/run_or_not_run_test.go`, which puts fake `node`/`python3` programs first on PATH. That is a new test file outside the files the S02 Owns cell lists, but it is under `tests/**`. T36 stays the by-hand check · source: default (an automated test beats a by-hand check) · by: feature-tdd
- D?? · 2026-12-09 · `encodeYAML` does not recover from yaml.v3 panics on `chan`/`func` values · source: yaml.v3 v3.0.1 probe; simple-code.md (no clever code); models are plain data · by: feature-tdd
