package designmappers_test

import (
	"encoding/json"
	"strings"
	"testing"

	designmappers "harness_cli/internal/mappers/designmappers"

	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/models/designmodels"
)

// designMapperTestVariant is a pickable variant b with a known cost, ~15 approvals a week and a passing review.
func designMapperTestVariant() designmodels.DesignVariant {
	return designmodels.DesignVariant{
		Record: designmodels.VariantRecord{
			SchemaVersion: designmodels.CurrentVariantRecordSchemaVersion,
			Letter:        designmodels.VariantLetterB,
			Style:         designmodels.VariantStyleCheapest,
			Title:         "Auto-post after 10 approved drafts",
		},
		Spec:   &designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{{ID: "draft", Kind: "llm"}, {ID: "publish", Kind: "action"}}},
		Lint:   designmodels.VariantLint{SchemaVersion: designmodels.CurrentVariantLintSchemaVersion, Passed: true},
		Review: designmodels.SpecReview{Verdict: designmodels.SpecReviewVerdictPass, Findings: []designmodels.SpecReviewFinding{}},
		Score: designmodels.DesignScore{
			Total:            0.88,
			CostKnown:        true,
			MonthlyCostUSD:   2.1,
			ApprovalsKnown:   true,
			ApprovalsPerWeek: 15,
		},
	}
}

// designMapperFindings returns review findings with the given number of each severity.
func designMapperFindings(blockCount int, majorCount int, minorCount int) []designmodels.SpecReviewFinding {
	findings := []designmodels.SpecReviewFinding{}
	for index := 0; index < blockCount; index++ {
		findings = append(findings, designmodels.SpecReviewFinding{Severity: designmodels.SpecReviewSeverityBlock})
	}
	for index := 0; index < majorCount; index++ {
		findings = append(findings, designmodels.SpecReviewFinding{Severity: designmodels.SpecReviewSeverityMajor})
	}
	for index := 0; index < minorCount; index++ {
		findings = append(findings, designmodels.SpecReviewFinding{Severity: designmodels.SpecReviewSeverityMinor})
	}
	return findings
}

// T39 (R24, §4.9, edge case E-64): every cost, approvals, lint and review text branch of the variant summary.
func TestDesignMapperFormatsCostApprovalsLintAndReview(t *testing.T) {
	testCases := []struct {
		name     string
		change   func(variant *designmodels.DesignVariant)
		field    func(summary designdtos.VariantSummaryDTO) string
		expected string
	}{
		{name: "known cost", change: func(variant *designmodels.DesignVariant) {}, field: designMapperCostText, expected: "$2.10/mo"},
		{name: "zero cost", change: func(variant *designmodels.DesignVariant) { variant.Score.MonthlyCostUSD = 0 }, field: designMapperCostText, expected: "$0.00/mo"},
		{name: "large cost", change: func(variant *designmodels.DesignVariant) { variant.Score.MonthlyCostUSD = 12345.678 }, field: designMapperCostText, expected: "$12345.68/mo"},
		{name: "unknown cost", change: func(variant *designmodels.DesignVariant) { variant.Score.CostKnown = false }, field: designMapperCostText, expected: "cost unknown"},
		{name: "approvals unknown", change: func(variant *designmodels.DesignVariant) { variant.Score.ApprovalsKnown = false }, field: designMapperApprovalsText, expected: "approvals unknown"},
		{name: "one-time approvals then none", change: func(variant *designmodels.DesignVariant) {
			variant.Score.OneTimeApprovals = 10
			variant.Score.ApprovalsPerWeek = 0
		}, field: designMapperApprovalsText, expected: "10 approvals then 0"},
		{name: "one-time approvals then weekly", change: func(variant *designmodels.DesignVariant) {
			variant.Score.OneTimeApprovals = 10
			variant.Score.ApprovalsPerWeek = 2.4
		}, field: designMapperApprovalsText, expected: "10 approvals then ~2/wk"},
		{name: "no approvals", change: func(variant *designmodels.DesignVariant) { variant.Score.ApprovalsPerWeek = 0 }, field: designMapperApprovalsText, expected: "0 approvals"},
		{name: "weekly approvals", change: func(variant *designmodels.DesignVariant) {}, field: designMapperApprovalsText, expected: "~15 approvals/wk"},
		{name: "lint pass", change: func(variant *designmodels.DesignVariant) {}, field: designMapperLintText, expected: "pass"},
		{name: "lint pass with warnings", change: func(variant *designmodels.DesignVariant) { variant.Lint.WarningCount = 3 }, field: designMapperLintText, expected: "pass (3 warnings)"},
		{name: "lint fail", change: func(variant *designmodels.DesignVariant) {
			variant.Lint.Passed = false
			variant.Lint.ErrorCount = 2
		}, field: designMapperLintText, expected: "fail (2 errors)"},
		{name: "review pass", change: func(variant *designmodels.DesignVariant) {}, field: designMapperReviewText, expected: "pass"},
		{name: "review fix with every severity", change: func(variant *designmodels.DesignVariant) {
			variant.Review.Verdict = designmodels.SpecReviewVerdictFix
			variant.Review.Findings = designMapperFindings(1, 2, 1)
		}, field: designMapperReviewText, expected: "fix (1 block, 2 major, 1 minor)"},
		{name: "review fix with one major", change: func(variant *designmodels.DesignVariant) {
			variant.Review.Verdict = designmodels.SpecReviewVerdictFix
			variant.Review.Findings = designMapperFindings(0, 1, 0)
		}, field: designMapperReviewText, expected: "fix (1 major)"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			variant := designMapperTestVariant()
			testCase.change(&variant)

			summary := designmappers.ToVariantSummaryDTO(variant)

			if testCase.field(summary) != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, testCase.field(summary))
			}
		})
	}
}

