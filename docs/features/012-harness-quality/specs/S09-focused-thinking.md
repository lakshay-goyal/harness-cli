# S09 · Keep the model's thinking short and on your request

> Status: draft · Depends on: S08 section 2 (to measure thinking) · Works best with: S03, S05, S07
> Covers: every AI call Forge makes, for all six frameworks
> Part A is the product description. Part B is how to build it.

## Part A: In simple words

### The problem

Before a model answers, it "thinks". Forge does not control this thinking in its own work. Three things go wrong:

1. **It thinks too long.** In your run, one small intake task produced about 4,700 tokens, but the answer was only
   about 500. Most of the rest was probably thinking.
2. **It leaves your request.** You asked for news **every hour**. The model wrote: "experts would publish daily or
   weekly, not hourly." It also studied sales follow-up emails, which you never asked for.
3. **Nobody notices.** Forge does not save how long the model thought, and does not check whether the result still
   matches your request.

### The fix

Forge first gives your request a **difficulty number from 1 to 5**. This number decides how much the model may think. The
model also gets smaller tasks and your exact words. Then normal code checks the result.

| Number | Meaning | Example | Thinking |
|---|---|---|---|
| 1 | Very easy | "Every morning, send me a fixed reminder" | None |
| 2 | Easy | **Your news email** | Short |
| 3 | Medium | Sort support emails, answer easy ones, send others to a person | Medium |
| 4 | Hard | Data from several systems, many rules, own calculations | Long |
| 5 | Very hard | Many services, agents that work together, own logic and payments | Longest, but still limited |

### How it works

| Step | What Forge does | Why it helps |
|---|---|---|
| 1 | Scores your request from 1 to 5 and shows you why | Easy work gets no long thinking |
| 2 | Puts your requirements at the top of every task, in your own words | The model always sees the goal |
| 3 | Splits a big task into small ones | Less to think about, fewer mistakes |
| 4 | Lets the model think only as much as the number allows | No endless waiting |
| 5 | For design, asks for a short plan first | A wrong direction is found early |
| 6 | Checks the plan and the answer against your list | Wrong or extra parts are sent back |

### Example

```
Difficulty: 2 of 5 (easy)
  + 1  about 8 steps
  + 1  two things were not clear: which news, and one year or only new
    0  everything else: two services, one AI text, sends only to you
Thinking: short. Say "use 4" to change it.
```

```
Your request:  1. every hour   2. AI news   3. email to me   4. I approve each email

Model's plan:  Run once a day, read AI news, email it.

Forge check:   1. every hour ....... WRONG: the plan says once a day
               4. I approve ........ MISSING
               Sent back with only these two points.
```

### What you will see

- The number and the reasons, before you sign.
- "Planning the design (12 s)" in place of a long silence.
- "The plan covers 4 of 4 requirements."
- A question to you when Forge wants to change something you asked for. It never changes it silently.

### What does not change

- You have the last word: you can change the number, and `/effort` still works for the chat.
- The number does not change how often Forge searches the web. That limit is in S10.
- Shorter thinking cannot remove every mistake. This is why the check in step 6 is needed.

---

## Part B: How to implement it

### Was this covered before, and is the approach good?

Only partly. S05 split the design call and S07 set prompt sizes. No spec controlled thinking. This one does.

**"Make the model write better step-by-step reasoning" is not the best approach.** Reasons:

