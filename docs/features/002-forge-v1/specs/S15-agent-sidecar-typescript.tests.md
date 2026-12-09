# S15 · Agent sidecar (TypeScript): test manifest

Written by `feature-tdd` on 2026-12-09, on branch `feature/002-S15-agent-sidecar-typescript` (base `feature/002-forge-v1`).
Rows T01–T28 come from spec §7. Rows T29–T51 are new and come from the edge-case-finder list (step 2, below).
Edge-case-finder ids are written `ECnn` here, so they do not clash with the spec's own `Enn` rows.

All suites are `node:test` + `node:assert/strict` files under `sidecars/typescript/test/`. They run with
`cd sidecars/typescript && node --test "test/**/*.test.ts"` (Node v24.22.0 here) and use no npm package.
"red: module not found (X)" is the TypeScript equivalent of a Go compile failure: the file imports a production module
that does not exist yet, so every test in that file fails before it runs.

How the tests were checked: every file parses under type stripping (the failures above are resolution errors, not syntax
errors). The fakes were run on their own against all eight transcripts. The whole suite was also run against a throwaway
implementation in a scratch folder outside the worktree: 277 subtests ran, 273 passed, 4 were skipped (the expected
"no SDK" conformance skips) and 0 failed. A mutation in that scratch copy (adding `num_turns` to the result) made T24 fail
as intended. No stub or production file is in this branch.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R05 | parseFrame classifies requests, notifications, responses and invalid frames | `sidecars/typescript/test/json_rpc.test.ts` | red: module not found (`src/json_rpc.ts`) |
| T02 | R01, R04 | LineReader splits chunks, strips CR, skips blank lines and caps long lines | `sidecars/typescript/test/line_transport.test.ts` | red: module not found (`src/line_transport.ts`) |
| T03 | R03 | FrameWriter waits for drain and keeps order | `sidecars/typescript/test/line_transport.test.ts` | red: module not found (`src/line_transport.ts`) |
| T04 | R02 | installStdioGuard sends console output and stray stdout writes to stderr | `sidecars/typescript/test/stdio_guard.test.ts` | red: assertion (the child `node` exits 1: Cannot find module `src/stdio_guard.ts`) |
| T05 | R26 | createLogger honours the level and never prints fields it was not given | `sidecars/typescript/test/logger.test.ts` | red: module not found (`src/logger.ts`) |
| T06 | R06, R07 | host answers hello first and refuses other methods before it | `sidecars/typescript/test/sidecar_host_dispatch.test.ts` | red: module not found (`src/sdk_loader.ts`, then `src/sidecar_host.ts` via `test/fakes/host_harness.ts`) |
| T07 | R07, R08, R25 | host without an SDK announces no agent capabilities and refuses agent methods | `sidecars/typescript/test/sidecar_host_dispatch.test.ts` | red: module not found (`src/sdk_loader.ts`) |
| T08 | R08, R09 | host answers unknown methods, ignores notifications and reports handler crashes | `sidecars/typescript/test/sidecar_host_dispatch.test.ts` | red: module not found (`src/sdk_loader.ts`) |
| T09 | R10 | validateAgentRunParams rejects each bad field with its message | `sidecars/typescript/test/request_validation.test.ts` | red: module not found (`src/request_validation.ts`) |
| T10 | R12 | toQueryOptions maps a request to SDK options and never pre-approves tools | `sidecars/typescript/test/options_mapper.test.ts` | red: module not found (`src/options_mapper.ts`) |
| T11 | R13 | toForgeEvents maps assistant, user and other messages | `sidecars/typescript/test/event_mapper.test.ts` | red: module not found (`src/event_mapper.ts`) |
| T12 | R14 | toAgentRunResult maps every result subtype | `sidecars/typescript/test/result_mapper.test.ts` | red: module not found (`src/result_mapper.ts`) |
| T13 | R19 | UsageTracker counts each message id once and reports over budget | `sidecars/typescript/test/usage_tracker.test.ts` | red: module not found (`src/usage_tracker.ts`) |
| T14 | R17 | ToolGate allows only on a valid allow decision and asks Forge once per tool use | `sidecars/typescript/test/tool_gate.test.ts` | red: module not found (`src/tool_gate.ts`) |
| T15 | R18 | ToolGate denies on timeout, error, malformed answer, abort and capture | `sidecars/typescript/test/tool_gate.test.ts` | red: module not found (`src/tool_gate.ts`) |
| T16 | R13, R14 | runAgent streams events then returns the completed result | `sidecars/typescript/test/agent_runner.test.ts` | red: module not found (`src/agent_runner.ts`) |
| T17 | R14, R15, R16 | runAgent maps SDK failures to upstream errors and keeps a result before a trailing throw | `sidecars/typescript/test/agent_runner.test.ts` | red: module not found (`src/agent_runner.ts`) |
| T18 | R19 | runAgent aborts a run that goes over its token budget | `sidecars/typescript/test/agent_runner.test.ts` | red: module not found (`src/agent_runner.ts`) |
| T19 | R11, R20 | host aborts a running run and refuses a duplicate run id | `sidecars/typescript/test/sidecar_host_runs.test.ts` | red: module not found (`src/sidecar_host.ts` via `test/fakes/host_harness.ts`) |
| T20 | R21 | host forks a session through the SDK | `sidecars/typescript/test/sidecar_host_runs.test.ts` | red: module not found (`src/sidecar_host.ts`) |
| T21 | R22 | host shuts down after aborting runs | `sidecars/typescript/test/sidecar_host_lifecycle.test.ts` | red: module not found (`src/sidecar_host.ts`) |
| T22 | R23 | host aborts runs and exits cleanly on stdin end | `sidecars/typescript/test/sidecar_host_lifecycle.test.ts` | red: module not found (`src/sidecar_host.ts`) |
| T23 | R28 | host drops answers to requests it never sent | `sidecars/typescript/test/sidecar_host_runs.test.ts` | red: module not found (`src/sidecar_host.ts`) |
| T24 | R27 | every S09 transcript the host supports replays exactly | `sidecars/typescript/test/conformance_replay.test.ts` | red: module not found (`src/sidecar_host.ts` via `test/fakes/host_harness.ts`) |
| T25 | R24 | isSupportedNodeVersion accepts 22.18.0 and later | `sidecars/typescript/test/process.test.ts` | red: module not found (`bin/node_version_check.mjs`) |
| T26 | R02, R07, R22, R25 | real launcher answers hello and shutdown with only frames on stdout | `sidecars/typescript/test/process.test.ts` | red: module not found (`bin/node_version_check.mjs`); then: assertion (no `bin/forge-sidecar.mjs`) |
| T27 | R23 | real launcher exits 0 when stdin closes | `sidecars/typescript/test/process.test.ts` | red: module not found (`bin/node_version_check.mjs`); then: assertion |
| T28 | R27, R17 | e2e (handed to wire-wave-2, S20) | `tests/e2e/wave_02_e2e_test.go` | not written here: feature specs do not write e2e tests (`.claude/rules/testing.md`); S20 adds it |
| T29 | R05 (EC03, EC04, EC05) | parseFrame answers bad ids, bad methods and malformed responses as invalid requests | `sidecars/typescript/test/json_rpc.test.ts` | red: module not found (`src/json_rpc.ts`) |
| T30 | R01, R04 (EC06, EC07, EC09, EC10) | LineReader handles the 8 MiB boundary, resync, EOF without newline, BOM, bad UTF-8 and whitespace lines | `sidecars/typescript/test/line_transport.test.ts` | red: module not found (`src/line_transport.ts`) |
| T31 | R03, R09 (EC19, EC20) | FrameWriter refuses unencodable frames and survives a broken stdout | `sidecars/typescript/test/line_transport.test.ts` | red: module not found (`src/line_transport.ts`) |
| T32 | R06, R07 (EC11, EC12, EC13, EC15) | host answers hello variants and refuses shutdown before hello | `sidecars/typescript/test/sidecar_host_dispatch.test.ts` | red: module not found (`src/sdk_loader.ts`) |
| T33 | R10 (EC22–EC29, EC75) | validateAgentRunParams checks number limits, array items, schema shape, session ids and paths | `sidecars/typescript/test/request_validation.test.ts` | red: module not found (`src/request_validation.ts`) |
| T34 | R09 (EC19) | host answers internal error when a run result cannot be encoded | `sidecars/typescript/test/sidecar_host_dispatch.test.ts` | red: module not found (`src/sdk_loader.ts`) |
| T35 | R10, R11 (EC31, EC73) | host registers only valid runs and keeps an aborting run until it is answered | `sidecars/typescript/test/sidecar_host_runs.test.ts` | red: module not found (`src/sidecar_host.ts`) |
| T36 | R16 (EC32) | runAgent treats a synchronous query throw or a non-iterable answer as an upstream error | `sidecars/typescript/test/agent_runner.test.ts` | red: module not found (`src/agent_runner.ts`) |
| T37 | R14 (EC34, EC35) | toAgentRunResult fails closed on unknown subtypes and odd usage and keeps falsy structured output | `sidecars/typescript/test/result_mapper.test.ts` | red: module not found (`src/result_mapper.ts`) |
| T38 | R14, R15 (EC36) | runAgent keeps the first result message when the SDK yields two | `sidecars/typescript/test/agent_runner.test.ts` | red: module not found (`src/agent_runner.ts`) |
| T39 | R19 (EC37) | UsageTracker treats the budget as a strict limit and counts messages without an id each time | `sidecars/typescript/test/usage_tracker.test.ts` | red: module not found (`src/usage_tracker.ts`) |
| T40 | R17, R18, D19 (EC40, EC41, EC42, EC59) | ToolGate reads answers strictly, never caches calls without an id and leaves no timer behind | `sidecars/typescript/test/tool_gate.test.ts` | red: module not found (`src/tool_gate.ts`) |
| T41 | R14, R20 (EC46) | host answers an aborted run with -32002 even when its result was already built | `sidecars/typescript/test/sidecar_host_runs.test.ts` | red: module not found (`src/sidecar_host.ts`) |
| T42 | R21 (EC47) | host refuses fork params that look like paths | `sidecars/typescript/test/sidecar_host_runs.test.ts` | red: module not found (`src/sidecar_host.ts`) |
| T43 | R22, R23 (EC48, EC50) | host shutdown and end are safe to repeat | `sidecars/typescript/test/sidecar_host_lifecycle.test.ts` | red: module not found (`src/sidecar_host.ts`) |
| T44 | R26 (EC55) | host logs never contain prompts, tool data or SDK error text | `sidecars/typescript/test/sidecar_host_runs.test.ts` | red: module not found (`src/sidecar_host.ts`) |
| T45 | R13 (EC56, EC57) | toForgeEvents keeps truncated text well-formed and tolerates odd tool_result content | `sidecars/typescript/test/event_mapper.test.ts` | red: module not found (`src/event_mapper.ts`) |
| T46 | R25 (EC62, EC63, EC66) | loadAgentSdk resolves the SDK from the package root and checks what it exports | `sidecars/typescript/test/sdk_loader.test.ts` | red: module not found (`src/sdk_loader.ts`) |
| T47 | §4.2 (EC66) | real launcher works from another working directory with spaces in its path | `sidecars/typescript/test/process.test.ts` | red: module not found (`bin/node_version_check.mjs`); then: assertion |
| T48 | §4.2 (EC65) | real launcher exits 1 with a clear message when type stripping is off | `sidecars/typescript/test/process.test.ts` | red: module not found (`bin/node_version_check.mjs`); then: assertion (stderr has no `forge-sidecar: ` line) |
| T49 | R03, R13 (EC72) | host runs two runs at once without mixing their frames | `sidecars/typescript/test/sidecar_host_runs.test.ts` | red: module not found (`src/sidecar_host.ts`) |
| T50 | R01, R02, R13 (spec E13, EC08, EC75) | host passes an emoji and U+2028 prompt unchanged and keeps every frame on one line | `sidecars/typescript/test/sidecar_host_runs.test.ts` | red: module not found (`src/sidecar_host.ts`) |
| T51 | R26 (EC54) | createLogger treats level names with other case or spaces as unknown | `sidecars/typescript/test/logger.test.ts` | red: module not found (`src/logger.ts`) |