func designMapperCostText(summary designdtos.VariantSummaryDTO) string { return summary.CostText }
func designMapperApprovalsText(summary designdtos.VariantSummaryDTO) string {
	return summary.ApprovalsText
}
func designMapperLintText(summary designdtos.VariantSummaryDTO) string   { return summary.LintText }
func designMapperReviewText(summary designdtos.VariantSummaryDTO) string { return summary.ReviewText }

// T39 (R24, §4.9): the summary copies letter, style, title, score, cost, pickable and node count; nil spec and unknown cost are safe.
func TestDesignMapperCopiesTheVariantSummaryFields(t *testing.T) {
	variant := designMapperTestVariant()
	unknownVariant := designMapperTestVariant()
	unknownVariant.Spec = nil
	unknownVariant.Score.CostKnown = false
	unknownVariant.Lint.Passed = false

	summary := designmappers.ToVariantSummaryDTO(variant)
	unknownSummary := designmappers.ToVariantSummaryDTO(unknownVariant)

	if summary.Letter != "b" || summary.Style != "cheapest" || summary.Title != "Auto-post after 10 approved drafts" || summary.Score != 0.88 {
		t.Errorf("unexpected summary header %+v", summary)
	}
	if summary.MonthlyCostUSD == nil || *summary.MonthlyCostUSD != 2.1 || !summary.Pickable || summary.NodeCount != 2 {
		t.Errorf("unexpected cost, pickable or node count %+v", summary)
	}
	if unknownSummary.MonthlyCostUSD != nil || unknownSummary.Pickable || unknownSummary.NodeCount != 0 {
		t.Errorf("expected a nil cost, not pickable and 0 nodes, got %+v", unknownSummary)
	}
	encoded, err := json.Marshal(unknownSummary)
	if err != nil {
		t.Fatalf("could not encode the summary: %v", err)
	}
	if !strings.Contains(string(encoded), `"monthly_cost_usd":null`) {
		t.Errorf("expected monthly_cost_usd null, got %s", encoded)
	}
}

