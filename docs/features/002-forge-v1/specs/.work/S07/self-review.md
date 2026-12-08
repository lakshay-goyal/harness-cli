# S07 self-review (spec-reviewer list + 05/06/08)

| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | T16 | concurrency test wrote goroutines in a test (simple-code forbids outside ADR 0005 places) | uses `services.RunBounded` (S02, wave 0) instead |
| F02 | minor | T02 | "no dot in first element" would also accept `harness_cli/cmd` | rule now: `harness_cli/internal/` or a dot-free first element that is not `harness_cli` |
| F03 | minor | §4.1 | 05-architecture §2 says adapters return raw errors; scripted adapters return classification errors (unmatched, script invalid, upstream) | kept, stated in the package doc; same precedent as S03/S06 repositories returning classification errors |
| F04 | ok | §4 | contract names unchanged; `[]byte` → `json.RawMessage` is assignable (D02), `NumTurns`/`SchemaVersion` are additions | — |
| F05 | ok | deps | S03 used only through the local `BuildCostRecorder` interface (same wave); S02 `AppendFile`/`RunBounded` from 06-contracts | — |
| F06 | ok | §5 | every file inside Owns (`int/adapters/{core_adapter,judge_adapter,events}.go`, `scripted_*`, `core_config*`, `event_log_service*`, `{event,session}_repository*`, `core_errors.go`, `core_fakes.go`, `testdata/scripts/*`); error tests placed per Q07 | — |
| F07 | ok | §7 | every R01–R26 has a row; every error path has a row; e2e handed to wire-wave-1 (T33) | — |
| F08 | ok | SDK | SDK names (`SDKResultMessage`, subtypes, `total_cost_usd`, `maxBudgetUsd`, cache usage fields) only from research.md #1/#2 URLs | — |

VERDICT: pass after F01 fix. check_spec re-run: ok.
