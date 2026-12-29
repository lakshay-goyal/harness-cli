# 16 - Subagents and role runs

Topic: the researcher, architect, builder, verifier and judge runs that Forge starts through its sidecars. What each run
gets, how it is kept apart, what comes back, its limits, and what happens when it fails or gets stuck.

## In short

Forge does not let a model start other agents. Go code starts every role run, with a fixed task, a fixed tool list and an
answer schema. That removes most of the failures in the vault: nesting, polling, eager delegation, role escalation and
lost results cannot happen. The weak side is the end of a run. In research, a run that **failed** is recorded like a run
that honestly **found nothing** (SR-1, SR-2). The person is then asked to answer questions, although the real problem was
the provider. A smaller problem is that the silence timer ignores tool work, so a busy researcher can be stopped (SR-3).
Two cost gaps are small (SR-4, SR-5). A crashed sidecar (RE-6) and one slow page blocking all runs (PA-1) also belong to
this topic. Other reports already describe them, so they are only linked here.

## How Forge works today

**Who starts a run.** The chat agent has phase tools such as `run_research`. The tool calls a service, and the service
builds one `AgentRunRequest`. A role run cannot start another one: `Agent` and `Bash` are not in the tool catalogue
(`internal/assets/profiles/tools.yaml`) and the host refuses unknown tools (`sidecars/typescript/src/request_validation.ts:11`).

**Path of one run.** Service → `RunModelCall` (`internal/services/shared/helper_model_call.go:34`) → tool limit wrapper
(`internal/services/shared/tool_limit_adapter.go:23`) → `sidecarCoreAdapter.Run`
(`internal/adapters/coreadapters/sidecar_core_adapter.go:186`) → `agent.run` in one shared sidecar process → Agent SDK.

| Part | What Forge does | Where |
|---|---|---|
| Context | A fresh session for each task. The prompt has a task card and only the needed data | `focused_researcher_service.go:655`, `build_service.go:608` |
| Tools | Chosen per task, then reduced to what the profile allows | `internal/services/shared/tool_limits.go:135-215`, `:299` |
| Gate | Every tool call is asked in Go, with the phase and profile Forge itself stored | `sidecar_core_adapter.go:841-907` |
| Files | New steps have no tools. A repair may read only its own files. Go writes the result | `build_service.go:620-624`, `fix_loop_service.go:577-593` |
| Judge | Empty private folder, no tools, its own system prompt. Codex runs with a read-only sandbox | `core_judge_adapter.go:35-53`, `codex_judge_adapter.go:180-200` |
| Limits | Rounds + 2 turns, tool calls, web calls, token budget, time without text (not for the Python builder, see PR-4) | `tool_limits.go:299-310`, `thinking_limits.go:23-26` |
| At a tool limit | One more turn in the same session without tools: "Answer with what you have, or unknown." | `tool_limit_adapter.go:23-68` |
| Result | JSON that must fit a schema, checked again in Go | `research_facet_service_guards.go:291-331` |
| Stop | Forge cancels its call, then sends `agent.abort` and waits at most 5 s | `sidecar_core_adapter.go:231-243`, `:592` |
| Process | Own process group. It ends when stdin closes, else it is killed | `internal/sidecar/process_unix.go:15`, `client.go:354-378` |

## How the others do it

| | Forge | Codex | OpenCode (Go) | Pi |
|---|---|---|---|---|
| Who starts a child | Go code | the model | the model | the model, only with an example extension |
| Child runs as | a run in a sidecar | a thread in the same process | a session in the same process | a new `pi` process |
| Nesting | impossible | depth limit 1 (V1) | impossible: no agent tool in the child | possible |
| Result | JSON with a schema | last message | last message | last text, 50 KiB per parallel task |
| Failed child | **research: "unknown"**; other phases: a typed error | "Agent errored: ..." and a next step | tool error | marked failed, with the evidence |
| Child cost | from the event log | per thread | added to the parent session | shown per child |
| Silence limit | no answer **text** for 20 to 240 s (180 s or more with a schema) | no **stream event** for 300 s | none found | none found |

- **Codex, failure.** The parent gets a message built from the final *status* of the child. An error becomes "Agent
  errored" with the cause and what to do next (`codex-rs/core/src/session_prefix.rs:20-42`, sent from
  `core/src/agent/control/completion.rs:30`).
- **Codex, silence.** Its timer restarts with every event of the stream (`codex-client/src/sse.rs:23`,
  `model-provider-info/src/lib.rs:75`).
