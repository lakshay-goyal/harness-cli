# 14 · Session persistence and resume

Topic: is the conversation saved, can a person continue after a crash or an exit, episode records, event logs, two Forge
processes in one project, half-written files, atomic writes. Vault group: `Failures/08-state`, `Concepts/08-state`.

Paths without a prefix are in harness-cli. `codex/`, `opencode/` and `pi/` are the three local clones; "vault" is
harness-learning. "Probe" means a small Go test I wrote in the scratchpad and ran with `go test -overlay`, so nothing was
added to the repo. Probes used a fake OpenRouter server on this computer; no paid model was called.

## In short

Forge saves the *project* well and the *conversation* not at all. Project files are written atomically, `state.json` is
changed under an operating-system lock, and the event log survives a half-written line. The worst problem is a real data
loss: after ten more chats, the run cleanup deletes the only copy of the research, the design variants and the data
handling record, although Forge still reads them (measured with the real binary). The chat itself lives only in memory by
a recorded decision (ADR 0009); if the process is killed during a turn, even the person's prompt is gone, and there is no
way to go on with an earlier chat, which all three other harnesses offer. Two Forge windows can also run the same paid
phase at the same time. A half-written claims file is a rarer case, but it blocks the project until someone edits the
file by hand.

## How Forge works today

**The conversation**

- `types.Session` holds the messages, model, effort and usage (`internal/types/services_agent.go:142-159`). It is created
  by `NewSession` (`internal/services/agent/agent_service.go:79-101`) and is never written to disk.
- After a turn *ends*, `RunTurn` saves one episode (`agent_service.go:137-141`): prompt and outcome cut to 240 characters
  each, and the tool names (`internal/services/agent/memory_service.go:26`, `:175-185`). 300 are kept (`:24`), and a new
  session loads the newest 6 (`:22`, `:155-160`).
- Leaving through `/exit` or Ctrl-D runs a reflection that saves a summary. It is skipped when a turn is running
  (`internal/cli/agentcommands/session_keys.go:105-114`) and with `forge -p`.
- `/clear` starts an empty session (`session_keys.go:285-291`). The flags are `-p` and `--model` only
  (`internal/cli/agentcommands/session_command.go:37-40`).
- Ctrl-C, SIGTERM and SIGHUP cancel the turn (`internal/cli/execute.go:46`), and the screen waits up to 5 seconds for it
  (`session_command.go:33`, `:97`). So a closed terminal window normally still saves the episode. SIGKILL, a crash or a
  power loss does not.

**The project**

- `state.json` holds the phases. A phase left "running" by a dead process can be started again and counts one more attempt
  (`internal/services/shared/phase_service.go:71-76`). `project_status` tells the agent, and the system prompt says to
  call it first in a new session (`internal/assets/agent/system_prompt.md:30-31`).
- Every process gets its own run id and its own `runs/<run-id>/` folder (`internal/app/app.go:244-249`). Research claims,
  gaps, facet progress, design variants, traceability and data handling live in that run's `work/` folder. A later run
  finds them by looking for the newest earlier run that has the file
  (`internal/repositories/sharedrepositories/forge_layout.go:311-359`).
- At the end of each process that wrote an event, `FinalizeRun` writes `summary.json` and cleans old runs
  (`internal/app/app.go:320-326`).

**Files**

- `WriteFile` writes a new temporary file and renames it (`internal/storage/local_file_store.go:53-74`). `AppendFile` cuts
  the file back when a write fails (`:154-176`, `:370-378`).
- `WithLock` holds `flock` on the `.forge` folder (`:251-268`). It waits 10 seconds, then gives `ErrProjectBusy`. Only
  changes of `state.json` use it (ADR 0005, amendment of 2026-12-17, `docs/decisions/0005-bounded-concurrency.md:77`).
- The event log repairs a half-written last line before it appends
  (`internal/repositories/sharedrepositories/event_repository.go:86-94`) and readers report it (`:230-263`).

## How the others do it

