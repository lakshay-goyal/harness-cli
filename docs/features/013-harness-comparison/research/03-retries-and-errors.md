# 03 - Retries, rate limits and errors

Scope: retries and waits, `Retry-After`, error classification, recovery from a full context window, errors that must not
be retried, and what the user sees. Covers the chat client, helper calls, the web fetcher, the judges and the sidecar.

Paths starting with `internal/`, `sidecars/`, `docs/` or `tests/` are in Forge. `codex-rs/` is in the Codex clone,
`packages/` in Pi, `internal/llm/` in the archived Go OpenCode.

## In short

Forge has a small, readable retry for the main chat call: two more tries after 1 s and 3 s, Esc works during the wait, and
400/401/402 are never repeated. It covers only part of the failures that pass by themselves. Errors that OpenRouter sends
inside the stream, a refused connection, a DNS failure, HTTP 520/529 and every failure after the first reasoning piece end
the turn at the first try. Forge does not recognise "the context is too long", so with a model whose window is smaller
than the configured 128,000 tokens every following prompt fails until the person finds `/compact`. `Retry-After` is not
read, and the summary and reflection calls have no retry. One crash of the AI helper process breaks research, design and
build until `forge` is restarted.

## How Forge works today

**Main chat call**
- `streamChatWithRetries` tries again when the failure is transient, nothing streamed yet, and tries are left
  (`internal/services/agent/agent_service.go:287-303`). The waits are 1 s and 3 s
  (`internal/services/agent/agent_service_guards.go:88`).
- Transient means HTTP 408, 429, 500, 502, 503 or 504, a network timeout, `io.ErrUnexpectedEOF`, `ECONNRESET`, or two
  known texts (`agent_service_guards.go:91-110`).
- `streamed` becomes true on the first reasoning or answer piece (`agent_service.go:288-292`).
- An HTTP error becomes `ChatStatusError` with status and up to 64 KiB of body; headers are dropped
  (`internal/adapters/openrouteradapters/chat_client.go:158-164`). An error event in the stream becomes `ChatStreamError`
  with only its message (`chat_client.go:188-190`, `chat_response_builder.go:44-46`).
- A 400 that names reasoning is tried once without reasoning (`agent_service.go:269-274`, ADR 0009).
- Everything else becomes `ErrCallingModel`, exit code 9 (`agent_service.go:460-470`,
  `internal/apperrors/agenterrors/agent_errors.go:20-27`), and is printed as it is
  (`internal/cli/agentcommands/session_model.go:452-453`).

**Helper calls** (automatic summary, `/compact`, end-of-session reflection) go through `callHelperModel`, one try only
(`agent_service.go:374-391`).

**Context window.** Forge compacts before a call, by an estimate against one configured size, 128,000 tokens by default
(`internal/services/agent/agent_context.go:54-74`, `agent_service.go:50`). No code looks at a refusal for length.

**Sidecar.** The Agent SDK in the sidecar does its own retries. Forge gets the final failure as JSON-RPC error -32003
(`sidecars/typescript/src/agent_runner.ts:168-179`) and turns it into `ErrCoreUpstream`. One process serves the whole
session (`internal/adapters/coreadapters/sidecar_core_adapter.go:293-315`).

**Judges.** One `codex exec` or core run per call, with a 10-minute limit
(`internal/adapters/judgeadapters/codex_judge_adapter.go:27`). The services retry a bounded number of times: eval 2 tries
(`internal/services/verify/llm_eval_service.go:41`), trajectory 2, holistic 3; the quote check stops asking after 3
failures in a row (`internal/services/research/quote_verifier_service.go:45`).

**Web.** One GET per page with dial, TLS, header and total limits, no retry
(`internal/adapters/webadapters/web_fetcher.go:19-28`, `:91-128`). A page is not cached when it fails.

**Generation cost reader.** Asks again for 404, 429 and 5xx inside a fixed total time
(`internal/adapters/openrouteradapters/generation_cost_reader.go:59-86`, `:134-136`).

## How the others do it

