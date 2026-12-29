# 17 - Sidecar protocol and child processes

## In short

Forge's process code is good at the basics: own process group, bounded shutdown, stderr always drained, an 8 MiB line
limit, and one helper process that is reused for every run. Most of the vault's process failures do not happen in Forge.
The gaps are in what happens *around* the pipe. One slow page blocks the only reader, so other runs lose tool calls and
their token counts. A helper that died is never replaced, and its last words are thrown away. The Python builder
calls the model without the time limit that the TypeScript builder has. A stopped n8n check does not stop its container.
Two of the five findings were also found by other readers (PA-1, RE-6); this report adds new measurements to them.

## How Forge works today

**Start.** The first run or fork starts the helper, and every later run uses the same process
(`internal/adapters/coreadapters/sidecar_core_adapter.go:293-315`). The start context is cut loose from the caller, so
one run's deadline cannot kill the shared process (decision D353). `sidecar.Start` creates the pipes and a process group,
starts one reader goroutine, sends `sidecar.hello` and waits at most 30 s (`internal/sidecar/client.go:60-124`).

**Reading.** One goroutine reads stdout and is the only caller of `Wait` (`internal/sidecar/reader.go:27-45`). Events,
gate questions and Forge's own tools all run on that goroutine (`reader.go:105-135`). A line over 8 MiB kills the helper
(`reader.go:49-53`). Stderr is copied by `os/exec` and logged line by line at debug level
(`internal/sidecar/stderr_writer.go:59-62`).

**Stop.** `Close` sends `sidecar.shutdown`, closes stdin, waits 2 s, then kills the group
(`internal/sidecar/client.go:356-376`, `:420-430`). Ctrl-C, SIGTERM and SIGHUP cancel the command context, and
the core is closed once with a fresh context (`internal/cli/execute.go:42-48`, `:61-71`). If Forge itself is killed,
stdin ends and the hosts leave by themselves (`sidecars/typescript/src/main.ts:41-49`).

**Other programs.** node, python, pip, npm, docker, git and codex go through one runner with a timeout, a group kill,
a 2 s limit on pipes that stay open, and a 16 MiB cap per stream
(`internal/adapters/processadapters/process_runner.go:34-79`, `process_runner_unix.go:21-32`).

**Measured** (`sidecar.Start` and `Close` against the real hosts, 15 starts each, Node 26.8.1, Python 3.15.2):

| host | start + hello, median | slowest | close, median |
|---|---|---|---|
| TypeScript | 343 ms | 551 ms | 5 ms |
| Python | 668 ms | 1 390 ms | 15 ms |

Two limits on these numbers. The Agent SDK is not installed in this checkout, so loading it is **not** included. The
machine was very busy (load average about 177), so they are upper bounds for the part they cover.

## How the others do it

| | Forge | Codex | OpenCode (Go) | Pi |
|---|---|---|---|---|
| Child in its own group | yes | yes | no | yes |
| Stop order | message, stdin, 2 s, KILL | TERM, grace, KILL | stdin, 2 s, KILL of one process | stdin, 0.5 s, TERM, 2 s, KILL |
| Group cleaned after the child died by itself | no | yes (kept until the group is signalled) | no | yes |
| Dead helper replaced | no | not checked | yes, after a watcher panic | yes, on the next call |
| Child's stderr on failure | dropped at the default log level | logged at info | printed | last 2 000 characters in the error |
| Line limit | 8 MiB | 8 MiB | none found | none found |
| Start limit | 30 s | 30 s | not checked | not checked |

- **Codex.** A guard keeps the group leader until the group was signalled, so the id cannot be reused
  (`codex-rs/rmcp-client/src/stdio_server_launcher.rs:387-424`). Grace is 2 s (`:377`), stderr is logged at info
  (`:610-613`), lines are limited to 8 MiB (`bounded_stdio_transport.rs:25`). A server may take 30 s to start and a tool
  call 300 s (`codex-rs/codex-mcp/src/rmcp_client.rs:127-128`). A stopped command gets TERM, 50 ms, then KILL
  (`codex-rs/core/src/exec.rs:1012-1042`).
