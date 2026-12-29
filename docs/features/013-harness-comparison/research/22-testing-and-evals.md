# 22 - Testing and evaluation of the harness itself

## In short

Forge has more tests than most harnesses of its size, and its bench is well designed: paired runs, alternating order, missing
results never counted as zero. But the bench cannot yet give a number people can trust. A model that writes a bad design is
recorded as a broken machine, not as a failure, and one such task hides the whole score. Two compared builds also share one
research cache. The chat agent, which is the only thing a user can start, is not benched at all, and nine of its tool
functions are never run by the in-process tests. `make verify` is slow for three reasons that can be fixed without dropping a
test: real n8n containers run three times, end-to-end tests run one by one, and every simulation flushes the disk about 500
times. Skipped Go tests are printed as `ok`, which breaks the repo's own rule about honest reporting.

"Measured" below means measured for this report on 2026-12-22, on a 10-core Mac that was busy with other work (load 35 to
160). Use the ratios, not the exact seconds. No paid model was called. All probes used a temporary overlay; no repo file was
changed except this report.

## How Forge works today

**Fake models.** There are three levels:

- `FakeChatClient` plays a list of answers to the agent loop and records each request
  (`internal/testutil/agent_fakes.go:19-55`). When the list is empty it answers "done" (`:58-66`).
- A local HTTP server sends real server-sent events, for the chat client
  (`tests/internal/adapters/openrouteradapters/chat_client_test.go:18-51`) and for the real binary
  (`tests/e2e/agent_session_e2e_test.go:20-52`).
- `FORGE_CORE=scripted` and `FORGE_JUDGE=scripted` replace the helper agents of the phases
  (`internal/adapters/scriptedadapters/scripted_core_adapter.go`).

**End-to-end tests.** About 250 tests build the binary once and run it in temporary folders (`tests/e2e/forge_e2e_test.go:23-39`).
None of them calls `t.Parallel()`.

**Bench.** 24 tasks (`internal/assets/bench/tasks/`). Each task runs `forge exec --json --persona ... --stop-after simulate` in
its own folder (`internal/services/bench/bench_isolation.go:130-132`). The A/B service runs both builds on each task in
alternating order and withholds the headline when a pair is incomplete
(`internal/services/bench/bench_ab_service.go:73-140`). It needs a paid model, so `make verify` only checks the scoring.

**Conformance.** Both sidecars replay the same protocol transcripts (`sidecars/protocol/conformance/`), and the TypeScript and
Python runtimes run the same cases (`internal/assets/conformance/runtime_cases/`).

**`make verify`** runs the Go tests three times: plain, with the race detector, and with coverage (`Makefile:39-58`). The
three results are cached separately.

**Coverage of the agent code.** Measured with the five test packages that can reach it (`services/agent`, `cli/agentcommands`,
`cli`, `commands`, `app`). The loop, compaction and file tools are well covered. These are at 0%:

- `runInteractiveSession`, and `ReasoningDelta`, `ModelCallFinished`, `ToolStarted`, `ToolFinished` and `forwardEvent` of the
  screen bridge
- `showIntent`, `signIntentWithDifficulty`, `decideGaps`, `showSpec`, `lintSpec`, `showDiagram`, `checkSecrets`, `runVerify`,
  `collectAcceptance`

## How the others do it

| | Forge | Codex | OpenCode (Go) | Pi |
|---|---|---|---|---|
| Fake model | list of answers, plus a local SSE server | local HTTP and WebSocket servers with event builders | none | "faux" provider inside the product code |
| Checks every request sent | no | yes, on every faked model request | no | no |
| Script runs out | answers "done" | the mock is mounted for a fixed number of answers | - | returns an error |
| Snapshot of what the model sees | no (phrase checks) | yes | no | no |
| Whole session tests | one or two tools per test | over 300 files in the core suite | none | about 80 files use one session harness |
| Screen tests | the model's `Update` only | real terminal emulator and PTY tests | none | xterm-based virtual terminal |
| Slow tests | one by one, 90 minute limit | parallel, limits per test, small groups for heavy ones | - | parallel |
| Evaluation with a real model | bench of the pipeline, A/B | not in the repo | none | paired evals, code-only graders |

