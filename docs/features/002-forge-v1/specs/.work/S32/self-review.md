# S32 self-review (against .claude/agents/spec-reviewer.md and 05/06/08)
| id | severity | section | problem | fix applied |
|---|---|---|---|---|
| F01 | major | §7 T06 | Row was "compile-time" and did not prove R04. | Replaced with a materials-keys test (exact four keys, spec round-trips, no session id). |
| F02 | minor | §9 | No owned apperrors file. | Q02: reuse ErrCoreUpstream (9); flagged to orchestrator. |
| F03 | minor | §9 | Intent not in materials (row deps exclude S04/S37). | Q01 with default spec-only. |
Checked: ReviewSpec signature as 06-contracts §5; ProfileService and SpecService are in internal/services (S08 §4.9, S05 §4.5); JudgeAdapter only (no session field), judges isolated (05 §8 rule 5); verdict computed by code; review.json saving left to S38 (06 §2); every R in §7; e2e row handed to wire-wave-4.
Re-ran check_spec: ok.
