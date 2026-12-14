package researchmappers_test

import (
	"reflect"
	"strings"
	"testing"

	researchmappers "harness_cli/internal/mappers/researchmappers"

	"harness_cli/internal/dtos/researchdtos"
	"harness_cli/internal/models/researchmodels"
)

// gapMapperTestReference is a two-step reference workflow; the second step's text holds terminal escapes.
func gapMapperTestReference() *researchmodels.ReferenceWorkflow {
	return &researchmodels.ReferenceWorkflow{
		SchemaVersion: researchmodels.CurrentReferenceWorkflowSchemaVersion,
		Steps: []researchmodels.ReferenceStep{
			{Order: 1, Text: "Load subscribers who have not unsubscribed.", ClaimIDs: []string{"C14"}},
			{Order: 2, Text: "Add a header\nto \x1b[31mevery\x1b[0m message.\t", ClaimIDs: []string{"C14", "C15"}},
		},
	}
}

// gapMapperTestGaps holds one gap of every severity and decision the counts must see.
func gapMapperTestGaps() *researchmodels.GapList {
	return &researchmodels.GapList{
		SchemaVersion: researchmodels.CurrentGapListSchemaVersion,
		Gaps: []researchmodels.Gap{
			{ID: "G1", Severity: researchmodels.GapSeverityMust, RequestSays: "send to everyone\nat once", PracticeSays: "offer \x1b]0;title\x07unsubscribe",
				ClaimIDs: []string{"C14"}, Decision: researchmodels.GapDecisionRejected, Reason: "  internal\tlist only ", Override: true},
			{ID: "G2", Severity: researchmodels.GapSeverityMust, RequestSays: "r2", PracticeSays: "p2", ClaimIDs: []string{"C3"}, Decision: researchmodels.GapDecisionPending},
			{ID: "G3", Severity: researchmodels.GapSeverityShould, RequestSays: "r3", PracticeSays: "p3", ClaimIDs: []string{"C3", "C10"}, Decision: researchmodels.GapDecisionDeferred},
			{ID: "G4", Severity: researchmodels.GapSeverityCould, RequestSays: "r4", PracticeSays: "p4", ClaimIDs: []string{"C10"}, Decision: researchmodels.GapDecisionPending},
		},
	}
}

// T29 (S37 R14, §4.7; edge cases E23, E26): the DTO copies every step and gap, counts must/should/could and
// pending gaps, keeps the analysed flag, and strips control characters from every model-derived text.
func TestToGapAnalysisDTOCountsAndSanitises(t *testing.T) {
	analysisDTO := researchmappers.ToGapAnalysisDTO(gapMapperTestReference(), gapMapperTestGaps(), true)

	expectedSteps := []researchdtos.ReferenceStepDTO{
		{Order: 1, Text: "Load subscribers who have not unsubscribed.", ClaimIDs: []string{"C14"}},
		{Order: 2, Text: "Add a header to [31mevery[0m message.", ClaimIDs: []string{"C14", "C15"}},
	}
	if !reflect.DeepEqual(analysisDTO.Reference, expectedSteps) {
		t.Errorf("expected steps %+v, got %+v", expectedSteps, analysisDTO.Reference)
	}
	expectedFirstGap := researchdtos.GapDTO{
		ID: "G1", Severity: researchmodels.GapSeverityMust, RequestSays: "send to everyone at once", PracticeSays: "offer ]0;titleunsubscribe",
		ClaimIDs: []string{"C14"}, Decision: researchmodels.GapDecisionRejected, Reason: "internal list only", Override: true,
	}
	if len(analysisDTO.Gaps) != 4 || !reflect.DeepEqual(analysisDTO.Gaps[0], expectedFirstGap) {
		t.Fatalf("expected 4 gaps starting with %+v, got %+v", expectedFirstGap, analysisDTO.Gaps)
	}
	if analysisDTO.Gaps[3].ID != "G4" || analysisDTO.Gaps[3].Decision != researchmodels.GapDecisionPending {
		t.Errorf("expected the gaps in file order, got %+v", analysisDTO.Gaps)
	}
	expectedCounts := researchdtos.GapCountsDTO{Must: 2, Should: 1, Could: 1}
	if analysisDTO.Counts != expectedCounts {
		t.Errorf("expected counts %+v, got %+v", expectedCounts, analysisDTO.Counts)
	}
	if analysisDTO.Pending != 2 {
		t.Errorf("expected 2 pending gaps, got %d", analysisDTO.Pending)
	}
	if !analysisDTO.Analyzed {
		t.Errorf("expected Analyzed true")
	}
	for _, gapDTO := range analysisDTO.Gaps {
		for _, text := range []string{gapDTO.RequestSays, gapDTO.PracticeSays, gapDTO.Reason} {
			if strings.ContainsAny(text, "\x1b\x07\n\t") {
				t.Errorf("expected no control character in %q", text)
			}
		}
	}
}

