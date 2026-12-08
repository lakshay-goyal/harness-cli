# S03 cases (working notes; the spec is the source of truth)

## EARS (draft, sources in brackets)
- state.json v2 shape; new projects start v2 with 8 pending phases [06-contracts §5 S03, §2].
- v1 → v2 upgrade on load, never written back [migration skill; research #3].
- newer version → typed error exit 1; missing/zero/non-integer version or unknown v1 phase → corrupt exit 1 [migration skill step 3; project_mapper.go:21; 05 §8.1].
- StartPhase: order guard (previous passed, intake exempt) → exit 5 [06-contracts §5].
- StartPhase marks later passed/running/blocked phases stale + audit [06-contracts §1; PRD §13].
- StartPhase on running = resume: attempts+1, started_at kept, resumed_at set [research #2; REQ-NF01].
- RecordGate: valid enums, phase running, audit first, decided_at stamped [05 §9; research #1].
- CompletePhase: running + gate approved at/after started_at (monitor: no gate) → passed [06-contracts §5].
- BlockPhase: running + non-blank reason → blocked + audit.
- AddBuildCost: finite ≥ 0 only.
- AppendAudit / ListAudit on audit.jsonl (AppendFile) [06-contracts §2, S02 AppendFile].
- forge status: old four lines kept verbatim, then build cost, phase table, blocked + running lines; --json [06-contracts §1; cli_test.go:42-46].

## Edge cases (edge-case-finder checklist)
- empty/blank: blank reason, blank audit kind/by → exit 2. Unicode reason kept. Control characters in reason/note → replaced in text output.
- missing file: no state → exit 3; no audit.jsonl → empty list.
- corrupt JSON, old version (v1), newer version (99), version "1" string, 1.5, missing `phases` map in v2.
- twice: StartPhase twice (resume), CompletePhase twice (exit 5), RecordGate twice (latest wins).
- failure halfway: audit append fails → state untouched; state save fails after audit → audit line exists, state unchanged on disk (atomic write).
- wrong flags/args: unknown phase/gate/decision/decided_by → exit 2 naming the field.
- wrong phase/state: start out of order, complete without gate, block when pending.
- exit codes on every path: 1, 2, 3, 5.
- paths: FORGE_DIR handled by FileStore; no path logic here.
- time: fixed clock; approval before restart ignored; resume keeps started_at; display format `2006-01-02 15:04 MST`.

## Test plan order
migrations → repository → audit repository → mapper → phase service (happy, guards, errors) → project service → status command → e2e hand-off. (Full rows T01–T47 in the spec §7.)

## Open questions (safe default)
- concurrent forge processes → no lock, last writer wins.
- v1 migration of current phase → pending; earlier → passed without gate records.
- JSON time format → keep display format.
- audit for start/complete → no (events.jsonl, S07).
- waiting-for-gate status → no new status; `running` + hint.
