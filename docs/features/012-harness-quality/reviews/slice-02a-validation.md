# Validation of slice 2a (live events), commit d5dec5fa

Code paths are relative to `/Users/lakshay.goyal/Desktop/forge/harness-cli-worktrees/012-02-live-events`.
"Before" means a binary built from 346b16e0 (slices 1, 3, 4 and 4b without slice 2a). All runs used the real binary with
scripted models, a fake Codex command, or a fake OpenRouter server on 127.0.0.1. No provider was called.

## Verdict: not ready. 1 blocker, 2 majors, 7 minors

The event log itself is good: a full run is complete, numbered and correctly costed, and Ctrl-C is reported truthfully in all
six phases. The merge broke the framework question in the chat, and two kinds of events break the promises "one end per start"
and "every event has a phase".

## Findings

### B1 (blocker, merge): the chat and `forge -p` never ask the framework question
- Where: `internal/adapters/prompteradapters/waiting_event_prompter.go:12-23`, used at `internal/services/agent/agent_service.go:136-141`;
  the check is `internal/services/intake/framework_change_service.go:428-447`.
- Cause: slice 2a wraps the chat's prompter. Slice 4/4b asks only when the prompter has the method `AsksPerson()`. The wrapper
  does not have it, so Forge believes that nobody is there and takes "no".
- Repeat: take a project with a signed typescript contract, set `"framework": "n8n"` in `.forge/config.json`, start `forge`, let the
  agent call `run_build` (or any stage tool).
  - Before: the box "You changed the framework from typescript to n8n ... Sign again for n8n?" appears, and yes works.
  - Now: no question. `error: the signed contract is for typescript, but "framework" in .forge/config.json is n8n; nothing was changed.
    Run forge and sign again for n8n, or set it back to typescript`.
- For a user: the message says "Run forge and sign again", but they are in forge, and forge never offers it. Changing the framework in
  the chat is impossible. I ran `sign_intent` and `run_research` on a project
  signed for n8n with config.json set to typescript: before, both ask and go on; now, both end in the error above.
- The second framework question, at signing (D89, `internal/services/intake/intake_service.go:1283`), uses the same check. In the chat it is
  normally skipped, because the sign question itself names the framework; that normal case works. It would be refused instead of asked only when
  config.json changes while the sign question is open (from reading, not run).
- Fix tried in my copy: give the wrapper an `AsksPerson()` that asks the inner prompter, as `internal/services/shared/config_prompter.go:27-30`
  does. With it the question comes back and the events are right: waiting started/ended, intake started/passed, research started.
- No test sees it: `go test ./...` is green. With the wrapper removed from `agent_service.go` all of `./tests/internal/...` is green too, so the
  wiring of `waiting_for_user` has no test at all. The fix needs a test through the agent service with a real person prompter.

### M1 (major): a phase that goes on in a later Forge process breaks the log
- Where: `internal/services/shared/event_emitting_phase_service.go:39-55` (open phases and start times only in memory) and
  `internal/services/shared/event_log_service.go:153-169` (current phase only in memory).
- Repeat: `run_research` in one `forge -p` (or one chat), close Forge, then `run_research` and `decide_gaps` in later ones. Result:
  `85 phase_started research`, `121 phase_started research`, `125 phase_finished research ms 0`: two starts, one end, time 0.
  The same happens with design waiting for its variant and `forge resume`, and with `run_simulation` twice.
- Events of a phase that goes on without a new start have no `phase`. Signing in a new process: seq 78 to 83 (two waiting events and the whole use-policy
  call with its cost) have none, although state.json says that intake runs.
- For a user: closing Forge at a gate and coming back is normal use. The time of such a phase is lost and its costs belong to no phase.
- The comment in the code accepts "The time is 0 when another process started the phase". I found no decision that accepts it.
- `state.json` already knows which phase runs; the log's last phase_started has the time.

### M2 (major): the events of the fix loop have no phase
- Where: `internal/services/verify/verify_service.go:782` blocks verify (this ends the phase in the log), then
  `internal/services/verify/fix_loop_service.go:345-348` sends the repair and runs the builder.
- Repeat: break the guard node and run `forge verify`. seq 43 `phase_finished verify failed`, seq 44 `repair` without phase, 45 to 47 the builder run with
  its cost without phase, 48 to 52 five judge calls without phase, 53 `phase_started verify`.
- For a user: the repair, which is the part they most want to see, belongs to no phase. It breaks S08-015 ("every event gets phase") in one normal process.
  Slice 2b's status line would have no phase name here.

