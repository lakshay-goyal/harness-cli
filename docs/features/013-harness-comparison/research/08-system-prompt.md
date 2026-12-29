# 08 - System prompt and role prompts

Topic: the chat system prompt, the role prompts in `internal/assets/profiles`, and the prompts built in Go. Compared with
Codex, OpenCode (Go) and Pi, and with `04-prompting` in the owner's vault.

Paths starting with `internal/`, `tests/` or `docs/` are in Forge. Other paths start with the clone's name.

## In short

- Forge's prompts are careful about data, invented values and closed lists of names. Two of its ideas (the task card, and
  a tool line made from the tools the model really has) are as good as or better than what the other harnesses do.
- The main bug is in the design phase. The task card shows the architect one list of requirement ids, and the check of
  the plan uses another list. A plan that serves every id on the card can be refused.
- In the chat, a task card with the old request is put before every message, so "every hour instead" arrives after
  "THE USER ASKED FOR ... every day at 9am".
- The Python builder is told to answer in a way that its schema and parser refuse.
- The role files for the architect and the builder describe files and tools that those calls no longer have, and the
  Python version is made by replacing exact sentences without checking that they were found.
- The chat prompt and tool list cost about 30.5 KB on every model call. Several rules in them are written two or three times.

Token numbers here are estimates (characters divided by 4). Byte and character counts are measured.

## How Forge works today

**The chat**

- The system prompt is one embedded file, `internal/assets/agent/system_prompt.md`: 166 lines, 14,696 bytes. A memory block
  is added once, when the session starts (`internal/services/agent/memory_service.go:127-138`).
- Measured with a probe test: the 23 tool definitions are 15,865 bytes as JSON. Prompt plus tools is about 30.5 KB, or
  roughly 7,600 tokens, on every model call before memory and conversation.
- By section: "How to work" 6,728 characters, "The pipeline" 2,739, "Memory" 1,736, "Credentials" 1,567, "Finding things"
  1,246, "Finishing" 354.
- Before each user message, `RunTurn` puts a task card (`internal/services/agent/agent_service.go:116-117`). The card is
  built by `taskCardFor` (`agent_service.go:435-460`). The summary call (`agent_context.go:199`) and the reflection call
  (`agent_reflection.go:102`) use the same function.
- There is one prompt for all models. It does not state the date, the operating system, the project folder, the model, or
  whether a person is present.

**The phases**

- Each role has a system prompt file in `internal/assets/profiles/` (7 files, 8,856 bytes in total, measured).
  A project can replace one with its own file.
- The user prompt is built in Go: task card, fixed rules, data blocks, and the task line again at the end
  (`internal/services/shared/task_card.go:46`, `:140`).
- Token limits per phase drop whole named blocks and log it (`internal/services/shared/prompt_limits.go`).

## How the others do it

| Question | Forge | Codex | OpenCode (Go) | Pi |
|---|---|---|---|---|
| Size of the base prompt | 14,696 bytes | 6,647 to 24,204 bytes, by model | one 14,449-byte source file holds two versions | a few lines plus one line per tool |
| Different text per model | no | yes | yes, two versions by provider | no, but it names the model |
| Where tool rules live | in the prompt and in the tool description | mostly the prompt | both | with the tool; the prompt is built from the chosen tools and repeated rules are removed |
| Date | only in one research prompt | separate message | in the prompt | none |
| Folder and system | no | separate message | in the prompt | folder only |
| Text before each user message | a card with the old request | only facts that changed | none | none |

**Codex**

- One prompt per model family: `codex/codex-rs/core/gpt_5_1_prompt.md` (24,204 bytes), `gpt_5_codex_prompt.md` (6,647 bytes).
- Facts about the environment and time are small typed messages, separate from the user's words:
  `codex/codex-rs/core/src/context/environment_context.rs` and `current_time_reminder.rs:12-55`.
- Codex once added a rule by replacing a heading in the prompt. Models without that heading never got the rule. The vault
  records it: `harness-learning/Failures/04-prompting/anchor-based-prompt-injection-silently-fails.md`.

