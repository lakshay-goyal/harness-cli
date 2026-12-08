# S30 brief · research-facets

## Task row (08-workflow.md:53)
| id | slug | requirements | depends on | wave | tier | Owns |
|---|---|---|---|---|---|---|
| S30 | research-facets | REQ-F02, REQ-NF01, REQ-SAFE06 | S03, S04, S06, S07, S08 | 4 | deep | `int/services/research_facet_*`, `int/models/facet_progress.go`, `int/repositories/facet_progress_repository*`, `int/assets/schemas/facet_claims.schema.json`, `int/assets/research_schema_assets.go`, `int/apperrors/research_run_errors.go` |

Plus `docs/features/002-forge-v1/built/S30-research-facets.md` (08-workflow.md:17-18).

## Assignment (from the orchestrator)
ResearchFacetService: six facets (PRD §9.1) run in parallel via services.RunBounded under the researcher
profile with web tools, one token budget per facet, strict claims output schema, claims appended to
claims.jsonl with status unverified, facet progress in research/facets.json so a crash resumes only
unfinished facets (NF01), cancel one = cancel all children, fetched content treated as data, the researcher
write allowlist (.forge/research/** only). No command (pipeline S69 owns `forge research`); expose the service.

## Requirement cards (02-requirements.md)
- REQ-F02 (§9.1–9.2): parallel faceted research produces cited claims.jsonl; separate verifier checks quotes (S31). Build: six facet subagents with budgets. Keep: budget/abort tests.
- REQ-NF01 (§15, §6): resumability; "durable facet progress". Keep: crash-mid-phase tests.
- REQ-SAFE06 (§9.3 research risk): fetched content is untrusted data; researcher write allowlist; single low-credibility source can't be load-bearing (S31). Keep: injection-fixture tests.

## Answers and decisions that apply
- 03-answers Q02 / decisions D02: agent core is the Claude Agent SDK behind sidecars; Go speaks only adapters.
- D06: goroutines only in sidecar, adapters, services.RunBounded; all cancelled by context.
- D08: researcher model claude-opus-5-5 (profile default).
- D11: research notes in .work/S30/research.md. D12: SDK names from official docs.

## Contracts depended on (06-contracts.md)
- §2: `research/claims.jsonl` JSONL Claim (S06 repo; S30 writes); `research/facets.json` JSON facet progress (S30 owns, S30 reads).
- §3 exit codes: 1 internal, 4 conflict, 5 gate not passed, 7 blocked, 9 dependency, 10 cancelled.
- §5 S02: `FileStore.AppendFile/ListFiles/DeleteFile`; `RunBounded(ctx, tasks, workerLimit) []error`.
- §5 S03: `PhaseService{CurrentState, StartPhase, RecordGate, CompletePhase, BlockPhase, AddBuildCost, AppendAudit}`; `GateRecord{Gate, Decision, ...}`; gate `intent_signed`.
- §5 S04: `IntentContract` (+ `Signature *IntentSignature{SignedBy, SignedAt, ContentHash}`).
- §5 S06: `Claim`, `ClaimSource`, `ResearchRepository{AppendClaims, FindClaims, ReplaceClaims, ...}`.
- §5 S07: `CoreAdapter.Run(ctx, AgentRunRequest, EventSink) (AgentRunResult, error)`; `AgentRunRequest` fields; `AgentRunResult.StopReason completed|max_turns|budget|aborted|error`; `Usage.CostUSD`; `EventSink`.
- §5 S08: `AgentProfile{Name researcher, Model, AllowedTools, WriteAllowlist, MaxTurns, TokenBudget, ...}`; `ProfileRepository.FindProfile(name)`.
- §5 "Later services": `ResearchFacetService.RunFacets(ctx, intent) ([]models.Claim, error)` (S30).
- §8: claim ids `C1…`; run ids `run-<UTC yyyymmddThhmmss>-<6 hex>`.

## Architecture rows (05-architecture.md)
- §3.2 never edit hot spots; §3.4 commands take services (none here); §3.6 fakes per domain (no testutil file owned → fakes live in test files).
- §6 concurrency: RunBounded for research facets; cancel through context.
- §7 JSON writes atomic; JSONL via AppendFile; every format has schema_version.
- §8.1 fail closed; §8.2 fetched/model text is data, quoted in a delimited block, never selects tools.
- §9 phase shape: StartPhase/CompletePhase are run by the phase owner (S69 for research).
