package design

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// Limits of a spec review verdict. They match the embedded schema.
const (
	MaximumSpecReviewFindings = 50
	MaximumFindingTextLength  = 1000
	specReviewAttempts        = 2
	// maximumReportedFieldNameLength cuts a field name from the model before it goes into a reason.
	maximumReportedFieldNameLength = 64
)

// Field names a verdict and a finding may have.
var (
	specReviewVerdictFieldNames = []string{"findings"}
	specReviewFindingFieldNames = []string{"severity", "category", "node", "problem", "fix", "evidence"}
)

// ParseSpecReviewVerdict checks a verdict against the strict shape and returns the findings in model order.
// The reason of the error names the first problem, e.g. "findings[2].severity must be block, major or minor".
func ParseSpecReviewVerdict(verdictJSON []byte, nodeIdentifiers []string) ([]designmodels.SpecReviewFinding, error) {
	rawFindings, err := splitSpecReviewVerdict(verdictJSON)
	if err != nil {
		return nil, err
	}
	findings := []designmodels.SpecReviewFinding{}
	for position, rawFinding := range rawFindings {
		finding, err := parseSpecReviewFinding(rawFinding, position, nodeIdentifiers)
		if err != nil {
			return nil, err
		}
		findings = append(findings, finding)
	}
	return findings, nil
}

// splitSpecReviewVerdict checks the outer object and returns the raw text of each finding.
func splitSpecReviewVerdict(verdictJSON []byte) ([]json.RawMessage, error) {
	if !utf8.Valid(verdictJSON) {
		return nil, designerrors.NewErrSpecReviewVerdictInvalid("the verdict is not valid UTF-8")
	}
	fields, err := decodeSpecReviewObject(verdictJSON)
	if err != nil {
		return nil, designerrors.NewErrSpecReviewVerdictInvalid("the verdict must be exactly one JSON object")
	}
	extraNames := specReviewExtraFieldNames(fields, specReviewVerdictFieldNames)
	if len(extraNames) > 0 {
		return nil, designerrors.NewErrSpecReviewVerdictInvalid(fmt.Sprintf("%q is not allowed", shortenSpecReviewFieldName(extraNames[0])))
	}
	rawList, found := fields["findings"]
	if !found {
		return nil, designerrors.NewErrSpecReviewVerdictInvalid("findings is required")
	}
	var rawFindings []json.RawMessage
	if !specReviewStartsWith(rawList, '[') || json.Unmarshal(rawList, &rawFindings) != nil {
		return nil, designerrors.NewErrSpecReviewVerdictInvalid("findings must be an array")
	}
	if len(rawFindings) > MaximumSpecReviewFindings {
		return nil, designerrors.NewErrSpecReviewVerdictInvalid(fmt.Sprintf("findings must have at most %d items", MaximumSpecReviewFindings))
	}
	return rawFindings, nil
}

// decodeSpecReviewObject decodes text that is one JSON object followed only by whitespace.
func decodeSpecReviewObject(text []byte) (map[string]json.RawMessage, error) {
	if !specReviewStartsWith(text, '{') {
		return nil, errors.New("not an object")
	}
	decoder := json.NewDecoder(bytes.NewReader(text))
	var fields map[string]json.RawMessage
	if err := decoder.Decode(&fields); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("text after the object")
	}
	return fields, nil
}

// specReviewStartsWith reports whether the first byte that is not a space is the given byte.
func specReviewStartsWith(text []byte, first byte) bool {
	trimmed := bytes.TrimLeft(text, " \t\r\n")
	return len(trimmed) > 0 && trimmed[0] == first
}

// parseSpecReviewFinding checks one finding and returns it without an id.
func parseSpecReviewFinding(rawFinding json.RawMessage, position int, nodeIdentifiers []string) (designmodels.SpecReviewFinding, error) {
	label := fmt.Sprintf("findings[%d]", position)
	fields, err := decodeSpecReviewObject(rawFinding)
	if err != nil {
		return designmodels.SpecReviewFinding{}, designerrors.NewErrSpecReviewVerdictInvalid(label + " must be an object")
	}
	extraNames := specReviewExtraFieldNames(fields, specReviewFindingFieldNames)
	if len(extraNames) > 0 {
		return designmodels.SpecReviewFinding{}, designerrors.NewErrSpecReviewVerdictInvalid(fmt.Sprintf("%s.%s is not allowed", label, shortenSpecReviewFieldName(extraNames[0])))
	}
	texts := map[string]string{}
	for _, fieldName := range []string{"severity", "node", "problem", "fix", "evidence", "category"} {
		text, err := readSpecReviewText(fields, label, fieldName)
		if err != nil {
			return designmodels.SpecReviewFinding{}, err
		}
		texts[fieldName] = text
	}
	finding := designmodels.SpecReviewFinding{Severity: texts["severity"], Category: texts["category"], Node: texts["node"], Problem: texts["problem"], Fix: texts["fix"], Evidence: texts["evidence"]}
	if err := checkSpecReviewFindingRules(finding, label, nodeIdentifiers); err != nil {
		return designmodels.SpecReviewFinding{}, err
	}
	return finding, nil
}