| | Forge | Codex | OpenCode (Go) | Pi |
|---|---|---|---|---|
| Extra tries, main call | 2 | 5 stream, 4 request | 8 | 3 |
| Wait | 1 s, 3 s | 200 ms doubling, about 10% jitter | 2 s doubling, plus a fixed 20% | 2 s doubling, at most 60 s |
| `Retry-After` | not read | seconds or date, kept as a deadline | whole seconds | seconds, ms or date; over 60 s fails with a message |
| Error inside the stream | never retried | classified, retried | not retried | retried |
| Failure after output started | not retried | whole request again | whole request again, 429 and 500 only | whole request again, failed try left out |
| Full context | not recognised | typed error, next turn compacts | not recognised | recognised, compact and retry once |
| Quota or credit | not retried | terminal, own type | 429 retried without a check | terminal by text list |
| User sees the wait | no (log only) | "Reconnecting... 2/5" | "Retrying due to rate limit... attempt 2 of 8" | status line, Esc stops it |

**Codex.** One table decides per typed error: never, only when the server gave a delay, or with backoff
(`codex-rs/protocol/src/error.rs:523-600`). `Retry-After` becomes a deadline when it arrives
(`codex-rs/http-client/src/retry_after.rs:20-41`). The shared handler shows "Reconnecting... n/max" and sleeps
(`codex-rs/core/src/responses_retry.rs:201-245`); local compaction uses the same handler
(`codex-rs/core/src/compact.rs:399-409`). When the window is exceeded, Codex marks the session as full, so the next
turn compacts first (`codex-rs/core/src/session/turn.rs:2398-2401`). When the compaction itself is too long, it drops the
oldest item and tries again (`codex-rs/core/src/compact.rs:390-398`).

**OpenCode (Go).** Retries only 429 and 500 and reads `Retry-After` as whole seconds
(`internal/llm/provider/openai.go:337-365`). The retry loop is around the whole stream, so text can appear twice
(`openai.go:255-333`). It has no overflow handling, so it is not a model to copy there.

**Pi.** The list of retryable texts names OpenRouter's "Provider returned error" and its `finish_reason: "error"`
(`packages/ai/src/utils/retry.ts:44-188`), and a second list names quota and billing errors that must not be retried
(`retry.ts:7-42`). A server delay over 60 s fails at once with the delay in the message
(`packages/ai/src/utils/provider-retry.ts:48-61`). Overflow patterns include OpenRouter's "maximum context length is N
tokens", and rate-limit texts are excluded first (`packages/ai/src/utils/overflow.ts:40-88`). Recovery is one compact and
one retry (`packages/coding-agent/src/core/agent-session.ts:3252-3319`). OpenRouter's `metadata.raw` is added to the
message (`packages/ai/src/api/openai-completions.ts:640-643`).

**Vault.** Main notes used: `error-text-breaks-retry-classification`, `server-retry-advice-ignored`,
`retry-backoff-hygiene`, `hidden-sdk-retries-double-retry`, `overflow-message-not-recognized`,
`rate-limit-misread-as-overflow`, `summary-call-not-retried`, `provider-error-body-hidden`.

## What Forge already does well

- Tries are counted per model call, not per turn, so several small hiccups in one long turn do not add up (vault
  `retry-counter-accumulates-across-turn`).
- Esc ends the wait at once (`agent_service_guards.go:113-122`; vault `retry-backoff-hygiene`).
- 400, 401 and 402 are not repeated, so no time goes into errors that cannot pass.
- Failed tries leave nothing in the conversation (vault `abandoned-attempts-left-in-context`).
- A tool that keeps failing is refused after 2 equal or 4 mixed errors (`agent_service_guards.go:55-63`).
- An automatic summary is tried once per turn, so there is no compaction loop (`agent_context.go:67-70`; vault
  `overflow-compaction-cascade`).
- Judge failures are kept apart from "the claim is wrong", and the advice says how to go on (D1716, D1730).
- The sidecar leaves upstream retries to the SDK, and Forge does not add a second loop in the adapter (vault
  `hidden-sdk-retries-double-retry`).

## Method of the probes

The numbers below marked "measured" come from small Go tests kept only in the scratchpad and added with `go test -overlay`.
They ran the real agent service, chat client, web fetcher and sidecar adapter against local fake servers and a fake sidecar.
No model was called.

## Findings

### RE-1 - Most short provider failures end the turn at the first try

- **Problem:** four kinds of passing failure are not retried.
  1. An error event inside a 200 stream, also with code 429 or 502, and a stream that ends early. The code is dropped.
  2. A refused connection and a DNS failure (Wi-Fi just switched, laptop just woke up).
  3. HTTP 520 to 524 and 529, which mean an overloaded or unreachable server.
  4. Any failure after the first reasoning piece. The default effort is medium, so reasoning normally comes first and
     most of the call is not covered.
