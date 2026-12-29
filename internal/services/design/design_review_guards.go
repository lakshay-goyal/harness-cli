package design

import (
	"context"
	"strings"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Review block flow texts and the score tie window.
const (
	blockOverrideQuestionID   = "design.review_block_override"
	blockOverrideQuestionSlot = "reason"
	blockOverrideAskLine      = "Type a reason to continue anyway, or leave blank to stop."
	blockApprovalSummary      = "the approval rule cannot be overridden"
	scoreWithinTolerance      = 0.02 + 1e-9
)

// variantBlocked reports whether the review has a block finding that no override cleared.
func variantBlocked(variant designmodels.DesignVariant) bool {
	return hasBlockFinding(variant.Review) && strings.TrimSpace(variant.Review.OverrideReason) == ""
}

// variantPickable reports whether a variant can be picked: lint passed and no unoverridden block remains.
func variantPickable(variant designmodels.DesignVariant) bool {
	return variant.Lint.Passed && !variantBlocked(variant)
}

// withReviewBlockState fills the reported block state fields from the review.
func withReviewBlockState(variant designmodels.DesignVariant) designmodels.DesignVariant {
	variant.Blocked = variantBlocked(variant)
	variant.OverrideReason = variant.Review.OverrideReason
	return variant
}

// hasBlockFinding reports whether the review holds at least one block finding.
func hasBlockFinding(review designmodels.SpecReview) bool {
	return len(blockFindings(review)) > 0
}

// blockFindings returns the block findings of a review in order.
func blockFindings(review designmodels.SpecReview) []designmodels.SpecReviewFinding {
	findings := []designmodels.SpecReviewFinding{}
	for _, finding := range review.Findings {
		if finding.Severity == designmodels.SpecReviewSeverityBlock {
			findings = append(findings, finding)
		}
	}
	return findings
}

// summarizeFindings writes one line per finding for the override question and errors.
func summarizeFindings(findings []designmodels.SpecReviewFinding) string {
	lines := []string{}
	for _, finding := range findings {
		lines = append(lines, formatBlockFinding(finding))
	}
	return strings.Join(lines, "\n")
}

// formatBlockFinding is one finding line: id, node, problem and fix.
func formatBlockFinding(finding designmodels.SpecReviewFinding) string {
	nodeText := finding.Node
	if nodeText == "" {
		nodeText = "spec"
	}
	return "  " + finding.ID + " [" + nodeText + "] " + finding.Problem + " -> " + finding.Fix
}

// isApprovalBlockFinding reports whether a finding is about the signed approval rule, which can never be overridden.
// The reviewer's typed category decides it, never the wording of the finding.
func isApprovalBlockFinding(finding designmodels.SpecReviewFinding) bool {
	return finding.Category == designmodels.SpecReviewCategoryApprovalRule
}

// confirmBlockedVariants stops on a remaining block, or asks a person for a typed reason saved as a gate record.
func (service *DesignServiceImpl) confirmBlockedVariants(variants []designmodels.DesignVariant, prompter types.Prompter) ([]designmodels.DesignVariant, error) {
	updated := append([]designmodels.DesignVariant{}, variants...)
	for index := range updated {
		if err := service.confirmOneBlockedVariant(&updated[index], prompter); err != nil {
			return updated, err
		}
	}
	return updated, nil
}

// confirmOneBlockedVariant stops on one variant's block, or records the person's override reason.
func (service *DesignServiceImpl) confirmOneBlockedVariant(variant *designmodels.DesignVariant, prompter types.Prompter) error {
	if !variantBlocked(*variant) {
		return nil
	}
	blocks := blockFindings(variant.Review)
	for _, finding := range blocks {
		if isApprovalBlockFinding(finding) {
			return designerrors.NewErrDesignBlockedByReview(variant.Record.Letter, blockApprovalSummary+": "+formatBlockFinding(finding))
		}
	}
	summary := summarizeFindings(blocks)
	if prompter == nil || !prompteradapters.AsksPerson(prompter) {
		return designerrors.NewErrDesignBlockedByReview(variant.Record.Letter, strings.TrimSpace(summary))
	}
	question := sharedmodels.Question{
		ID: blockOverrideQuestionID, Slot: blockOverrideQuestionSlot, Kind: sharedmodels.QuestionKindFreeText,
		Text: "The reviewer blocked variant " + variant.Record.Letter + ":\n" + summary + "\n" + blockOverrideAskLine,
		Why:  "Continuing with a block needs a typed reason, saved in the gate records.",
	}
	answer, err := prompter.Ask(question)
	if err != nil {
		return err
	}
	reason := ""
	if len(answer.Values) > 0 {
		reason = strings.TrimSpace(answer.Values[0])
	}
	if reason == "" {
		return designerrors.NewErrDesignBlockedByReview(variant.Record.Letter, strings.TrimSpace(summary))
	}
	return service.recordBlockOverride(variant.Record.Letter, reason, variant)
}

// recordBlockOverride saved the typed reason on the variant review and as a gate record.
func (service *DesignServiceImpl) recordBlockOverride(letter string, reason string, variant *designmodels.DesignVariant) error {
	now := service.clock()
	variant.Review.OverrideReason = reason
	variant.Review.OverriddenAt = &now
	if err := service.variantRepository.SaveVariantReview(letter, &variant.Review); err != nil {
		return designerrors.NewErrSavingVariant(letter, service.variantRepository.VariantFilePath(letter, designVariantReviewFileName), err)
	}
	gate := sharedmodels.GateRecord{
		Gate: sharedmodels.GateReviewBlockOverride, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser,
		Note: "variant " + letter + " override: " + reason,
	}
	if err := service.phaseService.RecordGate(gate); err != nil {
		return err
	}
	*variant = withReviewBlockState(*variant)
	service.logger.Info("review block overridden", "letter", letter, "reason", reason)
	return nil
}

// repairBlockFinding runs one repair model call with the block findings, then lint and review again.
func (service *DesignServiceImpl) repairBlockFinding(ctx context.Context, run designRun, letter string, linted lintedProposal, review designmodels.SpecReview) (lintedProposal, designmodels.SpecReview, error) {
	blocks := blockFindings(review)
	if len(blocks) == 0 {
		return linted, review, nil
	}
	prompt, err := buildReviewRepairPrompt(letter, run, blocks, linted.accepted.proposal.Spec)
	if err != nil {
		return linted, review, err
	}
	card := service.designTaskCard(run, "plan_design: repair the reviewer block in variant "+letter, designTaskReturnSpecPatch)
	request := service.buildAgentRequest(run, run.runIdentifier+"-"+letter+"-review-repair",
		shared.PrependTaskCard(card, prompt), assets.SpecPatchSchemaJSON)
	eventadapters.EmitRepair(service.eventSink, request.RunID, "variant "+letter+": "+blocks[0].Problem, 1)
	result, err := shared.RunModelCall(ctx, service.coreAdapter, request, types.ModelRoleDesignRepair,
		shared.ThinkingTaskPlanDesign, service.eventSink, service.clock, service.phaseService, service.logger)
	if err != nil {
		return linted, review, err
	}
	if result.StopReason != coreadapters.StopReasonCompleted {
		service.logger.Warn("review repair stopped", "letter", letter, "stop_reason", result.StopReason)
		return linted, review, nil
	}
	patchedSpec, problems := service.checkPatchResponse(run, linted.accepted.proposal.Spec, result.StructuredOutputJSON)
	if len(problems) > 0 {
		service.logger.Warn("review repair rejected", "letter", letter, "problems", len(problems))
		return linted, review, nil
	}
	repaired := acceptedProposal{
		proposal: linted.accepted.proposal, sessionIdentifier: sessionToResume(result, request),
		attempts: linted.accepted.attempts + 1, costUSD: linted.accepted.costUSD + result.Usage.CostUSD,
		unknownCostTokens: linted.accepted.unknownCostTokens + shared.UnknownCostTokensOf(result.Usage),
		costQuality:       shared.MergeCostQuality(linted.accepted.costQuality, shared.CostQualityOf(result.Usage)),
		schemaNote:        linted.accepted.schemaNote,
	}
	repaired.proposal.Spec = patchedSpec
	saved, err := service.saveAndLintProposal(run, letter, repaired)
	if err != nil {
		return linted, review, err
	}
	newReview, err := service.reviewVariant(ctx, letter, saved.specPath)
	if err != nil {
		return linted, review, err
	}
	return saved, newReview, nil
}

// buildReviewRepairPrompt writes the small repair prompt: the signed request, the current design and the failed block
// findings.
func buildReviewRepairPrompt(letter string, run designRun, findings []designmodels.SpecReviewFinding, currentSpec *designmodels.WorkflowSpec) (string, error) {
	var prompt strings.Builder
	prompt.WriteString(shared.ProductLine(run.framework) + "\n")
	prompt.WriteString("variant: " + letter + " · review repair\n")
	prompt.WriteString("Fix only these reviewer block findings and return a small patch {\"changes\":[...]} through the output schema.\n")
	prompt.WriteString(writeNoFilePromptLine + "\n")
	if err := writeDataBlock(&prompt, "intent", run.inputs.Intent); err != nil {
		return "", designerrors.NewErrDesignInternal("prompt", err)
	}
	if err := writeDataBlock(&prompt, "current_spec", currentSpec); err != nil {
		return "", designerrors.NewErrDesignInternal("prompt", err)
	}
	if err := writeDataBlock(&prompt, "findings", findings); err != nil {
		return "", designerrors.NewErrDesignInternal("prompt", err)
	}
	return prompt.String(), nil
}
