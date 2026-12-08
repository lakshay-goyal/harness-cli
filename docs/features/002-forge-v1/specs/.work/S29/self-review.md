# S29 self-review (spec-reviewer list + 05/06/08)

| check | result |
|---|---|
| contradicts 05/06/answers/decisions | No rename. Refinement: `SignIntent(ctx, request) (*models.IntentContract, error)` instead of 06 §5 `SignIntent() error` (D13, reported to orchestrator). Commands take service interfaces; wiring left to S36 (§8). |
| invented decisions | Product defaults without source moved to §9 (Q01 signer, Q03 failure_notify default, Q04 financial words, Q07 exit 5 for draft). |
| EARS / testable | R01–R36 all EARS; each has a T row (check_spec ok). |
| tests prove requirements | Fixed: T28 used FailingFileStore (would fail StartPhase first) → per-file failing wrapper; T22 now proves the call, not S24 logic. |
| repo rules | Owns only; models not owned → proposal structs unexported in services; mapper takes models only; no goroutines; yaml only via S04 repository. |
| scope | No `forge new`/`research`; mid-interview "use defaults" word out (Q05). |
| fixed | R27 now returns intent + error (like S12 LintSpec); E12 category generic; D04 source wording. |