- **Evidence:** Forge `internal/services/agent/agent_service.go:288-297`,
  `internal/services/agent/agent_service_guards.go:91-110`,
  `internal/adapters/openrouteradapters/chat_response_builder.go:44-46`, `chat_client.go:188-190`, `:234-236`.
  Reference: Codex `codex-rs/protocol/src/error.rs:586-598`; Pi `packages/ai/src/utils/retry.ts:44-188`.
- **Measured** (calls made, one failure then a good answer): stream error 429: 1 call, turn failed. Stream error 502: 1,
  failed. Early end: 1, failed. HTTP 529: 1, failed. HTTP 520: 1, failed. Error 502 or cut connection after one reasoning
  piece: 1, failed. Refused connection: failed in under 0.01 s; DNS failure: 0.08 s. For comparison, HTTP 503: 2 calls, good.
- **Consequence:** a hiccup of one second stops a long run. In the chat the person must type "continue". `forge -p` ends
  with exit code 9 and the rest of the work is not done.
- **Fix:**
  - Add `Code int` to `ChatStreamError`, read from the error event. The code can be a number or a text, so decode it as
    `json.RawMessage` and use 0 when it is not a number. Mark the early end with its own field, `EndedEarly`.
  - In `isTransientModelError`, accept a `ChatStreamError` with a transient code or `EndedEarly`; accept `*net.DNSError`,
    `syscall.ECONNREFUSED`, `io.EOF`; replace the list of 5xx codes by "408, 429, or 500 and above, except 501".
  - Set `streamed` only for answer text. Reasoning on the screen is then followed by new reasoning, which is harmless, and
    no tool has run yet.
- **Recorded decision:** the last point changes D167 (4) (`docs/features/012-harness-quality/decisions.md:171`), which
  retries only "before anything streamed". The other points fit it.
- **Overlap:** report 02 (MS-3) describes points 1 and 4 from the parsing side. Build them once.
- **Files:** `internal/adapters/openrouteradapters/chat_client.go`, `chat_response_builder.go`,
  `internal/services/agent/agent_service.go`, `agent_service_guards.go`.
- **Test:** new rows in `TestRunTurnTriesAgainWhenTheModelCallFailsForAMoment`: stream error 429, early end, refused
  connection, HTTP 529, 502 after reasoning (all: 2 calls, no error); stream error 400 and 502 after answer text (1 call).
- Impact **high**, effort **S**, confidence **high**.

### RE-2 - "Context too long" is not recognised, and the session stays stuck

- **Problem:** when the provider refuses a request because it is too long, Forge reports a normal failure. The conversation
  is unchanged, and Forge's own check compares with 128,000 tokens whatever the model is, so the next prompt fails the
  same way. The message does not mention `/compact`.
- **Evidence:** Forge `internal/services/agent/agent_service.go:268-277`, `internal/services/agent/agent_context.go:54-74`,
  `agent_service.go:50`, `internal/app/app.go:408`. Reference: Pi `packages/coding-agent/src/core/agent-session.ts:3252-3319`,
  `packages/ai/src/utils/overflow.ts:40-88`; Codex `codex-rs/core/src/session/turn.rs:2398-2401`.
- **Measured:** a fake model with a 32,000-token window and a conversation of about 39,800 tokens: three prompts in a row,
  three refusals, zero compactions.
- **Consequence:** with a smaller model picked by `/model`, the session looks broken and the person may throw it away with
  `/clear`. `forge -p` fails in the middle of the work. With the large default models this is rare.
- **Fix:**
  - Guard `isContextOverflow(err)`: HTTP 413, or HTTP 400 with one of a few phrases ("maximum context length",
    "prompt is too long", "context_length_exceeded", "exceeds the context window"). Never for 429, so a token rate limit is
    not read as overflow (vault `rate-limit-misread-as-overflow`).
  - Add `ContextWindowTokens` to the session, with the configured value as the start. On overflow set it to three quarters
    of the refused request's estimate, so later checks use the smaller size too.
  - In `runAgentLoop`, on the first overflow of the turn: run `CompactToolResults`, then `summarizeOlderMessages`, then call
    the model again, once (`record.OverflowRecovered`). When it fails again, return a typed `ErrConversationTooLong` that
    says "type /compact, or pick a model with a larger window with /model".
  - Reading the window from OpenRouter's model list is an open follow-up of feature 010
    (`docs/features/010-agent-memory-and-context/README.md:127`). It prevents most cases; this fix is still needed for the
    rest.
- **Files:** `internal/services/agent/agent_service.go`, `agent_service_guards.go`, `agent_context.go`,
  `internal/types/services_agent.go`, `internal/apperrors/agenterrors/context_errors.go`.
