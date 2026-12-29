# 09 · Context management and compaction

Topic: when Forge shrinks the conversation, how it counts tokens, moving tool results to files, the summary, repeated
compaction, and what is lost. Vault group: `Failures/05-context`, `Concepts/05-context`.

Paths without a prefix are in harness-cli; `agent_*.go` files are in `internal/services/agent/`. `codex/`, `opencode/` and
`pi/` are the local clones. "Vault" is harness-learning. "Probe" is a small Go test run from the scratchpad against the real
agent service with a fake model. Nothing was added to the repo and no paid model was called.

## In short

Forge's design is good: it first moves old tool results to files, and only then pays for a summary. It never splits a tool
call from its result, it keeps the latest request word for word, and a failed summary leaves the conversation as it was.
The weak part is what goes into the summary. Every message is cut to 3,000 characters first, and that includes the previous
summary and the person's own long messages, so a second compaction can lose decisions and next steps without a word.
A summary also drops the paths of the saved tool results, and `/compact` never saves the newest four. Forge uses one window
size for every model, the fullness estimate is too low right after results are moved, and automatic compaction is invisible.

Three related problems are already filed by other readers and are not repeated as findings: the conversation is sent twice
to the summarizer before there is an intent (SP-3), the summary call has no retry (RE-4), and a "too long" refusal from the
provider is not recovered (RE-2). A summary cut at the output limit is accepted as complete (MS-1). My probes confirm all four.

## How Forge works today

- **When.** Before every model call, also between tool calls of one turn (`agent_service.go`, `runAgentLoop`), Forge runs
  `ManageContext` (`agent_context.go:54-72`). At 50% of the window it compacts tool results; if still at 75%, it summarizes,
  at most once per turn (`agent_context.go:20-25`, `:65-68`).
- **Counting.** The larger of the provider's last prompt count and characters / 4 (`agent_context.go:75-81`). The character
  count covers text and tool arguments, not reasoning blocks or tool definitions (`:84-93`).
- **Window.** `FORGE_AGENT_CONTEXT_TOKENS`, or 128,000 for every model (`internal/config/memory_config.go:25-37`,
  `internal/app/app.go:408`).
- **Tool results**, in this order (`agent_compaction.go:124-132`): remove terminal codes, keep one copy of identical results,
  move big old ones to `.forge/context/` with a path and a 3-line preview (`agent_compaction_offload.go:15-60`), clear what
  could not be moved. The newest 4 results and the memory and question tools are left alone (`agent_context.go:27`, `:48`).
- **Cut point.** The first user or assistant message from which the rest fits in 30% of the window (10% for `/compact`),
  never a tool result and never after the latest user message (`agent_context.go:167-180`).
- **Summary.** Older messages become plain text, 3,000 characters per part (`:221-233`), sent without tools and with a
  six-section prompt (`internal/assets/agent/compaction_prompt.md`). The answer replaces them as one marked user message and
  is saved as an episode (`:154-161`).
- **`/compact [focus]` and `/compact lossless`** do the same on demand and report the sizes (`agent_compaction.go:57-92`).

## How the others do it

| Question | Forge | Codex | OpenCode (Go clone) | Pi |
|---|---|---|---|---|
| Trigger | 50% tool results, 75% summary | 90% of the model's window, hard cap 95% | 95%, only after a finished answer | window minus 16,384 tokens |
| Window size | one setting for all models | per model | per model | per model |
| Old tool results | moved to files | dropped with the history | summarized | summarized |
| Person's messages | cut to 3,000 characters for the summary | newest 20,000 tokens kept word for word | only in the summary | sent whole to the summarizer |
| Second compaction | old summary is one more message, cut to 3,000 | old summary is seen whole | starts at the old summary, seen whole | separate "update this summary" prompt, old summary whole |
| File paths | not carried over | not carried over | asked for in the prompt | list added by code, not by the model |
| Shown on screen | only for `/compact` | yes | yes | yes, with the summary |

Details:

- **Codex.** Limit = the smaller of the configured limit and 90% of the model's window
  (`codex/codex-rs/protocol/src/openai_models.rs:627-638`); the hard cap is at
  `codex/codex-rs/core/src/session/context_window.rs:143`. A move to a model with a smaller window compacts first, with the old
  model (`codex/codex-rs/core/src/session/turn.rs:1912-1949`). The person's newest messages are kept up to 20,000 tokens
  (`codex/codex-rs/core/src/compact.rs:71`, `:760-790`), earlier summaries excluded (`:679`). If the summary request is too
  long, the oldest item is dropped and the call repeated (`:396`).
