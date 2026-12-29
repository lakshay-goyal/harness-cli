# 010 · Agent memory and context engineering

> Status: **done** · Built as one owner change (no spec waves) · Decisions: [`decisions.md`](decisions.md)

## What it does

Before this change the forge agent (feature 007) started every session from the same fixed system prompt. It
remembered nothing between sessions except interview answers (`.forge/answers.json`, feature 008). It could only
read whole files, so the one way to learn about the project was to load files into the context. The conversation
also grew until it reached the model's limit. Now:

- **Memory.** The agent keeps long-term memory in a global scope and a project scope, and Forge loads that memory
  into every new session as short bullets.
- **Context engineering.** The agent searches before it reads (`grep_project`, `list_project_files`) and reads
  files in line windows. Forge keeps the conversation inside the context window by clearing old tool results first,
  then summarizing older messages if that is not enough.

## Memory layout

The memory types follow CoALA: semantic, procedural and episodic memory. The layout follows the "short index loaded
up front, details on demand" pattern of Claude Code, Codex AGENTS.md and Letta core memory.

```
~/.forge/memory/            global (FORGE_HOME overrides ~/.forge)       loaded every session
  facts.md                  semantic:   the person's preferences and facts, true in every project
  procedures.md             procedural: how the person likes things done
<project>/.forge/memory/    project
  facts.md                  semantic:   decisions, conventions, accounts, constraints of this project
  procedures.md             procedural: ways of doing things that worked in this project
  episodes.jsonl            episodic:   one line per turn and one per session end, written by Forge itself;
                                        newest 6 loaded, the rest via grep_project; git-ignored
<project>/.forge/context/   moved tool results (lossless compaction), git-ignored, newest 500 kept
<project>/.forge/chats/     saved chats (feature 007), git-ignored, newest 20 kept
<project>/FORGE.md          project index (feature 004), loaded into the session too (cut to 6000 characters)
```

`facts.md` and `procedures.md` are Markdown that a person can edit by hand. Each entry is one line:

```markdown
# Facts

<!-- Forge memory. One entry per line: "- **name**: description". Forge loads this file at the start of every session. -->

- **prefers-typescript**: wants every workflow written in TypeScript, never Python
- **timezone**: Asia/Kolkata
```

Lines that are not entries, such as a plain bullet or a sentence, are kept when Forge rewrites the file. Forge loads
them too: they follow the entries as plain bullets in the session, in the reflection and in `/memory`, each cut to 300
characters. Of one file Forge loads the first 4,000 characters of such lines, and a last bullet says how many lines were
left out, so a long file never pushes out the memory loaded after it. Also left out are headings, HTML comments and
lines the secret scanner flags. `/memory forget` and the model can
only change entries; a line written by hand is changed by hand.

Forge adds `memory/episodes.jsonl` to `.forge/.gitignore` before it writes the first episode, because the log holds the
start of every prompt and answer. `facts.md` and `procedures.md` stay in git, so a team can share and review them. An
ignore line does not change what git already tracks: when an older project has the log in git, it stays tracked until
someone runs `git rm --cached .forge/memory/episodes.jsonl`.

An episode line looks like this:

```json
{"time":"2026-12-13T09:00:00Z","session_id":"20261213T090000.000Z","kind":"turn","prompt":"remember it should run every hour","tools_used":["remember"],"outcome":"Saved: it runs every hour."}
```

When a long conversation is compacted, Forge writes a `"kind":"summary"` episode with the summary. The
end-of-session reflection writes a `"kind":"session_end"` episode with what was done and what is still open.

## What changed

