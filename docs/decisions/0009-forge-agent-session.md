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
  tool calls, with one exception: when Forge gives a repeated tool call id a new one, a reasoning block that names the
  old id gets the new id too (feature 013, D1981); when a provider refuses them (HTTP 400 naming reasoning), the turn retries once with reasoning off.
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
- The event log gets one `chat_tool` event per tool call: redacted arguments and error text, never a good result (feature 013).
- A session's conversation is kept in memory only. Quitting loses the chat, not the project: every phase saved its
  results under `.forge/`, and the agent's first `project_status` call picks the project up again.
  **Replaced on 2026-12-23** by the amendment "chats are saved" below.

## Amendment 2026-12-23 (feature 013, HE-1, HE-2, HE-5: a script can trust `forge -p`)
- **`forge -p -`** reads the whole prompt from stdin.
- **`--answers <file>`** takes the answers to questions from an answer file; then no person answers, so Forge never signs a
  contract again for another framework by itself. An entry that no question asks for has no effect and is named on stderr.
  `--answers -` reads one answer per line from stdin. Without the flag nothing changed: questions are read from stdin.
  `-p -` together with `--answers -` exits 2.
- **`--json`** prints one JSON object on stdout at the end (`status`, `exit_code`, `answer`, `question`, `phases`, `cost`,
  `report_path`), also when the turn or the setup check fails. Every other line goes to stderr. A usage error (exit 2 for
  wrong flags) prints no JSON. Without the flag the output is the plain lines above.
  `exit_code` is the exit code of the process, except when only closing the AI helper process fails after a good run: the
  JSON is printed before that, so it says 0 and the process exits 1.
- **The exit code** says how the work ended, not only how the turn ended. The rules are in
  `docs/architecture/errors-and-validation.md`.

## Amendment 2026-12-23 (feature 013, SE-2: chats are saved)
This replaces the consequence "A session's conversation is kept in memory only". A crash, a closed terminal or a restart lost
everything the person and the agent had agreed on but not yet put into a phase, and the person had to pay for it again.
- **File.** Each chat is one file, `.forge/chats/<session id>.json`: mode 0600, ignored by git, replaced as a whole. The system
  prompt is not in it. Forge saves when the prompt is added (before the model call), after each answer, each tool result and
  each compaction, and at the end of the turn. A failed save is logged once and never stops the turn. A chat file does not
  make a folder a project.
- **Secrets.** The values of `.env`, the saved API key and everything the secret scanner finds are hidden in a copy before it
  is written, also where a tool result holds a value the way JSON writes it (`\u0026` for `&`). Tool arguments stay valid
  JSON. An answer whose reasoning holds a secret is saved without its reasoning. When the
  values of `.env` cannot be read, nothing is saved.
- **Going on.** `forge --continue` (also with `-p`) opens the newest chat and `/resume` lists the newest ten. The chat gets a new
  system prompt with today's memory, and keeps its model (`--model` wins), effort and usage. A tool call without a result gets one
  that says that Forge stopped. Another window can have a newer chat, so the line on leaving names both ways back: `--continue`
  for the newest chat and `/resume` for the others. There is no new command (D1697), and a plain `forge` still starts a new chat.
- **One window per chat.** A lock on `<session id>.lock` is held while the chat is open. The chat file itself is replaced at
  every save, so it cannot hold the lock. `/clear`, `/resume` and leaving give the lock back; the system does it after a kill.
- **Limit.** The newest 20 chats are kept. An open chat, a damaged file and a file of a newer Forge are never deleted.
