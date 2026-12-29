# 10 · Prompt caching

## In short

The start of Forge's chat request is stable: one system prompt per session, 23 tools in a fixed order, and append-only
messages. That is the hard part, and Forge has it right. What is missing is everything around it. Forge never asks for
caching, so a chat on an Anthropic model pays full price for the whole conversation on every step. It sends no session id,
so OpenRouter may move the default model between providers until a cache hit happens by luck. Above half of the context
window, compaction can rewrite an old message before every call and make about 10,000 tokens uncached each time. And
Forge drops the cached-token count, so none of this can be seen.

How numbers are labelled: **measured** means a local probe with a fake model client (no paid calls) running the real
agent service, toolbox and compaction code. The probe compares the text of consecutive requests, so it shows which tokens
*could* be cached, not what a provider did cache. Tokens in the probe are characters ÷ 4. OpenRouter behaviour comes from
its public [prompt caching page](https://openrouter.ai/docs/guides/best-practices/prompt-caching), read on 2026-12-22
through a tool that summarises pages. No live call checked it.

## How Forge works today

**Chat agent (direct OpenRouter calls)**

- The system prompt is the embedded text plus a memory block, built once in `NewSession`
  (`internal/services/agent/agent_service.go:78-97`). Memory saved during a session does not change it.
- Tools are a fixed slice, not a map (`internal/services/agent/agent_toolbox.go:40-68`), with fixed descriptions and
  schemas. `Definitions()` walks it in order (`:85-91`).
- Every call sends the model, all messages, all tools and the effort (`agent_service.go:425-433`).
- The task card is added to the user message when it is stored (`agent_service.go:115-119`), not at send time, so an old
  message keeps its bytes.
- The JSON body has `model`, `messages`, `tools`, `stream`, `reasoning` and `usage`, and nothing about caching, session
  or provider (`internal/adapters/openrouteradapters/chat_client.go:125-132`, `:143-156`). The headers are only the key,
  the content type and `X-Title` (`:118-120`).
- The usage reader keeps prompt tokens, completion tokens, cost and reasoning tokens (`chat_client.go:175-181`,
  `chat_response_builder.go:58-71`).
- Measured: the system message is 15,850 bytes and the tools are 15,865 bytes, together about 7,900 tokens on every call.

**What rewrites earlier messages**

| Trigger | What changes | How often |
|---|---|---|
| Context at 50% or more (`agent_context.go:54-64`) | old tool results are tidied, deduplicated, moved or cleared | can be every call, see PC-3 |
| Context still at 75% or more (`agent_context.go:65-71`) | older messages become one summary | at most once per turn |
| Provider refuses the reasoning blocks (`agent_service.go:269-273`) | all reasoning blocks are removed | once per session |
| `/model`, `/compact`, `/clear` | the user asked for it | rare |

**Pipeline phases (sidecar)** go through the Claude Agent SDK to OpenRouter
(`internal/adapters/openrouteradapters/sidecar_environment.go:20-29`). The SDK builds the request and its cache markers.
Forge reads cache reads and writes (`sidecars/typescript/src/usage_tracker.ts:158-161`), prices them separately
(`internal/services/shared/price_calculation.go:36-41`), and leaves them out of the token budget
(`usage_tracker.ts:4`, decision D345 of feature 002).

## How the others do it

| | Forge | Codex | OpenCode (Go) | Pi |
|---|---|---|---|---|
| Stable start of the request | yes | yes, sorted tools | date in the prompt; MCP tools in map order | yes |
| Asks for caching on Anthropic models | **no** | does not apply (OpenAI) | yes: system, last tool, last 2 messages | yes, also through OpenRouter |
| Session id for routing | **no** | yes | no | yes, `x-session-id` for OpenRouter |
| One-off calls kept apart | nothing to keep apart | shares the family key | not checked | no cache write, fresh id |
| Reads cached tokens | sidecar only, **not chat** | yes | yes | yes |
| Shows cached tokens | **no** | yes | counted in cost | yes, plus a miss notice |

- **Codex** sends a `prompt_cache_key` derived from the session (`codex-rs/core/src/client.rs:884-905`) and shows
  "(+ N cached)" in its totals (`codex-rs/tui/src/token_usage.rs:84-88`). It sorts tool definitions by name
  (`codex-rs/tools/src/code_mode.rs:151`). When a compaction request is too long it drops messages so that the cached
  prefix survives (`codex-rs/core/src/compact.rs:392`).
- **OpenCode (Go)** marks the last two messages (`internal/llm/provider/anthropic.go:60-92`), the last tool (`:135-139`)
  and the system prompt (`:186-194`), and reads cached tokens (`internal/llm/provider/openai.go:385-392`). Its prompt
  holds today's date (`internal/llm/prompt/coder.go:174-184`), and its MCP tools come from a Go map
  (`internal/llm/agent/mcp-tools.go:173`). Forge has neither problem.
- **Pi** is the closest match because it also talks to OpenRouter's chat API. For `anthropic/*` models on OpenRouter it
  adds cache markers (`packages/ai/src/api/openai-completions.ts:1587`, placed at `:1007-1041`). It sends `x-session-id`
  (`:693-695`) and reads `prompt_tokens_details` (`:1470-1486`). Summaries use no cache write and a fresh id
  (`packages/coding-agent/src/core/compaction/compaction.ts:628-634`). It works out missed tokens per turn
  (`packages/coding-agent/src/core/cache-stats.ts:70-86`).

## What Forge already does well

Checked against each vault failure note in `Failures/06-caching/`:

- `volatile-system-prompt-prefix`: handled. The prompt is built once per session and has no clock in the fixed text.
- `nondeterministic-tool-order-busts-cache` and `late-tool-change-rewrites-cache`: handled. Measured: the tools JSON was
  identical in consecutive requests.
- `ephemeral-history-rewrite-busts-cache`: handled for user messages. The task card is stored with the message.
- `side-request-cache-pollution`: handled today, because nothing is cached or routed on purpose. PC-1 and PC-2 must keep
  it that way.
- A missing cache price counts as the input price, never as free (`model_price_fetcher.go:115-122`).

## Findings

### PC-1 · Chats on Anthropic models never use the prompt cache

- **Problem:** Anthropic models cache only when the request asks for it. Forge never asks. The model is the user's
  choice, and `/model` itself suggests `anthropic/claude-sonnet-5.5`.
- **Evidence:** `internal/adapters/openrouteradapters/chat_client.go:125-132` (no cache field) and
  `internal/commands/model_command.go:14`. Reference: `pi/packages/ai/src/api/openai-completions.ts:1587` and
  `:1007-1041`; `opencode/internal/llm/provider/anthropic.go:135-139`, `:186-194`. Vault
  `cache-breakpoints-miss-stable-segments` and `cache-marker-namespace-mismatch` ("off without any error").
- **Consequence:** every step pays full input price for the whole conversation. In a simulated session of 120 calls
  (10 turns of 12 calls, 8,000-character reads), 5.24 million prompt tokens were sent and 94.4% of them repeated the
  previous request (measured). With Forge's own price table for Sonnet 5.5 (`internal/assets/pricing/model_prices.json`)
  that input costs about $10.48 without caching and about $1.23 with it. This is a calculation that assumes every
  repeated token is a cache hit, so calls less than 5 minutes apart.
- **Fix:** add an optional top-level `cache_control` object with type `ephemeral` to `chatRequestBody`. Set it only when
  the model id on the wire starts with `anthropic/` and the request belongs to the conversation, not to a summary or
  reflection. OpenRouter then moves the cache point forward itself, so the shape of the messages does not change. Keep the
  default 5-minute lifetime; the 1-hour one costs 2x to write.
- **Files:** `internal/adapters/openrouteradapters/chat_client.go`, `internal/types/adapters_openrouter_adapters.go`,
  `internal/services/agent/agent_service.go`, `tests/internal/adapters/openrouteradapters/chat_client_test.go`.
- **Test:** `TestStreamChatAsksForCachingOnlyOnAnthropicConversationCalls`: the field is present for `claude-opus-5-5`,
  and absent for `deepseek/...` and for a one-off call. Before release, make one live check that `cached_tokens` is
  above 0 on the second call.
- **Impact:** high (for Anthropic users; no effect on the default model) · **Effort:** S · **Confidence:** high

### PC-2 · No session id, so OpenRouter may switch providers between steps

- **Problem:** a provider's cache only helps when the next call reaches the same provider. OpenRouter's page says that
  without a `session_id` it starts to stick to a provider only after it has seen a cache hit. With one, it sticks from the
  first successful call. Without an id it recognises a conversation by its first system message and first other message,
  and Forge's automatic summary replaces that second one.
- **Evidence:** `chat_client.go:118-120` and `:125-132` (no id sent); `internal/services/agent/agent_context.go:154-158`
  (the summary replaces message 1). `Session.ID` already exists (`agent_service.go:91`). Reference:
  `pi/packages/ai/src/api/openai-completions.ts:693-695`, `codex-rs/core/src/client.rs:884-905`; vault
  `cache-affinity-lost-across-reopen`.
- **Consequence:** with a model that several providers serve, early steps, and steps after a summary, can land on a cold
  provider and pay full price and extra latency for the whole prompt. This also covers the default DeepSeek model, which
  caches without being asked and reads the cache at 0.1x. How often it happens was not measured.
- **Fix:** add `SessionID` to `types.ChatRequest`, fill it from `session.ID` in `chatRequest`, and send it as `session_id`
  in the body when it is not blank. Summary and reflection calls leave it blank. The same "is it blank" check can decide
  PC-1. The id is only a start time and holds nothing about the person or project.
- **Files:** the same as PC-1, plus `tests/internal/services/agent/agent_service_test.go`.
- **Test:** `TestRunTurnSendsTheSameSessionIDOnEveryStep` and `TestSummaryCallSendsNoSessionID`, both with
  `FakeChatClient`; one client test that the JSON body holds `session_id`.
- **Impact:** medium · **Effort:** S · **Confidence:** medium (the gap is certain, the size of the loss is not)

### PC-3 · Above half of the window, compaction rewrites an old message before almost every call

- **Problem:** `ManageContext` runs all tool-result steps whenever the context is at 50% or more, however little there is
  to gain. After the first big clean-up, each new tool result pushes exactly one older result out of the "newest 4". That
  one result is moved to a file, the request changes there, and everything after it is uncached. The trigger uses the
  provider's count, which includes reasoning and tools, but these steps shrink only tool results, so the context can stay
  above 50% for a long time.
- **Evidence:** `internal/services/agent/agent_context.go:54-64`, `internal/services/agent/agent_compaction_offload.go:22-35`,
  `internal/services/agent/agent_compaction.go:124-132`. Reference: Codex trims so that the prefix survives
  (`codex-rs/core/src/compact.rs:392`); vault `ephemeral-history-rewrite-busts-cache` for the general rule.
- **Consequence (measured, 120 calls, 128,000-token window):**

  | Reasoning per step | Calls that rewrote history, today | With the fix | Input cost today* | With the fix* |
  |---|---|---|---|---|
  | none | 5 | 5 | 789,000 | 789,000 |
  | 500 tokens | 49 | 13 | 1,385,000 | 1,249,000 (10% less) |
  | 1,500 tokens | 85 | 15 | 2,663,000 | 2,113,000 (21% less) |

  \* In full-price input tokens, a cached token counted as 0.1. Summary calls are not included; the fix made 1 and 2 more
  of them in the last two rows. In the 500-token run, nearly every call from 77 to 119 rewrote history and resent about
  10,600 to 11,000 tokens to remove about 2,000. The user pays more and waits longer in exactly the long sessions that
  compaction should help.
- **Fix:** add up the size of the results that would be moved or cleared, and run `CompactToolResults` only when they
  free at least 10% of the window (a named constant). Keep the 75% summary check after it as it is. `/compact` is not
  affected. The order from decisions D4 and D11 of feature 010 stays; only the trigger described at
  `docs/features/010-agent-memory-and-context/README.md:65` changes.
- **Files:** `internal/services/agent/agent_context.go`, `tests/internal/services/agent/agent_context_test.go`,
  `docs/features/010-agent-memory-and-context/README.md`.
- **Test:** `TestManageContextLeavesHistoryAloneWhenLittleCanBeFreed`: `LastPromptTokens` at 60% and one old big result;
  the messages stay byte-identical. A second case with enough old results still moves them.
- **Impact:** medium · **Effort:** S · **Confidence:** high

### PC-4 · Cached tokens of chat calls are dropped, so nobody can see whether caching works

- **Problem:** OpenRouter reports cached tokens in `prompt_tokens_details`. Forge does not read that field for chat calls.
  The `model_call` event has no cache field, and the run summary counts cached tokens only from sidecar runs. It also adds
  chat input that includes cached tokens to sidecar input that leaves them out.
- **Evidence:** `chat_client.go:175-181`, `chat_response_builder.go:58-71`, `agent_service.go:394-402`,
  `internal/types/adapters_event_adapters.go:206-220`, `internal/services/shared/run_summary_service.go:222-223` and
  `:237`, `internal/commands/cost_command.go:24-27`. Reference: `pi/packages/ai/src/api/openai-completions.ts:1470-1486`,
  `codex-rs/tui/src/token_usage.rs:84-88`; vault `Absences/no-cache-miss-detection`.
- **Consequence:** `/cost` shows "5.2M tokens in" next to a price that does not fit, and the saved summary reports 0
  cached for the chat. A later change that breaks the cache would show up only as a higher bill. The cost itself is right,
  because OpenRouter reports it.
- **Fix:** read `cached_tokens` and `cache_write_tokens` into `ChatUsage`, and add cached tokens to `SessionUsage`. In
  `usageOfChatCall`, put them in the cache fields and take them out of `InputTokens`, never below 0, so that chat and
  sidecar mean the same thing. Keep the full prompt count for `LastPromptTokens`. Add cached tokens to the `model_call`
  event and to its sum, without counting a sidecar call twice (`addRunFinished` already adds those). Show
  "(4.9M cached)" in `/cost`. A miss detector like Pi's is not needed yet.
- **Files:** `chat_client.go`, `chat_response_builder.go`, `internal/types/adapters_openrouter_adapters.go`,
  `internal/types/services_agent.go`, `internal/types/adapters_event_adapters.go`,
  `internal/adapters/eventadapters/best_effort_event.go`, `internal/services/agent/agent_service.go`,
  `internal/services/shared/run_summary_service.go`, `internal/commands/cost_command.go` and their tests.
- **Test:** a client test with 100 prompt tokens of which 80 are cached; a service test that the event has 20 input and 80
  cached while `LastPromptTokens` stays 100; a summary test with one chat call and one sidecar run; a `/cost` text test.
- **Impact:** medium · **Effort:** M · **Confidence:** high

Suggested order: PC-2 and PC-1 together (one new request field), then PC-4 to check them live, then PC-3.

## Does not apply

- **Cache warming** (Pi) and **1-hour retention:** warming costs money while the person is away, and nothing shows a need.
- **`previous_response_id` deltas** (Codex; vault `incremental-request-diverges-from-history`): Forge always sends the
  whole conversation over the chat API.
- **Saved cache identity across restarts:** a session lives only in memory (ADR 0009). If sessions can be resumed one day,
  the id must be saved with them.
- **Tools that change mid-session:** Forge has no MCP servers or plugins in the chat.
- **Per-request billing line of the Agent SDK:** the SDK can put changing ids at the top of its system prompt, which would
  break caching elsewhere. In the program bundled with the pinned Python SDK 0.2.189, those ids are added only for
  Anthropic's own address. With the OpenRouter address Forge sets, only a version and an entry point remain. The pinned
  TypeScript SDK (0.3.332) is not installed here and was not checked.
- **Moving the task card behind the shared text in phase prompts:** the card comes first by design (S07 step 7,
  `internal/services/shared/task_card.go:138-139`), so two node prompts share little of the user message. The framework
  page behind it is only 1.4 to 3.4 KB, so the gain is too small to reverse that choice.

## Open questions

1. How often does OpenRouter move a DeepSeek chat between providers today? It needs a few paid calls, with PC-4 in place.
2. On Anthropic models, does the automatic cache point still find the older prefix after a compaction rewrote a message
   in the middle? As far as I know, Anthropic looks back only about 20 blocks. If it misses, a second cache point on the
   system message would protect the first 7,900 tokens.
3. Do sidecar runs on non-Anthropic models get cache hits through OpenRouter, and would a session id per sidecar help?
   Forge already saves the cache-read counts of those runs, so a real project's `.forge/events.jsonl` can answer it.
4. OpenRouter's page says Qwen models need cache marks on single content blocks and does not say that the top-level field
   works for them. PC-1 therefore covers only `anthropic/*`.
5. The thinking effort can change once when the difficulty number is saved (`agent_service.go:405-422`). Whether that
   drops the cached messages depends on the provider and was not tested.
