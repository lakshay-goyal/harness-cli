package designmappers

import (
	"fmt"
	"strings"

	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/models/designmodels"
)

// Fixed texts of the design output (spec S38 §4.9).
const (
	pickedSpecDisplayPath = ".forge/spec.yaml"
	variantPickedGateName = "variant_picked"
	costUnknownText       = "cost unknown"
	approvalsUnknownText  = "approvals unknown"
	passText              = "pass"
)

// ToDesignResultDTO maps the outcome of forge design. SpecPath is set only when a variant was picked.
func ToDesignResultDTO(outcome designmodels.DesignOutcome) designdtos.DesignResultDTO {
	resultDTO := designdtos.DesignResultDTO{
		DesignRunID: outcome.DesignRunID,
		Variants:    []designdtos.VariantSummaryDTO{},
		Recommended: outcome.Recommended,
		Picked:      outcome.Picked,
	}
	for _, variant := range outcome.Variants {
		resultDTO.Variants = append(resultDTO.Variants, ToVariantSummaryDTO(variant))
	}
	if outcome.Picked != "" {
		resultDTO.SpecPath = pickedSpecDisplayPath
	}
	return resultDTO
}

// ToVariantSummaryDTO maps one variant to a table row with its cost, approvals, lint and review texts.
func ToVariantSummaryDTO(variant designmodels.DesignVariant) designdtos.VariantSummaryDTO {
	summaryDTO := designdtos.VariantSummaryDTO{
		Letter:        variant.Record.Letter,
		Style:         variant.Record.Style,
		Title:         variant.Record.Title,
		Score:         variant.Score.Total,
		CostText:      costUnknownText,
		ApprovalsText: approvalsText(variant.Score),
		LintText:      lintText(variant.Lint),
		ReviewText:    reviewText(variant.Review),
		Pickable:      variant.Lint.Passed,
		SchemaNote:    variant.SchemaNote,
	}
	if variant.Score.CostKnown {
		monthlyCostUSD := variant.Score.MonthlyCostUSD
		summaryDTO.MonthlyCostUSD = &monthlyCostUSD
		summaryDTO.CostText = fmt.Sprintf("$%.2f/mo", monthlyCostUSD)
	}
	if variant.Spec != nil {
		summaryDTO.NodeCount = len(variant.Spec.Nodes)
	}
	return summaryDTO
}

// ToVariantLineText is the §4.8 variant line after the letter and style: score, cost, approvals, lint and review.
// The design table and the pick question both use it, so the two always match. When Forge corrected schema names, the
// line ends with the note that says so.
func ToVariantLineText(summary designdtos.VariantSummaryDTO) string {
	lineText := fmt.Sprintf("score %.2f  %s  %s  lint %s  review %s",
		summary.Score, summary.CostText, summary.ApprovalsText, summary.LintText, summary.ReviewText)
	if summary.SchemaNote == "" {
		return lineText
	}
	return lineText + "  " + summary.SchemaNote
}

// ToVariantDiffDTO maps a comparison of two variants. Criteria follow the left variant's order.
func ToVariantDiffDTO(diff designmodels.VariantDiff) designdtos.VariantDiffDTO {
	diffDTO := designdtos.VariantDiffDTO{
		Left:             ToVariantSummaryDTO(diff.Left),
		Right:            ToVariantSummaryDTO(diff.Right),
		Criteria:         toCriterionComparisonDTOs(diff.Left.Score.Criteria, diff.Right.Score.Criteria),
		NodesOnlyInLeft:  append([]string{}, diff.NodesOnlyInLeft...),
		NodesOnlyInRight: append([]string{}, diff.NodesOnlyInRight...),
		ChangedNodes:     []designdtos.NodeFieldChangeDTO{},
		EdgesOnlyInLeft:  append([]string{}, diff.EdgesOnlyInLeft...),
		EdgesOnlyInRight: append([]string{}, diff.EdgesOnlyInRight...),
	}
	for _, change := range diff.ChangedNodes {
		diffDTO.ChangedNodes = append(diffDTO.ChangedNodes, designdtos.NodeFieldChangeDTO{NodeID: change.NodeID, Fields: append([]string{}, change.Fields...)})
	}
	return diffDTO
}

