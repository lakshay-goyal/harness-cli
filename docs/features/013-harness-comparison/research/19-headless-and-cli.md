# 19 - Headless mode and CLI ergonomics

## In short

`forge -p` works for a person who watches it. It is not yet safe for a script, although the README offers it "for scripts".
Text piped into it is taken as the answer to the agent's first question, and that answer is saved for good. The exit code is 0
when a step was refused, when verify is blocked, and when a question had nobody to answer it. Thinking, tool lines, questions
and the answer all go to stdout, so a script cannot pick out the result. Two signal bugs were reproduced: a waiting question
ignores the first Ctrl-C or SIGTERM, and the chat screen sometimes hangs for ever on SIGTERM. `forge login` shows the API key on
the screen, while the login box in the chat hides it. The base is good, though: typed exit codes, clean usage errors, a setup
check before any money is spent, and a clean stop during a model call.

All runs below used a build of today's code, a local fake model server and `FORGE_CORE=scripted`. No paid call was made.

## How Forge works today

- **Start.** `cli.Execute` loads the config, builds the app, and turns SIGINT, SIGTERM and SIGHUP into a cancelled context.
  After the first signal the normal handling is back, so a second one should kill (`internal/cli/execute.go:30-49`).
- **Choosing the mode.** `-p` runs one turn. Without `-p`, both ends must be a terminal, or Forge prints the help and exits 0
  (`internal/cli/agentcommands/session_command.go:50-66`, decision D1690). "Terminal" means "character device"
  (`session_command.go:147-157`), and that is also true for `/dev/null`.
- **Commands.** A user has only `forge`, `forge -p` and `forge login`; every other word exits 2
  (`internal/cli/root_command.go:29-66`, decision D1697, owner request).
- **`forge -p`.** The setup check runs first and exits 9 when something is missing (`session_command.go:107-113`). Then one turn
  runs with a `TerminalPrompter` on stdin and a `printObserver` on stdout (`:114-134`). The turn's error is the only thing that
  sets the exit code (`:130-134`).
- **Questions.** `TerminalPrompter` always says that a person answers
  (`internal/cli/sharedcommands/terminal_prompter.go:49`) and reads the next line of stdin with a plain blocking read (`:115-131`).
  `ask_user` saves the answer in the project (`internal/services/agent/agent_tools.go:986-992`).
- **Tool failures.** A failing tool is text for the model, not a failed turn
  (`internal/services/agent/agent_toolbox.go:93-113`). The turn ends without an error as soon as the model answers without a
  tool call (`internal/services/agent/agent_service.go:181-184`).
- **Errors.** Printed once on stderr, with secrets removed (`internal/cli/sharedcommands/command_output.go:24-27`). Exit codes 0
  to 10 have names, and the comment says scripts and CI can rely on them (`internal/apperrors/sharederrors/exit_codes.go`).

## How the others do it

| | Forge `-p` | Codex `exec` | OpenCode (Go) `-p` | Pi `-p` / `--mode json` / `--mode rpc` |
|---|---|---|---|---|
| stdout | everything | final message only (or JSONL) | final message only (text or JSON) | final text; or JSONL events |
| Progress | stdout | stderr | spinner | not shown in text mode |
| Prompt from stdin | no | yes, with `-` or when piped | no | yes, when piped |
| Piped text next to a prompt | becomes answers | added to the prompt in a `<stdin>` block | ignored | put before the prompt |
| Question without a person | read from stdin | refused at once | permissions approved by itself | no dialogs in print mode |
| Exit code | 0 unless the turn itself fails | 1 when an error was seen or output was cut | 1 on error, 0 when cancelled | 1 on error, abort or a cut answer; 143 / 129 on signals |
| Machine output | none | `--json`, `--output-schema`, `-o FILE` | `-f json` | `--mode json`, RPC |
| Version | none for users | `--version` | `-v` | `--version` |

Details:

