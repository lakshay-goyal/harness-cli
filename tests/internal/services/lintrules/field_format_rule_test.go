package lintrules_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/types"
)

// fieldFormatTestInput is a spec with fields whose names promise a format, some with and some without one.
func fieldFormatTestInput() types.LintInput {
	return types.LintInput{Spec: &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "formats",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Post": {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{
				"published_at": {Type: "string"},
				"due_date":     {Type: "string"},
				"url":          {Type: "string"},
				"email":        {Type: "string"},
				"created_at":   {Type: "string", Format: "date-time"},
				"link":         {Type: "string", Format: "uri"},
				"count":        {Type: "integer"},
			}},
			"Profile": {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{
				"contact": {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{
					"email": {Type: "string"},
				}},
			}},
		},
		Nodes: []designmodels.SpecNode{{ID: "start", Kind: designmodels.NodeKindTrigger}},
	}}
}

// T6 (S07-052): fields named *_at, *_date, url or email without a format get a warning with the suggested format.
func TestFieldFormatsRuleWarnsWithTheSuggestedFormat(t *testing.T) {
	rule := lintrules.NewFieldFormatsRule()

	findings := policyCheckWithoutPanic(t, rule, fieldFormatTestInput())

	if rule.ID() != "L0-18" || lintrules.FieldFormatsRuleID != "L0-18" {
		t.Errorf("expected rule id L0-18, got %s", rule.ID())
	}
	expected := []struct {
		path       string
		suggestion string
	}{
		{path: "schemas.Post.properties.published_at", suggestion: "format: date-time"},
		{path: "schemas.Post.properties.due_date", suggestion: "format: date"},
		{path: "schemas.Post.properties.url", suggestion: "format: uri"},
		{path: "schemas.Post.properties.email", suggestion: "format: email"},
		{path: "schemas.Profile.properties.contact.properties.email", suggestion: "format: email"},
	}
	if len(findings) != len(expected) {
		t.Fatalf("expected %d warnings, got %+v", len(expected), findings)
	}
	for _, wanted := range expected {
		found := false
		for _, finding := range findings {
			if finding.RuleID != "L0-18" || finding.Severity != designmodels.LintSeverityWarning || finding.Path != wanted.path {
				continue
			}
			if !strings.Contains(finding.Message, wanted.suggestion) {
				t.Errorf("%s: expected the suggestion %q in %q", wanted.path, wanted.suggestion, finding.Message)
			}
			found = true
		}
		if !found {
			t.Errorf("expected an L0-18 warning at %s, got %+v", wanted.path, findings)
		}
	}
}

// T6: a field with a format gets no warning, and a nil spec gives no finding.
func TestFieldFormatsRuleAcceptsAFormatAndANilSpec(t *testing.T) {
	rule := lintrules.NewFieldFormatsRule()
	spec := fieldFormatTestInput().Spec
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{
		"Good": {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{
			"published_at": {Type: "string", Format: "date-time"},
			"due_date":     {Type: "string", Format: "date"},
			"url":          {Type: "string", Format: "uri"},
			"email":        {Type: "string", Format: "email"},
		}},
	}

	goodFindings := policyCheckWithoutPanic(t, rule, types.LintInput{Spec: spec})
	nilFindings := policyCheckWithoutPanic(t, rule, types.LintInput{})

	policyAssertFindings(t, nil, goodFindings)
	policyAssertFindings(t, nil, nilFindings)
}
