# S37 brief · gap-analysis

## Task row (08-workflow.md)
| S37 | gap-analysis | REQ-F03 | S03, S06, S07, S19 | wave 5 | deep | `int/services/{gap_service,brief_renderer}*`, `int/assets/schemas/reference_and_gaps.schema.json`, `int/assets/gap_schema_assets.go`, `int/apperrors/gap_errors.go`, `int/dtos/gap_dto.go`, `int/mappers/gap_mapper*`, `int/cli/gaps_command*` |
Plus `docs/features/002-forge-v1/built/S37-gap-analysis.md`.

Not owned (notable): no `int/requests/*`, no `int/models/*` (models come from S06), no `int/testutil/*` fakes file.

## Requirement card
REQ-F03 (PRD §9.3): gap analysis with adopt / reject / defer; a rejected *must* blocks unless overridden, and the override is logged.
What we build: reference workflow from verified claims; must/should/could gaps; decision gate; audit log.
How we keep it working: guard tests (rejected must blocks; override writes audit entry).

## PRD
- §9.3: reference workflow = ordered steps linked to claims; gaps tagged must (legal, ToS, data-loss risk), should (quality or reliability), could (nice to have); each gap adopted, rejected with the user's reason recorded, or deferred; rejected must blocks the build unless the user explicitly overrides; override goes in the audit log.
- §8 phase 1: "Only verified claims can shape the reference workflow"; gate "User acknowledges each gap: adopt, reject, or defer"; out: brief.md, claims.jsonl, reference workflow, gap analysis.
- §9.2: unsupported claims are downgraded to unverified and can't drive design.
- §9.3 research risk: fetched content stays data; researcher has no write tools beyond .forge/research/.
- §13: CLI shows "gaps vs your request: must … should …" then "? Adopt all 3?".
- §10.4: adopted gaps are re-checked at L4 (S47 reads gaps.json).

## Answers / decisions
- D02 polyglot sidecars; D04 parallel safety; D05 command constructors take service interfaces; D08 models (researcher claude-opus-5-5); D11 research; D12 SDK names from docs.

## Contracts used (06-contracts.md)
- §1 `forge gaps [--json]` · `forge gaps decide [--answers file]` (S37), gate `gaps_acknowledged`.
- §2 files: `research/reference.json` (S06 repo, S37 writes), `research/gaps.json` (S06 repo, S37 writes), `research/brief.md` (S37), `audit.jsonl` (S03, S37 reads/appends via AppendAudit), `research/claims.jsonl` (reader).
- §3 exit codes: 7 `ErrMustGapRejected`.
- §5 S03 PhaseService (StartPhase, RecordGate, CompletePhase, BlockPhase, AddBuildCost, AppendAudit, CurrentState), AuditEntry, GateRecord.
- §5 S04 IntentRepository; §5 S06 Claim, ReferenceWorkflow, ReferenceStep, Gap, GapList, ResearchRepository.
- §5 S07 CoreAdapter.Run, AgentRunRequest, AgentRunResult, EventSink, Usage.
- §5 S08 ProfileRepository.FindProfile("researcher").
- §5 S19 Question, Answer, Prompter; cli.NewTerminalPrompter, adapters.NewAnswerFilePrompter.
- §5 later services: `GapService` `AnalyzeGaps(ctx) (*models.GapList, error)`; `DecideGaps(prompter) error`.
- §8 ids `G1…`, `C1…`, run ids `run-<UTC yyyymmddThhmmss>-<6 hex>`.
- 05-architecture §8 safety, §9 phase shape.