- **Codex, reviewer.** Web search, other agents and approvals are switched off in the config, not only in the prompt
  (`core/src/tasks/review.rs:90-100`). Forge does the same for its judge.
- **Codex, inheritance.** One function copies the live settings of the parent to the child
  (`core/src/agent/child_config.rs:165`, `:221`). Forge has one login model and builds requests in Go.
- **OpenCode (Go).** The child has only read tools (`internal/llm/agent/tools.go:43-51`). An error of the child is an error
  of the tool, and the child's cost is added to the parent (`internal/llm/agent/agent-tool.go:69-98`).
- **Pi.** A failed child returns its error, signal, stderr and last text (`packages/coding-agent/examples/extensions/subagent/index.ts:188-220`),
  and a parallel run says "k/n succeeded" (`:836-849`). A stopped child gets SIGTERM, then SIGKILL.

## What Forge already does well

| Vault failure (`Failures/09-subagents/`) | Forge |
|---|---|
| `unbounded-subagent-nesting`, `depth-capped-agent-still-has-tools` | No tool can start an agent |
| `review-agent-edits-code` | The judge has no tools and an empty folder |
| `read-only-mode-bypass-via-subagent`, `read-only-mode-bypassed-via-shell` | The gate uses Forge's own phase and profile. There is no shell |
| `subagent-output-truncated` | The result is structured JSON. Only event texts are shortened, and the full text is sent next to it up to 256 KiB |
| `ownership-cancellation-races` | One context per run, an abort with its own time limit, and new run ids for retries (decision D147) |
| `delegated-work-duplicated` | Each researcher is told its own area, and two that need the same page share one download |

The builder and gap analysis also handle a failed run correctly: they return a typed error with the reason
(`gap_service.go:628-640`, `build_service.go:586`).

## Findings

Numbers marked "probe" come from small Go tests with fake cores that I ran outside the repo. No model was called.

### SR-1 - When the researcher cannot run, research says "not found" and asks the person

- **Kind:** bug. **Impact:** high. **Effort:** S. **Confidence:** high.
- **Problem.** In normal research, every error of a run becomes the answer "unknown". This includes no credit, a refused
  key, a crashed sidecar and a sidecar that cannot start. The error is not logged and not returned.
- **Evidence.**
  - `internal/services/research/focused_researcher_service.go:648-650`. The list of open questions does the same (`open_questions_service.go:535`).
  - Probe with three errors ("402 insufficient credits", a crash, a sidecar that cannot start): each time `err=nil`, both
    answers "not found", an empty log, and `RunResearch` returned 0 claims without an error. A must-have question produced
    "Research could not answer Q1 ... Please answer it or choose unknown."
  - With no claims, the next step then stops with "the open questions need the person's input: answer them, or change the
    goal or answers" (`internal/apperrors/researcherrors/gap_errors.go:89-103`).
  - Reference: Codex `session_prefix.rs:28-31`, Pi `subagent/index.ts:188-220`, vault `subagent-error-reported-as-success`.
- **Consequence.** The person answers questions that Forge could have looked up, or changes a good goal, while the real
  problem is an empty account. The agent gives the same wrong advice. If template facts exist, work continues until a
  later model call shows the real error. The run's event log does have the error, but nobody is pointed to it.
