# S09 · Sidecar protocol and Go client: test manifest

Written by `feature-tdd` on 2026-12-09, on branch `feature/002-S09-sidecar-protocol-go-client` (base `feature/002-forge-v1`).
Rows T01–T24 come from spec §7. Rows T25–T43 are new. They come from the edge-case-finder list (step 2, below).
"red: compile" means the package does not build, so every test in it fails. The first missing names are given in brackets.
Rows marked "then: assertion" stay red after the Go types exist, until the files in `sidecars/protocol/` are written.

The test code was type-checked (`go vet`, darwin, linux and windows) against throwaway stubs in a scratch copy outside the
worktree. Both fake roles were run by hand there. No stub or production file is in this branch.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R18 | TestLoadSidecarConfigUsesDefaultsAndOverrides | `internal/config/sidecar_config_test.go` | red: compile (undefined: loadSidecarConfigWith, LoadSidecarConfig, sidecarHomeEnvName, sidecarTimeoutEnvName, sidecarFolderName, defaultSidecarTimeout) |
| T02 | R18 | TestLoadSidecarConfigRejectsBadTimeout | `internal/config/sidecar_config_test.go` | red: compile (undefined: loadSidecarConfigWith …) |
| T03 | R01 | TestProtocolHasSchemasForEveryMethod | `internal/sidecar/protocol_files_test.go` | red: compile (undefined: ProcessSpec, Client, Handlers, Start …); then: assertion (no `sidecars/protocol/schemas/*.schema.json`) |
| T04 | R01 | TestErrorCodesFileListsEveryCode | `internal/sidecar/protocol_files_test.go` | red: compile (undefined: errorCodeParseError … errorCodeBudgetExceeded); then: assertion (no `error_codes.json`) |
| T05 | R01 | TestConformanceTranscriptsAreWellFormed | `internal/sidecar/protocol_files_test.go` | red: compile (package); then: assertion (no `conformance/01…08_*.json`) |
| T06 | R03 | TestStartRejectsInvalidProcessSpec | `internal/sidecar/client_test.go` | red: compile (undefined: ProcessSpec, Start, Handlers) |
| T07 | R02, R08 | TestStartCompletesHelloAndReportsCapabilities | `internal/sidecar/client_test.go` | red: compile (undefined: Start, HelloParams, ProtocolVersion) |
| T08 | R04 | TestStartReturnsUnavailableWhenSidecarFailsHandshake | `internal/sidecar/client_test.go` | red: compile (undefined: Start; apperrors.ErrSidecarUnavailable) |
| T09 | R05 | TestStartReturnsProtocolMismatchForWrongVersionOrLanguage | `internal/sidecar/client_test.go` | red: compile (undefined: Start; apperrors.ErrSidecarProtocolMismatch) |
| T10 | R06 | TestCallWritesOneCompactLinePerMessage | `internal/sidecar/framing_test.go` | red: compile (undefined: Client, Start) |
| T11 | R06 | TestCallRejectsMessageLargerThanMaxLine | `internal/sidecar/client_test.go` | red: compile (undefined: defaultMaxLineBytes; apperrors.ErrSidecarMessageTooLarge) |
| T12 | R07 | TestReaderIgnoresStrayLinesAndAcceptsCRLF | `internal/sidecar/client_test.go` | red: compile (undefined: Start, Client) |
| T13 | R07 | TestOverlongLineBreaksTheClient | `internal/sidecar/client_test.go` | red: compile (undefined: defaultMaxLineBytes; apperrors.ErrSidecarProtocolViolation) |
| T14 | R08 | TestConcurrentCallsGetTheirOwnResults | `internal/sidecar/client_test.go` | red: compile (undefined: Client). Run with `-race` (spec §10) |
| T15 | R09 | TestCallToMissingCapabilityFailsWithoutSending | `internal/sidecar/client_test.go` | red: compile (undefined: apperrors.ErrCapabilityNotSupported) |
| T16 | R10 | TestRemoteErrorsBecomeTypedErrors | `internal/sidecar/client_test.go` | red: compile (undefined: Client; remote error types) |
| T17 | R11 | TestCallCancelledOrTimedOutReturnsTypedError | `internal/sidecar/client_test.go` | red: compile (undefined: apperrors.ErrSidecarCallCancelled, ErrSidecarCallTimedOut) |
| T18 | R12 | TestNotificationsArriveInOrder | `internal/sidecar/client_test.go` | red: compile (undefined: Handlers) |
| T19 | R13 | TestSidecarRequestsAreAnsweredByHandler | `internal/sidecar/client_test.go` | red: compile (undefined: Handlers, Client) |
| T20 | R14 | TestStderrLinesAreLoggedAtDebug | `internal/sidecar/stderr_writer_test.go` | red: compile (undefined: maxStderrLineBytes, LanguageTypeScript) |
| T21 | R15 | TestCrashFailsPendingAndLaterCalls | `internal/sidecar/client_test.go` | red: compile (undefined: apperrors.ErrSidecarCrashed) |
| T22 | R16 | TestCloseShutsDownGracefullyThenKills | `internal/sidecar/client_test.go` | red: compile (undefined: apperrors.ErrSidecarClosed) |
| T23 | R17 | TestStartContextCancelKillsSidecar | `internal/sidecar/client_test.go` | red: compile (undefined: Start) |
| T24 | R19 | TestGoClientReplaysEveryConformanceTranscript | `internal/sidecar/conformance_test.go` | red: compile (undefined: Client, Start); then: assertion ("expected conformance transcripts … found none") |
| T25 | R04, E05 | TestStartWithTinyMaxLineFailsAndStopsTheProcess | `internal/sidecar/client_test.go` | red: compile (undefined: Start) |
| T26 | R02, R09, E11, E14 | TestHelloCapabilitiesAreCopiedAndMayBeEmpty | `internal/sidecar/client_test.go` | red: compile (undefined: Client) |
| T27 | R11, E15 | TestStartContextDoneDuringHandshakeReturnsTypedError | `internal/sidecar/client_test.go` | red: compile (undefined: Start) |
| T28 | R07, R12, R13, E16, E38 | TestStartSkipsStrayLinesAndServesHandlersBeforeHello | `internal/sidecar/client_test.go` | red: compile (undefined: Start, Handlers) |
| T29 | R06, R07, E21 | TestMaxLineBoundaryIsInclusive | `internal/sidecar/framing_test.go` | red: compile (undefined: Client; apperrors.ErrSidecarMessageTooLarge) |
| T30 | E23, E26 | TestCallRejectsBlankMethodAndUnencodableParams | `internal/sidecar/client_test.go` | red: compile (undefined: Client) |
| T31 | E25 | TestCallWithNilParamsSendsEmptyObjectAndNilResultDiscards | `internal/sidecar/framing_test.go` | red: compile (undefined: Client) |
| T32 | R10, E24 | TestCallWithResultThatDoesNotFitReturnsProtocolViolation | `internal/sidecar/client_test.go` | red: compile (undefined: apperrors.ErrSidecarProtocolViolation) |
| T33 | R09, E27 | TestHelloAndShutdownCanBeCalledWithoutCapability | `internal/sidecar/client_test.go` | red: compile (undefined: HelloResult, HelloParams) |
| T34 | R16, E34 | TestCloseDuringInFlightCallsFailsThemWithClosed | `internal/sidecar/client_test.go` | red: compile (undefined: apperrors.ErrSidecarClosed). Run with `-race` |
| T35 | R16, D06, E42 | TestCloseKillsChildProcessesThatHoldTheOutput | `internal/sidecar/client_test.go` | red: compile (undefined: Start) |
| T36 | R16, E44, E45 | TestCloseAfterCrashOrFailedShutdownOrCancelledContextReturnsNil | `internal/sidecar/client_test.go` | red: compile (undefined: Client) |
| T37 | R14, D12, E49 | TestClientNeverLogsParamsOrResultsAndAcceptsNilLogger | `internal/sidecar/stderr_writer_test.go` | red: compile (undefined: Client, Start) |
| T38 | D13, E50 | TestSpecEnvironmentWinsOverInheritedEnvironment | `internal/sidecar/client_test.go` | red: compile (undefined: Client) |
| T39 | R02, E51 | TestWorkingDirectoryWithSpacesAndRelativePath | `internal/sidecar/client_test.go` | red: compile (undefined: Client) |
| T40 | R18, E54 | TestLoadSidecarConfigFollowsSymlinksAndSurvivesExecutableError | `internal/config/sidecar_config_test.go` | red: compile (undefined: loadSidecarConfigWith …) |
| T41 | §4.8, E31, E63 | TestSidecarErrorsHaveTheirExitAndErrorCodes | `internal/apperrors/sidecar_errors_test.go` | red: compile (undefined: ErrSidecarUnavailable … ErrSidecarCallFailed) |
| T42 | R02, R08, E64 | TestTwoStartsAreIndependentProcesses | `internal/sidecar/client_test.go` | red: compile (undefined: Start) |
| T43 | Q06, E66 | `GOOS=windows go vet ./internal/sidecar/` (command, no Go test) | `internal/sidecar/process_other.go` | red: vet fails (undefined: ProcessSpec; no `process_other.go`) |