| Where | What changed |
|---|---|
| Session start | `NewSession` appends the memory block (`MemoryService.SessionContext`) to the system prompt. The block holds global facts, global procedures, project facts, project procedures, the 6 newest episodes and FORGE.md, all as bullets. It is capped at 24,000 characters. A memory file that cannot be read is logged and shown as "(could not be read)", so it never stops a session. `/clear` starts a new session, so it reloads memory. A chat that goes on (`forge --continue`, `/resume`) gets a new system prompt with today's memory too, and its older notes about memory changes are left out. |
| Tools `remember`, `forget_memory` | `remember(scope, kind, name, description)` saves an entry. An entry with the same name (any letter case) is replaced, so updates never create duplicates. Limits: name ≤ 80 characters without `**`, description ≤ 300 characters, one line each with no control characters (no tabs, no escape sequences), at most 60 entries per file (`ErrMemoryFull`). Text that the secret scanner flags is refused (`ErrMemoryHoldsSecret`). Global scope without a known home folder returns `ErrMemoryUnavailable`, which points to project memory instead. |
| Episodes | After every turn, `RunTurn` saves one episode: the prompt, the tools used and the final answer, or `stopped: <error>`. Text is shortened by kind: 240 characters for a turn, 800 for a session end, 2,000 for a compaction summary (a new session starts with its first 800). Secrets are left out before the text is shortened, so a cut never leaves a piece of a key. The log keeps the newest 300 episodes. A prompt or outcome that the secret scanner flags is replaced with "(left out: it looked like it held a secret)", so a key pasted into the chat is never stored or replayed. A failed write is logged and never fails the turn. |
| Tools `grep_project`, `list_project_files` | `grep_project` runs an RE2 search over the project and prints `path:line: text`. It accepts a path, a glob, `ignore_case` and `max_results` (default 50, max 200). Of a long line it shows about 200 characters around the match, with "…" on each side that was cut. `list_project_files` lists files and folders with a path, a glob and `max_depth` (default 3, max 8): top folders first, at most 200 entries, with a note when folders were too deep to be listed. **Globs** (one matcher, `agent_file_patterns.go`): a glob with a `/` matches the path below the searched folder, any other glob matches the file name; `**`, `*`, `?`, `[a-z]`, `[!a-z]` and `{a,b}` work, and a malformed glob is an error. A file named in `path` is never filtered by a glob. **Order:** both tools look at the person's files first and at `.forge/` last, so Forge's records never use up a limit first. `.forge/context/` (copies of earlier tool results) is left out unless `path` points to it. Both skip build and cache folders (`.git`, `node_modules`, `vendor`, `dist`, `build`, `.venv`, `venv`, `__pycache__`, `.next`, `.nuxt`, `.turbo`, `.cache`, `coverage`, `target`, `.terraform`, `.gradle`, `.idea`, `.pytest_cache`, `.mypy_cache`). They also skip secret files. `grep_project` skips binary files, and names (up to three) the files over 1 MiB that it did not search; a file named in `path` is searched up to its first 32 MiB, and refused with the reason when it is binary or cannot be read. Secret files are `.env*` except `.env.example`, `.envrc`, `credentials`, `credentials.json`, `secrets.json/yaml/yml`, `.netrc`, `.npmrc`, `.pypirc`, `.git-credentials`, SSH private keys, `terraform.tfvars/tfstate`, and files ending in `.pem`, `.key`, `.p12`, `.pfx`, `.jks` or `.keystore`. `read_project_file` refuses the same files. One grep opens at most 5000 files, and one walk of either tool looks at no more than 50,000 files and folders; the result says when a limit was reached. Matches and entries stop early enough that these notes always fit under the 12,000-byte cap on a tool result, and the note counts what was really shown. `.env` values in Forge's own records are hidden in the whole text before a line is matched or cut. Both use the same path and symlink guards as `read_project_file`. |
| Tool `read_project_file` | New `offset` (first line) and `limit` (default 400, max 2000) arguments. A small file is returned whole, as before. A large file, or any call that passes offset or limit, returns a window with a header such as `lines 120-180 of 950`. Up to 32 MiB of a file are read; of a longer file the result says how many lines that part has. A line too long for one result is cut between two characters, and a note gives its full length, points to `grep_project` and names the next offset. A binary file (a NUL byte in its first 8,000 bytes) is refused. |
| Context management | Before every model call, `manageContext` estimates the context used: the provider's last `prompt_tokens`, or characters ÷ 4, whichever is larger. **Above 50% of the window** it compacts tool results, but below 75% only when that frees at least 10% of the window: a changed old message makes the provider read everything after it again without its prompt cache. At 75% or more these steps always run, so they always come before a summary. They run **lossless steps first**: (1) *tidy*: remove terminal escape codes and other control characters from every tool result (a lone carriage return, as in a progress bar, becomes a line break), and trailing spaces and runs of blank lines from results that are not file content (`read_project_file` and `grep_project` keep their spacing, so they still match the file line for line); (2) *deduplicate*: an older tool result identical to a later one (200+ characters) becomes "[identical to a later result: … call <id> …]", and the newest copy stays; (3) *move*: every result over 800 characters, except the 4 newest and the results of memory tools, is saved to `.forge/context/<save time>-<session id>-<call id>.txt` and replaced by a "[moved out of the conversation …]" pointer with the path and its first 3 lines (each cut to 120 characters), which is always shorter than the result. The agent can read the file again with `read_project_file`, or with `grep_project` when it passes that path (the pointer says so), so nothing is lost. Then the **lossy steps**: (4) *clear*: a result that could not be moved (it looks like it holds a secret, or the file could not be written) is replaced by a "[cleared to save context …]" note. The tool message itself always stays, because the chat API needs one result per call. (5) *summarize*: **if the context is still above 75%**, one model call with no tools (`internal/assets/agent/compaction_prompt.md`) summarizes the older messages. The summary replaces them as one user message, and the recent 30% of the window is kept as it is. The cut never falls between a tool call and its result, and never after the person's latest message, so their current request is kept word for word. The summarizer gets the messages as a transcript: tool results, tool arguments and answers cut to 3,000 characters each, user messages (an earlier summary is one) cut to 40,000, and every line of content indented, so only Forge starts a line with a role and text in a file cannot pass for a message from the person. Before the messages are replaced, every big result in them is moved to a file, the newest four included, and Forge ends the summary with a "Saved tool results" list: tool name and path, the newest 20, with the list of an earlier summary carried over. A result that looks like it holds a secret is neither saved nor listed. Forge tries at most one summary per turn. It makes none when the older messages are an earlier summary followed by less than 10% of the window: that would cost a model call and free almost nothing (`/compact` still does it). A failed summary, also one that stopped at the model's length limit or that the provider stopped (finish reason `content_filter`, `error` or `network_error`), is logged, leaves the messages as they are, and the turn carries on. When the messages do not fit in the summary call either, the middle of the transcript is left out. **When the provider refuses a conversation as too long**, Forge lowers that model's window to 75% of the refused size for the rest of the process, shortens the conversation and asks once more. |
| `/compact` command | Compacts the conversation on demand (`AgentService.CompactSession`). `/compact` runs every lossless step, then summarizes everything except the newest 10% of the window (the latest request is never summarized). `/compact <focus>` adds "keep the following in the most detail: <focus>" to the summary request (one line, at most 500 characters; a focus that looks like it holds a secret is refused). `/compact lossless` runs only the lossless steps (plus clearing what cannot be moved): no model call, and it works without login. The screen shows the spinner (Esc stops the summary call) and then reports: `Context: ~45.0k → ~3.0k tokens`, a lossless line (characters tidied, duplicates kept once, results moved) and a lossy line (results cleared, messages summarized). Token counts are estimates (characters ÷ 4). A conversation with nothing but the system prompt, or only an earlier summary, says "Nothing to compact yet." A failed summary (`ErrCompactionFailed`) keeps the lossless steps, which lose nothing. The summary's tokens count in `/cost`. |
| End-of-session reflection | `AgentService.ReflectOnSession` makes one model call with no tools (`internal/assets/agent/reflection_prompt.md`). The call gets the current memory (every section, so it updates instead of duplicating) and the conversation. The conversation has the same transcript form as for a summary. When it is longer than 50% of the context window, its oldest part is left out. The model answers with JSON: `session_summary` plus up to 8 `memory_operations` (`remember` or `forget`, with scope, kind, name, description). Each change is first checked (`MemoryService.CheckRemember`: input, scope, no secret; `Validate` for a forget). A change memory would refuse is listed with its reason and is never shown for approval. Its refusal line names only its action, scope and kind, never the proposed name or description, so a proposed secret never reaches the screen. A change that is not readable JSON is refused alone. Changes over the limit of 8 are reported as left out. Text before or after the JSON object is ignored. **The person then approves the rest** through the same question panel tools use: one yes/no question for a single change; for several, one question that lists them all with "Save all of them" (recommended), "Choose one by one" (a yes/no question per change) and "Save none". Only approved changes are saved, through `Remember` / `Forget`; declined ones are counted. Esc on an approval question cancels the reflection and saves nothing. `FORGE_AGENT_REFLECTION=auto` skips the questions and saves every accepted change. The summary is saved as a `session_end` episode, also when every change was declined. Reflection is skipped, with no model call, when no prompt was sent since the last reflection (`Session.TurnCount` vs `ReflectedTurnCount`). A failed call (`ErrReflectionFailed`) or an answer that is not the JSON asked for (`ErrReflectionUnreadable`) changes nothing and is reported. Its tokens count in `/cost`. |
| When reflection runs | On the interactive screen: on `/exit`, `/quit`, Ctrl-D and Ctrl-C twice, and on `/clear`, if the person is logged in and sent a prompt since the last reflection. The screen shows "Reviewing this conversation for memory changes… (esc to skip)" with the spinner, then the approval question, then one line such as "Memory: 2 saved, 0 updated, 1 forgotten, 1 declined. See /memory." plus one line per refused change. Then it quits or starts the new conversation. Esc or Ctrl-C, during the call or on an approval question, skips the reflection and still quits or clears. Leaving during a running turn cancels the turn and quits without a reflection. `FORGE_AGENT_REFLECTION=off` turns this off. `forge -p` never reflects (one prompt, scripts). |
| `/memory` command | `/memory` (or `/memory show`) lists the memory folders, the four memory files with their entries and the newest episodes. `/memory remember <global\|project> <fact\|procedure> <name>: <description>` saves or updates an entry. `/memory forget <global\|project> <fact\|procedure> <name>` deletes one. Both also add one note to the running conversation, so the model follows the change at once; the system prompt stays as it is, which keeps the provider's prompt cache valid. `/memory reflect` runs the reflection now, with the same approval step, even when reflection on exit is off; each change it makes also adds such a note. All of them go through `MemoryService`, so a secret, a bad scope or a missing entry is refused with the typed error. The scrollback shows `/memory remember` only up to the kind (`/memory remember global fact …`), so a key typed by mistake is never kept on screen, as with `/login`. Every `/memory` and reflection line is drawn without control characters. Without a memory service the screen says "Memory is off in this session." |
| System prompt | New sections "Finding things in the project (context)" and "Memory": search before reading, never load the whole project, read in windows, when to `remember` (remember / always / never / prefer, corrections, procedures that worked), global vs project scope, update instead of duplicating, and never save secrets or interview answers. |

