package requests_test

import (
	"errors"
	"strings"
	"testing"

	requests "harness_cli/internal/requests"

	"harness_cli/internal/apperrors/sharederrors"
)

// The fixed reasons of the bench contribute request (S76 §4.4).
const (
	benchContributeRequestTestRunIDCountReason  = "give exactly one run id"
	benchContributeRequestTestRunIDShapeReason  = "must look like run-20261128T130000-a1b2c3"
	benchContributeRequestTestCategoryReason    = "must be one of outreach_email, social_posting, job_search, invoicing, lead_enrichment, reporting, support_triage"
	benchContributeRequestTestDifficultyReason  = "must be easy, medium or hard"
	benchContributeRequestTestFeasibilityReason = "must be feasible, underspecified or partly_infeasible"
	benchContributeRequestTestTooManyReason     = "at most 50 terms"
)

// benchContributeRequestTestTermReason is the reason for a bad --redact term with its 1-based number.
func benchContributeRequestTestTermReason(termNumber string) string {
	return "term " + termNumber + " must be 3 to 200 characters without [, ] or a line break"
}

// benchContributeRequestTestValid returns a request that passes every §4.4 rule.
func benchContributeRequestTestValid() requests.BenchContributeRequest {
	return requests.BenchContributeRequest{
		RunID:         "run-20261128T130000-a1b2c3",
		ArgumentCount: 1,
		Consent:       true,
		Category:      "social_posting",
		Difficulty:    "medium",
		Feasibility:   "feasible",
		RedactTerms:   []string{"Jane Doe"},
	}
}

// benchContributeRequestTestRequireInvalid fails the test unless err is ErrInvalidInput for the field and reason.
func benchContributeRequestTestRequireInvalid(t *testing.T, err error, expectedField string, expectedReason string) {
	t.Helper()
	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
	if invalidInputError.Field != expectedField {
		t.Errorf("expected field %q, got %q", expectedField, invalidInputError.Field)
	}
	if invalidInputError.Reason != expectedReason {
		t.Errorf("expected reason %q, got %q", expectedReason, invalidInputError.Reason)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T02 (R02, E03, E04, E05, E06): each broken §4.4 rule gives ErrInvalidInput naming the field, and the
// reason of a bad --redact term names only the term number, never the term.
func TestBenchContributeRequestRejectsBadInput(t *testing.T) {
	fiftyOneTerms := []string{}
	for termIndex := 0; termIndex < 51; termIndex++ {
		fiftyOneTerms = append(fiftyOneTerms, "term number")
	}
	testCases := []struct {
		name           string
		change         func(request *requests.BenchContributeRequest)
		expectedField  string
		expectedReason string
	}{
		{"no argument", func(request *requests.BenchContributeRequest) { request.RunID = ""; request.ArgumentCount = 0 }, "run-id", benchContributeRequestTestRunIDCountReason},
		{"two run ids", func(request *requests.BenchContributeRequest) { request.ArgumentCount = 2 }, "run-id", benchContributeRequestTestRunIDCountReason},
		{"an empty run id", func(request *requests.BenchContributeRequest) { request.RunID = "" }, "run-id", benchContributeRequestTestRunIDShapeReason},
		{"upper-case run id", func(request *requests.BenchContributeRequest) { request.RunID = "RUN-20261128T130000-A1B2C3" }, "run-id", benchContributeRequestTestRunIDShapeReason},
		{"a date as run id", func(request *requests.BenchContributeRequest) { request.RunID = "run-2026-11-28" }, "run-id", benchContributeRequestTestRunIDShapeReason},
		{"a path as run id", func(request *requests.BenchContributeRequest) { request.RunID = "../x" }, "run-id", benchContributeRequestTestRunIDShapeReason},
		{"unknown category", func(request *requests.BenchContributeRequest) { request.Category = "dating" }, "category", benchContributeRequestTestCategoryReason},
		{"missing category", func(request *requests.BenchContributeRequest) { request.Category = "" }, "category", benchContributeRequestTestCategoryReason},
		{"unknown difficulty", func(request *requests.BenchContributeRequest) { request.Difficulty = "brutal" }, "difficulty", benchContributeRequestTestDifficultyReason},
		{"unknown feasibility", func(request *requests.BenchContributeRequest) { request.Feasibility = "maybe" }, "feasibility", benchContributeRequestTestFeasibilityReason},
		{"51 redact terms", func(request *requests.BenchContributeRequest) { request.RedactTerms = fiftyOneTerms }, "redact", benchContributeRequestTestTooManyReason},
		{"a two-rune term", func(request *requests.BenchContributeRequest) { request.RedactTerms = []string{"Jane Doe", "ab"} }, "redact", benchContributeRequestTestTermReason("2")},
		{"a term with brackets", func(request *requests.BenchContributeRequest) { request.RedactTerms = []string{"[x]"} }, "redact", benchContributeRequestTestTermReason("1")},
		{"a 201-byte term", func(request *requests.BenchContributeRequest) {
			request.RedactTerms = []string{strings.Repeat("a", 201)}
		}, "redact", benchContributeRequestTestTermReason("1")},
		{"a term with a newline", func(request *requests.BenchContributeRequest) { request.RedactTerms = []string{"Jane\nDoe"} }, "redact", benchContributeRequestTestTermReason("1")},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := benchContributeRequestTestValid()
			testCase.change(&request)

			err := request.Validate()

			benchContributeRequestTestRequireInvalid(t, err, testCase.expectedField, testCase.expectedReason)
			if testCase.expectedField == "redact" && strings.Contains(err.Error(), "Jane") {
				t.Errorf("the redact reason must not quote a term, got %q", err.Error())
			}
		})
	}
}

