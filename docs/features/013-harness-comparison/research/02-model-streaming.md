# 02 - The model interface: streaming

Scope: SSE parsing, cut-off streams, `finish_reason`, tool-call assembly, idle limits, cancellation, reasoning round
trip, cost of drawing each delta. Forge streams in one place only: the `forge` chat agent's OpenRouter client. The
pipeline phases call models through the sidecars, whose SDKs parse the stream.

## In short

Forge's stream parser is small and mostly right: it joins tool calls by index, refuses a stream that is cut off without
a terminal marker, and never repairs broken JSON arguments. The gaps are around it. The agent reads `finish_reason` but
never looks at it, so an answer cut at the output limit, blocked by a filter, or ended by a provider error counts as a
finished answer, and tool calls from a cut answer run. A stream that goes silent is waited for without limit. The retry
rule of D167 misses the errors OpenRouter sends inside the stream, and any failure after the first piece of reasoning.
Failed and stopped calls disappear from `/cost`, which then shows an incomplete total as exact. Two smaller gaps: a
stopped answer is on the screen but not in the conversation, and two kinds of reasoning blocks can be merged into one.

"Probe" below means a temporary Go test run against the real Forge packages with a local fake server or
`FakeChatClient`. The probe files were outside the repo and no paid API was called.

## How Forge works today

1. `AgentServiceImpl.runAgentLoop` calls the model, runs the tools, repeats
   (`internal/services/agent/agent_service.go:171-204`). It ends the turn when the answer has no tool call (`:181`).
2. `callModel` streams one call; on HTTP 400 naming reasoning it drops all reasoning blocks and turns thinking off for
   the session (`agent_service.go:259-282`).
3. `streamChatWithRetries` retries twice (1 s, 3 s) only when nothing streamed (`agent_service.go:287-303`); the
   transient test is `agent_service_guards.go:88-110`.
4. `chatClient.StreamChat` posts and reads (`internal/adapters/openrouteradapters/chat_client.go:85-106`). The only
   limit is 30 s for the response headers (`:21`, `:76`).
5. `readChatStream` scans lines of at most 4 MB, skips comments, stops at `[DONE]`, and refuses a stream with neither
   `[DONE]` nor a finish reason (`chat_client.go:211-238`).
6. `chatResponseBuilder` joins text, tool-call pieces and reasoning pieces by `index`
   (`internal/adapters/openrouteradapters/chat_response_builder.go:86-132`) and gives an id to a call without one
   (`:147-149`).
7. Deltas go to the screen through `tea.Program.Send` (`internal/cli/agentcommands/session_bridge.go:39-46`), where
   `View` draws them again (`session_view.go:30-55`).
8. Esc cancels the turn's context; the agent returns `ErrAgentTurnCancelled` (`agent_service.go:460-463`).

## How the others do it

| Topic | Forge | Codex | OpenCode (Go) | Pi |
|---|---|---|---|---|
| Missing terminal event | error | error, retried | accepted (EOF is success) | error, retried |
| Output cut by length | ignored | typed error, usage recorded | reason stored; tool calls override it | tool calls refused, model asked to send them again |
| Filter or unknown reason | ignored | typed error (filter) | mapped to "unknown" | error with the raw reason |
| Idle limit in the stream | none | 300 s per event | none found | 300 s, configurable |
| Retry after partial output | never | yes, whole request | 429 and 500 only, any time | yes (vault), failed message dropped |
| Stopped answer | lost to the model | marker added to history | partial text kept, marked cancelled | kept for display, not replayed |
| Reasoning blocks | joined by index | encrypted item sent back whole | not sent back on the OpenAI path | joined by index and type |
| Drawing | whole text again per delta | frame limiter | not checked | 16 ms minimum between frames |

**Codex**
- Idle limit around every read: `codex-rs/codex-api/src/sse/responses.rs:718`, reported as "idle timeout waiting for
  SSE" (`:749`); default `codex-rs/model-provider-info/src/lib.rs:75`, five stream retries `:76`.