- **OpenCode (Go).** The check runs on the screen after a finished answer, so a long tool loop is not covered
  (`opencode/internal/tui/tui.go:336-341`). Later requests start at the saved summary
  (`opencode/internal/llm/agent/agent.go:255-266`). An empty summary is an error (`:624-629`).
- **Pi.** Trigger at `pi/packages/coding-agent/src/core/compaction/compaction.ts:267`. Only tool results are cut for the
  summarizer, to 2,000 characters (`compaction/utils.ts:95`, `:121-155`). The old summary goes in its own block with rules to
  preserve it (`compaction.ts:542`, `:729`, `:881`). File lists are appended by code (`:1046`). The token estimate is the last
  provider count plus the messages after it (`:196-227`). A too-long request is compacted and retried once
  (`pi/packages/coding-agent/src/core/agent-session.ts:3278-3319`).

## What Forge already does well

- **No broken tool pairs.** The kept part never starts with a tool result, and cleared results keep their message
  (vault `side-channel-message-splits-tool-pair`).
- **The current request is never summarized**, so the conversation never ends on a bare summary (vault
  `post-compaction-transcript-ends-on-assistant`, `compaction-drops-pending-prompt`).
- **The check runs before every request**, not only between prompts (vault `threshold-check-misses-post-tool-request`).
- **A failed or empty summary changes nothing**, and there is one try per turn, so no loop (vault
  `compaction-failure-crashes-session`, `empty-compaction-summary`, `overflow-compaction-cascade`).
- **The old provider count is dropped after a compaction** (vault `stale-usage-drives-compaction`), and there is a character
  estimate when the provider sends no count (`compaction-starved-by-missing-usage`).
- **The summarizer gets plain text, no tools and capped tool results** (vault `summarizer-continues-conversation`,
  `summarizer-emits-tool-calls`), and the summary is clearly marked (`injected-summary-indistinguishable`).
- **A failed file save does not turn a good result into an error** (vault
  `spill-failure-reports-successful-side-effect-as-failed`), and results that look secret are never written.
- **A bad window setting falls back to the default** (vault `compaction-threshold-underflow`).
- Moving results to files, with a tested way to read them back, is more than any of the three clones does at compaction.

## Findings

### CO-1 · A second compaction cuts the first summary, and long requests, to 3,000 characters

- **Kind:** bug. **Impact:** high. **Effort:** S. **Confidence:** high on the behaviour; how long real summaries are was not
  measured.
- **Problem:** `renderTranscript` cuts every message to 3,000 characters before the summarizer sees it. That is right for tool
  output. It is wrong for the earlier summary, which is the only record of everything before it, and for the person's own
  messages. The summary's last sections are Progress, Errors and Next steps, so those go first. When there is an intent, each
  user message also starts with the task card (`agent_service.go`, `RunTurn`), which uses up part of the 3,000.
- **Evidence:** `agent_context.go:34`, `:221-233`; the prompt asks to keep "every request" and "every value"
  (`internal/assets/agent/compaction_prompt.md`). References: `pi/packages/coding-agent/src/core/compaction/utils.ts:121-155`
  (only tool results are cut), `compaction.ts:542`, `:729`; `codex/codex-rs/core/src/compact.rs:71`, `:760-790`. Vault:
  `Concepts/05-context/iterative-summary-update`, `Failures/05-context/repeated-compaction-drops-kept-messages` (same loss,
  other cause).
- **Probe:** a first summary of 3,719 characters, then `/compact` again: the Decisions, Progress and Next steps sections were
  not in the request. The end of a 3,500-character request was missing too.
- **Consequence:** after two compactions the agent can forget choices the person made, redo finished phases, or build against
  half of a pasted description. Nothing on screen says so. The end-of-session reflection uses the same function and has the
  same gap.
- **Fix:** cut by role. Tool results and tool arguments stay at 3,000. User messages (the earlier summary is one) get a much
  larger limit, for example `maxTranscriptUserPartLength = 40000`. Add one rule to the prompt: "If the conversation starts with
  an earlier summary, carry over everything in it that still holds; it is thrown away after this."
- **Files:** `internal/services/agent/agent_context.go`, `internal/assets/agent/compaction_prompt.md`.
- **Test:** in `agent_compaction_test.go`: a session that starts with a 6,000-character summary whose last line is a marker;
  after `CompactSession` the request holds the marker. A second row: a 6,000-character user message keeps its end, a
  6,000-character tool result does not.

