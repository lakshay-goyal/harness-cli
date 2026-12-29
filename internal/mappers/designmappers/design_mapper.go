package designmappers

import (
	"fmt"
	"strings"

	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/models/designmodels"
)

// Fixed texts of the design output (spec S38 §4.9, S05).
const (
	pickedSpecDisplayPath = ".forge/spec.yaml"
	variantPickedGateName = "variant_picked"
	costUnknownText       = "cost unknown"
	approvalsUnknownText  = "approvals unknown"
	passText              = "pass"
	flowStorySeparator    = " → "
	manualTriggerText     = "Manual"
	webhookTriggerText    = "Webhook"
	pollTriggerText       = "Poll"
	scheduleTriggerText   = "On a schedule"
	humanNodeText         = "you approve"
	checksLineFormat      = "Checks: %d of %d passed."
	checksLineWithText    = "Checks: %d of %d passed. %s"
	checksFailedFormat    = "%d checks failed."
	checksFailedOne       = "1 check failed."
	checksRuleKeptFormat  = "Your rule %q is kept."
)

// frameworkNotes says one sentence about each framework after the "Framework: <name>." line.
var frameworkNotes = map[string]string{
	"typescript": "Forge builds and runs the TypeScript workflow.",
	"python":     "Forge exports a Python workflow and runs it with Python.",
	"n8n":        "Forge exports an n8n workflow you can import.",
	"crewai":     "Forge exports a CrewAI crew in Python.",
	"langgraph":  "Forge exports a LangGraph graph in Python.",
	"agent-sdk":  "Forge builds an Agent SDK agent in TypeScript.",
}

// ToDesignResultDTO maps the outcome of forge design. SpecPath is set only when a variant was picked.
func ToDesignResultDTO(outcome designmodels.DesignOutcome) designdtos.DesignResultDTO {
	resultDTO := designdtos.DesignResultDTO{
		DesignRunID:   outcome.DesignRunID,
		FrameworkNote: frameworkNote(outcome.Framework),
		Variants:      []designdtos.VariantSummaryDTO{},
		Recommended:   outcome.Recommended,
		Picked:        outcome.Picked,
		Warnings:      outcome.Warnings,
	}
	for _, variant := range outcome.Variants {
		resultDTO.Variants = append(resultDTO.Variants, ToVariantSummaryDTO(variant))
	}
	if outcome.Picked != "" {
		resultDTO.SpecPath = pickedSpecDisplayPath
	}
	if shownVariant, found := outcomeShownVariant(outcome); found {
		resultDTO.FlowStory = flowStory(shownVariant.Spec)
		resultDTO.ChecksLine = checksLine(shownVariant.Lint, outcome.ApprovalRule)
	}
	return resultDTO
}

// outcomeShownVariant picks the variant the output describes: the picked one, else the recommended one, else the first.
func outcomeShownVariant(outcome designmodels.DesignOutcome) (designmodels.DesignVariant, bool) {
	for _, wanted := range []string{outcome.Picked, outcome.Recommended} {
		if wanted == "" {
			continue
		}
		for _, variant := range outcome.Variants {
			if variant.Record.Letter == wanted {
				return variant, true
			}
		}
	}
	if len(outcome.Variants) == 0 {
		return designmodels.DesignVariant{}, false
	}
	return outcome.Variants[0], true
}

// frameworkNote is "Framework: <name>." plus one sentence, or "" without a framework.
func frameworkNote(framework string) string {
	if framework == "" {
		return ""
	}
	note := "Framework: " + framework + "."
	if sentence, known := frameworkNotes[framework]; known {
		return note + " " + sentence
	}
	return note
}

// flowStory is the short story of the workflow: the trigger, then one readable step per node, in order.
func flowStory(spec *designmodels.WorkflowSpec) string {
	if spec == nil {
		return ""
	}
	steps := []string{}
	trigger := triggerStory(spec.Trigger)
	if trigger != "" {
		steps = append(steps, trigger)
	}
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindHuman {
			steps = append(steps, humanNodeText)
			continue
		}
		label := strings.TrimSpace(strings.ReplaceAll(node.ID, "_", " "))
		if label != "" {
			steps = append(steps, label)
		}
	}
	return strings.Join(steps, flowStorySeparator)
}

// triggerStory is the readable first step of the flow story.
func triggerStory(trigger designmodels.SpecTrigger) string {
	switch trigger.Type {
	case designmodels.SpecTriggerSchedule:
		if every := readableEvery(trigger.Every); every != "" {
			return every
		}
		return scheduleTriggerText
	case designmodels.SpecTriggerWebhook:
		return webhookTriggerText
	case designmodels.SpecTriggerPoll:
		if every := readableEvery(trigger.Every); every != "" {
			return every
		}
		return pollTriggerText
	case designmodels.SpecTriggerManual:
		return manualTriggerText
	}
	return ""
}

// readableEvery turns common shorthand such as 1h into "Every hour".
func readableEvery(every string) string {
	switch strings.TrimSpace(every) {
	case "":
		return ""
	case "1m":
		return "Every minute"
	case "1h", "60m":
		return "Every hour"
	case "1d", "24h":
		return "Every day"
	}
	return "Every " + strings.TrimSpace(every)
}

// checksLine is "Checks: X of Y passed." with either the kept rule or the failure count.
func checksLine(lint designmodels.VariantLint, approvalRule string) string {
	total := lint.Report.RulesRun
	if total < lint.ErrorCount {
		total = lint.ErrorCount
	}
	passed := total - lint.ErrorCount
	if passed < 0 {
		passed = 0
	}
	ending := ""
	switch {
	case lint.Passed && approvalRule != "":
		ending = fmt.Sprintf(checksRuleKeptFormat, approvalRule)
	case lint.Passed:
	case lint.ErrorCount == 1:
		ending = checksFailedOne
	default:
		ending = fmt.Sprintf(checksFailedFormat, lint.ErrorCount)
	}
	if ending == "" {
		return fmt.Sprintf(checksLineFormat, passed, total)
	}
	return fmt.Sprintf(checksLineWithText, passed, total, ending)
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
