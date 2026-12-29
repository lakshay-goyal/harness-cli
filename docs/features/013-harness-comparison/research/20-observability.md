# 20 · Observability

Topic: what Forge writes down about a run, whether a bad run can be understood afterwards, run ids, log noise, privacy, the
monitor phase, and what the other harnesses record that Forge does not.

Read on 2026-12-22 at commit `0058dd44`. "Measured" means I ran it: the real binary against a local fake model server, or a
small Go test that was overlaid on the module and never written into the repository. No paid API was called.

## In short

Forge has a good event log for its phases: numbered, timed, and with secrets removed. But the part the person talks to, the
chat agent, is almost missing from it. The log holds the chat's model calls and nothing about the tools it ran, so a bad
session cannot be read back (OB-1). A failed chat or judge call is stored as `"result":"error"` without the reason (OB-2).
The reason goes to a second log file that mixes all projects and that no screen mentions (OB-5). Failures of a deployed
workflow are recorded well, but only commands that people can no longer run show them (OB-3). `summary.json` says `ready` for
a chat in which every tool failed, and counts idle time as work (OB-4). Two small ones are a slow read of all old logs (OB-6)
and a late `.gitignore` line (OB-7).

## How Forge works today

**Three records, joined by no common id.**

| Record | Where | Id in it | What it holds |
|---|---|---|---|
| Event log | `.forge/runs/<run-id>/events.jsonl` | run id of the process or of one agent run | phases, model calls, tool calls of phase agents, questions, costs |
| Episodes | `.forge/memory/episodes.jsonl` | chat session id | prompt and outcome (240 characters each), tool names |
| Session log | `<user cache>/forge/logs/session.log`, or stderr for `forge -p` | none | warnings and errors, with their text |

- Each process makes one event run id (`internal/app/app.go:244`), and every event of the process goes into that folder
  (`internal/services/shared/event_log_service.go:357`). A phase agent keeps its own `run_id` inside the line. The chat
  session has another id, made from its start time (`internal/services/agent/agent_service.go:78`).
- `storeEvent` adds number, phase, time and version, removes secrets, caps the data at 64 KiB and appends the line
  (`event_log_service.go:141`). A long text is saved once in `texts/<hash>.txt` (`event_texts.go`).
- The 21 event types are in `internal/adapters/eventadapters/events.go:17-41`. Phase agents send `tool_call`, `tool_result`
  and `gate_decision` through the sidecar. A failed agent run also gets an `error` event with its text
  (`internal/adapters/coreadapters/sidecar_core_adapter.go:640`).
- The chat agent sends one `model_call` per model call (`agent_service.go:307`, `:374`). Its tool calls go to the screen only
  (`agent_service.go:493-506`). A failing tool is also a warning in the logger (`agent_toolbox.go:109`).
- At exit, `FinalizeRun` writes `summary.json` and cleans old work (`app.go:320`). Old `events.jsonl` files stay
  (012 D134).
- The interactive screen sends logs to `session.log`, mode 0600, always appended (`internal/cli/execute.go:112-121`; D1691).
  The default level is `warn` (`internal/config/config.go:20`).
- **Monitor.** After each run of a deployed workflow, Forge runs five checks, saves a failed run as a regression case, and
  writes `alerts.jsonl` and `notifications.jsonl` (`internal/services/monitor/monitored_deploy_service.go:80`,
  `failure_notification_service.go:52`). The product writes one trace line per step, and Forge keeps the program output with
  its secrets hidden (`internal/services/deploy/deploy_service.go:1588`).

## How the others do it

