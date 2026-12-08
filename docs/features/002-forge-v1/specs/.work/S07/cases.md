# S07 cases

Note: the harness refused to write `findings.md` ("subagents should return findings as text"). The code facts
this spec relies on are therefore kept in section 0 below and in the spec's §1/§5 citations.

## 0. Code facts (path:line, d8d6c6d)
- `go.mod:1` module `harness_cli`; `go.mod:3` Go 1.24. No `internal/adapters/` yet.
- `internal/apperrors/exit_codes.go:16-27` `ExitCodeFor` → outermost `ExitCoder` wins. `project_errors.go:39-55` wrapping error shape. `validation_errors.go:6-21` `ErrInvalidInput` exit 2.
- `internal/config/config.go:37-48` `Load()` validates env and returns `ErrInvalidInput` naming the variable; `:51-57` `readEnvOrDefault`; `:61-67` allowed-values loop.
- `internal/storage/file_store.go:13-21` FileStore, missing file = `fs.ErrNotExist`; S02 adds `AppendFile`.
- `internal/repositories/project_repository.go:15-62` repository shape (const file name, interface, constructor on FileStore, JSON marshal).
- `internal/services/project_service.go:31-49` service struct + clock injection; `:59-62` log + typed error.
- `internal/services/project_service_test.go:16-19,49-60` test helpers and failing-store test.
- `internal/testutil/testutil.go:14-43` FixedTime, FixedClock, DiscardLogger, ErrDiskFull, FailingFileStore.
- `internal/cli/execute.go:23-31` a config error stops every command.

## 1. EARS requirements (draft → spec §2)
- WHEN a service runs an agent THE SYSTEM SHALL do it only through `adapters.CoreAdapter.Run` with Forge types (PRD §5.1).
- THE SYSTEM SHALL define a closed set of event types and one JSON payload shape per type.
- WHEN the scripted core receives a call THE SYSTEM SHALL pick the first script entry, in file order, whose profile equals the request's profile, whose `prompt_contains` is a substring of the prompt, and whose `max_uses` is not spent.
- WHEN a scripted entry matches THE SYSTEM SHALL emit run_started, the entry's events, one usage event, run_finished, in that order, and return the entry's result.
- IF no entry matches THEN THE SYSTEM SHALL return `ErrScriptedCallUnmatched` naming the profile and the first 80 characters of the prompt, and emit nothing.
- IF the script file is missing, unreadable, not valid JSON, has unknown fields, or breaks a rule THEN loading SHALL fail with `ErrCoreScriptInvalid` (exit 2) naming the path and the reason.
- IF a matched entry has a `failure` THEN THE SYSTEM SHALL emit error, usage and run_finished(stop_reason error) and return `ErrCoreUpstream` (exit 9).
- IF the request asks for structured output and the entry has none THEN Run SHALL return `ErrCoreScriptInvalid` before emitting.
- IF the context is cancelled THEN Run SHALL stop before the next event and return `context.Canceled` with stop reason aborted.
- IF the sink fails THEN Run SHALL stop and return the sink's error.
- WHEN Fork is called on the scripted core THE SYSTEM SHALL return `<session>-fork-<n>`; IF the session id is blank THEN `ErrInvalidInput`.
- The scripted judge: same matching on `rubric_contains` / `materials_contains`, same unmatched/failure behaviour.
- `LoadCoreConfig`: defaults, allowed values, scripted needs a script, blank/space models fall back to defaults.
- EventLogService.Emit: validate (run id, type, data object), stamp time when zero, cap size, redact, append one line.
- On run_finished: validate session ids, compute the build cost increment with the resume rule, save the session record, then add the cost.
- ListEvents / FindSession behaviours and errors.

## 2. Edge cases (edge-case-finder checklist)
| id | case | source |
|---|---|---|
| E01 | empty script `{}` (no schema_version) → invalid | checklist: corrupt input |
| E02 | script with unknown field `prompt_contain` → invalid (typo would silently match everything) | research §3 fail closed / 05 §8.1 |
| E03 | two entries match → first in file order wins | determinism |
| E04 | `max_uses: 1` entry used twice → second call goes to the next match or is unmatched | checklist: run twice |
| E05 | unicode prompt; excerpt cut at 80 runes, not bytes | checklist: unicode |
| E06 | very long prompt in error message → truncated excerpt | checklist: very long |
| E07 | session id `../../state` in run_finished → rejected, no file written | checklist: paths; 05 §8 |
| E08 | events.jsonl missing → ListEvents returns empty | checklist: missing file |
| E09 | events.jsonl with a corrupt or blank line → ErrLoadingEvents naming the line | research §3 |
| E10 | AppendFile fails (disk full) → ErrSavingEvent, cause kept | checklist: failure halfway |
| E11 | redaction makes data invalid JSON → data replaced by `{"redaction_failed":true}` | 05 §8.3 fail closed |
| E12 | event data larger than the cap → replaced by a truncation marker | open question Q02 |
| E13 | resumed session, SDK reports cumulative cost → only the difference is added | research §2 |
| E14 | resumed session, older SDK reports only this call → full value added | research §2 |
| E15 | cost 0 → recorder not called | — |
| E16 | recorder fails → ErrRecordingBuildCost; event and session already saved | ordering decision |
| E17 | FORGE_CORE=`Scripted` (case) → invalid (exact values) | checklist: unknown values |
| E18 | FORGE_BUILDER_MODEL="   " → default | checklist: blank |
| E19 | event At zero → stamped with the service clock; non-zero kept | checklist: time |
| E20 | event At in another zone → stored as given (RFC 3339 keeps offset) | checklist: time zones |
| E21 | script path with spaces → read fine | checklist: paths with spaces |
| E22 | cancelled context before Run → no events, aborted | — |
| E23 | event type `assistant_text` with data `"hello"` (not an object) → invalid | — |
| E24 | invalid core config must not break `forge version` (wiring) | open question Q03 |

## 3. Test plan (TDD order) → spec §7

## 4. Open questions (with safe defaults)
- Q01 SessionRecord lives in `internal/adapters` because S07 owns no models file. Default: `adapters.SessionRecord`; a later spec may move it to models with the migration skill.
- Q02 Event data size cap. Default 64 KiB; larger data replaced by `{"truncated":true,"original_bytes":N}`.
- Q03 When does the app load core config? Default: the wiring spec loads `LoadCoreConfig` only where the core is built, and a bad core setting must not break commands that never use the core.
- Q04 Exit code for an unmatched scripted call. Default 9 (the core could not serve the call).
- Q05 S03's `AddBuildCost` under concurrent runs (RunBounded research facets). Default: S07 calls it once per run_finished and documents the risk; S03/S11 must make it safe.
