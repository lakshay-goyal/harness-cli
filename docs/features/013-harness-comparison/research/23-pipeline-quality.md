# 23 - Quality of the pipeline end to end

Topic: intake, research, design, build, verify, simulate and deploy. How model answers are checked and repaired, where a
phase could say "done" without proof, wasted model calls, repair loops, and work that is done again without need.

## In short

Forge is stricter about proof than the other three harnesses. Every phase has a gate, "not checked" is never shown as
passed, and I found no way for an unproven product to pass verify or simulate. The weak side is **repair**. The build can
repair a failing step, but the most common failures are not recognised, so the build stops (PQ-1). A step that passes its
own tests but breaks the whole workflow blocks the build for ever (PQ-2). A good model answer over about 1,500 tokens is
paid twice, and the first copy is thrown away (PQ-3). A workflow with an agent step can never pass verify, because nobody
writes its test cases (PQ-4). Five smaller problems follow: old agent results are reused, repaired code is lost at the
next build, a design repair breaks the running build, each repair pays for all model checks again, and the Python
builder is told to give an answer that Forge refuses.

## How Forge works today

**Order.** `RunPipeline` walks the phases. After each one it reads `state.json` and goes on only when the phase is
`passed` (`internal/services/pipeline/pipeline_service.go:288`, `pipeline_service_guards.go:100`). In the chat, the agent
calls the same services as tools (`internal/services/agent/agent_tools.go`).

| Phase | How the answer is checked | What happens when it is wrong |
|---|---|---|
| Research | Schema, then Go rules, then a check of every quote | Covered by reports 07 and 16 |
| Design | Schema, closed block list, every requirement served, spec rules, lint, reviewer (`design_service.go:706`, `:1417`) | One plan repair, two proposal repairs, two lint patches (`:40`, `:1135`), one reviewer repair |
| Build | JSON shape and Go rules, code that hides errors, then the step's own tests | One new answer for a bad shape. A failed test is diagnosed first, then at most 2 repairs per step and 6 per build (`build_repair.go:44`) |
| Build, whole product | The whole workflow runs with sample data before the first step and after each step (`whole_workflow_sample.go:24`) | The build stops. **No repair** |
| Verify | Lint, step tests and model checks, edges, one simulated week, judge | Up to 3 tries by the builder (`fix_loop_service.go`), only for TypeScript and Agent SDK (`:166`) |
| Simulate | The same week again, the proof sheet, then the person accepts | The phase is blocked |
| Deploy | Needs verify and simulate passed with an approved gate | Refused |

**Work that is kept.** A step body starts with a marker line that holds a hash of that step's part of the design
(`node_fingerprint.go:14`). The next build reuses a body when its marker fits and its tests pass
(`build_service.go:450`).

**One door for model calls.** `RunModelCall` sets the thinking level and limits, and retries once for time or answer size
(`internal/services/shared/helper_model_call.go:34`).

## How the others do it

| Question | Forge | Codex | OpenCode (Go clone) | Pi | Vault |
|---|---|---|---|---|---|
| JSON answer | Schema + Go rules + one repair | Strict schema sent to the provider; review text is parsed gently | No schema answers | Tool arguments are checked and gently corrected | The newer OpenCode forces a `StructuredOutput` tool |
| What the model sees after a failure | Full failure text for the builder, but only **the shortest line** for the diagnosis | The real command output | The real diagnostics of the edited file | The full list of problems and the arguments it sent | "Every rejection costs a turn" |
| When to stop | 2 repairs per step, or the same failure twice | 3 empty or failed turns in a row block a goal | The model decides | The model decides | Explicit "done" plus breakers |
| "Done" needs proof | Yes, by code | Asked for in the prompt | No | Only in its evals | "The audit must prove completion" |
| A run that could not be measured | Unknown or error, never pass | - | - | No headline number when one pair is blocked | Missing is not zero |

Details:

