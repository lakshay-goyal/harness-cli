# 0009 · `forge` is an agent session: Bubble Tea screen, OpenRouter chat with tools

- **Status:** accepted
- **Date:** 2026-12-12
- **Sources:** `docs/features/007-forge-agent-session/README.md` · owner request of 2026-12-12

## Context
Forge was a set of commands (`forge intake`, `forge research`, … `forge report`) the user ran in order, or
`forge new` / `forge resume` that ran them as a fixed workflow. The owner wants Forge to feel like the agent CLIs
they use (Claude Code, opencode, pi, codex): one `forge` command opens a chat session, the user describes the
automation, and an agent picks the pipeline's tools itself, shows its reasoning and every tool call live, stops
when it needs the user (a question, or credentials in `.env`) and continues when told to. Only `forge` and
`forge login` stay visible.

## Decision
- **One agent, tools over the phase services.** `internal/services/agent` holds `AgentService` (the turn loop) and
  a `Toolbox` with one tool per pipeline step (`start_project`, `run_research`, `run_design`, `lint_spec`,
  `run_build`, `check_secrets`, `run_verify`, `run_simulation`, `collect_acceptance`, `render_report`, …). Each
  tool calls the existing phase service, so the phase rules, gates and typed errors stay where they are. `agent` is
  the last phase: it may import every service phase and no phase may import it (depguard
  `agent-service-is-the-last-phase`).
- **The model** is called through OpenRouter's OpenAI-compatible `POST /api/v1/chat/completions` with streaming,
  `tools`, `reasoning: {effort}` and `usage: {include: true}` (`openrouteradapters.ChatClient`). The key is the one
  `forge login` saved (ADR 0008), read on every call, so `/login` inside a session works at once. The model is the
  one `forge login` saved next to the key, `deepseek/deepseek-v4.1-flash` by default (`--model`, `FORGE_AGENT_MODEL`
  and `/model` override it; feature 007 D1695); the base URL can be pointed at a test server with
  `FORGE_AGENT_API_BASE_URL`. `reasoning_details` are sent back unchanged so the model keeps its reasoning across
  tool calls; when a provider refuses them (HTTP 400 naming reasoning), the turn retries once with reasoning off.
- **Secrets stay out of chat.** The system prompt (`internal/assets/agent/system_prompt.md`) makes the agent call
  `check_secrets` before verify and simulate, stop and list the empty names and the `.env` path, and wait for
  "continue". `read_project_file` refuses `.env`, `.env.*` (except `.env.example`) and `credentials.json` in any
  letter case, paths outside the project, and symbolic links that lead to either.
- **The screen** is `internal/cli/agentcommands`, built on **Bubble Tea v1.3.10, Bubbles v0.21.0 and Lip Gloss
  v1.1.0** (`github.com/charmbracelet/...`). They are allowed in that package only (depguard
  `agent-screen-dependencies`). The screen is inline, not full-screen: finished blocks go to the terminal's own
  scrollback with `tea.Println`, one print at a time so they never swap places, and the live part (streaming
  reasoning, the running tool with its last progress lines, the spinner, the prompt box between two rules and the
  footer) is redrawn below it. Text from the model or a tool has control characters removed before it is drawn.
- **Bare `forge`:** on a terminal it opens the screen; `forge -p "<prompt>"` runs one turn and prints plain lines
  (for scripts and tests; questions are read from stdin); with neither it prints the help, as before. The
  completion command is off. **Amended 2026-12-14 (D1697):** the phase and scripting commands are no longer
  registered on a user process at all; only the bare agent session and `forge login` exist for users. The harness
  registers the internal commands only when it starts the binary itself with `FORGE_INTERNAL_COMMANDS=1` (the
  scheduler's `runs start --scheduled` and a bench task's `exec` child); the agent never calls the Cobra commands,
  it uses the phase services through its toolbox.
- **Logs:** while the screen runs, the logger writes to `<user cache dir>/forge/logs/session.log` (0600) instead of
  stderr, because a log line would draw over the screen (`app.NewAppWithLogWriter`).

### Concurrency (amends ADR 0005)
| place | goroutines | channels | sync |
|---|---|---|---|
| `internal/cli/agentcommands` | Bubble Tea's own; each agent turn and each `/login` check runs as a Bubble Tea command | one buffered (size 1) reply channel per question the agent asks; the turn's `ctx.Done()` | none |
| `shared.ObservedEventLogService` | none | none | `listenerMutex`, guarding the one listener |

The agent's turn goroutine talks to the screen only through `tea.Program.Send`. The screen's state is changed only
in `Update`. A question waits for its reply channel or the end of the turn, so Esc never leaves a goroutine stuck.

## Options considered
| Option | Good | Bad |
|---|---|---|
| keep the command list, add a `forge chat` | small change | the owner asked for one command and an agent, not a workflow |
| plain line output, no screen library | no new dependency | cannot redraw the streaming area, spinner or question panel like the agent CLIs do |
| full-screen (alt-screen) TUI | easy layout | loses the terminal's scrollback and copy/paste, unlike Claude Code and codex |
| **inline Bubble Tea screen + agent over the phase services** | looks and behaves like the agent CLIs; reuses every phase rule | three new dependencies (this ADR); the model decides the order, guided by the system prompt and the phase gates |
| Anthropic Messages API for the agent | same API as the sidecars | ADR 0008 routes all model calls through OpenRouter; its chat API is the one with tool calling for every model |

## Consequences
- The phase commands stay in the repository as internal command packages and keep their tests, but a user cannot run
  `forge new`, `forge resume`, `forge intake`, `forge build`, `forge verify` or any other phase command; typing one
  exits 2 as an unknown command. Harness-started processes reach them with the internal switch, and the agent reaches
  the same services through its tools.
- Forge needs network access to openrouter.ai for every agent turn.
- A session's conversation is kept in memory only. Quitting loses the chat, not the project: every phase saved its
  results under `.forge/`, and the agent's first `project_status` call picks the project up again.
