# S03 review · An honest `run_research` result and a confirmed `from_scratch`

Built in place, no branch and no commit (D1734). One review round: the `code-reviewer` persona ran as a general-purpose
agent on the S03 files only (`agent_tools.go`, `agent_errors.go`, `agent_errors_test.go`, `agent_research_test.go`,
`tests/e2e/research_loop_e2e_test.go`). The lead fixed the findings directly; the `code-fixer` agent was not launched,
because the fixes were small and the human is waiting.

## Findings
| id | severity | file:line | rule | failure scenario | fix | owner | status |
|----|----------|-----------|------|------------------|-----|-------|--------|
| F01 | major | internal/services/agent/agent_tools.go (confirmResearchFromScratch, startResearch) | testing: every error path | the bare-return paths of spec D10 / D1738 (claim count read before the question, `StartPhase`, `ResetFacets` after a yes) had no test; swallowing the count error or wiping before `StartPhase` would pass | new table test `TestRunResearchReturnsErrorsBeforeTheFirstStepBare`: each error comes back bare (not `ErrResearchStepFailed`) and stops what follows (no question when the count cannot be read; no wipe when the phase cannot start; no facets when the wipe fails) | fixer → lead | fixed |
| F02 | minor | internal/services/agent/agent_tools.go (verifyUnverifiedClaims) → agent_errors.go | honest result (R13) | when `claims.jsonl` cannot be read in step 5, the result says "research facets are done and 0 claims are saved; the quote check failed: …", though claims exist | open for the human: spec §4 fixes the message form and step 5's wrapping; options are a bare error (like D10) or a "claims could not be counted" form. Same family as manifest X04 (D1740) | human | open |
| F03 | nit | internal/services/agent/agent_tools.go (researchFromScratchWhy) | spec match | the confirm question carries a `Why` line not listed in spec §4 | accepted and recorded (D1741): every confirm question of the agent has a Why (sign_intent does) | human | accepted |
| F04 | nit | tests/e2e/research_loop_e2e_test.go (ServeHTTP) | never ignore an error | the fake server ignored the request-body read error | it now answers HTTP 400 and returns | fixer → lead | fixed |

Reviewer's reasoning on red-without-change: T01–T05, T08–T12, T14 fail without the new symbols and behaviour; T13
fails without S03 (S01's text "the judge could not check 6 claims" lacks the advice "judge could not check the
claims"); T06, T07 are regression guards. Coverage after the reviewer's run: runResearch 95.2%,
verifyUnverifiedClaims 92.3%, advice helpers and ErrResearchStepFailed 100%; the F01 test then covers the
startResearch and confirmResearchFromScratch error lines. Open edge cases for the human: X01, X02 (stale gaps.json after
a confirmed wipe whose later step failed; the fix belongs in `ResetFacets`), X04–X06 (D1740).

## Checks (lead's run after the fixes)
- go build ./...: passed
- go vet ./... and go vet -tags e2e ./...: passed
- make fmt-check: passed
- go test ./... (85 packages): passed
- go test -race ./internal/services/agent/...: passed
- go test -tags e2e ./tests/e2e/ -run TestAgentDoesNotLoopResearchWhenTheJudgeFails: passed; neighbours also passed: TestResearchGoesOnToTheGapsWhenTheJudgeFailsForOneClaim, TestResearchWithAJudgeThatAlwaysFailsBlocksNamingTheJudge, TestForgePrintModeRunsOneAgentTurnAgainstOpenRouter, TestForgePrintModeUsesTheModelSavedByLogin, TestForgePrintModeWithoutLoginStopsBeforeCallingTheModel
- make lint: passed (0 issues)
- full e2e suite (make test-e2e), make cover, make test-sidecars, make test-runtime: not run
- make verify: not run (by instruction: the human runs it)
- Hash check of the S01, S02 and feature-008 files: unchanged by S03

## Verdict
ready: 0 blockers and 0 majors open. F02 (minor, spec wording) is open for the human; F03 accepted (D1741). In place, no merge (D1734).