| | Forge | Codex | OpenCode (Go) | Pi |
|---|---|---|---|---|
| Main agent's tool calls and results saved | no | yes, in the rollout | yes, in SQLite | yes, in the session file |
| Reason of a failed model call saved | no | error names the request id | only a finish reason on the message | yes: error text, response id, diagnostics |
| Why the model stopped saved | no | not checked | yes | yes, also the provider's own word |
| Log or crash lines say which session | no | thread id and process id on each row | in its debug files | session file and folder in the crash record |
| Person can reach the diagnostics | no | `/feedback`, `codex doctor` | logs page, Ctrl+L | bug report as a zip, `/debug` prints a path |
| Log size has a limit | no | 10 days, and 10 MiB or 1,000 rows per thread | no | 5 crash records, 7 days |
| Full request can be saved | no | opt-in trace bundle | opt-in, per session and step | no |
| Data leaves the computer | no | metrics on by default, content opt-in (vault) | not checked | a version ping after updates (vault) |

**Codex.** Function calls and their outputs are among the items that are always saved
(`codex/codex-rs/rollout/src/policy.rs:94-106`), and large MCP and command output is capped at 64 KiB for storage. Logs go to a
small database where each row has a thread id and a process id (`codex/codex-rs/state/src/model/log.rs:12-13`), with a limit
per thread (`state/src/runtime.rs:98-99`) and per age (`state/src/runtime/logs_maintenance.rs:11`). Provider errors name the
request id (`protocol/src/error.rs:739-750`). After an interruption the screen says "use /feedback if something went wrong"
(`tui/src/history_cell/notices.rs:358`). A separate, opt-in trace answers questions such as "which model request produced this
tool call?". It stays on the computer (`codex/codex-rs/rollout-trace/README.md`).

**OpenCode (Go).** Every message, with its tool calls, results and finish reason, is a database row
(`opencode/internal/db/migrations/20250424200609_initial.sql:47`, `internal/message/content.go:20-31`). A logs page is one key
away (`internal/tui/tui.go:46`). With a developer switch, requests, responses and tool results become files
(`internal/config/config.go:163-182`, `internal/logging/logger.go:141-206`). A crash writes a file with the stack
(`logger.go:67`).

**Pi.** Each answer keeps the response id, stop reason, error text, duration and a list of cleaned diagnostics
(`pi/packages/ai/src/types.ts:617-650`). `pi/packages/coding-agent/src/core/bug-report.ts` can write a zip and lists the *names*
of environment variables, never the values (`:60-90`, `:279`). The last five crashes are kept with session file and folder
(`core/crash-log.ts:8-22`).

**The vault's failure notes, checked against Forge**

| Vault note | Forge |
|---|---|
| `failed-run-diagnostics-lost` | Happens for the chat: OB-1 and OB-2. Phase agents are fine. |
| `error-diagnostics-echo-payload` | Partly. Up to 64 KiB of the provider's error body goes into the error text and the log (`readChatStatusError` in `internal/adapters/openrouteradapters/chat_client.go`), after secrets are removed. The fix of OB-2 must cut it. RE-5 covers the screen. |
| `unbounded-payload-in-transcript` | Handled. 64 KiB per event, 256 KiB per saved text. |
| `torn-log-tail-fuses-next-entry` | Handled in the event log. Other files: see SE-4. |
| `unbounded-subscriber-buffering` | Does not happen. Listeners are called directly. |
| `internal-errors-leak-over-wire` | Does not apply. Forge serves nobody. |
| `telemetry-docs-outlive-code` | A small case: the default notify channel is called `forge status`, a command people no longer have (OB-3). |
| `no-cache-miss-detection` | Covered by PC-4. |

## What Forge already does well

- An event is stored before its cost is counted, so the log is the record (`event_log_service.go:90-126`).
- Secrets are removed before a text is cut, so half a key never stays (`redactedEventData`). The log handler removes secrets
  from messages and attributes (`internal/logger/redacting_handler.go`).
- Thinking text is never stored, only its tokens and time (S08).
- "Unknown" is stored as unknown, never as 0, for cost and thinking tokens.
- Every `phase_started` is meant to get one `phase_finished`, also after Ctrl-C or in a later process
  (`event_emitting_phase_service.go`).
