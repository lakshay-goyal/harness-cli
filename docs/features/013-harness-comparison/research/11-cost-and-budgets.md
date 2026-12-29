# 11 - Cost, token accounting and budgets

Forge compared with Codex, OpenCode (the archived Go version), Pi and the vault. Forge paths are relative to
`harness-cli/`. Other paths start with `codex/`, `opencode/`, `pi/` or `vault`.

## In short

Forge prices a single model run more carefully than any of the other three: it prefers the real billed cost, labels
estimates, and never shows an unknown price as $0. The weak part is adding runs together and showing the result. In the
chat, the number called "total" holds only the chat model's own calls, so the cost of research, design, build and
verify is missing from the screen and from `/cost`. The per-run `summary.json` can count a call twice, or lose a known
cost completely. One retry path drops the first attempt's tokens, which lets the fix loop go past its hard token
budget. Normal use has no spend limit at all, although the bench already has one that could be copied.

"Confirmed by probe" below means I ran a small Go test from the scratchpad against the unchanged code, with fake
adapters and no paid calls. Everything else comes from reading the code.

## How Forge works today

**Two events per core call.** The core adapter sends `run_finished` for each run. `RunModelCall` sends one `model_call`
for the whole logical call (`internal/services/shared/helper_model_call.go:59`). Chat calls go straight to OpenRouter
and send only `model_call`.

**The project total.** The event log adds the cost of each `run_finished` to `BuildCostUSD`
(`internal/services/shared/event_log_service.go:260`). From `model_call` it counts only Codex calls and tokens (`:246`).

**The chat total.** `addCallToSessionUsage` (`internal/services/agent/agent_service.go:150`) adds each successful chat
call (`:278`) and helper chat call (`:379`). The screen receives that usage through `ModelCallFinished`
(`internal/cli/agentcommands/session_bridge.go:49`). Events of the phases go through `forwardEvent` (`:65`), which takes
only Codex tokens from them.

**Price quality.** The sources are the real OpenRouter cost, an OpenRouter list price, a Claude list price and unknown.
`CostText` (`internal/mappers/sharedmappers/cost_text.go:15-29`) shows estimates and unknown amounts as such.

**Limits.**

| Limit | Where | What it covers |
|---|---|---|
| Token budget in each profile (50,000 to 300,000) | `internal/assets/profiles/*.yaml` | one run |
| 25 steps, then "Continue?" | `internal/services/agent/agent_service.go:28`, `:191` | one chat prompt |
| Fix-loop tokens and tries (200,000 tokens by default) | `internal/config/fix_config.go`, `internal/services/verify/fix_loop_service.go:534` | one fix loop |
| `MaxCostUSD` | `internal/services/bench/bench_runner_service.go:384` | bench only |
| The product's monthly budget | `internal/services/lintrules/cost_budget_rule.go` | the finished workflow, not Forge's own spend |

**Models for small jobs.** `HelperModelName` (`internal/app/app.go:1041`) uses `FORGE_HELPER_MODEL`, else the login
model, and Haiku only when there is neither.

## How the others do it

| Question | Forge | Codex | OpenCode (Go) | Pi |
|---|---|---|---|---|
| Real billed cost | Yes, preferred | No prices, tokens only | No, fixed price table | Yes, for OpenRouter |
| Unknown price shown as unknown | Yes | Not applicable | No evidence found | Not checked in depth |
| Cost of nested work in the session total | **No** | Shared token budget for the agent tree | Yes, child added to parent | Yes, all session entries |
| Cost per model or part in the UI | **No** | No | No | Yes, per model plus tools and summaries |
| Spend or token limit for a whole session | **No** | Yes, tokens | None found | None (vault) |
| Own model for small jobs | Environment variable only | Yes, for titles | Yes, title and summarizer | Not checked |
| User's own provider key | Sidecar yes, chat **no** | Not applicable | No | Yes, adds the upstream cost |

- **Codex.** One rollout budget is shared by the whole agent tree (`codex/codex-rs/core/src/rollout_budget.rs:28`).
  `check_start` refuses new work once it is spent (`:51`, `rollout_budget/work_gate.rs:24`), while work already running
  still reports its usage (`record_usage` `:103`, `enforce_posted_limit` `:160`). Each model request checks the budget
  first (`core/src/model_request.rs:12-26`). Thread titles use a fixed smaller model with a fallback
  (`tui/src/app/thread_title.rs:42`, `:108-114`).
- **OpenCode.** `TrackUsage` prices a call from its model table and saves it on the session
  (`opencode/internal/llm/agent/agent.go:494-505`). A sub-agent's cost is added to its parent
  (`agent-tool.go:90`). Titles and summaries have their own models (`agent.go:86`, `:93`), and the summary cost is
  counted (`:682`).