**OpenCode (Go)**

- Picks the prompt by agent role and provider: `opencode/internal/llm/prompt/prompt.go:15-39`.
- Adds folder, git, platform, date and a file list: `opencode/internal/llm/prompt/coder.go:170-190`.

**Pi**

- Builds the rules from the tools that are switched on, and skips a rule it already has:
  `pi/packages/coding-agent/src/core/system-prompt.ts:101-139`.
- Every part is a named section, so an extension can replace one part without searching for text (`:141` onward).
- Leaves out the date on purpose: `harness-learning/Absences/no-date-in-prompt.md`.

## What Forge already does well

- `ResearchToolInstruction` writes the tool line from the tools the call really has, so a prompt never names a missing tool.
- Data blocks are escaped, and each phase prompt says that the data is not an instruction.
- The task is the first and the last line of a phase prompt, which helps small models with long prompts.
- When a prompt is too long, whole named blocks are dropped and logged. Nothing is cut in the middle.
- The limits stated in the chat prompt (same error twice, four errors in a row) match the code.
- Tests check important sentences of the chat prompt (`tests/internal/services/agent/agent_service_test.go:285-340`).

## Findings

### SP-1 - The architect sees different requirement ids from the ones Forge checks

- **Kind:** bug. **Impact:** high. **Effort:** S. **Confidence:** high for the mismatch, not measured with a live model.
- **Problem.** The first design call asks for a plan where each step names the requirements it serves, "such as R1". The
  card in that prompt numbers the goal as R1 and each interview answer as R2, R3 and so on. The check numbers the success
  criteria as R1, R2, R3. The prompt never explains the second numbering.
- **Evidence.**
  - Card: `internal/services/design/design_service.go:902` calls `BuildTaskCardForIntent`
    (`internal/services/shared/task_card.go:119`), which uses the goal and answers.
  - Check: `newPlanCoverageCheck` (`internal/services/design/design_plan.go:179`) uses `RequestRequirementsForIntent`
    (`task_card.go:91`), which uses the success criteria.
  - The rule given to the model: `contextPromptPlanLine` (`design_service.go:89`).
  - Probe 1, the test project with 3 criteria and no saved answers. The card lists only R1. A plan serving R1 was refused:
    `R2: missing from the plan`, `R3: missing from the plan`. The retry prompt still listed only R1. After two calls the
    phase failed with `the plan misses requirement R2 "no row is posted twice"`.
  - Probe 2, the same project with 5 answers. The card lists R1 to R6. A plan serving R1 to R6 by the card's meaning passed
    with "The plan covers 3 of 3 requirements", although its R2 meant the schedule and Forge's R2 means "no row is posted twice".
  - The builder prompts already use the right list (`internal/services/build/build_service_prompt.go:63`, `:144`).
- **Consequence.** A good plan can be refused, and the retry does not explain why. Design then costs more or stops. In the
  other direction, the person can see "covers 3 of 3" when the criteria were never matched. A model may avoid this by
  guessing from `success_criteria` in the intent data, so the live failure rate is unknown.
- **Fix.** In `designTaskCard`, build the card with `Requirements: shared.RequestRequirementsForIntent(run.inputs.Intent)`,
  as the builder does. The goal and the answers are still in the `intent` block. This also follows S09 step 2, where the
  R lines are the user's own requirements (`docs/features/012-harness-quality/specs/S09-focused-thinking.md:115-135`).
- **Files.** `internal/services/design/design_service.go`, `tests/internal/services/design/design_service_prompts_test.go`.
- **Test.** For an intent with 3 criteria and 5 answers, every id and text from `RequestRequirementsForIntent` is in the
  card of the first design prompt, and the card has no other R line.

### SP-2 - Every chat message arrives behind a card with the old request

- **Kind:** bug. **Impact:** medium. **Effort:** S. **Confidence:** high for the prompt text, medium for the effect on the model.
- **Problem.** With an intent on disk, each message is preceded by "THE USER ASKED FOR:", the original goal and all saved
  answers. The new message comes after it with no label. The answers have no slot names.
