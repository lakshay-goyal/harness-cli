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
| `forge -p "<prompt>"` | Runs one turn without the screen and prints plain lines (for scripts). Questions are read from stdin. |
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
| `ask_user` | the question panel | — |

### Keys and slash commands

`enter` send · `ctrl+j` / `alt+enter` new line · `esc` interrupt the turn · `↑`/`↓` earlier prompts ·
`ctrl+c` clear the box, or twice to leave. `/help`, `/login`, `/model [id]`, `/effort [low|medium|high|off]`,
`/tools`, `/cost`, `/memory` and `/compact` (feature 010), `/clear`, `/exit`.

Questions a tool asks (the intake interview, signing the intent, gap decisions, picking a design, acceptance) open
a panel in place of the prompt box: arrows or `1`–`9` pick, `space` ticks a multi-choice, `enter` answers, `esc`
interrupts.

## Files

- `internal/services/agent/` — `agent_service.go` (the turn loop), `agent_service_guards.go`, `agent_toolbox.go`, `agent_tools.go`.
- `internal/adapters/openrouteradapters/chat_client.go`, `chat_response_builder.go` — streaming chat with tools and reasoning.
- `internal/cli/agentcommands/` — the screen: `session_command.go` (bare `forge`, `-p`), `session_model.go`, `session_keys.go`, `session_view.go`, `session_render.go`, `session_question.go`, `session_bridge.go`, `session_styles.go`.
- `internal/commands/` — every slash command in its own file (`help_command.go`, `login_command.go`, `model_command.go`, `effort_command.go`, `tools_command.go`, `cost_command.go`, `memory_command.go`, `compact_command.go`, `clear_command.go`, `exit_command.go`) plus the `commands.Command` registry and `/help` text in `command.go`.
- `internal/services/shared/observed_event_log_service.go` — lets the screen see the events of the phases' own agents.
- `internal/apperrors/agenterrors/agent_errors.go`, `internal/config/agent_config.go`, `internal/assets/agent/system_prompt.md`.
- Wiring: `internal/app/app.go` (`App.AgentService`, `App.EventObserver`, `NewAppWithLogWriter`), `internal/cli/root_command.go` (only `login` for users; phase commands only with `FORGE_INTERNAL_COMMANDS=1`), `internal/config/internal_commands_config.go`, `internal/cli/execute.go` (session log file).

## Errors

| Error | Code | Exit |
|---|---|---|
| `ErrCallingModel` | `agent_model_call_failed` | 9 |
| `ErrTooManyAgentSteps` (80 model calls in one turn) | `agent_too_many_steps` | 7 |
| `ErrAgentTurnCancelled` (Esc / Ctrl-C) | `agent_turn_cancelled` | 10 |
| `ErrUnknownAgentTool`, `ErrInvalidToolArguments`, `ErrProjectFileRefused` | returned to the model as a tool error | 2 |

## Limits

- The conversation lives in memory. Quitting or `/clear` loses the chat, not the project; a new session starts from `project_status`. Since feature 010 the conversation is compacted before it outgrows the context, and leaving or `/clear` first saves what the session taught Forge to memory (D1693 (a) is resolved there).
- The model decides the order of the tools. The phase gates still refuse a phase that may not run yet, and the agent reads that refusal.
- `forge deploy` is not an agent tool and has no user-facing command since D1697; deployment is outside the agent session.
