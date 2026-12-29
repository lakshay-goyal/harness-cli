# 007 · `forge` is an agent: one chat session that runs the whole pipeline

> Status: **done** · Built as one owner change (no spec waves) · ADR: [0009](../../decisions/0009-forge-agent-session.md) · Decisions: [`decisions.md`](decisions.md)

## What it does

`forge` opens an interactive session that looks and works like the agent CLIs (Claude Code, opencode, pi, codex).
The user describes the automation they want; an agent picks Forge's pipeline tools one by one, shows its reasoning
and every tool call (with the progress of the phase's own agents underneath), and stops when it needs the user.

```
 ▄▄█████▄▄   Forge 1.0.0
 ▀▀█████▀▀   claude-opus-5-5 · OpenRouter
   ▄███▄     ~/projects/hn-digest

> every morning, email me a digest of new Hacker News posts about Go

✻ Thinking…
  No project yet. I start the interview with the goal.
⏺ Start project(goal: "every morning, email me a digest…")
  ⎿  web_search({"query":"hacker news api"})        ← live progress of the phase's own agent
⏺ Run build()
  ⎿  { "nodes": 4, "tests": 9 … }
⏺ Check secrets()
  ⎿  { "missing": ["SMTP_PASSWORD"], "env_file": ".env" }
⏺ Fill in SMTP_PASSWORD in .env (your mail app password), then type "continue".

> continue
⏺ Run verify()   ⏺ Run simulation(window: "2d", faults: true)   ⏺ Collect acceptance()   ⏺ Render report()
──────────────────────────────────────────────────────────────────────────────
❯ Try "every morning, email me a digest of new Hacker News posts about Go"
──────────────────────────────────────────────────────────────────────────────
  ? /help for commands                          claude-opus-5-5 · ● high · $0.42
```

| Command | What it does |
|---|---|
| `forge` | Opens the session (on a terminal). Without a terminal it prints the help. |
| `forge -p "<prompt>"` | Runs one turn without the screen and prints plain lines (for scripts). Questions are read from stdin. `-p -` reads the prompt from stdin, `--answers <file>` answers from a file, and `--json` prints one JSON result on stdout. The exit code also says when a question had no answer (7) or a stage did not finish ([rules](../../architecture/errors-and-validation.md#the-exit-code-of-forge--p)). |
| `forge --continue` | Goes on with the newest saved chat of this folder, on the screen or with `-p`. Without a saved chat it exits 3. See [Saved chats](#saved-chats). |
| `forge --model <id>` | Picks the model for this run (an OpenRouter id such as `deepseek/deepseek-v4.1-flash`, or a Forge id such as `claude-opus-5-5`). Otherwise `FORGE_AGENT_MODEL`, else the model `forge login` saved, else `deepseek/deepseek-v4.1-flash` (D1695). |
| `forge login` | Asks for the OpenRouter API key, then the model (Enter keeps the default), then the framework workflows are built with (`typescript`, `python`, `n8n`, `crewai`, `langgraph` or `agent-sdk`; Enter keeps `typescript`). The key is saved in `.forge/credentials.json`, the model and the framework in `.forge/config.json` (ADR 0008, D1695, D1696, feature 011). Every phase agent uses that model too. The framework is fixed after the first login (feature 012): a later login does not ask it again. `/login` inside the session works the same way, with the key in a masked box. |

The phase and scripting commands (`forge intake`, `forge research`, … `forge new`, `forge resume`) are not part of
the user-facing CLI (D1697). Only harness-started processes register them, through `FORGE_INTERNAL_COMMANDS=1`
(the scheduler's `runs start --scheduled` and a bench task's `exec` child); a user typing one gets an unknown-command
error (exit 2). The agent calls the phase services through its tools instead.

### The agent's tools

| Tool | Calls | Was |
|---|---|---|
| `project_status` | `ProjectService.Status`, and the last run when it was stopped before it started | `forge status` |
| `start_project` | init when missing, then `IntakeService.RunIntake` | `forge init`, `forge intake "<goal>"` |
| `show_intent`, `sign_intent` | `IntentService` | `forge intent`, `forge intent sign` |
| `run_research`, `decide_gaps` | facets, quote verifier, `GapService` | `forge research`, `forge gaps` |
| `run_design`, `show_spec`, `lint_spec`, `show_diagram` | `DesignService`, `SpecService`, `SpecLintService`, `SpecDiagramService` | `forge design`, `forge spec`, `forge lint`, `forge diagram` |
| `run_build` | `BuildService` | `forge build` |
| `check_secrets` | `SecretEnvFileService` (names only, never values) | the pipeline's secrets pause (006) |
| `run_verify` | `FixLoopService.VerifyUntilGreen` | `forge verify` |
| `run_simulation` | `SimulationService` (default window 7d, faults on) | `forge simulate --window 2d --faults` |
| `collect_acceptance` | `AcceptanceService` | `forge accept` |
| `render_report` | `ReportRenderService` | `forge report` |
| `read_project_file` | reads one file in the project; never `.env`, `.env.*` (except `.env.example`), `credentials.json`, paths outside the project or links to them. Filled `.env` values in files under `.forge/` are shown as `[REDACTED]` (`grep_project` too) | — |
| `ask_user` | the question panel; an answer that holds a key is not returned to the model | — |

What a tool hands back to the model:

- `run_design`, `run_build`, `run_verify`, `run_simulation` and `lint_spec` return short DTOs with the verdict, status or
  pick first. `show_spec` returns the whole spec, because `repair_spec` needs its blocks and settings.
- A failed stage gives `error: <text>`, then the line `--- what the failed step returned ---`, then the short result it
  still has. A failed simulation names up to five failed checks. The text before that line holds no run id and no report
  path, so the same failure has the same text.
- A result or an error is cut at 12,000 bytes. The notice names the file with the full result, when there is one.
- An argument the tool does not have is refused before anything runs, unless it is null, false or empty.
- `ToolResult.ExitCode` and `ErrorCode` carry the codes of the error. A verify the repair loop gave up on is a normal
  result (`IsError` false) with exit code 7.
- An answer that holds a key is never saved in `.forge/config.json` or `.forge/answers.json`, nor is the answer to an
  `ask_user` or stage question about a credential. An interview answer that holds a key is refused
  at once: the question comes back with the reason, at most three times, and then the stage ends with an error. The key
  reaches neither `.forge/intent.yaml` nor the event log.
- An `ask_user` answer that holds a key is not returned to the model either: the result is a fixed text that names
  `.env`. An answer with a key that an older Forge saved is not reused; the person is asked again.
- Arguments that are not valid JSON are kept in the conversation as `{}`, so the next call does not send them again.
  The tool still gets the original text and reports what is wrong with it.
- A prompt that holds a key or a password is refused before it is sent. The error names `.env`.

### Keys and slash commands

`enter` send · `ctrl+j` / `alt+enter` new line · `esc` interrupt the turn · `↑`/`↓` earlier prompts, and back to the
unsent text · `ctrl+c` clear the box, or twice to leave. The prompt box shows up to 8 rows of its text.

`/help`, `/login`, `/model [id]`, `/effort [low|medium|high|off]`, `/tools`, `/cost`, `/logs` (where the log file and
the run folders are), `/memory` and `/compact` (feature 010), `/clear`, `/resume` (go on with an earlier chat), `/exit`. `/model` changes only the chat;
`/models [job] [id]` sets the models of design, build and review.

The status line and the footer show the cost of the chat and of the phases this conversation ran, as one total. It says
"(estimate)" or "+ unknown" when a part of it is one. `/cost` prints the chat, each phase, the total and the Codex calls
on lines of their own. `/clear` starts all of them again. The build cost of the project also holds the calls of the chat.

A long answer is printed while it streams: each finished paragraph goes to the scrollback, and only the rest stays live. A
paragraph that is higher than the terminal, such as a long list, moves up line by line.

Questions a tool asks (the intake interview, signing the intent, gap decisions, picking a design, acceptance) open
a panel in place of the prompt box: arrows or `1`–`9` pick, `space` ticks a multi-choice, `enter` answers, `esc`
interrupts. A question that does not fit the terminal is printed whole above the panel, and the panel then shows its
first line and the choices around the cursor. A question that opens less than a second after a key went into the prompt
box ignores keys for its first second, so a key meant for the box does not answer it.

### Saved chats

Forge saves each chat in `.forge/chats/<session id>.json` while it runs, so a crash or a closed terminal loses at most the step
that was running (ADR 0009, amendment 2026-12-23).

- `forge --continue` goes on with the newest chat, and `/resume` lists the newest ten with their first prompt, time and number of
  messages. The screen shows the last prompt and the start of its answer. A plain `forge` starts a new chat, and leaving a
  saved chat prints one line with both ways back: `--continue` for the newest chat, `/resume` for the others.
- The chat keeps its model, effort and cost. `--model` wins over the saved model. The memory in the system prompt is the one
  of today. In `forge -p --json`, `cost.chat` is still the cost of that run alone.
- A tool that ran when Forge was killed has the result "unknown: Forge stopped before this tool ended", which sends the agent to
  `project_status`. What the phases cost during a turn is saved when that turn ends, so a kill loses it in the `/cost` of the
  chat; the build cost of the project still has it.
- The values of `.env`, the saved API key and everything that looks like a key are hidden in the file. The agent gets the
  hidden text too after going on.
- One window at a time has a chat open; a second one gets `ErrChatInUse`.
- Forge keeps the newest 20 chats. A file it cannot read is skipped with a line in the log and stays.

## Files

- `internal/services/agent/chat_service.go`, `chat_service_guards.go`, `chat_secrets.go` — the saved chats and how their secrets are hidden; `internal/repositories/agentrepositories/chat_repository.go`, `internal/models/agentmodels/chat.go`, `internal/mappers/agentmappers/chat_mapper.go` — their file.
- `internal/services/agent/` — `agent_service.go` (the turn loop), `agent_service_guards.go`, `agent_toolbox.go`, `agent_tools.go`, `agent_tool_facts.go` (the stage and the report path of a tool call, for `forge -p`).
- `internal/adapters/openrouteradapters/chat_client.go`, `chat_response_builder.go`, `chat_errors.go`, `chat_cache_marks.go` — streaming chat with tools and reasoning, and its errors.
- `internal/cli/agentcommands/` — the screen: `session_command.go` (bare `forge`, `-p`), `print_session_result.go` (exit code and JSON of `-p`), `session_model.go`, `session_keys.go`, `session_prompt_box.go`, `session_word_keys.go`, `session_view.go`, `session_render.go`, `session_question.go`, `session_logs.go`, `session_saved_chat.go` (`--continue`, `/resume`, the line at the end), `session_bridge.go`, `session_styles.go`.
- `internal/commands/` — every slash command in its own file (`help_command.go`, `login_command.go`, `model_command.go`, `effort_command.go`, `tools_command.go`, `cost_command.go`, `memory_command.go`, `compact_command.go`, `logs_command.go`, `clear_command.go`, `resume_command.go`, `exit_command.go`) plus the `commands.Command` registry and `/help` text in `command.go`.
- `internal/services/shared/observed_event_log_service.go` — lets the screen see the events of the phases' own agents.
- `internal/apperrors/agenterrors/agent_errors.go`, `tool_errors.go`, `internal/config/agent_config.go`, `internal/assets/agent/system_prompt.md`.
- Wiring: `internal/app/app.go` (`App.AgentService`, `App.EventObserver`, `NewAppWithLogWriter`), `internal/cli/root_command.go` (only `login` for users; phase commands only with `FORGE_INTERNAL_COMMANDS=1`), `internal/config/internal_commands_config.go`, `internal/cli/execute.go` (session log file).

## Errors

| Error | Code | Exit |
|---|---|---|
| `ErrCallingModel` (with the provider's reason, and advice for 401, 402, 404 and 429) | `agent_model_call_failed` | 9 |
| `ErrAgentAnswerIncomplete` (the answer was cut or empty twice in one turn) | `agent_answer_incomplete` | 9 |
| `ErrAgentAnswerStopped` (finish reason `content_filter`, `error` or `network_error`) | `agent_answer_stopped` | 9 |
| `ErrConversationTooLong` (the model refused the conversation as too long, also after Forge shortened it) | `agent_conversation_too_long` | 9 |
| `ErrTooManyAgentSteps` (25 model calls in one turn, and nobody to ask "Continue?") | `agent_too_many_steps` | 7 |
| `ErrAgentTurnCancelled` (Esc / Ctrl-C) | `agent_turn_cancelled` | 10 |
| `ErrNoSavedChat` (`--continue` without a saved chat) | `agent_no_saved_chat` | 3 |
| `ErrChatInUse` (another Forge window has the chat open) | `agent_chat_in_use` | 4 |
| `ErrLoadingChat` (the saved chats cannot be read or locked) | `agent_chat_load_failed` | 1 |
| `ErrUnknownAgentTool`, `ErrInvalidToolArguments`, `ErrUnknownToolArgument`, `ErrInvalidSpecChange`, `ErrProjectFileRefused` | returned to the model as a tool error | 2 |
| `ErrStageFailed` | the code of the stage's own error | the exit code of the stage's own error |

## How a model call can end (feature 013)

- **A cut answer** (`length`) with tool calls: no tool runs, and every call gets the result "not run … send this call
  again, shorter". A cut text, or an empty answer: Forge asks the model to go on, once per turn.
- **A failure of a moment** (408, 429, 5xx except 501, also inside the stream; a stream that breaks, ends early or
  is silent for 300 seconds; a connection that is refused, reset or not found, HTTP/2 included) is tried again after 1, 3
  and 10 seconds, when nothing or only reasoning arrived. After reasoning Forge first says that the connection was lost
  and that it asks again. Once answer text or a piece of a tool call arrived, the turn ends with the error. A longer `Retry-After` wins; above 60 seconds Forge does not wait and says when to come back.
  The summary, `/compact` and the reflection use the same retries.
- **A conversation that is too long** (413, or 400 with a known phrase; never 429): Forge remembers a smaller window for
  that model, runs the lossless compaction steps and a summary, and asks once more, once per turn. The second refusal is
  an error that says to type "continue" in the chat (or run `forge -p` again with `--continue`), or to pick a model with a larger window.
  It does not name `/compact`: the turn that just failed can only be summarized after a new prompt.
- **Esc, or an answer that fails after some text** (a broken stream, finish reason `error` or `network_error`): the text the
  person saw stays in the conversation with a note that it stopped there. The text of a `content_filter` answer is left out,
  so the next call does not send it again. Esc at the "Continue?" question counts as an interruption too.
  Reasoning and half tool calls are never kept. A tool that Esc ended has the result "stopped: the person pressed Esc
  while this ran; finished parts are saved" instead of its own error.
- **Cost.** Every call that got an answer counts in `/cost`, also a retry, a stopped call and a failed one. When
  OpenRouter sent no cost for it, the session's cost is marked as unknown. A refused call counts nothing.
- **Prompt cache.** For `anthropic/` models a conversation request marks the system message, the last tool and the last
  message with `cache_control`. A summary or a reflection has no marks.

## What the chat writes to the event log

- `model_call` for every call of the chat model, with OpenRouter's `generation_id`.
- `chat_tool` for every tool call, also a refused one: session id, turn, tool, arguments, `is_error`, the error text (at
  most 2,000 characters), the length of the result and the time. Secrets are removed first. A good result is not stored,
  because the saved chat has it.
- `waiting_for_user` with the id `agent.prompt` for the time at the empty prompt. It is sent when work goes on: at the next
  prompt, at `/compact` and before the reflection.

## Limits

- A saved chat belongs to one folder and one computer: git ignores it. Since feature 010 the conversation is compacted before it outgrows the context, and leaving or `/clear` first saves what the session taught Forge to memory (D1693 (a) is resolved there).
- The model decides the order of the tools. The phase gates still refuse a phase that may not run yet, and the agent reads that refusal.
- `forge deploy` is not an agent tool and has no user-facing command since D1697; deployment is outside the agent session.