- **Codex.** The answer schema is sent with a strict flag (`codex-rs/core/src/client.rs:1528-1532`). The reviewer's answer
  is parsed as JSON, then as the first `{...}` part, and is otherwise kept as plain text
  (`codex-rs/core/src/tasks/review.rs:188-203`). So a paid answer is not thrown away. Goals stop after three failed or
  empty turns (`codex-rs/ext/goal/src/accounting.rs:172`, `:243`). The goal prompt asks for evidence per requirement and
  forbids "a narrower, safer, smaller" solution (`codex-rs/ext/goal/templates/goals/continuation.md`).
- **OpenCode.** After every edit it waits for the language server and adds the real errors to the tool result
  (`internal/llm/tools/edit.go:166-168`, also `write.go:215`, `patch.go:350`). The model sees a syntax error at once.
- **Pi.** A bad tool call becomes an error result with every problem and the received arguments
  (`packages/agent/src/agent-loop.ts:734-736`, `packages/ai/src/utils/validation.ts:66`). Its evals keep the partial run
  when a run fails (`packages/evals/src/harness.ts:459-465`) and show no headline when one pair is blocked
  (`packages/evals/src/report.ts:380`).

**Vault failures checked against Forge**

| Vault note | Forge |
|---|---|
| `billed-call-lost-on-parse-error` | Handled. The build adds the usage before it reads the answer (`build_service.go`, `runBuilderOnce`). Other gaps are in reports 11 and 16 |
| `goal-scope-shrinking` | Handled well. Every requirement needs a step, and code checks it |
| `subagent-error-reported-as-success` | Handled in build and verify. Not in research (SR-1, SR-2 in report 16) |
| `eval-judges-readable-by-agent` | Handled. Held-out texts are removed, and the builder never sees the judge's note |
| `eval-assertions-conflated-with-scores` | Handled. `error_infra`, `unknown` and `fail` are separate |
| `tool-arg-shape-drift` | Partly. See PQ-9 |
| `failed-run-diagnostics-lost` | Not handled for a test file that crashes. See PQ-1 |
| `validation-reads-projected-not-sent-prompt` | Same family as PQ-5: old evidence is scored for a new prompt |
| `review-agent-edits-code`, `goal-loop-premature-stop` | Do not apply. Reviewers have no tools, and code decides the next phase |

## What Forge already does well

- **Honest status.** `CombineCheckStatuses` never lets `unknown` or `error_infra` become a pass. A proof sheet with a row
  that did not run turns the layer to unknown (`simulation_service.go:433`).
- **No measured value means not passed** (`verify_thresholds.go:174`).
- **Free check before paid work.** The whole workflow runs with stubs before the first builder call.
- **Repairs have a hard limit and a cause.** A missing package never goes to the builder.
- **Small design repairs.** Lint errors are fixed with a patch, not with a new full design.
- **A build that was not run is blocked**, not passed (`build_service.go`, `blockBuildThatWasNotRun`).

## Findings

How I tested: small Go tests, added with `go test -overlay` from the scratchpad, against the real services with the
repo's own fakes. "Real node" means that `node --test` really ran (v26.8.1). No paid model was called.

### PQ-1 · The build does not recognise a wrong value or a syntax error, so it stops instead of repairing

*Bug. Impact high, effort M, confidence high.*

**Problem.** Before a repair, Forge decides the cause from the failure text. Two things go wrong.

1. *Wrong value.* The rule looks for words like "typeerror" or the literal text "wrong value"
   (`internal/services/build/failure_cause.go:287`). A real failure says "must equal its expected", so no rule fits. Forge
   then pays a small model to choose the cause and sends it only the **shortest line** of the message (`:174`, `:116`,
   `cause_chooser.go:98`). For a value difference that line is `{`. The prompt also says "Use unknown when none fits".
   With `unknown`, the build stops.
