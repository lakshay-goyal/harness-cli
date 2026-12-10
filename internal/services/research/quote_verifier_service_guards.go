package research

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/researchmodels"
)

// Quote and verdict limits (spec S31 §4.2, §4.7, R12, R15).
const (
	minimumQuoteTokens        = 4
	maximumQuoteTokens        = 200
	maximumVerdictReasonRunes = 500
	quoteVerifierClaimField   = "claim"
	quoteVerifierClaimsField  = "claims"
)

// The answers the quote-support judge may give (§4.7).
const (
	quoteSupportVerdictSupports       = "supports"
	quoteSupportVerdictDoesNotSupport = "does_not_support"
	quoteSupportVerdictUnclear        = "unclear"
)

// quoteSupportVerdict is the judge's answer. Pointers tell a missing or null field apart from an empty one.
type quoteSupportVerdict struct {
	Verdict *string `json:"verdict"`
	Reason  *string `json:"reason"`
}

// guardClaimsCanBeChecked makes sure every claim has an id that is not blank or repeated, at least one source,
// and a URL on every source (R21). The error names the first bad field, for example "claims[1].id".
func guardClaimsCanBeChecked(claims []researchmodels.Claim) error {
	seenIdentifiers := map[string]bool{}
	for index, claim := range claims {
		fieldPrefix := fmt.Sprintf("%s[%d]", quoteVerifierClaimsField, index)
		if err := guardClaimCanBeChecked(fieldPrefix, claim); err != nil {
			return err
		}
		if seenIdentifiers[claim.ID] {
			return sharederrors.NewErrInvalidInput(fieldPrefix+".id", "is duplicated")
		}
		seenIdentifiers[claim.ID] = true
	}
	return nil
}

// guardClaimCanBeChecked makes sure one claim has an id, at least one source and a URL on every source.
func guardClaimCanBeChecked(fieldPrefix string, claim researchmodels.Claim) error {
	if strings.TrimSpace(claim.ID) == "" {
		return sharederrors.NewErrInvalidInput(fieldPrefix+".id", "is required")
	}
	if len(claim.Sources) == 0 {
		return sharederrors.NewErrInvalidInput(fieldPrefix+".sources", "needs at least one source")
	}
	for index, source := range claim.Sources {
		if strings.TrimSpace(source.URL) == "" {
			return sharederrors.NewErrInvalidInput(fmt.Sprintf("%s.sources[%d].url", fieldPrefix, index), "is required")
		}
	}
	return nil
}

// isUsableQuote reports whether a normalised quote has between 4 and 200 tokens (R12). Shorter quotes match
// too easily and longer ones are not quotes; neither is judged.
func isUsableQuote(normalizedQuote string) bool {
	tokenCount := quoteTokenCount(normalizedQuote)
	return tokenCount >= minimumQuoteTokens && tokenCount <= maximumQuoteTokens
}

// parseQuoteSupportVerdict reads the judge's answer strictly (R15, §4.7): exactly one JSON object, no other
// field, both fields present, the verdict in the enum and a reason of at most 500 characters.
func parseQuoteSupportVerdict(verdictJSON json.RawMessage) (string, bool) {
	decoder := json.NewDecoder(bytes.NewReader(verdictJSON))
	decoder.DisallowUnknownFields()
	var verdict quoteSupportVerdict
	if err := decoder.Decode(&verdict); err != nil {
		return "", false
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return "", false
	}
	if verdict.Verdict == nil || verdict.Reason == nil {
		return "", false
	}
	if !isQuoteSupportVerdictValue(*verdict.Verdict) {
		return "", false
	}
	return *verdict.Verdict, utf8.RuneCountInString(*verdict.Reason) <= maximumVerdictReasonRunes
}

// isQuoteSupportVerdictValue reports whether a verdict is one of the three the schema allows.
func isQuoteSupportVerdictValue(verdict string) bool {
	switch verdict {
	case quoteSupportVerdictSupports, quoteSupportVerdictDoesNotSupport, quoteSupportVerdictUnclear:
		return true
	}
	return false
}

// sourceOutcomeForVerdict maps a valid verdict to a source outcome: only "supports" supports (R14).
func sourceOutcomeForVerdict(verdict string) string {
	if verdict == quoteSupportVerdictSupports {
		return SourceOutcomeSupported
	}
	return SourceOutcomeNotSupported
}

// sourceOutcomeForRefusal maps a fetch refusal to a source outcome and a detail without page text.
func sourceOutcomeForRefusal(refusedError *researcherrors.ErrPageFetchRefused) (string, string) {
	switch refusedError.Reason {
	case researcherrors.FetchRefusedRobotsDisallowed:
		return SourceOutcomeRobotsDisallowed, refusedError.Reason
	case researcherrors.FetchRefusedHTTPStatus:
		return SourceOutcomeFetchFailed, refusedError.Detail
	}
	return SourceOutcomeUnsupportedContent, refusedError.Reason
}
