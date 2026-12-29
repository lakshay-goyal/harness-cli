# 01 · The agent loop

Topic: turn structure, stop conditions, step cap, loop detection, interrupts, dangling tool calls, cut-off answers,
steering while a turn runs. Vault group: `Failures/01-loop`, `Concepts/01-loop`.

Paths without a prefix are in harness-cli. `codex/`, `opencode/` and `pi/` are the three local clones; "vault" is
harness-learning. "Probe" means a small Go test I wrote in the scratchpad and ran against the real agent service with a
fake model or a local HTTP server; nothing was added to the repo and no paid model was called.

## In short

Forge's loop is small, readable and already safe in the places where many harnesses broke: every tool call always gets a
result, Esc reaches the model stream and the tools, a stream without an ending is an error, and there is a step cap and a
repeated-failure guard that Codex, OpenCode (Go) and Pi do not have. The weak side is how a model call *ends*. Forge reads
the finish reason and then never uses it, so a cut-off or empty answer counts as a finished turn. A connection that drops
after the first streamed token, or an error sent inside the stream, ends the turn with no retry, and a stream that goes
silent never ends at all. After Esc the model is not told that the person stopped it; for research it is even told to run
the paid step again. The person also cannot send a correction while a long turn runs, which Codex and Pi both allow.

## How Forge works today

- **Start.** Enter calls `submitPrompt`, then `startTurn` runs `RunTurn` on a Bubble Tea command with its own cancellable
  context (`internal/cli/agentcommands/session_keys.go:155-199`). `forge -p` calls the same `RunTurn` once
  (`internal/cli/agentcommands/session_command.go:106-135`).
- **Loop.** `runAgentLoop`: keep the context small, call the model, add the answer, stop when it has no tool call, else run
  the tools in order and go round again (`internal/services/agent/agent_service.go:171-204`).
- **Stop conditions.** No tool call (`:181`), a model error (`:177`), Esc (`:187`), the person says no at the step limit
  (`:198`), or no person can answer at the step limit (`:208-211`, exit code 7).
- **Step cap.** 25 model calls per prompt, then "Continue?" with default No (`:28`, `:207-226`). Decided in feature 012
  (`docs/features/012-harness-quality/slices/10-tool-limits.md:35`, ledger S10-043).
- **Repeated-failure guard.** A tool is refused after the same error twice in a row, or four errors in a row
  (`internal/services/agent/agent_service_guards.go:55-63`, decisions D148, D163, D166 of feature 012).
- **Interrupt.** Esc cancels the turn's context (`session_keys.go:117-121`). Tools not started yet get "not run: the user
  interrupted the agent" (`agent_service.go:475-489`). An open question is released (`session_bridge.go:109-118`).
- **Cut-off stream.** No `[DONE]` and no finish reason is an error (`internal/adapters/openrouteradapters/chat_client.go:234`).
- **Retry.** Two retries (1 s, 3 s) for a timeout, reset, 429 or 5xx, only when nothing streamed yet
  (`agent_service.go:287-303`, D167 item 4).
- **Typing while busy.** Enter is refused with "Forge is still working"; the text stays in the box (`session_keys.go:160-163`).

## How the others do it

| Question | Forge | Codex | OpenCode (Go clone) | Pi |
|---|---|---|---|---|
| Step cap | 25, then ask | none | none | none |
| Repeated-call guard | failing calls only | none | none (vault: the TypeScript version asks after 3 identical calls) | none |
| Answer cut at the output limit | finish reason ignored | error shown to the user | loop ends; calls are run but their results are not fed back | every tool call is failed with "re-issue"; a visible stop reason |
| Stream drops after text | turn ends | up to 5 stream retries | turn ends | retried as a transient error |
| Silent stream | waits for ever | 300 s idle limit | not checked | not checked |
| Model told about Esc | only through tool results | yes, a `<turn_aborted>` note | canceled mark on the saved message | aborted answer skipped on replay |
| Message while busy | refused, text kept | Enter steers, or it queues | refused | Enter steers, Alt+Enter queues |

Details:

- **Codex.** The loop takes waiting input at the top of each round (`codex/codex-rs/core/src/session/turn.rs:627-635`) and
  goes on when a tool ran or input is waiting (`:928`). Enter during a turn submits it as a steer
  (`codex/codex-rs/tui/src/chatwidget/input_flow.rs:166-183`). The interrupt note is built in
  `codex/codex-rs/core/src/tasks/mod.rs:118-137`, with its text in `codex/codex-rs/core/src/context/turn_aborted.rs:12`. A
  stream closed early is an error (`turn.rs:3576-3578`), retried up to 5 times with a 300 s idle limit
  (`codex/codex-rs/model-provider-info/src/lib.rs:75-76`, `codex/codex-rs/core/src/responses_retry.rs:177-226`). An
  incomplete response is an error (`codex/codex-rs/codex-api/src/sse/responses.rs:562-600`); the clone treats it as final
  (`responses_retry.rs:71-82`), while the vault describes an older version that retried it.
