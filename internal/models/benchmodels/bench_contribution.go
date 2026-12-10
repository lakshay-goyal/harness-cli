package benchmodels

import "time"

// CurrentBenchContributionSchemaVersion is the contribution.json format.
const CurrentBenchContributionSchemaVersion = 1

// Fixed values of a contribution drafted from a production failure.
const (
	BenchContributionStatusDraft             = "draft"
	BenchContributionSourceProductionFailure = "production_failure"
	BenchContributionConsentMethodFlag       = "--consent flag"
	BenchContributionTaskIDPrefix            = "prod-"
	BenchContributionOracleWindow            = "7d"
)

// Anonymizer rule ids, in the order they run (R09).
const (
	AnonymizerRuleSecret    = "secret"
	AnonymizerRuleKnownTerm = "known_term"
	AnonymizerRuleURL       = "url"
	AnonymizerRuleEmail     = "email"
	AnonymizerRulePhone     = "phone"
)

// Markers that replace what the anonymizer removes. Secrets use SecretRedactionMarker "[REDACTED]" (S13).
const (
	AnonymizerMarkerKnownTerm = "[PERSONAL]"
	AnonymizerMarkerURLRest   = "[URL]"
	AnonymizerMarkerEmail     = "[EMAIL]"
	AnonymizerMarkerPhone     = "[PHONE]"
)

// AnonymizationCount is how many replacements one rule made. It never holds the replaced text.
type AnonymizationCount struct {
	Rule  string `json:"rule"`
	Count int    `json:"count"`
}

// BenchContributionConsent records how and when the user agreed.
type BenchContributionConsent struct {
	Given   bool      `json:"given"`
	Method  string    `json:"method"`
	GivenAt time.Time `json:"given_at"`
}

// BenchContribution is contribution.json: the record of one draft task built from a production failure.
type BenchContribution struct {
	SchemaVersion  int                      `json:"schema_version"`
	TaskID         string                   `json:"task_id"`
	Status         string                   `json:"status"`
	Source         string                   `json:"source"`
	Consent        BenchContributionConsent `json:"consent"`
	CreatedAt      time.Time                `json:"created_at"`
	Files          []string                 `json:"files"`
	Anonymization  []AnonymizationCount     `json:"anonymization"`
	ReviewRequired bool                     `json:"review_required"`
	ReviewNotes    []string                 `json:"review_notes"`
}

// BenchContributionDraft is the in-memory draft before it is written.
type BenchContributionDraft struct {
	Task *BenchTask // Persona and ReferenceSpec filled
}

// BenchContributionResult is what ContributeProductionFailure returns.
type BenchContributionResult struct {
	Record BenchContribution
	Folder string // absolute or store-relative folder for messages, from the repository
}

// BenchContributionReviewNotes returns the four fixed review notes of every draft, in order. It builds a new
// slice on every call, so no caller can change another caller's notes.
func BenchContributionReviewNotes() []string {
	return []string{
		"Names and other personal details inside free text are not found automatically: read every text field of every file.",
		"reference_spec.yaml is the workflow that failed in production, not an expert reference: correct it before use.",
		"persona.yaml answers come from your intent: rewrite any answer that still identifies you or your accounts.",
		"Nothing was sent anywhere. To use this task, copy the folder into a task directory and run forge bench run --tasks <dir>.",
	}
}
