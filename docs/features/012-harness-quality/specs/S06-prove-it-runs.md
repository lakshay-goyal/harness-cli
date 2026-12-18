# S06 · Prove the whole workflow runs

> Status: draft · Depends on: S01, S02 for Parts 3 and 5; Parts 1 and 2 depend on nothing
> Covers: TypeScript, Python, n8n, CrewAI, LangGraph and Agent SDK
> Part A is the product description. Part B is how to build it.

## Part A: In simple words

### The problem

Forge tested each step alone, but never the **whole workflow**. So nobody saw that step 2 failed at once, because step 1
did not give it what it needed.

In the 24-hour test, all 24 runs failed. Forge still wrote **"completed"**.

There were more hidden problems: a sent email counted as a failure, failures were not logged, and the approval screen was
empty. Python, CrewAI and LangGraph products have the same faults, because their engine works the same way.

### The fix

**Run the whole workflow early with sample data, and say "passed" only if it really worked.**

### How it works

1. Before writing details, Forge runs the whole chain once with sample data. Broken connections show up in the first
   minute.
2. After each finished step it runs the chain again.
3. At the end it runs a fixed list of tests, and causes some failures on purpose.
4. It runs **your** product in **your** framework, not a TypeScript copy.
5. No real email is sent in these tests.

### Example: the proof sheet

```
Product tested: CrewAI project (2 AI steps ran in CrewAI)

Full run with sample news ......... passed
Same news again ................... passed (nothing sent twice)
News site is down ................. passed (failure logged, nothing sent)
Email is refused .................. passed (failure logged once)
You reject the email .............. passed (nothing sent)
24 hours .......................... passed (24 of 24)
One real email to you ............. not done yet. Say "send one test"
```

A test that did not run says "not done". It is never shown as passed.

### What you will see

- "Failed: 0 of 24 runs worked. First problem: step `fetch_news` did not get a start time."
- You approve an email, and exactly that email is sent.

### What does not change

- A real email needs your clear yes and goes only to you.
- Forge does not test speed or heavy use.

---

## Part B: How to implement it

### What the code does now

Paths below are under `internal/assets/typescript/` unless they start with `internal/`.

| Fact | Where |
|---|---|
| A trigger returns only `fired_at`, whatever its schema says | `runTriggerNode` in `project/src/forge/run_node.ts` |
| The generated trigger test expects only `fired_at`, so it agrees with the fault | `describeTriggerNode` in `tests/nodes/support/tests/nodes/support/trigger_tests.ts` |
| A failed step stops the run; `on_fail: route(x)` works only for `check` steps | `openedSuccessors` and the main loop in `project/src/forge/run_workflow.ts` |
| A step that succeeds opens **all** its edges, also the one to the failure step | `openedSuccessors`, last line |
| A missing optional field is an error | `readBinding` in `run_node.ts` |
| An approval stores the step's inputs, which are empty when the step has none | `runHumanNode` in `run_node.ts` |
| After approval the run starts again with an empty output map | `runWorkflowOnce` in `run_workflow.ts` |
| The simulation writes `status: "completed"` and exits 0 whatever the number of failed runs | `runtime/sim/run_simulation.ts:107` and `:799` |
| Built-in simulation checks: no duplicates, no lost items, failures notified | `evaluateBuiltInAssertions`, `internal/services/simulate/ledger_assertions.go:372` |
| Example files are created with `"inputs": null`, "until the user fills them" | `caseFixtureStub`, `mutantFixtureStub` in `internal/services/build/test_generation_service.go` |

**Two corrections to the gap report.**

- The missing `preflight_ok.json` is one case of a wider fault. Examples given by name are created with
  `"inputs": null`, and the test then fails with "fill it in". Examples given by path are not created at all. A check
  step also fails when it lists no bad examples. So **no new check step can pass its first build without a person
  writing files by hand**, and the builder may not write them.
- Failures are not completely silent: `notifyFailure` can send a notice for a failed run. It works only when the notify
  setting names a connector, such as `gmail:me`. You answered "line of logs", so nothing was sent.

**The Python runtime has the same faults.** It is shared by Python, CrewAI and LangGraph, in
`internal/assets/python/project/common/forge_runtime/`:

| Fact | Where |
|---|---|
| A trigger returns only `fired_at` | `run_trigger_node` in `run_node.py` |
| A missing optional field is an error | `_read_binding` in `run_node.py` |
| Failure routes work only for checks; success opens all edges | `_opened_successors` in `run_workflow.py` |
| After approval the run starts from the first step | `run_workflow.py` |
| There is no simulation or test mode, only `--check` and `--run-once` | `entrypoint.py` |

### Part 1: Runtime fixes (small, do these first)

Make each fix in **both** runtimes in the same change. Write the cases once as JSON files, with a small workflow, the
input and the expected result. The TypeScript and the Python tests read the same files. n8n has its own engine, so there
the writers of S02 must create the same behaviour.