| Question | Forge | Codex | OpenCode (Go clone) | Pi |
|---|---|---|---|---|
| Conversation on disk | no, 240-character episodes | one JSONL file per thread | SQLite tables | one JSONL file per session |
| When the prompt is saved | when the turn ends | as items arrive | before the model call | at the first user message, before the answer |
| Continue an earlier chat | no | `codex resume`, `codex exec resume --last` | session list in the screen | `--continue`, `--resume`, `--session` |
| Tool call without a result on resume | not needed yet | adds an "aborted" result | not repaired in the code I read | adds "No result provided" |
| Two processes | lock around `state.json` only | one writer lock per thread | the database's own locking; busy check inside one process | a lock for settings and login files, none for sessions |
| Half-written last line | repaired in the event log only | newline added before an append | the database handles it | bad line skipped, newline added on load |
| Size limit of saved payloads | the chat is not saved | 64 KiB for command and MCP output | none found | none found |

Details:

- **Codex.** `open_log_file` and the resume path both make sure that the file ends with a newline before they append
  (`codex/codex-rs/rollout/src/recorder.rs:1921`, `:2290-2313`). A thread has one writer across processes: a second one
  gets "already has an active writer" (`codex/codex-rs/rollout/src/writer_lock.rs:52-118`). Resume by id or `--last` also
  works without a screen (`codex/codex-rs/exec/src/cli.rs:226-283`). Missing tool results become "aborted"
  (`codex/codex-rs/core/src/context_manager/normalize.rs:110-160`). Saved payloads have their own limits
  (`codex/codex-rs/rollout/src/policy.rs:19-27`).
- **OpenCode (Go).** The user message is saved before the loop starts (`opencode/internal/llm/agent/agent.go:269`,
  `:314-320`), an empty assistant message is saved before the stream (`:326`) and updated while text arrives (`:456-485`).
  SQLite runs in WAL mode (`opencode/internal/db/connect.go:44-50`). Sessions are picked in the screen
  (`opencode/internal/tui/tui.go:394-405`).
- **Pi.** The session file is created at the first user message, on purpose, so a killed first turn keeps the prompt
  (`pi/packages/coding-agent/src/core/session-manager.ts:1190-1200`). It loads line by line, skips bad lines and adds a
  missing newline (`:627-673`). A file that is not a session is refused, never overwritten (`:1050-1068`). Resume brings
  back the model and the thinking level (`pi/packages/coding-agent/src/core/sdk.ts:210-250`). Tool calls without a result
  get one (`pi/packages/ai/src/api/transform-messages.ts:174-199`).
- **Vault.** `session-lost-before-first-response`: the prompt "is the most expensive thing to lose".
  `turn-items-lost-on-abort`: never make saving wait for the turn to succeed. `torn-log-tail-fuses-next-entry`: repair the
  tail before the next append. `session-config-not-restored-on-resume`: save model and effort with the session.

## What Forge already does well

- The work of a finished phase survives anything that happens to the chat. Research saves each facet as it goes and
  finishes an interrupted append of claims (`internal/services/research/research_facet_service.go:192-203`). A general
  coding agent has nothing like this.
- Atomic replace with a random temporary name that never follows a planted link (`local_file_store.go:50-81`).
- The lock needs no lock file and disappears with a killed process. A cost that cannot be saved because the project is
  busy waits in memory instead of losing a paid call (`internal/services/shared/locked_phase_service.go:115-141`).
- The event log handles a half-written line better than Pi: it reports the line, and readers that prove something stay
  strict.
- Every tool call always gets a result in memory (`agent_service.go:475-489`), so a saved chat would need repair only
  after a kill.
- A secret is never written to an episode or to an offloaded result (`memory_service.go:189-194`,
  `internal/services/agent/agent_compaction_offload.go:46`).

## Findings

### SE-1 · After ten more chats, cleanup deletes the research and design files that Forge still reads

- **Kind:** bug. **Impact:** high. **Effort:** S. **Confidence:** high (measured with the real binary).
- **Problem:** cleanup keeps the `work/` folders of the last ten runs and deletes older ones. It assumes that an old run is
  finished. But every chat is a run of its own, and `work/` holds the only copy of the claims, gaps, facet progress,
  design variants, traceability and data handling of the project. A chat that only asks a question writes a `model_call`
  event, so it counts as a run, but it does not copy these files into its own folder. The tenth such chat deletes them.
