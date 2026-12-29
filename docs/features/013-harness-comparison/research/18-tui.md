# 18 The terminal screen

Compared: Forge, Codex, OpenCode (Go), Pi and the learning vault. The vault's OpenCode notes describe the newer
TypeScript OpenCode, so they are cited as "vault". Paths without a prefix are in this repo.

How it was checked: the real `forge` binary ran inside `tmux` (100 columns, 24 rows) with its own home folder and a small
fake model server on this computer. Go probes ran with `go test -overlay`, so nothing in the repo changed. No paid model
was called. "Measured" means measured on this Mac while other work was running.

## In short

The design of the screen is right: finished blocks go once to the terminal's own scrollback and only a small live part is
redrawn, as Codex does. A long conversation therefore does not slow it down. The problems are at the edges of the live
part. The screen never looks at the terminal's height, so a long question loses its top: the person can be asked to approve
something they cannot read. A question also takes over the keyboard at once, so an Enter meant for the prompt box can sign
a contract. The prompt box is always one row high, and a pasted text is invisible before it is sent. Up on a draft deletes
the draft. In `forge -p`, a "Still working" line is written into the middle of an answer that is still streaming. And a
SIGTERM or SIGINT from outside sometimes hangs Forge for good, because two signal handlers race.

## How Forge works today

| Part | What happens | Where |
|---|---|---|
| Screen type | Inline Bubble Tea, not full screen (ADR 0009, D1688) | `internal/cli/agentcommands/session_command.go:91-92` |
| Finished blocks | Queued, joined, printed with `tea.Println`, one print at a time | `session_model.go:493-511` |
| Live part | Streaming text, running tool, spinner, status line, box or question, footer | `session_view.go:14-27` |
| Redraw | Bubble Tea calls `View` after every message and writes at most 60 times a second | bubbletea v1.3.10 `tea.go:502`, `standard_renderer.go:162` |
| Too tall | Bubble Tea silently drops rows from the top | `standard_renderer.go:182-188` |
| Resize | Only the width is stored, and only the prompt box gets it | `session_model.go:246-249` |
| Prompt box | `SetHeight(1)`, `MaxHeight = 8`; the height is never changed again | `session_model.go:209-227` |
| Keys | Question first, then login box, then prompt box | `session_keys.go:22-51` |
| History | In memory. Up and Down recall when the box has one logical line | `session_keys.go:42-46`, `:137-152` |
| Busy | Enter is refused and the text stays | `session_keys.go:160-163` |
| Interrupt | Esc or Ctrl-C cancels the turn; leaving waits up to 5 seconds for it | `session_keys.go:85-134`, `session_command.go:33`, `:97` |
| Silence | After 15 seconds without an *event*, a line is printed | `session_model.go:335-344`, `internal/services/shared/heartbeat.go:143-158` |
| Signals | SIGINT, SIGTERM and SIGHUP cancel the command context. Bubble Tea also listens for the first two (TU-9) | `internal/cli/execute.go:45-47` |

## How the others do it

| | Forge | Codex | OpenCode (Go) | Pi |
|---|---|---|---|---|
| History on screen | terminal scrollback | terminal scrollback, optional full screen | full screen, own scrolling, cache per message | line diff, own scrolling by default |
| Long answer while streaming | only the last rows can be seen | finished lines move to the scrollback | can be scrolled | can be scrolled |
| Frame limit | writes only, drawing is per message | 120 per second | Bubble Tea's, as Forge | 16 ms |
| Prompt box height | 1 row | grows | fixed area, several rows | grows to 30% of the screen, at least 5 rows |
| Large paste | shown as nothing or one row | marker above 1,000 characters | shown | marker above 10 lines or 1,000 characters |
| Up on a draft | draft is lost | moves the cursor, draft stays | no history | draft is saved and comes back |
| Question while typing | opens at once and takes the keys | waits for 1 second without typing | opens at once | not checked |
| Crash | restored for the turn, not for worker goroutines | panic hook restores first | a recover in its goroutines | handler restores first |
| After a resize | old copies of the live part stay | clears and prints the history again | redraws | redraws |