- **OpenCode (Go).** A plain `for` loop that goes on only when the finish reason is tool use
  (`opencode/internal/llm/agent/agent.go:276-310`). Remaining calls after a cancel get "Tool execution canceled by user"
  (`:354-364`). A busy session refuses input (`opencode/internal/tui/components/chat/editor.go:122-125`).
- **Pi.** Steering is read after each whole tool batch and follow-ups when the agent would stop
  (`pi/packages/agent/src/agent-loop.ts:304`, `:311`). A length stop fails every tool call in the message (`:273-279`,
  `:488-503`). Enter steers (`pi/packages/coding-agent/src/modes/interactive/interactive-mode.ts:3635-3644`), Alt+Enter
  queues (`:4852-4862`). Early stream ends and OpenRouter's "Provider returned error" are retryable
  (`pi/packages/ai/src/utils/retry.ts:75`, `:135-139`).

## What Forge already does well

- **No dangling tool calls.** Every call gets a result, also after Esc or a refusal (vault
  `session-switch-leaves-dangling-tool-calls`). Tested by `TestRunTurnCancelledMidTurnAnswersEveryToolCallAndReportsCancelled`.
- **Esc is checked between sibling tools**, so later tools never start (vault `tool-preflight-ignores-abort`), and it is
  sent before the open question is closed (`session_keys.go:55-58`; vault `approval-wait-surfaces-as-rejection-on-interrupt`,
  first half; AL-4 covers the wording that is left).
- **The stream and the retry waits obey Esc** (`agent_service_guards.go:113-122`); cancelling is recognised by the context,
  not by error text (`agent_service.go:461`).
- **A missing end of stream is an error** (vault `truncated-stream-accepted-as-success`).
- **Retry counts are per model call**, not per turn (vault `retry-counter-accumulates-across-turn`).
- **The step count and the failure records start fresh for every prompt** (vault `step-budget-not-reset-on-new-input`).
- **Typed text is never lost while busy**, also during `/compact` (vault `side-phase-input-lost`).
- **One turn at a time**, and quitting waits up to 5 s for a cancelled turn (`session_keys.go:125-134`).

## Findings

### AL-1 · A cut-off or empty answer counts as a finished turn

- **Kind:** bug. **Impact:** medium. **Effort:** S. **Confidence:** high on the behaviour, not measured how often it happens.
- **Problem:** `ChatResponse.FinishReason` is filled in but no code in the agent reads it. A `length` stop with text ends the
  turn as if the answer were complete. An answer with no text and no tool call (for example, all output spent on reasoning)
  ends the turn in silence. A `length` stop with tool calls runs them.
- **Evidence:** the only reader is `internal/adapters/openrouteradapters/chat_client.go:234`; the loop looks only at the number
  of tool calls (`internal/services/agent/agent_service.go:181-186`). Empty arguments become `{}`
  (`internal/services/agent/agent_toolbox.go:100-103`), so a `run_design` call cut before its arguments would start a paid
  design without the guidance; half-written JSON is refused by the decoder. Reference:
  `pi/packages/agent/src/agent-loop.ts:273-279`; vault `length-truncated-tool-calls-executed`, `length-stop-recovery`.
- **Probe:** `length` with half a sentence: no error, 1 model call. `length` with an empty text: no error, 1 model call,
  nothing shown. `length` with a tool call whose arguments are empty: the tool ran.
- **Consequence:** the person sees half an answer, or nothing, with no hint why. `forge -p` ends with exit code 0, so a
  script believes the work is done.
- **Fix:** in `runAgentLoop`, check the answer before using it. (1) `length` with tool calls: add one error result per call
  ("not run: your answer hit the output limit, so its arguments may be cut off; send the call again") and go round again.
  (2) `length` without tool calls, or an empty answer: add one short user note asking the model to go on, at most once per
  turn. (3) The second time, return a new typed error `ErrAgentAnswerIncomplete` with a non-zero exit code. Feature 012
  already treats an empty `length` answer as "thought too long" for the phase agents (ledger S09-051); this brings the chat
  agent in line.
