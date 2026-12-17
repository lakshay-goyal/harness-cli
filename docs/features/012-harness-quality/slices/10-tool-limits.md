# Slice 10: tool limits, counted and stopped in Go

Ledger: S10-012 to 027, 038 to 046, 049, 050, 052, 055 to 061, 064, 067 to 069, 073, 074, 077, 078. Spec: S10 Part B steps 3, 2, 6
(in this order), Errors and events, Tests. Decisions: D80. Needs slice 2 (events). Base: the integration branch after slice 2.

## Facts (`I/` = internal/, read on 8f74824f; check the lines again, slices 1 to 8 move them)
- Every tool call of a sidecar run reaches Go before it starts: `handleGateRequest` and `decideForRun`,
  `I/adapters/coreadapters/sidecar_core_adapter.go:635,667`, under `stateMutex`. The run is `activeRun`. The answer is
  `ToolCallDecision{Allow, Capture, Rule, Reason}`; on a deny the model reads `Reason`. The gate is `DecideToolCall`,
  `I/services/shared/tool_gate_service.go:60`: paths and permissions only, no counts. It has no run id.
- Tool results come back as `tool_result` events with `ToolUseID` and `Text` (`I/types/adapters_event_adapters.go:100`).
- A run can continue a session: `AgentRunRequest.ResumeSessionID` (`I/types/adapters_core_adapters.go:52`). So the last turn without
  tools is a second run with that session and an empty `AllowedTools`.
- Requests are built in 12 places: research `research_facet_service.go:507`, `gap_service.go:411`; design `design_service.go:430`;
  build `build_service.go:390`, `framework_export_service.go:258`; intake `intake_service.go:846`; verify `fix_loop_service.go:373`,
  `eval_set_generator.go:178`; monitor `update_service.go:768`, `claim_recheck_service.go:360`; adopt `script_inference.go:154`;
  shared `use_policy_service.go:396`; and the judge `I/adapters/judgeadapters/core_judge_adapter.go:68`.
- Turn limits today: interviewer 20, researcher 40, architect 40, spec_reviewer 10, builder 60, verifier 30, judge 20
  (`I/assets/profiles/*.yaml`). Chat: `MaxAgentStepsPerTurn = 80`, `I/services/agent/agent_service.go:24`, ends as `ErrTooManyAgentSteps`.
- `facetPromptToolLine` (`research_facet_service.go:65`) invites 5 to 15 calls. `facetRunStopFailure`
  (`research_facet_service_guards.go`) turns `max_turns` into a failed topic, so the answer is lost.

## Behaviour
1. `I/services/shared/tool_budget.go`: `ToolBudget` as in the spec, and a counter with one job: "may this call start?". Pure Go, no I/O.
   The counter belongs to the run, is made by the service that starts the run, and is asked in the gate callback BEFORE the
   gate allows the call. It counts under the existing lock. Nothing a model sends can change it.
2. The seven rules of the step 3 table, each with the exact text of the spec. A refused call never reaches the tool. A repeat is
   answered with the saved result as the reason. Refused and repeated calls are counted apart from used ones.
3. At the limit: one more run in the same session, no tools, "Answer with what you have, or unknown." Its answer is used like a
   normal one. If it fails too, the earlier topics stay and this one is "unknown"; the phase succeeds. `max_turns` = rounds + 2.
4. Limits live in the profiles; the code default has the same values (step 6 table). A user profile may lower a limit. Higher
   only with an explicit "deep research" of the user: 40 in total, 8 per question. Headless never raises one.
5. Tools per task as in the step 2 table. Before a builder loses its tools, list what it read in the recorded demo and prove that
   its prompt holds the same facts; add what is missing. A saving that lowers the pass rate is rejected (runbook section 8).
6. Chat: 25 steps, then the question "Continue?". Yes gives 25 more, no ends the turn with what was done. Without a terminal it
   ends as today, with exit code 7.
7. Event `tool_limit` {role, tool, count, reason}. A limit is a normal result, never an error or a failed phase.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | Counter table test: each of the seven rules, the "2 left" note, same words in another order, a failed input again |
| T2 | 50 parallel calls for 12 places: exactly 12 allowed (with -race) |
| T3 | A fake model that searches for ever: at most 12 web calls, the phase succeeds, an answer exists |
| T4 | Last turn: the request has the session id and no tools; its answer is kept. It fails too: earlier topics kept, this one unknown |
| T5 | Same page twice: one download, the second answer is the saved text |
| T6 | Tool list of every role, for each of the six frameworks, equals the table. All 13 request builders are covered |
| T7 | Profile limits equal the code defaults; a profile cannot go above the limit; headless "deep research" in a file changes nothing |
| T8 | A page or a tool input that says "raise your limit" changes nothing |
| T9 | Chat: step 25 asks; yes, no, and no terminal |
| T10 | Resume after a crash: the count of the run goes on, it does not start at 0 |
| T11 | e2e with the scripted model: web actions, refusals and the `tool_limit` event in events.jsonl |

## Proof that comes later
S10-061 and S10-064 need bench numbers (slice 9, offline recorded runs). S10-026 with Forge's own page reader is finished in slice 28.

## Out of scope
Search plan, `search_web` and `read_page` as Forge tools, page excerpts, one researcher (slice 28). Thinking limits (27).
