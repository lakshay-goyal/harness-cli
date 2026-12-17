# S07 built: Core adapter contract

There are no new commands and no new exit codes. This spec adds the contract that every later agent call goes through, the offline
scripted core and judge, the core settings, and the event log service. Wiring is left to wire-wave-1 (S11), as spec §8 says.

## Files by layer
| layer | file | what |
|---|---|---|
| adapter contract | `internal/adapters/core_adapter.go` | `CoreAdapter`, `AgentRunRequest`, `AgentRunResult`, `Usage`, the five `StopReason*` constants and `StopReasons`, `SessionRecord` |
| adapter contract | `internal/adapters/judge_adapter.go` | `JudgeAdapter`, `JudgeRequest`, `JudgeResult` |
| adapter contract | `internal/adapters/events.go` | the twelve `EventType*` constants and `EventTypes` (`outcome_check` last), `Event`, `EventSink`, one payload struct per type (`OutcomeCheckPayload` for `outcome_check`), `IsJSONObject` |
| adapter | `internal/adapters/scripted_script.go` | the script shapes, `loadScript` (reads the file once, `DisallowUnknownFields`, exactly one JSON value), one check per §4.5 rule, `promptExcerpt` (80 runes + `…`) |
| adapter | `internal/adapters/scripted_core_adapter.go` | `NewScriptedCoreAdapter`, `Run`, `Fork`, `findCoreEntry` (first match in file order, `max_uses`, under a `sync.Mutex`), `emitEvents` (checks `ctx` before each event) |
| adapter | `internal/adapters/scripted_judge_adapter.go` | `NewScriptedJudgeAdapter`, `Judge`, `findJudgeEntry` |
| errors | `internal/apperrors/core_errors.go` | the eleven errors of §4.8 (exit 2, 9, 1 and 3); wrapping ones implement `Unwrap()` |
| config | `internal/config/core_config.go` | `LoadCoreConfig` for `FORGE_CORE`, `FORGE_CORE_SCRIPT`, `FORGE_BUILDER_MODEL` and `FORGE_HELPER_MODEL`, using S02's shared readers |
| repository | `internal/repositories/event_repository.go` | `AppendEvent` (one compact line, HTML escaping off, one `AppendFile`) and `ListEvents` (file order, corrupt line → `ErrEventLogCorrupt` with its line number) |
| repository | `internal/repositories/session_repository.go` | `SaveSession` / `FindSession` for `sessions/<id>.json` (pretty JSON, atomic `WriteFile`) |
| service | `internal/services/event_log_service.go` | `EventLogService` (`Emit`, `ListEvents`, `FindSession`), `BuildCostRecorder`, `EventRedactor`, `NewPassThroughEventRedactor`, `computeCostIncrement` |
| service | `internal/services/event_log_service_guards.go` | `guardEventIsValid`, `guardRunFinishedIsValid`, `guardSessionIdentifierIsSafe` |

The spec lists a third service file, `event_log_service_sessions.go`. Its session and cost helpers are in `event_log_service.go`,
below `Emit`, because the beginner-first rule keeps a feature's service code in two files (D39).

## Rules
- Adapters import only the standard library and `harness_cli/internal/...` (checked by T02). Forge never codes against an SDK.
- A scripted run emits `run_started`, the entry's events, one `usage` and one `run_finished`. A failure entry emits `run_started`, `error`,
  `usage` and `run_finished` (stop reason `error`), then returns `ErrCoreUpstream` (exit 9). An unmatched call emits nothing and returns
  `ErrScriptedCallUnmatched` (exit 9). The adapter never invents a structured output that is missing (`ErrCoreScriptInvalid`, exit 2).
- `Emit` checks the event first, then redacts the data and caps it at 65 536 bytes. It stamps `At` and sets `schema_version` 1, then appends
  one line. For `run_finished` it then saves the session record and adds the new cost. If a later step fails, the error is
  reported and the event line stays in the log.
- Session ids must match `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`, so an id can never point outside `sessions/`.
- Resume cost rule: if the run resumed a session that has a record, and the new report is at least that session's last report, only the
  difference is added. Otherwise the whole report is added. A cost of 0 does not call the recorder.
- **Build cost can be an estimate.** Since feature 012 it is the cost OpenRouter names, and tokens times list prices where it names none, not the SDK's `total_cost_usd`. The resume rule above
  applies only to usage without a `cost_source`. Never use it for billing.

## Data on disk
- `.forge/events.jsonl`: one compact JSON event per line, `{"at":…,"run_id":…,"type":…,"data":{…},"schema_version":1}`.
- `.forge/sessions/<session-id>.json`: one pretty JSON `SessionRecord` per agent session (`run_count`, `last_reported_cost_usd`, `usage` …).

## How to try it
```bash
go test -race ./internal/adapters/... ./internal/services/... ./internal/repositories/... ./internal/config/...
go test -run 'Scripted|Emit|RunFinished|CoreConfig|Event|Session' -v ./internal/...
```
Script fixtures for the scripted core are in `internal/testutil/testdata/scripts/`. `core_pipeline.json` is the §4.5 example.
After wire-wave-1, `FORGE_CORE=scripted FORGE_CORE_SCRIPT=<path>` selects the scripted core.