- **Files:** `internal/services/agent/agent_service.go`, `internal/services/agent/agent_service_guards.go`,
  `internal/apperrors/agenterrors/agent_errors.go`.
- **Test:** in `tests/internal/services/agent/agent_service_test.go`: a `length` answer with a tool call runs no tool and
  leads to a second model call; an empty answer twice returns `ErrAgentAnswerIncomplete`.

### AL-2 · A connection that drops after the first token ends the turn, with no retry

- **Kind:** reliability. **Impact:** high. **Effort:** S. **Confidence:** high.
- **Problem:** the retry works only while nothing has streamed, and reasoning counts as streamed. With reasoning on (the
  default), text starts early, so most drops are never retried. An error sent inside the stream ("Provider returned error")
  and "the stream ended before the model finished" are not retried even when nothing was shown, because
  `isTransientModelError` does not know `ChatStreamError`, and the error's code is thrown away.
- **Evidence:** `internal/services/agent/agent_service.go:289-297`; `internal/services/agent/agent_service_guards.go:96-110`;
  `internal/adapters/openrouteradapters/chat_client.go:188-190` (only `message` is read) and `:234-236`. References:
  `codex/codex-rs/core/src/responses_retry.rs:177-226`; `pi/packages/ai/src/utils/retry.ts:75`, `:135-139`.
- **Probe:** a server that drops the connection after one reasoning token: 1 HTTP call, turn ends with "unexpected EOF". A
  server that sends a 502 error event before any text: 1 HTTP call, turn ends.
- **Consequence:** one network hiccup stops a pipeline run in the middle. On screen the person must type "continue". With
  `forge -p` the process ends and the chat is gone, because it lives in memory only (ADR 0009).
- **Fix:** retry these failures too, within the same two retries. This is safe: until the call succeeds nothing is added to
  the conversation and no tool has run. Read `code` from the stream's error and treat `ChatStreamError` with 408, 429 or 5xx,
  or a missing ending, as transient. Before a retry that follows streamed text, show one line such as "The connection
  dropped; asking again". **This extends D167 item 4**, which says "before anything streamed"; record the change. Cost: the
  lost part of the answer may be billed again, at most twice.
- **Files:** `internal/services/agent/agent_service.go`, `internal/services/agent/agent_service_guards.go`,
  `internal/adapters/openrouteradapters/chat_client.go`, `internal/adapters/openrouteradapters/chat_response_builder.go`.
- **Test:** in `tests/internal/services/agent/agent_transient_retry_test.go`: a script whose first call streams reasoning and
  then fails with `io.ErrUnexpectedEOF` ends in a normal answer after 2 calls, with one user message in the conversation. A
  stream error with code 400 is not retried.

### AL-3 · A model stream that goes silent never ends

- **Kind:** reliability. **Impact:** medium. **Effort:** S. **Confidence:** high.
- **Problem:** the client limits only the wait for the response headers (30 s). After that nothing limits the silence between
  two lines of the stream.
- **Evidence:** `internal/adapters/openrouteradapters/chat_client.go:76-81` (only `ResponseHeaderTimeout`) and `:216-231` (a
  plain read loop). Reference: 300 s in `codex/codex-rs/model-provider-info/src/lib.rs:75`, reported at
  `codex/codex-rs/codex-api/src/sse/responses.rs:749`.
- **Probe:** a server that sends one reasoning token and then nothing: the turn was still waiting after 45 s, when the probe
  cancelled it. The code has no other limit.
- **Consequence:** on screen the spinner turns until the person presses Esc. In `forge -p` nobody presses Esc, so a script
  hangs until something else kills it.
- **Fix:** in `StreamChat`, make a cancellable child context and a `time.AfterFunc` timer that cancels it after a named limit
  (for example 120 s); reset the timer on every line, including OpenRouter's keep-alive comments. When the timer fired and the
  caller's own context is still alive, return a `ChatStreamError` that AL-2 treats as transient. No channel is needed. The
  timer runs its function on its own goroutine, so ADR 0005 needs one line for it.
- **Files:** `internal/adapters/openrouteradapters/chat_client.go`, `docs/decisions/0005-bounded-concurrency.md`.
- **Test:** in `tests/internal/adapters/openrouteradapters/chat_client_test.go`: a test server that sends one line and then
  blocks, with a short limit passed in, returns `ChatStreamError` quickly; a server that sends keep-alive comments does not.

### AL-4 · After Esc the model is not told that the person stopped it, and may be told to run the step again