Details:

- **Codex.** Stable lines of a streaming answer are committed to the scrollback and only the tail stays live
  (`codex/codex-rs/tui/src/streaming/controller.rs:1-12`). Prompts wait while the person types
  (`codex/codex-rs/tui/src/bottom_pane/mod.rs:267`, `:903-910`, `:933-970`), and a separate guard ignores a held key after a view
  change (`activation_key_guard.rs:1-20`). Up works as history only in an empty box or on an unchanged recalled entry
  (`bottom_pane/chat_composer_history.rs:406-432`). Paste marker: `bottom_pane/chat_composer.rs:522`. Panic hook:
  `tui.rs:669-675`. Resize: `transcript_reflow.rs:1-15`. Frame limit: `tui/frame_rate_limiter.rs:13`.
- **OpenCode (Go).** Uses Bubble Tea too, on the alternate screen (`opencode/cmd/root.go:120-123`). Rendered messages are
  cached by id and width (`opencode/internal/tui/components/chat/list.go:187-240`). The box gets the height of its area
  (`editor.go:239-246`). Panic helper: `opencode/internal/logging/logger.go:64-85`.
- **Pi.** Draft kept in `pi/packages/tui/src/components/editor.ts:514-536`; box height `:590-611`; paste marker `:1252-1267`;
  frame time `pi/packages/tui/src/tui.ts:861`; crash handler
  `pi/packages/coding-agent/src/modes/interactive/interactive-mode.ts:4722-4740`.

### The vault's failures, checked against Forge

| Vault note | Forge |
|---|---|
| `render-storm-during-streaming` | Partly. Writes are limited, but every delta wraps all text again (TU-5, and MS-8 in report 02) |
| `terminal-state-leaks-on-exit` | Handled for normal exits, SIGHUP and a panic in the turn; not for a panic in a worker (TU-8), and SIGTERM and SIGINT can hang (TU-9) |
| `full-redraw-replays-history` | Does not happen: history is never redrawn. The live part does leave copies on a resize |
| `render-output-exceeds-string-limit` | Does not apply: a JavaScript limit |
| `terminal-input-sequence-fragmentation` | Belongs to Bubble Tea. See open questions |

## What Forge already does well

- **A long conversation costs nothing.** After 2,000 printed blocks a key press costs 0.57 ms (measured, `Update` plus
  `View`; most of it is the text box itself).
- **Order is safe.** One print at a time, with a test (`TestUpdatePrintsOneQueuedBlockAtATimeInOrder`).
- **Closing the terminal window ends Forge cleanly.** SIGHUP stopped it in 20 of 20 tries.
- **The prompt box survives a busy moment.** Text typed during a turn stays, and an interrupt keeps what was streamed.
- **Questions pause the silence counter** through the `waiting_for_user` event (`agent_service.go:158-166`).
- **Leaving is careful:** queued output is printed first, an open question is released, the running phase gets time to end.

## Findings

### TU-1 · A question that opens while the person types can be answered by accident

- **Problem:** the prompt box accepts text during a turn. When a question arrives, the next key goes to the question. The
  cursor starts on the recommended choice, so one Enter accepts it.
- **Evidence:** `internal/cli/agentcommands/session_model.go:318-320` (opens at once), `session_keys.go:24-26`,
  `session_question.go:83-92`, `:248-250`. The signing question recommends "yes"
  (`internal/services/agent/agent_tools.go:327-335`), and so does accepting a simulation that has no thumbs down
  (`internal/services/verify/acceptance_service.go:401-416`). Reference: Codex waits for one second without typing
  (`codex/codex-rs/tui/src/bottom_pane/mod.rs:267`, `:903-910`).
- **Confirmed by probe:** with "one more thing" in the box, a confirm question arrived and Enter was pressed. The answer was
  `yes`; the draft was still in the box.
