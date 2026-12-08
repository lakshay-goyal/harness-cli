# S06 brief · research-artifacts

## Task row (08-workflow.md:29)
| S06 | research-artifacts | REQ-F02, REQ-F03 | depends S02 | wave 1 | standard |
Owns: `internal/models/{claim,gap,reference_workflow}.go`, `internal/repositories/research_repository*`,
`internal/apperrors/research_errors.go`, `internal/testutil/research_fakes.go` (+ built/S06-research-artifacts.md).

## Orchestrator note (SPEC-NOTES.md:15)
Claim/ClaimSource/ReferenceWorkflow/Gap/GapList (§9.2 line round-trips); ResearchRepository: claims.jsonl
append+replace, reference.json, gaps.json, brief.md; corrupt JSONL line → error with line number, never skip.

## REQ cards (02-requirements.md)
- REQ-F02 (§9.1–9.2): faceted research produces cited claims.jsonl; separate verifier checks quotes. S06 part: claim model + schema tests.
- REQ-F03 (§9.3): gap analysis adopt/reject/defer; rejected must blocks unless overridden; override logged. S06 part: Gap/GapList model + storage. Guards are S37, audit is S03.

## Decisions that apply
D01 yaml only in repositories (not needed: all JSON). D04 parallel safety. D09 REQ- prefix. D11 research. 
05-architecture §7: JSONL appended with FileStore.AppendFile (S02); other writes atomic WriteFile; every stored format has schema_version.

## Contracts (06-contracts.md)
§2 files: research/claims.jsonl (S06 repo; writers S30,S31; readers S23,S33,S37,S38,S65), research/reference.json (S06 repo, S37),
research/gaps.json (S06 repo, S37), research/brief.md (generated, S37).
§3 exit codes: 1 internal, 3 not found. §5 S06 block (Claim, ClaimSource, ReferenceWorkflow/ReferenceStep, Gap, GapList, ResearchRepository).
§5 S02: FileStore.AppendFile / ListFiles / DeleteFile. §8 ids: C1…, G1….
Downstream users: S23 lint (Claims []models.Claim), S30 RunFacets, S31 VerifyClaims, S33 scoring, S37 GapService, S65 claims recheck.