2. *Broken file.* When `body.ts` has a syntax error or a wrong import, Node reports only "test failed". The real error is
   lost. The crash rule compares the test name with the file name (`l1_runner_service_test_file_runner.go:170`), but this
   Node version reports the whole path, so the rule never fits. When the rule does fit, the result is `error_infra`, and
   the build stops with "(retry)" and also without a repair (`build_repair.go:49`).

**Measured, real node:**

| Mistake in the body | What Forge saw | Cause by rule | Text sent to the small model |
|---|---|---|---|
| count is 3, expected 2 | full difference | none | `{` |
| syntax error | `test failed` | none | `test failed` |
| import that does not exist | `test failed` | none | `test failed` |
| TypeError | "Cannot read properties of undefined" | code | no call |

With the answer "unknown", the build stopped after one builder call, and the user read "evidence {".

**Consequence.** These are the normal mistakes of a small model. The build either stops, or it works only because a model
guessed from one character. Even when the guess is "code", the builder of a broken file is told only "test failed".
Python is less affected, because its failure is one full line, but a wrong value still needs the paid guess.

**Reference.** OpenCode gives the model the real diagnostics after each edit (`internal/llm/tools/edit.go:166-168`). Pi
gives every problem and the received value (`validation.ts:66`).

**Fix.**
1. A failure of a case with valid inputs is `code`. Match the fixed texts of Forge's own test kits: "must equal its",
   "expected ... got", "known-good input was rejected". Better: let the kits start such messages with a fixed marker, as
   `[forge-infra]` already does. Keep this rule after the rules for examples, spec and template.
2. Accept both the file name and the full path in the crash rule. For a crash, run the test file once more without
   `--test` and keep the first lines of stderr. I tried this: it prints the file, the line and the syntax error.
3. Report a crash in the step's own `body.ts` as `fail`, not `error_infra`. A crash in Forge's own files stays infra.
4. Send the whole message (cut at 2,000 characters, as today) to the small model. Choose the shown evidence as the first
   line with at least one letter, not the shortest.

**Files.** `failure_cause.go`, `cause_chooser.go`, `l1_runner_service_test_file_runner.go`, the test kits in
`internal/assets/typescript/tests/nodes/support/` and `internal/assets/python/project/common/forge_runtime/node_cases.py`.

**Test.** With real node: a body with a wrong value and a body with a syntax error each get one repair with zero cause
calls, and the builder prompt holds the real error text. The evidence is never only punctuation.

**Note.** S07 step 3 asks for "the shortest deciding line". The fix keeps the idea of one line but corrects how it is
chosen.

### PQ-2 · A step that passes alone but breaks the whole workflow blocks every later build

*Bug. Impact high, effort M, confidence high.*

**Problem.** After each step the whole workflow runs with that step in place. A failure stops the build
(`whole_workflow_sample.go:75`, `agent_sdk_build_strategy.go:162`, `python_build_strategy.go:130`). Nobody repairs the
step, although the result names the failed step. The body is already saved with its marker. The next build tests it alone,
finds it good, reuses it (`build_service.go:450`) and fails at the same place.

For `llm`, `agent` and `branch` steps this run is the **first** real test of the body, because they have no step tests.
In TypeScript such a body is reused without any test (`build_service.go:454`).

**Measured.** Three builds in a row: the first used the builder for two steps, the second and third made no builder call,
reused both steps and gave the same error.

**Consequence.** The work is stuck. The message says "fix the design and build again", but the design already passed this
run with example outputs, so the new code is the likely fault. The only ways out are a design change that nobody needs, or
deleting the file by hand. The phase is also left `running`, not blocked, so the status gives no reason.

**Reference.** Codex keeps the failed result in the conversation, and the same worker continues with it. Forge's own fix
loop in verify also goes from a failed edge or simulation back to one step (`PickFixTarget`).