- Models with built-in reasoning already think. Asking for more text often makes it longer, not better.
- Research found tasks where accuracy fell as reasoning grew, and models that were distracted by unrelated input:
  [Inverse Scaling in Test-Time Compute](https://arxiv.org/abs/2507.14417). These are test tasks, so it is a warning
  and not a law.
- The written reasoning is not proof. A model can write good reasoning and still give a wrong answer.

So Forge controls the **input**, the **amount** and the **result**. It does not judge the private thinking text.

### What the code does now

| Fact | Where |
|---|---|
| Roles have limits for turns and tokens, but none for thinking | `internal/models/sharedmodels/agent_profile.go:47` |
| Phase calls send no thinking setting | `addOptionalOptions` in `sidecars/typescript/src/options_mapper.ts` |
| The chat agent uses `high` by default | `DefaultReasoningEffort`, `internal/services/agent/agent_service.go:26` |
| The OpenRouter chat client can already send an effort level | `internal/adapters/openrouteradapters/chat_client.go:151` |
| Thinking creates no event and is not counted separately | header of `sidecars/typescript/src/event_mapper.ts` |
| Every research prompt starts with a fixed topic, such as "reply rates". The goal comes later, inside a data block | `buildFacetPrompt`, `research_facet_service.go:472` |
| Rule L0-07 checks that each criterion is linked to a step, only after a full design exists | `internal/services/lintrules/traceability_rule.go` |

**How sure is this?** The 4,700 tokens are recorded (4,718). The answer had 1,671 characters, about 500 tokens. Thinking
is the likely rest, but Forge did not record it. Step 1 makes it measurable.

### Step 1: Measure it first

Add to the `model_call` event of S08: `thinking_ms`, `thinking_tokens` (or `unknown`), `answer_tokens` and
`thinking_level`. Show "thinking" as a live label. Never save the thinking text, because it can contain private data.

### Step 2: One task card for every AI call

Add one function, `shared.BuildTaskCard`, and use it in every phase prompt:

```
TASK: Choose the steps of this workflow.
FRAMEWORK: langgraph. Do not propose another one.
THE USER ASKED FOR:
  R1 "every hour"
  R2 "news about AI and AI agents"
  R3 "send to me"
  R4 "approve every email"
NOT PART OF THIS TASK: marketing advice, other schedules, extra features.
OPEN: what to do when there is no new news.
RETURN: the JSON shown in the example. Nothing else.
```

- Go builds it from the signed intent. `R1…` come from the user's exact quotes (S03). A model never rewrites them.
- Quotes are the user's data, so escape them and keep the existing rule that data is never an instruction.
- Put the task and the requirements first, data after them, and repeat the task in one line at the end.
- Send only what this task needs. Unrelated input is a main cause of drift.

### Step 3: Score the request from 1 to 5

This is the owner's idea, with one change: **the model collects facts, and Go calculates the number.** A small model that
is asked "how hard is this, 1 to 5?" guesses, and may give another number next time. Counting facts gives the same
number for the same facts, and the user can see why.

One short call without thinking fills this form from the request. Each value needs a quote from the request or an answer:

| Fact | 0 points | 1 point | 2 points |
|---|---|---|---|
| Steps | up to 4 | 5 to 9 | 10 or more |
| Outside services, without the AI provider | up to 2 | 3 or 4 | 5 or more |
| Decisions with different paths | none | 1 or 2 | 3 or more |
| AI work | none, or one text | several AI steps, or one agent with tools | agents that work together |
| Own logic that no block covers (S02) | none | one part | several parts |
| Risk | sends only to the user | sends to others, or changes data | money, deleting, or regulated data |
| Unclear or conflicting wishes | none | one or more | not used |

| Points | 0–1 | 2–3 | 4–6 | 7–9 | 10–13 |
|---|---|---|---|---|---|
| Number | 1 | 2 | 3 | 4 | 5 |

- "Unknown" counts 1 point. A risk of 2 points gives at least number 3.
- Go counts what it can itself: own logic from the block list, unclear wishes from intake (S03).
- A wish that was unclear in the request still counts after the user answered. Otherwise the number would fall during
  intake, although the design still has to handle the conflict.
- Approval, retries and logging are normal parts of Forge. They are not "decisions".

```go
// ComplexityScore says how hard a request is. Go calculates it from counted facts; a model never sets the number.
type ComplexityScore struct {
	Number  int               `json:"number"` // 1 to 5
	Points  int               `json:"points"`
	Reasons []ComplexityPoint `json:"reasons"` // fact, value, points, quote
	SetBy   string            `json:"set_by"`  // forge | user
}
```

**When.** Once right after the prompt, so intake already uses it. Once more after the last intake answer, because answers
change the facts. Then it is **fixed** for the run and shown before signing. Save it in `state.json`, not in the signed
intent, so that a change by the user needs no new signature.

**Who can change it.** Only the user, for example "use 4". If two repairs fail, Forge may ask: "Raise the thinking from 2 to
3?" It never raises it alone. Headless runs keep the number.

Add `CalculateComplexity` to `internal/services/intake`. It is a pure function without model or file access.

### Step 4: The number decides the thinking

This table is fixed in Go. Nothing else changes the level: no prompt, no role and no model.

| Task | 1 | 2 | 3 | 4 | 5 |
|---|---|---|---|---|---|
| Plan the design | off | low | medium | high | high |
| Review the design | off | low | low | medium | high |
| Write a small custom function, also in a repair | off | low | low | medium | high |
| Answer a research question from one page | off | off | low | low | medium |
| Fill in a form, write a question, sort, summarise | off | off | off | off | off |
| Chat agent, unless the user set `/effort` | low | low | medium | medium | medium |

The last-but-one row stays off for all numbers. Even in a very hard project, filling in an email address is easy, and
thinking about it only adds time and mistakes.

The number is the same for all six frameworks, because it describes the request. The framework changes only the block
list, and so the "own logic" points.

How to send it:

1. Extend the sidecar message with `thinking_level`, in `sidecars/protocol/schemas/agent.run.params.schema.json` and in
   both sidecars.
2. The Agent SDK is reported to have `thinking` and `effort` options. **Confirm them in version 0.3.332, and confirm
   that OpenRouter passes them on to Qwen.** Compare thinking tokens for `off` and `high` in one small test.
3. If that does not work, send tasks that need no tools through Forge's existing OpenRouter chat client. It already
   sends an effort level. It would need support for a fixed answer format.
4. OpenRouter accepts `none`, `minimal`, `low`, `medium`, `high` and more
   ([documentation](https://openrouter.ai/docs/guides/best-practices/reasoning-tokens)). Some models refuse `none`. Then
   use the lowest accepted level, save it per model and log it once. The chat agent already has such a retry
   (`isReasoningRefusal`).
5. Do not only hide the thinking (`exclude: true`). Hidden thinking is still billed.

### Step 5: Small tasks in place of one big one

A task is too big when it needs more than one decision type. Split these:

| Today | After |
|---|---|
| Write the whole design | Choose blocks, then Go connects them, then fill settings (S05) |
| Read the goal and write all criteria | List quotes, then one check per quote (S03) |
| Research a topic | Answer one question from one page (S10) |
| Write a step with all its rules | Write one function with a sample input and output (S07) |

Start each task fresh. Pass the saved result to the next task, not the whole conversation. Old text pulls the model back
to old ideas.

### Step 6: A short plan, checked by code

Only for design and for custom code. The plan is data, not an essay:

```json
{"plan": [
  {"step": "trigger.schedule", "serves": ["R1"], "because": "runs every hour"},
  {"step": "feed.read", "serves": ["R2"], "because": "reads the chosen source"}
],
 "conflicts": [{"requirement": "R1", "note": "Hourly may repeat old news"}],
 "missing": []}
```

`because` has at most 15 words. Add `CheckPlanCoversRequest` in `internal/services/design`:

1. Every `R` is served by at least one step.
2. Every step serves at least one `R`, or is a known safety step such as a failure log. Others are "not asked for" and
   are removed or shown to the user.
3. Fixed values agree: schedule, recipient, source, approval level and framework. Go compares them with the intent.
4. A conflict never changes a requirement. It becomes a question to the user.

Serving `R1` in name only is possible. Rule 3 catches this for fixed values. The reviewer (S05) checks the others.

### Step 7: Limits and a second try

| Limit for one task, by number | 1 | 2 | 3 | 4 | 5 |
|---|---|---|---|---|---|
| Thinking tokens, when the model supports a limit | 0 | 1,000 | 4,000 | 8,000 | 16,000 |
| Time without any answer text | 20 s | 45 s | 90 s | 150 s | 240 s |

These are starting values. Tune them with the bench (S08). A task whose level is "off" always has the limits of number 1.

- At the time limit, cancel the call. Do not repeat the same call. Try once with a smaller task at the same
  level, then stop with a clear message.
- **Always leave room for the answer.** When thinking uses the whole output limit, OpenRouter returns an empty answer and
  still bills it. Treat an empty answer with `finish_reason: length` as "thought too long", not as a format error.
- Send back only the failed points, such as "R1: the plan says once a day". Do not send "think again carefully".
- For an important choice, two short tries that are compared by code can be better than one long try. Use this only
  where the bench shows a gain.

### Step 8: Less invention

- Every fact in an answer needs a source: a requirement id, a fact id (S04) or a block name. Go removes or refuses the
  others.
- Give a legal way out: `"unknown": "reason"`. A model with no way out invents something.
- Names from closed lists only: blocks, frameworks, models, settings. Go checks them.

### Errors

In `internal/apperrors/sharederrors`: `ErrThinkingLimitReached` (with the task and the time) and
`ErrThinkingLevelUnsupported` (internal, leads to the fallback). In `designerrors`: `ErrPlanMissesRequirement` (with
the requirement's text).

### Tests

- The demo request gives 2 points and number 2, 100 times out of 100 for the same facts.
- Each limit between two numbers has a test on both sides: 1 and 2 points, 3 and 4, 6 and 7, 9 and 10.
- A payment request with few steps gives at least 3.
- "Use 4" changes all later calls. A model answer that contains another number changes nothing.
- Each call of a run has exactly the level of the table for its task and number.
- A plan with "once a day" for "every hour" is refused and names R1.
- A plan without approval is refused. An extra "weekly marketing report" step is marked "not asked for".
- A fake model that thinks for ever is stopped at the limit, and the second try gets a smaller task.
- An empty answer with `finish_reason: length` gives the thinking error.
- A model that refuses `none` gets the lowest accepted level, once, without a loop.
- Each phase prompt starts with the task card and has the right framework. Test all six frameworks.
- Thinking text never appears in a saved file.

### Done when

- [ ] Every AI call has a saved thinking level and time.
- [ ] In the bench, thinking tokens fall by at least half and the pass rate does not fall.
- [ ] 10 of 10 bench designs serve every requirement and have no unexplained extra step.
- [ ] No single thinking phase is longer than the limit of its number.
- [ ] For the ten bench requests, the number differs from the owner's own rating by at most 1.

### Order, risk and decisions

Order: 1, 2, 3, 4, 7, 6, 5, 8. Steps 2 and 6 help even if a model ignores thinking levels.

- **Risk:** the number is too low and the design gets worse. The checks in step 6 find it, and Forge asks before it raises
  the number. Compare numbers and results in the bench, then adjust the points.
- **Open question for you:** will you rate the ten bench requests from 1 to 5 yourself? This is the best way to check the
  points. Suggested answer: yes, it takes a few minutes.

### Live timing note (slice 11, 17 Dec 2026)

S09-031 was run through the TypeScript sidecar with the project model `z-ai/glm-5.3-flash` and `qwen/qwen4-35b-a3b`
on one fixed question, `off` and `high`, at about 0.007 USD total:

- `z-ai/glm-5.3-flash`: off 8.6 s, 286 in / 6 out (5 thinking) tokens; high 1.7 s, 286 in / 3 out (0 thinking) tokens.
- `qwen/qwen4-35b-a3b`: off 1.9 s, 284 in / 30 out (27 thinking) tokens; high 4.1 s, 284 in / 63 out (60 thinking) tokens.

`thinking_level` changed the Qwen call's thinking tokens and time; the project model still answered "4" at both levels.
Both sidecars send the same SDK options: `thinking: {type: disabled}` for `off`, and adaptive thinking plus `effort`
for `low`, `medium` and `high`.
