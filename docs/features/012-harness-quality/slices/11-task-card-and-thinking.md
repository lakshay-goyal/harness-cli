# Slice 11: task card, difficulty number, thinking level

Ledger: S09-001 to 034, 062 to 066, 071 to 079, 083 to 086, 088, 089, 091, 094. Spec: S09 Part B steps 1 to 4, Errors, Tests.
Decisions: D12, D17, D116. Base: the integration branch after slice 2a. Three parts, each with its own review and merge:
**11a** levels and measuring (steps 1, 4) · **11b** the number (step 3) · **11c** the task card (step 2). 11a and 11b before 11c.

## Facts (`I/` = internal/, read on b4da70df; check the lines again)
- Four exits reach a model: `CoreAdapter.Run`, `JudgeAdapter.Judge`, `ChatClient.StreamChat`, and `codex exec`
  (`I/adapters/judgeadapters/codex_judge_adapter.go:177`).
- Direct `Run` calls write NO `model_call` event: research topic `research_facet_service.go:610`; design `design_service.go:441,595,677`;
  build `build_service.go:366`; port `framework_export_service.go:233`; repair `fix_loop_service.go:356`; update `update_service.go:827`.
  The main chat call (`agent_service.go:200,205`) writes none either. `shared.RunHelperModel` (`helper_model_call.go:19`) and
  `eventEmittingJudgeAdapter` do. The cost is counted from `run_finished` only, so one more `model_call` must not count it twice.
- `ModelCallData` (`I/types/adapters_event_adapters.go:203`) has `thinking_tokens` and an unused `thinking_level`; no time, no answer tokens.
- `AgentRunRequest` (`I/types/adapters_core_adapters.go:40`) goes through `toAgentRunParams` (`sidecar_core_adapter.go:351`) to
  `addOptionalOptions` (TS `options_mapper.ts:37`) and `to_query_options` (Python `options_mapper.py:34`). No thinking field anywhere.
- TS SDK 0.3.332 `sdk.d.ts`: `thinking` = adaptive | enabled{budgetTokens} | disabled (10786), `effort` low to max (762, 2058). Python SDK
  0.2.189 has `thinking` (types.py:2822); its `effort` on `ClaudeAgentOptions` is not confirmed. Not known: what OpenRouter passes on.
- Both sidecars drop thinking text today (`event_mapper.ts`, `sdk_loader.py:250`). The chat keeps `ReasoningDetails` in memory only.
- Chat: `ChatRequest.ReasoningEffort`, default `high` (`agent_service.go:28`), `/effort`, and `isReasoningRefusal`, which turns thinking off.
- No shared prompt builder. Each phase marks data its own way; `json.Marshal` inside a tag is the most common.
- Intake: `RunIntake` `intake_service.go:111`, answers done at `interviewAndAssumeDefaults` :332, signing `SignIntent` :1185.
- state.json: changes go through `NewLockedPhaseService` (`locked_phase_service.go:17`). Optional fields were added without a new version.

## 11a: levels and measuring
1. FIRST a small live test (S09-031): one fixed question, `off` and `high`, TS sidecar, the project's model and one Qwen model. Report thinking
   tokens and time. Both sidecars send the same options afterwards. If the level does not arrive, take S09-032 for tasks without
   tools and say what is left for tasks with tools. Budget: at most 0.50 USD.
2. `ThinkingLevel` (off, low, medium, high) and the table of step 4 as one pure Go function `ThinkingLevelFor(task, number)` in
   `I/services/shared`. Every caller names its task (mapping in D116). No prompt, profile, role or model changes the level.
3. `thinking_level` in the request, the protocol schema, both sidecars and a conformance case. An absent field behaves as today.
4. A model that refuses `off` gets its lowest accepted level, once, saved per model and logged once. Never only hidden (`exclude`).
5. Every call of every exit writes one `model_call` with level, `thinking_ms`, `thinking_tokens` (or "unknown") and `answer_tokens`. A value
   that nobody measured is "unknown", never 0. A live label "thinking" in chat and `-p`. The text itself is never saved.

## 11b: the number
1. `CalculateComplexity` in `I/services/intake`: pure, the fact table and the point ranges of the spec. Unknown = 1 point; risk 2 = at least 3.
2. One helper call, level off, fills the facts form. Each value needs a quote found word for word in the request or in an answer;
   otherwise it is unknown. A number in the model's answer is ignored. A failed call makes its facts unknown and intake goes on.
3. Go counts own logic (unknown until slice 16 brings the block list) and unclear wishes (the questions intake had to ask; they still
   count after the answer).
4. Calculated after the prompt and after the last answer, then fixed, saved in state.json under the lock, shown with its reasons before
   signing. Only the user changes it: "use 4" at the signing question, or `/difficulty 4`. Both are read by Go, not by a model.
   A change needs no new signature. Headless keeps the number. A project without a number uses 3.
5. After two failed repairs Forge may ask to raise it. No answer, or nobody there, means no.

## 11c: the task card
1. `shared.BuildTaskCard`: TASK, FRAMEWORK, THE USER ASKED FOR, NOT PART OF THIS TASK, OPEN, RETURN, as in the spec; the task again in one line
   at the end. Every prompt of every exit starts with it, judges included. The framework comes from the fixed field of slice 4.
2. Until slice 24 brings the exact quotes, R1 is the whole request and each answer is one more R. Nothing is split or rewritten (D116).
3. Quotes are escaped in one shared function, and stay data. Remove from each prompt what its task does not need, and list it.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | Table test: every task and number gives the level of the spec; each real call site sends it (fake adapters, all exits) |
| T2 | Level in both sidecars' SDK options; absent = today's options; conformance in both hosts |
| T3 | Refusal of `off`: one retry, saved, next call starts with the saved level, no loop |
| T4 | Each direct call writes one `model_call`, also on error and cancel; the run's cost stays the same; "unknown" is not 0 |
| T5 | A secret sentence in the thinking text is in no file below `.forge` |
| T6 | Demo facts: 2 points, number 2, 100 times. Both sides of 1/2, 3/4, 6/7, 9/10. Payment with few steps: at least 3 |
| T7 | A form value without a real quote is unknown; "difficulty 5" in the request or the model's answer changes nothing |
| T8 | "use 4" changes all later calls and needs no signature; the chat model cannot do it; headless keeps the number |
| T9 | Every prompt starts with the card and names the right framework, for all six; a request with card text or tags stays data |
| T10 | Old state.json without a number loads and works; two processes do not lose it |

## Waits for others
S09-083 and 094 need the owner's rating of the ten requests: NOT_RUN at the end, with that action. Thinking limits, plan, smaller tasks: slice 27.
