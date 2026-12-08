# S07 brief · core-adapter-contract

## Task row (08-workflow.md)
| id | slug | requirements | depends on | wave | tier | Owns |
|---|---|---|---|---|---|---|
| S07 | core-adapter-contract | REQ-C02, REQ-NF03 | S02 | 1 | deep | `int/adapters/{core_adapter,judge_adapter,events}.go`, `int/adapters/scripted_*`, `int/config/core_config*`, `int/services/event_log_service*`, `int/repositories/{event,session}_repository*`, `int/apperrors/core_errors.go`, `int/testutil/core_fakes.go`, `int/testutil/testdata/scripts/*` |

Plus `docs/features/002-forge-v1/built/S07-core-adapter-contract.md`.

## Requirement cards
- REQ-C02 (PRD §5.1): `CoreAdapter` keeps the agent core swappable; Forge never codes against SDK types. Build: adapter interface + event model + scripted adapter.
- REQ-NF03 (PRD §15, §5.2 usage-cost-accounting): cost visibility, build cost shown live. Build: usage accounting from core events. S07's share: usage events + build-cost accumulation; S22 prices, S38 shows projections.

## Answers and decisions that apply
- Q02 / D02: polyglot sidecars; the agent core is the Claude Agent SDK in either host, chosen by `FORGE_CORE`.
- Q03 / D03: judges via codex, fallback to fresh-context Claude with `fell_back`.
- D04 parallel safety; D05 command constructors take service interfaces; D06 goroutines only in sidecar, adapters, RunBounded.
- D08 default models: builder etc. `claude-opus-5-5`, helper `claude-haiku-5-5`.
- D11 research; D12 SDK names from official docs.

## Architecture rows (05-architecture.md)
- §1: Forge's Go code never imports an SDK type; everything above adapters speaks `adapters.AgentRunRequest`, `adapters.Event`.
- §2: `internal/adapters/` holds interfaces to the outside + their implementations incl. scripted fakes; no business rules, no logging, no printing. Adapters return raw errors, services wrap and log.
- §3.5 settings per domain `internal/config/<domain>_config.go` + `Load<Domain>Config()`. §3.6 fakes in `internal/testutil/<domain>_fakes.go`.
- §6 concurrency allowed in `internal/adapters`.
- §7 JSONL appended with `FileStore.AppendFile` (S02); every stored format has `schema_version`.
- §8.3 secrets redacted from logs, events, reports. §8.5 judges never see builder sessions.

## Contracts owned / depended on (06-contracts.md)
- §2: `events.jsonl` JSONL `adapters.Event` (S07; readers S72, S66); `sessions/<session-id>.json` JSON session record (S07; builder only, never judges).
- §3: exit codes 0–10 added by S02 (constants `ExitCodeDependencyUnavailable` = 9, `ExitCodeCancelled` = 10 …).
- §4: `FORGE_CORE` default `sidecar-ts` (`sidecar-py`, `scripted`); `FORGE_CORE_SCRIPT` required when scripted; `FORGE_BUILDER_MODEL` default `claude-opus-5-5`; `FORGE_HELPER_MODEL` default `claude-haiku-5-5`.
- §5 S07 block: `CoreAdapter{Run, Fork}`, `AgentRunRequest`, `AgentRunResult`, `Usage`, `Event`, `EventSink`, `JudgeAdapter`, `JudgeRequest`, `JudgeResult`, `NewScriptedCoreAdapter(scriptPath)`, `NewScriptedJudgeAdapter(scriptPath)`, `services.EventLogService` (EventSink appending to events.jsonl, redaction-ready).
- §5 S02: `FileStore.AppendFile`, `ListFiles`, `DeleteFile`.
- §5 S03: `PhaseService.AddBuildCost(costUSD float64) error` (S03 is in the same wave: only the method shape is relied on, through a local interface).
- §5 S17: `NewSidecarCoreAdapter(client, decider)` implements this contract later. §5 S18 judge adapters implement `JudgeAdapter`.
- §6: `agent.run` params are the snake_case JSON of `AgentRunRequest`; result is `AgentRunResult`; `agent.event` notification carries `{run_id, event: Event}`.
- §8: run ids `run-<UTC yyyymmddThhmmss>-<6 hex>`.
