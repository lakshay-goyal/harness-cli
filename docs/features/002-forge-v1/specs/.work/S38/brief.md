# S38 brief · design-variants
Row (08-workflow.md:61): S38 | design-variants | REQ-F11, REQ-NF03 | deps S03, S05, S07, S12, S19, S22, S32, S33 | wave 5 | deep |
Owns: int/models/design_variant.go, int/services/design_service*, int/repositories/variant_repository*,
int/assets/schemas/variant_proposal.schema.json, int/assets/design_schema_assets.go, int/apperrors/design_errors.go,
int/dtos/design_dto.go, int/mappers/design_mapper*, int/cli/{design,diff}_command*  (+ built/S38-design-variants.md)
No requests/ file owned → shape checks are service guards (S14 precedent, REFINEMENTS S14).
SPEC-NOTES S38: architect (plan mode), 2–3 variants conservative/balanced/autonomous in sessions forked via CoreAdapter.Fork,
strict proposal schema, each linted (full rule list injected), reviewed (S32), scored (S33), costed (S22); variants/<x>/;
forge design, forge diff a b (score breakdown, nodes, cost, approvals/week, lint/review), forge design pick <x> → spec.yaml + variant_picked; failing-lint variant can't be picked.
REQ-F11 (02-req:25) §8 phase 2: 2–3 variants in forked sessions, weighted scoring; variant service over Fork; diff; pick gate. Tests: scripted-core variant tests.
REQ-NF03 (02-req:38) §15 §5.2: projected run cost shown at the design gate.
PRD 00-prd.md:341-354 (§8 phase 2): architect plan mode, writes only to spec; A conservative (draft-only, human sends), B balanced (auto-send after N approved runs), C aggressive (full auto w/ monitors); reviewer + L0 lint before the user sees it; gate user picks. CLI demo 00-prd.md:771-775 (score, $/mo, approvals/wk). 00-prd.md:790 `forge diff a b`.
Contracts: §1 `forge design [--variants 2|3]` · `forge design pick <a|b|c>` · `forge diff <a> <b>` gate variant_picked.
§2 variants/<a|b|c>/spec.yaml, score.json, review.json, lint.json (S38 writes/reads); spec.yaml S05 repo, S38 writes.
§5 DesignService ProposeVariants(ctx,count) ([]models.DesignVariant, error); PickVariant(letter) error; DiffVariants(a,b) (models.SpecDiff, error)
  CONFLICT: models/spec_diff.go owned by S52 (wave 6) → S38 cannot use SpecDiff → own models.VariantDiff.
§8 variants a|b|c; run ids run-<UTC yyyymmddThhmmss>-<6 hex>.
Deps (§4 of written specs):
- S03 PhaseService StartPhase/RecordGate/CompletePhase/BlockPhase/AppendAudit; PhaseDesign, GateVariantPicked, GateDecisionApproved; ErrPhaseOutOfOrder/ErrPhaseNotRunning (5).
- S05 SpecRepository SaveSpec/FindSpec/SpecExists; SpecService GetSpec, CheckSpec(spec) (pure, "S38 checks variants before saving"), SpecHash; WorkflowSpecSchemaJSON.
- S07 CoreAdapter Run/Fork; AgentRunRequest (OutputSchemaJSON json.RawMessage, ResumeSessionID); StopReasonCompleted; ErrCoreUpstream (9); EventSink.
- S08 ProfileService GetProfile("architect"), GetSystemPrompt; architect write allowlist .forge/spec.yaml, .forge/variants/**.
- S12 SpecLintService.LintSpec(path) returns report AND ErrLintFailed(6); lintrules.Rule ID()/Title(); path relative, no "..".
- S19 services.Prompter Ask(Question) (Answer, error); cli.NewTerminalPrompter(in,out); adapters.NewAnswerFilePrompter(path); ErrPromptInputClosed 10.
- S22 CostService.ProjectMonthlyCost(spec,intent) (CostProjection, error); ErrCostNotProjectable(2) → unknown cost.
- S32 SpecReviewService.ReviewSpec(ctx, specPath) (models.SpecReview, error); verdict pass|fix; findings block/major/minor.
- S33 DesignScoringService.ScoreVariant(spec,intent,claims,*CostProjection) models.DesignScore (Total, Criteria, ApprovalsPerWeek, ApprovalsKnown, OneTimeApprovals, MonthlyCostUSD, CostKnown).
- S06 ResearchRepository FindClaims/FindReference/FindGaps (missing → empty / fs.ErrNotExist). S04 IntentRepository.FindIntent.
Safety 05-arch §8: fail closed; model text is data; judges isolated (S32 does it). §6: sequential unless RunBounded.