### CO-2 · After a summary the saved tool results cannot be found, and `/compact` never saves the newest four

- **Kind:** bug. **Impact:** medium. **Effort:** S. **Confidence:** high.
- **Problem:** two gaps in one place. (1) The path to a moved result lives only in the message that the summary replaces, and
  the prompt does not ask for these paths. (2) The step that moves results always skips the newest four. `/compact` then
  summarizes those four as well, cut to 3,000 characters, without saving them.
- **Evidence:** `agent_compaction_offload.go:28-30` (newest four skipped), `agent_compaction.go:70-82` (summary right after),
  `agent_context.go:154-161` (messages replaced). Decision D11 of feature 010 says the lossless steps "lose nothing, because
  the agent can read a moved result again". Reference: Pi adds its file lists by code
  (`pi/packages/coding-agent/src/core/compaction/compaction.ts:1046`). Vault: `compaction-drops-harness-state`.
- **Probe:** six results of about 11,000 characters, then `/compact`: 2 of 6 were saved, and 0 paths were left in the
  conversation.
- **Consequence:** the agent reads files or runs tools again that it already ran, and pays for the tokens twice. The files in
  `.forge/context/` are still there but nothing tells the agent about them.
- **Fix:** keeps D11 and makes it true. Before the summary, move every big result inside the part that will be summarized, the
  newest four included. Then let code, not the model, add a short "Saved tool results" list to the end of the summary: one
  line per file with the tool name and path, newest 20. An earlier summary's list is carried over the same way. Use the same
  steps for the automatic summary.
- **Files:** `internal/services/agent/agent_compaction_offload.go`, `agent_compaction.go`, `agent_context.go`.
- **Test:** the probe as a test: six big results, `CompactSession`, then six saved files and six paths in message 1. A second
  `CompactSession` still has them. A result that looks like a secret is not in the list.

### CO-3 · One window size for every model

- **Kind:** reliability. **Impact:** medium. **Effort:** M. **Confidence:** high that the size is fixed; the window of the
  default model could not be checked offline.
- **Problem:** all limits are a share of 128,000 tokens whatever model `/model` picks. With a smaller model the limits are above
  the real window, so compaction starts too late or never. With a larger one, Forge summarizes, and loses detail, at 96,000
  tokens while most of the window is still free.
- **Evidence:** `internal/config/memory_config.go:25-37`, `agent_context.go:55`, `internal/commands/model_command.go` (only the
  model name changes). Forge already downloads OpenRouter's model list every week but reads only the prices
  (`internal/adapters/openrouteradapters/model_price_fetcher.go:55-67`). References:
  `codex/codex-rs/protocol/src/openai_models.rs:627-638`, `codex/codex-rs/core/src/session/turn.rs:1912-1949`. Codex's own model
  file lists windows from 272,000 up. Vault: `auto-compact-threshold-exceeds-window`.
- **Consequence:** with a small model a long session ends in "context too long" errors (RE-2 has the measurement). With a big
  model the person loses detail earlier than needed.
- **Fix:** read `context_length` from the same list and save it next to the price (0 when unknown, so old saved lists still
  load). `ManageContext` asks for the window of `session.Model` on each call: the smaller of the setting (when the person set
  one) and the model's size, or 128,000 when neither is known. For very large models keep an upper limit, because a fuller
  window also costs more on every call; the number is a product choice. This is the follow-up that feature 010 lists as not
  done (`docs/features/010-agent-memory-and-context/README.md:127`). It prevents most overflows; RE-2 recovers from the rest.
- **Files:** `model_price_fetcher.go`, `internal/types/adapters_openrouter_adapters.go`,
  `internal/services/shared/model_price_service.go`, `internal/config/memory_config.go`, `agent_context.go`.
- **Test:** a fetcher row with and without `context_length`; `ManageContext` with a model of 32,000 tokens compacts at 16,000;
  after a change to a larger model the same conversation is left alone.

### CO-4 · Automatic compaction happens in silence

- **Kind:** ux. **Impact:** medium. **Effort:** S. **Confidence:** high.
- **Problem:** an automatic summary replaces older messages with a model-written text, and the person is not told. It is only an
  info log line, and the default log level is `warn`. `CompactionCount` is counted but nothing shows it.
