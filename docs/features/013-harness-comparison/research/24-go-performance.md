# 24 · Go-level performance

Topic: start-up time, hot paths, repeated file loads and parses, quadratic loops, the cost of writing an event, `FileStore`,
embedded assets, memory.

Paths without a prefix are in harness-cli. `codex/`, `opencode/` and `pi/` are the three local clones; "vault" is
harness-learning.

**How the numbers were made.** Apple M1 Pro, Go 1.26.4, on 2026-12-22. The computer was very busy (load average 50 to 140),
so waiting times are not reliable. Tables give CPU time per operation, which other programs disturb much less, or say
"fastest". Probes ran with `go test -overlay` from the scratchpad, so nothing was added to the repo. A number marked
"calculated" was not measured. No paid model was called.

## In short

Forge's own Go code is fast. The program starts in about 17 ms, uses 27 MB, and a whole scripted pipeline costs about 1.1
seconds of CPU. I found one real problem that no other report has. In a project made before events had numbers (before
2026-12-17), every new event reads and decodes **all** event logs of the project again. On a copy of the owner's own demo log
that is 13 ms per event instead of about 1 ms, and 167 ms per event after 20 more runs, because the new logs are read again
too. A fix of about 15 lines brings it back to 1 ms, and the existing tests pass with it. Two smaller costs that other
reports already list (OB-6 and MS-8) are confirmed here with separate measurements.

## How Forge works today

**Start**

- `main` calls `cli.Execute`, which loads the settings and builds every service once (`cmd/forge/main.go:14`,
  `internal/cli/execute.go:32-41`, `internal/app/app.go:244-275`). This happens for every command, also for `--help`.
- The interactive screen and `forge -p` then run the setup check before anything else
  (`internal/cli/agentcommands/session_model.go:118-120`, `session_command.go:107-113`). It starts `node --version` and the
  helper once (`internal/services/shared/setup_check_service.go:67-88`).

| Measured (fastest of 40, or of 10 for `-p`) | Wall | CPU | Memory |
|---|---|---|---|
| an empty Go program | 5.5 ms | 3.2 ms | 4 MB |
| `forge --help` | 17.0 ms | 15.6 ms | 27 MB |
| `forge -p hi`, not logged in, helper package not installed: setup check, then stop | 223 ms | 226 ms with node | 96 MB (node) |
| `node --version` alone | 52 ms | 27 ms | 18 MB |

The start-up code of all packages (regular expressions, tables) is a small part: the largest single package takes 0.33 ms
(`GODEBUG=inittrace=1`).

**Writing one event**

1. `Emit` takes one lock, so events are written one at a time (`internal/services/shared/event_log_service.go:101-102`).
2. `nextSequence` asks the repository for the last number in all logs, because another process may have written
   (`event_log_service.go:160-171`).
3. `FindLastSequence` lists the runs and checks the size of every log. It reads the last line only of a log whose size
   changed (`internal/repositories/sharedrepositories/event_repository.go:379-403`, `:433-446`; decision 012 D142).
4. When a last line has no number, it reads and decodes every log completely (`event_repository.go:397-402`, `:459-468`).
5. The data is cleaned of secrets, and the line is appended (`event_log_service.go:380-392`, `event_repository.go:71-107`).

**What a pipeline reads.** I counted the file calls of one scripted `forge new` (`TestNewWritesACompleteEventLog`) with a
counting store: 180 events, 840 whole-file reads, 262 writes. The most-read file is the small `runs/index.jsonl` (255).
Event logs were read whole 40 times: 22 times for phase starts and ends, 16 times for one log line (OB-6), and 2 times at the
end of the run. The process used 1.1 s of CPU, the profiler and the counter included, and 41 MB. The rest of its 43 s was
waiting for other programs.

## How the others do it

| Question | Forge | Codex | OpenCode (Go clone) | Pi |
|---|---|---|---|---|
| Number of the next record | reads the end of changed logs, for each event | counter in memory, read from the file once | not needed (database rows) | not needed (id and parent id) |
| Many writers | yes, no owner | one writer lock per thread | database | no lock |
| A log in the old format | all logs read again for each event (GO-1) | known once when the file is opened, then "no numbers" | database migrations at the start | upgraded once when loaded |
| Long session | one new log per process | linear file | rows | linear walk, chunked load (vault) |
| Frame limit | writes are limited, drawing is not (MS-8) | about 120 frames a second | rendered messages are cached | 16 ms minimum, slower when frames are expensive |
| Sync to disk | no | only for realtime sessions (report 14) | WAL with `synchronous = NORMAL` | no |

Details:

