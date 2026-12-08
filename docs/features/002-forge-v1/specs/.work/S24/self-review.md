# S24 self-review (spec-reviewer checklist + 05/06/08)

| id | severity | section | problem | resolution |
|---|---|---|---|---|
| F01 | minor | §4.2 | Blank-goal check lives in the service, not in a `requests/*_request.go`. | Accepted: the contract signature is `ClassifyRequest(ctx, goal string)` (06-contracts §5 S24) and S24 owns no request file; it reuses `validators.RequireNotBlank`, so the shape rule still lives in one place. S29's request validates first anyway. |
| F02 | minor | §4.3 | Phrase lists are content no PRD line spells out. | Each list implements a PRD §14 / §12 category (D01, D02); the content itself is Q03 for product review. |
| F03 | none | §5 | Ownership: every file is inside `int/models/policy.go`, `int/assets/policy/*`, `int/assets/policy_assets.go`, `int/services/use_policy_*`, `int/apperrors/policy_errors.go`. No hot spot (app.go, exit_codes.go, testutil.go …) is touched. | ok |
| F04 | none | §4 | Contract fidelity: `PolicyVerdict` keeps every 06-contracts field and name; adds `DecidedBy`, `RuleIDs`, `PolicyVersion`; `UsePolicyService` keeps `ClassifyRequest` and adds two methods. Exit codes 8/9/10/1 are the 06-contracts §3 constants. | ok |
| F05 | none | §3 | Every decision has a source (PRD §, 05/06 section, decisions.md, research URL). Undecided items are Q01–Q11. | ok |
| F06 | none | §7 | Every R01–R18 appears in §7; every error path (exit 1, 2, 8, 9, 10) has a row; e2e rows handed to wire-wave-4 because the command (S29) is in wave 4. | ok |
| F07 | none | safety | Fail closed (R07, D05), untrusted text quoted (R11), model text sanitised before printing (R12), no goal text in logs (R16). | ok |
| F08 | none | deps | Relies only on 06-contracts §5 S04 (`Autonomy`, `RegulatedDomain`) and S07 (`CoreAdapter`, `AgentRunRequest/Result`, `EventSink`); compares autonomy as strings because S04's constant names are not published. | ok |

No block or major findings. check_spec re-run: ok.
