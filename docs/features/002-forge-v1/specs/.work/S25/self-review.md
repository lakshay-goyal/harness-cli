# S25 self-review (against .claude/agents/spec-reviewer.md and 05/06/08)

| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §7 T12 | Expected ambiguity on a fresh intent said 9; the base catalog has 8 required slots (autonomy, irreversible_actions, accounts, goal, schedule, outputs, budget, owner_timezone). | Changed to 8; E19 (5 after defaults) re-checked by hand. |
| F02 | minor | §3 D02 | Decoding a ".yaml" file with encoding/json could look like a D01 bypass. | Kept, with the YAML 1.2 superset source and Q01 so the orchestrator can record it; no yaml.v3 import in services. |
| F03 | minor | §3 D11 | ErrInvalidInput (exit 2) for a broken embedded asset is semantically weak. | Kept as safe default (no apperrors file in Owns); Q02 raised; T03 makes it a build-time failure. |

Checks done:
- Every R01–R15 is EARS and has at least one T row; every error path (R02, R11, R12, R13 failure) has a table test.
- Only Owns files plus the built note appear in §5; test files match `int/services/slot_engine*`.
- 06-contracts.md §5 names kept (SlotState fields, SlotEngine's five methods); additions listed at the top of §4.
- Depends only on S04/S14/S19 names from 06-contracts.md; unknown shapes (QuestionOption, NamedSource, IntentBudget, FailurePolicy, RecipeSlot tags) are Q03/Q04 and avoided.
- No hot spots touched; wiring needs written in §8.
- No goroutines, generics, init(), clock or logger; no e2e test written (T29, T30 handed over).
- PRD scope: §8 phase 0 slot checklist, ambiguity, budget/order, use defaults, §7.1 testable criteria. LLM work left to S29.

Result after fix: check_spec ok (re-run below).
