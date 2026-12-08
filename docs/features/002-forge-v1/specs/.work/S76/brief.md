# S76 brief · bench-production-contribution

## Task row (08-workflow.md:103)
| S76 | bench-production-contribution | REQ-C17, REQ-SAFE09 | depends S13, S51, S55, S59 | wave 12 | deep |
Owns: `int/services/{bench_contribution_service,anonymizer}*`, `int/models/bench_contribution.go`,
`int/repositories/bench_contribution_repository*`, `int/requests/bench_contribute_request*`,
`int/dtos/bench_contribution_dto.go`, `int/mappers/bench_contribution_mapper*`, `int/cli/bench_contribute_command*`.
Implicit (WRITER-BRIEF §7, D16): `internal/apperrors/bench_contribution_errors.go`; `internal/testutil/bench_contribution_fakes.go` allowed (05-arch §3.2 item 6).

## Requirement cards (02-requirements.md)
- REQ-C17 (:77) §11.3 production feedback — "Real-world failures, anonymized and with consent, become new ForgeBench tasks". Build: draft task, persona and oracle built from a failed run and its regression fixture, written for human review. Keep working: draft passes the bench task checks; fixture-to-oracle mapping tests.
- REQ-SAFE09 (:55) §14 data handling, §11.3 — "ForgeBench tasks taken from production are anonymized and need opt-in". Build: contribution only with explicit consent; secrets and personal data removed before anything is written; the user reviews the draft. Keep working: refusal without consent; anonymizer tests on seeded PII and secrets; nothing written on refusal.

## Decisions
- decisions.md D27 (wave 12 covers PRD gaps incl. "production failures → ForgeBench tasks §11.3/§14"); D28 (wave-12 rules; wiring by S85, wave 13).
- GAP-BRIEF.md §S76 (:38-46): input failed run (S51) + fixture (S55); output a draft S59-format folder under a contributions folder; never into internal/assets/bench; never sent anywhere; consent every time (flag/answer) else nothing read or written; anonymizer = S13 + emails, phones, names from intent inputs, URLs with tokens; untrusted text stays data; draft must pass S59's task checks.

## PRD
- 00-prd.md:706 "Production feedback: real-world failures, anonymized and with consent, become new ForgeBench tasks."
- 00-prd.md:815 "ForgeBench tasks taken from production are anonymized and require opt-in."
- 00-prd.md:812-813 user data stays local.

## Contracts relied on
- 06-contracts.md §2: `deploy/runs.jsonl` (S51), `regressions/<run-id>.json` (S55), `intent.yaml` (S04), `spec.yaml` (S05). No contributions row yet → this spec adds `contributions/bench/<task-id>/`.
- §3 exit codes 1–6 (no new code). §8 run id format `run-<UTC yyyymmddThhmmss>-<6 hex>`.
- §5 S13 `SecretScanner`, `RedactText`; later services table (S51 DeployService, S55 MonitorService).
- §9 bench files: persona with `gates:` (S59, D25).
- 05-architecture.md §3.2 hot spots (never edit), §7 (FORGE_DIR, atomic writes, yaml only in repositories), §8 safety 1-3.