- Every tool decision of a phase agent is stored with its reason, before the tool may run.
- I found nothing that sends logs or usage data home. S08 promises this, and it should stay.
- A failed production run becomes a regression case by itself.

## Findings

### OB-1 · The chat agent's tool calls are not in the event log

- **Kind:** reliability. **Impact:** high. **Effort:** M. **Confidence:** high (measured).
- **Problem:** `runOneToolCall` tells the screen that a tool started and finished, and nobody else. The event log gets no tool
  name, arguments, result, error or time. The episode has only the names of the tools.
- **Evidence:** `internal/services/agent/agent_service.go:493-506`; the package's own events are the model calls at `:321`
  and `:385`, plus the waiting time of questions. Measured with the real binary: a turn called `show_spec`, `run_design` and
  `lint_spec`, and all three failed. `events.jsonl` held four `model_call` lines and one `framework_check`. It named none of
  the tools. Reference: `codex/codex-rs/rollout/src/policy.rs:94-106`,
  `opencode/internal/db/migrations/20250424200609_initial.sql:47`, `pi/packages/ai/src/types.ts:617-650`; vault
  `Failures/10-platform/failed-run-diagnostics-lost.md`.
- **Consequence:** the chat agent decides what runs, with which guidance, and how often. When a session goes wrong or costs
  too much, the files cannot show what it did. The error text of a failed phase tool is on the closed screen or in a shared
  log file (OB-5); `phase_finished` often keeps only a short code. To see it, the owner has to pay for the run again.
- **Fix:** add one event type, `chat_tool`, sent once after every call, also for a refused one:
  `{session_id, turn, tool_use_id, tool, arguments, is_error, result, ms}`. Send it from `runOneToolCall` with
  `EmitBestEffort` and the sink the service already has. Notes:
  - Do not reuse `tool_call`. The screen would draw each call twice (`internal/cli/agentcommands/session_render.go:204`), and
    `isWebToolName` would count `run_research` as a web call, because it looks for "search" (`run_summary_service.go:375`).
  - Do not cut the result here. It is already limited to about 12,000 bytes, and cutting before the secrets are removed can
    leave half a key.
  - Put the arguments in as JSON when they are valid JSON, else as text, so the secret rules see normal keys.
  - `session_id` and `turn` also join the event log to the episodes.
  - ADR 0009 says the conversation is kept in memory only (`docs/decisions/0009-forge-agent-session.md:73`). This event
    stores tool calls, not messages, but it changes the spirit of that line, so it needs one sentence in the ADR and the
    owner's yes. SE-2 (save the chat) does not replace it: compaction rewrites a saved chat, and an event line never changes.
- **Files:** `internal/adapters/eventadapters/events.go`, `internal/types/adapters_event_adapters.go`,
  `internal/services/agent/agent_service.go`, `docs/decisions/0009-forge-agent-session.md`.
- **Test:** agent service test with a fake sink: a good call, a failing call and a refused call give three `chat_tool` events
  with tool, error flag, result and session id. Event log test: a key inside the arguments is stored as the redaction marker.

### OB-2 · A failed model call is stored without its reason

- **Kind:** quality. **Impact:** medium. **Effort:** S. **Confidence:** high (measured).
- **Problem:** `EmitModelCall` receives the error and keeps one bit of it. It also does not store why the model stopped or
  OpenRouter's id of the call.
- **Evidence:** `internal/adapters/eventadapters/best_effort_event.go:102`, `internal/types/adapters_event_adapters.go:206`,
  and `chatStreamChunk` has no `id` field (`internal/adapters/openrouteradapters/chat_client.go:167`). Measured: the server
  answered HTTP 400 "maximum context length is 128000 tokens". The event says `"result":"error"` and nothing else. In
  another run the model stopped with `length`, and the event looks like a normal answer. Judge calls use the same function
  (`internal/adapters/judgeadapters/event_emitting_judge_adapter.go:29`). Phase agents are better: they also send an `error`
  event. Reference: `codex/codex-rs/protocol/src/error.rs:739-750`, `pi/packages/ai/src/types.ts:624-641`.