- **Pi.** Totals include assistant messages, tools and summaries
  (`pi/packages/coding-agent/src/core/usage-totals.ts:12-66`). `/session` shows a per-model breakdown and the cached
  share (`modes/interactive/interactive-mode.ts:7119-7190`). For OpenRouter it takes the billed cost, and with the
  user's own key it adds the upstream cost (`pi/packages/ai/src/utils/openrouter-cost.ts:30-55`).
- **Vault.** The relevant failures are `usage-double-counting`, `streamed-usage-misread`, `usage-priced-at-wrong-rate`,
  `billed-call-lost-on-parse-error` and `output-token-cap-misbudgeted` (`vault Failures/02-model-interface/`).

## What Forge already does well

- It prefers the real cost, and reads the cost of unnamed helper calls from OpenRouter's generation record.
- An unknown price is never $0. The bench even reserves $0.05 for each run of unknown cost
  (`internal/services/bench/bench_runner_jobs.go:16`).
- The sidecar counts each message id once and handles running totals, which covers `usage-double-counting` and most of
  `streamed-usage-misread` for core runs (`sidecars/typescript/src/usage_tracker.ts`).
- Stopped runs can still report their usage (`internal/adapters/coreadapters/sidecar_core_adapter.go:539-552`).
- A resumed session adds only its new cost (`computeCostIncrement` in `event_log_service.go`).

## Findings

### CB-1 - The chat's "total" leaves out the cost of every phase

- **Problem:** the status line, footer and `/cost` count only the chat model's own calls. A phase's `run_finished`
  event reaches the screen, but its cost is ignored. The other direction is missing too: chat calls never enter the
  project's `BuildCostUSD`, although a comment says every non-Codex call was already counted.
- **Evidence:** Forge `internal/cli/agentcommands/session_bridge.go:63-79`,
  `internal/cli/agentcommands/session_model.go:301`, `:387-398`, `internal/commands/cost_command.go:25-28`,
  `internal/services/shared/event_log_service.go:245-249`. Reference: `opencode/internal/llm/agent/agent-tool.go:90`,
  `pi/packages/coding-agent/src/core/usage-totals.ts:66`.
- **Confirmed by probe:** after a $0.02 chat call and a build run of $3.00, the screen showed
  `Build  build (0 s)  total $0.02`, and the footer showed `$0.02`.
- **Consequence:** a person sees a few cents while a build spends dollars. Spec S08's own example shows the total
  rising from Design to Build. Phase commands are hidden (D1697), so the only other route is asking the agent, whose
  `project_status` tool returns `build_cost_usd` (`internal/services/agent/agent_tools.go:123`).
- **Fix:** in `forwardEvent`, send a `PhaseCostMessage` for each `run_finished`, with its own run cost, cost source,
  tokens and current phase. Do not use the core's `model_call`, or the run is counted twice. Keep phase cost beside
  chat cost in the session model, show the sum as the total, and mark estimates and unknown parts. Let `/cost` print
  one line for the chat and one for each phase. In the event log, add chat calls (provider `openrouter`) to the project
  total and correct the comment.
- **Files:** `internal/cli/agentcommands/session_bridge.go`, `session_model.go`, `session_keys.go`,
  `internal/commands/cost_command.go`, `internal/types` (message and usage fields),
  `internal/services/shared/event_log_service.go`.
- **Test:** feed the screen a $0.02 chat call and a $3.00 `run_finished`; the footer shows $3.02 and `/cost` shows both
  parts. A core `model_call` for the same run changes nothing. A run of unknown cost adds "unknown". In the event log
  test, a chat `model_call` raises `BuildCostUSD` once.
- **Impact:** high. **Effort:** M.

### CB-2 - Normal use has no spend limit

- **Problem:** each run has a token budget, but nothing limits the sum of the runs in a session, a phase or a
  `forge -p` run.
- **Evidence:** the limits table above; a limit exists only in `internal/services/bench/bench_runner_service.go:384`.
  Reference: `codex/codex-rs/core/src/rollout_budget.rs:51`, `:160`, `codex/codex-rs/core/src/model_request.rs:12-26`.
- **Consequence:** many runs that are each inside their budget can still add up to a large bill. With `forge -p`,
  nobody may be watching, and print mode shows no cost at the end
  (`internal/cli/agentcommands/session_command.go:104-136`).
- **Decisions:** D1717 (feature 009) put a spend cap out of scope as a "separate feature". This is that feature, so it
  does not reverse the decision. S08 already says that a limit must not treat "unknown" as free.