- **Evidence.**
  - `internal/services/agent/agent_service.go:116-117`, `:435-460`; `internal/services/shared/task_card.go:119-137` copies
    only `assumption.Value`.
  - Probe, goal plus 9 answers: "continue" (8 characters) became 706 characters. "every hour instead" became 716, after
    `R1 "Every morning at 9..."`, `R2 "every day at 9am"`, `R3 "approve_each"`, `R4 "none"`, `R5 "15"`, and `R8 "3"`.
  - "What does canary mean?" got the same card.
  - Without an intent, the message is in the prompt twice, once as R1 and once as itself.
  - The system prompt says the opposite: the person's newest answer wins over the goal ("How to work").
- **Consequence.** When a person changes their mind, the prompt shows the old value as what they asked for. A small model
  can follow the old value. A value like "15" has no meaning without its name. About 700 characters are added to each
  turn and stay in the conversation.
- **Fix.** Send the person's message unchanged. Remove the card from `RunTurn`. The agent already reads the intent with
  `show_intent` and the answers from `.forge/config.json`. This narrows how slice 11c of D116
  (`docs/features/012-harness-quality/decisions.md:120`) applied S09 step 2 to the chat. S09 asks for the card in "every
  phase prompt" and says "send only what this task needs", so add this as a new decision.
- **Files.** `internal/services/agent/agent_service.go`, `tests/internal/services/agent/agent_service_test.go`,
  `docs/features/012-harness-quality/decisions.md`.
- **Test.** With a saved intent for 9am, `RunTurn("every hour instead")` sends a last user message that is exactly that text.

### SP-3 - The summary and the end-of-session review can send the conversation twice

- **Kind:** cost. **Impact:** medium. **Effort:** S. **Confidence:** high.
- **Problem.** Before there is an intent, `taskCardFor` puts the text it receives in the card as R1. These two callers pass
  the whole conversation text, and then add it again as the body.
- **Evidence.**
  - `internal/services/agent/agent_context.go:199-200`, `internal/services/agent/agent_reflection.go:102-103`,
    `internal/services/agent/agent_service.go:455-459`.
  - Probe of `/compact` without an intent: the request was 30,633 characters and held the conversation twice.
- **Consequence.** The person pays about double for the input of that call. The summary runs when the conversation is
  already near the limit, so the doubled text can also make the call too long. With an intent, the card adds the old
  request to a task that is only about summarizing.
- **Fix.** Send only the conversation text in both calls. Their system prompts already explain the task. If the repeated
  task line is wanted, add that one line at the end, without a card.
- **Files.** `internal/services/agent/agent_context.go`, `internal/services/agent/agent_reflection.go`,
  `tests/internal/services/agent/agent_compaction_test.go`. Lines 226-227 of that test check the card's last line and must
  change with the behaviour.
- **Test.** Put a unique marker in one old message. The summary request and the reflection request each hold it once.

### SP-4 - The Python builder is told to give an answer that Forge refuses

- **Kind:** bug. **Impact:** medium. **Effort:** S. **Confidence:** high for the mismatch, not measured with a live model.
- **Problem.** The Python prompt says more than once to return `"unknown": "reason"` when a fact has no source. The Python
  answer has no such field. The same prompt also names two different result objects and contains one document twice.
- **Evidence.**
  - The instruction: `pythonBuilderRulesLine` (`internal/services/build/build_service_prompt.go:27`) and
    `ClosedValuesPromptLine` (`internal/services/shared/answer_sources.go:142`).
  - The refusal: `internal/assets/schemas/python_body.schema.json` allows no extra fields, and `ParsePythonBodyOutput`
    (`internal/services/build/framework_export_service_guards.go:44`) rejects unknown fields.
  - TypeScript handles the same answer correctly and ends with `ErrBuilderUnknown` (`internal/services/build/build_service.go:520-526`).
  - The card says to return "the node_body object", and the body says "Return only the python_body JSON object"
    (`build_service_prompt.go:140`, `:95`).
  - `assets.PythonNodeContextAPI` (1,155 bytes) is written as `python_context_api` and again as `allowed_imports`.
    Measured: two copies for python, crewai and langgraph.
  - The same escape line is used for the design fill call (`design_service.go:1575-1577`) and the interview questions
    (`internal/services/intake/intake_service.go:1109`). `variant_proposal.schema.json` and `intake_questions.schema.json`
    have no `unknown` field.