- **Evidence:** `agent_context.go:61-70`, `:149`; `internal/config/config.go:20`; `Observer` has no event for it
  (`internal/types/services_agent.go:205-211`). References: Pi shows a status and then the summary
  (`pi/packages/coding-agent/src/modes/interactive/interactive-mode.ts:3941-3995`); Codex shows an item
  (`codex/codex-rs/tui/src/chatwidget/protocol.rs:821`).
- **Consequence:** the agent seems to stall during the extra model call, and when it later forgets a detail the person cannot
  know why, or that repeating the detail would help.
- **Fix:** add `ContextCompacted(outcome CompactionOutcome)` to `Observer` and call it only after a summary, not for moved
  results. The screen reuses `compactionSummary` (`internal/cli/agentcommands/session_compact.go:34`), for example "Summarized
  the older part of this conversation. Context: ~96k → ~31k tokens". `forge -p` prints the same line.
- **Files:** `internal/types/services_agent.go`, `internal/types/cli.go`, `agent_context.go`, `agent_service.go`,
  `internal/cli/agentcommands/session_bridge.go`, `session_model.go`, `session_command.go`.
- **Test:** `ManageContext` with a summary reports one event with the sizes; with only moved results, or a failed summary, none.

### CO-5 · Right after results are moved, Forge thinks the window is emptier than it is

- **Kind:** bug. **Impact:** low. **Effort:** S. **Confidence:** high on the arithmetic; not seen in a live session.
- **Problem:** when any tool result was changed, Forge forgets the provider's count and falls back to characters / 4. That
  estimate leaves out the tool definitions and the reasoning blocks, which are sent on every call. The 75% check comes right
  after, so it uses the low number and skips the summary. In a tool loop one more result gets old on each step, so this can
  repeat on each step.
- **Evidence:** `agent_compaction.go:129-131`, `agent_context.go:65`, `:84-93`; reasoning is sent back
  (`internal/types/adapters_openrouter_adapters.go:70`). Reference: Pi adds an estimate for new messages to the provider's count
  (`pi/packages/coding-agent/src/core/compaction/compaction.ts:196-227`). Vault: `estimator-undercounts-context`.
- **Probe:** window 8,000, provider count 6,800 (85%), one result moved per step: the estimate fell to about 3,400-3,650 and no
  summary ran in four of four steps. The 23 tool definitions alone are 15,865 bytes, about 4,000 tokens (measured).
- **Consequence:** the summary comes later than designed. On a model whose real window is close to the setting, that can end in
  a refused request.
- **Fix:** keep the provider's count and subtract only what was removed:
  `session.LastPromptTokens -= removedCharacters / charactersPerToken`, never below 0. Keep the reset to 0 after a summary.
- **Files:** `internal/services/agent/agent_compaction.go`.
- **Test:** the probe as a test: the provider said 85%, one result of 1,000 characters is moved, and the summary runs.

## Does not apply

- Failures about session trees and branches (`branch-summary-*`, `compaction-includes-abandoned-branches`): Forge has one line
  of conversation, kept in memory.
- Failures about images and other media (`image-content-poisoning`, `compaction-loses-modality-or-structure`,
  `tool-result-image-routing`): the chat holds text only.
- Extension hooks, remote compaction, parallel summaries (`context-handler-drops-system-state`, `summary-estimator-payload-mismatch`,
  `parallel-side-requests-single-slot-provider`): Forge has none of these.
- `domain-biased-summarizer-prompt`: Forge's prompt is about workflows on purpose, because that is all the agent does.
- `overflow-ignores-autocompact-optout`: there is no switch to turn compaction off.

## Open questions

- **One very long turn is never summarized.** The cut never passes the latest user message, so in a long tool loop, and always
  in `forge -p`, only moving results helps. With 12,000 characters per result and 25 steps per question this should fit in
  128,000 tokens, so I do not call it a bug. With a small model, or many "Continue" answers, it could matter. Pi summarizes the
  start of such a turn (`compaction.ts:478`).
- **Language.** The summary prompt does not say to answer in the conversation's language (vault `side-call-language-drift`). I
  could not test this without a paid call. One line in the prompt would cover it.
- **Task card text.** The summary call says "in a few words" (`agent_context.go:199`) while its prompt asks for every request and
  value. The effect was not measured. SP-3's fix removes the card and this conflict with it.
- **Prompt cache.** Above 50%, each step may rewrite one more old message, which can break the provider's cache from that point.
  The vault's OpenCode notes only prune when at least 20,000 tokens are freed. Whether this costs real money belongs to the
  caching topic.
- **Default model.** I could not confirm the window of `deepseek/deepseek-v4.1-flash` offline.