- **Test:** `TestRunTurnCompactsOnceWhenTheContextIsTooLong` (overflow, summary, answer: 3 calls, no error),
  `TestRunTurnStopsWhenCompactingDoesNotHelp` (typed error, no loop), and a guard row where a 429 with "too many tokens" is
  not an overflow.
- Impact **medium**, effort **M**, confidence **high**.

### RE-3 - `Retry-After` is ignored and Forge gives up after 4 seconds

- **Problem:** the response headers are dropped, and all tries are used up in 1 s + 3 s. A limit counted per minute cannot
  pass in that time.
- **Evidence:** Forge `internal/adapters/openrouteradapters/chat_client.go:158-164`,
  `internal/services/agent/agent_service_guards.go:88`. Reference: Codex `codex-rs/http-client/src/retry_after.rs:20-41`;
  OpenCode `internal/llm/provider/openai.go:351-362`; Pi `packages/ai/src/utils/provider-retry.ts:48-80`.
- **Measured:** a server that always answered 429 with `Retry-After: 20` got 3 calls in 4.0 s, then the turn failed. The
  message did not contain the 20 seconds.
- **Consequence:** at a rate limit the turn fails although the server said when to come back, and two of the three calls
  were sure to fail.
- **Fix:** add `RetryAfter time.Duration` to `ChatStatusError`, read from the header as whole seconds or with
  `http.ParseTime`. Ignore bad and negative values. Wait the longer of the server's time and Forge's own wait. When the
  server asks for more than 60 s, do not wait: return the error with "try again in about N minutes". Make the own waits
  1 s, 3 s and 10 s. Jitter is not needed: one person makes one call at a time.
- **Files:** `internal/adapters/openrouteradapters/chat_client.go`, `internal/services/agent/agent_service.go`,
  `agent_service_guards.go`.
- **Test:** a table for the header (seconds, date, blank, "abc", -5) in the chat client test; an agent test with
  `RetryAfter` of a few milliseconds; and a test that `RetryAfter` of 10 minutes gives 1 call and a message with the time.
- Impact **medium**, effort **S**, confidence **high** for the code, **medium** for how often OpenRouter sends the header.

### RE-4 - The summary, `/compact` and the reflection have no retry

- **Problem:** `callHelperModel` calls the chat client once. The retry exists only in `streamChatWithRetries`.
- **Evidence:** Forge `internal/services/agent/agent_service.go:374-391`, used at
  `internal/services/agent/agent_context.go:209` and `internal/services/agent/agent_reflection.go:112`; the one summary
  per turn is spent at `agent_context.go:70`. Reference: Codex uses the shared retry for compaction
  (`codex-rs/core/src/compact.rs:399-409`). Vault: `summary-call-not-retried`.
- **Measured:** the summary call got one 503. The summary was skipped (0 compactions), and the turn went on with the full
  conversation of about 120,000 tokens.
- **Consequence:** one short failure means the rest of the turn, up to 25 steps, sends the large conversation each time and
  pays for it, and it can run into RE-2. `/compact` and the reflection fail with an error where a second try would work.
- **Fix:** move the loop of `streamChatWithRetries` into one helper, `retryTransientModelCall(ctx, makeCall)`, and use it in
  both places. Each try keeps its own `model_call` event. A helper call shows nothing on the screen, so it may be retried
  also after text came in.
- **Files:** `internal/services/agent/agent_service.go`.
- **Test:** `TestSummaryIsTriedAgainAfterAShortFailure` (503, summary, answer: `CompactionCount` is 1) and one row for the
  reflection.
- Impact **medium**, effort **S**, confidence **high**.

### RE-5 - Model errors reach the person as raw JSON without a next step

- **Problem:** the message is the status and the whole body, up to 64 KiB. Nothing says what to do. For an error inside the
  stream it is the reverse: the provider's reason (`metadata.raw`) is dropped.
- **Evidence:** Forge `internal/adapters/openrouteradapters/chat_client.go:54-56`, `:158-164`,
  `chat_response_builder.go:44-46`, `internal/apperrors/agenterrors/agent_errors.go:20-22`,
  `internal/cli/agentcommands/session_model.go:444-453` (only "no key saved" gets a clear message). Reference: Pi
  `packages/ai/src/api/openai-completions.ts:640-643`; Codex `codex-rs/core/src/responses_retry.rs:42-65`. Vault:
  `provider-error-body-hidden`.