**Codex.** Each fake request is checked before it is answered: every tool result must have an earlier call, and every call must
have a result (`codex-rs/core/tests/common/responses.rs:1273`, rules at `:1811-1822`). Tests can hold back one piece of a
stream (`core/tests/common/streaming_sse.rs:13-60`). Snapshots show the full model input after compaction, a resume or a
setting change (`core/tests/common/context_snapshot.rs:1-30`, `core/tests/suite/snapshots/`). The test runner stops a slow test
after a limit and only limits the tests that are heavy (`codex-rs/.config/nextest.toml:1-60`). The screen is drawn into a
terminal emulator (`codex-rs/tui/src/test_backend.rs:15-30`).

**Pi.** The faux provider can also delay pieces and simulate a prompt cache (`packages/ai/src/providers/faux.ts:112-133`,
`:248-285`), and it reports "No more faux responses queued" as an error (`:539-541`). One helper builds a full session with
in-memory storage (`packages/coding-agent/test/suite/harness.ts:151`). Old bugs get their own numbered test files in
`test/suite/regressions/`. The evals compare two arms, alternate their order (`packages/evals/src/plan.ts:54`) and keep "the
eval broke" apart from "the model did badly" (`packages/evals/README.md`, last section). Model evals do not run in CI.

**OpenCode (Go).** Four small test files, none for the agent loop.

**Vault.** The ten failure notes for this topic are about Pi's evals (`Failures/10-platform/`):

| Vault failure | Forge |
|---|---|
| Broken eval mixed with a bad model answer | Has the opposite problem: TE-1 |
| Control arm can see the treatment | Yes, through the shared cache: TE-3 |
| Agent can read the expected answers | Handled: the persona is outside the workspace and path rules refuse it (S67 D02, D04) |
| Order bias between arms | Handled: `verify.PlanPairs` alternates |
| Diagnostics of a failed run lost | Handled: output and `task.json` are saved for every task |
| Eval tests a published copy, not this code | Does not apply: the bench runs the given binary |
| Treatment silently not applied | Handled: the ablation name is checked in the events |
| Portable cases without their own time limits | Partly: one 90 minute limit for the whole package |
| Rewrite deletes tests | Handled by the rule "never delete a test" |
| Checks a stored prompt, not the sent one | Handled: fakes record the real request |

## What Forge already does well

- Tests check behaviour and use real repositories on an in-memory store. Mocks are small and written by hand.
- The bench keeps cancelled, broken and not-run tasks apart from failed ones, and unknown cost is never counted as free.
- Golden files and shared runtime cases keep the generated TypeScript and Python products in step.
- The end-to-end tests set their own `FORGE_HOME`, so they do not read the developer's memory or cache
  (`tests/e2e/wave_01_e2e_test.go:42-49`).
- Real incidents become tests, for example the replay of the research loop of 2026-12-13
  (`tests/e2e/research_loop_e2e_test.go:102`).

## Findings

### TE-1 - The bench records bad model output as a broken machine

- **Problem.** Exit code 9 always means "infrastructure error" in the bench. But Forge also uses exit 9 when the model gave an
  unusable design, unusable step code, or an answer that never matched the schema. These are exactly the failures a bench
  should count. One such task also withholds the headline of the whole run.
- **Evidence.** `internal/services/bench/bench_isolation.go:206-207`; `ErrVariantProposalInvalid`
  (`internal/apperrors/designerrors/design_errors.go:151`), `ErrBuilderOutputInvalid`
  (`internal/apperrors/builderrors/build_errors.go:115`), `ErrCoreUpstream`
  (`internal/apperrors/sharederrors/core_errors.go:77`); headline rule at
  `internal/services/bench/bench_scorecard_service.go:280-292`. A probe passed these three errors to
  `ClassifyBenchTaskOutcome`; each gave `error_infra dependency_unavailable`. It already happened: the only live baseline run
  ended with "Failed to provide valid structured output after 5 attempts", was counted as `error_infra 1`, and the baseline is
  still BLOCKED (`docs/features/012-harness-quality/baseline.md`). Pi keeps the two apart (`packages/evals/README.md`).
- **Consequence.** A weak model or a worse prompt gives "no result" instead of a low score. An A/B run cannot say "must not
  ship" in the case where it matters most, and the money for the run is spent for nothing.