- **Fix.** In `askResearcher`, separate "could not run" from "found nothing":
  1. A reached limit (`ErrThinkingLimitReached`, or the question's own deadline) stays "unknown". S10 wants that:
     "Reaching a limit is a normal result, not an error".
  2. Any other error is logged and returned. `run_research` already turns it into `ErrResearchStepFailed`. Answered
     questions are saved, so a retry does not pay for them again.
- **Files.** `internal/services/research/focused_researcher_service.go`, `internal/services/research/open_questions_service.go`
  (log only: this call is optional), `tests/internal/services/research/slice28_lookup_focused_test.go`.
- **Test.** A core that returns `ErrCoreUpstream("402 ...")`: `RunQuestions` returns that error and no question event is
  sent. A core that reaches the time limit: the answer is "unknown" and there is no error.

### SR-2 - In deep research, a failed topic is saved as finished with zero claims

- **Kind:** bug. **Impact:** medium. **Effort:** M. **Confidence:** high.
- **Problem.** When a topic has used its last allowed tool call, *any* failure after that is saved as a successful, empty
  answer. Using all calls is normal for a careful researcher. The reason is thrown away. A retry of a failed topic also
  keeps the old call count, so it quickly reaches this state.
- **Evidence.**
  - `internal/services/research/research_facet_service.go:790-791`. The failure code and reason are known there but not used.
  - The check stops at the first bad claim, so one bad claim removes all good ones (`research_facet_service_guards.go:325-329`).
  - Probe 1, limit used, one good and one bad claim: `status=appended`, 0 claims, no failure code, no warning. The same
    answer *below* the limit gave the correct error, "claims[1].level ...".
  - Probe 2, limit used, then "402 insufficient credits": the same silent success.
  - Probe 3, "503 overloaded" on every try with 2 reads per try: the first run failed and advised a retry. The retry was
    allowed only 1 read, failed in the same way, and research **succeeded** with nothing for this topic.
  - The count is restored for failed topics too: `research_facet_service.go:595` and `planFacetRuns`.
- **Consequence.** The person asked for deep research, the most expensive kind. A whole area such as "legal" can be
  missing, the log says `appended`, and it is never researched again because finished topics are skipped. Claims that were
  paid for are lost.
- **Fix.**
  1. When the run returned an error, always call `recordFailure`.
  2. When the answer has some bad claims, keep the good ones and log a warning with the reason for the others.
  3. When the last turn simply gives no answer, keep today's empty result, but log the reason. S10 and the test
     `TestResearchLastTurnFailureKeepsEarlierTopicsAndMakesOneUnknown` ask for this, and it does not change.
  4. Restore the old count only for a topic that was interrupted (`running`). A `failed` topic starts with a new count.
     The shared limit of the whole run still protects the cost. This narrows the resume rule of S10, so record it as a decision.
- **Files.** `internal/services/research/research_facet_service.go`, `internal/services/research/research_facet_service_guards.go`,
  `tests/internal/services/research/research_tool_limits_test.go`, `docs/features/012-harness-quality/decisions.md`.
- **Test.** The three probes become tests: the good claim is kept and the bad one is logged; an upstream error after the
  limit gives `failed` with its reason; a retry of a failed topic may use its full number of calls.

### SR-3 - The silence timer stops a researcher that is busy with tools

- **Kind:** reliability. **Impact:** medium. **Effort:** S. **Confidence:** high for the behaviour, low for how often.
- **Problem.** The timer restarts only when answer *text* arrives. Tool calls and results do not count. The retry then
  starts a new session, so everything read before is gone. It allows 1 turn but still offers the tools.
- **Evidence.**
  - `internal/services/shared/thinking_limits.go:366-377` (only `assistant_text` counts), `:480-488` (retry with 1 turn).
  - A role answers through a schema, so there may be no text between its tool calls. The limit is then at least 180 s
    (`:411-416`). The host sends text only when a message is complete (`sidecars/typescript/src/event_mapper.ts:24-34`).
  - Probe with a short limit: a run that sent a tool result every 30 ms was stopped after 100 ms. The second run had
    `max_turns=1`, the tool `read_page` and no session id, and it was stopped too. The message was "the model gave no answer".
  - Reference: the timer in Codex restarts with every event (`codex-client/src/sse.rs:23`).
- **Who is affected.** Deep research topics (up to 8 page reads, time limit 20 minutes), claim checks and builder repairs.
  Normal research has its own limit of 2 minutes, so its timer does not fire first. PA-1 makes this more likely, because
  pages for all topics are downloaded one at a time.
- **Consequence.** Several minutes of paid work are thrown away. The second try cannot do the same work, and the message
  blames the model.
- **Fix.** Also restart the timer on `tool_call` and `tool_result`. The turn, call and token limits still stop a
  runaway run. In `smallerTaskRequest`, set 1 turn only when the request has no tools. S09 step 7 defines the limit as "time
  without any answer text" (`docs/features/012-harness-quality/specs/S09-focused-thinking.md:259`), so this changes that rule
  for runs with tools and needs a decision entry.
- **Files.** `internal/services/shared/thinking_limits.go`, `tests/internal/services/shared/` (the time limit tests),
  `docs/features/012-harness-quality/decisions.md`.
- **Test.** A fake core that sends tool results more often than the limit and then answers: one call, no error. A fake
  core that sends nothing is still stopped at the limit.

### SR-4 - After the "last answer" turn, the usage of the main run is lost

- **Kind:** cost. **Impact:** low. **Effort:** S. **Confidence:** high.
- **Problem.** The tool limit wrapper makes a second run and returns only the usage of that one. The second run also gets
  the full token budget again.
- **Evidence.**
  - `internal/services/shared/tool_limit_adapter.go:30-36`, `:56-68`.
  - Probe: a first run with 43,000 tokens and $0.30, then a last turn with 1,000 tokens and $0.01. The result said 1,000
    tokens and $0.01, and the second budget was again 200,000.
  - The fix loop checks its budget with this number (`internal/services/verify/fix_loop_service.go:534`). The records of
    topics and nodes and the `model_call` event use it as well.
- **Consequence.** The hard token budget of the fix loop can be passed by one whole run, and the cost per step is too low.
  `BuildCostUSD` stays right, because it uses the `run_finished` events. This is the same kind of loss as CB-3, in another place.
- **Fix.** Add both usages with the existing `addRunUsage`. Fix it together with CB-3.
- **Files.** `internal/services/shared/tool_limit_adapter.go`, `tests/internal/services/shared/tool_budget_test.go`.
- **Test.** A fake core that stops at its turn limit and then answers: the result holds the sum of both usages.

### SR-5 - One role call hides its cost and its errors

- **Kind:** cost. **Impact:** low. **Effort:** S. **Confidence:** high (read in the code, not run).
- **Problem.** For a check step, Forge asks a small model for extra bad examples. This call sends its events to a sink that
  drops them, and any error returns "no examples" without a log line.
- **Evidence.** `internal/services/build/check_examples.go:1156-1160`, `:1259-1263`. It is used in production
  (`internal/app/app.go:1387-1393`). The project's cost is counted only from `run_finished` events that reach the event log
  (`internal/services/shared/event_log_service.go:112-119`). It calls the core directly instead of `RunModelCall`.
- **Consequence.** The cost of this call is in no total, and if it always fails, nobody notices that the tests are weaker.
  The amount is small: a small model, at most 4,000 tokens per call.
- **Fix.** Give `CheckExampleSettings` the event sink and the clock, call `RunHelperModel` with its own role name, and log a
  warning when the call fails. The build still continues without the extra examples. Use a new run id per call, because
  `checkexamples-<node>` is the same in every build.
- **Files.** `internal/services/build/check_examples.go`, `internal/services/build/test_generation_service.go`,
  the `CheckExampleSettings` struct in `internal/types`, `internal/app/app.go`, `tests/internal/services/build/`.
- **Test.** With a recording sink, one call gives one `model_call` event with its usage. With a failing core, the test plan
  is still made and there is one warning.

### Already reported elsewhere

| Id | Problem | Why it matters here |
|---|---|---|
| RE-6, PR-2 | After one sidecar crash every role run fails until Forge is restarted | With SR-1, research then says "not found" instead of showing the crash |
| PA-1, PR-1 | One slow page blocks all runs, and their tool calls are refused after 5 s | Makes SR-3 more likely |
| PR-4 | The Python builder has no time limit | A stuck role run waits for ever |
| PA-4 | One slow question uses the time of the others | Same service as SR-1 |
| SP-1, SP-4, SP-5 | Wrong or old text in the prompts of the architect and the Python builder | The context given to the role |
| CB-3 | A retry after the time limit loses usage | Fix together with SR-4 |
| TO-1 | A failed phase tells the chat agent almost nothing | What the parent gets back |

**Suggested order:** SR-1 first (small and visible to every user), then RE-6, SR-2, PA-1 with SR-3, SR-4 with CB-3, SR-5.

## Does not apply

- **Mailboxes, waiting and unloading agents** (`wait-misses-already-queued-result`, `subagent-eviction-loses-mail`,
  `model-polls-background-work`). Forge waits for each run in Go.
- **Rules for when to delegate** (`over-eager-delegation`, `subagent-model-downgrade`, `ambiguous-tool-parameter-name`). The
  model does not decide this.
- **Plan mode failures** (`model-initiated-mode-switch`, `stale-mode-reminder-persists`). Forge has phases in Go, not a mode in the prompt.
- **A general "start a subagent" tool for the chat agent.** Pi leaves it out on purpose, and Forge's phases already split the
  work. It would add cost and all the failures above without a clear gain.
- **A separate process for each run.** One host for all runs starts faster. RE-6 is enough to limit the damage of a crash.

## Open questions

- **Is 1 turn enough for an answer with a schema?** The SDK returns such an answer through a tool call. The "smaller task"
  retry and the failure cause question (`internal/services/build/cause_chooser.go:105`) both allow 1 turn. If the SDK needs a second
  turn, these calls always fail. This needs one real model call to check.
- **How often does the silence timer fire?** I did not measure real runs. Counting `ErrThinkingLimitReached` in the event logs of
  real deep research would show the priority of SR-3.
- **Does the Agent SDK stop its own child process quickly after an abort?** Forge asks for it, but I only read the code. A slow stop would
  mean that a cancelled run still costs money for a while.