- A closed stream without `response.completed` is an error (`codex-rs/codex-api/src/sse/responses.rs:743`;
  also `codex-rs/core/src/session/turn.rs:3577`).
- `response.incomplete`: `content_filter` and other reasons become typed errors
  (`codex-rs/codex-api/src/sse/responses.rs:562-606`). Usage of an incomplete
  answer is still recorded (`codex-rs/core/src/session/turn.rs:3583-3592`). In this clone that error is not retried
  (`codex-rs/protocol/src/error.rs:558`), although the vault note says it is.
- Interrupt marker: `codex-rs/core/src/context/turn_aborted.rs:7-36`, used in `codex-rs/core/src/tasks/mod.rs:125-131`.
- Frame limit: `codex-rs/tui/src/tui/frame_rate_limiter.rs:13`.

**OpenCode (Go)**
- EOF is success, and tool calls override the finish reason: `internal/llm/provider/openai.go:283-306`.
- Retry only for 429 and 500, up to 8 times: `openai.go:337-350`, `provider.go:15`.
- Partial text is saved on every delta and marked cancelled: `internal/llm/agent/agent.go:286-290`, `:341-345`, `:457-461`.

**Pi**
- Finish reasons are mapped completely, unknown means error: `packages/ai/src/api/openai-completions.ts:1506-1530`;
  missing reason is an error: `:623`.
- Tool calls of a length-cut answer are refused: `packages/agent/src/agent-loop.ts:273-279`, `:488-511`.
- Reasoning details join only when index and type match; encrypted entries stay separate:
  `packages/ai/src/api/openai-completions-reasoning.ts:162-184`.
- Failed and stopped messages are not replayed: `packages/ai/src/api/transform-messages.ts:216-224`.
- Idle limit: `packages/coding-agent/src/core/http-dispatcher.ts:4`, `:81-97`. Frame limit: `packages/tui/src/tui.ts:861`.

## What Forge already does well

- A stream that ends with no marker is refused (`chat_client.go:234`). The vault failure
  `truncated-stream-accepted-as-success` is handled for this case.
- Tool arguments are parsed strictly, with no guessing (`internal/services/agent/agent_toolbox.go:171-176`). Bad
  arguments become a tool error the model can read, so `malformed-tool-json-crashes` does not apply.
- `"finish_reason": ""` in the middle of a stream does not end it (`chat_response_builder.go:97`), a bug Codex had.
- Usage is replaced, not added up, so cumulative reports are not counted twice (`chat_response_builder.go:47-49`).
- After Esc during tools, every open tool call gets a result (`agent_service.go:475-489`), so no call is left orphaned.
- Incomplete reasoning is never saved, so an unsigned block cannot be sent back.
- The pipeline's own model calls do have a limit on time without text (`internal/services/shared/thinking_limits.go:30`,
  `:70`). Only the chat agent lacks one.

## Findings

### MS-1 - The agent ignores why the model stopped

- **Problem:** `ChatResponse.FinishReason` is filled in but no production code outside the adapter reads it.
- **Evidence:** Forge `internal/services/agent/agent_service.go:176-184`, `internal/services/agent/agent_context.go:209-217`,
  `internal/adapters/openrouteradapters/chat_client.go:234`. Reference: Pi `packages/agent/src/agent-loop.ts:273-279` and
  `packages/ai/src/api/openai-completions.ts:1506-1530`. Vault: `length-truncated-tool-calls-executed`,
  `stop-reason-mapping-gaps`.
- **Confirmed by probe:** a tool call with finish reason `length` ran; half a sentence with `length` ended the turn with
  no error; an empty `content_filter` answer ended the turn with no error and stayed in the history as an empty
  assistant message; `finish_reason: "error"` and `[DONE]` without any reason were accepted.
- **Consequence:** the person gets half an answer, or nothing, with no message, and `forge -p` exits 0. When an answer
  has several tool calls and the last one is cut, the earlier ones still run. A cut compaction summary replaces the
  older conversation, so what it did not reach is lost to the model.