- **Codex.** The human output writes progress to stderr (`codex/codex-rs/exec/src/event_processor_with_human_output.rs:78-460`)
  and the last message to stdout unless both are terminals (`:489-530`, `:629-635`). Stdin rules: `exec/src/cli.rs:134-138`,
  `exec/src/lib.rs:2964-3050`. A question from the model is refused with a clear reason (`lib.rs:2781-2791`). An error that was seen
  gives exit 1 (`lib.rs:1867-1868`). SIGINT and SIGTERM both interrupt the running turn (`lib.rs:1441-1457`). Events have typed
  names such as `turn.completed` with usage (`exec/src/exec_events.rs:12-36`).
- **OpenCode (Go).** One JSON object with the final text (`opencode/internal/format/format.go:78-98`). It approves every
  permission in this mode (`opencode/internal/app/app.go:128-129`), and a cancelled run returns success (`:137-141`). Neither is
  worth copying. Its help has examples (`opencode/cmd/root.go:30-48`).
- **Pi.** A pipe on either end means print mode (`pi/packages/coding-agent/src/main.ts:110-123`), and piped text joins the first
  prompt (`:86-100`, `:991-998`). Print mode writes the final text and exits 1 on an error, an abort or an answer that hit the
  length limit (`src/modes/print-mode.ts:145-168`). JSON events carry only the new text
  (`src/modes/json-event.ts:40-62`). Stray output is moved to stderr (`src/core/output-guard.ts:45-70`). A typed key is not shown
  (`src/cli/auth-terminal.ts:32-75`).

### The vault's failures, checked against Forge

| Failure note | Forge |
|---|---|
| `approval-wait-without-responder` | Partly happens: a pipe that stays open and empty waits for ever (HE-1, HE-3) |
| `headless-protocol-stream-corruption` | No protocol to break, but stdout has several writers and no clean result (HE-5) |
| `quadratic-event-stream-output` | Does not happen: only new text is printed. Keep it so when JSON is added |
| `terminal-state-leaks-on-exit` | Happens on SIGTERM (HE-4). SIGHUP and normal exits are fine |
| `dangerous-command-under-never` | Handled: without a person, signing and approvals fail closed |
| `shell-waits-on-inherited-stdin` | Child processes are the subject of report 17. Here Forge itself is the one that waits (HE-3) |
| `interrupt-rpc-hangs-on-finished-turn` | Does not apply: there is no interrupt request |

## What Forge already does well

- Ten named exit codes. The other three only use 0 and 1 for a failed run.
- The setup check runs before the first model call and names the command that fixes each item, with the program's full path.
- Usage mistakes exit 2 with one line on stderr and nothing on stdout.
- SIGTERM during a model call ended the run in 0.09 s with exit 10 and a saved episode (measured).
- The key is never taken from a flag, and a key typed as an argument is not repeated.
- The heartbeat shows life after 15 silent seconds. Plain output has no colour codes.

## Findings

### HE-1 - Text piped into `forge -p` becomes the saved answer to a question

- **Kind:** bug. **Impact:** high. **Effort:** M. **Confidence:** high.
- **Problem:** with Codex and Pi, `cat notes.txt | tool -p "..."` gives the notes to the model as context. In Forge the model
  never sees them. They wait on stdin, and the first question takes the first line as its answer. Because a question with options
  also takes free text, almost any line is valid. The answer is then saved and is never asked again.
- **Evidence:** `internal/cli/agentcommands/session_command.go:120-121`; `internal/cli/sharedcommands/terminal_prompter.go:49`,
  `:115-131`; `internal/services/agent/agent_tools.go:978-992`. Reference: `codex/codex-rs/exec/src/lib.rs:3011-3050`,
  `pi/packages/coding-agent/src/main.ts:991-998`.
- **Probe:** a two-line log was piped into `forge -p "zzask explain this log"`. To "How often should it run?" Forge recorded
  `ERROR line one of my log`. `.forge/config.json` held it, and the next run without a pipe used it again: "the user gave this answer
  earlier". A pipe that stays open and sends nothing makes Forge wait without a limit.
