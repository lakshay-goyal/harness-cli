# S50 cases

## EARS (become spec §2)
- WHEN `forge report` runs without flags THE SYSTEM SHALL load the latest VerifyReport, render it, and write `reports/verify-<UTC yyyy-mm-ddThh-mm of created_at>.html` in the forge store. (§10.6, 06-contracts §2)
- WHEN `--file <path>` is given THE SYSTEM SHALL read that report JSON from the project store and, without `--out`, write the page next to it with `.html`.
- WHEN `--out <path>` is given THE SYSTEM SHALL write the page to that path in the project store.
- THE SYSTEM SHALL render only through html/template, never mark report data as trusted HTML/URL/JS/CSS, include no script, and carry a restrictive CSP meta tag. (research #1, #3)
- THE SYSTEM SHALL show verdict, layer ladder L0–L5 in order (missing = "not run"), per-node tables, edge tables, simulation summary, L4 criteria + notes + judge-human agreement, costs, judge fallback warning.
- THE SYSTEM SHALL list every fail/error_infra/unknown check, and a blocked/fail/error verdict, in a "Needs attention" section before the ladder. (05 §8.1)
- THE SYSTEM SHALL show every status as a word + symbol; an unrecognised status or verdict is shown as unknown. (research #2, fail closed)
- THE SYSTEM SHALL pass every report string through the redactor before rendering. (05 §8.3)
- THE SYSTEM SHALL produce byte-identical output for the same report (sorted metric keys, fixed layer order, UTC times).
- IF no report exists THEN exit 3. IF the file is corrupt or has an unsupported schema version THEN exit 1 (loading). IF a path is absolute, contains `..`, or has the wrong extension THEN exit 2. IF writing fails THEN exit 1 and keep the cause.

## Edge cases (edge-case-finder checklist)
- empty report (no layers) → ladder shows six "not run" rows, verdict shown; no crash.
- nil Simulation / nil JudgeHumanAgreement / empty Criteria → "not measured" / section omitted.
- unicode workflow names and notes → kept as UTF-8, charset meta present.
- very long failure messages → shown whole (no truncation), CSS wraps (`overflow-wrap:anywhere`).
- injection strings in workflow, node ids, metrics, notes, criteria notes → escaped; `<script` never appears from data.
- missing file / unreadable file / corrupt JSON / schema_version 0 or newer than supported.
- run twice → same bytes written again (idempotent overwrite, atomic write).
- disk full on write → no partial file (atomic WriteFile), exit 1.
- unknown flag → Cobra error exit 1? (Cobra flag errors are not typed → ExitCodeFor gives 1; existing behaviour, not changed here.)
- paths with spaces → allowed (relative, no `..`).
- time zone: created_at shown in UTC regardless of machine zone.
- secret in a note → redacted.

## Test plan (TDD order)
1 render golden (full report) · 2 deterministic twice · 3 escaping/injection table · 4 CSP + no script tag · 5 missing layers "not run" · 6 needs-attention lists unknown/error_infra/fail + blocked banner · 7 unknown status/verdict shown as unknown · 8 judge fallback warning shown/hidden · 9 nil simulation/agreement · 10 redaction · 11 RenderReportFile default path · 12 --file path + sibling html · 13 --out · 14 invalid paths table · 15 no report → not found · 16 corrupt JSON → loading · 17 unsupported schema version · 18 write failure · 19 command prints path + exit 0 · 20 command exit 3 · 21 command exit 2 · e2e rows handed to wire-wave-6.

## Open questions
- S21 field names of EdgeResult, SimulationResult, CriterionResult, ReportCost unknown → assume names in spec §4; the view mapping is the only place that reads them.
- S21 error type names unknown → assume ErrReportNotFound / ErrLoadingReport / ErrSavingReport in apperrors/report_errors.go.
- No repository in Owns for `--file` and HTML save → service reads/writes generated files through FileStore (precedent: 06-contracts §5 S34 CompileTarget writes through `out storage.FileStore`).
- Where `--file` / `--out` are relative to → project store (FORGE_PROJECT_DIR), the folder the user stands in.
- Golden file path → `internal/services/report_render_service_golden.html` (inside Owns).