// specReviewExtraFieldNames returns the field names that are not in allowedNames, in alphabetical order.
func specReviewExtraFieldNames(fields map[string]json.RawMessage, allowedNames []string) []string {
	extraNames := []string{}
	for fieldName := range fields {
		isAllowed := false
		for _, allowedName := range allowedNames {
			if fieldName == allowedName {
				isAllowed = true
			}
		}
		if !isAllowed {
			extraNames = append(extraNames, fieldName)
		}
	}
	sort.Strings(extraNames)
	return extraNames
}

// shortenSpecReviewFieldName cuts a field name chosen by the model so a long one cannot flood a reason.
func shortenSpecReviewFieldName(fieldName string) string {
	runes := []rune(fieldName)
	if len(runes) <= maximumReportedFieldNameLength {
		return fieldName
	}
	return string(runes[:maximumReportedFieldNameLength])
}

// readSpecReviewText returns one string field of a finding, or says it is missing or not a string.
func readSpecReviewText(fields map[string]json.RawMessage, label string, fieldName string) (string, error) {
	rawValue, found := fields[fieldName]
	if !found {
		return "", designerrors.NewErrSpecReviewVerdictInvalid(fmt.Sprintf("%s.%s is required", label, fieldName))
	}
	var text string
	if !specReviewStartsWith(rawValue, '"') || json.Unmarshal(rawValue, &text) != nil {
		return "", designerrors.NewErrSpecReviewVerdictInvalid(fmt.Sprintf("%s.%s must be a string", label, fieldName))
	}
	return text, nil
}

// checkSpecReviewFindingRules applies the value rules of one finding.
func checkSpecReviewFindingRules(finding designmodels.SpecReviewFinding, label string, nodeIdentifiers []string) error {
	switch finding.Severity {
	case designmodels.SpecReviewSeverityBlock, designmodels.SpecReviewSeverityMajor, designmodels.SpecReviewSeverityMinor:
	default:
		return designerrors.NewErrSpecReviewVerdictInvalid(label + ".severity must be block, major or minor")
	}
	switch finding.Category {
	case designmodels.SpecReviewCategoryApprovalRule, designmodels.SpecReviewCategorySafety,
		designmodels.SpecReviewCategoryCorrectness, designmodels.SpecReviewCategoryClarity:
	default:
		return designerrors.NewErrSpecReviewVerdictInvalid(label + ".category must be approval_rule, safety, correctness or clarity")
	}
	if err := checkSpecReviewTextLength(label+".problem", finding.Problem); err != nil {
		return err
	}
	if err := checkSpecReviewTextLength(label+".fix", finding.Fix); err != nil {
		return err
	}
	if err := checkSpecReviewTextLength(label+".evidence", finding.Evidence); err != nil {
		return err
	}
	if finding.Node == "" {
		return nil
	}
	for _, nodeIdentifier := range nodeIdentifiers {
		if nodeIdentifier == finding.Node {
			return nil
		}
	}
	return designerrors.NewErrSpecReviewVerdictInvalid(label + ".node must be empty or the id of a node in the spec")
}

// checkSpecReviewTextLength says a finding text must not be blank and must not be too long.
func checkSpecReviewTextLength(label string, text string) error {
	if strings.TrimSpace(text) == "" {
		return designerrors.NewErrSpecReviewVerdictInvalid(label + " must not be blank")
	}
	if utf8.RuneCountInString(text) > MaximumFindingTextLength {
		return designerrors.NewErrSpecReviewVerdictInvalid(fmt.Sprintf("%s must be at most %d characters", label, MaximumFindingTextLength))
	}
	return nil
}

// guardSpecReviewPath checks the spec path is not blank.
func guardSpecReviewPath(specPath string) error {
	if strings.TrimSpace(specPath) == "" {
		return sharederrors.NewErrInvalidInput("spec_path", "is required")
	}
	return nil
}

// guardSpecIsLoaded makes sure the spec service gave back a spec.
func guardSpecIsLoaded(spec *designmodels.WorkflowSpec, specPath string) error {
	if spec == nil {
		return designerrors.NewErrSpecMalformed(specPath, errors.New("the spec is empty"))
	}
	return nil
}

// isSpecReviewContextError says whether the error is a cancelled or timed out context.
func isSpecReviewContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// isSpecReviewTypedError says whether the error already knows its exit code.
func isSpecReviewTypedError(err error) bool {
	var exitCoder types.ExitCoder
	return errors.As(err, &exitCoder)
}
