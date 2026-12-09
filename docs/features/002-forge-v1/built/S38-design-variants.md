# S38 · Design variants (built)

**What it is.** The design phase (PRD section 8, phase 2). The architect reads the signed intent and the research once
(the base run), then proposes 2 or 3 spec variants, each in its own fork of that session: `a` conservative, `b` balanced,
`c` autonomous. Forge alone checks and writes each variant: strict proposal check (one repair in the same session),
`spec.yaml`, lint, isolated review, projected monthly cost and the weighted design score. The user picks one variant;
the pick is the `variant_picked` gate and copies the variant's spec to `.forge/spec.yaml`. `forge diff a b` compares two variants.

**Commands** (registered by wire-wave 5, S45; this spec builds the command constructors only)
- `forge design [--variants 2|3] [--answers <file>] [--no-pick] [--json]`: propose, show the table, ask which to pick.
  `--no-pick` only proposes; `--answers` answers the pick question from a file (slot `variant`); `--json` prints one
  `DesignResultDTO` and sends the question to stderr. `--no-pick` with `--answers` is exit 2.
- `forge design pick <a|b|c> [--json]`: pick a saved variant.
- `forge diff <a> <b> [--json]`: side-by-side scores, criteria, cost, approvals, lint, review, node and edge differences.

**Files by layer**
- `internal/models/design_variant.go`: `VariantProposal`, `VariantRecord`, `VariantLint`, `DesignVariant`, `DesignOutcome`,
  `VariantDiff`, `NodeFieldChange`, letters, styles and schema versions.
- `internal/apperrors/design_errors.go`: `ErrVariantNotFound` (3), `ErrVariantFileCorrupt` (2), `ErrVariantChanged` (4),
  `ErrVariantNotPickable` (6), `ErrNoPickableVariant` (6), `ErrVariantProposalInvalid` (9), `ErrDesignAgentStopped` (9),
  `ErrLoadingDesignInput` (1), `ErrLoadingVariant` (1), `ErrSavingVariant` (1), `ErrDesignInternal` (1).
- `internal/assets/schemas/variant_proposal.schema.json` + `internal/assets/design_schema_assets.go`: the draft-07 output schema.
- `internal/repositories/variant_repository.go`: `VariantRepository` (strict JSON load, atomic two-space JSON save, `DeleteVariant`).
- `internal/services/design_service.go`: `DesignService`, `DesignServiceDependencies`, `NewDesignService`, the four feature
  functions `ProposeVariants`, `RunDesign`, `PickVariant`, `DiffVariants`, and their helpers below them in call order
  (inputs, run id, prompts, proposal check and repair, lint/review/cost/score, pick question, variant loading, diff).
- `internal/services/design_service_guards.go`: count, letter, different letters, pickable, some pickable, unchanged hash.
- `internal/dtos/design_dto.go`, `internal/mappers/design_mapper.go`: table texts (cost, approvals, lint, review), the variant
  line shared by the table and the pick question (`ToVariantLineText`), pick and diff DTOs. When nothing is pickable the
  text output ends after the table: no `recommended:` line and no `pick one with` hint.
- `internal/cli/design_command.go`, `internal/cli/diff_command.go`.

**Rules**
- Count 2 or 3, checked before `StartPhase(design)`; a `StartPhase` error comes back unchanged and nothing is touched.
- After `StartPhase` every failure blocks the design phase with `design run <run id> failed: <error code>` and returns the
  original error (a failing `BlockPhase` is logged only). A failure before the run id exists (inputs, profile, random
  source) uses `design run failed: <error code>`.
- Every old file of `a`, `b` and `c` is deleted before the first agent call. Run id: `run-<UTC yyyymmddThhmmss>-<6 hex>`.
- Prompts quote every file or model value as `json.Marshal` output inside `<data name="…">` blocks; the lint rule list is sorted by id.
- Proposal problems use the exact §4.5 texts; text fields are counted in runes after trimming, control characters are refused.
  An edge without exactly two entries is the problem `spec: edges[<i>]: must have exactly 2 entries`.
- A failed lint is kept (`lint.json` `passed: false`) and the run goes on; other lint, review and cost errors stop the run.
  Cost that cannot be projected is `cost unknown` (nil projection to scoring).
- `variant.json` is written last; a variant without it is "not found".
- Pick order: letter, the four JSON files (missing → exit 3, corrupt → exit 2, unreadable → exit 1), `spec.yaml` (missing → exit 3),
  hash equal to record and review (exit 4), lint passed (exit 6); then gate → `spec.yaml` → complete phase.
- Logs carry only run ids, letters, counts, hashes and error codes.

**Data on disk** (under `.forge/`): `variants/<x>/spec.yaml`, `lint.json`, `review.json`, `score.json`, `variant.json`;
`spec.yaml` after a pick; one `design_variants_proposed` audit entry per successful run.

**How to try it.**
`go test ./internal/repositories/ -run Variant -count=1`,
`go test ./internal/services/ -run 'Design|ProposeVariants|RunDesign|PickVariant|DiffVariants|CheckProposal|RepairPrompt|PickAndDiff' -count=1`,
`go test ./internal/mappers/ ./internal/cli/ -run 'Design|Diff' -count=1`.
End to end (`forge design --answers`, `forge diff a b`, `forge design pick c` refused) after S45 wires the service and commands.

**Wiring (later).** S45 builds `services.NewDesignService(services.DesignServiceDependencies{…})` and registers
`newDesignCommand` and `newDiffCommand` on the root, and adds the e2e rows T47–T49.