Not rows (support code, no assertion of their own):
- `TestHelperProcess` in `internal/sidecar/fake_sidecar_test.go` is the body of the fake sidecar (D14). It returns at once in a normal run, so it reports "ok".
- `internal/sidecar/process_check_unix_test.go` and `process_check_other_test.go` hold `processIsRunning`. The Unix version uses `kill(pid, 0)`, so it also catches a zombie (an exit that nobody waited for).

Side effect: `internal/config` and `internal/apperrors` do not build until S09's production files exist, so their existing tests also show "build failed". Every other package is green (`go test ./...`, 2026-12-09).

## Step 2: edge cases checked against the plan

| edge case | decision |
|---|---|
| E01 | Covered by T06 (adds the `[" ", "main.ts"]` and nil-command cases). |
| E02 | Covered by T06 (adds `TypeScript` and empty). |
| E03 | Covered by T06 (missing folder, and a file). |
| E04 | Covered by T06 (negative handshake timeout, shutdown grace, max line bytes). |
| E05 | New row T25. |
| E06 | Covered by T08 (adds "not executable": the cause `fs.ErrPermission` is kept). |
| E07 | Covered by T08 (adds "exits 0 before hello"). |
| E08 | Covered by T08. Every case also checks that the process is gone, so no zombie is left. |
| E09 | Covered by T08 ("answers hello with an error"). |
| E10 | Covered by T08 (string `protocol_version`, `null`, array) and T09 (missing `language` is a mismatch). |
| E11 | New row T26. |
| E12 | Covered by T09 (adds 0 and missing). |
| E13 | Covered by T09 (when both fields are wrong, the version is reported). |
| E14 | Covered by T26 (an empty or missing `sdk_version` is accepted). |
| E15 | New row T27. |
| E16 | New row T28. |
| E17 | Covered by T12. |
| E18 | Covered by T12 (string, number and `null` lines each give one warning). |
| E19 | Covered by T12 (ids `"abc"`, `1.5`, `null`, and 99). |
| E20 | The "neither" case is covered by T16. An id plus `method` plus `result` is out of scope: the classification rule is "a message with `method` is a request (with an id) or a notification", and no host sends that shape. |
| E21 | New row T29. |
| E22 | Covered by T13. |
| E23 | New row T30 (channel and function params). |
| E24 | New row T32. |
| E25 | Nil params: new row T31. Params that are not an object (a string or a slice): out of scope. That breaks the caller's contract, the client has no domain knowledge, and the host answers -32602, which becomes `ErrSidecarCallFailed`. |
| E26 | New row T30 (empty and blank method). |
| E27 | New row T33. |
| E28 | Covered by T15. |
| E29 | Covered by T16 (adds missing `message`, `data: null` → nil, string `data` kept exactly). |
| E30 | Covered by T16. |
| E31 | Covered by T17. |
| E32 | Covered by T17 ("context already done sends nothing"). |
| E33 | Covered by T17. If the late response blocked the reader, the next call would hang, and the test would fail. |
| E34 | New row T34. |
| E35 | Out of scope. D08 states the handler contract: be quick and do not call the Client. Enforcing it needs extra goroutines, which ADR 0005 does not allow. A panicking handler is a bug in Forge. |
| E36 | Covered by T19 (a nil result is sent as `{}`). |
| E37 | Covered by T19 (a string id, the integer 7, and 9007199254740993 are echoed byte for byte). |
| E38 | New row T28. |
| E39 | The broken pipe is covered by T21: a call after the crash gets `ErrSidecarCrashed`. A write that blocks is out of scope: the §9 Q03 default applies (Call blocks until its context ends or Close kills the process). |
| E40 | Covered by T21 ("partial last line then exit 4"). |
| E41 | Covered by T21 ("killed by a signal": ExitStatus −1, and the message says "signal"). |
| E42 | Close with a child that keeps stdout open: new row T35. A crash with such a child is out of scope: under D05 the end of stdout comes only when the last process holding it exits, and the per-call deadline (T17) still bounds the wait. |
| E43 | Covered by T22. |
| E44 | New row T36. |
| E45 | New row T36. |
| E46 | Covered by T22. |
| E47 | Covered by T23. |
| E48 | Covered by T20 (bad UTF-8, about 200 KB of lines, the partial last line). |
| E49 | New row T37 (with D12: params and results are never logged). |
| E50 | Duplicate key: new row T38. Malformed entries (no `=`) are out of scope: they are passed to os/exec unchanged. |
| E51 | New row T39. |
| E52 | Covered by T02 (adds `30`, `"30s "` and `" 30s"`). |
| E53 | A relative path, or a path with spaces, is covered by T01. A value of only spaces, or a folder that does not exist, is out of scope. S02's readers treat only `""` as unset. A missing folder shows up when S17 starts the sidecar (`ErrSidecarUnavailable`, "could not start"). |
| E54 | New row T40. |
| E55 | A `sidecars` entry beside the binary that is a file: covered by T01 ("no sidecars beside the binary" is the same `isDirectory` = false branch). A failing `os.Getwd` is out of scope: there is no portable way to test it, and `workingDirectory` is a parameter of the seam. |
| E56 | Covered by T10 (U+2028, `\r`, tab, quotes, and an invalid UTF-8 byte; the line must be valid UTF-8). |
| E57 | Covered by T04. |
| E58 | Covered by T05 (unknown placeholder, a raw step from the sidecar, `schema_version` ≠ 1, a response with both or neither of result and error). |
| E59 | Covered by T24: the Go replay skips `raw` Forge steps. T05 checks that transcript 07 has a raw line and a −32700 with id null. |
| E60 | Covered by T24 (calls go out one at a time, each in its own goroutine, so transcript 05 can answer out of order) and by T14. |
| E61 | Covered by T24: the hello Forge step is compared exactly, and `version.Version` is `dev` under `go test`. |
| E62 | Covered by T24 (`$any_timestamp` matches only RFC 3339) and by the real timers in T08, T17 and T27. |
| E63 | New row T41. |
| E64 | New row T42 (T26 covers calling Capabilities and Hello again). |
| E65 | Covered by the design of the tests: every client is closed through `t.Cleanup`, and T06, T08, T09, T13, T21–T23, T25, T27 and T34–T36 check that the process is gone. |
| E66 | New row T43 (a command row). |