// ToPickResultDTO maps a successful pick of one letter.
func ToPickResultDTO(letter string) designdtos.PickResultDTO {
	return designdtos.PickResultDTO{Picked: letter, SpecPath: pickedSpecDisplayPath, Gate: variantPickedGateName}
}

// approvalsText describes how many human approvals the variant needs.
func approvalsText(score designmodels.DesignScore) string {
	if !score.ApprovalsKnown {
		return approvalsUnknownText
	}
	if score.OneTimeApprovals > 0 && score.ApprovalsPerWeek == 0 {
		return fmt.Sprintf("%d approvals then 0", score.OneTimeApprovals)
	}
	if score.OneTimeApprovals > 0 {
		return fmt.Sprintf("%d approvals then ~%.0f/wk", score.OneTimeApprovals, score.ApprovalsPerWeek)
	}
	if score.ApprovalsPerWeek == 0 {
		return "0 approvals"
	}
	return fmt.Sprintf("~%.0f approvals/wk", score.ApprovalsPerWeek)
}

// lintText is "pass", "pass (N warnings)" or "fail (N errors)".
func lintText(lint designmodels.VariantLint) string {
	if !lint.Passed {
		return fmt.Sprintf("fail (%d errors)", lint.ErrorCount)
	}
	if lint.WarningCount > 0 {
		return fmt.Sprintf("pass (%d warnings)", lint.WarningCount)
	}
	return passText
}

// reviewText is "pass", or the verdict with the count of each severity, leaving out severities with 0 findings.
func reviewText(review designmodels.SpecReview) string {
	if review.Verdict == designmodels.SpecReviewVerdictPass {
		return passText
	}
	counts := []string{}
	for _, severity := range []string{designmodels.SpecReviewSeverityBlock, designmodels.SpecReviewSeverityMajor, designmodels.SpecReviewSeverityMinor} {
		severityCount := countFindingsWithSeverity(review.Findings, severity)
		if severityCount > 0 {
			counts = append(counts, fmt.Sprintf("%d %s", severityCount, severity))
		}
	}
	if len(counts) == 0 {
		return review.Verdict
	}
	return review.Verdict + " (" + strings.Join(counts, ", ") + ")"
}

// countFindingsWithSeverity counts the review findings of one severity.
func countFindingsWithSeverity(findings []designmodels.SpecReviewFinding, severity string) int {
	count := 0
	for _, finding := range findings {
		if finding.Severity == severity {
			count++
		}
	}
	return count
}

// toCriterionComparisonDTOs pairs each left criterion with the right one of the same name; a missing one is nil.
func toCriterionComparisonDTOs(leftCriteria []designmodels.DesignCriterionScore, rightCriteria []designmodels.DesignCriterionScore) []designdtos.CriterionComparisonDTO {
	comparisons := []designdtos.CriterionComparisonDTO{}
	for _, leftCriterion := range leftCriteria {
		leftScore := leftCriterion.Score
		comparisons = append(comparisons, designdtos.CriterionComparisonDTO{
			Criterion:  leftCriterion.Criterion,
			Weight:     leftCriterion.Weight,
			LeftScore:  &leftScore,
			RightScore: findCriterionScore(rightCriteria, leftCriterion.Criterion),
		})
	}
	return comparisons
}

// findCriterionScore returns a copy of the named criterion's score, or nil when it is missing.
func findCriterionScore(criteria []designmodels.DesignCriterionScore, criterionName string) *float64 {
	for _, criterion := range criteria {
		if criterion.Criterion == criterionName {
			score := criterion.Score
			return &score
		}
	}
	return nil
}
