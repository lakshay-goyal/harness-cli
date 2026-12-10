package requests

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
)

// Limits for the --redact terms of BenchContributeRequest.
const (
	maxRedactTerms     = 50
	minRedactTermRunes = 3
	maxRedactTermBytes = 200
)

// benchContributeRunIDPattern is the S51 run id shape, for example run-20261128T130000-a1b2c3.
var benchContributeRunIDPattern = regexp.MustCompile(`^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$`)

// BenchContributeRequest is the input of `forge bench contribute`.
type BenchContributeRequest struct {
	RunID         string // the first argument, "" when there is none
	ArgumentCount int
	Consent       bool
	Category      string
	Difficulty    string
	Feasibility   string // the flag default is "feasible"
	RedactTerms   []string
}

// Validate checks shape only. Consent is a gate checked by the service (R01).
func (request BenchContributeRequest) Validate() error {
	if request.ArgumentCount != 1 {
		return sharederrors.NewErrInvalidInput("run-id", "give exactly one run id")
	}
	if !benchContributeRunIDPattern.MatchString(request.RunID) {
		return sharederrors.NewErrInvalidInput("run-id", "must look like run-20261128T130000-a1b2c3")
	}
	if !isBenchContributeValueAllowed(request.Category, benchContributeCategories()) {
		return sharederrors.NewErrInvalidInput("category", "must be one of "+strings.Join(benchContributeCategories(), ", "))
	}
	if !isBenchContributeValueAllowed(request.Difficulty, []string{benchmodels.BenchDifficultyEasy, benchmodels.BenchDifficultyMedium, benchmodels.BenchDifficultyHard}) {
		return sharederrors.NewErrInvalidInput("difficulty", "must be easy, medium or hard")
	}
	feasibilities := []string{benchmodels.BenchFeasibilityFeasible, benchmodels.BenchFeasibilityUnderspecified, benchmodels.BenchFeasibilityPartlyInfeasible}
	if !isBenchContributeValueAllowed(request.Feasibility, feasibilities) {
		return sharederrors.NewErrInvalidInput("feasibility", "must be feasible, underspecified or partly_infeasible")
	}
	return validateBenchContributeRedactTerms(request.RedactTerms)
}

// benchContributeCategories lists the seven ForgeBench categories in their documented order.
func benchContributeCategories() []string {
	return []string{
		benchmodels.BenchCategoryOutreachEmail, benchmodels.BenchCategorySocialPosting, benchmodels.BenchCategoryJobSearch,
		benchmodels.BenchCategoryInvoicing, benchmodels.BenchCategoryLeadEnrichment, benchmodels.BenchCategoryReporting,
		benchmodels.BenchCategorySupportTriage,
	}
}

// isBenchContributeValueAllowed reports whether value is exactly one of the allowed values.
func isBenchContributeValueAllowed(value string, allowedValues []string) bool {
	for _, allowedValue := range allowedValues {
		if value == allowedValue {
			return true
		}
	}
	return false
}

// validateBenchContributeRedactTerms checks the number of --redact terms and each term's shape. A reason names the term by
// its 1-based number and never quotes it, because a term is personal data.
func validateBenchContributeRedactTerms(redactTerms []string) error {
	if len(redactTerms) > maxRedactTerms {
		return sharederrors.NewErrInvalidInput("redact", fmt.Sprintf("at most %d terms", maxRedactTerms))
	}
	for termIndex, redactTerm := range redactTerms {
		if isValidBenchContributeRedactTerm(redactTerm) {
			continue
		}
		reason := fmt.Sprintf("term %d must be %d to %d characters without [, ] or a line break",
			termIndex+1, minRedactTermRunes, maxRedactTermBytes)
		return sharederrors.NewErrInvalidInput("redact", reason)
	}
	return nil
}

// isValidBenchContributeRedactTerm reports whether one trimmed term has 3+ runes, at most 200 bytes and no [, ] or line break.
func isValidBenchContributeRedactTerm(redactTerm string) bool {
	trimmedTerm := strings.TrimSpace(redactTerm)
	if utf8.RuneCountInString(trimmedTerm) < minRedactTermRunes {
		return false
	}
	if len(trimmedTerm) > maxRedactTermBytes {
		return false
	}
	return !strings.ContainsAny(trimmedTerm, "[]\n\r")
}
