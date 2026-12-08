# S04 cases (compact; the spec holds the final tables)

## EARS (draft → spec §2)
- Load: strict YAML (KnownFields, one document, non-empty); PRD short forms accepted (one-key inputs/outputs, `check: judge(<rubric>)`). Missing → exit 3; unreadable → exit 1; malformed → exit 2 with YAML line.
- Save: long form for checks, one-key form for inputs/outputs; atomic; load(save(x)) == x.
- Validate: every problem, fixed order, paths `success_criteria[2].rubric`; returns ErrIntentInvalid (exit 2) when any.
- Rules: schema_version 1; goal; owner_timezone (IANA, not Local, no `${`); trigger type + per-type every/cron; named sources (name pattern, unique, exactly one of value/settings); autonomy L0–L3; canary_runs ≥ 0, L2 ≥ 1; L3 ⇒ no financial irreversible action + answered `irreversible_actions` assumption; constraints non-blank; ≥1 criterion; SC id pattern + unique; text; check known; judge ⇒ rubric; non-judge ⇒ no rubric; rubric relative, no `..`; budget > 0; failure_policy notify + on; assumptions slot pattern + unique; signature fields + hash matches.
- Hash: sha256 hex of canonical JSON without signature; independent of YAML key order, comments, flow vs block style, short vs long check form; changes with any value.
- Commands: `intent show [--json]`, `intent validate`; NoArgs; untrusted text sanitized when printed.

## Edge cases (edge-case-finder checklist)
empty file / comments only; unicode goal (allowed, printed as is); control chars in text (printed as `?`); very long goal (no limit, S29);
missing file; unreadable file; tab-indented YAML; unknown key typo `autonmy`; duplicate key; second `---` document;
schema_version 0 / 2; same command twice (read-only, identical output); save failure (old file unchanged);
extra arguments (`forge intent show x` → exit 2 by Cobra NoArgs → wrapped? Cobra arg errors are plain errors → exit 1 via execute? check);
`owner_timezone: ${user.timezone}`; `Local`; `""`; DST irrelevant (no time math); NaN budget (`.nan`) → problem;
settings with nested lists (allowed); inputs entry with two keys / null value / list value → malformed;
check `judge(rubric/a.md)` + `rubric: rubric/b.md` → malformed (two different rubrics); `judge()` → rubric blank → problem.

## Open questions (safe defaults)
Q01 budget required > 0 → yes. Q02 failure_policy required → yes (notify + ≥1 event). Q03 L3 fail-closed answer → requires answered
`irreversible_actions` assumption. Q04 schedule text parse → S10/S22 later; S04 checks presence + cron 5 fields. Q05 tzdata embed → no (S10).
Q06 recipe_id / regulated_domain values → not checked (S14 / S24). Q07 repository decode error type → repository-local `IntentDecodeError`.