- **OpenCode (Go).** Language servers are restarted when their watcher panics (`internal/app/lsp.go:86-126`). Closing
  kills only the direct child (`internal/lsp/client.go:234-262`).
- **Pi.** The closest match to our client. It signals the group also after a server ended on its own
  (`packages/mcp/src/transports/stdio.ts:139-146`). When the connection drops, the next call makes a new one, and the
  error carries the end of stderr (`packages/coding-agent/src/extensions/mcp/runtime.ts:55`, `:463-472`).
- **Vault.** Used: `Failures/03-tools/bash-descendants-hang-or-lose-output`, `mcp-child-processes-orphaned`,
  `mcp-connect-timeout-too-short`, `Failures/10-platform/headless-protocol-stream-corruption`,
  `Failures/07-safety/liveness-timeout-counts-frames-not-bytes`, `Concepts/07-safety/process-tree-kill`.

## What Forge already does well

- **Pipes left open by grandchildren** cannot hang Forge: both process paths set `WaitDelay` (`client.go:100`,
  `process_runner.go:51`).
- **Stderr cannot block the helper.** Measured: 64 MiB of stderr before hello, and hello still arrived after 173 ms.
- **Only protocol on stdout.** Both hosts send stray prints to stderr (`stdio_guard.ts`, `stdio_guard.py`). Lines are cut
  at `\n` only, and the TypeScript host escapes U+2028 and U+2029 (`line_transport.ts:187-195`).
- **Slow readers.** The TypeScript host queues output when the pipe is full and keeps reading stdin
  (`line_transport.ts`, `FrameWriter`), so the two sides cannot wait for each other. The Python host is in "Open questions".
- **Failed starts** stop the process before the error returns (`client.go:78-89`).
- **30 s to start** already matches the value the vault's OpenCode notes arrived at after 5 s was too short.
- **Reuse is right.** A new process per call would add at least the start time above to every call.

## Findings

### PR-1 - One slow page makes other research runs lose their tool calls and token counts

*Bug. Impact medium, effort M, confidence high. Same cause as PA-1 in `07-parallelism.md`; fix them together.*

- **Problem:** `read_page` and `search_web` run on the only goroutine that reads the helper. Until a page is done, Forge
  hears nothing from any other run.
- **Evidence:** Forge `internal/sidecar/reader.go:105-135`,
  `internal/adapters/coreadapters/sidecar_core_adapter.go:765-786` (the tool runs inside the handler), `:592-593` and `:36`
  (5 s limit for `agent.abort`). The contract says handlers must be quick (`internal/types/sidecar.go:23-24`).
  Reference: Codex keeps running tool calls in a list of futures beside its message loop
  (`codex-rs/core/src/session/turn.rs:3434`, `:3785`).
- **Consequence:** PA-1 shows that gate questions time out after 5 s. New here: stopping a run fails too. Measured with
  the real adapter and a fake host that had counted 12 345 input and 678 output tokens:

  | another run is reading a slow page | run returned after its limit | tokens recorded |
  |---|---|---|
  | no | 1 ms | 12 345 / 678 |
  | yes | 5.0 s, with `abort_failed` | 0 / 0 |

  So a research question that hits its time limit at that moment is recorded as free although it was paid. Only deep
  research runs several questions at once (`focused_researcher_service.go:133-138`).
- **Fix:** as in PA-1: answer `tool.call` on its own goroutine, keep gate questions and events in order on the reader, and
  guard the `robots.txt` map with a mutex in the same change. This amends ADR 0005 and S09 D07 and D08.
- **Files:** `internal/sidecar/reader.go`, `internal/types/sidecar.go`,
  `internal/adapters/coreadapters/sidecar_core_adapter.go`, `internal/adapters/webadapters/web_fetcher_robots.go`,
  `docs/decisions/0005-bounded-concurrency.md`.
- **Test:** `TestAbortKeepsTheUsageWhileAnotherRunReadsAPage`: run A blocks in its tool, run B reaches its deadline; B
  returns within one second with the tokens the host counted.

### PR-2 - A helper that died is never replaced