- **Fix.** The last line of `forge exec` already holds `error_code` (`internal/types/adapters_event_adapters.go:17`). For exit
  9, read it and compare it with a short named list, such as `variant_proposal_invalid` and `builder_output_invalid`. A listed
  code is `completed`, so the scorer counts a failed task. Give "the model never matched the schema" its own error code: the
  sidecar should answer the SDK subtype for it with a separate code instead of the general upstream error. Everything else
  stays infrastructure. This changes S67 decision D08 (exit 9 is always infrastructure), so record it.
- **Files.** `internal/services/bench/bench_isolation.go`, `sidecars/typescript/src/agent_runner.ts`,
  `internal/adapters/coreadapters/sidecar_core_adapter.go`, `internal/apperrors/sharederrors/core_errors.go`.
- **Test.** Table test: exit 9 with `variant_proposal_invalid` is `completed`; exit 9 with `sidecar_unavailable` stays
  `error_infra`. Scorecard test: one such task gives a published headline with one failed task.
- **Impact** high. **Effort** M. **Confidence** high.

### TE-2 - The chat agent is never tested or benched on a whole workflow

- **Problem.** Since D1697 a user can only start the chat agent. The bench runs `forge exec`, which calls the phases directly
  and never uses the agent, its system prompt or its tools. Offline, no test walks the agent through the pipeline.
- **Evidence.** `BuildBenchExecCommand` (`internal/services/bench/bench_isolation.go:130-132`); `RunTurn` is called only from
  `session_command.go:130` and `session_keys.go:195`. Nine tool functions have 0% coverage (measured, listed above), for example
  `runVerify` (`internal/services/agent/agent_tools.go:752`) and `collectAcceptance` (`:822`). In the end-to-end tests the fake
  model only ever calls `project_status` and `run_research`. The system prompt is 14,696 bytes, and its tests look for phrases
  (`tests/internal/services/agent/agent_service_test.go:285-338`).
- **Consequence.** A change to the prompt, a tool description or a tool result can make the agent skip a phase, loop or ask too
  much, and every check stays green. A wiring mistake in `run_verify` or `sign_intent` would reach the user first.
- **Fix, in two steps.** (1) Offline: one end-to-end test where the fake chat server plays the whole path (`start_project`,
  `sign_intent`, `run_research`, `decide_gaps`, `run_design`, `run_build`, `check_secrets`, `run_verify`, `run_simulation`,
  `collect_acceptance`, `render_report`) with the scripted core, and checks the saved phases. The scripts for all phases exist
  already in the wave 9 tests. (2) Live: an internal option on `forge exec` that sends the request through
  `AgentService.RunTurn` with the persona prompter, and a bench option that uses it. This extends the one existing bench, as
  S08 asks, and adds no user command, so D1697 stays true.
- **Files.** `tests/e2e/agent_session_e2e_test.go`; then `internal/services/bench/bench_isolation.go`,
  `internal/cli/executioncommands/exec_command.go`, `internal/app/app.go`. `execution` may not import `agent` (phase order), so
  the command must choose between the two services.
- **Test.** The new end-to-end test itself. It fails when any tool of the path is not wired.
- **Impact** high. **Effort** M for step 1, L for both. **Confidence** high.

### TE-3 - Two compared builds share one research cache

- **Problem.** Each bench task gets a fresh project folder but keeps the user's `HOME`, and no `FORGE_HOME` is set. So all tasks
  read and write the same `~/.forge/cache/research`, whose answers stay valid for 30 days. The price list there is shared too.
- **Evidence.** `internal/services/bench/bench_isolation.go:37-44` (allowlist) and `:87-91` (values set per task);
  `internal/config/memory_config.go:48-58`; `internal/app/app.go:1192-1195`; save at
  `internal/services/research/focused_researcher_service.go:861-880`; 30 days at
  `internal/services/research/shared_cache_service.go:20`. A probe printed the environment of two tasks: both had
  `HOME=/home/sam`, and a `FORGE_HOME` set by the caller was dropped. S67 D02 promised isolation, but it was written before the
  cache existed.
- **Consequence.** The build that runs second can get answers the first one paid for, so its cost, time and web calls look
  better. A build with worse research can pass on cached answers. A run repeated next week does not measure the same thing.
  Alternating the order spreads this effect but does not remove it.
- **Fix.** Set `FORGE_HOME` to a new folder inside the task folder, next to `TMPDIR`. Tasks then use the built-in price list or
  download it once each.