- **Fix:** add one guard, `guardModelFinished(response)`, in `agent_service_guards.go`:
  - `stop`, `tool_calls`, `end`, `function_call`: carry on.
  - `length` with tool calls: run none. Answer each with "not run: your answer was cut at the output limit; send the
    call again, shorter". Replace arguments that are not valid JSON with `{}` in the history.
  - `length` with text only: keep the text and return a new typed error `ErrAnswerCut`, telling the person to type
    "continue".
  - anything else, or an empty answer with no tool call: a typed error naming the reason; do not save the empty message.

  `requestSummary` refuses a summary whose reason is `length`, which keeps the old messages as a failed summary does
  today. An empty reason must stay allowed in `FakeChatClient` answers, or the fake must set `stop`.
- **Files:** `internal/services/agent/agent_service.go`, `agent_service_guards.go`, `agent_context.go`,
  `internal/apperrors/agenterrors/agent_errors.go`, `internal/testutil/agent_fakes.go`.
- **Test:** `TestRunTurnDoesNotRunToolCallsOfACutAnswer`, `TestRunTurnReportsAnAnswerCutAtTheOutputLimit`,
  `TestRunTurnReportsAFilteredEmptyAnswer`, `TestCompactSessionKeepsMessagesWhenTheSummaryIsCut`.
- Impact **high**, effort **M**, confidence **high** (behaviour probed; how often it happens is not known).

### MS-2 - A silent stream is waited for without limit

- **Problem:** after the headers arrive nothing limits the wait for the next event. `ResponseHeaderTimeout` does not cover
  the body, and the transport sets no limit for connecting or for the TLS handshake.
- **Evidence:** Forge `internal/adapters/openrouteradapters/chat_client.go:76`, `:211-228`. Reference: Codex
  `codex-rs/codex-api/src/sse/responses.rs:718`; Pi `packages/coding-agent/src/core/http-dispatcher.ts:4`. Vault:
  `stream-stall-without-header-timeout`.
- **Confirmed by probe:** a server that sent one reasoning piece and then nothing held `StreamChat` for the full 45 s of
  the test; it ended only because the test cancelled it.
- **Consequence:** in the chat the heartbeat keeps saying Forge works until the person presses Esc. `forge -p` in a
  script hangs until something kills it. Compaction and reflection calls use the same client.
- **Fix:** in `StreamChat`, make a cancellable child context and `time.AfterFunc(idleLimit, cancel)`; call `Reset` for
  every line read, comments included, and stop the timer at the end. When the child ended but the caller's context did
  not, return a typed `ChatIdleError`, which `isTransientModelError` accepts. Use 300 s, the value Codex and Pi use;
  the vault records OpenCode's 2 minutes cutting off long thinking. Pass the limit into `NewChatClient` as
  `NewGenerationCostReader` does. `time.AfterFunc` runs its function on a goroutine, so ADR 0005 needs one amendment line.
- **Files:** `internal/adapters/openrouteradapters/chat_client.go`, `internal/app/app.go`,
  `internal/services/agent/agent_service_guards.go`, `docs/decisions/0005-bounded-concurrency.md`.
- **Test:** `TestStreamChatStopsAStreamThatGoesSilent` with a 50 ms limit, and
  `TestStreamChatKeepsAStreamThatSendsOnlyCommentsAlive`.
- Impact **high**, effort **S**, confidence **high**.

### MS-3 - The retry misses errors inside the stream and every failure after the first reasoning piece

- **Problem:** three passing failures are not retried.
  1. An error event in the stream becomes `ChatStreamError` with only the message. Its `code` (for example 502 or 429)
     and `metadata` are dropped, and `isTransientModelError` does not know the type.
  2. A clean early end of the stream is also a `ChatStreamError`, so it is not retried, although
     `io.ErrUnexpectedEOF` is.
  3. `streamed` becomes true on the first reasoning piece. The default effort is medium, so reasoning normally comes
     first and most of the call has no retry at all.