- **Measured** (what the person reads):
  - 401: `the agent's call to m failed: OpenRouter answered the chat call with HTTP 401: {"error":{"code":401,"message":"User not found."}}`
  - 402: the same form with `"Insufficient credits"`.
  - HTTP 520: the HTML of the error page.
  - stream error 429 with a reason in `metadata.raw`: only `OpenRouter stopped the stream: Provider returned error`.
- **Consequence:** a person with a revoked key or no credits has to guess. "User not found" does not suggest `/login`.
- **Fix:** in the chat client, read `error.message` and `error.metadata.raw` from the JSON body and use them as the text; for
  a body that is not JSON, keep the first 300 characters. Give `ErrCallingModel` an `Advice` field, filled by a small guard
  `adviceForModelError`: 401 "type /login to save a new key", 402 "add credits at openrouter.ai/credits, then type
  continue", 404 "pick another model with /model", 429 "wait a moment, then type continue". `Body` stays whole for the
  existing checks on reasoning refusals.
- **Files:** `internal/adapters/openrouteradapters/chat_client.go`, `chat_response_builder.go`,
  `internal/apperrors/agenterrors/agent_errors.go`, `internal/services/agent/agent_service.go`, `agent_service_guards.go`.
- **Test:** a table over 401, 402, 404, 429, an HTML body and a stream error with `metadata.raw`: the text holds the advice
  and the provider's reason, holds no `{`, and is at most a few hundred characters.
- Impact **medium**, effort **S**, confidence **high**.

### RE-6 - After one crash of the AI helper, every phase fails until forge is restarted

- **Problem:** the adapter keeps the client of a dead sidecar process, and that client answers every later call with the
  first failure. Forge also kills the process itself when it writes one line over 8 MiB.
- **Evidence:** Forge `internal/adapters/coreadapters/sidecar_core_adapter.go:293-302`,
  `internal/sidecar/pending_calls.go:72-74`, `internal/sidecar/reader.go:49-53`, `internal/sidecar/client.go:30`.
- **Measured:** a fake sidecar that exits on its first `agent.run`: three runs, three times "the python sidecar stopped
  unexpectedly (exit status 1)", one process start.
- **Consequence:** in a chat session research, design, build and the core judge are all dead after one crash. The message
  does not say that a restart of forge helps, and the agent spends model calls on tools that cannot work.
- **Fix:** when a call ends with `ErrSidecarCrashed` or `ErrSidecarProtocolViolation` from the client, `Run` and `Fork` drop
  that client under `startMutex` (only when it is still the current one) and close it. The next call starts a new process.
  The failed run itself is not repeated, so nothing is done or paid twice.
