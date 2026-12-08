# S44 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §4.5/§4.7 | Own ErrSimulationRunnerUnavailable duplicated S34's node errors and version guard (S34 §4.5 guardNodeVersion, ErrNodeNotInstalled/ErrNodeTooOld) | fixed: reuse S34 errors and guard; NodeCommand setting added |
| F02 | minor | §4.5 | maxTimelineLinesInText declared in services but used by cli | fixed: constant lives in the command file |
| F03 | minor | §6 E23 | contradictory expected message | fixed: one message, Sat 28 Nov |
| F04 | minor | R28 | "whatever its outcome" contradicted E09 (cancel saves nothing) | fixed: outcome list excludes cancel |
| F05 | minor | §3 | LayerResult.Criteria is marked L4 in S21 | D15 records the refinement with source |
Checked: every D has a source (Q-linked where no product source); Owns respected (§5 rows 1-11 only in Owns + built/); no app.go/root_command edits; e2e rows handed to S45; S35 §4.3-4.6 formats used verbatim; contract method Simulate kept; layers: repository has no logic beyond decode/version check; logging only in service. Not reviewed by a fresh agent (budget rule §6).
VERDICT: pass