- **Fix:** add an optional spend limit in dollars, off by default. Check it before each chat model call and before each
  core run starts; let running work finish and report. In the chat, ask "Continue?" as the step limit does. With
  `forge -p`, stop with a typed error. For unknown prices, use a token limit next to the dollar limit. Build CB-1
  first, because the limit needs its total.
- **Files:** a new `internal/config/spend_config.go`, `internal/services/shared/` (one guard),
  `internal/services/agent/agent_service.go`, `internal/services/shared/helper_model_call.go`,
  `internal/services/shared/thinking_judge.go`, `internal/apperrors/sharederrors/`, `internal/app/app.go`.
- **Test:** with a $1 limit and a fake core that costs $0.60 a run, the third run does not start and the typed error
  names the limit and the amount spent. Runs of unknown cost stop at the token limit. Without a limit nothing changes.
- **Impact:** medium. **Effort:** M.

### CB-3 - A retry after the time limit loses the first attempt's usage

- **Problem:** `RunModelCall` promises "the summed usage of every paying attempt". After a time limit,
  `retryModelCallOnTimeLimit` overwrites the first result. The judge wrapper does the same. The other retry, for an
  answer that is too long, does add both.
- **Evidence:** Forge `internal/services/shared/helper_model_call.go:26-27` (promise), `:95` (overwritten), `:149`
  (correct in the other path), `internal/services/shared/thinking_judge.go:109`. Budget that uses the number:
  `internal/services/verify/fix_loop_service.go:534`. Vault: `billed-call-lost-on-parse-error` (same kind of loss).
- **Confirmed by probe:** a first attempt of 13,000 tokens and $0.40, then a retry of 1,500 tokens and $0.10, returned
  1,500 tokens and $0.10.
- **Consequence:** the fix loop can pass its hard token budget by up to one full attempt for each time-limit retry. The
  `model_call` event and the token counts in phase records are too low as well. `BuildCostUSD` stays right, because it
  uses `run_finished`.
- **Limit of the finding:** the loss needs the stopped attempt to report usage. The sidecar adapter supports that
  (`sidecar_core_adapter.go:539-552`), but I did not check how often a real stopped run does.
- **Fix:** keep the first result's usage in both functions and add it with the existing `addRunUsage`. Fix CB-4
  together with this, because a summed `model_call` no longer matches its two `run_finished` events.
- **Files:** `internal/services/shared/helper_model_call.go`, `internal/services/shared/thinking_judge.go`.
- **Test:** a fake core that returns usage and hits the limit, then answers: the result and the single `model_call`
  hold both usages. The same for the judge. A fix-loop test stops at its token budget when the first attempt used it up.
- **Impact:** medium. **Effort:** S.

### CB-4 - `summary.json` can double a cost, lose it, or label an estimate as real

- **Problem:** the summary adds up both event types and removes a duplicate only when tokens, cost and source match
  exactly. Three cases go wrong:
  1. After an answer-size retry, one `model_call` holds A+B while two `run_finished` events hold A and B. Nothing
     matches, so all of it is counted twice.
  2. One call of unknown cost sets the whole `cost_usd` to null. Codex calls never have a price, and a failed chat
     attempt is also unknown.
  3. The last cost source wins, so an estimate followed by a real cost is labelled `openrouter_cost`.
- **Evidence:** Forge `internal/services/shared/run_summary_service.go:218-254` (counting), `:308-324` (source),
  `:327-340` (null), `internal/services/agent/agent_service.go:393-402` (failed chat call). Vault:
  `usage-double-counting`. Reference: Pi keeps one usage per session entry,
  `pi/packages/coding-agent/src/core/usage-totals.ts:22-66`.
- **Confirmed by probe:** (1) a call that cost $0.50 was written as $1.00, with 20,000 input tokens instead of 10,000;
  (2) a known $2.50 became null after one Codex call; (3) a $1 list-price estimate plus a $1 real cost was labelled
  `openrouter_cost`.
- **Consequence:** the one-page record of a run is wrong for the runs a person most wants to understand: those with
  retries or a Codex review. The existing test covers only the simple case where both events match.
- **Fix:** give each kind of call one source. Core calls: only `run_finished`. Chat calls: only `model_call` with
  provider `openrouter`. Codex calls: their own count and tokens, as S08 asks. Remove the signature matching. Keep the
  known sum in `cost_usd`, add `unknown_cost_tokens`, `codex_calls` and `codex_tokens`, and use the weakest cost source.
  This changes the file's schema version. First check that every core and judge call sends a `run_finished`; the
  scripted fakes may not.
- **Files:** `internal/services/shared/run_summary_service.go`, `internal/models/sharedmodels/run_summary.go`,
  `tests/internal/services/shared/run_summary_service_test.go`.
