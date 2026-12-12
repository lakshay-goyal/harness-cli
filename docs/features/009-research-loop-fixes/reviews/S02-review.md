# S02 review · The agent stops after the same tool fails twice

Built in place, no branch and no commit (D1734). One review round: the `code-reviewer` persona ran as a general-purpose
agent on the S02 files only (`agent_service.go`, `agent_service_guards.go`, `agent_service_test.go`, `system_prompt.md`).
The lead fixed the findings directly; the `code-fixer` agent was not launched, because the fixes were small and the
human is waiting.

## Findings
| id | severity | file:line | rule | failure scenario | fix | owner | status |
|----|----------|-----------|------|------------------|-----|-------|--------|
| F01 | minor | internal/services/agent/agent_service_test.go (T03) | testing; spec §4 exact string | T03 checked only the start of the refusal text, so a typo in "explain both failures to the person and wait for their reply" would pass | T03 now compares results 3 and 4 with the full refusal string | fixer → lead | fixed |
| F02 | nit | internal/services/agent/agent_service_test.go (T04) | testing | indexing the last result panics when a row adds no tool message; row E02 assumed `ask_user` succeeded | T04 checks one result per scripted call, that every result is a known one, and that row E02's second result is the answer `work` | fixer → lead | fixed |
| F03 | nit | internal/services/agent/agent_service.go (repeatedFailureToolResult) | named constants | the text says "twice" apart from `maxConsecutiveToolFailures` | kept: the text is word for word spec §4; change both together if the limit ever changes | human | open (spec wording) |
| F04 | nit | internal/assets/agent/system_prompt.md:35 | consistency | one bullet line is ~170 characters, the others wrap at ~115 | kept: word for word the spec §4 text; the model sees the same words | human | open (spec wording) |

The reviewer reasoned each new test against the code with the change taken out: removing the guard fails T03/T04;
counting a refused call fails T03 (`failures=3`); no reset on success fails T04 row E03; a map per model call fails
T03 and T04 row E06; a map kept across turns fails T05; a wrong log level or no `ToolStarted` on a refusal fails T03.
Edge-case notes for the human (manifest X11, X12): the new "Never re-run a step … unless the person asks" bullet sits
beside "Calling `start_project` again reuses those answers" and `change_answers`; a stated change counts as the person
asking, and spec §8 kept every other prompt section unchanged.

## Checks (lead's run after the fixes)
- go build ./...: passed
- go vet ./...: passed
- make fmt-check: passed
- go test ./... : passed (before the review fixes); go test ./internal/services/agent/... ./internal/assets/...: passed after them
- go test -race ./internal/services/agent/...: passed
- make lint: passed (0 issues)
- Coverage (reviewer): runToolCalls, runOneToolCall, guardToolMayRunAgain and RunTurn at 100%; package 64.9%
- e2e: none added by S02 (the agent loop regression is S03 T13); not run here
- make verify: not run (by instruction: S03 follows, the human runs a full verify)
- Hash check of the S01 and feature-008 files: unchanged

## Verdict
ready: 0 blockers and 0 majors open. F03 and F04 are nits fixed by the spec wording. In place, no merge (D1734).