**Fix.** Return the failed step from `sampleRunResult` in the typed error. When it is the step just built and this step
has a builder body, use the existing repair: `repairBodyFromBuilder` for TypeScript and `writePythonBodyFromBuilder` for
Python, with the error text. Then run the step tests and the whole workflow again, within the same limits of 2 and 6. If
it still fails, block the phase with the step and the reason, and remove the marker line, so the next build asks the
builder again. When another step failed, or the run before the first step failed, stop as today.

**Files.** `whole_workflow_sample.go`, `build_service.go`, `build_repair.go`, `python_build_strategy.go`,
`agent_sdk_build_strategy.go`, `builderrors/build_errors.go`.

**Test.** The sample run fails once after `guard`: expect one repair of `guard` and a passed build. It fails always:
expect a blocked phase after two repairs, and a builder call for `guard` in the next build. Same tests for Python.

### PQ-3 · A valid answer over about 1,500 tokens is paid twice, and the good first answer is thrown away

*Cost and quality. Impact high, effort S, confidence high.*

**Problem.** `RunModelCall` treats every long JSON answer as a problem. It asks again with "return only the shortest
complete answer ... under about 1500 tokens" and one turn, and returns the second answer
(`internal/services/shared/helper_model_call.go:54`, `:130`; `thinking_limits.go:485`). It never checks whether the first
answer was valid. Only design, update and adopt are excluded (`:104`).

**Measured.**

| Case | Paid calls | Result |
|---|---|---|
| Builder, body of 100 lines (1,171 tokens) | 1 | kept |
| Builder, body of 140 lines (1,611 tokens) | 2, cost doubled | the first body was replaced |
| Research answer with 60 short claims, 12 turns allowed | 2, input tokens doubled | the second call had 1 turn and returned no claims; the first claims were lost |

**Consequence.**
- *Builder and fix loop:* a normal function of 130 lines costs double and is then pressed into a shorter version. The
  allowed size is 65,536 bytes.
- *Deep research:* a topic may return 20 claims with quotes (`research_facet_service.go:568`), which is far over the
  limit. The second call has one turn, so it cannot read the pages again. It can only shorten from the prompt, invent or
  return nothing.
- *Model checks in verify:* 12 test cases in one answer (`eval_set_generator.go:102`) also pass the limit easily.
- The build still reports "1 builder run", so nobody sees the second call.

**Reference.** Codex keeps even a badly formed review as text (`tasks/review.rs:188-203`). Vault, `tool-arg-shape-drift`:
"hard-validate only what breaks execution".

**Fix.** Never repeat a complete JSON answer only because it is long. Log it and keep it. The answer limit stays as a rule
in the prompt, and real limits stay in each parser. The time limit already has its own retry. This makes
`fullSpecAnswerRole` unnecessary.