- **Evidence:** `internal/services/shared/run_cleanup_service.go:41-56` deletes by age only;
  `forge_layout.go:337-359` still reads the newest older copy; `internal/app/app.go:320-326` runs it after every session.
  Probe: a project with one saved claim, then `forge -p "what is the status?"` again and again. After chats 1 to 9 the
  claim was found. After chat 10 there were 0 claims, no error, and the line "removed old run work: 1 file(s) from run(s)
  run-20261201T000000-aaaaaa". On the interactive screen this line goes only to the log file
  (`internal/cli/execute.go:85-87`). Pi, OpenCode and Codex have no such automatic delete in the code I read; Codex
  compresses old files (vault, `session-tree`).
- **Consequence:** paid research is gone without a warning. `FindClaims` returns an empty list, not an error
  (`internal/repositories/researchrepositories/research_repository.go:150-155`). From reading the code: `decide_gaps` then
  says that `gaps.json` is missing (`internal/services/research/gap_service.go:1069-1076`). `run_research` pays for all
  facets again, because the progress file is gone too. `lint_spec` and the first layer of verify report "which is not in
  research/claims.jsonl" for every node with a rate limit
  (`internal/services/lintrules/rate_limit_claim_rule.go:115-119`), in a project that passed before. A picked variant can
  no longer be found.
- **Fix:** delete an old work file only when a newer run has the same relative path, so cleanup never changes what a reader
  gets. In `Clean`, walk the runs from newest to oldest, remember every relative work path already seen, and delete from
  the old runs only paths that were seen. `outputs/` can go as today. The number of extra files stays small: at most one
  copy per path. This refines the retention rule of feature 012 (S08-036 in `ledger.md:766`, and D134) and does not
  reverse it: ten runs stay, and older *replaced* work is still deleted. Record it in `decisions.md`.
- **Files:** `internal/services/shared/run_cleanup_service.go`,
  `internal/repositories/sharedrepositories/run_summary_repository.go` (delete one work file),
  `tests/internal/services/shared/run_cleanup_service_test.go`, `docs/architecture/overview.md` (line 125).
- **Test:** `TestCleanupKeepsTheNewestCopyOfEveryWorkFile`: claims in run 1, then 11 runs with only a summary; after
  `Clean`, a repository of a new run still finds the claim. A second case has claims in run 1 and in run 5, and only the
  copy of run 1 is deleted. The two existing cleanup tests should still pass, because each of their old files has a newer
  copy.

### SE-2 · The conversation is never saved: a kill loses the prompt, and no chat can be continued

- **Kind:** reliability. **Impact:** high. **Effort:** L. **Confidence:** high (measured).
- **This reverses a recorded decision.** ADR 0009 says "A session's conversation is kept in memory only"
  (`docs/decisions/0009-forge-agent-session.md:73`), repeated in `docs/features/007-forge-agent-session/README.md:97`. It
  needs the owner's yes and an amendment. It does not touch D1697 (only bare `forge`, `-p` and `login`), because it adds a
  flag and a slash command, not a CLI command.
- **Problem:** the messages live only in `types.Session`. The one record on disk is the episode, written after the turn
  ended. One turn of Forge can run several phases, so a lot can be said and decided before anything is written. When it is
  written, the prompt and the answer are cut to 240 characters.
- **Evidence:** `agent_service.go:127-142`; `memory_service.go:26`, `:175-185`. Probe with the real binary: `forge -p` with
  a prompt that held a marker word, killed with SIGKILL while the model call was open. The prompt had reached the model. No
  file in the project held the marker. The next `forge -p "continue"` did not send it either. Also, at the step limit
  `forge -p` ends with `type "continue" to let it go on` (`internal/apperrors/agenterrors/agent_errors.go:39`), but the
  next `forge -p` is a new, empty session, so "continue" has nothing to go on with except the short episode.
  Others: the table above.
- **Consequence:** after a crash, an empty battery, or a plain exit by mistake, the person explains again what they
  want changed and why. Files on disk say which phase passed, not what was agreed in the chat about the next step. Scripts
  cannot continue a stopped turn.