- **Files.** `internal/services/bench/bench_isolation.go`, `internal/types` (`BenchWorkspace`).
- **Test.** Extend `TestBuildBenchEnvironmentKeepsOnlyAllowlistedVariables`: two tasks get two different `FORGE_HOME` values
  inside their own folders, also when the parent sets one.
- **Impact** medium. **Effort** S. **Confidence** high.

### TE-4 - Real n8n containers run inside the unit tests, up to three times per verify

- **Problem.** The `simulate` test package starts real Docker containers whenever the pinned image is on the machine. `make test`,
  `make test-race` and `make cover` each run it. The race detector and coverage learn nothing from a container.
- **Evidence.** `tests/internal/services/simulate/n8n_proof_check_test.go:1139-1195`, `n8n_http_read_result_test.go:93`;
  `Makefile:39-58`. The verify run going on during this work took 946.6 s for this one package under the race detector, against
  186 s for the next slowest (`baseline-verify.log`, busy machine). D169 lists 387 s and 198 s for two of the tests alone. The
  repo's own rule says "Go tests never need Node, Python, codex or the network" (`.claude/rules/testing.md`). The pre-commit
  hook runs `make test` as a "fast check" (`.githooks/pre-commit`).
- **Consequence.** After a change to simulation code, a commit with the hook on can wait many minutes, and verify pays for the
  containers three times. People then stop using the hook.
- **Fix.** Run the container tests only when `FORGE_REAL_N8N=1` is set, the same pattern as `FORGE_REAL_AGENT_SDK_NODE_MODULES`.
  Add `make test-containers`, which sets it and runs just these tests, and call it once in `verify`. D169 refused to skip these
  tests because that would weaken them; here they still run in every verify, once.
- **Files.** The two test files, `Makefile`, `docs/testing/testing-strategy.md`.
- **Test.** Run `make test-containers` with the image (passes) and without Docker (prints NOT RUN with the reason). A Makefile
  test like `TestMakefileRunsEveryTypeScriptAssetTest` checks that `verify` includes the target.
- **Impact** medium. **Effort** S. **Confidence** high.

### TE-5 - End-to-end tests run one at a time while the machine waits

- **Problem.** No end-to-end test is parallel, although each has its own folder and environment. Most of the time is spent
  waiting for child processes.
- **Evidence.** 0 uses of `t.Parallel()` in `tests/e2e`. Measured: in four slow tests, `node` child processes took 76% to 90% of
  the test time (for example 64.8 s of 72.0 s in `TestUpdateFlowOnRealBinary`). Six tests run one by one took 95.0 s and 71.3 s;
  the same six with `t.Parallel()` took 40.1 s and 32.0 s, with the same processor time and all passing. Recorded suite times
  are 649 s to 2,698 s (`docs/features/012-harness-quality/progress.md`), and the limit was raised to 90 minutes (D141).
- **Consequence.** The slowest step of every verify is two or more times slower than needed. That makes people run it less, and
  a hung test is noticed only after 90 minutes.
- **Fix.** Add `t.Parallel()` to the tests that use only `t.TempDir()` and an explicit environment, starting with the slow
  ones (waves 5 to 8 and the framework checks). Leave out tests that call `t.Setenv` and the few that measure time, such as the
  heartbeat and interrupt tests. Pass `-parallel 4` in the Makefile. Also give each child process its own limit in the shared
  run helpers, so a hang names its test. No test is removed or shortened.
- **Files.** `tests/e2e/*_e2e_test.go`, `Makefile`, `docs/testing/testing-strategy.md`.
- **Test.** The suite passes three times in a row with `-parallel 4`, and once with `-race` on the test package.
- **Impact** medium. **Effort** M. **Confidence** high for the gain, medium for the exact factor on the full suite.

### TE-6 - Each simulation flushes the disk about 500 times

- **Problem.** The generated TypeScript runtime flushes every ledger, transcript and trace line to disk. A real run needs that.
  A simulation does not: it uses a virtual clock and is simply run again after a crash.
- **Evidence.** `internal/assets/typescript/runtime/ledger.ts:137-187`, used by `runtime/sim/transcript.ts:2-30` and
  `runtime/tracing.ts:275`. Measured on one 7-day simulation of 15 runs: 499 flushes and 546 file opens, 6.5 to 7.1 s in total,
  of which 2.4 to 2.6 s was flushing. With flushing turned off it took 2.3 s, 2.4 s and, once, 6.0 s. A processor profile showed almost
  no time in Forge's own code.