- **Consequence:** in the event log a rate limit, an empty account, a too long conversation and a broken connection look the
  same. Nobody can count how often AL-1, RE-1 or RE-2 happen, and a cut answer cannot be told from a complete one. Without
  the id, a question to OpenRouter about one call has no reference, although Forge can already read such records
  (`generation_cost_reader.go:17`).
- **Fix:** add three optional fields to `ModelCallData`: `error`, `finish_reason` and `generation_id`. `EmitModelCall` fills
  `error` from `call.Err`. The event log removes secrets first and then cuts it to 500 characters, as it already does for
  a repair cause (`redactedEventData`). Read `id` from the first stream chunk into `ChatResponse`, and pass it and the
  existing `FinishReason` on. Old lines stay readable, because the fields are optional.
- **Files:** `internal/types/adapters_event_adapters.go`, `internal/types/adapters_openrouter_adapters.go`,
  `internal/adapters/eventadapters/best_effort_event.go`, `internal/adapters/openrouteradapters/chat_client.go`,
  `internal/adapters/openrouteradapters/chat_response_builder.go`, `internal/services/agent/agent_service.go`,
  `internal/services/shared/event_log_service.go`.
- **Test:** chat client against a local server: the id and the finish reason arrive. Agent service: a 400 gives a `model_call`
  event whose `error` holds "HTTP 400". Event log: an error with a key and 5,000 characters is stored without the key and cut.

### OB-3 · Nobody is told when the deployed workflow fails

- **Kind:** ux. **Impact:** medium. **Effort:** S. **Confidence:** high (measured).
- **Problem:** notices are only shown by `forge runs` and `forge monitor` (002 D32). Since D1697 a person cannot run these
  commands. The chat's `project_status` shows the newest run only when Forge refused to start it, not when it failed. The
  default notify channel in the signed contract is `forge status`, which is also gone.
- **Evidence:** `internal/services/agent/agent_tools.go:163-171` (only `RunStatusRefused`),
  `internal/cli/root_command.go:117-122`, `internal/services/intake/intake_service.go:42`,
  `internal/models/monitormodels/notification.go:14-22` ("never sent to"). Measured with hand-written files: a project with
  three failed scheduled runs (`auth_error`) and one unread notice. The internal `forge runs` showed all of it. The chat's
  `project_status` returned the phases and the cost, and no word about runs. `forge status` answers
  `unknown command "status"`.
- **Consequence:** a daily workflow can fail for weeks after a password expired. The person asks "how is my workflow doing?"
  and the agent gets no sign of a problem. How many people this reaches is limited today: the chat cannot deploy, so only
  workflows deployed through the internal command are affected. It should be fixed before the chat can deploy.
- **Fix:** give `project_status` a `failed_run` (newest run with status failed: step, code, time) and `notices` (the unread
  ones from `FailureNotificationQueryService`). Add both to the tool's description, so the agent tells the person. Change the
  default channel text to "the Forge chat". `TakeUnseenNotifications` marks notices as seen, so `failed_run` stays until a
  later run works. This keeps D1697 and extends 002 D32.
- **Files:** `internal/services/agent/agent_tools.go`, `internal/types/services_agent.go`, `internal/app/app.go`,
  `internal/services/intake/intake_service.go`, `internal/assets/intent_slots.yaml`.
- **Test:** toolbox test: the newest run failed and one notice is unread, so the output has both; the newest run succeeded, so
  there is no `failed_run`.

### OB-4 · `summary.json` calls a failed chat "ready" and counts idle time as work

- **Kind:** bug. **Impact:** medium. **Effort:** M. **Confidence:** high (measured).
- **Problem:** the result comes only from the error the command returned
  (`internal/services/shared/run_summary_service.go:93`). The interactive screen returns no error when the person leaves
  (`internal/cli/agentcommands/session_command.go:101`), and a turn in which tools failed is not an error either. The working
  time is "last event minus first event, minus question time" (`internal/services/shared/run_time_split.go`). Time at the empty
  prompt is not a question, so it counts as work.