- **Test:** the three probe cases become tests: $0.50 stays $0.50, $2.50 plus a Codex call stays $2.50 with one Codex
  call listed, and mixed sources report the estimate.
- **Impact:** medium. **Effort:** M.

### CB-5 - Small jobs run on the main model, and only an environment variable changes that

- **Problem:** the use-policy check, focused research questions, quote checks and check examples use the login model
  unless `FORGE_HELPER_MODEL` is set. Chat summaries and reflections always use the chat model. `/models` offers
  default, design, build, review and stronger, but no job for these.
- **Evidence:** Forge `internal/app/app.go:1041-1049`, used at `:1028`, `:1208`, `:1211`, `:1389`;
  `internal/services/agent/agent_context.go:203`, `internal/services/agent/agent_reflection.go:106`,
  `internal/commands/models_command.go:15`. Reference: `opencode/internal/llm/agent/agent.go:86`, `:93`,
  `codex/codex-rs/tui/src/app/thread_title.rs:42`.
- **Consequence:** a person who logs in with an expensive model pays its price for short yes/no and summary work. In
  Forge's own price list Opus costs 40 times as much per token as Haiku
  (`internal/assets/pricing/model_prices.json`). I did not measure what share of a run these calls are.
- **Decisions:** D1709 and feature 009 kept today's default on purpose. This finding keeps that default and only adds a
  visible way to change it.
- **Fix:** add a `helper` job to the models block and to `/models`. Order: environment variable, `helper` job, login
  model, Haiku. Use it for chat summaries and reflections only when it is set, because a weak summary can lose facts.
- **Files:** `internal/models/sharedmodels/project_config.go`, `internal/services/shared/model_jobs.go`,
  `internal/commands/models_command.go`, `internal/app/app.go`, `internal/services/agent/agent_context.go`,
  `internal/services/agent/agent_reflection.go`.
- **Test:** with `helper` set, the use-policy and summary requests carry that model; without it, both carry today's
  model; the environment variable still wins.
- **Impact:** medium. **Effort:** S.

### CB-6 - With the user's own provider key, the chat cost is shown as exact but is only part of the bill

- **Problem:** the chat client does not read `is_byok`. With the user's own provider key, `cost` is not the whole cost.
  Forge's sidecar and generation reader already know this; the chat does not.
- **Evidence:** Forge `internal/adapters/openrouteradapters/chat_client.go:175-181`,
  `internal/adapters/openrouteradapters/chat_response_builder.go:58-71`; the correct rule is at
  `internal/adapters/openrouteradapters/generation_cost_reader.go:49` and
  `sidecars/typescript/src/usage_tracker.ts:178-182`. Reference: `pi/packages/ai/src/utils/openrouter-cost.ts:33-52`.
- **Confirmed by probe:** a local test server sent a cost of $0.02, `is_byok: true` and an upstream cost of $0.42. The
  client returned $0.02 with `CostIsUnknown` false.
- **Consequence:** these users see a chat cost far below what they pay, with no sign that a part is missing.
- **Fix:** read `is_byok` and `cost_details.upstream_inference_cost`. With an own key and an upstream cost, add the two.
  With an own key and no upstream cost, mark the cost unknown, as the sidecar does.
- **Files:** `internal/adapters/openrouteradapters/chat_client.go`,
  `internal/adapters/openrouteradapters/chat_response_builder.go`.
- **Test:** three streamed answers: no own key gives the cost; own key with an upstream cost gives the sum; own key
  without it gives unknown.
- **Impact:** low. **Effort:** S.

**See also:** MS-4 in `02-model-streaming.md`. Failed, stopped and usage-less chat calls are missing from the session
cost. It is part of this topic but is not repeated here. CB-1 and MS-4 touch the same total, so build them together.

## Does not apply

- **Service tiers and longer cache lifetimes** in price tables: Forge uses the real billed cost first.
- **Subscription limits:** Forge pays per call through OpenRouter.
- **Endless goal continuation:** the chat asks "Continue?" after 25 steps.
- **Dropping client prices, as Codex does:** Forge shows dollars and needs list prices when no real cost arrives.

## Open questions

- Does a real sidecar run stopped by the time limit usually return its usage? This decides how often CB-3 happens.
- Does OpenRouter bill a chat stream that the user stops? This matters for MS-4.
- Chat input tokens include cached tokens, while sidecar runs keep them apart, and the chat client does not read
  `cached_tokens`. The token counts in `summary.json` therefore seem to mix two meanings. I did not probe this.
- Cached tokens do not count toward a run's token budget (decision D13). A long run with much cached input can cost
  more than its budget suggests. This is a recorded choice, not a bug.
- How much of a normal run's cost comes from small jobs? A real run's event log would show whether CB-5 is worth more.