*Reliability. Impact medium, effort S, confidence high. Same as RE-6 in `03-retries-and-errors.md`.*

- **Problem:** the adapter keeps the client of a dead process, and that client repeats its first error for every call.
- **Evidence:** Forge `sidecar_core_adapter.go:300-302`, `internal/sidecar/pending_calls.go:72-74`. Reference: Pi drops the
  client on close and connects again on the next call (`runtime.ts:463-472`).
- **Consequence:** after one crash, or one line over 8 MiB, research, design and build all fail until the person restarts
  `forge`. Measured: two calls after a crash gave the same "stopped unexpectedly (exit status 134)".
- **Fix:** when a call ends with `ErrSidecarCrashed` or `ErrSidecarProtocolViolation` *from the client*, forget that client
  under `startMutex` if it is still the current one, and close it. The next call starts a new process. Do not repeat the
  failed run. This reverses Q04 of spec S17 (line 392), which was decided when one command was one process.
- **Files:** `internal/adapters/coreadapters/sidecar_core_adapter.go`.
- **Test:** `TestRunStartsANewSidecarAfterACrash`: the first run returns the crash, the second succeeds, two starts.

### PR-3 - The helper's last words are thrown away when it dies

*UX. Impact medium, effort S, confidence high.*

- **Problem:** the reason for a crash or a failed start is on the helper's stderr. Forge logs stderr at debug level only,
  and the default level is `warn`. The error names just an exit number.
- **Evidence:** Forge `internal/sidecar/stderr_writer.go:59-62`, `internal/config/config.go:20`,
  `internal/sidecar/client.go:141-159`, `internal/apperrors/sharederrors/sidecar_errors.go:63-68`. The setup
  check drops even that and says "the helper did not start" (`internal/services/shared/setup_check_service.go:267`). References: Pi `runtime.ts:444`, `:468`; Codex `stdio_server_launcher.rs:610-613`.
- **Consequence:** measured with a fake helper and a `warn` logger; the log stayed empty both times.

  | helper wrote on stderr | person sees |
  |---|---|
  | `Node >= 22.18.0 is required, found v18.0.0` | `it exited before answering sidecar.hello (exit status 1)` |
  | `Reached heap limit … JavaScript heap out of memory` | `the python sidecar stopped unexpectedly (exit status 134)` |

  Neither the person nor the agent can tell what to repair, and the reason cannot be found afterwards.
- **Fix:** let `stderrWriter` also keep its last 20 lines. When the process ends without `Close`, log them once at warn
  level; the redacting logger removes secrets. For a failed *start*, also add the last line to the error reason: no prompt
  was sent yet, so it cannot quote one. Show that reason in the setup check. No new goroutine is needed: the lines are
  read after `Wait`. This extends S09 R14 and D12, which say debug level only.
- **Files:** `internal/sidecar/stderr_writer.go`, `reader.go`, `client.go`,
  `internal/services/shared/setup_check_service.go`.
- **Test:** `TestFailedStartNamesTheLastStderrLine` and `TestCrashLogsTheLastStderrLinesAtWarn` with the existing fake
  sidecar; one that a normal `Close` logs nothing at warn level.

### PR-4 - The Python builder waits without any time limit

*Reliability. Impact medium, effort S, confidence high.*

- **Problem:** the TypeScript builder calls the model through `shared.RunModelCall`, which stops a call that stays silent.
  The Python builder calls the core directly, with no deadline from it or from its callers in the build.
- **Evidence:** Forge `internal/services/build/python_build_strategy.go:262` against `build_service.go:579`; the limit is in
  `internal/services/shared/thinking_limits.go:381-405`. `Client.Call` has no limit of its own
  (`internal/sidecar/client.go:302-310`). Of the direct core calls in `internal/services`, this is the only one
  without a limit: `check_examples.go:1156` sets a timeout first. Reference: Codex limits every MCP tool call to 300 s
  (`codex-mcp/src/rmcp_client.rs:128`).
