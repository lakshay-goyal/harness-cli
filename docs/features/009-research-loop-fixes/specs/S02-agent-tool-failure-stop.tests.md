# S02 · Test manifest (feature-tdd)

Written by `feature-tdd` on 2026-12-13, in place (D1734). Red state recorded before any production change.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R17 | TestSystemPromptForbidsRerunningAStepThatHasResults | internal/services/agent/agent_service_test.go | red: assertion, the four new phrases are missing and "calling an earlier phase again" is still there |
| T02 | R18 | TestSystemPromptSaysToStopAfterTheSameToolFailsTwice | internal/services/agent/agent_service_test.go | red: assertion, the stop sentence is missing |
| T03 | R18 | TestRunTurnRefusesAToolThatFailedTwiceInARow | internal/services/agent/agent_service_test.go | red: assertion, results 3-4 are `error:` (the handler ran) and no refusal log line; also asserts 4 start-then-finish pairs in order (X06) |
| T04 | R18 | TestRunTurnCountsFailuresPerToolUntilASuccess | internal/services/agent/agent_service_test.go | red: assertion in rows E02, E06, E07 and the new row X05 (bad arguments twice, then good arguments: refused); row E03 (success resets) green now: regression guard of today's behaviour (nothing is refused today) |
| T05 | R18 | TestRunTurnStartsEachTurnWithNoToolFailures | internal/services/agent/agent_service_test.go | green now: regression guard (nothing is refused today); must stay green once refusals exist |
| T06 | R18 | TestRunTurnCancelledMidTurnAnswersEveryToolCallAndReportsCancelled (existing) | internal/services/agent/agent_service_test.go | green now: unchanged regression guard (E08, X03) |
| T07 | R18 | TestRunTurnStopsAtTheStepLimit (existing) | internal/services/agent/agent_service_test.go | green now: unchanged regression guard (refusals still return a result, the loop reaches the step limit) |

## Edge cases from edge-case-finder (X01–X13) folded into the plan

| id | edge case | decision |
|---|---|---|
| X01 | `encodeToolOutput` failure returns `error: …` text with `IsError` false (agent_toolbox.go:164) | out of scope: the count follows `IsError` only (D1737); `agent_toolbox.go` is outside S02's Owns; every tool output is plain structs that always encode |
| X02 | a soft "no" (sign_intent not signed) is not an error | covered by D1737: the count follows `IsError` only, a non-error result resets it |
| X03 | Esc between calls of one answer when the next call would be refused | covered by T06: the context check stays in `runToolCalls` before `runOneToolCall` (spec §5 #2), so an interrupted call never reaches the refusal |
| X04 | Esc while a handler runs: its error is counted | out of scope: the turn ends and the map is dropped (D03) |
| X05 | bad JSON arguments count as a failure of that tool | new row in T04 ("bad arguments count as failures …"), per D02 count by name |
| X06 | order of observer events of a refused call | T03 tightened: asserts the exact start-then-finish pairs |
| X07 | `-p` cuts the refusal text at ~120 chars | out of scope: display only, the model gets the full text |
| X08 | a model that ignores refusals still spends model calls up to the step limit | out of scope (spec §8, D1717) |
| X09 | tool names differing by case | covered by E07: names are used raw; each spelling is its own unknown tool |
| X10 | empty tool name | out of scope: same path as E07 |
| X11 | "Never re-run a step … unless the person asks" vs `start_project` + `change_answers` | out of scope for tests: a stated change is the person asking; the spec text is fixed (feature-spec owns it); noted for review |
| X12 | near-duplicate "never repeat one that already passed unless the person asks" (system_prompt.md:24-25) | out of scope (spec §8: no other prompt section) |
| X13 | backticks in T01 phrases | handled: T01 uses interpreted string literals |

Edge-case-finder was run as a general-purpose agent with the `.claude/agents/edge-case-finder.md` persona; the tests were written by the lead with the test-writer persona (agent not launched, speed, as in S01). `check_changed_paths.sh` is not usable in place (no branch); only `internal/services/agent/agent_service_test.go` changed in this stage (hash snapshot).