- **Recorded decision:** this reverses Q04 of `docs/features/002-forge-v1/specs/S17-sidecar-core-adapter.md:392` ("No: later
  calls return the crash error until the process ends"). That was decided when one command was one process. Since ADR 0009
  one process is a whole session.
- **Files:** `internal/adapters/coreadapters/sidecar_core_adapter.go`.
- **Test:** `TestRunStartsANewSidecarAfterACrash`: first run crashes and returns the crash error, second run succeeds, two
  starts; and one that a normal upstream error keeps the same process.
- Impact **medium**, effort **S**, confidence **high** (how often the real host crashes is not known).

### RE-7 - The person cannot see that Forge or the SDK is waiting to try again

- **Problem:** the chat retry writes only a log line, and in the chat session logs go to a file. The Agent SDK reports each
  of its own retries as a `system` message with subtype `api_retry` (try, limit, wait, status); the sidecar drops all
  `system` messages.
- **Evidence:** Forge `internal/services/agent/agent_service.go:298`, `internal/cli/execute.go:103-126`,
  `sidecars/typescript/src/event_mapper.ts:24-35`, `:70-80`. The message type is in the type file of the pinned SDK
  version 0.3.332 (`SDKAPIRetryMessage` in `sdk.d.ts`). Reference: Codex `codex-rs/core/src/responses_retry.rs:201-227`;
  Pi `packages/coding-agent/src/modes/interactive/interactive-mode.ts:4013-4024`.
- **Consequence:** during an outage a research or build step shows only "working" while the SDK waits. The person cannot
  tell a slow model from a rate limit and may stop work that would have gone on.
- **Fix:** the sidecars map `api_retry` to the existing notice event (`assistant_text` with `notice: true`, as already used
  at `sidecars/typescript/src/agent_runner.ts:242`): "The model provider is busy (HTTP 429). Trying again in 8 s (2 of 10)."
  For the chat, add `ModelCallRetrying(wait, reason)` to `Observer` and print one dim line.
- **Files:** `sidecars/typescript/src/event_mapper.ts`, `sidecars/python/forge_sidecar/event_mapper.py`,
  `internal/types/services_agent.go`, `internal/services/agent/agent_service.go`,
  `internal/cli/agentcommands/session_bridge.go`, `session_command.go`, `session_model.go`.
- **Test:** an event mapper test in each sidecar with one `api_retry` message; an agent test that the observer is told once
  per wait.
- Impact **low**, effort **M**, confidence **medium** (the SDK message was read from its types, not seen live).

### RE-8 - One busy moment of a website counts as a lasting refusal

- **Problem:** a page that answers 429 or 503, or a short network error, is tried once. A `robots.txt` that answers 5xx once
  blocks the whole site for the life of the fetcher, which is now the whole chat session.
- **Evidence:** Forge `internal/adapters/webadapters/web_fetcher.go:91-128`, `:166-171`,
  `internal/adapters/webadapters/web_fetcher_robots.go:185-196`, `:214-238`, `internal/app/app.go:1179`,
  `internal/services/research/quote_verifier_service.go:1003-1017`. When no claim is verified for this reason, the advice
  is `NoVerifiedClaimsAdvice` (`internal/services/agent/agent_tools.go:65`), which does not offer a second try (D1732).
- **Measured:** a page with one 429 and `Retry-After: 1`: 1 request, refused. A `robots.txt` with one 503, then healthy: the
  second fetch was still refused, without asking again.
- **Consequence:** facts from a busy site stay `unverified`, and official documentation can be shut out for a session. The
  effect is limited: quotes copied by `read_page` are not fetched again, and the researcher can use other pages.
- **Fix:** in `Fetch`, try once more after 2 s for 429, 502, 503, 504 and network timeouts; use `Retry-After` when it is at
  most 10 s, else give up at once. Keep the "disallow all" answer for a 5xx robots file, as RFC 9309 asks, but do not save
  it, so a later page asks again.
- **Recorded decision:** D07 of `docs/features/002-forge-v1/specs/S31-quote-verifier.md:62` caches the robots answer for "one
  fetcher instance (one run)". Not saving the 5xx answer keeps the intent of that decision.
- **Files:** `internal/adapters/webadapters/web_fetcher.go`, `web_fetcher_robots.go`.
- **Test:** `TestFetchTriesABusyPageOnceMore`, `TestFetchDoesNotRetryA404`, `TestABusyRobotsFileIsAskedAgain`.
- Impact **low**, effort **S**, confidence **high**.

## Related findings in report 02

Two problems of this topic are written up there and not repeated here. The probes for this report confirm both.
- MS-1: `finish_reason` `error`, `length` and `content_filter` are accepted as a good answer. Measured here: "I will now"
  with reason `error` ended the turn without an error, and `content_filter` gave an empty answer without an error. A reason
  of `error` should join the transient failures of RE-1. A `content_filter` stop must not be retried unchanged (vault
  `content-filter-retry-without-guidance`).
- MS-2: a stream that goes silent has no limit. Measured here: still blocked after 45 s.

## Does not apply

- **WebSocket fallback, token refresh, subscription limits:** Forge has one HTTP transport and one plain API key.
- **Jitter:** it spreads many clients. A session makes one chat call at a time.
- **Unlimited reconnects (Codex feature flag):** a workflow run should end with a clear error, not wait for hours.
- **Falling back to the core judge when codex fails or is out of quota:** Forge refuses this on purpose, so the judge's model
  family never changes silently (`internal/adapters/judge_adapter_factory.go:102-119`, ADR 0007).
- **A wait between judge tries:** `codex exec` and the SDK already wait and retry inside one call; the tries in Forge are
  mostly for a verdict of the wrong shape.
- **Retry of the generated workflows** (`internal/assets/typescript/runtime/retry.ts` and the Python twin): product code
  with its own spec, not the harness.

## Open questions

- Does OpenRouter send `Retry-After` on its own 429 and on upstream 429? The three other harnesses read it, but no real
  answer was seen here.
- What share of OpenRouter's failures arrive inside a 200 stream? Pi's list has several OpenRouter entries for this, but no
  rate was measured.
- How often does the real sidecar host crash or write a line over 8 MiB? RE-6 matters in proportion to that.
- Does the Python Agent SDK report `api_retry` in the same shape as the TypeScript one? Only the TypeScript types were read.