- **Consequence:** the person signs the contract, accepts a simulation or saves a memory without reading the question. These
  are the human gates of the product, and nothing on the screen says that it was an accident.
- **Fix:** remember when a key was last typed into the prompt box during a turn (`model.clock()`). If a question opened less
  than one second after that, ignore keys until one second after it opened, and show "A question opened while you were
  typing" as its reason line. Esc and Ctrl-C always work. No timer or goroutine is needed: compare times when a key comes.
- **Files:** `session_keys.go`, `session_model.go`, `session_question.go` in `internal/cli/agentcommands`.
- **Test:** `TestEnterTypedForTheDraftDoesNotAnswerANewQuestion` with a fake clock: no reply at once, a reply after the
  second Enter two seconds later, and an immediate reply when nothing was typed during the turn.
- Impact **high**, effort **S**, confidence **high**.

### TU-2 · A long question loses its top, so the person approves what they cannot read

- **Problem:** the screen ignores the terminal's height. The question, its reason, its choices and the running tool are one
  live block. When it is taller than the terminal, Bubble Tea drops the first rows: the question itself. They are not in the
  scrollback, and after the answer only the first 80 characters are kept.
- **Evidence:** `internal/cli/agentcommands/session_model.go:246-249` (height not stored), `session_question.go:269-314`,
  `:337-339`; bubbletea v1.3.10 `standard_renderer.go:182-188`. Long questions are real: all open research gaps are put in
  one question text (`internal/services/research/gap_service.go:1139-1150`, `:1198-1210`; up to 30 gaps, `:46-48`), a hand edit shows its
  whole diff as the reason (`internal/services/design/design_repair_service.go:572-575`), and the reflection lists its changes
  (`internal/services/agent/agent_reflection.go:249-265`). Reference: Pi gives its box a share of the screen height
  (`pi/packages/tui/src/components/editor.ts:590-611`).
- **Measured** at width 100 with made-up gaps of normal length: 4 gaps need 23 rows, 6 need 28, 8 need 32, 12 need 41. In the
  real binary, a question with 30 options on 24 rows showed neither the question nor the cursor.
- **Consequence:** on a 24-row terminal six gaps are enough. The recommended choice changes what Forge builds, and "refuse 2 3"
  needs the numbers that were cut off.
- **Fix:** store the height. When the panel would not fit, print the full question and reason, wrapped, to the scrollback with
  `model.Print` and show only the first line plus "the full question is above" in the panel. When the choices alone are too
  many, show a window of choices around the cursor with "… 12 more".
- **Files:** `internal/cli/agentcommands/session_model.go`, `session_question.go`, `session_view.go`.
- **Test:** with a 24-row window and an 8-gap question, the view has at most 24 rows, the choices and the cursor are in it,
  and the queued output holds every gap. With 30 options the row with the cursor is always in the view.
- Impact **high**, effort **M**, confidence **high**.

### TU-3 · The prompt box is one row high, so pasted and multi-line text is invisible

- **Problem:** the box starts at height 1 and nothing makes it grow, although the constant `maxInputRows = 8` shows that this
  was the plan. `MaxHeight = 8` also makes the text box refuse a new line once the text has 8 lines.
- **Evidence:** `internal/cli/agentcommands/session_model.go:30`, `:214-215` (the only calls); bubbles v0.21.0
  `textarea/textarea.go:1028`. References: Pi `editor.ts:590-611`, `:1252-1267`; OpenCode `editor.go:239-246`.
- **Seen in the real binary:** after pasting 20 lines the box looked **empty**. Enter then sent all 20 lines. A typed prompt
  longer than one row shows only the row with the cursor.
- **Consequence:** the person cannot check what they send. After a paste it looks as if nothing happened, so they paste again
  and send it twice. A workflow description is exactly the kind of long text that is pasted here.