// T29 (S37 §4.7): nil inputs give empty, non-nil slices, so --json prints [] and never null.
func TestToGapAnalysisDTOWithNothingGivesEmptySlices(t *testing.T) {
	noClaimIDs := &researchmodels.GapList{SchemaVersion: researchmodels.CurrentGapListSchemaVersion, Gaps: []researchmodels.Gap{
		{ID: "G1", Severity: researchmodels.GapSeverityCould, RequestSays: "r", PracticeSays: "p", Decision: researchmodels.GapDecisionAdopted},
	}}
	noStepClaimIDs := &researchmodels.ReferenceWorkflow{SchemaVersion: researchmodels.CurrentReferenceWorkflowSchemaVersion, Steps: []researchmodels.ReferenceStep{
		{Order: 1, Text: "Step"},
	}}

	emptyDTO := researchmappers.ToGapAnalysisDTO(nil, nil, false)
	nilIDsDTO := researchmappers.ToGapAnalysisDTO(noStepClaimIDs, noClaimIDs, false)

	if emptyDTO.Reference == nil || len(emptyDTO.Reference) != 0 || emptyDTO.Gaps == nil || len(emptyDTO.Gaps) != 0 {
		t.Errorf("expected empty, non-nil slices, got %#v and %#v", emptyDTO.Reference, emptyDTO.Gaps)
	}
	if emptyDTO.Counts != (researchdtos.GapCountsDTO{}) || emptyDTO.Pending != 0 || emptyDTO.Analyzed {
		t.Errorf("expected zero counts, no pending and Analyzed false, got %+v", emptyDTO)
	}
	if nilIDsDTO.Reference[0].ClaimIDs == nil || nilIDsDTO.Gaps[0].ClaimIDs == nil {
		t.Errorf("expected non-nil claim id slices, got %#v and %#v", nilIDsDTO.Reference[0].ClaimIDs, nilIDsDTO.Gaps[0].ClaimIDs)
	}
	if nilIDsDTO.Pending != 0 || nilIDsDTO.Counts.Could != 1 {
		t.Errorf("expected one could gap and nothing pending, got %+v", nilIDsDTO)
	}
}

// T29 (S37 §4.7; edge case E26): sanitizeGapText drops control characters, turns newlines and tabs into one
// space and trims.
func TestSanitizeGapTextDropsControlCharacters(t *testing.T) {
	testCases := []struct {
		name     string
		text     string
		expected string
	}{
		{name: "plain text unchanged", text: "vary posting minutes", expected: "vary posting minutes"},
		{name: "escape sequence", text: "a\x1b[31mb", expected: "a[31mb"},
		{name: "bell and delete", text: "a\x07b\x7fc", expected: "abc"},
		{name: "C1 control character", text: "a\u009bb", expected: "ab"},
		{name: "newline", text: "a\nb", expected: "a b"},
		{name: "carriage return and newline", text: "a\r\nb", expected: "a b"},
		{name: "tab", text: "a\tb", expected: "a b"},
		{name: "trimmed", text: "  a b \n", expected: "a b"},
		{name: "unicode kept", text: "café ✓", expected: "café ✓"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actual := researchmappers.SanitizeGapText(testCase.text)
			plainText := researchmappers.ToPlainGapText(testCase.text)

			if actual != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, actual)
			}
			// Review F12: the gap service cleans its question text with this same rule.
			if plainText != testCase.expected {
				t.Errorf("expected ToPlainGapText to give %q, got %q", testCase.expected, plainText)
			}
		})
	}
}

// T29b (S37 R25): the decision counts of `forge gaps decide` count adopted, rejected, deferred and overridden
// gaps, skip pending ones, and treat a nil list as empty.
func TestToGapDecisionCountsDTOCountsEveryDecision(t *testing.T) {
	gaps := gapMapperTestGaps()
	gaps.Gaps = append(gaps.Gaps, researchmodels.Gap{ID: "G5", Severity: researchmodels.GapSeverityCould, Decision: researchmodels.GapDecisionAdopted})

	countsDTO := researchmappers.ToGapDecisionCountsDTO(gaps)
	emptyCountsDTO := researchmappers.ToGapDecisionCountsDTO(nil)

	expectedCounts := researchdtos.GapDecisionCountsDTO{Adopted: 1, Rejected: 1, Deferred: 1, Overrides: 1}
	if countsDTO != expectedCounts {
		t.Errorf("expected %+v, got %+v", expectedCounts, countsDTO)
	}
	if emptyCountsDTO != (researchdtos.GapDecisionCountsDTO{}) {
		t.Errorf("expected zero counts for a nil list, got %+v", emptyCountsDTO)
	}
}