- **Codex.** `RolloutOrdinalState` is either `Legacy` (no numbers) or `Paginated` with the next number in memory. It is
  decided once from the file and then advanced (`codex/codex-rs/rollout/src/ordinal.rs:17-50`, `:52-60`). An old file never
  costs more for each record. Codex can keep the counter in memory because one process owns a thread
  (`codex/codex-rs/rollout/src/writer_lock.rs:52-118`). Forge allows several processes, so it must look at the logs, but it
  only needs to look at what changed. Frame limit: `codex/codex-rs/tui/src/tui/frame_rate_limiter.rs:13`.
- **OpenCode (Go).** `opencode/internal/db/connect.go:41-45` sets the database options. Rendered messages are cached by id
  and width (`opencode/internal/tui/components/chat/list.go:197-219`).
- **Pi.** One append per entry (`pi/packages/coding-agent/src/core/session-manager.ts:1218`). The path of a session is built
  with a push and one reverse (`:408-414`); before that it was quadratic and took 20 seconds for a very long session (vault,
  `quadratic-long-session-operations`). The frame time adapts to the cost (`pi/packages/tui/src/tui.ts:1447-1451`).

### The vault's failures, checked against Forge

| Vault note | Forge |
|---|---|
| `per-request-projection-rescans-log` | **Has it**, for old projects: GO-1. Smaller: `logRunTimeSplit` (OB-6) |
| `quadratic-long-session-operations` | Not in the chat: the conversation is one list in memory, and each step walks it once |
| `quadratic-event-queue-drain` | Does not happen: there is no such queue; messages go through a channel |
| `quadratic-event-stream-output` | Handled: only the new piece of text is sent (`internal/cli/agentcommands/session_bridge.go:39-46`) |
| `catalog-hot-path-quadratic` | Not found: the price list is loaded once when the App is built (`internal/app/app.go:645-650`) |
| `prewarm-blocks-turn-start` | No network warm-up. The setup check blocks the first screen; 0.2 s measured without the helper package |

## What Forge already does well

- **Start.** 17 ms for a program that builds all its services. Making services only when needed would save at most about 12 ms
  and make `app.go` harder to read. Not worth it.
- **Clean logs are cheap.** With numbered logs, one event costs 0.85 ms of CPU with 0 or 10 old runs, 1.6 ms with 100, 3.4 ms
  with 500 and 11 ms with 2,000. D142 does its job. The 012 tests protect it for logs that end with a number.
- **Reading the last line** starts at the end of the file, in blocks of 16 KB (`internal/storage/local_file_store.go:180-211`).
- **Limits on input.** Page downloads, model errors, searched files and answer files all have a size limit, for example
  `internal/services/agent/agent_file_tools.go:491` and `internal/adapters/webadapters/web_fetcher.go:202`.
- **Cleaning at the end of a run** takes 0.4 ms for 10 runs, 7 ms for 500 and 29 ms for 2,000.

## Findings

### GO-1 · In an older project every event reads all event logs again

- **Kind:** performance. **Impact:** medium. **Effort:** S. **Confidence:** high (measured, on synthetic logs and on a copy of
  a real one).
- **Problem:** `FindLastSequence` remembers the last number of a log only when its last line *has* a number. When it has none,
  the function gives "scan everything" and remembers nothing. The comment says "look through the whole log once", but it is
  done again for each event, and for all logs, not only for the one without a number. Two kinds of log stay like this for
  ever:
  1. The old `.forge/events.jsonl`. Events got numbers on 2026-12-17 (commit 49a24a58), and the file is "read but never written
     again" (`event_repository.go:70`). So its last line can never get a number. The owner's `forge-demo` project has such a
     file: 588 lines, 704 KB, last line without `seq`.
  2. A run log that ends in half a line, after a power loss or a full disk. It is repaired only when the same run writes again,
     and a later process has its own run folder.
- **Evidence:** Forge `internal/repositories/sharedrepositories/event_repository.go:397-402`, `:448-457`, `:459-468`; called for
  each event from `internal/services/shared/event_log_service.go:163`, inside the lock taken at `:101`. Reference: Codex
  `codex-rs/rollout/src/ordinal.rs:17-50` decides once that a file has no numbers. Vault:
  `Failures/08-state/per-request-projection-rescans-log.md`.

  | CPU time for one event | Today | With the fix |
  |---|---|---|
  | new project | 0.84 ms | 0.92 ms |
  | copy of the real demo log | 12.9 ms | 0.86 ms |
  | demo log + 5 new runs of 600 events | 54 ms | 0.91 ms |
  | demo log + 10 new runs | 91 ms | 0.94 ms |
  | demo log + 20 new runs | 167 ms | 1.17 ms |
  | 20 numbered runs only, no old log | 0.98 ms | 0.98 ms |
  | 50 runs of 100 events, one ends in half a line | 82 ms | not measured |