- **Fix:** set `MaxHeight` to 0 (no limit on lines) and, after each key, set the height to the number of wrapped rows, from 1 to
  `maxInputRows`. Set it to the maximum before `Update` and shrink it after, so the box does not scroll its first row away.
  I tried this in a probe: 3 lines, a wrapped line and 15 lines were all drawn correctly, with the cursor row visible.
- **Files:** `internal/cli/agentcommands/session_keys.go`, `session_model.go`.
- **Test:** `TestPromptBoxGrowsWithPastedLines`: a 3-line paste shows 3 rows, 20 lines show the last 8, Ctrl-J still adds a line,
  and the box is one row again after sending.
- Impact **high**, effort **S**, confidence **high**.

### TU-4 · Up deletes the draft

- **Problem:** Up recalls history whenever the text has one logical line, even when it is drawn on several rows. The draft is
  not saved. Down past the newest entry empties the box. And once a recalled prompt has two lines, Up and Down only move the
  cursor, so older entries cannot be reached.
- **Evidence:** `internal/cli/agentcommands/session_keys.go:42-46`, `:137-152`. References: Pi
  `pi/packages/tui/src/components/editor.ts:514-536`; Codex `chat_composer_history.rs:406-432`.
- **Seen in the real binary:** a 130-character draft, then Up, then Down: the box was empty.
- **Consequence:** one key press loses a carefully written prompt, with no undo.
- **Fix:** add `historyDraft string`. Save the box's text when recall starts (`historyIndex == len(History)`) and put it back
  when Down returns there. Recall also when the box still holds an unchanged history entry, whatever its number of lines.
- **Files:** `internal/cli/agentcommands/session_keys.go`, `session_model.go`.
- **Test:** `TestUpThenDownBringsTheDraftBack`, and one that recalls past a two-line entry.
- Impact **medium**, effort **S**, confidence **high**.

### TU-5 · A long answer cannot be read from its start until it is finished

- **Problem:** the whole answer stays in the live part until the model call ends. When it is taller than the terminal, only its
  last rows are visible, and scrolling up does not help because the earlier rows were never printed. Each delta also cleans
  and wraps the whole answer again.
- **Evidence:** `internal/cli/agentcommands/session_view.go:35-37`, `session_model.go:296-300`, `:476-482`. Reference: Codex
  `codex/codex-rs/tui/src/streaming/controller.rs:1-12`. Vault: `terminal-scrollback-tui`.
- **Seen in the real binary:** 60 lines at about 16 lines a second. In the middle, the screen and its scrollback held lines 37
  to 51 only; all 60 appeared at the end.
- **Measured** (`Update` plus `View`, width 100, one word per delta): 1,000 deltas 0.17 s, 2,000 0.58 s, 4,000 2.2 s, 8,000
  8.8 s, with 1.7 ms for the last one. This is wasted work, not a visible stall. Report 02 (MS-8) has the same for reasoning.
- **Consequence:** the person waits for the end of an explanation before they can start reading it.
- **Fix:** when the streamed text contains a blank line, print everything before the last one and keep only the rest live. When
  there is no blank line and the live text is taller than the space, cut at the last line break. Only the first piece gets
  the bullet. This keeps ADR 0009's rule: finished blocks go to the scrollback. It also keeps the cost per delta small.
- **Files:** `internal/cli/agentcommands/session_model.go`, `session_render.go`.
- **Test:** after "first\n\nsecond" the first paragraph is in the queued output and the view holds only the second; at the end
  the printed text is complete, in order and has one bullet.
- Impact **medium**, effort **M**, confidence **high**.

### TU-6 · "Still working" is printed into an answer that is streaming

- **Problem:** only phase events reset the 15-second counter. Text and reasoning from the chat model do not, so Forge calls
  itself silent while words appear on the screen.
- **Evidence:** `internal/cli/agentcommands/session_model.go:294-298`, `:335-344`, `:352-353`;
  `session_command.go:202-215` (deltas do not touch the heartbeat), `:257-262` (it ends the line);
  `internal/services/shared/heartbeat.go:51-72`.
