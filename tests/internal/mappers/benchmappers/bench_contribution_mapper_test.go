package benchmappers_test

import (
	"reflect"
	"testing"
	"time"

	benchmappers "harness_cli/internal/mappers/benchmappers"

	"harness_cli/internal/dtos/benchdtos"
	"harness_cli/internal/models/benchmodels"
)

// benchContributionMapperNotes are the four fixed review notes of S76 §4.2, in order.
var benchContributionMapperNotes = []string{
	"Names and other personal details inside free text are not found automatically: read every text field of every file.",
	"reference_spec.yaml is the workflow that failed in production, not an expert reference: correct it before use.",
	"persona.yaml answers come from your intent: rewrite any answer that still identifies you or your accounts.",
	"Nothing was sent anywhere. To use this task, copy the folder into a task directory and run forge bench run --tasks <dir>.",
}

// benchContributionMapperResult is the S76 §4.2 example result.
func benchContributionMapperResult() *benchmodels.BenchContributionResult {
	givenAt := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	return &benchmodels.BenchContributionResult{
		Folder: "/home/user/project/.forge/contributions/bench/prod-157f0f67e47d",
		Record: benchmodels.BenchContribution{
			SchemaVersion: 1, TaskID: "prod-157f0f67e47d", Status: "draft", Source: "production_failure",
			Consent:   benchmodels.BenchContributionConsent{Given: true, Method: "--consent flag", GivenAt: givenAt},
			CreatedAt: givenAt,
			Files:     []string{"task.yaml", "persona.yaml", "reference_spec.yaml"},
			Anonymization: []benchmodels.AnonymizationCount{
				{Rule: "secret", Count: 2}, {Rule: "known_term", Count: 2}, {Rule: "url", Count: 1}, {Rule: "email", Count: 1}, {Rule: "phone", Count: 1},
			},
			ReviewRequired: true,
			ReviewNotes:    append([]string(nil), benchContributionMapperNotes...),
		},
	}
}

// T27 (R23): the DTO lists the three draft files with contribution.json last, the counts in rule order and the
// four review notes; the result is not changed.
func TestToBenchContributionDTOListsFilesCountsAndNotes(t *testing.T) {
	result := benchContributionMapperResult()

	contributionDTO := benchmappers.ToBenchContributionDTO(result)

	expectedDTO := benchdtos.BenchContributionDTO{
		TaskID: "prod-157f0f67e47d",
		Folder: "/home/user/project/.forge/contributions/bench/prod-157f0f67e47d",
		Files:  []string{"task.yaml", "persona.yaml", "reference_spec.yaml", "contribution.json"},
		Anonymization: []benchdtos.BenchContributionCountDTO{
			{Rule: "secret", Count: 2}, {Rule: "known_term", Count: 2}, {Rule: "url", Count: 1}, {Rule: "email", Count: 1}, {Rule: "phone", Count: 1},
		},
		ReviewNotes: benchContributionMapperNotes,
	}
	if !reflect.DeepEqual(contributionDTO, expectedDTO) {
		t.Errorf("expected\n%#v\ngot\n%#v", expectedDTO, contributionDTO)
	}
	if !reflect.DeepEqual(result, benchContributionMapperResult()) {
		t.Errorf("the mapper must not change the result, got %#v", result)
	}
}

// T44 (§4.2, finder E38): BenchContributionReviewNotes returns the four notes in order as a new slice on every call,
// so a caller that changes one slice never changes the next.
func TestBenchContributionReviewNotesAreANewSliceOnEveryCall(t *testing.T) {
	firstNotes := benchmodels.BenchContributionReviewNotes()
	if len(firstNotes) != 4 {
		t.Fatalf("expected four review notes, got %q", firstNotes)
	}
	firstNotes[0] = "changed"

	secondNotes := benchmodels.BenchContributionReviewNotes()

	if !reflect.DeepEqual(secondNotes, benchContributionMapperNotes) {
		t.Errorf("expected the four notes unchanged, got %q", secondNotes)
	}
}