- **Consequence.** The user waits seconds longer at every `run_simulation`, and `run_verify` simulates as well. In
  `TestUpdateFlowOnRealBinary` the three longest calls were simulations of 5 to 9 s. It is also a large part of TE-5.
- **Fix.** Give `appendJsonLine` and `writeJsonFileAtomically` a clear `flushToDisk` option that is on by default, and turn it
  off when the simulation runtime builds its writers. Killing the process does not lose written lines; only a power cut can, so
  the kill tests stay valid. The result summary keeps its flush (D647).
- **Files.** `internal/assets/typescript/runtime/ledger.ts`, `tracing.ts`, `idempotency_store.ts`, `sim/transcript.ts`,
  `sim/run_simulation.ts`, and the golden files through their update command.
- **Test.** Count flushes with a stub: a simulation makes only the summary flushes, and a `--run-once` still flushes the effect
  record before the effect.
- **Impact** medium. **Effort** S. **Confidence** medium (busy machine, one outlier).

### TE-7 - Skipped Go tests are reported as `ok`

- **Problem.** The repo says a check that did not run is never reported as passed. The sidecar and runtime suites print a skip
  count. The Go suites do not: `go test` without `-v` prints `ok` and hides skips. There are 88 skip calls in the Go tests.
- **Evidence.** `docs/testing/testing-strategy.md` ("Honest reporting"); `scripts/run_or_not_run.sh:71-107` counts skips for the
  other suites; `Makefile:39-46` does not. Measured: a run of the framework tests in `simulate` skipped real CrewAI, real
  LangGraph, the real Agent SDK and the TypeScript type check on this machine, while the verify log shows only
  `ok harness_cli/tests/internal/services/simulate`. Go also caches such a result, and it does not look at Docker, Node or files
  outside the module when it decides whether the cache is still good. The deployed-run step of the user journey is skipped on every
  machine (`tests/e2e/journey_e2e_test.go:176-183`, `tests/e2e/wave_06_e2e_test.go:626-631`).
- **Consequence.** "verify passed" can mean that three of six frameworks were never run. CI has the same blind spot: it installs
  only Go, not CrewAI, LangGraph or the SDK (`.github/workflows/ci.yml`).
- **Fix.** Run the Go targets through a small script that uses `go test -json`, prints the normal package lines, and ends with
  `go-tests: passed (N skipped: NOT RUN)` followed by each skip and its reason.
- **Files.** `scripts/` (new script), `Makefile`, `docs/testing/testing-strategy.md`.
- **Test.** Like `tests/scripts/run_or_not_run_test.go`: a sample JSON stream with one skip prints the count and the reason; a
  failed test keeps the exit code.
- **Impact** medium. **Effort** S. **Confidence** high.

### TE-8 - No test starts the chat screen

- **Problem.** The screen tests call `Update` on the model directly. The code that starts the program, connects the agent's
  goroutine to it and shuts it down has no test.
- **Evidence.** `runInteractiveSession` (`internal/cli/agentcommands/session_command.go:69-101`) and most of
  `internal/cli/agentcommands/session_bridge.go:39-98` are at 0% (measured). No test calls `tea.NewProgram`. The other reports of
  this feature found real bugs in this part: a hang on SIGTERM (HE-4, TU-9) and a broken terminal after a panic (TU-8). Codex and
  Pi draw into a terminal emulator.
- **Consequence.** The screen most people use can hang or lose events while every check is green, and fixes for the bugs above
  would have no test to protect them.
- **Fix.** Bubble Tea accepts any reader and writer. Write one test that starts `runInteractiveSession` through a small exported
  seam with a pipe as input, a buffer as output and a fake agent: type a prompt, see a tool line and the answer, answer one
  question, quit, and check that it returns within two seconds. Add a second test that cancels the context in the middle of a turn.
  No new package is needed.
- **Files.** `internal/cli/agentcommands/session_command.go`,
  `tests/internal/cli/agentcommands/session_program_test.go` (new).
- **Test.** The two tests above, also under `make test-race`.
- **Impact** medium. **Effort** M. **Confidence** high.

### TE-9 - The fake chat model accepts requests a real one would refuse

- **Problem.** `FakeChatClient` never checks the conversation it gets, and says "done" when its script is used up. So a test
  passes when the agent sends a tool call without a result, or makes one model call too many.