- **Seen in the real binary:** `forge -p` with a 40-second answer printed `Still working: working (15 s)` and
  `Still working: working (31 s)` in the middle of a sentence, each followed by a new bullet. On the screen, 60 seconds of steady
  reasoning left four such lines in the scrollback (probe).
- **Consequence:** a script that reads the answer from `forge -p` gets a broken text. On the screen it is noise that says the
  opposite of what the person sees.
- **Fix:** add `NoteActivity()` to `types.Heartbeat`, which calls the existing `touch`. Call it from both kinds of deltas in the
  screen and in the print observer. The mutex is already there.
- **Files:** `internal/types/services_shared.go`, `internal/services/shared/heartbeat.go`, `session_model.go`,
  `session_command.go`.
- **Test:** 60 seconds of deltas on a fake clock print no heartbeat; 15 seconds of real silence after them print one. The same
  for the print observer.
- Impact **medium**, effort **S**, confidence **high**.

### TU-7 · Installing the AI helper shows nothing and cannot be stopped

- **Problem:** after "yes" to "Install Forge's AI helper now?", `npm ci` runs with a limit of 10 minutes. The screen is not
  marked busy, so there is no spinner, no text and no Esc. The cancel function is not kept.
- **Evidence:** `internal/cli/agentcommands/session_keys.go:68-71`, `session_model.go:184-198`;
  `internal/services/shared/setup_check_service.go:20`, `:504-506`. `/compact` does it right (`session_keys.go:270-282`).
- **Confirmed by probe:** after "yes" the only output is the answer line, `Busy` is false and Esc cancels nothing.
- **Consequence:** the first thing a new user sees after a fresh install can be a screen that seems frozen. A prompt typed then
  is answered with the old "missing" list, although the repair is running.
- **Fix:** copy `BeginCompaction`: `beginWork`, keep the cancel function, print "Installing Forge's AI helper… (esc to stop)", start
  the spinner, and call `endWork` when it finishes.
- **Files:** `internal/cli/agentcommands/session_model.go`.
- **Test:** after "yes" the screen is busy and shows the line; Esc cancels the context; the finish message ends the work.
- Impact **medium**, effort **S**, confidence **high**.

### TU-8 · A panic in a worker goroutine leaves the terminal broken and ends the chat

- **Problem:** Bubble Tea catches a panic only in goroutines it started. Forge starts others, and there is no `recover` in the
  repo. A panic in the turn itself is caught, but it ends the program with a message about something else.
- **Evidence:** `internal/services/shared/parallel_runner.go:41-61` (used by research, build and bench);
  `internal/cli/agentcommands/session_keys.go:193-197`, `session_command.go:98-100`. References: Codex
  `codex/codex-rs/tui/src/tui.rs:669-675`; OpenCode `opencode/internal/logging/logger.go:64-85`. Vault: `terminal-state-leaks-on-exit`.
- **Confirmed** with a build that panics on purpose: from a `RunBounded` task the terminal stayed in raw mode (`-icanon -echo
  -isig -opost`) with a hidden cursor. From the turn, the terminal was fine and the last line was `Error: could not write the
  question: program was killed: program experienced a panic`.
- **Consequence:** the person's shell shows no typing until they run `reset`, and the conversation, which is only in memory, is
  gone. I know of no input that causes a panic today, so this is a safety net.
- **Fix:** in `runOneTask`, recover and return a typed `ErrTaskPanicked` with the value; the caller treats it like any failed
  task. In `startTurn`, recover and return `TurnFinishedMessage` with a typed error, so the chat goes on. Log the stack.
- **Files:** `internal/services/shared/parallel_runner.go`, `internal/apperrors/sharederrors/`,
  `internal/cli/agentcommands/session_keys.go`.
