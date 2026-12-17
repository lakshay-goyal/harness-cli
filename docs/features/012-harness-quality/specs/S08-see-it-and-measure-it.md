# S08 · See what happens, know the real cost, measure every change

> Status: draft · Depends on: nothing · Build sections 1, 2 and 4 first: they show whether the other specs help
> Covers: TypeScript, Python, n8n, CrewAI, LangGraph and Agent SDK
> Part A is the product description. Part B is how to build it.

## Part A: In simple words

### The problem

- **The cost was wrong.** Forge showed $9.47. You used Qwen, but Forge calculated with the price of Claude Opus. The real
  cost is not known, and may be much lower.
- **You could not see what happened.** For 12 minutes nothing appeared.
- **The folder was messy.** 126 working files.
- **Nobody knows if a change makes Forge better.** There is no fixed test for Forge itself.

### The fix

Show what is happening, show the true cost, and **test Forge with the same ten requests after every change**.

### How it works

1. Every activity is shown at once. If nothing happens for 15 seconds, Forge says what it is waiting for.
2. The cost uses the price of your real model. If the price is unknown, Forge says "unknown".
3. Each run gets its own folder with a one-page summary.
4. Ten typical requests are run before and after a change, and the results are compared. Together they use all six
   frameworks.

### Example

```
Design      planning (12 s)                                    total $0.11
Build       step 4 of 8: write the summary                     total $0.19
Framework   crewai = crewai, ok
```

```
Forge score              before    after
Right framework          4 of 10   10 of 10
Whole workflow works     1 of 10    8 of 10
Web actions (average)    80         9
```

The numbers in these examples are invented to show the form.

### Before and after

| | Today | After |
|---|---|---|
| Cost for Qwen | Price of Claude Opus | Price of Qwen, or "unknown" |
| Longest silence | 12 minutes | 15 seconds |
| Files in `.forge` | 126 | about 10, and one folder per run |
| Proof that a change helps | A feeling | Ten requests, compared |

### What does not change

- Logs and scores stay on your computer.
- There is no web page for this. It is shown in the chat and in files.

---

## Part B: How to implement it

### What the code does now

| Fact | Where |
|---|---|
| The cost is the Agent SDK's own `total_cost_usd` | `usageOf` in `sidecars/typescript/src/result_mapper.ts` |
| Forge's price list has only three Claude models | `internal/assets/pricing/model_prices.json` |
| A resumed run reports the session's total; the build total subtracts the earlier part, the event does not | `computeCostIncrement`, `internal/services/shared/event_log_service.go:210` |
| `num_turns` exists in Go but the sidecar never sends it | `toAgentRunResult` in `result_mapper.ts`; `internal/types/adapters_core_adapters.go:62` |
| Thinking gives no event, by design | header of `sidecars/typescript/src/event_mapper.ts` |
| Text is cut at 8,192 characters | `maxEventTextCharacters`, same file |
| Judge and review calls have no events | `discardEventSink`, `internal/adapters/judgeadapters/core_judge_adapter.go:96`; the Codex judge has no sink either |
| Research events are held back until the end | `forwardFacetEvents`, `research_facet_service.go:737` |
| A bench with 20 tasks and A/B comparison exists | `internal/assets/bench/tasks/`, `internal/services/bench/` |

**How we know the cost is wrong.** For each of the three design runs, the recorded cost equals tokens × the Claude Opus
5.5 price exactly, to the last digit ($4 input, $20 output, $0.20 cached, per million). The model was
`qwen/qwen4-35b-a3b`. Each lint-repair run's recorded cost is its own tokens at that price plus exactly the cost of the
run it continued.

Research runs show 2.4 to 3.4 times more cost than their recorded tokens explain, so their token counts are probably
incomplete as well. The cause is not known. Find it in step 1.3.

**Correction to the gap report.** The percentages (research 51%, design 37%) and the $2.50 target use these figures.
Until this spec is done, compare **tokens, calls and minutes**, not dollars.

### 1. True cost

1. Get prices from OpenRouter's public model list when the user logs in, and refresh them weekly. Save id, input,
   output and cache prices with the date in `~/.forge/cache/model_prices.json`. Send no project data in that request.
2. Replace `cost_usd` in the Go adapter: `PriceUsage` with the real model's price. Never use the SDK's figure for a
   model that is not Claude. When there is no price, save `cost_usd: null` with `cost_source: "unknown"`, not 0.