- **Consequence.** An honest "I do not know" becomes "invalid answer" after a paid retry, and the person never sees the
  reason. Where the provider enforces the schema, the model cannot use the escape at all and is pushed to invent a value.
  This affects three of the six frameworks.
- **Fix.** Give Python the same `unknown` field as `node_body.schema.json` and the same handling as TypeScript. Make the
  return line name `python_body`. Write the context document once. For the design fill and interview calls, use a line
  that lists the names without the escape sentence.
- **Files.** `internal/assets/schemas/python_body.schema.json`, `internal/models/buildmodels` (the `PythonBodyOutput` struct),
  `internal/services/build/framework_export_service_guards.go`, `internal/services/build/python_build_strategy.go`,
  `internal/services/build/build_service_prompt.go`, `internal/services/shared/answer_sources.go`,
  `internal/services/design/design_service.go`, `internal/services/intake/intake_service.go`.
- **Test.** A scripted Python builder that answers `unknown` twice ends with `ErrBuilderUnknown` and its reason. A table test
  checks that each prompt that mentions `"unknown"` is sent with a schema that has the field.

### SP-5 - The architect and builder role files describe a job these calls no longer do

- **Kind:** reliability. **Impact:** medium. **Effort:** S. **Confidence:** high for the text, medium for the effect.
- **Problem.** Design and new-step build calls have no tools and return JSON. Their system prompts still tell the model to
  read files and write files. For Python, Forge repairs the text by replacing two exact sentences and never checks that
  they were found.
- **Evidence.**
  - `internal/assets/profiles/architect.md`: "Write the design as `.forge/spec.yaml`" and "You may read files in the
    project". The user prompt says "Do not write any file" (`internal/services/design/design_service.go:85`).
    The probe showed an empty tool list.
  - The same line says "Read the intent and research below", but the first prompt has only the `intent` and `blocks` data
    (`design_service.go:837`).
  - `internal/assets/profiles/builder.md`: "Each body lives in `src/nodes/<node>/body.ts`". The n8n call gets this text
    unchanged, while its user prompt asks for n8n settings.
  - `pythonBuilderSystemPrompt` (`internal/services/build/python_build_strategy.go:278`): two `strings.ReplaceAll` calls and no
    check. No test names the function or the replaced sentences.
  - S07 asks that "the builder prompt of each framework names one language only"
    (`docs/features/012-harness-quality/specs/S07-help-small-models-succeed.md:227`).
- **Consequence.** The model gets two opposite orders in one call. If somebody rewords `builder.md`, or a project uses its
  own builder file, Python builds silently get TypeScript paths again. Codex shipped this same kind of failure.
- **Fix.** Make both files say only what is true for every call: the role, the quality rules and the safety rules. Replace
  the file and tool lines with "Return only the JSON the task asks for. Forge writes the files." The user prompt already
  names the language and the return form. Then delete `pythonBuilderSystemPrompt`. Remove "and research" from the first
  design line. A repair of an existing body may still read files, so its paths belong in
  the repair's own prompt.
- **Files.** `internal/assets/profiles/architect.md`, `internal/assets/profiles/builder.md`,
  `internal/services/build/python_build_strategy.go`, `internal/services/design/design_service.go`,
  `internal/services/verify/fix_loop_service.go`.
- **Test.** For each of the six frameworks, build the full request (system prompt and user prompt) and check that the
  python, crewai, langgraph and n8n ones do not contain `body.ts`. For the first design call, check that the request does not tell the model to write or
  read files.

### SP-6 - The chat prompt repeats rules and ends in a step the person cannot take

- **Kind:** ux. **Impact:** low. **Effort:** S. **Confidence:** high for the text.
- **Problem.** The prompt has leftovers and repeated rules, and it tells the agent to finish by saying that the workflow is
  "ready to deploy", without saying that the chat cannot deploy.
