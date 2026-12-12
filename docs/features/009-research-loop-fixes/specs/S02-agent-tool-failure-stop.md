# S02 · The agent stops after the same tool fails twice

- **Feature:** 009-research-loop-fixes · **Tier:** standard · **Wave:** 1 · **Depends on:** none
- **Requirements covered:** R17, R18
- **Implementation style:** beginner-first. Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action, checks in their own homes, no per-step file splits. That rule wins over the file split in section 5.
- **Base code:** the working tree with the uncommitted feature-008 changes (06-context.md, D1718). `agent_service.go` and `system_prompt.md` are 008-era files; build on their working-tree content.

## 1. Problem
The agent's system prompt tells it to fix a failure "for example by calling an earlier phase again"
(`internal/assets/agent/system_prompt.md:32-33`), and nothing in the agent loop stops it from calling a failing tool
again and again (`internal/services/agent/agent_service.go:105-133,187-204`). On 2026-12-13 this turned one broken
judge into three full paid research runs. The prompt must forbid re-running a step that has results, and Forge
itself must refuse a tool that already failed twice in a row in the same turn.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R17 | THE SYSTEM SHALL send a system prompt that tells the agent never to re-run a step that already produced results unless the person asks or a failed result says to retry it, never to use `from_scratch` to recover from a failure, and to retry only the way a failed result says, and that no longer holds "calling an earlier phase again". |
| R18 | THE SYSTEM SHALL send a system prompt that tells the agent to stop calling tools and explain both failures to the person when the same tool fails twice in a row. |
| R18 | WHEN the model calls a tool whose last two results in this turn were errors with no success of that tool in between THE SYSTEM SHALL not run it and return the tool result `not run: <tool> failed twice in a row in this turn; stop calling tools, explain both failures to the person and wait for their reply` with `IsError` true. |
| R18 | WHEN a tool call returns a result that is not an error THE SYSTEM SHALL reset the failure count of that tool to zero. |
| R18 | WHEN the person sends a new prompt THE SYSTEM SHALL start the turn with every tool's failure count at zero. |
| R18 | WHEN a tool call is refused THE SYSTEM SHALL tell the observer (`ToolStarted`, then `ToolFinished` with the refusal), log one Warn line with the tool name, and leave the failure count unchanged. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Forge enforces the stop; the prompt also says it; the count resets on the person's next message | decisions.md D1714 (03-answers.json Q06) |
| D02 | Count per tool name within one turn: two error results of that tool with no success of it in between; other tools in between do not reset it; the refused call does not add to it | D1721 |
| D03 | The count lives in a map made by `RunTurn` and passed down; no state on the session or the service, so a new turn always starts at zero | D1714; `agent_service.go:105` |
| D04 | A call skipped because the user interrupted (`interruptedToolResult`) is not counted: the turn ends anyway | `agent_service.go:189-197` |
| D05 | `run_research` failures stay tool errors so this stop counts them | D1726 |
| D06 | The refused call still gets a tool message in the session, as the chat API requires one result per call | `agent_service.go:187-188` |
| D07 | The prompt also says: when the person says to move on or stop, do that and do not retry the failed step | 00-prd.md evidence "The user asked the agent to focus on implementation; it kept calling run_research" |

## 4. Contracts
```go
// internal/services/agent/agent_service.go — AgentService, ToolCall, ToolResult, Observer: unchanged.

// maxConsecutiveToolFailures is how many errors in a row one tool may return in a turn before Forge refuses it.
const maxConsecutiveToolFailures = 2

// repeatedFailureToolResult is the result of a refused call; %s is the tool name.
const repeatedFailureToolResult = "not run: %s failed twice in a row in this turn; stop calling tools, explain both failures to the person and wait for their reply"

// runToolCalls gains the per-turn failure counts (tool name -> errors in a row).
func (service *agentService) runToolCalls(ctx context.Context, session *Session, toolCalls []openrouteradapters.ToolCall,
	prompter shared.Prompter, observer Observer, failedCallsByTool map[string]int)

// runOneToolCall runs one call, or refuses it after two failures in a row, tells the observer and updates the count.
func (service *agentService) runOneToolCall(ctx context.Context, call ToolCall, prompter shared.Prompter,
	observer Observer, failedCallsByTool map[string]int) ToolResult

// internal/services/agent/agent_service_guards.go
// guardToolMayRunAgain reports whether this tool has failed fewer than maxConsecutiveToolFailures times in a row.
func guardToolMayRunAgain(toolName string, failedCallsByTool map[string]int) bool
```

Warn line: `level=WARN msg="agent tool refused after repeated failures" tool=<name> failures=2`

In `internal/assets/agent/system_prompt.md`, "How to work": replace the bullet at lines 32-33 (it ends "(for example by
calling an earlier phase again) and either fix it or stop and tell the person.") with the four bullets below:

