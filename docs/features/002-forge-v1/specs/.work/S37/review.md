# S37 review (fresh context, 2026-11-28)

Checked against S03 §4 (`StartPhase`, `RecordGate`, `CompletePhase`, `BlockPhase`, `AppendAudit`, R07–R17), S06 §4
(`FindClaims`, `SaveReference`, `SaveGaps`, `FindGaps`, `SaveBrief`), S07 §4 (`Run(ctx, request, sink)`,
`AgentRunRequest` fields, stop reasons), S08 §4 (`GetProfile`, `GetSystemPrompt(models.AgentProfile)`,
`ProfileResearcher`), S19 §4 (`services.Prompter`, `NewAnswerFilePrompter`, `NewTerminalPrompter`), S45/S69 callers.
All names and signatures match.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| H1 | major | R15, R24, T28 | R15 starts or resumes research before R24's check. `StartPhase` on a passed research sets it `running` and marks every later phase stale (S03 R07, R09), so "already decided … change nothing" could not hold. | R15 now reads `CurrentState()` and applies R24 first; R24 says no `StartPhase`; T28 asserts state.json is unchanged. |
| H2 | minor | §4.6 | brief.md example shows only the claims section in this extract; the headings sit between the fences, which is easy to misread. | Left; check_spec passes and §4.6 names every section. |
| H3 | minor | S69 R10 | In resume mode S69 calls `DecideGaps` after research; once research has passed this now returns `ErrGapsAlreadyDecided` (exit 4). | Left for S69's reviewer: S69 should skip the research step when research is passed (it already resumes from the first unpassed phase). Not a change to S37. |

check_spec: ok
VERDICT: pass
