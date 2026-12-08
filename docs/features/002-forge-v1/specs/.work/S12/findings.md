# S12 findings (checked 2026-11-28; code at d8d6c6d, dependency specs as written on disk)

Code facts are in cases.md §0 (spot-checked again: `internal/storage/local_file_store.go:67-69`,
`internal/cli/execute.go:48-51`, `internal/services/project_service.go:59-61`, `docs/architecture/overview.md:74`,
`docs/architecture/naming.md:13`). Added facts from the wave-1 dependency specs:

## S04 (specs/S04-intent-contract.md)
- `:220-223` `IntentRepository{SaveIntent, FindIntent, IntentExists}`; FindIntent → `fs.ErrNotExist` when missing,
  `*repositories.IntentDecodeError` when malformed (D05 `:52`, no exit code on it).
- `:302` `ErrIntentNotFound` exit 3; `:305` `ErrIntentMalformed` exit 2.

## S05 (spec not written yet; `.work/S05/` notes + appendix test data)
- `.work/S05/appendix/testdata/` will be shipped as `internal/testutil/testdata/specs/` (SPEC-NOTES S05):
  `x_posting_valid.yaml`, `lint_l0_01_cycle.yaml` (adds edge `[record, next_post]`), `lint_l0_01_unreachable.yaml`
  (adds node `archive` kind transform, `in: {row: next_post.out}`, no edges), `lint_l0_02_binding_not_upstream.yaml`
  (draft `in: {row: publish.out}`), `lint_l0_02_unknown_field.yaml` (publish `in: {text: draft.out.body, …}`),
  `broken_bindings.yaml` (`ghost.out`, `draft.text`).
- x_posting_valid has **no node of kind trigger**: the trigger is the top-level `trigger:` block; `next_post` is the only
  node without an incoming edge. Node order: next_post 0, draft 1, guard 2, approve 3, publish 4, record 5.
- Schemas: `out: { schema: PostRow }`; schema objects have `type`, `required`, `properties` (+ maxLength/format/enum).
  DraftPost requires only `text`, so `publish.in.link = draft.out.link` is an optional field.
- `.work/S05/cases.md:15` malformed YAML → exit 2; `:56` Q08 repository decode error type undecided; `:57` path guard in
  service (no requests file). `.work/S05/brief.md:36` `SpecValidationProblem{Path, Message}`.

## S06 (specs/S06-research-artifacts.md)
- `:207` `ResearchRepository`; `:24` R05 FindClaims on a missing file → empty, non-nil list, no error.
- `:25-27` corrupt/unsupported lines → `ErrResearchFileCorrupt` / `ErrUnsupportedResearchVersion` (typed, carry exit codes);
  `:27` other read failures → raw error.

## 06-contracts
- `:21` `forge lint [--file] [--json]` exit 6; `:94` exit 6 `ErrLintFailed`; `:261-270` S12 block; `:26` spec.yaml lives in
  the project root (store rooted at FORGE_PROJECT_DIR, `:136`), intent and research under `.forge/` (`:11`, `:19-20`).