Test support files (no row of their own): `test/fakes/fake_clock.ts` (`fixedClock()` returns a clock function, like
`testutil.FixedClock()` in Go), `test/fakes/memory_streams.ts` (in-memory stdout; stdin is fed through
`host.handleLine`), `test/fakes/fake_sdk.ts` (`FakeAgentSdk`), `test/fakes/fake_core_sdk.ts` (transcript `fake_core` →
fake script), and `test/fakes/host_harness.ts` (new: builds a real `SidecarHost` for the four host test files).

Spec edge case E13 had no §7 row; it is covered by T50.

## Step 2: edge-case-finder list → plan

| edge case | decision |
|---|---|
| EC01, EC02 | covered by T01 (E01–E04) |
| EC03, EC04, EC05 | new row T29 |
| EC06, EC07, EC09, EC10 | new row T30 (T02 keeps the 9 MiB and split UTF-8 cases) |
| EC08 | new row T50, with spec E13 |
| EC11, EC12, EC13, EC15 | new row T32 |
| EC14 | out of scope: hello is answered synchronously inside `handleLine` (the SDK is loaded before the host is built), so no request can arrive while a hello answer is "in flight". T06 covers the order |
| EC16 | covered by T07 |
| EC17 | covered by T06 (agent.fork and agent.abort before hello → -32600) and T07 (agent.fork and agent.abort without SDK → -32001) |
| EC18 | covered by T08 |
| EC19 | new rows T31 (FrameWriter) and T34 (host answers -32603) |
| EC20 | new row T31 |
| EC21 | out of scope: a stdout that never drains cannot be fixed by the host without dropping frames (R03 forbids that). Forge kills the process group after its 2 s grace (`sidecars/protocol/README.md` §1 Shutdown) |
| EC22, EC30 | covered by T09 |
| EC23–EC29, EC75 | new row T33 (EC27 path traversal stays in T09) |
| EC31, EC73 | new row T35 |
| EC32 | new row T36 |
| EC33 | covered by T17 |
| EC34, EC35 | new row T37 |
| EC36 | new row T38 |
| EC37 | new row T39 (T13 keeps dedupe and 60 + 60) |
| EC38 | covered by T18: the fake SDK throws an AbortError after the budget abort, and T18 asserts no `error` event |
| EC39, EC44 | covered by T15 and T19 |
| EC40, EC41, EC42, EC59 | new row T40 |
| EC43 | covered by T14: the hook and `canUseTool` fire at the same time (`Promise.all`) and Forge is asked once |
| EC45 | covered by T19 |
| EC46 | new row T41 |
| EC47 | new row T42 |
| EC48, EC50 | new row T43 (T21 keeps the never-settling run) |
| EC49 | covered by T22 |
| EC51 | covered by T26/T27 (exit within 2 s) and T40 (gate timer cleared) |
| EC52 | covered by T04 |
| EC53 | out of scope: the guard is installed once at start-up (D16); code that replaces `console` later is not something the host can police, and the SDK does not do it |
| EC54 | new row T51 |
| EC55 | new row T44 |
| EC56, EC57 | new row T45 |
| EC58 | covered by T11 and T16 (`at` from the fixed clock) |
| EC60 | covered by T23 |
| EC61 | out of scope: not realistic; D22 separates ids by direction |
| EC62, EC63 | new row T46 |
| EC64 | covered by T25 |
| EC65 | new row T48 |
| EC66 | new rows T46 (SDK resolved from the package root) and T47 (launcher from another working directory) |
| EC67 | covered by design: every test finds files with `import.meta.url` (T04, T24, T26, T01's error-code check) |
| EC68 | finding outside the Owns cell, not a test: see "Findings for feature-execute" |
| EC69, EC70, EC71 | covered by T24 (and T19 for the abort-before-run order) |
| EC72 | new row T49 |
| EC74 | out of scope: the host writes no files; sessions are persisted by the SDK under the user's `~/.claude` (D07) |
| EC76 | not a test: the built note records a missing lockfile (spec §5 step 12) |
| EC77 | finding: see below |

## Decisions taken in this stage (safe defaults; no human available)

- D?? · 2026-12-09 · `parseFrame`: an `id` that is not a string or an integer (float, boolean, object, `null`) is answered -32600 with `id: null`. A frame without `method` and with both `result` and `error` is -32600 with `id: null`, so the host never echoes the id of a response. A frame without `method` and without `result`/`error` echoes its id (R05 "non-string method") · source: R05, EC03, EC05, default · by: feature-tdd
- D?? · 2026-12-09 · `LineReader`: a whitespace-only line counts as blank and is skipped. A BOM at the start of the stream is dropped. Invalid UTF-8 becomes U+FFFD. A last line without `\n` is delivered before `onEnd`. An over-long line cut off by EOF reports `onLineTooLong` once, then `onEnd` · source: R01, E12, EC06–EC10, default · by: feature-tdd
- D?? · 2026-12-09 · `FrameWriter.send` throws a `TypeError` for a frame JSON cannot encode and writes nothing; the host then answers that id with -32603 `internal error`. After a write error, the writer drops later frames and `flush()` resolves (it never rejects or hangs) · source: R03, R09, EC19, EC20, default · by: feature-tdd
- D?? · 2026-12-09 · `sidecar.hello`: a second hello is answered again with the same result. A `protocol_version` other than 1 is still answered with `protocol_version: 1`, and the Go client reports the mismatch (S09 R05). A blank `forge_version` is accepted. Only a successful hello opens the session. `sidecar.shutdown` before hello is refused with -32600, as R06 says · source: R06, R07, EC11–EC15, default · by: feature-tdd
- D?? · 2026-12-09 · `validateAgentRunParams(params)` returns `{ params: AgentRunParams, error: null }` or `{ params: null, error: RpcError }`. The valid params are a new object without unknown fields, with the defaults `system_prompt ""`, `allowed_tools []` and `write_allowlist []` · source: spec §4.3 (signature not given), R10, default · by: feature-tdd
- D?? · 2026-12-09 · `agent.run` validation: `max_turns` and `token_budget` must be safe integers (`Number.isSafeInteger`). Tool names match exactly, so `read` is refused. `output_schema_json: null` means no schema. `working_directory` must be absolute for the host's own OS (`path.isAbsolute`), and its existence is not checked: the SDK reports a missing directory. A whitespace-only prompt is blank. Any non-blank Unicode `run_id` of at most 128 characters is allowed · source: §4.4, EC23–EC29, EC75, default · by: feature-tdd
- D?? · 2026-12-09 · `toAgentRunResult(resultMessage, runState)` reads `runState = { initSessionId, initModel, requestModel, resumeSessionId, abortReason }`, where `abortReason` is `""`, `"aborted"`, `"shutdown"` or `"budget"`. An unknown subtype maps to `error` (fail closed). Missing or non-numeric usage fields are 0. `structured_output: null` is omitted, while `0`, `""` and `false` are kept · source: §4.7, D11, EC34, EC35, default · by: feature-tdd
- D?? · 2026-12-09 · When the SDK yields two result messages, the first one wins and later ones are logged at debug · source: R15 spirit, EC36, default · by: feature-tdd
- D?? · 2026-12-09 · `UsageTracker`: tokens equal to the budget are not over (`>`). An assistant message without `message.id` is counted every time it arrives (fail closed). Missing or non-numeric usage adds 0 · source: D13, §4.3, EC37, default · by: feature-tdd
- D?? · 2026-12-09 · `ToolGate`: a missing or non-string `rule` or `reason` makes the answer malformed (the result schema requires all four keys). Extra keys are ignored, and an absent `capture` is false. A tool input that is not an object is denied without asking Forge. A synchronous throw from `askForge` denies the tool. A call without `tool_use_id` is never cached. The decision for one id is shared while it is in flight, so concurrent hook and `canUseTool` calls ask Forge once. The timeout timer is cleared when a decision is made. `askForge` rejects with an `Error` that carries a numeric `code`. The timeout reason starts with `gate timeout after` (`5s` at the default) · source: R17, R18, `sidecars/protocol/schemas/gate.decide_tool_call.result.schema.json`, EC40–EC43, EC59, default · by: feature-tdd
- D?? · 2026-12-09 · Runs: a run whose params fail validation is never registered. A run stays registered until its answer is written, so a re-run with the same id in the same tick is refused. Once abort answered `{aborted: true}`, the run answers -32002 even when its SDK result was already built (abort reason overrides, §4.7). The duplicate-run error carries `data: {field: "run_id"}` · source: R10, R11, R20, EC31, EC46, EC73, default · by: feature-tdd
- D?? · 2026-12-09 · `agent.fork`: `session_id` must match the `resume_session_id` pattern of §4.4, and `working_directory` follows the `agent.run` path rule. Each failure is -32602 with `data: {field}` · source: R21, E17, EC47, default · by: feature-tdd
- D?? · 2026-12-09 · Shutdown and end are idempotent: a second `sidecar.shutdown` is answered `{}` again, overlapping `handleEnd()` calls answer each run once, and `handleEnd()` after shutdown writes nothing more. The exit code is always 0 · source: R22, R23, Q04, EC48, EC50, default · by: feature-tdd
- D?? · 2026-12-09 · The stderr log never carries the SDK's error text, nor prompts, tool inputs or tool outputs. The SDK error text goes only to Forge in the -32003 answer and the `error` event, where S13 redacts it · source: R26, §8, EC55, default · by: feature-tdd
- D?? · 2026-12-09 · Event text truncation never leaves half of a surrogate pair. A `tool_result` whose content is neither a string nor an array gives `text: ""` · source: D21, §4.6, EC56, EC57, default · by: feature-tdd
- D?? · 2026-12-09 · `loadAgentSdk(packageRoot)` resolves `@anthropic-ai/claude-agent-sdk` from `packageRoot`, not from the working directory or the loader file's own folder. Otherwise T07's empty-folder case would load the real SDK after `npm install`. A `package.json` without `version` gives `sdk_version ""`. A module without a `query` or `forkSession` function counts as not loaded · source: R25, §4.3, EC62, EC63, EC66, default · by: feature-tdd
- D?? · 2026-12-09 · The `SidecarHost` logs the SDK load-failure reason at warn when it is built, so E10's warn log is testable without `main.ts` · source: R25, E10, default · by: feature-tdd
- D?? · 2026-12-09 · The launcher reports any start-up failure (for example `.ts` loading disabled with `--no-experimental-strip-types`) as a stderr line starting `forge-sidecar: `, writes nothing to stdout and exits 1 · source: §4.2, D02, EC65, default · by: feature-tdd
- D?? · 2026-12-09 · `FORGE_LOG_LEVEL` names match exactly, as in `parseLogLevel` (`internal/logger/logger.go:26`). `DEBUG`, ` debug ` and `""` fall back to warn · source: R26, EC54, `internal/logger/logger.go:26` · by: feature-tdd
- D?? · 2026-12-09 · The reserved method `test.not_a_capability` (`sidecars/protocol/README.md` §1 Params) counts as a protocol method that is never announced, so it gets -32001, not -32601. Transcripts 06 and 07 in T24 cover it · source: `sidecars/protocol/README.md`, `conformance/06_capability_not_supported.json` · by: feature-tdd
- D?? · 2026-12-09 · Host tests share a new helper `sidecars/typescript/test/fakes/host_harness.ts`. It builds the real `SidecarHost` with `FrameWriter` over `MemoryStdout`, `createLogger("debug", …)` and `fixedClock()`. It passes `gateTimeoutMilliseconds` and `shutdownWaitMilliseconds` through `HostDependencies`, so the host must forward the gate timeout to the runs it starts · source: spec §4.3 `HostDependencies`, §7 · by: feature-tdd

## Findings for feature-execute (outside this stage)

- EC68 · `Makefile:35` runs bare `node --test` in `sidecars/typescript`. On Node 24 this also runs `test/fakes/*.ts` as test files (checked: a file in `test/fakes/` is reported as a passing test). Spec §8 asks for `node --test "test/**/*.test.ts"`. The Makefile belongs to S02 / the wire spec (S20) and is not a test path, so it is not changed here. Until it is fixed, the fakes import only `src` modules that exist after feature-execute, so they load and report as empty passing "tests".
- EC77 · `docs/features/002-forge-v1/built/S15-agent-sidecar-typescript.md` (spec §5 step 13) is written by feature-execute, not here.
- `make test-sidecars` now finds `sidecars/typescript/` on this branch and fails until the production code exists. That is the expected red state.