- **Evidence.** `internal/testutil/agent_fakes.go:32-66`. A probe added Codex-style checks to the fake and ran the agent tests. No
  call was left without a result, which is good news for today's code. The only hits were repeated call ids, in four tests that reuse
  one answer. The product can also repeat ids: when a provider sends none, every answer gets `call_0`
  (`internal/adapters/openrouteradapters/chat_response_builder.go:147-149`; shown by a two-step probe).
- **Consequence.** Compaction rewrites the conversation, and other reports here propose changes to it, to stopping and to
  resuming. Without this check a mistake there shows up as an HTTP 400 in a user's session, not in a test.
- **Fix.** Add one plain function that returns the first problem of a request: a result without a call, a call without a result, or
  an id used twice. Call it in `StreamChat` and return it as an error. Return an error too when the script is empty and no
  `Fallback` was set. Add one golden file with the first request (system prompt, tool list, user message), so a prompt change is
  seen as a diff.
- **Files.** `internal/testutil/agent_fakes.go`, `tests/internal/services/agent/`, and the few tests that relied on "done".
- **Test.** A test of the fake itself: each of the three broken conversations gives an error.
- **Impact** low. **Effort** S. **Confidence** high.

## Does not apply

- **General coding benchmarks** (SWE-bench and similar). Forge builds workflows; its own tasks measure the right thing.
- **Docker per bench arm and dropped user rights**, as in Pi. Pi needs it because the agent could read the graders' files. Forge
  never writes the reference answers to disk and refuses paths outside the project.
- **Recorded real provider traffic replayed in tests.** None of the three clones relies on it, and it goes stale fast.
- **Running paid evals in CI.** Pi does not, and S08 forbids it for Forge.
- **WebSocket fakes and server conformance suites.** Forge has no such parts.

## Open questions

1. **Timeouts in the bench.** A task over 30 minutes is infrastructure today. It can be a slow network or an agent that loops. It
   should probably be its own visible status. An owner decision is needed.
2. **Do real providers refuse repeated call ids?** Not tested, because it needs a live call. `02-model-streaming.md` lists the same
   question.
3. **How much faster is the full end-to-end suite in parallel?** Only six tests were compared. The suite was not run, because
   another process was using it.
4. **How slow is flushing on a quiet machine and on Linux?** The measured share, about a third of a simulation, comes from a busy Mac.
5. **Stopped answers.** The tests also never cover `finish_reason` "length" or "content_filter" in the loop. A probe showed that the
   agent accepts a cut answer as finished. The bug and its fix are in `01-agent-loop.md` (AL-1) and `02-model-streaming.md` (MS-1).

## Check by a second reader (2026-12-23)

The author of this report was cut off by a network failure before the skeptics ran, so one checker read the findings later.
Nothing was run again; the measured times above stay the author's own.

| Id | Verdict | Impact | Effort | What to do |
|---|---|---|---|---|
| TE-1 | confirmed | high | M | Needs a yes from the owner: it changes S67 D08 (exit 9 is always infrastructure) |
| TE-2 | partly: single stage tools are tested, a whole path is not | high | M for the test, L with the bench | Its own change |
| TE-3 | confirmed | medium | S | Now. A fresh home may make a task download the price list |
| TE-4 | confirmed | medium | S | Needs a yes from the owner: it reverses D169 |
| TE-5 | confirmed, times not checked | medium | M | Its own change, measured on a quiet computer |
| TE-6 | confirmed | medium | S | Needs a yes from the owner: it changes the durability rule of S27 R01 |
| TE-7 | confirmed | medium | S | Now |
| TE-8 | confirmed | medium | M | Its own change, after the program seam exists |
| TE-9 | confirmed, line numbers slightly off | low | S | Now, on the test side only |

### TE-10 - Without the npm packages the sidecar suite fails instead of skipping

Found on 2026-12-23 when `make verify` ran on unchanged code. `sidecars/typescript/node_modules` was missing. The suite skipped
9 tests, but 5 failed (394 passed), one of them with `Cannot find package 'zod'` from `src/agent_runner.ts`. `make verify` stops
there, so the runtime tests, the coverage and the linter never ran. After `make setup` the suite passes. A test that needs the
packages should skip and name `make setup`. Impact medium, effort S.
