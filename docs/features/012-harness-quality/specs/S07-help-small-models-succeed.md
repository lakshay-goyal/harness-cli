# S07 · Help cheaper models succeed

> Status: draft · Depends on: nothing for steps 1–3 · Works best with: S02 (blocks), S06 (example data)
> Covers: TypeScript, Python, n8n, CrewAI, LangGraph and Agent SDK
> Part A is the product description. Part B is how to build it.

## Part A: In simple words

### The problem

You used one cheaper model, Qwen 35B, for everything. Forge gave it large, difficult tasks and little help:

- It was not told which files exist. It searched and was refused 13 times.
- It wrote "a test file is missing". Nobody read that.
- When one test failed, the whole build stopped. Forge did not check what was wrong.
- The test itself was wrong: it used random letters as a date. The model then **hid the error** to pass the test.

### The fix

**Give the model small, clear tasks with an example. When something fails, find the cause and repair only that part.**

### How it works

1. The model gets one small task, a sample input, a sample output and the tests.
2. It writes in the language of your framework: Python for Python, CrewAI and LangGraph, and TypeScript for
   TypeScript and Agent SDK.
3. If a test fails, Forge first asks: is the **code**, the **test**, the **design** or the **computer setup** wrong?
4. Forge repairs that part, at most twice.
5. If it still fails, Forge tells you the reason, or asks to use a stronger model.

### Who does what

| Job | Today | After |
|---|---|---|
| Connect the steps | AI | Forge |
| Read news, filter, send | AI writes code | Ready blocks, no AI |
| Write the email text | AI | AI, with an example |
| Unusual logic | AI writes a lot of code | AI writes one small function |
| Find out why a test failed | Nobody | Forge first, then AI |

### Example

```
Step "filter_news" failed its test.
Cause: the test. It used "xk2q" as a date. The code is fine.
Repair: new test data. Passed. The AI was not called again.
```

### What you will see

- Fewer stopped builds, and clear reasons when one stops.
- If you want: one model for questions, another for design. One model for all stays the default.
- "Two tries failed with Qwen. Use your stronger model for this one step?" Forge always asks first.

### What does not change

- Forge does not train models.
- Not every model will work. S08 measures which ones do. S09 covers thinking, S10 covers tools.

---

## Part B: How to implement it

### What the code does now

| Fact | Where |
|---|---|
| The login model replaces the model of every role | `loginModelProfileService` in `internal/services/shared/login_model_profile_service.go` |
| The build prompt has the step, output schema, criteria, current code and earlier failures. It has no input example and no file list | `BuildNodePrompt`, `internal/services/build/build_service_prompt.go:25` |
| A failed step test stops the build at once | `stopUnlessL1Passed`, `build_service.go:439` |
| Earlier failures reach the builder only on the next build | `reuseMarkedBody`, `build_service.go:280` |
| `Glob .` is refused because the folder contains `.forge/judge/` | `checkReadDenylist`, called from `DecideToolCall` in `internal/services/shared/tool_gate_service.go` |
| The builder's written notes are not used for decisions | `runBuilderOnce`, `build_service.go:356` |
| A repair loop exists, but only after the build, in verify | `internal/services/verify/fix_loop_service.go` |

All 13 denials in the demo run had the same reason: 12 times `Glob of . is denied by read_denylist .forge/judge/**`,
and once the same for `Grep`.

Two more facts for the other frameworks: Python code is today a translation of finished TypeScript code (`portOneBody` in
`framework_export_service.go`), and it is never run against tests.

### Step 1: Give the builder what it needs

The builder writes directly in the product's language. Nothing is translated:

| Framework | The model writes | Context file it gets |
|---|---|---|
| typescript, agent-sdk | one TypeScript function; for an agent step only its instructions | the TypeScript helper list |
| python, langgraph | one Python function | `internal/assets/python/node_context_api.txt` |
| crewai | one Python function; for an agent only role, goal and task text | the same |
| n8n | settings and prompt texts; code only for `code.custom` | the block form |

Do not ask a small model to write CrewAI, LangGraph or Agent SDK wiring. These libraries change often, and models remember
old versions. Forge's writers (S02) create this part.

Add these blocks to `BuildNodePrompt`:

- `input_example`: the example of this step's real input (S06 Part 4).
- `output_example`: one valid output for it.
- `allowed_imports`: the exact imports and helper functions.
- `tests`: the names of the checks the code must pass.

Then set the builder's tools to none for normal steps. With everything in the prompt, it has nothing to search for.
Keep `Read` for the repair of an existing project only. This removes the denied calls and most of the cached input
tokens, which were the largest part of the builder's usage.

### Step 2: Make the tool gate helpful

For roles that keep `Glob` and `Grep`, do not weaken the rule that hides `.forge/judge/`. Change how a wide search is
handled:

- When a search starts above a denied folder, allow it and remove denied results **before** the model sees them.
- Check first whether the Agent SDK lets a hook replace a built-in tool's result or input. If it does not, provide
  Forge's own `list_files` and `search_files`, as the chat agent already has.
- **If neither can be proven safe, keep the denial** and improve its text: "Search a folder instead: `src/`, `prompts/`,
  `tests/`."

A test must prove that a file name and file content from `.forge/judge/` never appear in a result.