- **Consequence:** a wrong requirement enters the project silently and stays. The input the user meant to give is lost.
- **Fix:** give stdin one clear job. (1) `-p -` reads the whole prompt from stdin. (2) New flag `--answers <file>`, using the
  existing `prompteradapters.NewAnswerFilePrompter`; `--answers -` keeps today's line-by-line answers. (3) When stdin is not a
  terminal and neither is given, use a small prompter that answers `AsksPerson() == false` and returns a typed error, so the
  phases take their existing "no person" path. (4) `isTerminal` must not accept `/dev/null` (compare with `os.SameFile`).
  This changes one line of ADR 0009 ("questions are read from stdin"), so the ADR needs an amendment. The trials that pipe
  answers (D167) then add `--answers -`.
- **Files:** `internal/cli/agentcommands/session_command.go`, `internal/cli/sharedcommands/terminal_prompter.go`,
  `internal/adapters/prompteradapters/`, `internal/apperrors/sharederrors/prompter_errors.go`, `README.md`,
  `docs/decisions/0009-forge-agent-session.md`.
- **Test:** in `tests/internal/cli/agentcommands/session_command_test.go`: piped text without a flag is never an answer, and nothing
  is saved; `-p -` sends the piped text as the prompt; `--answers -` answers in order.

### HE-2 - `forge -p` exits 0 when the work failed or needs a person

- **Kind:** bug. **Impact:** high. **Effort:** M. **Confidence:** high.
- **Problem:** only an error of the turn itself changes the exit code. A refused step, a blocked phase and an unanswered question
  all become text for the model. The model then writes a polite last message, and Forge reports success. `run_verify` even returns a
  blocked report as a normal tool result, so not even the tool is marked as failed.
- **Evidence:** `internal/cli/agentcommands/session_command.go:130-134`; `internal/services/agent/agent_service.go:181-184`;
  `internal/services/agent/agent_toolbox.go:93-113`; `internal/services/agent/agent_tools.go:762-769` (blocked verify). The
  promise: `internal/apperrors/sharederrors/exit_codes.go` ("Scripts and CI can rely on these numbers"). Reference:
  `codex/codex-rs/exec/src/lib.rs:1867-1868`, `pi/packages/coding-agent/src/modes/print-mode.ts:145-168`.
- **Probe:** `run_build` refused with "no forge project found", then a last message: exit 0. `ask_user` with closed stdin, then a
  last message: exit 0. The blocked verify case is from reading the code.
- **Consequence:** `forge -p "..." && next-step` goes on after a failure. Cron and CI show green for a workflow that was never
  built or needs an answer or a credential.
- **Fix:** after a turn without an error, print mode checks two facts. (1) A question had nobody to answer it: return a new typed
  error that holds the question text, exit 7. (2) `services.PhaseService.CurrentState()` has a blocked phase, or the last call
  of a stage tool in this turn failed: return a typed error with the phase or tool name and that error's own exit code (7 for
  blocked). For this, `types.ToolResult` keeps the exit code and error code that `errorToolResult` drops today. A failed
  read of a file must not count. The chat screen does not change. Reports 01 and 02 cover a cut or empty model answer.
- **Files:** `internal/cli/agentcommands/session_command.go`, `internal/types/services_agent.go`,
  `internal/services/agent/agent_toolbox.go`, `internal/apperrors/agenterrors/`, `docs/architecture/errors-and-validation.md`.
- **Test:** command tests with a fake agent: a failed `run_build` followed by an answer exits with the build error's code; an
  unanswered question exits 7; a failed `run_build` followed by a good one exits 0; a failed `read_project_file` exits 0. One e2e
  test with the fake chat server.

### HE-3 - A waiting question ignores the first Ctrl-C and SIGTERM

- **Kind:** reliability. **Impact:** medium. **Effort:** S. **Confidence:** high.
- **Problem:** the signal only cancels the context. `TerminalPrompter.Ask` and the prompts of `forge login` sit in a blocking read
  that does not look at the context.
- **Evidence:** `internal/cli/execute.go:42-48`; `internal/cli/sharedcommands/terminal_prompter.go:115-131`;
  `internal/cli/sharedcommands/login_command.go:193-208`. Reference: Pi's reader takes an abort signal
  (`pi/packages/coding-agent/src/cli/auth-terminal.ts:32-60`).