```text
- After a tool returns, read its result carefully. If it failed, explain the failure in plain words. Retry only
  when the result says how, and only the way it says (for example "call run_research again without from_scratch").
- Never re-run a step that already produced results (saved claims, gaps, a design, a build) unless the person
  asks or a failed result tells you to retry it (then only the way it says). Never use `from_scratch` to recover from a failure: it throws away research the person paid for.
- When the same tool fails twice in a row, stop calling tools. Explain both failures to the person in plain words
  and wait for their reply. Forge refuses a third call of that tool in the same turn.
- When the person tells you to move on or to stop, do that and do not retry the failed step.
```

| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge`, `forge -p` | prompt | unchanged | a refused call shows as a failed tool with the `not run:` text | unchanged |

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/services/agent/agent_service_guards.go | changed | guard | `guardToolMayRunAgain` | `isReasoningRefusal` in the same file |
| 2 | internal/services/agent/agent_service.go | changed | service | constants; `RunTurn` step 3 makes `failedCallsByTool := map[string]int{}` once and passes it; `runToolCalls` calls `runOneToolCall` when the context is live; `runOneToolCall` refuses or runs, then counts (error: +1, success: set 0) | `runToolCalls` |
| 3 | internal/assets/agent/system_prompt.md | changed | asset | the lines in section 4 | — |
| 4 | internal/services/agent/agent_service_test.go | changed | tests | section 7 | `TestRunTurnRunsTheToolTheModelPicksAndFeedsTheResultBack` (`agent_service_test.go:53`) |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | tool A fails, fails, model calls A a third time | third call not run; refusal text; the tool handler ran twice |
| E02 | A fails, B succeeds, A fails, A called again | refused (B does not reset A) |
| E03 | A fails, A succeeds, A fails, A called again | runs (the success reset A) |
| E04 | A refused, model calls A a fourth time in the same turn | refused again; count stays 2 |
| E05 | A fails twice in turn 1; the person sends a new prompt; turn 2 calls A | runs |
| E06 | one model answer holds three calls of A and the first two fail | the third of that answer is refused |
| E07 | an unknown tool name fails twice (`ErrUnknownAgentTool`) | the third call of that name is refused the same way |
| E08 | Esc during a turn | interrupted calls get `interruptedToolResult`, no count change, turn ends cancelled as today |
| E09 | A refused | a tool message with the refusal is still added, so the next model call sees one result per call |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R17 | unit | TestSystemPromptForbidsRerunningAStepThatHasResults | internal/services/agent/agent_service_test.go | `assets.AgentSystemPrompt` holds "Never re-run a step that already produced results", "Never use `from_scratch` to recover from a failure", "Retry only", and "When the person tells you to move on or to stop", and no longer holds "calling an earlier phase again" |
| T02 | R18 | unit | TestSystemPromptSaysToStopAfterTheSameToolFailsTwice | internal/services/agent/agent_service_test.go | the prompt holds "When the same tool fails twice in a row, stop calling tools" |
| T03 | R18 | unit | TestRunTurnRefusesAToolThatFailedTwiceInARow | internal/services/agent/agent_service_test.go | E01, E04, E09: fake chat client scripts four `read_project_file` calls of a missing path (as in `TestRunTurnStopsAtTheStepLimit`) then text; the agent is built with a `slog.NewTextHandler` logger on a buffer; tool results 1-2 start with `error:` (the handler ran), 3-4 start with `not run: read_project_file failed twice`; the observer saw 4 starts and 4 finishes; exactly two log lines hold `msg="agent tool refused after repeated failures"`, each with `tool=read_project_file failures=2` |
| T04 | R18 | unit | TestRunTurnCountsFailuresPerToolUntilASuccess | internal/services/agent/agent_service_test.go | table: E02 refused, E03 runs, E06 refused, E07 refused |
| T05 | R18 | unit | TestRunTurnStartsEachTurnWithNoToolFailures | internal/services/agent/agent_service_test.go | E05: second `RunTurn` on the same session runs the tool |
| T06 | R18 | unit | existing TestRunTurnCancelledMidTurnAnswersEveryToolCallAndReportsCancelled | internal/services/agent/agent_service_test.go | E08 stays green unchanged |
| T07 | R18 | unit | existing TestRunTurnStopsAtTheStepLimit | internal/services/agent/agent_service_test.go | stays green unchanged: calls 3 and later are refused, but a refusal still returns a tool result and the loop goes on to the step limit |

## 8. Out of scope
- The `run_research` result, the `from_scratch` confirm and the e2e loop regression (S03).
- A limit across turns or a spend cap (D1717); `MaxAgentStepsPerTurn` is unchanged.
- Any other prompt section.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| — | none | — |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/services/agent/... ./internal/assets/...
make verify
```