### Minors
- m1 (security): `internal/adapters/eventadapters/best_effort_event.go:29-35` cuts the repair cause to 200 characters before secrets are removed. A token
  across the cut no longer matches its pattern: `ghp_A1b2C3d4A1b2C3d4A1b2C3d4A1…` was written to the log; the same token before the cut became `[REDACTED]`.
  Elsewhere the repo removes secrets first (`internal/services/verify/acceptance_service.go:227`). Do the same here. Small fix, do it now.
- m2: two processes on one project get the same `seq`. `internal/services/shared/event_log_service.go:142-149` reads the last number and writes without a
  lock between processes. Three `forge verify` at once: 8 repeated numbers; the brief says "strictly rising per project file". No line was torn or lost.
  Codex counts in state.json lost 7 of 18 calls (26 instead of 33). The two refused processes left `phase_started` without an end, because exit 5
  always counts as "waits for the user" (`event_emitting_phase_service.go:123-127`), also for "phase is not running".
- m3: a half-written last line makes the numbers start again at 1 (seq 145, then 1, 2, 3 ...), and the next event is glued to the broken line and lost.
  `internal/repositories/sharedrepositories/event_repository.go:84-108`. Phases still pass. That the whole log is unreadable afterwards was so before.
- m4: with an event log that cannot be written and the core judge, `forge verify` now ends `blocked` ("judge failed: could not save the event"); before it passed.
  D91 point 5 keeps the strict rule for events with cost, so this follows a decision, but it is new behaviour for judges. With the Codex or the scripted judge
  verify still passes.
- m5: with the same log, Codex calls are not counted in state.json (15 stayed 15 after 6 more calls), because the count comes after the write.
- m6: the repair of `forge adopt` sends no `repair` event (`internal/services/adopt/script_inference.go:128`). D91 point 7 says "every repair loop" but does not list this one.
- m7: `progress` comes only from research (`internal/services/research/research_facet_service.go:640`). Build, verify and simulate send none, although verify took 10 s in these
  small runs. The spec says "long work". Slice 2b's heartbeat will have no label there.

## Check by check

1. **Whole run: pass.** `forge new ... --answers`: exit 0, 145 events, seq 1 to 145 without a gap, 6 starts and 6 ends in order, 20 model_call, 6 progress sent live. Cost from the
   events 0.0039 = state.json 0.0039 = status `<$0.01`. Codex: 15 calls and 307,500 tokens in events, state and status. Only `pipeline_step`, `phase_changed` and
   `pipeline_finished` have no phase; they lie between phases.
2. **Stopping.** Real Ctrl-C in each of the six phases and a resume: pass. Each gives started, cancelled, started, passed; exit codes and saved state are the same as before.
   Esc in the chat during research: pass (`cancelled`, then started again). A failing phase (judge unavailable): pass, three honest `failed` ends for three tries, state as before.
   Waiting at a gate and going on in another process: fail, M1.
3. **Merge.** Refusal: pass. Seven commands that start a stage and seven tools with another framework in config.json added 0 lines to the log and left state.json unchanged.
   Yes through `forge resume`: pass (intake started/passed, research started). Yes in the chat or `forge -p`: fail, B1.
   `forge update`: the refused one adds 0 lines; a good one and its abort give closed deploy phases. No phase event of the candidate reached the live log.
4. **Readers.** `status`, `status --json`, the phase lines and `/cost` show Codex on its own line. An unknown price shows `unknown (730 tokens)` in the chat and `unknown (2490 tokens)` in
   `forge new` and status. A phase with only Codex calls shows "Codex: 6 calls, 123,000 tokens, no price", not $0.00. `forge logs` only: I read its help, I did not compare its output.
5. **Robustness.** Read-only log: m4, m5, otherwise pass. Half line: m3. Two processes: m2. Version 1 log (138 old lines): pass, verify and status work and new lines are numbered from 1.
   Secret: m1.
6. **Changed old tests: none became weaker** beyond what D91 to D94 allow.
   - Retired by D91(1): `TestRunFacetsForwardsBufferedEventsInFacetOrder`. One of its checks has no replacement: that facets.json says "staged" for all topics after a failed write.
   - Version 1 to 2: event_repository, event_log_service, persona_prompter, agent_sdk_eval_runner, jsonl_event_sink, agent_records, both sidecars' event_mapper, the agentsdk golden files.
   - num_turns added: result_mapper and agent_runner of both sidecars, conformance 02, 03, 04, 09, 11.
   - Eight new types: `TestEventTypesListsTwelveUniqueTypes` (renamed; order still checked), `TestAblationAppliedIsAValidEventType` (13 to 21).
   - model_call added: `TestRunIntakeEmitsQuestionAndAnswerEvents` (now also wants 2 model calls), `TestRunIntakeReturnsPrompterAndSinkErrorsUnchanged` (fails on call 2 instead of 1).
   - D92: `recordingFacetSink` keeps progress apart. Constructor calls got a sink and a clock (D91 point 4).
   - The merge changed one test: a fake framework service in `agent_toolbox_phase_runs_test.go`.