### Step 3: Sort failures before retrying

Add `failure_cause.go` in `internal/services/build`, shared later by verify. The first matching rule wins:

| Evidence | Cause | Who fixes it |
|---|---|---|
| Example missing, `inputs: null`, or not valid for its schema | test | Forge regenerates it |
| `missing_input`, where the source step's schema does not require the field | spec | Design repair, `repair_spec` (S05 step 6) |
| The same failure appears with the stub step | template | Stop: this is a Forge bug |
| Test input breaks the step's own input schema | test | Forge fixes the generator |
| Type error, exception or wrong value in the new code | code | Builder |
| Wrong Python or Node version, package not installed, framework missing | environment | Stop and say what to install, with the setup check of S11. Never change the code |
| Process could not start, timeout, network | environment | Retry once, then stop |
| None of these | unknown | One small model call, choosing only from this list |

```go
type FailureDiagnosis struct {
	Cause    string `json:"cause"`    // code | test | spec | template | environment | unknown
	NodeID   string `json:"node_id"`
	Evidence string `json:"evidence"` // the shortest deciding line
	Fix      string `json:"fix"`
}
```

`stopUnlessL1Passed` becomes `repairUntilL1Passed`: diagnose, repair the right part, test again, at most 2 repairs per
step and 6 per build. Stop early when the same failure returns unchanged. Only `code` failures go to the builder. A
`spec` repair that changes a signed promise needs the user's yes.

### Step 4: Realistic test values

The random text used as a date was a Forge bug, not a model mistake. The design said `published_at` has
`format: date`, but `randomText` and `sampleText` in
`internal/assets/typescript/tests/nodes/support/tests/nodes/support/node_test_kit.ts` look only at `enum` and length.
They ignore `format`, and so does `validateAgainstSchema`. The model was asked to accept dates that can never occur.

Put the value rules in one JSON file that the TypeScript and the new Python test helper both read, so the same fault
cannot return in Python.

Make all three respect `format` (`date`, `date-time`, `uri`, `email`). Add one rule in Go: a field named like
`*_at`, `*_date`, `url` or `email` without a `format` is a lint warning with a suggested fix. Keep tests with bad
values, but only where the step promises to reject them.

### Step 5: Read the builder's notes

Extend `node_body.schema.json` with a short optional list:

```json
"problems": [{"kind": "missing_file | unclear_rule | impossible_input | other", "detail": "…"}]
```

`missing_file` and `impossible_input` start a diagnosis at once, before the tests run. The model's word is a hint, not
proof: Forge checks whether the file is really missing.

Also refuse code that hides errors. In Go, look for an empty `catch` in TypeScript and for `except: pass`
or a bare `except` in Python. Also look for one that returns a normal value without a matching rule in the spec. Send
it back once with the line number. Report it in the result if it stays.

### Step 6: One model per job, as an option

Add to `.forge/config.json`:

```json
"models": {
  "default": "qwen/qwen4-35b-a3b",
  "design": "",
  "build": "",
  "review": "",
  "stronger": ""
}
```

- A blank value means `default`. `forge login` still asks one question; the others are set in the chat or the file.
- Change `loginModelProfileService` to look up the job of each profile before it uses the login model.
- `stronger` is used only after two failed repairs and only after a yes. Headless runs use it only with an explicit
  setting.
- Everything still goes through the user's own OpenRouter key (ADR 0008).
- The judge is separate today. When the `codex` program is installed, reviews and fact checks go to it, not to
  OpenRouter. Show that in the start message: "Reviews: Codex". A user who chose one provider should know that project
  text also goes to another.

### Step 7: Prompt rules for small models

S09 adds the task card, the difficulty number from 1 to 5 and the thinking level that follows from it. S10 sets the
tools and the number of rounds.

Apply to every Forge prompt and check them in one test that builds each prompt:

1. One task per call. The task is the first and the last line.
2. One full, correct example, taken from a fixture that is tested.
3. Closed lists in place of free text.
4. Stable text first and changing data last, so caching works.
5. A size limit per job: intake 4,000 tokens, builder 6,000, design 15,000. Over the limit, Forge drops the least
   important block and logs it. It never cuts JSON in the middle.
6. Answers of under about 1,500 tokens. Split larger ones.
7. When an answer has the wrong shape, send back only the wrong field and the reason.

The size limits are starting values. Tune them with the bench in S08.

### Tests

- Each row of the cause table has one test with a real failure text from the demo run where one exists.
- A missing example is regenerated with zero builder calls.
- The same failure twice in a row stops the loop.
- A blank `models.design` uses the default model. Old config files load unchanged.
- The stronger model is never called without a recorded yes.
- `catch {}` and `except: pass` in a step body are sent back once.
- A missing CrewAI package gives an environment failure and zero builder calls.
- The builder prompt of each framework names one language only.

### Done when

- [ ] The demo build has 0 denied tool calls.
- [ ] At least 80% of failed steps in the bench are repaired without a person.
- [ ] No prompt is over its size limit.

### Order, risk and decisions

Order: 1, 3, 4, 5, then 6, 7, 2.

- **Risk:** repair loops can waste money. The limits are hard, and each repair is an event with its cost.
- **Open question for you:** should Forge suggest a stronger model by name? Suggested answer: only from models that
  passed the bench in S08.
