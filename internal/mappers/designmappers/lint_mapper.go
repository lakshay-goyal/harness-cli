package designmappers

import (
	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/models/designmodels"
)

// ToLintReportDTO copies the report for printing and counts its errors and warnings.
// Findings keep their order and are never nil, so JSON shows "findings": [] for a clean report.
func ToLintReportDTO(report designmodels.LintReport) designdtos.LintReportDTO {
	reportDTO := designdtos.LintReportDTO{
		SpecPath: report.SpecPath,
		Passed:   report.Passed,
		RulesRun: report.RulesRun,
		Findings: []designdtos.LintFindingDTO{},
	}
	for _, finding := range report.Findings {
		if finding.Severity == designmodels.LintSeverityWarning {
			reportDTO.WarningCount++
		} else {
			reportDTO.ErrorCount++
		}
		reportDTO.Findings = append(reportDTO.Findings, toLintFindingDTO(finding))
	}
	return reportDTO
}

// toLintFindingDTO copies one finding.
func toLintFindingDTO(finding designmodels.LintFinding) designdtos.LintFindingDTO {
	return designdtos.LintFindingDTO{
		RuleID:   finding.RuleID,
		Severity: finding.Severity,
		NodeID:   finding.NodeID,
		Path:     finding.Path,
		Message:  finding.Message,
	}
}