## Settings

| Variable | Default | Meaning |
|---|---|---|
| `FORGE_HOME` | `~/.forge` | Folder of global memory (`<FORGE_HOME>/memory`) and of the model price list (`<FORGE_HOME>/cache/model_prices.json`, feature 012). If the home folder is unknown, global memory is off. |
| `FORGE_AGENT_CONTEXT_TOKENS` | `128000` | The largest context window Forge uses. Forge takes the smaller of this and the model's own window from the price list, and never more than 400,000 tokens. A value below 8000, or one that is not a number, falls back to the default. |
| `FORGE_AGENT_REFLECTION` | `ask` | `ask`: the reflection runs when the session ends or `/clear` runs, and the person approves its changes. `auto`: it saves them without asking. Only use `auto` on projects you trust: the reflection reads tool results (project files, grep output), so text planted in a project could end up in memory that every later session loads. `off`: it does not run (`/memory reflect` still works, and asks). Any other value means `ask`. |

## Code

- `internal/models/agentmodels/memory.go`: scopes, kinds, entries, notes, episodes
- `internal/repositories/agentrepositories/memory_repository.go`: Markdown and JSONL reading and writing
- `internal/requests/memory_requests.go`, `internal/validators` (`RequireSingleLine`)
- `internal/services/agent/memory_service.go` + `memory_service_guards.go`: remember, forget, session block, episodes
- `internal/services/agent/agent_memory_tools.go`, `agent_file_tools.go`: the new tools; `agent_file_patterns.go`: the globs of the file tools
- `internal/services/agent/agent_context.go`: when to compact, clearing and summarizing
- `internal/services/agent/agent_compaction.go` + `agent_compaction_offload.go`: `/compact` and the lossless steps (tidy, deduplicate, move to files)
- `internal/repositories/agentrepositories/context_repository.go`: `.forge/context/` files; `sharedrepositories/forge_gitignore.go` keeps them out of git
- `internal/commands/compact_command.go`: the `/compact` command
- `internal/services/agent/agent_reflection.go` + `internal/assets/agent/reflection_prompt.md`: the end-of-session reflection
- `internal/commands/memory_command.go`: `/memory`; `internal/cli/agentcommands/session_memory.go`: running the reflection on exit and `/clear`
- `internal/apperrors/agenterrors/memory_errors.go`, `internal/config/memory_config.go`, wiring in `internal/app/app.go`