- **Evidence:** Forge `internal/adapters/openrouteradapters/chat_client.go:188-190`, `:235`,
  `chat_response_builder.go:44-46`, `internal/services/agent/agent_service.go:288-297`, `agent_service_guards.go:88-110`.
  Reference: Codex retries the request also when output was seen (`codex-rs/core/src/session/turn.rs:2365-2388`,
  `:2458`); Pi lists "Provider returned error" as retryable (`packages/ai/src/utils/retry.ts:44`, `:75`). Vault: `error-text-breaks-retry-classification`.
- **Confirmed by probe:** "Provider returned error" before any delta, and a 503 after one reasoning delta, each ended the
  turn after one call.
- **Consequence:** a short provider problem stops a long tool run, and the message "Provider returned error" does not say
  which provider or why. The conversation is kept, so the person can type "continue"; `forge -p` just fails.
- **Fix:** keep `Code` and the provider's raw text (cut to a few hundred characters) in `ChatStreamError`; treat the codes
  in `transientStatusCodes` and the early end as transient. Set `streamed` only for answer text. Unfinished tool calls are
  never run, so asking again is safe; the reasoning appears a second time on the screen.
- **Recorded decision:** point 3 changes D167 (4) in `docs/features/012-harness-quality/decisions.md:171`, which retries
  only "before anything streamed". Points 1 and 2 fit D167 as written.
- **Files:** `internal/adapters/openrouteradapters/chat_client.go`, `chat_response_builder.go`,
  `internal/services/agent/agent_service.go`, `agent_service_guards.go`.
- **Test:** new rows in `TestRunTurnTriesAgainWhenTheModelCallFailsForAMoment`: a 502 stream error, an early end, a 503
  after reasoning (all retried), a 503 after answer text and a 400 stream error (not retried).
- Impact **medium**, effort **S**, confidence **high**.

### MS-4 - Failed, stopped and usage-less calls are missing from the session cost

- **Problem:** usage is added only when the call succeeds. On an error `readChatStream` returns an empty response, so
  even usage already received is lost, and the session is not marked as having an unknown cost. A successful stream with
  no usage event also counts as a known cost of $0, because `CostIsUnknown` is set only when a usage event arrives.
- **Evidence:** Forge `internal/services/agent/agent_service.go:275-278`, `:378-380`,
  `internal/adapters/openrouteradapters/chat_client.go:226`, `:230`, `chat_response_builder.go:47-49`. Reference: Codex
  `codex-rs/core/src/session/turn.rs:3583-3592`. Vault: `billed-call-lost-on-parse-error`, `streamed-usage-misread`.
- **Confirmed by probe:** a usage event of $0.02 followed by an error event gave zero usage; a stopped call left
  `HasUnknownCost` false; a finished stream without usage gave `CostIsUnknown` false.
- **Consequence:** `/cost` and the footer show a total as exact while a call that may have been billed is missing. This
  goes against Forge's own rule that an unknown cost is never shown as known
  (`internal/mappers/sharedmappers`, `CostText`). The event log already marks failed calls as unknown
  (`agent_service.go:394-402`), so the two disagree.
- **Fix:** start the builder with `CostIsUnknown: true`, and let a usage event replace it. Return the usage collected so
  far together with the error. In `callModel`, `streamChatWithRetries` and `callHelperModel`, add the usage of every
  attempt that got a 200 answer. Add nothing for a `ChatStatusError` or a call that never connected. Tell the observer
  after a failed call too, so the footer changes.
- **Files:** `internal/adapters/openrouteradapters/chat_client.go`, `chat_response_builder.go`,
  `internal/services/agent/agent_service.go`.
- **Test:** `TestStreamChatReturnsTheUsageItGotBeforeAnError`, `TestStreamChatWithoutUsageHasAnUnknownCost`,
  `TestStoppedCallMakesTheSessionCostUnknown`.
- Impact **medium**, effort **S**, confidence **high** for the code, **medium** for billing: whether a stopped call is
  billed depends on the provider.

