# S02 review (spec-reviewer, fresh context) · round 1
| id | severity | section | problem | fix applied |
|---|---|---|---|---|
| F01 | major | §2 R18 vs §7 T03 | T03 said "one Warn line" but two calls are refused (one Warn each) and Toolbox.Run already warns per failure | T03 now asserts exactly two lines with msg "agent tool refused after repeated failures" |
| F02 | minor | §7 T03/T05 | no seam named to count runs or capture logs | T03 names read_project_file with a missing path, counts by "error:"/"not run:" prefix, buffer slog logger |
| F03 | minor | §4 prompt | "never re-run" conflicts with the S03 retry advice | reworded: "unless the person asks or a failed result tells you to retry it" |
| F04 | minor | §4 prompt | "move on" line had no source or test | D07 cites 00-prd.md evidence; T01 checks it |
| F05 | minor | §7 | step-limit test now hits refusals | T07 row: TestRunTurnStopsAtTheStepLimit stays green unchanged |
| F06 | minor | §4 | replacement target unclear | "replace the bullet at lines 32-33 with the four bullets below" |
VERDICT: fix (round 1); all findings fixed in the spec.
Round 2: VERDICT pass. Minor F07 (R17 wording missed the retry exception) fixed.
