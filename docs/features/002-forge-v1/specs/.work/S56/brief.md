# S56 brief · version-store-rollback

## Task row (08-workflow.md:81)
| S56 | version-store-rollback | REQ-C07 | S05, S14, S21, S52 | 7 | deep | Owns: `int/services/{version_service,promotion_rule}*`, `int/models/workflow_version.go`, `int/repositories/version_repository*`, `int/apperrors/version_errors.go`, `int/cli/{history,rollback}_command*` |
Implicit (D16): `internal/apperrors/version_errors.go` (already owned). Plus `docs/features/002-forge-v1/built/S56-version-store-rollback.md`.

## REQ-C07 (02-requirements.md:63)
§8.1–8.3 · One immutable live version; spec diff, impact analysis, scoped re-verify, shadow, canary, promote, rollback, history · S52 diff/impact, S56 version store, S63 update flow.

## SPEC-NOTES (S56)
Immutable versions/<semver>/ (spec, lock, prompts, report, meta: hash, cause), live.json pointer, `forge history` (diff, report, trigger), `forge rollback [--to]` pointer swap, promotion rule pure function (>= live on every metric, regressions pass, canary survived).

## Contracts
- §1: `forge history` · `forge rollback [--to vX.Y.Z]` owner S56, no gate.
- §2: `versions/<semver>/…` · `versions/live.json` — version store, writer S56, readers S51, S63. `reports/verify-*.json` readers incl. S56. `forge.lock` (root) readers incl. S56.
- §5 later services: `VersionService` S56 — `RecordVersion`, `History`, `Rollback`, `CanPromote(candidate, live)`.
- §5 S52: `SpecDiffService.Diff(old, new) models.SpecDiff` (S52 spec not written yet → rely on this).
- §5 S05: `SpecService.GetSpec(path) (*models.WorkflowSpec, error)`, `SpecHash(spec) (string, error)`; default spec path `spec.yaml`.
- §5 S21: `ReportRepository.FindReport(relativePath)`, `models.VerifyReport{SpecHash, Verdict, Layers…}`; NodeResult.Metrics map[string]string.
- §5 S14: `ForgeLock` YAML at project root.
- §8: versions semver `vMAJOR.MINOR.PATCH`.
- §3 exit codes 1/2/3/4/5/6.

## PRD
§8.1 one live version, immutable; runs pinned to spec hash, prompt versions, forge.lock.
§8.2 three triggers (user request, monitor alert, research expiry); bump table (patch config, minor prompt/connector/model, major new external effect/autonomy); promotion rule; auto rollback on monitor trip during canary; rollback = pointer swap.
§8.3 forge history timeline with link to spec diff, verify report, trigger; semver meaning.
§17 command table line 792: forge update / history / rollback.

## Answers / decisions
03-answers.json and decisions.md: nothing specific to versions.