- **Evidence:** measured with `forge -p`: a project in phase intake, three failed tools, no contract, no design:
  `"result": "ready"`, `"framework_checks": "0 of 1"`. Measured with the real event log and a fixed clock: two model calls
  eight hours apart give 480 working and 0 waiting minutes. S08 defines the values as `ready | needs_you | failed` and has the
  measure "'Done' while a check failed: 0, always" (`docs/features/012-harness-quality/specs/S08-see-it-and-measure-it.md`).
- **Consequence:** this file is the one page that is kept for every run. For the normal way to use Forge, two of its main
  values are wrong, so sessions cannot be compared and bad ones cannot be found. No screen shows the file today, which is why
  the impact is not high. The wrong cost in the same file is CB-4.
- **Fix:** (1) Result: when the command ended without an error, use the run's own events. The last `phase_finished` is
  passed: `ready`. It is failed: `failed`. There is none, or a phase is still open: `needs_you`. (2) Time: at the end of
  `RunTurn` remember the time; at the start of the next turn, and before the reflection at exit, send the existing
  `waiting_for_user` event with state `ended`, id `agent.prompt` and the time since then. `SplitRunTime` needs no change.
- **Files:** `internal/services/shared/run_summary_service.go`, `internal/services/agent/agent_service.go`,
  `internal/services/agent/agent_reflection.go`, `internal/types/services_agent.go` (the time in `Session`).
- **Test:** summary test: no error and a last `phase_finished` with result failed gives `failed`; no phase event gives
  `needs_you`. Agent test with a fixed clock: two turns with eight hours between them give less than one working minute.

### OB-5 · The log with the real error mixes all projects, and nobody is told where it is

- **Kind:** ux. **Impact:** medium. **Effort:** S. **Confidence:** high.
- **Problem:** all projects and all windows append to one `session.log`. Its lines have no project or process id, and almost
  none has a run id. No message, `/help` text or error names the file or the run folder.
- **Evidence:** `internal/cli/execute.go:112-121`. In the code only that file names `session.log`, and in the docs only
  feature 007 does. On this computer the file has 198 lines from five days: 34 "agent tool failed", 30 "loading the project
  config failed", and exactly one line with a `run_id`. Reference: Codex rows with thread and process id
  (`codex/codex-rs/state/src/model/log.rs:12-13`) and its hint (`codex/codex-rs/tui/src/history_cell/notices.rs:358`), OpenCode's
  logs page (`opencode/internal/tui/tui.go:46`), Pi's bug report and `/debug`.
- **Consequence:** the person who saw a failure cannot find or send the evidence. With two windows open the lines are mixed
  and cannot be separated. Until OB-1 and OB-2 are built, this file is often the only place with the full error.
- **Fix:** (1) in `NewApplication`, after the run id exists, use `appLogger.With("forge_run", eventRunID, "project", folder)`
  when the logger writes to the file, so `forge -p` lines on stderr stay short. (2) Add a slash command `/logs` that prints
  the run id, the run folder and the log file. (3) When a turn ends with an error, add one dim line: "Details: /logs". The
  size is no problem today (39 KB).
- **Files:** `internal/cli/execute.go`, `internal/app/app.go`, `internal/commands/logs_command.go`,
  `internal/commands/command.go`, `internal/cli/agentcommands/session_model.go`.
- **Test:** app test with a log buffer: a warning has the run id and the folder. Command test: `/logs` prints both paths.
  `/help` lists it.

### OB-6 · Every finished agent run reads all old event logs, for a line that is not written

- **Kind:** performance. **Impact:** low. **Effort:** S. **Confidence:** high (measured).
- **Problem:** `logRunTimeSplit` reads and decodes the events of every run ever made, to log one line at `info`. The default
  level is `warn`, so the result is thrown away. It runs inside the lock that all parallel researchers need.
