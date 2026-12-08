# S47 brief · l4-traceability
Task row (08-workflow.md:70): S47 | l4-traceability | REQ-F08 | depends S04, S05, S06, S21 | wave 6 | deep |
Owns `int/services/traceability_service*`, `int/repositories/traceability_repository*`.
REQ-F08 (02-requirements.md:22): matrix (unknown != pass); fail-closed matrix tests.
SPEC-NOTES S47: traceability.json: SC -> tests/judges/ledger assertions; unknown never pass; adopted gap must map to node + exercising test else L4 fails.
PRD §10.4 (00-prd.md:633-641): SC1..SCn map to tests and judges, status pass/fail/unknown, unknown never pass; gap re-check: adopted gap -> node exists + test exercises it, else L4 fails. §10.1 L0-07 "at least one node and one test".
Contracts: 06-contracts §2 `traceability.json` JSON TraceabilityMatrix, owner S47, readers S48, S54. §5 later services: `TraceabilityService` S47 `BuildMatrix(ctx) (*models.TraceabilityMatrix, error)`.
Deps used: S21 models.TraceabilityMatrix/TracedCriterion/CoverRef/CoverKind*/CheckStatus*/LayerResult/CriterionResult, services.AggregateCriterionStatus/CombineCheckStatuses/NormalizeCheckStatus/EffectiveLayerStatus. S04 IntentService.GetIntent, SuccessCriterion{ID,Text,Check,Rubric}, CriterionCheck* consts. S05 SpecService.GetSpec(""), SpecNode.Covers/RateLimit/Rules/Verify. S06 ResearchRepository.FindGaps, Gap{ID,ClaimIDs,Decision}, GapDecision* consts, ResearchGapsFile, ErrResearchFileCorrupt, ErrUnsupportedResearchVersion, NewErrLoadingResearch.
Ownership gap: no apperrors file in Owns -> request `internal/apperrors/traceability_errors.go` (same as S22 fix in REFINEMENTS).
Safety 05-arch §8.1 fail closed.