### MS-5 - A stopped answer is on the screen but not in the conversation

- **Problem:** when Esc or a broken connection ends a call that already streamed text, the text stays on the screen but
  nothing is added to `session.Messages`. The history holds two user messages in a row and no sign of the stop.
- **Evidence:** Forge `internal/services/agent/agent_service.go:176-180`,
  `internal/cli/agentcommands/session_model.go:432-433`. Reference: Codex
  `codex-rs/core/src/context/turn_aborted.rs:7-36`; OpenCode `internal/llm/agent/agent.go:457-461`, `:286-290`. Pi drops
  such messages on purpose. Vault: `interrupted-turn-invisible-to-model`.
- **Confirmed by probe:** after the text "I will use Slack because" and Esc, the session held only the user message.
- **Consequence:** the person reads half a plan, presses Esc and types "yes, but use email for the second one". The model
  never saw the plan it is asked to change, so it guesses.
- **Fix:** collect the streamed answer text in `callModel`. When the call ends early, append one assistant message: the
  text, then "[stopped here: the person interrupted this answer]" or "[stopped here: the connection broke]". Without
  text, append only the note. Never save reasoning blocks of such a call.
- **Files:** `internal/services/agent/agent_service.go`.
- **Test:** `TestStoppedAnswerStaysInTheConversation`: cancel after a text delta, run a second turn, and check that its
  request holds the partial text and the note and no reasoning details.
- Impact **medium**, effort **S**, confidence **high**.

### MS-6 - Changing the model can turn thinking off for the rest of the session

- **Problem:** `/model` and `/login` change `session.Model` but keep the reasoning blocks signed by the old model. When the
  new provider refuses them, the recovery sets `session.ReasoningEffort = ""`, and nothing sets it back.
- **Evidence:** Forge `internal/commands/model_command.go:26`, `internal/cli/agentcommands/session_keys.go:426`,
  `session_model.go:462`, `internal/services/agent/agent_service.go:269-274`, `:405-422`. Reference: Pi keeps signed
  blocks for the same model only (`packages/ai/src/api/transform-messages.ts:122-157`). Vault:
  `foreign-reasoning-signature-replayed`.
- **Confirmed by probe:** after a model change the second model got the first model's signature; after a scripted 400, that
  call and the next turn both went out with effort off.
- **Consequence:** the new model works without thinking for the rest of the session. The footer shows "off", but the
  reason is only in the log file.
- **Fix:** remember on the session which model made the reasoning blocks. In `chatRequest`, when it differs from
  `session.Model`, call `dropReasoningDetails` first. One place then covers `/model`, `/login` and the pending model.
  The one-time fallback of ADR 0009 stays as it is.
- **Files:** `internal/types/services_agent.go`, `internal/services/agent/agent_service.go`.
- **Test:** `TestModelChangeDropsTheOldModelsReasoning`: after a change, the request has no reasoning details and keeps
  its effort.
- Impact **medium**, effort **S**, confidence **medium**: whether OpenRouter filters foreign blocks itself was not tested.

### MS-7 - Two kinds of reasoning block with the same index become one damaged block

- **Problem:** `addReasoningPiece` joins by `index` alone. A summary and an encrypted block with index 0 become one block,
  and two encrypted blocks with index 0 get their data glued together. ADR 0009 says the blocks go back "unchanged".
- **Evidence:** Forge `internal/adapters/openrouteradapters/chat_response_builder.go:119-132`,
  `docs/decisions/0009-forge-agent-session.md:27`. Reference: Pi
  `packages/ai/src/api/openai-completions-reasoning.ts:162-184`, and its test with text, summary and encrypted entries all
  at index 0 (`packages/ai/test/openai-completions-reasoning-details.test.ts:188-250`). Vault: `opaque-reasoning-payload-lost`.
- **Confirmed by probe:** summary plus encrypted gave one `reasoning.encrypted` block that also held the summary; `QUJD`
  and `REVG` became `QUJDREVG` under the second id.