- **Fix:** save the whole session as one JSON file and replace it atomically. This is simpler than an append-only log,
  because compaction changes older messages, and it can never have a half-written line. Measured: 5.5 ms on average to
  encode and write 560 KB, which is about a full default context window.
  1. A `ChatRepository` in `agentrepositories` saves `chats/<session-id>.json` with `WriteSecretFile` (owner only) and adds
     `chats/` to `.forge/.gitignore`. Use `chats/`, because `.forge/sessions/` already holds the usage records of agent
     runs. Keep the newest 10.
  2. `RunTurn` saves after the person's prompt is added and before the first model call; `runAgentLoop` saves after every
     model answer and after its tool results. A failed save is logged and never stops the turn.
  3. In the saved copy, a message that the secret scanner flags is replaced by the notice that episodes already use.
     Flagged tool arguments become `{}`, so they stay valid JSON.
  4. `forge --continue` (also with `-p`) and `/resume` load the newest chat. Loading builds the system message again from
     today's memory, keeps the saved model, effort, usage and turn counts (`--model` wins), and gives every tool call
     without a result the text "unknown: Forge stopped while this tool ran; call project_status before you run it again".
  5. On start, one line says that an earlier conversation exists and that `/resume` goes on with it.
  Note: `IsInteractiveLaunch` accepts only `--model` (`session_command.go:173-185`). It must learn the new flag, or log
  lines would draw over the screen. Offloaded results that a chat points to must not be trimmed while that chat is kept
  (`agent_compaction_offload.go:100-117`).
- **Files:** `internal/repositories/agentrepositories/chat_repository.go`, `internal/types/services_agent.go` and
  `repositories_agent.go`, `internal/services/agent/agent_service.go`, `internal/cli/agentcommands/session_command.go` and
  `session_model.go`, `internal/commands/resume_command.go`, `internal/apperrors/agenterrors/agent_errors.go`,
  `internal/app/app.go`, ADR 0009, feature 007 README.
- **Test:** service test: a fake chat client looks at the file store during its first call and finds the prompt there;
  after a tool call without a result, the loaded session sends exactly one result per call. E2e: kill `forge -p` during a
  model call, run `forge --continue -p "continue"`, and check that the request holds the first prompt. Another case: a
  pasted key is not in the saved file.

### SE-3 · Two Forge windows can run the same paid phase, and one can throw away the other's work

- **Kind:** cost. **Impact:** medium. **Effort:** M. **Confidence:** high for the behaviour (measured), medium for how often
  it happens.
- **Problem:** the lock covers one change of `state.json`, not the work of a phase. A phase that is "running" in another
  live window looks the same as one left behind by a crash, so it is started again.
- **Evidence:** `phase_service.go:71-76` logs "resuming a phase that was left running" and goes on. Probe with two locked
  phase services on one folder: A starts build, B starts build, both succeed, and the attempts go up twice. Then B starts
  design; when A finishes its build it gets `phase "build" is not running (it is stale)`. Feature 012 found that parallel
  Forge processes in one project do happen (ADR 0005, amendment of 2026-12-17). It fixed the counts and accepted one effect
  in the log (D114, N2; `docs/architecture/overview.md:240`), but nothing tells the person about the other window. Codex
  refuses a second writer of the same thread with a clear message (`writer_lock.rs:100-107`).
- **Consequence:** the same research or build is paid twice, and both write into the project. Or a finished build is
  refused at its last step because the other window started an earlier phase.
- **Fix:** hold a second operating-system lock while a tool that works on a phase runs. `LocalFileStore` gets
  `TryLockFile("phase.lock")`, which tries `flock` once, does not wait, and returns a release function. Use a separate
  file, because the lock on the folder itself must stay free for the short changes of `state.json`. `Toolbox.Run` takes it
  for the tools that change the project (the list in `stageToolNames` is the start) and returns a typed error when it is
  taken: "another Forge window is working in this project; wait for it or close it". Reading and chatting stay possible in
  both windows. The system frees the lock when a process dies, so a crash never blocks the next session. No goroutine is
  needed. ADR 0005 names the users of the lock, so it needs a line.
- **Files:** `internal/storage/local_file_store.go`, `file_lock_unix.go`, `file_lock_other.go`, `memory_file_store.go`,
  `internal/types/storage.go`, `internal/services/agent/agent_toolbox.go`,
  `internal/apperrors/sharederrors/project_errors.go`, `internal/app/app.go`, ADR 0005.
- **Test:** two toolboxes on one temporary folder: while the first runs a blocking fake stage tool, the second gets the
  typed error and its phase service is not called, but `project_status` works. After the first ends, the second runs.
  A storage test checks that the lock is free after the holding process was killed.

### SE-4 · One half-written line in the claims file blocks the project for good