- **Kind:** bug. **Impact:** medium. **Effort:** S. **Confidence:** high on what is stored, medium on how often a model repeats the work.
- **Problem:** three cases. (a) Esc while the model streams: the shown text is thrown away and nothing is recorded, so the
  next request holds two user messages in a row. (b) Esc while a tool runs: the model gets that tool's normal error text. For
  `run_research` that ends with "Call run_research again without from_scratch to retry only the failed facets." (c) Esc on a
  question: the model reads "input ended before question … answer it in a terminal or pass an answer file with --answers
  <file>", which is not what happened, and names a flag bare `forge` does not have.
- **Evidence:** `internal/services/agent/agent_service.go:176-179` and `:275-277` (a); `:480-487` with
  `internal/services/agent/agent_tools.go:66` and `:421-424` (b); `internal/cli/agentcommands/session_bridge.go:115-116` with
  `internal/apperrors/sharederrors/prompter_errors.go:70-72` (c). Reference:
  `codex/codex-rs/core/src/tasks/mod.rs:118-137`; vault `interrupted-turn-invisible-to-model`.
- **Probe:** (a) and (c) reproduced: the stored conversation is as described. (b) is from reading the code.
- **Consequence:** after Esc the person types a new wish, but the old request still stands unanswered and, after research, the
  newest advice in the conversation is to start the paid step again. The model also cannot know what "not that one" means when
  the text the person saw is missing.
- **Fix:** when a turn ends by cancelling, append one neutral note to the session, for example "[Forge: the person pressed Esc
  and stopped this turn on purpose. A step that was running may have done part of its work. Wait for what they say next.]",
  plus the last part of the text that was on screen. In `runToolCalls`, when the context ended during a tool that returned an
  error, replace the text with a fixed "stopped: the person pressed Esc while this ran; finished parts are saved". Keep the
  wording neutral: Codex softened its note twice (vault).
- **Files:** `internal/services/agent/agent_service.go`.
- **Test:** in `tests/internal/services/agent/agent_service_test.go`: after Esc during streaming, the next request contains the
  note and the shown text; after Esc during `ask_user`, no stored message contains `--answers`.

### AL-5 · The person cannot send a correction while a turn runs

- **Kind:** ux. **Impact:** medium. **Effort:** M. **Confidence:** high.
- **Problem:** Enter during a turn is refused. One Forge prompt can run the whole pipeline, so a turn is long, and the only way
  to say "use email, not Slack" is Esc, which stops the running phase.
- **Evidence:** `internal/cli/agentcommands/session_keys.go:160-163`. References: `codex/codex-rs/core/src/session/turn.rs:627-635`,
  `pi/packages/agent/src/agent-loop.ts:304`, `:311`; vault `steering-queue` and `follow-up-queue`, both marked must-have.
- **Consequence:** the person either throws away work of the running phase or waits and pays for steps built on the wrong wish.
- **Fix:** let one message wait. Enter while a turn runs puts the text in a buffered channel of size 1 and shows "Will be read
  after this step". The loop takes it without blocking at two places: after a whole batch of tools, and when the model would
  stop. It is added as a normal user message, and the step count and failure records start again. Never skip the remaining tools
  of a batch (Pi tried that and reverted it, vault `steering-skips-pending-tool-calls`). When the turn ends with the message
  still waiting, start a new turn with it; after Esc or an error, put it back in the prompt box. Slash commands and `/compact`
  stay refused while busy. **This changes tested behaviour** (`TestPromptWhileBusyIsKeptAndNotSent`,
  `tests/internal/cli/agentcommands/session_model_test.go`) and needs a new row in the concurrency table of ADR 0009. I found no
  recorded decision against it.
- **Files:** `internal/cli/agentcommands/session_keys.go`, `internal/cli/agentcommands/session_bridge.go`,
  `internal/cli/agentcommands/session_model.go`, `internal/services/agent/agent_service.go`, `internal/types/services_agent.go`,
  `docs/decisions/0009-forge-agent-session.md`.
- **Test:** agent test: a message that arrives during a tool batch of two is in the next request, after both tool results.
  Screen test: a message still waiting when the turn finishes starts the next turn; after Esc it is back in the box.

### AL-6 · "No" at the step limit gives no answer, and Esc there shows the wrong message

- **Kind:** ux. **Impact:** medium. **Effort:** S. **Confidence:** high.
- **Problem:** the question says "Continue for 25 more, or answer with what is done", but No only ends the turn; no answer is
  written. No is the default. Without a person (`forge -p` with closed input) the turn ends with an error and no summary. Esc on
  the question returns the step-limit error instead of "Interrupted".