- **Probe:** `forge -p` waiting on a question was still alive 5 s after SIGINT, and the same after SIGTERM. The second signal
  killed it without clean-up (status -2 and -15). In `forge login` the first Ctrl-C printed `^C` and nothing happened.
- **Consequence:** Ctrl-C looks broken. A CI runner or service manager sends SIGTERM once, waits, then sends SIGKILL: the run
  ends without exit code 10, without a saved episode and without closing the helper or the open phase.
- **Fix:** in the prompter, read each line in one goroutine with a channel of size 1 and `select` on that channel and
  `ctx.Done()`; return the cancelled error (exit 10) at once. Keep a pending read for the next question, so that no line is lost.
  Share the helper with `forge login`. ADR 0005 needs one line for this goroutine.
- **Files:** `internal/cli/sharedcommands/terminal_prompter.go`, `internal/cli/sharedcommands/login_command.go`,
  `docs/decisions/0005-bounded-concurrency.md`.
- **Test:** `Ask` on an `io.Pipe` that never sends returns the cancelled error soon after the context is cancelled; the same for
  login; two questions in a row still get lines one and two.

### HE-4 - SIGTERM sometimes hangs the chat screen for ever and leaves the terminal broken

- **Kind:** bug. **Impact:** medium. **Effort:** S. **Confidence:** high.
- **Problem:** two parts of the program handle the same signal. Forge cancels the context it gave to Bubble Tea, and Bubble Tea's
  own handler wants to send a quit message. When the context wins, nobody reads that message any more. The handler waits for a
  reader, and the shutdown waits for the handler.