7. **The two open points.**
   - Design cancelled at its first step exits 1 with "context canceled": not caused by this slice (the same before), state and log are right (`cancelled`). Minor; a script cannot tell it from a crash.
   - A core run that dies before `run_finished`: less serious than feared. I let a real sidecar process die in the middle of a run: Forge writes `run_finished` itself, and the phase line says
     `phase unknown · total unknown`. `$0.00` appears only when the sidecar could not start or was refused, and then nothing was spent. Not serious.
8. **Ledger.** See below. "Red" names a change I made to the code in a copy that turned the named test red.

| Row | Result | What decides it | Test (red when broken) |
|---|---|---|---|
| S08-010 | pass | `forge status`: `Codex: 15 calls, 307,500 tokens, no price`; same in `/cost` and `new` (see m2, m5) | TestEmitCountsTheTokensOfCodexCallsOnly (red) |
| S08-014 | pass | progress 1 of 6 is written while other topics run | TestRunFacetsSendsWorkerEventsToTheSinkWhileTheWorkersStillRun; lock: TestEmitFromParallelWorkersGivesUniqueRisingSeqAndDifferentTimes (red) |
| S08-015 | fail | seq 44 to 52 and 78 to 83 have no phase (M1, M2) | TestEmitStampsTheCurrentPhase (red) does not cover these cases |
| S08-016 | fail | two starts, one end, ms 0 after a new process (M1); pass inside one process | TestPhaseServiceEmitsStartedAndFinishedWithTheDuration (red) |
| S08-017 | pass for research, see m7 | `progress {"label":"research topics","done":1,"total":6}` | TestRunFacetsSendsOneProgressEventPerFinishedFacet (red) |
| S08-018 | pass | 20 model_call in the full run, also for failing Codex calls | TestEveryJudgeKindSendsExactlyOneModelCallPerCall, TestInferSpecFromScriptSendsOneModelCallForEveryCall (both red) |
| S08-019 | pass for the three loops of D91, see M2, m6 | `repair {"cause":"L1 failed for node guard ...","attempt":1}` | TestRunFixLoopSendsOneRepairEventPerTry (red) |
| S08-020 | fail | events are right, but their wrapper causes B1 and its wiring has no test | TestWaitingEventPrompterSendsStartAndEndWithTheWaitingTime (wrapper only) |
| S08-021 | not yet | slice 5 (D97) | |
| S08-022 | not yet | slice 10 (D97) | |
| S08-023 | not yet | caller in 2b (D97) | |
| S08-024 | pass | core judge: its 6 runs are in the log and cost 0.0012 is counted once | TestCoreJudgeWithASinkPassesItToTheCore (red) |
| S08-025 | pass | `"num_turns": 1` in run_finished; `make test-sidecars`: TypeScript 322 passed, 7 NOT RUN, Python 278 passed | result_mapper_num_turns.test.ts (red) |
| S08-026 | pass by test only | scripted models send no thinking; level comes with slice 11 | event_mapper_thinking.test.ts (red), test_event_mapper_thinking.py (not broken by me) |
| S08-027, 028, 029, 072, 075, 077, 080 | not yet | slice 2b (D83) | |
| S08-030 | pass | researcher runs of six topics are mixed in the log | TestRunFacetsSendsWorkerEventsToTheSinkWhileTheWorkersStillRun |
| S08-071 | pass | | TestEmitFromParallelWorkersGivesUniqueRisingSeqAndDifferentTimes (red) |
| S08-089 | pass | every new line has version 2, old lines are read | TestEmitWritesVersionTwoWithTheOldFieldsAndTheNewOnes (red) |

## Suites

- `go test ./...`: all ok. `go test -race` on services/shared, services/research, services/agent and all adapters: ok.
- `make test-sidecars`: ok, 7 TypeScript cases NOT RUN.
- Full end-to-end suite, run once: ok in 978 s (run without `-v`, so skipped tests would not show). `make lint`: 0 issues.
- None of these suites catches B1, M1 or M2.

## Not checked

- A disk that is really full (only a log without write permission), and event data above 64 KB in a real run.
- Signing for another framework that fails in the middle: from reading, `agent_toolbox.go:103-105` returns before `EndRun`, so intake's start would stay open until the command ends.
- The D89 question when config.json changes while the sign question is open (read only, see B1). The output of `forge logs`.
- Real models, real Codex and real thinking text. `make cover` and `make test-runtime`.