// §4.8: the variant line after the letter and style, shared by the design table and the pick question.
func TestDesignMapperWritesTheVariantLineText(t *testing.T) {
	summary := designmappers.ToVariantSummaryDTO(designMapperTestVariant())

	lineText := designmappers.ToVariantLineText(summary)

	if lineText != "score 0.88  $2.10/mo  ~15 approvals/wk  lint pass  review pass" {
		t.Errorf("unexpected variant line %q", lineText)
	}
}

// 012 slice 8: when Forge corrected schema names, the line the table and the pick question share ends by saying so.
func TestDesignMapperEndsTheVariantLineWithTheSchemaNote(t *testing.T) {
	variant := designMapperTestVariant()
	variant.SchemaNote = "Schema names corrected: digest is now Digest."

	lineText := designmappers.ToVariantLineText(designmappers.ToVariantSummaryDTO(variant))

	if lineText != "score 0.88  $2.10/mo  ~15 approvals/wk  lint pass  review pass  Schema names corrected: digest is now Digest." {
		t.Errorf("unexpected variant line %q", lineText)
	}
}

// T4 (S05-005, S05-006): the result carries the flow story, the framework note and the checks line with the kept rule.
func TestDesignMapperWritesFlowStoryFrameworkNoteAndChecksLine(t *testing.T) {
	variant := designMapperTestVariant()
	variant.Spec = &designmodels.WorkflowSpec{
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Every: "1h"},
		Nodes: []designmodels.SpecNode{
			{ID: "read_news", Kind: designmodels.NodeKindAction},
			{ID: "write_email", Kind: designmodels.NodeKindLLM},
			{ID: "approve", Kind: designmodels.NodeKindHuman},
			{ID: "send", Kind: designmodels.NodeKindAction},
		},
	}
	variant.Lint.Report.RulesRun = 17
	outcome := designmodels.DesignOutcome{
		DesignRunID:  "run-1",
		Variants:     []designmodels.DesignVariant{variant},
		Recommended:  "b",
		Picked:       "b",
		Framework:    "typescript",
		ApprovalRule: "approve every email",
		Warnings:     []string{"the agent step needs test cases"},
	}

	dto := designmappers.ToDesignResultDTO(outcome)

	if len(dto.Warnings) != 1 || dto.Warnings[0] != "the agent step needs test cases" {
		t.Errorf("expected the design's warnings in the result, got %q", dto.Warnings)
	}

	if dto.FlowStory != "Every hour → read news → write email → you approve → send" {
		t.Errorf("unexpected flow story %q", dto.FlowStory)
	}
	if dto.FrameworkNote != "Framework: typescript. Forge builds and runs the TypeScript workflow." {
		t.Errorf("unexpected framework note %q", dto.FrameworkNote)
	}
	if dto.ChecksLine != `Checks: 17 of 17 passed. Your rule "approve every email" is kept.` {
		t.Errorf("unexpected checks line %q", dto.ChecksLine)
	}
}

// T4: a failed lint shows the failure count in the checks line.
func TestDesignMapperShowsTheFailureCountWhenLintFailed(t *testing.T) {
	variant := designMapperTestVariant()
	variant.Lint.Passed = false
	variant.Lint.ErrorCount = 2
	variant.Lint.Report.RulesRun = 17
	outcome := designmodels.DesignOutcome{
		DesignRunID:  "run-1",
		Variants:     []designmodels.DesignVariant{variant},
		Framework:    "typescript",
		ApprovalRule: "approve every email",
	}

	dto := designmappers.ToDesignResultDTO(outcome)

	if dto.ChecksLine != "Checks: 15 of 17 passed. 2 checks failed." {
		t.Errorf("unexpected checks line %q", dto.ChecksLine)
	}
}