3. Compare Forge's token counts with OpenRouter's own record for a few test calls. Check which of these are missing:
   helper model calls inside the SDK, web page reading, first turns, output retries. Record the finding here.
   Finding (2026-12-17): five live runs, Forge's cost against the change in OpenRouter's key usage (USD):
   - plain answer 0.000189 / 0.000201 (-6%), page read 0.000189 / 0.000265 (-28%), resumed run 0.000050 / 0.000045 (+11%),
     structured output with one retry and a page read 0.000358 / 0.000406 (-12%), `qwen/qwen4-35b-a3b` 0.000072 / 0.000180 (-60%).
   - The 5 percent goal is not met in dollars. The tokens are right: all 11 calls whose OpenRouter record could be read
     match exactly, and the session title call, the page reading call and the output retry are counted.
   - The difference is the price. OpenRouter's list has one price per model, but each call goes to one of many providers
     with their own price: for Qwen the list says $0.024 / $0.144 per million, the provider used charged $0.06 / $0.36.
   - The old research gap fits this: the recorded tokens were the main loop only, the cost also had the title and page
     reading calls (2.0 times the main loop in the page read run). It was not measured again on a full research run.
   - Still missing: a run stopped by its token budget reports 0 tokens, although its calls were paid for.
   Second finding (2026-12-17, after the fixes): Forge takes the cost OpenRouter names in the last stream event of each
   answer (`message_delta.usage.cost`). The same five runs, Forge / OpenRouter's key usage (USD):
   - plain answer 0.000108150 / 0.000108150 (0%), page read 0.000139200 / 0.000141075 (-1.3%), resumed run 0.000042820 /
     0.000042820 (0%), structured output with one retry and a page read 0.000239615 / 0.000241000 (-0.6%),
     `qwen/qwen4-35b-a3b` 0.000396576 / 0.000396576 (0%). The 5 percent goal is met in all five.
   - A run stopped by its token budget: 0.000135744 / 0.000135744 (0%), with its 3146 tokens.
   - Limit: the calls of the SDK's page reading helper carry no cost, so Forge prices them like the other calls of the run.
     When OpenRouter sends such a call to a dearer provider the estimate is too low: a repeat of the page read gave
     0.000129872 / 0.000169006 (-23%). Such a run is always shown with "(estimate)". Runs without page reading are exact.
   Third finding (2026-12-17): the old research gap, from the recorded events of the demo run (`.forge/events.jsonl`). It
   corrects the first finding, which left out the search fees.
   - The old figure is the SDK's own cost at Claude Opus 5.5 prices: runs without helper calls match to the cent. The six
     research runs with web tools cost $4.679 by that figure. Their recorded tokens explain $1.587. The gap is $3.092, 2.4 to
     3.4 times per run.
   - **Search fees: at most $0.32, about 10 percent of the gap** (6 to 15 percent per run). The runs made 32 web searches,
     30 of them with results, and the SDK's price table adds $0.01 for each.
   - **Session titles: about $0.1 at most, 4 percent.** Research and interview runs without web tools were $0.005 to $0.018
     above their recorded tokens.
   - **Not explained by a record: about $2.65, 86 percent.** It fits the tokens of the SDK's helper calls, 53 page reads and 32
     searches, at about $0.03 each (near 8,000 input tokens at the Opus price). This is a conclusion, not a measurement:
     the demo's events hold neither the tokens nor the ids of these calls, nor the number of searches the SDK charged.
     No full research run was repeated.
   - In real money the fees weigh more. For Qwen, 32 searches at OpenRouter's $0.007 are about $0.22, and the recorded
     tokens of the six runs are at most $0.023 at the list price. Forge now counts both, and reads the real cost of each
     helper call (D50).
   Fourth finding (2026-12-17, with the real cost of helper calls, D50): five page reads with `z-ai/glm-5.3-flash`, Forge /
   OpenRouter's records of exactly these calls (USD). All five are equal, and none is an estimate any more:
   - TypeScript host: 0.000123775 / 0.000123775, 0.000786595 / 0.000786595.
   - Python host: 0.001973625 / 0.001973625, 0.000516870 / 0.000516870, 0.000156645 / 0.000156645.
4. Save both numbers on each event: `run_cost_usd` (this run) and `session_cost_usd` (total of the session).
5. Codex calls have no price. Count calls and tokens, and show them on their own line.

```go
type Usage struct {
	// … existing token fields …
	CostUSD    *float64 `json:"cost_usd"`
	CostSource string   `json:"cost_source"` // openrouter_cost | openrouter_list_price | claude_list_price | unknown
}
```

Changing `CostUSD` to a pointer touches many callers. If that is too wide, keep the number and treat
`cost_source: unknown` as the signal. Mark old event files as `cost_source: legacy_sdk`, and do not mix them with new
totals.

Spending limits must not treat "unknown" as free. When the price is unknown, use a token limit.

### 2. Live and complete events

- Send events when they happen. Parallel workers share one sink with one writer (ADR 0005 allows bounded concurrency).
- Every event gets `seq`, `phase` and `elapsed_ms`. Keep the old fields, and raise the event schema version.
- New event types:

| Type | When | Data |
|---|---|---|
| `phase_started`, `phase_finished` | each phase | result, time |
| `progress` | long work | label, done, total |
| `model_call` | every judge, review and helper call | role, provider, model, tokens, time, result |
| `repair` | each repair | cause, attempt |
| `waiting_for_user` | a question is open | question id |
| `framework_check` | start and end of each stage (S01) | stage, expected, found, source, result |
| `tool_limit` | a tool limit is reached (S10) | role, tool, count |

- `waiting_for_user` separates waiting time from working time. In the demo, 18 of 48 minutes were waiting.
- Give `Judge` an event sink. Remove `discardEventSink`.
- Send `num_turns` from the sidecar and extend the protocol schema, both sidecars and the conformance tests.
- Thinking text: do not save it. Save only its tokens, its time and its level (S09). It can be large and may repeat
  private data.