## Decisions this test plan fixes (for feature-execute)
- D?? · 2026-12-09 · The Go names of the §4.3 codes in `messages.go` are `errorCodeParseError`, `errorCodeInvalidRequest`, `errorCodeMethodNotFound`, `errorCodeInvalidParams`, `errorCodeInternalError`, `errorCodeCapabilityNotSupported`, `errorCodeRunAborted`, `errorCodeUpstreamSDKError`, `errorCodeBudgetExceeded` · source: default (spec §4.4 names no constants) · by: feature-tdd
- D?? · 2026-12-09 · ProcessSpec errors are `ErrInvalidInput` with the snake_case field names `command`, `language`, `working_directory`, `handshake_timeout`, `shutdown_grace`, `max_line_bytes`. The language must match exactly (`TypeScript` and `""` are rejected) · source: default (spec R03 names only `command` and `language`) · by: feature-tdd
- D?? · 2026-12-09 · A hello result is "invalid" (`ErrSidecarUnavailable`) only when it is not a JSON object or a field has the wrong JSON type. Missing fields decode to their zero values and then fail the checks, version first (`ErrSidecarProtocolMismatch`). Null or missing `capabilities` means none. An empty or missing `sdk_version` is accepted. `Capabilities()` and `Hello()` return copies · source: default (E10, E11, E13, E14) · by: feature-tdd
- D?? · 2026-12-09 · The reasons in `ErrSidecarUnavailable` contain `could not start` (with the os/exec error kept as the cause), `exit status N` when the process exits before hello, and `sidecar.hello` when hello times out or answers with an error · source: spec §4.8 example, E03, E04 · by: feature-tdd
- D?? · 2026-12-09 · If the Start context is done before or during the handshake, Start gives the same errors as Call for method `sidecar.hello`: `ErrSidecarCallCancelled` (exit 10) or `ErrSidecarCallTimedOut` (exit 9). The process is stopped and waited for. Only the HandshakeTimeout timer gives `ErrSidecarUnavailable` · source: default (E15; R11 by analogy) · by: feature-tdd
- D?? · 2026-12-09 · Line limits count the JSON text without its line ending, and they include the limit: `len ≤ MaxLineBytes` is accepted, in both directions. `ErrSidecarMessageTooLarge.Size` is that length. A hello request over the limit makes Start return `ErrSidecarUnavailable` with the cause `ErrSidecarMessageTooLarge`, and leaves no process · source: default (E05, E21) · by: feature-tdd
- D?? · 2026-12-09 · Call checks its arguments before sending anything: a blank method gives `ErrInvalidInput` with field `method`, and params that cannot be encoded give `ErrInvalidInput` with field `params`. A context that is already done gives the cancelled or timed-out error, chosen by `ctx.Err()`, and sends nothing. A result that does not decode into the caller's value gives `ErrSidecarProtocolViolation` for that call only, and the client stays usable · source: default (E23, E24, E26, E32) · by: feature-tdd
- D?? · 2026-12-09 · `error.data: null` is treated as absent: `ErrorData()` returns nil. A nil result from OnRequest is sent as `"result":{}`. Ids of sidecar requests are echoed as raw bytes. The handlers already run during the handshake · source: default (E29, E36, E37, E38) · by: feature-tdd
- D?? · 2026-12-09 · Calls that are pending when Close starts, and every later call, get `ErrSidecarClosed`. Close returns nil after a crash, and after `sidecar.shutdown` answers with an error. A Close context that is already done skips the grace and kills the group at once. `ErrSidecarCrashed.ExitStatus` is an int, −1 when the process was killed by a signal, and then the message says "signal" · source: default (E34, E44, E45, E41) + `.work/S09/review.md` F06 · by: feature-tdd
- D?? · 2026-12-09 · LoadSidecarConfig takes `FORGE_SIDECAR_HOME` as given (only `""` means unset, as in S02) and does not check that it exists. It follows symlinks in the binary path (`filepath.EvalSymlinks`, and keeps the path unchanged when that fails). If `os.Executable` fails, it falls back to `./sidecars` · source: default (E53, E54; a Homebrew-style symlinked install) · by: feature-tdd
- D?? · 2026-12-09 · Go replay of the transcripts (T24): the fake's hello announces the methods that the transcript's Forge steps call (including `test.not_a_capability`, so the Go client sends it and maps −32001). `raw` Forge steps are skipped. Recorded Forge objects may have extra keys. Close produces the `sidecar.shutdown` step. OnRequest answers with the Forge response the transcript records · source: spec §4.5, D15, E59 · by: feature-tdd
- D?? · 2026-12-09 · S09 also writes `internal/apperrors/sidecar_errors_test.go`, the test file of its owned `sidecar_errors.go` (D16 implicit ownership) · source: D16 · by: feature-tdd
