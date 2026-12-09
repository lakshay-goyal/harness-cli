package mappers

import (
	"harness_cli/internal/dtos"
	"harness_cli/internal/models"
)

// ToLintReportDTO copies the report for printing and counts its errors and warnings.
// Findings keep their order and are never nil, so JSON shows "findings": [] for a clean report.
func ToLintReportDTO(report models.LintReport) dtos.LintReportDTO {
	reportDTO := dtos.LintReportDTO{
		SpecPath: report.SpecPath,
		Passed:   report.Passed,
		RulesRun: report.RulesRun,
		Findings: []dtos.LintFindingDTO{},
	}
	for _, finding := range report.Findings {
		if finding.Severity == models.LintSeverityWarning {
			reportDTO.WarningCount++
		} else {
			reportDTO.ErrorCount++
		}
		reportDTO.Findings = append(reportDTO.Findings, toLintFindingDTO(finding))
	}
	return reportDTO
}

// toLintFindingDTO copies one finding.
func toLintFindingDTO(finding models.LintFinding) dtos.LintFindingDTO {
	return dtos.LintFindingDTO{
		RuleID:   finding.RuleID,
		Severity: finding.Severity,
		NodeID:   finding.NodeID,
		Path:     finding.Path,
		Message:  finding.Message,
	}
}