- **Evidence:** `internal/services/agent/agent_service.go:198-201`, `:208-211`, `:214`, `:217-221`. Reference: vault
  `step-budget-limit` (a last call without tools that writes a summary) and `step-limit-enforced-only-by-prompt` (block the
  tools in the request, not only in the text).
- **Probe:** after No the last stored message is a tool result. After Esc the error is `the agent stopped after 25 steps in one
  turn; type "continue" to let it go on`.
- **Consequence:** after 25 paid steps the person gets silence and must ask what was done.
- **Fix:** on No, and when nobody can answer, make one last model call with `tool_choice: "none"` and a note "Say in a few lines
  what is done and what is left"; ignore any tool call in it. If that call fails, end as today. Keep exit code 7 without a
  person. In `askContinueAfterSteps`, return `ErrAgentTurnCancelled` when the context ended. The 25-step rule itself stays
  (S10-043). `TestChatNoAtContinueEndsTheTurnAtStep25` and the exit-code-7 test pin exactly 25 calls and must expect 26.
- **Files:** `internal/services/agent/agent_service.go`, `internal/types/adapters_openrouter_adapters.go`,
  `internal/adapters/openrouteradapters/chat_client.go`.
- **Test:** `tests/internal/services/agent/agent_tool_limit_test.go`: after No, call 26 forbids tools and its text is the final
  answer; Esc on the question returns `ErrAgentTurnCancelled`.

### AL-7 · A model stuck on a refused or identical call still uses all 25 steps

- **Kind:** cost. **Impact:** low. **Effort:** S. **Confidence:** high on the behaviour; not seen with a real model.
- **Problem:** a refused call is not counted anywhere, and a successful call may repeat without limit.
- **Evidence:** `internal/services/agent/agent_service.go:491-503` ("A refused call does not change the record") and `:522-524`
  (a success clears the record). Reference: vault `identical-tool-call-loop` (the TypeScript OpenCode asks the person after 3
  identical calls).
- **Probe:** a model that always sends the same failing call: 25 model calls, 23 of them only to be refused. A model that always
  sends the same successful `list_project_files` call: 25 model calls.
- **Consequence:** up to 23 model calls, each with the whole conversation, buy nothing before Forge asks.
- **Fix:** remember the last call (name and `canonicalArguments`) and how many times in a row it came back with the same result
  or a refusal. At 3, go to the existing "Continue?" step early, with a reason that says which tool repeats. Do not refuse the
  call: `check_secrets` or `project_status` may be repeated for a good reason after a pause. This adds to D148 and does not
  change its rules.
- **Files:** `internal/services/agent/agent_service.go`, `internal/services/agent/agent_service_guards.go`.
- **Test:** `tests/internal/services/agent/agent_tool_limit_test.go`: three identical calls with identical results ask
  "Continue?" at step 3; the same tool with other arguments does not.

**Suggested order:** AL-2 with AL-3 (same code), AL-1, AL-4, AL-6, AL-5, AL-7.

## Does not apply

- **Goal mode failures** (`goal-continuation-runaway`, `goal-loop-premature-stop`, `goal-scope-shrinking`,
  `time-pressure-shortcuts`): Forge never starts a turn by itself.
- **Parallel tool batches:** Forge runs tools in order, which is right for phases that ask questions and write the same state.
- **`interrupt-kills-background-processes`:** the agent has no shell tool that starts long-lived processes.
- **`interrupt-rpc-hangs-on-finished-turn`, `prewarm-blocks-turn-start`, `proxied-stream-option-loss`,
  `hidden-sdk-retries-double-retry`:** no server, no prewarm, no proxy, and the client is plain `net/http`.
- **`rewrite-introduces-unrequested-limits`:** the 25-step cap was asked for and it asks before stopping.
- **`tool-loadout-stale-within-run`:** the tool list is fixed for the session.

## Open questions

- **How often does each case happen?** I measured behaviour, not frequency. The `model_call` events do not store the finish
  reason; adding it would answer this for AL-1.
- **Empty assistant messages.** After an empty answer Forge stores an assistant message with empty content and sends it again. I
  did not check whether every provider behind OpenRouter accepts that.
- **One summary per turn.** `SummaryAttempted` is not reset when the person says "Continue", so a turn of 50 or more steps gets
  at most one automatic summary (`agent_context.go:65-68`). Clearing old results still runs each step. Left to the context topic.
- **Piped answers.** With `forge -p` and piped input, `TerminalPrompter.AsksPerson` is always true
  (`internal/cli/sharedcommands/terminal_prompter.go:49`), so "Continue?" would use up one piped answer meant for a later
  question. I did not run this.
- **Overlap.** AL-2 and AL-3 may also be reported by the model-interface topic.