// T39 (R24, §4.9): the design result, pick result and diff DTOs; diff criteria come from the left in S33 order, missing ones are null.
func TestDesignMapperBuildsResultPickAndDiffDTOs(t *testing.T) {
	pickedOutcome := designmodels.DesignOutcome{DesignRunID: "run-1", Variants: []designmodels.DesignVariant{designMapperTestVariant()}, Recommended: "b", Picked: "b"}
	unpickedOutcome := designmodels.DesignOutcome{DesignRunID: "run-1", Variants: []designmodels.DesignVariant{}, Recommended: "", Picked: ""}
	leftVariant := designMapperTestVariant()
	leftVariant.Score.Criteria = []designmodels.DesignCriterionScore{
		{Criterion: designmodels.DesignCriterionIntentCoverage, Weight: 30, Score: 0.33},
		{Criterion: designmodels.DesignCriterionHumanEffort, Weight: 10, Score: 0.65},
	}
	rightVariant := designMapperTestVariant()
	rightVariant.Score.Criteria = []designmodels.DesignCriterionScore{{Criterion: designmodels.DesignCriterionIntentCoverage, Weight: 30, Score: 0.67}}
	diff := designmodels.VariantDiff{
		Left: leftVariant, Right: rightVariant,
		NodesOnlyInLeft: []string{"notify_owner"}, NodesOnlyInRight: []string{},
		ChangedNodes:    []designmodels.NodeFieldChange{{NodeID: "send", Fields: []string{"effects", "human"}}},
		EdgesOnlyInLeft: []string{"draft->notify_owner"}, EdgesOnlyInRight: []string{},
	}

	pickedDTO := designmappers.ToDesignResultDTO(pickedOutcome)
	unpickedDTO := designmappers.ToDesignResultDTO(unpickedOutcome)
	pickDTO := designmappers.ToPickResultDTO("b")
	diffDTO := designmappers.ToVariantDiffDTO(diff)

	if pickedDTO.DesignRunID != "run-1" || pickedDTO.Picked != "b" || pickedDTO.Recommended != "b" || pickedDTO.SpecPath != ".forge/spec.yaml" || len(pickedDTO.Variants) != 1 {
		t.Errorf("unexpected picked result %+v", pickedDTO)
	}
	if unpickedDTO.SpecPath != "" || unpickedDTO.Variants == nil {
		t.Errorf("expected no spec path and a non-nil variant list, got %+v", unpickedDTO)
	}
	if pickDTO != (designdtos.PickResultDTO{Picked: "b", SpecPath: ".forge/spec.yaml", Gate: "variant_picked"}) {
		t.Errorf("unexpected pick result %+v", pickDTO)
	}
	if len(diffDTO.Criteria) != 2 || diffDTO.Criteria[0].Criterion != designmodels.DesignCriterionIntentCoverage || diffDTO.Criteria[1].Criterion != designmodels.DesignCriterionHumanEffort {
		t.Fatalf("expected the left criteria in order, got %+v", diffDTO.Criteria)
	}
	first := diffDTO.Criteria[0]
	if first.Weight != 30 || first.LeftScore == nil || *first.LeftScore != 0.33 || first.RightScore == nil || *first.RightScore != 0.67 {
		t.Errorf("unexpected first criterion %+v", first)
	}
	if diffDTO.Criteria[1].RightScore != nil {
		t.Errorf("expected a null right score for a criterion the right variant lacks")
	}
	if diffDTO.Left.Letter != "b" || strings.Join(diffDTO.NodesOnlyInLeft, ",") != "notify_owner" || diffDTO.NodesOnlyInRight == nil {
		t.Errorf("unexpected diff lists %+v", diffDTO)
	}
	if len(diffDTO.ChangedNodes) != 1 || diffDTO.ChangedNodes[0].NodeID != "send" || strings.Join(diffDTO.ChangedNodes[0].Fields, ",") != "effects,human" {
		t.Errorf("unexpected changed nodes %+v", diffDTO.ChangedNodes)
	}
	if strings.Join(diffDTO.EdgesOnlyInLeft, ",") != "draft->notify_owner" || diffDTO.EdgesOnlyInRight == nil {
		t.Errorf("unexpected edge lists %+v", diffDTO)
	}
}