- **Evidence:** `internal/cli/agentcommands/session_command.go:90-91` (`WithContext`, and Bubble Tea's handler left on) with
  `internal/cli/execute.go:45`. Bubble Tea v1.3.10, `tea.go:284-309` (handler) and `:810-814` (shutdown waits). The goroutine dump of
  a hung run shows exactly these two places. Vault: `terminal-state-leaks-on-exit`.
- **Probe (measured):** an idle chat on a pseudo-terminal, SIGTERM after about 1 s. It hung in 7 of 60 runs. A hung process
  ignored two more SIGTERM, one SIGINT and a typed Ctrl-C; only SIGKILL ended it. Echo and line mode of the terminal were still
  off. SIGHUP: 0 of 20 hung. With the one-line fix below, built as an overlay outside the repo: 0 of 40 hung.
- **Consequence:** after `kill`, a tmux or service stop, or a shutdown, a Forge process can stay behind. The terminal then shows no
  typed text until `reset`. An interrupted paid turn is not closed properly.
- **Fix:** pass `tea.WithoutSignalHandler()` to `tea.NewProgram`. `cli.Execute` already owns the signals, and Ctrl-C is a key
  press while the screen runs.
- **Files:** `internal/cli/agentcommands/session_command.go`.
- **Test:** an e2e or command test with a pseudo-terminal needs a new dependency. A simple option: move the program options into
  one small function, start a program with these options, a pipe as input and a context, send SIGTERM to the test process with
  `signal.NotifyContext` active, and expect `Run` to return within 2 s, 50 times in a row.

### HE-5 - A script cannot get the result: everything is mixed on stdout

- **Kind:** ux. **Impact:** medium. **Effort:** M. **Confidence:** high.
- **Problem:** thinking, tool calls, cut tool results, progress, heartbeats, questions and the answer are one plain text stream on
  stdout. There is no quiet mode and no JSON. Since D1697, `forge exec --json`, which had a full result object, is closed to users.
- **Evidence:** `internal/cli/agentcommands/session_command.go:120-122`, `:187-293`. The result type exists:
  `internal/types/adapters_event_adapters.go:11-33`. References: `codex/codex-rs/exec/src/event_processor_with_human_output.rs:489-535`,
  `pi/packages/coding-agent/src/modes/print-mode.ts:145-168`, `opencode/internal/format/format.go:78-98`.
- **Consequence:** `answer=$(forge -p "...")` holds the model's thoughts and the tool log. To learn the state, the cost or the
  report's path, a script must read text that can change in any release, or read files under `.forge/`.
- **Fix:** (1) The agent's answer text goes to stdout; thinking, tools, progress, heartbeats and questions go to stderr. In a terminal
  it looks the same. (2) A `--json` flag for `-p` that prints one object at the end: `status` (done, needs_person, failed),
  `exit_code`, `answer`, `question`, `phases`, cost and unknown-cost tokens, `report_path`. Build it from a DTO and a mapper; do not
  stream events until someone needs them. This keeps D1697: no phase command comes back. ADR 0009 says that `-p` "prints plain
  lines", so note the change there. Two tests that look for progress in stdout must look in stderr.
- **Files:** `internal/cli/agentcommands/session_command.go`, `internal/dtos/shareddtos/` and `internal/mappers/sharedmappers/`
  (there is no agent folder yet), `README.md`, `docs/decisions/0009-forge-agent-session.md`.
- **Test:** with a fake agent, stdout holds only the answer and stderr holds the tool lines; with `--json`, stdout is one JSON
  object also when the turn fails, and the exit code equals its `exit_code`.

### HE-6 - `forge login` shows the API key while it is typed or pasted

- **Kind:** safety. **Impact:** medium. **Effort:** S. **Confidence:** high.
- **Problem:** the key is read with a normal line read, so the terminal shows it. The login box in the chat hides it on purpose;
  its comment says "The key never reaches the scrollback".
- **Evidence:** `internal/cli/sharedcommands/login_command.go:93-98`, `:240-253` against
  `internal/cli/agentcommands/session_keys.go:300-305`. Reference: `pi/packages/coding-agent/src/cli/auth-terminal.ts:32-75`; Codex
  takes a key only through a pipe (`codex/codex-rs/cli/src/login.rs:399-401`).
- **Probe:** on a pseudo-terminal the output held `OpenRouter API key (...): sk-or-v1-SECRETTYPED`.
- **Consequence:** the first command every user runs leaves a paid key in the scrollback, in screen shares and in terminal
  recordings. The final message shows a masked key, which suggests that it was protected.
- **Fix:** on a terminal, read the key line without echo; piped input stays as it is. `github.com/charmbracelet/x/term` is already in
  the module graph (indirect) and has a password read, but using it directly needs an ADR line. Without a new direct dependency:
  let `forge login` on a terminal use the masked `textinput` that `agentcommands` already has. Print "(hidden while you type)".
  Ctrl-C must turn echo on again, so build this together with HE-3.
- **Files:** `internal/cli/sharedcommands/login_command.go`, `docs/decisions/0009-forge-agent-session.md` (or a new ADR), `README.md`.
- **Test:** the key reader is an injected function; a test checks that a terminal uses the hidden reader and a pipe uses the line
  reader, and that the output never holds the key.

### HE-7 - Messages and signed contracts name commands that users cannot run

- **Kind:** ux. **Impact:** medium. **Effort:** S. **Confidence:** high.
- **Problem:** since D1697 users have only `forge`, `forge -p` and `forge login`, but texts still name the old commands. The worst
  one: when the person says nothing about failure notices, the default written into the contract is `forge status`.
- **Evidence:** `internal/services/intake/intake_service.go:42`, `:1572`, `:2642` and `internal/assets/intent_slots.yaml:17` (`forge
  status`); `internal/apperrors/sharederrors/prompter_errors.go:71` (`--answers <file>`, also after Esc, see AL-4);
  `internal/services/intake/intake_service_guards.go:817` (`run "forge intake" again`);
  `internal/apperrors/designerrors/data_handling_disclosure_errors.go:49`, `:67`, `:86` (`run forge design pick`);
  `internal/apperrors/deployerrors/deploy_errors.go:183` (`run forge build`).
- **Probe:** closed stdin gave "pass an answer file with --answers <file>" although `forge -p` has no such flag. A user's
  `forge status` exits 2, as `tests/e2e/agent_session_e2e_test.go` also checks.
- **Consequence:** the person is told that failures appear in a command that does not exist, so a broken workflow can go unnoticed.
  The model repeats the dead advice in chat.
- **Fix:** change the default of `failure_notify` to words that are true today, for example "the failure log in the project folder"
  (feature 012, D118, defines `logs/failures.log`), and accept the old value when loading. Rewrite the errors that agent tools
  can return to say what to ask Forge in the chat. Errors that only internal commands return can stay.
- **Files:** the files above.
- **Test:** a test over the errors that agent tools return and over the default contract: no text matches `forge <word>` except
  `forge login`, and no text names a flag that the root command does not have.

### HE-8 - Small first-run stumbles: `forge "my goal"`, `--version` and a help without examples

- **Kind:** ux. **Impact:** low. **Effort:** S. **Confidence:** high.
- **Problem:** (a) `forge "email me a digest"` says `unknown command "email me a digest" for "forge"` and does not mention `-p`.
  (b) `echo goal | forge` prints the help and exits 0, so a script thinks that it worked. (c) No user can print the version outside
  the chat: `--version` is an unknown flag. (d) The help has no example and does not say that `-p` needs a prompt or how to give
  answers.
- **Evidence:** `internal/cli/sharedcommands/command_usage_errors.go:19`, `:66-71`;
  `internal/cli/agentcommands/session_command.go:62-64`; `internal/cli/root_command.go:29-42`; `internal/version/`. References:
  `opencode/cmd/root.go:30-48`, `pi/packages/coding-agent/src/cli/args.ts:397-401`.
- **Probe:** all four were run; exits 2, 0, 2 and 0.
- **Consequence:** the most natural first try fails with a confusing text, and a bug report cannot name the version.
- **Fix:** when an unknown word holds a space, add: `to run one prompt use: forge -p "..."`. Set Cobra's `Version` field, which adds
  the flag and not a command, so D1697 holds. Add an `Example` block with the chat, `-p` and `forge login`. Keep the help for a
  pipe without `-p` (D1690), but exit 2 when stdin is a pipe with nothing asked; this narrows D1690, so record it.
- **Files:** `internal/cli/root_command.go`, `internal/cli/sharedcommands/command_usage_errors.go`,
  `internal/cli/agentcommands/session_command.go`.
- **Test:** command tests for the hint, for `--version` with exit 0, and for the example text.

## Does not apply

- **RPC mode, app server, editor protocols.** Nobody embeds Forge today, and one local agent session is its product. A single JSON
  result (HE-5) covers scripts. Do not build a protocol first.
- **`--output-schema`.** Forge's real results are typed files under `.forge/`, not the model's last message.
- **Refusing to run outside a git repository, sandbox flags.** The agent has no shell and no free file writes.
- **Approving everything in headless mode** (OpenCode Go). It would sign contracts and accept spending without a person.
- **Extensions that print to stdout, output guards.** Forge has no plugins inside its process.
- **CI integrations on repository events.** Not a goal of the product.

## Open questions

- **Slow start on terminals that do not answer.** Bubble Tea asks the terminal for its background colour when the program loads, for
  every command, `--help` included. On a pseudo-terminal that never answers, `forge --help` took 5.12 s (0.15 s with
  `TERM=dumb`), and Ctrl-C in that time kills at once. Real terminals answer. I did not check which CI systems give such a terminal.
- **`forge -p ... | head`.** The process dies from the closed pipe (status 141) and that turn has no episode. This is normal Unix
  behaviour, but a paid phase would stop in the middle. Moving progress to stderr (HE-5) makes it rarer.
- **Going on after a question.** Each `forge -p` is a new conversation; only the project files carry over. SE-2 in report 14 covers
  saving the conversation. A `--continue` flag would only make sense after that.
- **Deploying.** The agent says that the workflow is "ready to deploy" and never deploys, and users have no deploy command
  (feature 007, README). I could not find what a user of a non-n8n framework is told to do next, beyond `SETUP.md`.
- **Signals during a long phase.** I tested SIGTERM during a model call and during a question, not during a real research or build.