- **Consequence:** the project gets slower with each run, although the new runs are fine. With 20 new runs, a run of 600 events
  spends about 100 seconds on reading old logs (calculated: 600 × 167 ms). Parallel researchers wait for each other, because
  the reading happens inside the event lock. Nothing on the screen says why.
- **Fix:** in `lastSequenceInLog`, when the last line has no number, decode **that one log** with
  `decodeEventPath(eventPath, true)`, take its highest `Seq` (0 for an old log), and store it with `rememberLastSequence` under
  the size that was read. Then return `scan = false`. The next event only compares the size. A log that grows is read again, as
  today, so D142 and D102 point 5 stay true. `highestReadableSequence`, the `mustScan` variable and the second return value are
  not needed any more and can go. I tried the core of this change as a prototype: the numbers above, and the existing tests of
  `tests/internal/repositories/sharedrepositories` and `tests/internal/services/shared` pass.
- **Files:** `internal/repositories/sharedrepositories/event_repository.go`,
  `tests/internal/repositories/sharedrepositories/event_log_new_layout_size_test.go`.
- **Test:** a `LocalFileStore` wrapper that counts whole reads of each log. Project: an old `events.jsonl` without numbers and one
  numbered run log. The first `FindLastSequence` returns the number of the run log and reads the old log once. Ten more calls
  read no log whole. The same test with a run log that ends in half a line. A third case appends a numbered line to that log and
  expects the new number.

## Confirmed findings of other reports

These are real, but they have an owner already, so they get no id here.

- **OB-6 (report 20): `logRunTimeSplit` reads every log for a line nobody sees.** `event_log_service.go:288-303` writes at level
  `info`, and the default is `warn` (`internal/config/config.go:20`). In the scripted pipeline it caused 16 of the 40 whole
  reads. One read of all logs costs 18 ms for 1,000 events, 134 ms for 10,000 and 601 ms for 50,000. The fix in OB-6 is right.
- **MS-8 (report 02) and TU-5 (report 18): each piece of reasoning draws all of it again.** One whole stream in pieces of 4
  characters costs 0.14 s of CPU for 4,000 characters, 2.5 s for 20,000 and 9.2 s for 40,000. One frame is still short
  (1.6 ms at 40,000), so the person does not see a delay.

## Looked at, no change proposed

- **Phase starts and ends read all logs** (`event_log_service.go:175-186`; 22 of the 40 whole reads). This is decision 012 D114:
  it is accepted. The table under OB-6 shows what it costs. After OB-6 is fixed these are the largest part that is left.
- **Cleaning secrets is slow for long texts:** 1.5 ms for 4 KB, 22 ms for 60 KB, 378 ms for 1 MB. A tool result with a full text is
  cleaned once for the log and once for the screen (`event_texts.go:85`, `:160`; `observed_event_log_service.go:67`), so a page
  of 60 KB costs about 45 ms (calculated). Most rules start with `\b`, so Go cannot jump to a fixed first word. A check like
  "does the text contain `sk-`" before each rule would save about half. The gain is about a second in a long run, and this is
  safety code, so I would leave it.
- **No sync to disk** (open question of report 14). For 8 KB, the fastest write took 2.7 ms without and 5.9 ms with `Sync`. The
  CPU cost is the same. With 262 writes in the scripted pipeline, syncing all of them would add about 0.8 s (calculated). For
  `state.json` alone (37 writes) it would add about 0.1 s. So speed is no reason against it.
- **A prompt of 20,000 characters** costs 8 ms for each key press, inside the text box of Bubbles. Not visible.

## Does not apply

- **Database tuning and session lists:** Forge has no database and no list of old chats.
- **Large model catalogs:** Forge keeps one small price list.
- **Transcript redraw on the alternate screen:** finished blocks go to the terminal's own history and are not drawn again.
- **Session trees:** the conversation has one line of messages.

## Open questions

- **Start with the helper installed.** The AI helper package was not installed here. The setup check loads it before the first
  screen, so the real start of `forge` may take longer than the 0.2 s measured. It should be measured on a computer with the
  package.
- **How many projects from before 2026-12-17 exist?** I found one on this computer. If old projects are not supported, GO-1 is
  only about logs with a half-written end, and its impact is low.
- **Real event counts.** 600 events per run is my assumption. The demo log has 588 events, and 012 D152 names event number 390 while
  one run was still in research.
- **Wall time on a quiet computer** was not measured, because another process kept this one busy all the time.