// T02 (R02, R01): a valid request passes, with or without consent: consent is a gate the service checks.
func TestBenchContributeRequestAcceptsValidInputWithOrWithoutConsent(t *testing.T) {
	withConsent := benchContributeRequestTestValid()
	withoutConsent := benchContributeRequestTestValid()
	withoutConsent.Consent = false
	exactLimits := benchContributeRequestTestValid()
	exactLimits.RedactTerms = []string{"Zoë", strings.Repeat("a", 200), "  Acme Corp  "}
	exactLimits.Feasibility = "partly_infeasible"
	exactLimits.Difficulty = "hard"
	exactLimits.Category = "support_triage"

	for name, request := range map[string]requests.BenchContributeRequest{"with consent": withConsent, "without consent": withoutConsent, "exact limits": exactLimits} {
		if err := request.Validate(); err != nil {
			t.Errorf("%s: expected the request to be valid, got %v", name, err)
		}
	}
}

// T39 (R02, finder E15, E18): flag values must match exactly: letter case, spaces and an explicit empty value are
// refused; an empty or blank --redact term is refused by number; a term with a comma is one valid term.
func TestBenchContributeRequestRejectsInexactValuesAndEmptyTerms(t *testing.T) {
	testCases := []struct {
		name           string
		change         func(request *requests.BenchContributeRequest)
		expectedField  string
		expectedReason string
	}{
		{"mixed-case category", func(request *requests.BenchContributeRequest) { request.Category = "Social_Posting" }, "category", benchContributeRequestTestCategoryReason},
		{"difficulty with a leading space", func(request *requests.BenchContributeRequest) { request.Difficulty = " easy" }, "difficulty", benchContributeRequestTestDifficultyReason},
		{"explicitly empty feasibility", func(request *requests.BenchContributeRequest) { request.Feasibility = "" }, "feasibility", benchContributeRequestTestFeasibilityReason},
		{"an empty redact term", func(request *requests.BenchContributeRequest) { request.RedactTerms = []string{""} }, "redact", benchContributeRequestTestTermReason("1")},
		{"a blank redact term", func(request *requests.BenchContributeRequest) { request.RedactTerms = []string{"Jane Doe", "   "} }, "redact", benchContributeRequestTestTermReason("2")},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := benchContributeRequestTestValid()
			testCase.change(&request)

			err := request.Validate()

			benchContributeRequestTestRequireInvalid(t, err, testCase.expectedField, testCase.expectedReason)
		})
	}

	t.Run("a term with a comma is one valid term", func(t *testing.T) {
		request := benchContributeRequestTestValid()
		request.RedactTerms = []string{"Doe, Jane"}

		err := request.Validate()

		if err != nil {
			t.Errorf("expected a comma term to be valid, got %v", err)
		}
	})
}