- **Consequence:** when the model or the SDK goes silent while building a `python`, `crewai` or `langgraph` product, Forge
  itself never gives up. In the chat the person can press Esc; `forge -p` just keeps printing its heartbeat. These calls
  also miss what `RunModelCall` adds: the one retry with a smaller task and the `model_call` event.
- **Fix:** call `shared.RunModelCall` with `types.ModelRoleBuildNode` and `shared.ThinkingTaskSmallFunction`, like the
  TypeScript builder.
- **Files:** `internal/services/build/python_build_strategy.go`.
- **Test:** `TestPythonBuilderStopsASilentCall`: a core that only waits for its context, a short limit through
  `shared.WithThinkingTimeLimitOverride`; the build returns the time-limit error instead of hanging.

### PR-5 - Stopping an n8n check leaves its container running

*Reliability. Impact low, effort S, confidence medium.*

- **Problem:** on Esc or after 5 minutes Forge kills the `docker run` program with SIGKILL. The container is not its child;
  the Docker service runs it. SIGKILL cannot be caught, so the program cannot pass it on. Forge gives the container no
  name and never asks Docker to stop it.
- **Evidence:** Forge `internal/adapters/processadapters/n8n_container_runner.go:192-217`,
  `process_runner_unix.go:23-31`. Reference: the vault's `mcp-child-processes-orphaned` ("own the whole process tree of
  every server you spawn").
- **Consequence:** a container that hangs, the case the limit exists for, keeps using memory and CPU after Forge gave up,
  and its temporary folder is deleted under it. The result then says "the n8n container did not start"
  (`internal/services/simulate/n8n_check.go:340-343`), which is wrong. Only people with Docker and the pinned image are
  affected. Measured with a stand-in `docker` program: after a cancel the only calls were `image inspect` and `run`. A real
  container was **not** tested, because Docker was not running here.
- **Fix:** add `--name forge-n8n-check-<random>`. When the run returns an error, call `docker rm -f <name>` with
  `context.WithoutCancel` and a 10 s limit. Say "was stopped after 5m0s" for a time limit.
- **Files:** `internal/adapters/processadapters/n8n_container_runner.go`, `internal/services/simulate/n8n_check.go`.
- **Test:** `TestCancelledN8nRunRemovesItsContainer`: a fake process runner returns a deadline error for `run`; the next
  call is `rm -f` with the same name.

## Does not apply

- **Interactive commands waiting on stdin:** Forge gives programs no terminal; stdin is empty unless it sends something.
- **Background shells, dev servers, terminal sessions:** Forge has no general shell tool.
- **Dead-man switch for a remote daemon:** the helper is local, and the end of stdin already tells it that Forge is gone.
- **Windows process trees:** Forge kills one process there on purpose (spec S09 Q06).
- **`npx`/`uvx` cold starts:** the helper is installed in advance, not downloaded at start.
- **A process per call or a pool:** one reused host is enough once PR-1 is fixed.

## Open questions

- **How long does a real start take?** The SDK must be installed to measure it. Each `forge` start also runs a second,
  short-lived helper for the setup check (`internal/cli/agentcommands/session_model.go:119`, `:205`), so it is paid twice.
- **Do the SDK's own children survive a host crash?** Forge does not signal the group when the host dies by itself.
  Measured with a fake: a child with its own pipes was still running after the crash and `Close`. The real Claude Code
  process may leave when its stdin closes; that was not tested. If it stays, signal the group in `readMessages` before
  `Wait`, as Pi does.
- **How long does a silent SDK call last?** The SDK may have its own limit, which would end PR-4's wait at some point.
- **Can the Python host and Forge wait for each other?** Its stdin loop waits for its own answers to be written
  (`sidecars/python/forge_sidecar/main.py`, `hand_lines_to_host`; `sidecar_host.py:255`). In theory both pipes could be full
  at once: the host writing while Forge's reader writes a large tool answer. No run showed it.
- **Can a host write a line over 8 MiB?** Neither host checks the length before writing. Events are cut, but final answers
  and tool inputs are not. No realistic case was found.
- **Esc during a hung start:** by reading, the caller waits for the handshake limit (up to 30 s), because the start ignores
  the caller's context (D353). Not measured.
