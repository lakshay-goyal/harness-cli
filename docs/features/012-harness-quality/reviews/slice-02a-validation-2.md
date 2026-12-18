# Second validation of slice 2a, commit ee52a965

Code paths are relative to `/Users/lakshay.goyal/Desktop/forge/harness-cli-worktrees/012-02-live-events`. The binary was built from ee52a965 in my own
worktree (not the file `bin/forge` in the slice worktree). "Old" is a binary of d5dec5fa. Scripted models, a fake Codex and a fake OpenRouter server on 127.0.0.1.

## Verdict: pass. 0 blockers, 0 majors, 4 new minors. Every finding that had to be closed is closed.

## 1. Old findings

| Finding | State | Command | Deciding output |
|---|---|---|---|
| B1 | closed | signed typescript, config.json n8n; `forge -p` with `run_build`, `sign_intent`, `run_research`; the chat screen in a terminal with `run_build` | `? You changed the framework from typescript to n8n. ... Sign again for n8n?`; yes signs again (intake attempt 2, later phases stale). The chat shows the same question as a box |
| M1 | closed | research, research again and the gaps in three processes | `85 phase_started research`, `124 phase_finished research passed ms 871`, no second start; `no phase: Counter()` |
| M2 | closed | `forge verify` with a broken guard | 43 `repair`, 44 to 46 builder run and 47 to 58 the checks, all with phase `verify`; one `59 phase_finished passed ms 13506`. When every try fails: two repairs, then one `phase_finished failed`; state `blocked` |
| m1 | closed | guard that fails with a long text and a token, seven positions, two of them across character 200 | `x x x [REDACTED] end` each time, no `ghp_` in the log |
| m2 Codex | closed | three `forge verify` at once, twice | events 33 calls / 676,500 tokens = state.json 33 / 676,500 (old: 27) |
| m3 | closed | last line cut to 40 characters, then `forge verify` | the half line stays alone, the next event is `"seq":145` on its own line, no gap after it. `status` and verify work |
| m5 | closed | `chmod 444 events.jsonl`, `forge verify` | passed, codex_calls 15 to 21 |
| m6 | closed | `forge adopt poster.py` with a bad first proposal | `5 repair {"cause":"script proposal: schema_version must be 1","attempt":1}` (old: none) |
| m4, m7, repeated seq | open on purpose (D97, D102) | | seen again: repeated numbers with parallel processes |

## 2. Ledger

- Failed before, pass now: S08-015, S08-016, S08-020.
- Still pass: S08-010 (`Codex: 15 calls, 307,500 tokens, no price` in status), 014, 017 (research only), 018 (20 model_call in a full run), 019 (now with adopt), 024, 025, 026 (by test only), 030, 071, 089.
- Full run `forge new`: 145 events, no gap, 6 starts and 6 ends, cost 0.0039 in events and state.json.
- `go test` on all packages under tests/internal for services, adapters, repositories, storage, cli and app: ok. `-race` on services/shared and storage: ok.
  Sidecar tests for num_turns and thinking: TypeScript 12 and Python 29 passed.
- I broke nine places of the fixes in a copy. Eight turned a test red: the wrapper, the lock, ContinuePhase, the end of later phases, the kept phase, the phase read from the log,
  the repair of adopt, the Codex count. The ninth (half line) did not compile, so it is not decided.

## 3. The lock

| Case | Result |
|---|---|
| Three `verify` at once; verify and simulate at once | no hang, no lost count. Refused ones end with exit 5, as before |
| SIGKILL while a process holds the lock (a test build that pauses inside it) | a second `verify` waited, went on at once and passed; state.json valid, no lock file left |
| Reading while another process holds the lock | `status`, `status --json`, `gaps`, `intent show`, `version`: 0 s |
| Changing while another process holds the lock | waits without limit: N1 |
| `.forge` is a link | works. A dangling link fails with the same text as before |
| `.forge` is read-only | `status` works, `verify` exits 1 with the same text as before, state unchanged |
| no `.forge` yet | same exits as before (3), no folder is made, `forge init` works |
| `.forge` with mode 0311 (no read permission) | N4 |
| `forge update`, refused, good and aborted | as before: 0 new events when refused, numbers without a gap |