1. **Trigger output.** Return `fired_at`, `run_id`, `run_date` (in the workflow's time zone), `window_start` and
   `window_end`. The window starts at the end of the last successful run, or at `fired_at` minus one interval on the
   first run. Publish this as a fixed `TriggerOutput` schema; lint rule L0-15 (S05) checks specs against it. Validate
   each step's output against its schema at run time, so a wrong shape fails at its source.
2. **Trigger test.** Compare with the schema, not with a copy of the code's behaviour.
3. **Failure routes.** Handle `route(x)` for every step kind. On an error, save
   `{error_code, message, failed_node}` as the failed step's error output and open only the edge to `x`. On success,
   never open that edge. The run still ends as `failed` after the failure step, with the first error as the reason.
4. **Optional inputs.** A binding ending in `?` gives `null` when the field is absent. All others still fail.
5. **Log target.** "line of logs" and similar answers become the built-in target `log:`, which writes one line to
   `logs/failures.log`. Intake (S03) maps the words to it.
6. **Step outputs on disk.** Save each output in `runs/<run-id>/outputs/<node>.json`. A resumed run loads finished
   steps and continues after them. A step runs again only when its output file is missing. Check a hash of the file, so
   an edited file is refused.
7. **Approval copy.** Save the payload with a SHA-256 hash. The sending step must use the same payload; if the hash
   differs, stop with `approval_mismatch`. This also makes the approved email the sent email.

Update `runtime/`, `project/src/forge/`, the Python runtime, their tests and the golden files together.
`make test-runtime` covers them.

### Part 2: Honest simulation results

- Add a fourth built-in check, `runs_succeed`: every planned run without an injected fault must succeed. A run waiting
  for approval is counted separately. In simulation `decideApproval` answers, so waiting is also a failure there.
- Write `status: "failed"` when that check fails and return exit code 1 from the generated project. Today exit 1 means
  "aborted" to `describeSimulationHarnessProblem`, which turns into an infrastructure error. Use a new code, 4, for
  "ran, but runs failed", and map it to a normal failure. Update both sides in one change.
- Put the first failure in the message: step, error code and text. Group equal failures: "24 runs failed for the same
  reason".

### Part 3: Run the whole thing first

After compiling, and before the builder writes anything:

1. Create example data for each step from its schema. For known blocks use the example shipped with the block.
2. Run the workflow once with stub steps that return these examples. This tests only connections: bindings, edges,
   routes and approval. It costs no tokens.
3. If it fails, return to design with the exact finding. Do not start the builder.
4. Then build the steps. After each one, run the whole workflow again with the real step in place.

### Part 4: Examples for checks

Generate them instead of leaving `null`:

- **Good example:** the previous step's example, run through the steps in between.
- **Bad examples:** change one thing per rule in Go: remove a required field, empty a list, use a wrong recipient, use
  an old date. One small model call may propose more, as a change to the good example.
- Mark generated files with `"origin": "generated"`. Never overwrite a file a person changed.
- Validate every good example against the schema before it is used.
- A model must not write both a check and its only examples. At least one bad example must come from Go.

### Part 5: The proof runs

Add `proof_service.go` in `internal/services/simulate` with one list of scenarios. It works on the product through a
small interface, so all frameworks use the same list:

```go
// ProductRunner runs the finished product once with prepared data and reports what it tried to do.
type ProductRunner interface {
	RunOnce(ctx context.Context, scenario ProofScenario) (ProofOutcome, error)
}
```

Three runners are enough:

| Runner | Frameworks | How it runs |
|---|---|---|
| Node | typescript, agent-sdk | `node src/main.ts --proof <case>` |
| Python | python, crewai, langgraph | `main.py --proof <case>` in the product's own environment |
| n8n | n8n | The test copy of S02 |

For Python, `run_once` in `entrypoint.py` already accepts a clock, a connector factory and a model client from outside.
Use this for the new `--proof` mode. Give every product the same local test servers for news and model answers.

**The real framework package must run.** Replace the news, the model's answer and the send, never CrewAI, LangGraph or
the Agent SDK. Each run reports `framework` and `framework_steps`, and the validator of S01 checks them. If the package is
not installed, the sheet says "not done: CrewAI is not installed".

Extra row per framework:

| Framework | Also prove |
|---|---|
| crewai | The expected agents ran, and used tokens are above 0 |
| langgraph | The graph took the expected branch, and continued after approval without running old steps again |
| agent-sdk | The agent used only its allowed tools and stopped at its limit |
| n8n | The file imports, and no node has an empty setting |

| Scenario | Passes when |
|---|---|
| Full run | Every step ran, one output was captured, its content came from the sample input |
| Second run, same input | No item is repeated. If nothing is new, the agreed rule applies |
| Input is empty | Nothing is sent, or a "nothing new" message, as agreed |
| Source fails | Failure logged once, nothing sent |
| Output is refused | Failure logged once, no second send |
| Approval rejected or timed out | Nothing is sent |
| 24 hours | Expected number of runs |

"What happens when nothing is new" is a product choice. S03 adds it as a shown assumption. Suggested default: send
nothing.

For n8n, `RunOnce` uses the import and test copy from S02. The 24-hour case checks the schedule with `internal/cron`
and runs the workflow twice, not 24 times, and the proof sheet says so.

**The one real test.** Ask first, name the recipient and the account, send once, and record the result. Never do this in
headless mode.

### Tests

- The demo spec fails in Part 3 with `fetch_news` named and zero builder calls.
- A workflow whose steps always fail gives exit 4, "0 of 24" and a failed phase.
- Every scenario gives the same result in the Node and the Python runner.
- A CrewAI product whose AI step does not call CrewAI fails the proof.
- Approve, change the saved payload, resume: `approval_mismatch`.
- After approval, the news step is not called again.
- Success of `send_email` never runs `log_failure`; its failure runs it exactly once.
- A check step with generated examples passes its first build with a correct body, and fails with a body that always
  says yes.

### Done when

- [ ] The demo workflow passes every row of the proof sheet except the real email, in all six frameworks.
- [ ] No phase reports success when a planned run failed.
- [ ] A new check step needs no hand-written file.

### Order, risk and decisions

Order: Part 2, Part 1, Part 4, Part 3, Part 5. Part 2 is the smallest change with the largest gain in honesty.

- **Risk:** saved step outputs may contain personal data. They stay in `.forge`, outside git, and follow the cleanup
  rule of S08.
- **Open question for you:** if nothing is new in an hour, send no email? Suggested answer: yes, send nothing.