- **Evidence:** `internal/services/shared/event_log_service.go:288-303`. Measured on a local disk, with about 700 KB per old
  run (the size of the owner's demo log). Any other event took about 2 to 4 ms in the same test:

  | Old runs | one `run_finished` event |
  |---|---|
  | 1 | 19 ms |
  | 10 | 103 ms |
  | 40 | 391 ms |

- **Consequence:** the demo had 23 finished runs, so a project with 40 such old runs would lose about 9 seconds per pipeline
  (calculated, not measured), and it grows because logs are kept. 012 D114 accepted whole reads at phase starts, where they
  are needed; this one is not needed.
- **Fix:** read only this run's folder with `ListReadableEventsInRun`, as `runSummaryService.runEvents` already does. The log
  line and its test stay.
- **Files:** `internal/services/shared/event_log_service.go`.
- **Test:** a counting file store: after a `run_finished` event with ten old logs, no old log was read to compute the split.

### OB-7 · Run logs are kept out of git only after the first run has ended

- **Kind:** safety. **Impact:** low. **Effort:** S. **Confidence:** high.
- **Problem:** `runs/` is added to `.forge/.gitignore` when `summary.json` is saved, at the end of the process. Events are
  written before that. A folder without a project, or a first run that is killed, does not get the line.
- **Evidence:** `internal/repositories/sharedrepositories/run_summary_repository.go:40` is the only place that adds it;
  `AppendEvent` and `SaveEventText` do not. Measured: after `forge -p` in a folder without a project, `runs/…/events.jsonl`
  exists and there is no `.gitignore`. After `forge init` and a full `forge -p` run the line is there. The killed run follows
  from the code; I did not test it.
- **Consequence:** Forge itself runs `git init` when it makes a project. A `git add .` in another window during the first
  session puts search queries, page texts and the person's answers into the history. Secrets that Forge recognises are
  already removed, so the impact is low. It gets more important with OB-1. ME-8 is the same gap for the episodes.
- **Fix:** call `AddForgeGitignoreLine(store, "runs/")` in `registerRunID`, which works once per process and run id, before
  the first append. This is the order that `SaveToolResult` uses for `context/`.
- **Files:** `internal/repositories/sharedrepositories/event_repository.go`.
- **Test:** after one `AppendEvent`, `.gitignore` has `runs/` once, and lines the person wrote are still there.

## Does not apply

- **OpenTelemetry, metrics and analytics (Codex, Pi).** Sending data home would break the promise "logs and scores stay on
  your computer" (S08), and it would need a new dependency.
- **SQLite for logs (Codex).** Forge uses the standard library, and plain lines are easy to read for a beginner.
- **A trace graph with an offline reader (Codex).** The chat runs one tool at a time, so ordered lines are enough.
- **Uploading a bug report (Codex, Pi).** Forge has no server for it. `/logs` is enough for now.
- **Saving full requests to files (OpenCode's developer switch).** Useful for a developer, but not a gap for a person. OB-1 and
  OB-2 answer most questions. If it is wanted later, secrets must be removed first.

## Open questions

- **Crashes.** What happens to a crash in a turn's goroutine of the interactive screen, and does its text survive anywhere?
  Forge has no `recover` of its own. OpenCode writes a file and Pi keeps a record. I did not provoke a crash.
- **Dropped sidecar text.** The helper's stderr is lost at the default log level. Report 17 has it as a finding.
- **35 warnings of one kind.** 35 of the 198 log lines say "ignored a sidecar response for an id nobody waits for", mostly in
  groups of five or six on 2026-12-13. I did not find out why, or whether it still happens.
- **Errors shown twice with `-p`.** A failing tool prints its error on stdout and the same text as a raw warning on stderr.
  Scripts may want that, so I did not make it a finding.
- **How long to keep old event logs.** D134 keeps them. At about 0.7 MB per pipeline this is small, but `FindOpenPhases` still
  reads every log.
