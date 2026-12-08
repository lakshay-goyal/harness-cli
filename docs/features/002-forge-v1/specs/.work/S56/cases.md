# S56 cases (summary; the full tables are in ../../S56-version-store-rollback.md §2, §6, §7)

## Design outcome
- Store under FORGE_DIR: versions/index.json (numbers handed out), versions/live.json (pointer + change log), versions/<v>/{spec.yaml, report.json, forge.lock?, prompts/*, diff.json?, meta.json last}.
- Every check runs on the stored copy (report verdict, report spec hash == SpecHash(copy)) → no read-twice race.
- Number allocation: highest number in index + bump; first version must be v1.0.0 with bump+trigger "initial".
- Indexed but meta-less = incomplete (never promotable, never a rollback target). Unindexed leftovers are overwritten on retry.
- Promote = CanPromote(candidate evidence + stored report, live report) then pointer write. Rollback = pointer write after integrity check (sha256 of every meta file).
- Default rollback target: newest ever-live version lower than live (no toggling).
- Rule compares only named quality metrics (S40/S41/S42 names), higher is better; nodes absent from either report skipped (scoped re-verify, PRD §8.2).

## Edge-case checklist hits
empty store; first version; bump invalid; trigger detail too long / control chars; spec or report missing; report verdict fail/blocked; report for another spec; forge.lock missing (allowed); no prompts dir; disk full on each write; crash after index before meta; meta exists already; corrupt index/live/meta JSON; unsupported schema_version; rollback with no live; rollback to live; to never-live; to incomplete; to unknown; to bad semver (v1.02.0, 1.2.0, v1.2); tampered file in target; no earlier live; v1.10.0 vs v1.9.0 ordering; metric n/a, missing, unparseable, fraction, regression equal values; canary required 0; monitor tripped; regression counts invalid.

## Open questions (safe defaults)
- Q01 S52 Diff argument types → pointers; narrow port VersionSpecDiffer.
- Q02 canary required < 1 → refuse.
- Q03 no DTO/mapper/request files owned → text output; inputs in services.
- Q04 nodes missing from one report → skipped.
- Q05 rollback --to a newer, formerly-live version → allowed.