- Long text: keep the cut in the event, and save the full text once in `runs/<run-id>/texts/<hash>.txt`. Pass it
  through the same secret removal first.
- Add a heartbeat: after 15 seconds without an event, show the current label and the elapsed time.

### 3. A clean `.forge` folder

```
.forge/
  config.json        choices and answers, each once
  intent.yaml        the signed contract, with the target
  spec.yaml          the accepted design
  research.md        facts that were used, with links
  state.json         current phase
  credentials.json   as today
  runs/<run-id>/
    summary.json     one page of numbers and the result
    events.jsonl
    proof.json       the proof sheet of S06
    work/            variants, pages, staged facts, outputs
  cache/             can be deleted at any time
```

- Move files through the repositories only. Each repository reads the new path first, then the old one. Write only to
  the new path.
- Keep the folders that protect other files: `judge/`, `acceptance/` and `sessions/` stay where the tool gate expects
  them, or the gate rules change in the same commit, with tests.
- `config.json`: save each answer once. `decisions` keeps only choices that are not answers. Read old files with both.
- Remove references to files that are never made. In the demo, `traceability.json` and the rubric
  `rubrics/roundup_content.md` were named but missing. Either create the rubric when the criterion is accepted, or
  refuse the criterion.
- Keep the last 10 runs. Delete older `work/` folders only, keep their `summary.json`, and never delete the run that is
  deployed. Say what was removed.

`summary.json`:

```json
{"schema_version": 1, "run_id": "…", "target": "crewai", "complexity": 2, "framework_checks": "9 of 9", "result": "ready | needs_you | failed",
 "minutes_working": 6.1, "minutes_waiting": 2.3, "cost_usd": 0.31, "cost_source": "openrouter_list_price",
 "tokens": {"input": 0, "output": 0, "cached": 0}, "questions": 4, "web_calls": 7, "facts_used": 9, "facts_kept": 11,
 "denied_calls": 0, "repairs": 1, "proof": {"passed": 6, "failed": 0, "not_run": 1}}
```

### 4. Measure Forge with ten requests

Extend the existing bench. Do not build a second one.

- Choose 10 requests: 6 from the current 20 tasks, plus 4 new ones: the news email (the demo), one webhook, one with a
  vague source, and one that its framework cannot do. The last two test questions and honest refusal.
- **Cover all six frameworks.** The news email runs in all six, because it shows the differences best. Each other request
  has one fixed framework, so that every framework has at least two requests in total.
  That makes 15 combinations: 6 for the news email and 9 for the others. Scores "out of 10" count a request as passed only
  when all its combinations pass.
- Add to `task.yaml`: `target`, `expected_complexity` (1 to 5, rated by a person), `answers` for the persona,
  `input_fixture`, `must_ask`, `must_not_ask`, and the expected
  proof rows.
- Score each run by code first:

| Measure | Target |
|---|---|
| Right framework, found by the validator of S01 | always |
| Product loads, or imports for n8n | all, except the request that must be refused |
| Every requirement is served, nothing extra (S09) | always |
| Proof rows passed | at least 90% |
| Questions | at most 5 on average |
| Web calls | at most 12 |
| Working time | median at most 6 minutes |
| Facts used | at least 80% |
| Denied tool calls | 0 |
| Signed approval level kept | 10 of 10 |
| "Done" while a check failed | 0, always |

- Run every request 3 times per model, because small models vary. Report the pass rate and the spread, not the best run.
- Compare two versions with the existing A/B service. A change is accepted when every "always" row holds and the
  pass rate does not drop by more than one request out of ten, in total and for each framework.
- Show the results per framework as well. A good average can hide one framework that never works.
- Run it for two or three cheap models and one strong one. The result is a table of which model works for which job. S07
  uses it.
- The bench costs money, so it never runs in `make verify`. `make verify` uses recorded answers and checks the scoring.

**Start with a baseline.** Run these requests before building the other specs. Otherwise no improvement can be shown.

### Tests

- A finished CrewAI step with 0 tokens is stored as `unknown`, not as free. Today the CrewAI product always reports 0.
- Qwen tokens with a known price give that price, not the Opus price. Unknown models give "unknown".
- A resumed run shows its own cost and the session total correctly. Use the demo's `a` and `a-lint-repair` numbers.
- Two parallel workers produce ordered `seq` values and different times.
- A 30-second silent call produces at least one heartbeat.
- An old `.forge` folder loads, and the next write uses the new layout.
- Cleanup never removes a deployed run.
- A secret in a long text is removed in both the event and the text file.

### Done when

- [ ] Forge's cost for five test calls is within 5% of OpenRouter's record.
- [ ] No silence is longer than 15 seconds in the demo request.
- [ ] A baseline of 10 requests exists, with its numbers saved in this folder.

### Order, risk and decisions

Order: section 1, section 2, section 4 baseline, section 3.

- **Risk:** moving files can break old projects. Reading both paths for two releases avoids it.
- **Open question for you:** keep full logs of the last 10 runs? Suggested answer: yes.