## 4. ContinuePhase

- `forge new` and `forge resume`, Ctrl-C in all six phases: each phase gives started, cancelled, started, passed. Exit codes as before (design still 1).
- Signing: Esc in the chat leaves intake open; signing in a new process ends it. One start, one end (ms 10787).
- Signing, gaps: process killed at the question, then a new process: one start, one end.
- Research: Ctrl-C, again, then the gaps: cancelled and started again; pairs are complete.
- SIGKILL in design, then design again: one start, one end.
- Acceptance: Esc ends simulate as cancelled; the next process starts it again. Pairs are complete. I did not reach a final accept: my answers ran out at scenario S04.
- Design again while simulate waits: `simulate cancelled "design started again"`, then design. A changed framework while simulate waits: `"intake started again"`.

## 5. The framework question

- Asked in the chat screen and in `forge -p` (see B1).
- An answers file, the defaults and a headless run are not asked (test TestARunWithoutAPersonIsNotAskedAboutAChangedFramework). `build`, `verify`, `simulate` and `resume` refuse
  without a question and change nothing.
- `forge -p` always counts as having a person (`internal/cli/sharedcommands/terminal_prompter.go:45`). With empty input (`</dev/null`) it therefore prints the question, gets no answer and refuses.
  state.json stays the same; two `waiting_for_user` events are written. With a pipe, a "yes" in the pipe counts as the person's yes. If "without a person" was meant to cover this, it does not hold.

## New findings

- N1 minor: `internal/storage/file_lock_unix.go:13-24`. Waiting for the lock has no limit and no message, and a cancel does not end it. I held the lock from another process: `forge verify` printed nothing, the first
  Ctrl-C did nothing, the second ended it. In the chat, Esc and two Ctrl-C did nothing for 8 s while the screen said "esc to interrupt". Forge holds the lock only for moments, so a user meets this only
  when the holder is stopped (Ctrl-Z at the wrong moment) or the disk hangs. A limit of some seconds with a typed error would be enough.
- N2 minor: `internal/services/shared/event_emitting_phase_service.go:118-140` (EndRun). Two processes run verify; the second one is cancelled. It writes `phase_finished cancelled` although the first still works. The
  rest of the first run has no phase, and its end gets a new start with `ms 22`. State and result are right; only the log is wrong.
- N3 minor: `internal/services/shared/event_log_service.go` (nextSequence, FindOpenPhases). The whole log is read at each start and end of a phase, and again for each event after another process wrote one. No difference
  with a 6 MB log (two at once: 17 s old, 18 s now). With 84 MB: one verify 13 s old, 26 s now; two at once 18 s old, 36 s now. The machine was busy, so the times are rough.
- N4 minor: `internal/storage/local_file_store.go` (WithLock). A `.forge` folder that may be entered and written but not listed (mode 0311) worked before and now gives
  `Error: open .../.forge: permission denied`, exit 1. Very rare.

Not new: one Ctrl-C at a question in `forge -p` does not end Forge when the input stays open. The old binary does the same.

## Not checked

- The full end-to-end suite, `make verify`, lint, `make cover` (as asked). Slices 1b, 1c and 8 themselves.
- Linux, Windows (no lock there, D108), network disks, file systems without this lock, a really full disk.
- A final accept in acceptance. Real models, real Codex, real thinking text.
- From reading only: when the line of a `phase_finished` is lost, that phase stays open in the log until it starts again, and later events outside a phase carry its name.

## Left behind

A project hook blocked my `rm -rf` of my own test folders, so a person has to remove them. They are in `/private/tmp/claude-501/s/280198371554/scratchpad`: the folders `v2b-lab`, `v2b-bin`, `v2b-m` and the
small files that start with `v2b-`.