- **Evidence.** All in `internal/assets/agent/system_prompt.md` unless another file is named.
  - "Finishing" says the workflow "is ready to deploy. You never deploy it yourself." No user command deploys
    (`docs/features/007-forge-agent-session/README.md`, "Limits"). D155 says that messages must say when the chat cannot do
    something and what the person can do (`docs/features/012-harness-quality/decisions.md:159`).
  - "Credentials" has a loose sentence in code marks, "Forge uses this key for its own work ...", which repeats the bullet above it.
  - "Your OpenRouter key is already saved." is there 3 times (lines 24, 143, 154). "Never tell the user to edit spec.yaml"
    is there twice (lines 16, 96).
  - The rules for `change_answers`, the fixed framework, "built, not run", saving memory and writing questions are in the
    prompt and again in the tool descriptions (`internal/services/agent/agent_tools.go:73`, `:83`, `:90`).
  - `forget_answers` is described like a tool. It is an argument of `start_project`.
- **Consequence.** At the end of a successful run the person is told to do something and not how, or whether, they can. The
  repeated rules are paid for on every call, and each change has to be made in two places. One example of such drift is
  already there: the prompt says answers are also in `answers.json`, while the tool
  description calls that file old and the code no longer writes it (`internal/repositories/intakerepositories/saved_answers_repository.go:30`).
- **Fix.** Say what is true at the end: the product folder, how to run it, and that deploying from the chat is not possible
  yet. Delete the loose sentence and the repeats. Keep each tool rule in the tool's description, and keep in the prompt only
  the order of phases and rules that cover several tools. Pi works this way.
- **Files.** `internal/assets/agent/system_prompt.md`, `internal/services/agent/agent_tools.go`,
  `tests/internal/services/agent/agent_service_test.go`.
- **Test.** The prompt says that deploying is not available from the chat. The key sentence and the `spec.yaml` sentence are
  each there once. A size test fails above a chosen limit, so growth is a decision. Existing sentence tests must check the
  place where the rule now lives, not be removed.

## Does not apply

- **A prompt per model family.** Codex and OpenCode do this. Forge accepts any OpenRouter model, so a set of prompts would
  be hard to test. No Forge measurement shows that it is needed.
- **Building the prompt from the chosen tools, as Pi does.** Forge's chat always has the same 23 tools.
- **Replaceable prompt sections for extensions.** Forge has no extensions.
- **A full environment block.** The chat agent has no shell, so the operating system and git state would not help it.

## Open questions

- **How often does SP-1 happen with a real model?** Count `the plan misses requirement` in saved design runs, or run the
  benchmark before and after the fix. No paid model was called for this report.
- **Does the missing date cause errors?** The facet research prompt says "Today is ..."
  (`internal/services/research/research_facet_service.go:568`). The focused research prompt and the chat do not. A person who
  says "start next Monday" depends on it. Pi leaves the date out to protect its prompt cache, so a date belongs in a late
  message and not in the system prompt.
- **Should `judge.md`, `verifier.md` and `spec_reviewer.md` stay?** No code sends them as a system prompt. The judge uses a
  constant (`internal/adapters/judgeadapters/core_judge_adapter.go`), so a project's own version of these files has no effect.
  The S18 spec records this for the judge as question Q05.
- **Is the `FORGE.md` index useful in a first session?** The prompt points to it "in your memory below", but it is read only
  when the session starts. In a new project it is missing until the next session.
- **`forge -p` without a person.** The prompt tells the agent to stop and ask the person to type "continue". One-shot runs
  have no next message. This was not tested.
- **`repair_spec`.** Its description says "step-5 patch operations" and "L0-17", which the model cannot know. Report 04
  covers this as TD-5, so it is not counted here.

## Checks

- Ran: three small probe tests, kept outside the repo and added with Go's `-overlay` option. They measured prompt sizes, the
  chat card, the `/compact` request, the builder prompts and the design plan check. All three ran to the end.
- Not run: `make verify`, the e2e tests, any paid model call.
