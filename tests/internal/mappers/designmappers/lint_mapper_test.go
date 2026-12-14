package designmappers_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	designmappers "harness_cli/internal/mappers/designmappers"

	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/models/designmodels"
)

// T24 (R20): the DTO copies the report, counts errors and warnings, and prints empty findings as [] in JSON.
func TestToLintReportDTOCountsErrorsAndWarnings(t *testing.T) {
	report := designmodels.LintReport{
		SpecPath: "spec.yaml",
		RulesRun: 2,
		Passed:   false,
		Findings: []designmodels.LintFinding{
			{RuleID: "L0-01", Severity: designmodels.LintSeverityError, NodeID: "archive", Path: "nodes[6]", Message: "archive has no edges"},
			{RuleID: "L0-02", Severity: designmodels.LintSeverityError, NodeID: "archive", Path: "nodes[6].in.row", Message: "not upstream"},
			{RuleID: "L0-02", Severity: designmodels.LintSeverityWarning, NodeID: "publish", Path: "nodes[4].in.link", Message: "optional"},
		},
	}

	reportDTO := designmappers.ToLintReportDTO(report)
	emptyDTO := designmappers.ToLintReportDTO(designmodels.LintReport{SpecPath: "spec.yaml", RulesRun: 2, Passed: true})

	if reportDTO.SpecPath != "spec.yaml" || reportDTO.Passed || reportDTO.RulesRun != 2 {
		t.Errorf("expected spec.yaml, failed, 2 rules, got %+v", reportDTO)
	}
	if reportDTO.ErrorCount != 2 || reportDTO.WarningCount != 1 {
		t.Errorf("expected 2 errors and 1 warning, got %d and %d", reportDTO.ErrorCount, reportDTO.WarningCount)
	}
	expectedFirstFinding := designdtos.LintFindingDTO{RuleID: "L0-01", Severity: "error", NodeID: "archive", Path: "nodes[6]", Message: "archive has no edges"}
	if len(reportDTO.Findings) != 3 || !reflect.DeepEqual(reportDTO.Findings[0], expectedFirstFinding) {
		t.Errorf("expected 3 findings starting with %+v, got %+v", expectedFirstFinding, reportDTO.Findings)
	}
	if reportDTO.Findings[2].Severity != "warning" || reportDTO.Findings[2].Path != "nodes[4].in.link" {
		t.Errorf("expected the warning kept in order, got %+v", reportDTO.Findings[2])
	}
	if emptyDTO.Findings == nil || emptyDTO.ErrorCount != 0 || emptyDTO.WarningCount != 0 || !emptyDTO.Passed {
		t.Errorf("expected an empty non-nil findings list and zero counts, got %#v", emptyDTO)
	}
	encoded, err := json.Marshal(emptyDTO)
	if err != nil {
		t.Fatalf("could not encode the DTO: %v", err)
	}
	if !strings.Contains(string(encoded), `"findings":[]`) {
		t.Errorf("expected \"findings\":[] in JSON, got %s", encoded)
	}
	for _, key := range []string{`"spec_path"`, `"passed"`, `"rules_run"`, `"error_count"`, `"warning_count"`} {
		if !strings.Contains(string(encoded), key) {
			t.Errorf("expected key %s in JSON, got %s", key, encoded)
		}
	}
}
