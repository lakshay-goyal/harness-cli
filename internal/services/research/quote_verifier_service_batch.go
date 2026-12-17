package research

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

// quoteSupportBatchMaterials is the untrusted input of one batch judge call, in the key order of its rubric.
type quoteSupportBatchMaterials struct {
	Facts []quoteSupportBatchFact `json:"facts"`
}

// quoteSupportBatchFact is one fact (claim and source quote) inside the batch materials.
type quoteSupportBatchFact struct {
	ID          string `json:"id"`
	Claim       string `json:"claim"`
	Quote       string `json:"quote"`
	SourceURL   string `json:"source_url"`
	PageExcerpt string `json:"page_excerpt"`
}

// quoteSupportBatchVerdict is the judge's answer to a batch call. Pointers tell a missing or null field apart
// from an empty one.
type quoteSupportBatchVerdict struct {
	Verdicts *[]quoteSupportBatchItemVerdict `json:"verdicts"`
}

// quoteSupportBatchItemVerdict is one verdict of a batch answer.
type quoteSupportBatchItemVerdict struct {
	ID      *string `json:"id"`
	Verdict *string `json:"verdict"`
	Reason  *string `json:"reason"`
}

// encodeQuoteSupportBatchMaterials writes the batch materials as compact JSON without HTML escaping.
func encodeQuoteSupportBatchMaterials(materials quoteSupportBatchMaterials) (json.RawMessage, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(materials); err != nil {
		return nil, err
	}
	return json.RawMessage(bytes.TrimSpace(buffer.Bytes())), nil
}

// parseQuoteSupportBatchVerdict reads a batch answer strictly: exactly one JSON object, no other field, and one
// verdict for every expected id, with no missing, extra or repeated id (slice 13). A refused answer is retried
// one fact at a time by the caller.
func parseQuoteSupportBatchVerdict(verdictJSON json.RawMessage, expectedIDs []string) (map[string]string, bool) {
	items, ok := decodeQuoteSupportBatchVerdict(verdictJSON)
	if !ok || len(items) != len(expectedIDs) {
		return nil, false
	}
	verdicts, ok := quoteSupportVerdictsByID(items)
	if !ok {
		return nil, false
	}
	if !quoteSupportVerdictsMatchIDs(verdicts, expectedIDs) {
		return nil, false
	}
	return verdicts, true
}

// decodeQuoteSupportBatchVerdict reads exactly one batch verdict object with no unknown field or trailing data.
func decodeQuoteSupportBatchVerdict(verdictJSON json.RawMessage) ([]quoteSupportBatchItemVerdict, bool) {
	decoder := json.NewDecoder(bytes.NewReader(verdictJSON))
	decoder.DisallowUnknownFields()
	var answer quoteSupportBatchVerdict
	if err := decoder.Decode(&answer); err != nil {
		return nil, false
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, false
	}
	if answer.Verdicts == nil {
		return nil, false
	}
	return *answer.Verdicts, true
}

// quoteSupportVerdictsByID checks each item strictly and returns its verdict keyed by id.
func quoteSupportVerdictsByID(items []quoteSupportBatchItemVerdict) (map[string]string, bool) {
	verdicts := map[string]string{}
	for _, item := range items {
		identifier, verdict, ok := parseQuoteSupportBatchItem(item)
		if !ok || verdicts[identifier] != "" {
			return nil, false
		}
		verdicts[identifier] = verdict
	}
	return verdicts, true
}

// parseQuoteSupportBatchItem checks the id, verdict and reason of one batch verdict item.
func parseQuoteSupportBatchItem(item quoteSupportBatchItemVerdict) (string, string, bool) {
	if item.ID == nil || item.Verdict == nil || item.Reason == nil {
		return "", "", false
	}
	identifier := strings.TrimSpace(*item.ID)
	if identifier == "" || !isQuoteSupportVerdictValue(*item.Verdict) {
		return "", "", false
	}
	if utf8.RuneCountInString(*item.Reason) > maximumVerdictReasonRunes {
		return "", "", false
	}
	return identifier, *item.Verdict, true
}

// quoteSupportVerdictsMatchIDs reports whether every expected id has a verdict.
func quoteSupportVerdictsMatchIDs(verdicts map[string]string, expectedIDs []string) bool {
	for _, expectedID := range expectedIDs {
		if _, found := verdicts[expectedID]; !found {
			return false
		}
	}
	return true
}