- **Consequence:** with models that send such blocks, the provider gets a payload it did not make. It can refuse it, which
  turns thinking off for the session (see MS-6), or lose its earlier reasoning. The default DeepSeek model is
  probably not affected.
- **Fix:** keep the blocks in a slice in arrival order. Add a piece to the last block only when index and type are the same
  and the type is not `reasoning.encrypted`; otherwise start a new block. This also removes the map and its sort helper.
- **Files:** `internal/adapters/openrouteradapters/chat_response_builder.go`.
- **Test:** `TestStreamChatKeepsReasoningBlocksOfDifferentTypesApart` with the two shapes above.
- Impact **medium**, effort **S**, confidence **medium**: the joining is proved; which live models send this shape was
  not checked.

### MS-8 - Each delta draws the whole reasoning again

- **Problem:** Bubble Tea v1 calls `View` after every message. `liveReasoning` cleans and wraps the whole reasoning text to
  show its last six rows, so the work grows with the square of the length.
- **Evidence:** Forge `internal/cli/agentcommands/session_view.go:45-55`, `session_render.go:100-108`. Reference: Pi
  `packages/tui/src/tui.ts:861`; Codex `codex-rs/tui/src/tui/frame_rate_limiter.rs:13`. Vault:
  `render-storm-during-streaming`.
- **Measured** (`Update` plus `View`, width 120, one word per delta, this Mac, other work running): 500 deltas 54 ms;
  2,000 deltas 0.54 s; 4,000 deltas 2.0 s; 8,000 deltas 7.9 s, with 2.2 ms for the last one.
- **Consequence:** wasted CPU on long thinking. It is not a visible stall: the 7.9 s is spread over the whole stream.
- **Fix:** wrap only the last few thousand bytes, cut at a line or word start, and say "earlier text hidden" instead of an
  exact line count. No timer or goroutine is needed. The full text still goes to the scrollback.
- **Files:** `internal/cli/agentcommands/session_view.go`.
- **Test:** the live view of a 100,000-character reasoning shows the last six rows and the note; a benchmark shows the cost
  per delta stays flat.
- Impact **low**, effort **S**, confidence **high**.

## Does not apply

- **Transport fallback and WebSocket lifetime:** Forge has one HTTP transport.
- **Event-name filtering, multi-line `data`, CR-only line ends:** OpenRouter's chat stream sends one JSON object per
  `data:` line. A last line without a newline is still read by `bufio.Scanner`.
- **Partial JSON repair for previews:** Forge shows a tool call only when it is complete.
- **Scratch fields saved with a message:** the builder is separate from `ChatMessage`.
- **Quadratic event queue:** there is no queue; `Send` hands over one message at a time.
- **Two reasoning text fields:** OpenRouter uses `reasoning`; Forge talks to no other server.
- **Resuming a saved partial message:** a conversation is kept in memory only (ADR 0009, Consequences).

## Open questions

- Go's HTTP/2 stream reset ("stream error: ... INTERNAL_ERROR") matches no rule in `isTransientModelError`, from reading
  the code. It was not reproduced; check it when MS-3 is fixed.
- Tool-call pieces without an `index` are joined into one call (probe: two calls became `run_verify` with arguments
  `{}{}`). Does OpenRouter always send the index? If not, this is a bug; Pi falls back to the id.
- A call with empty arguments is run as `{}` but stays in the history as `""`. Does any provider refuse that?
- Generated ids (`call_0`) repeat in every answer. Compaction maps ids to tool names (`agent_context.go:118-126`), so a
  repeated id gives a wrong name in a note. Does any model on OpenRouter still send calls without an id?
- If the connection breaks after the finish reason but before `[DONE]`, the finished answer is thrown away
  (`chat_client.go:229-231`). It is easy to accept, but how often it happens is unknown.
- Does OpenRouter need `reasoning_details` for DeepSeek after a call whose blocks were dropped? The vault says DeepSeek's
  own API wants a reasoning field on every assistant message.