- **Test:** `TestRunBoundedTurnsAPanicIntoThatTasksError` (the other tasks finish), and a turn whose service panics ends with an error
  line and accepts the next prompt.
- Impact **low**, effort **S**, confidence **high** for the mechanism.

### TU-9 · A SIGTERM or SIGINT from outside can hang Forge with the terminal in raw mode

- **Problem:** two parts listen for the same signal. Forge cancels its context, which ends Bubble Tea's event loop. Bubble Tea's own
  handler then tries to send a message to that loop and waits forever, and the shutdown waits for the handler.
- **Evidence:** `internal/cli/execute.go:45-47`; `internal/cli/agentcommands/session_command.go:90-92` (context given, signal handler
  left on); bubbletea v1.3.10 `tea.go:273-303` (a send without a way out), `:131`, `:814` (the wait). Vault:
  `terminal-state-leaks-on-exit`.
- **Measured** with the real binary, idle screen: SIGTERM hung in 2 of 20 tries, SIGINT in 14 of 60, SIGHUP in 0 of 20. The terminal
  was still raw, and a second SIGINT did not stop it (6 of 6 tries), although the comment in `execute.go:42-44` promises that. The stack dump shows `handleSignals` and the waiting shutdown.
- **Consequence:** `kill`, a supervisor or a script that stops Forge leaves a stuck process and an unusable terminal. Ctrl-C typed on
  the screen is not affected: it arrives as a key, not as a signal.
- **Fix:** add `tea.WithoutSignalHandler()` to `tea.NewProgram`. Forge's context already does the job. With this one change
  SIGTERM, SIGINT and SIGHUP each stopped Forge in 40 of 40 tries.
- **Files:** `internal/cli/agentcommands/session_command.go`.
- **Test:** run the program with a fake terminal and a signal context, send SIGTERM many times over, and expect every run to end
  within 2 seconds. A single run proves little, because the bug is a race.
- Impact **medium**, effort **S**, confidence **high**.

## Already covered by other reports

- **Escape codes in questions** (SI-2 in report 13). I can add proof from the real binary: a question sent as "Delete all?",
  an erase-line code and "Keep everything?" was shown as "Keep everything?", and it changed the window title. The plain
  terminal prompter cleans the same text (`internal/cli/sharedcommands/terminal_prompter_render.go:26-28`).
- **Reasoning is wrapped again for each delta** (MS-8 in report 02).
- **No message can be sent while a turn runs** (AL-5 in report 01). If that is built, TU-1 becomes more important.

## Does not apply

- **Full-screen mode, in-app search, mouse, collapsible blocks:** ADR 0009 chose the terminal's scrollback on purpose.
- **Cached rendering per message (OpenCode):** Forge never draws a finished message again.
- **A frame limiter of our own:** Bubble Tea already limits writes. Making the live part small (TU-5) solves the rest.
- **Images, editor modes, themes, plugin shortcuts:** not needed to build workflows.

Small things seen, not worth a finding:

- Making the window narrower leaves old copies of the live part in the scrollback. While streaming, eight quick steps left
  about eight copies. Nothing is lost. Codex clears and prints the history again, which is a lot of code for a cosmetic gain.
- `truncateText` counts characters, not columns, so a cut Chinese line can still be two rows long (`session_render.go:266-273`).
- The answer box of an open question keeps its old width after a resize (`session_question.go:48`).

## Open questions

- **Split Esc over SSH.** The vault describes an arrow key that arrives in two parts and is read as Esc, which would interrupt a
  turn. Bubble Tea v1 reads the input, and I did not reproduce it.
- **Prompt history between sessions.** Codex keeps it in a file. ADR 0009 keeps the chat in memory only. Whether people miss it is
  a product question; a file of prompts would also need the secret redactor.
- **Ctrl-Z does nothing** on the screen. Pi supports it. I do not know if anyone needs it here.
- **How often a real run has six or more open gaps** was not checked. The row counts in TU-2 use made-up texts.
- **Windows** was not tested.
