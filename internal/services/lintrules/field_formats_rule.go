package lintrules

import (
	"fmt"
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// FieldFormatsRuleID is the id of the rule that warns about date, url and email fields without a format.
const FieldFormatsRuleID = "L0-18"

// fieldFormatsRuleTitle is the short name of L0-18.
const fieldFormatsRuleTitle = "field-formats"

// fieldFormatsRule is L0-18: a string field named *_at, *_date, url or email without a format is a warning with
// the suggested format, so generated test values are realistic dates, urls and emails (S07 step 4).
type fieldFormatsRule struct{}

// NewFieldFormatsRule builds the L0-18 rule.
func NewFieldFormatsRule() types.Rule {
	return fieldFormatsRule{}
}

// ID returns "L0-18".
func (rule fieldFormatsRule) ID() string { return FieldFormatsRuleID }

// Title returns "field-formats".
func (rule fieldFormatsRule) Title() string { return fieldFormatsRuleTitle }

// Check walks every schema and its nested properties in name order and warns about each field without a format.
func (rule fieldFormatsRule) Check(input types.LintInput) []designmodels.LintFinding {
	if input.Spec == nil {
		return nil
	}
	findings := []designmodels.LintFinding{}
	for _, schemaName := range sortedSchemaNames(input.Spec.Schemas) {
		prefix := "schemas." + DisplayName(schemaName)
		findings = append(findings, checkSchemaFieldFormats(prefix, input.Spec.Schemas[schemaName])...)
	}
	return findings
}

// checkSchemaFieldFormats checks the properties of one schema and recurses into nested objects and arrays.
func checkSchemaFieldFormats(prefix string, schema designmodels.JSONSchemaSubset) []designmodels.LintFinding {
	findings := []designmodels.LintFinding{}
	for _, propertyName := range sortedSchemaNames(schema.Properties) {
		property := schema.Properties[propertyName]
		propertyPrefix := prefix + ".properties." + DisplayName(propertyName)
		if suggested, wanted := suggestedFormatFor(propertyName, property); wanted {
			message := fmt.Sprintf("field %s has no format; add format: %s so test values are real", DisplayName(propertyName), suggested)
			findings = append(findings, newLintFinding(FieldFormatsRuleID, designmodels.LintSeverityWarning, "", propertyPrefix, message))
		}
		findings = append(findings, checkSchemaFieldFormats(propertyPrefix, property)...)
		if property.Items != nil {
			findings = append(findings, checkSchemaFieldFormats(propertyPrefix+".items", *property.Items)...)
		}
	}
	return findings
}

// suggestedFormatFor returns the format a field name promises, or false when the field is fine.
func suggestedFormatFor(propertyName string, property designmodels.JSONSchemaSubset) (string, bool) {
	if property.Type != "string" || !isBlank(property.Format) {
		return "", false
	}
	lowerName := strings.ToLower(propertyName)
	switch {
	case strings.HasSuffix(lowerName, "_at"):
		return "date-time", true
	case strings.HasSuffix(lowerName, "_date"):
		return "date", true
	case lowerName == "url":
		return "uri", true
	case lowerName == "email":
		return "email", true
	}
	return "", false
}
