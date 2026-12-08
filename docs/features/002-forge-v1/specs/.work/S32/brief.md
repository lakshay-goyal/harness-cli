# S32 brief · spec-reviewer-subagent
## Task row (08-workflow.md:55)
| S32 | spec-reviewer-subagent | REQ-F11 | S05, S07, S08, S18 | 4 | standard | `int/models/spec_review.go`, `int/services/spec_review_service*`, `int/assets/rubrics/spec_review.md`, `int/assets/schemas/spec_review.schema.json`, `int/assets/spec_review_assets.go` |
Plus built/S32-spec-reviewer-subagent.md. No apperrors file, no repository, no command owned.
## Cards / PRD
- REQ-F11 (§8 phase 2): variants are linted and reviewed before the user sees them (PRD line 343-344: "a spec reviewer (a review subagent with a JSON verdict) and the L0 lint both run on it").
- PRD §4 pattern table (line 114): review-subagent = locked-down one-shot child, instructions replaced by a rubric and a strict JSON findings schema (codex); verdict parsed and folded back as a tagged record.
## Answers / decisions
- Q03/D03 judges via codex exec, fallback fresh Claude (FellBack). 05-architecture §5 (judges never see builder sessions), §8.5.
## Contracts
- 06-contracts §5 later: SpecReviewService.ReviewSpec(ctx, specPath) (models.SpecReview, error).
- §2: variants/<x>/review.json written by S38 (S32 only returns the record).
- S05 SpecService.GetSpec / SpecHash, errors ErrSpecNotFound(3) ErrLoadingSpec(1) ErrSpecMalformed(2) ErrSpecUnhashable(2) ErrInvalidInput.
- S07 JudgeAdapter/JudgeRequest{RunID, RubricText, MaterialsJSON json.RawMessage, OutputSchemaJSON, Model}/JudgeResult{VerdictJSON, ModelFamily, FellBack, Usage}; ErrCoreUpstream(9); ctx errors raw.
- S08 ProfileService.GetProfile(name) (ProfileSpecReviewer="spec_reviewer", model claude-sonnet-5-5, readonly, Read, ReadDenylist judge/**, sessions/**).