**This changes slice 30 of feature 012**, which built S07 step 7 rule 6 ("Answers of under about 1,500 tokens. Split larger
ones") as a second call. The later review already had to exclude four kinds of call (`012/progress.md`, lines 149-150).

**Files.** `helper_model_call.go`, `prompt_limits.go`, and the tests of slice 30 that expect the second call. Changing
those tests needs the new decision first.

**Test.** For the builder, research and test-case roles: one valid answer of 2,000 tokens gives one paid call, and exactly
this answer is returned.

### PQ-4 · A workflow with an agent step can never pass verify

*Bug. Impact high, effort M, confidence high.*

**Problem.** Verify scores an agent step from recorded test runs. It makes these runs from the step's test cases
(`internal/services/verify/verify_service.go:525`, `:559`). For `llm` steps Forge writes the cases itself. For `agent`
steps nobody does: no code writes `evals/<step>/cases.jsonl`, the builder may not touch `evals/`
(`internal/assets/profiles/builder.md:14`), and the person's ratings are used only for `llm` steps
(`label_eval_case_service_guards.go:61`). Without cases the result is "no trajectories were recorded for this node" with
status unknown (`trajectory_eval_service.go:120`).

**Measured.** Real verify and agent scoring services, one agent step, no cases file: verdict `blocked`, exit 7, L1 to L4
"has no passing evidence". A blocked verdict does not start the fix loop.

**Consequence.** The architect is offered `agent.task` (`design_service.go:94`). For every framework except n8n, whose
step layers are not required, the user pays for research, design and build and then cannot go on. The message does not say
what to do. Feature 012 proved the proof sheet of all frameworks, not verify with an agent step.

**Reference.** Vault, `harness-evals`: a missing result is not a zero, and it must be clear what is blocked. Forge is right
not to pass here. What is missing is the part that creates the evidence.

**Fix.**
1. Write a small set of cases for agent steps with the existing `EvalSetGenerator`, for example 3, because each one is a
   full agent run. Save it like the `llm` set before the runs start. Show the number of runs and that they cost money.
2. Until then, do not offer `agent.task` to the architect outside n8n, or say it at design time, before the build is paid.
3. Change the message: "agent step triage has no test cases; add them in evals/triage/cases.jsonl".

This changes S54 R26 ("a missing file means no cases"), so it needs a decision.

**Files.** `verify_service.go`, `eval_set_generator.go`, `trajectory_eval_service.go`, `design_service.go` for step 2.

**Test.** A verify run with an agent step and no cases file: the generator is asked once, three runs start, and the verdict
is pass when they are good. A failing generator gives `error_infra` with a clear text, never pass.

### PQ-5 · Agent test results are reused after the prompt changed, and one provider failure stays for ever

*Reliability. Impact medium, effort M, confidence high for the reuse, medium for how often it happens.*

**Problem.** A test run is named after the design hash, the step and the case (`verify_ladder_trajectory_source.go:22`).
When this name is in the event log, the run is not made again (`verify_service.go:539`). But the agent's instructions can
live in `prompts/<step>.md`, and this file is not in the hash (`agent_sdk_eval_runner.go:232`). Also, a run that failed
because of the provider counts as "already recorded" (decision D1095).

**Measured.** One recorded run, then a completely new prompt file, then verify: 0 new runs, and the old result was scored.
The code says the same for a failed run; I did not run that case.

**Consequence.**
- Verify can say pass for a prompt that was never tested.
- After one provider failure every later verify shows the same error, until the design changes. The two free repeats of
  the fix loop read the same old record.
- The fix loop treats an agent step as repairable (`fix_loop_service_guards.go:272`) and pays the builder for a new
  `body.ts`. The test never reads that file, and the old run is scored again. All tries are wasted.

This can be seen only when cases exist, so fix it together with PQ-4.

**Reference.** Vault, `validation-reads-projected-not-sent-prompt`: check what was really sent.

**Fix.** Put a hash of the prompt text into the run name, next to the design hash. Count only runs with a real end as
recorded; give a repeat its own number at the end of the name and score only the newest run of each case. Say "not
fixable" for an agent step at L1 until the builder can write its instructions. Reverses D1095 and extends S54 D14.

**Files.** `verify_ladder_trajectory_source.go`, `verify_service.go`, `agent_eval_event_logs.go`,
`fix_loop_service_guards.go`.

**Test.** Changed prompt file: one new run per case. Recorded provider failure: one new run. Unchanged prompt: no new run.
Agent step fails L1: no builder call.

### PQ-6 · Code repaired in verify is thrown away by the next build

*Bug. Impact medium, effort S, confidence high.*

**Problem.** Since slice 26, a build marks each body with the hash of **that step** (`build_service.go:406`,
`node_fingerprint.go:14`). The fix loop in verify still uses the hash of the **whole design**
(`internal/services/verify/fix_loop_service.go:441`, `:478`, `:640`). The two marks never match. The tests of the fix loop
use the old mark on disk, so they stay green.

**Measured.**
- After a successful repair in verify, the next build does not accept the body. It would pay the builder again and replace
  the code that was just proven.
- The builder returned the unchanged body. The loop should stop at once with "repeated fix". It wrote the file, ran
  verify again and reported "still failing". A try and a verify run were wasted.

**Consequence.** Lost work and extra cost whenever a build follows a repair, for example after a small design change or
after verify was blocked by another step. The promise "repairs of other steps keep it" (`build_service.go:405`) is broken.

**Fix.** Use `build.NodeSpecHash(loop.spec, node)` in the fix loop for reading, comparing and writing. Keep
`loop.specHash` for reports only.

**Files.** `fix_loop_service.go`; the helper in `fix_loop_service_guards.go` keeps its shape.

**Test.** Put the mark of a real build on the body in the existing fix loop tests. Add one test over both services: build,
repair in verify, build again; the builder is called zero times in the second build.

### PQ-7 · A design repair during a build breaks that build, and the code is not written again

*Bug. Impact medium, effort M, confidence high.*

**Problem.** When the cause is "spec", the build asks the person and changes the design (`build_repair.go:463`). Two
things are wrong.

1. The change starts and ends the design phase (`design_repair_service.go:453`). This marks all later phases stale, also
   the build that is running (`shared/phase_service.go:500`). The build goes on, pays for the remaining steps and fails at
   the gate (`build_service.go:311`).
2. The repair only adds one sentence to the step's rules (`build_repair.go:690`). Then the **old** code is tested again.
   For a normal code step the same failure returns, and the loop stops. The Python path also keeps the old copy of the
   step, writes the TypeScript tests and does not compile the changed design (`python_build_strategy.go:359`, `:289`).

**Measured.** With the real phase service and the phase calls of the real repair: all later steps were built, then
`phase "build" is not running (it is stale)`, status `error`. The code step was not asked for again. The existing test
passes because its fake test runner says "pass" the second time and its phase service is a fake.

**Consequence.** The person says yes to a repair and gets a strange error at the end of the build. A second build works,
because the changed rules give the step a new hash and it is written again.

**Fix.** After an applied change, stop this build at once with a clear result: "The design was changed. Build again; the
finished steps are kept." Let `run_build` and the pipeline start the build once more by themselves, at most once per
applied change. This is simple, correct for all frameworks, and the reuse of finished steps makes it cheap.

**Files.** `build_repair.go`, `python_build_strategy.go`, `builderrors/build_errors.go`, `pipeline_service.go`,
`agent_tools.go`.

**Test.** Real phase service: a yes gives a second build that ends `passed`, with one new builder call for the changed step
and none for the others. A no stops as today. Same for Python.

### PQ-8 · Every repair in verify pays for the model checks of all steps, two times

*Cost. Impact medium, effort S, confidence high for the runs, the amount is calculated.*

**Problem.** After a repair at L1, `fixReverify` runs L0 to L1 for all steps, then the whole ladder again
(`fix_loop_service.go:679`). Each time `runNodeLayer` checks every `llm` step with the model
(`verify_service.go:320`). Nothing is carried over, although `ScopedNodeIDs` can do this (`:390`) and the update of a
deployed workflow uses it.

**Evidence.** The existing test `TestRunFixLoopRepairsAFailingNodeAndRerunsTheFailedLayerThenTheFullRequest` pins three
runs for one successful repair, all without a scope. One `llm` step has up to 18 cases with 5 samples each (report 07,
PA-3), so up to 90 product calls and 90 judge calls.

**Consequence.** Calculated, not measured: with two `llm` steps, one small repair in a third step means up to 540 product
calls and 540 judge calls instead of 180 each. The token budget of the loop does not include them, because it counts only
the builder.

**Fix.** Set `ScopedNodeIDs` to the repaired step in both requests after a repair. A pass from this loop is then kept for
unchanged steps. L2, L3 and L4 still run for the whole product, so whole-workflow mistakes are still found. The final gate
stays correct: a scoped run up to L4 is a full run (D1091). Keep an explicit scope or `--node` of the user as it is. This
narrows S62 D03, so add a decision. It needs no new cache.

**Files.** `fix_loop_service.go`, `docs/features/013-harness-comparison/decisions.md`.

**Test.** Fix loop with the real verify service and two `llm` steps: the unchanged step is evaluated once in total, the
repaired one again. A carried step that failed before is tested again.

### PQ-9 · The Python builder is told to answer "unknown", and Forge refuses that answer

*Bug. Impact low, effort S, confidence high.*

**Problem.** The Python prompt says: if a fact has no source, return `"unknown": "reason"`
(`build_service_prompt.go:27`). The Python schema does not allow this field, and the parser refuses it
(`internal/assets/schemas/python_body.schema.json`, `framework_export_service_guards.go:44`). The TypeScript side accepts
it.

**Measured.** `{"unknown":"the spec names no source for the row id"}` gives an accepted answer in TypeScript. In Python it
gives `json: unknown field "unknown"`.

**Consequence.** For Python, CrewAI and LangGraph, an honest model pays for two calls. The user reads a JSON error, and the
useful reason is lost. With a strict schema the model cannot say it at all and must invent something.

**Fix.** Allow `unknown` in the Python schema, struct and parser, and use the same steps as
`askBuilderForBody`: one new try, then stop with `ErrBuilderUnknown` and the reason.

**Files.** `python_body.schema.json`, `framework_export_service_guards.go`, `python_build_strategy.go`,
`buildmodels.PythonBodyOutput`.

**Test.** Two unknown answers in a Python build: the error shows the model's reason, and no file is written.

### Order of work

1. PQ-3 and PQ-6: small, and they save money at once.
2. PQ-1, then PQ-2: more failed builds repair themselves. PQ-2 uses the diagnosis of PQ-1.
3. PQ-4 with PQ-5.
4. PQ-8, PQ-7, PQ-9.

### Already reported elsewhere

| Problem | Report |
|---|---|
| Research says "not found" when the researcher could not run | 16: SR-1, SR-2 |
| The Python builder has no time limit | 17: PR-4 |
| Model checks run one after another | 07: PA-3 |
| A simulation reads the real website for every virtual run | 12: SA-3 |

## Does not apply

- **Language server after each edit (OpenCode).** The builder writes one function, and Forge runs its tests at once. The
  real error text is enough (PQ-1).
- **Goal loop with "continue" messages (Codex).** Go decides the next phase, so the model cannot stop too early.
- **Grammar-limited patches (Codex).** The builder returns whole small files, and Go writes them.
- **Gentle JSON repair of tool calls (Pi).** The Agent SDK already returns finished JSON to Forge for role runs.
- **"Hold back tests while a person waits" (vault, `over-validation-in-interactive-mode`).** Proof is the product here.
- **Reusing the simulation of verify in the simulate phase.** Both run the same week, but this was decided on purpose
  (S69 Q02: "Simulate again"). A new decision would need a hash of the product files first.

## Open questions

1. **Which Node versions report the full path for a crashed test file?** I tested only v26.8.1. The rule in Forge expects
   the short name, and its test uses a written example. PQ-1 handles both.
2. **How often do real models pass 1,500 tokens or choose "unknown" for the evidence `{`?** The bench runs of feature 012
   were not made. Count the event ids that end in `-retry-smaller` and the `cause-` runs in real projects.
3. **No repair in verify for Python, CrewAI and LangGraph** (`fix_loop_service.go:166`). I found no recorded decision for
   it. The build does repair these frameworks, so it may be a gap left over from slice 30.
4. **Workflows without any block get no proof sheet and no note about it** (`simulation_service.go:331`). A test wants
   this. Can today's design still produce such a workflow? `code.custom` is also a block, so probably not.
5. **How long does the second simulated week take for n8n?** It starts the container again. For TypeScript, the proof test
   of the demo product took 14 seconds in total, including the compile.