- **Kind:** reliability. **Impact:** low. **Effort:** S. **Confidence:** high for the behaviour (measured), low for how often
  it happens: an append is one short write, so it needs a power loss, a system crash or a very unlucky kill.
- **Problem:** the event log repairs a half-written last line, but no other JSON-lines file does. The next append joins
  the broken line, and strict readers then fail on it for ever. This is the vault failure
  `torn-log-tail-fuses-next-entry`.
- **Evidence:** `research_repository.go:129` and `:163-170` (claims), `answer_repository.go:51-59` and `:73` (answers),
  `internal/repositories/verifyrepositories/acceptance_repository.go:55-64` and `:83` (acceptance labels); compare
  `event_repository.go:86-94`. Probe: a half line in `claims.jsonl` gives "line 2 is corrupt: cannot decode", and it still
  does after the next append. `audit.jsonl` and `deploy/runs.jsonl` behave the same way. Codex and Pi repair the tail
  (`recorder.rs:2299-2313`, `session-manager.ts:672`).
- **Consequence:** research, gaps, design, lint and verify all read the claims, so all of them fail. Even starting research
  again fails, because its question first counts the claims (`internal/services/agent/agent_tools.go:445-449`). The only way
  out is to edit a file inside `.forge` by hand, and the message does not say so.
- **Fix:** one shared helper `AppendJSONLines(fileStore, path, data)` in `sharedrepositories`. When the file does not end
  with a line break, it checks the last piece: valid JSON gets its line break; a broken piece was never a finished append,
  so the file is written again without it, together with the new lines. Readers of claims, answers and labels leave out a
  broken *last* line without a line break and log it. A broken line in the middle stays an error. The audit log uses the
  same append, but its reader stays strict, because a deploy check depends on it.
- **Files:** `internal/repositories/sharedrepositories/json_lines.go` and the repositories named above.
- **Test:** for each of these files: append a line, add half a line, read (the good line comes back), append again, read
  (both good lines come back). A broken line in the middle is still an error with its line number.

## Does not apply

- **Session tree, forks, revert, undo snapshots** (`fork-*`, `revert-deletes-preexisting-files`,
  `undo-clobbers-user-git-state`, `host-vcs-config-leaks-into-shadow-repo`): Forge has no branches of a chat and no undo.
  Its unit of work is a phase, which can be run again.
- **SQLite index and sync between clients** (`index-db-corruption`, `storage-queue-close-races`,
  `projector-depends-on-transitional-table`, `update-before-snapshot-on-subscribe`, `unbounded-subscriber-buffering`): one
  process, one screen, plain files. A new dependency also needs its own ADR (ADR 0002).
- **Draft and proxy failures** (`held-draft-reference-misaddresses`, `settled-draft-then-probe-throws`,
  `strict-json-undefined-breaks-replication`): JavaScript only.
- **Results saved before their call, ordering by time** (`tool-result-persisted-before-tool-call`,
  `timestamp-ordered-history-pagination`): with one snapshot written by the turn itself (SE-2) the order is the order of
  the slice.
- **Id prefix collisions** (`time-ordered-id-prefix-collision`): run ids have a random part. Session ids are a time in
  milliseconds; two windows would have to start in the same millisecond.
- **Lost `remember` between two windows:** real, but written down as an accepted limit in the feature 010 README ("Known
  limits"). The read and the write follow each other directly, so I do not propose a change.
- **Continuing inside a tool that was killed** (`durable-execution`): not worth it. The phases already save their own
  progress, and the text of SE-2 step 4 is enough.

## Open questions

- **Power loss:** `WriteFile` renames without a sync to disk first. On some file systems a power loss can then leave an
  empty new file. An empty `state.json` is reported as corrupt, and there is no backup copy. I could not test a power loss.
  Pi does not sync either; Codex syncs only for realtime sessions (`recorder.rs:2020-2033`).
- **Left-over temporary files:** a kill between write and rename leaves `.write-*.tmp`. Readers skip them, but I found no
  code that deletes them. I did not check whether they add up to anything.
- **How far does SE-1 reach in practice?** I measured the claims and the facet progress. That variants, gaps and data
  handling go the same way follows from the same read and delete code; I did not run a full project through it.
- **Interrupted phase on the welcome screen:** a new session does not tell the person that a phase was left running; only
  the agent sees it through `project_status`. The start line of SE-2 could say it too.
