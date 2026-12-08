# S05 cases

## Code facts relied on (path:line at d8d6c6d; findings.md could not be written, see final report)
- `internal/repositories/project_repository.go:15,18-24,31,36-57` repository shape (const file name, interface, constructor, raw errors).
- `internal/services/project_service.go:24-66` + `project_service_guards.go:6-28` service shape; log and return typed error.
- `internal/apperrors/project_errors.go:5-73` typed errors with Unwrap; `validation_errors.go:6-21` ErrInvalidInput exit 2.
- `internal/cli/init_command.go:16-47` command shape; `execute.go:48-50` single error printer.
- `internal/storage/local_file_store.go:67-69` joins paths without containment → user paths must be guarded.
- `internal/testutil/testutil.go:31-43` FailingFileStore: FileExists=false, so read-failure tests need a new fake.
- `internal/validators/string_validators.go:16` simple-name pattern reused for the spec id.
- `go.mod:5` Cobra only; yaml.v3 arrives with S02 (D01).
- PRD §7.2 full example `architecture.html:504-552`; node kinds `00-prd.md:216-226`; 6-node list `00-prd.md:395-401`; §8.2 change `00-prd.md:519-531`.

## EARS requirements (draft)
1. WHEN the service loads a spec path THE SYSTEM SHALL decode YAML strictly: unknown keys, duplicate keys, wrong types, more than one document and an empty file are malformed (exit 2, message carries the YAML line). Source: research R5.
2. IF the spec file is missing THEN exit 3 `spec_not_found`. Source: 06-contracts §3 (3 = missing artifact).
3. IF the store fails THEN exit 1 with cause kept. Source: F03 pattern.
4. WHEN validating THE SYSTEM SHALL return every problem (not the first only) in document order, with paths like `nodes[2].effects`. Source: 06-contracts §5 (Path example).
5. Structural rules: version = 1; id simple-name ≤ 60; intent non-blank; trigger type known, schedule needs exactly one of cron/every; ≥ 1 node; node id pattern; unique node ids; kind known; effects known (blank allowed only for kinds other than action/agent); replay known; per-kind required fields; edges reference existing nodes; bindings syntax + node exists; `out.schema` names a defined schema; schema subset types known, required ⊆ properties; rate_limit format; covers format; thresholds in [0,1]; k, step_cap, retry.max ≥ 0; timeouts parse as Go durations; ASCII identifier map keys; `on_fail: route(x)` x exists.
6. Canonical hash: sha256 hex of Forge canonical JSON; same for any key order/format/comments; changes when any value changes.
7. `forge spec schema` prints the embedded schema byte-for-byte, exit 0, no project needed.
8. `forge spec show [--file] [--json]` prints summary + hash.
9. `forge spec validate [--file]` prints `OK` line or problems + exit 2.
10. Path guard: `--file` must be relative, inside the forge folder (no `..`), end in `.yaml`/`.yml`; else exit 2 field `file`.
11. Schema file and Go model do not drift (enums and property names).

## Edge cases (edge-case-finder checklist)
- empty file; whitespace/comment-only file (yaml.v3: decodes as null document → treat as empty).
- unicode in prompt text: allowed; unicode in map keys: problem (ASCII identifiers).
- very long prompt: no limit in S05 (out of scope).
- missing file; read error; corrupt YAML (tab indentation); unknown field typo; duplicate key; second document.
- version 2 → problem (not malformed) so the user sees "unsupported version".
- running validate twice: read-only, same output (determinism: sort map keys before validating).
- save failure: atomic WriteFile, old file unchanged (F16 temp+rename).
- flags: `--file ""` → default? Cobra gives "" when not set; treat "" as default `spec.yaml`. `--file /abs/x.yaml`, `--file ../x.yaml`, `--file spec.json` → exit 2.
- path with spaces inside forge folder: allowed.
- phase: commands do not need a project or phase (read-only, PRD §7 "files are diffable, reviewable").
- exit codes and messages on every error path: table in §6.
- time: none.
- hash: `[]` vs absent list produce the same hash (omitempty); float `1.0` vs `1` same; map insertion order irrelevant.
- spec with null node (`nodes: [~]`) → yaml decodes zero SpecNode → problems id/kind required.

## Test plan (TDD order, draft)
models → errors → repository (round-trip, strict decode cases, save failure) → hash (stability, sensitivity, ASCII keys) →
service validation (valid example zero problems; table of broken files → exact problems) → service guards (not found, path guard, load failure) →
schema asset (valid JSON, $schema, drift) → mapper → commands (show text/json, validate ok/problems/malformed/not-found, schema) → e2e rows handed to S11.

## Open questions with safe defaults
- Q01 arrow edges → no, two-item lists only.
- Q02 branch/map/wait/store/trigger/transform kind-specific fields → none in v1 of the model.
- Q03 `on_fail` grammar → free text, except `route(<node id>)` whose target must exist.
- Q04 retry.backoff values → `exponential | fixed | none`.
- Q05 timeout format → Go duration (`30s`, `24h`), > 0.
- Q06 `--file` outside the forge folder → refused (exit 2).
- Q07 cron and tz syntax → not checked by S05 (S10 owns cron; same wave). S12 lint or wiring may add it.
- Q08 repository returning typed `ErrSpecMalformed` (it alone knows the YAML line) vs raw error.
- Q09 no request struct (Owns has no `internal/requests/`): path guard lives in the service.
- Q10 hash string format → 64 lowercase hex characters, no prefix (PRD §10.6 shows bare hex `9f2c…`).