## Known limits

- `remember` reads, changes and rewrites the whole file. Two sessions that run in the same project and save at the
  same moment can lose one of the saves. Writes are atomic, so the file is never corrupted.
- Lines a person writes by hand that are not entries are kept, but they move below the entries when Forge rewrites
  the file. A line that only looks like it holds a secret (`token: something-long`) is left out too; `/memory` shows
  what Forge loads.
- The reflection reads the conversation, which can quote text from tools and project files. Its prompt says to
  count only the person's own requests and corrections, the transcript marks which lines are the person's, and every
  change still passes the secret and size checks. A compaction summary reads the same text and has no approval step.
  Review `/memory` now and then.
- Once the person approves changes, they are saved even if Esc is pressed right after. The saves are local file
  writes that take milliseconds.
- If the reflection call fails (provider down, unreadable answer), `/exit` and `/clear` still go ahead after
  showing the error, so a broken provider never traps the person in the session. Use `/memory reflect` before
  leaving to retry. The per-turn episodes are saved either way.
- A model saved by `/login` while a turn or reflection runs is switched to when that work ends.
- Reflection runs only on the interactive screen, and only when the person leaves through Forge. Closing the
  terminal window or killing the process skips it. The per-turn episodes are already saved by then. After `forge --continue`, leaving reflects on the whole chat.
- Moved tool results stay on disk in `.forge/context/` (git-ignored through `.forge/.gitignore`). Forge keeps the
  newest 500 files and deletes the oldest saved first, never a file of the session doing the trimming or of a saved chat
  (feature 007), because their pointers still lead to it. So there can be more than 500 files. When a file is missing all
  the same, the agent runs the tool again. They are copies of tool output the agent already saw. A result that looks
  like it holds a secret is never written; it is cleared instead.
- A deduplicated result points at the newest copy. When that copy is later moved, its note gives the file; when it
  is cleared, both are gone, as they would have been without deduplication.
- Deduplication only matches identical results. Two reads of a file that changed in between are both kept.
- Memory is loaded into the system prompt marked as data that never overrides the instructions. A cloned project's
  `.forge/memory` is still text the model reads, so review it like any other file in the repository.

## Not done (possible follow-ups)

- Editing a proposed change's text in the approval step. Today the person approves or declines it as proposed, and
  can save their own wording with `/memory remember`.
