package adoptmappers

import (
	"harness_cli/internal/dtos/adoptdtos"
	"harness_cli/internal/models/adoptmodels"
)

// ToAdoptOutcomeDTO maps the adopt outcome to its DTO. Empty lists become [], never null.
func ToAdoptOutcomeDTO(outcome adoptmodels.AdoptOutcome) adoptdtos.AdoptOutcomeDTO {
	outcomeDTO := adoptdtos.AdoptOutcomeDTO{
		SourcePath:    outcome.SourcePath,
		Kind:          outcome.Kind,
		SourceName:    outcome.SourceName,
		SpecID:        outcome.SpecID,
		NodeCount:     outcome.NodeCount,
		EdgeCount:     outcome.EdgeCount,
		Assumptions:   []adoptdtos.AdoptAssumptionDTO{},
		NotImported:   []adoptdtos.AdoptFindingDTO{},
		WrittenFiles:  append([]string{}, outcome.WrittenFiles...),
		VerifyVerdict: outcome.VerifyVerdict,
		ReportPath:    outcome.ReportPath,
	}
	for _, assumption := range outcome.Assumptions {
		outcomeDTO.Assumptions = append(outcomeDTO.Assumptions, adoptdtos.AdoptAssumptionDTO{Slot: assumption.Slot, Value: assumption.Value, Assumed: assumption.Assumed})
	}
	for _, finding := range outcome.NotImported {
		outcomeDTO.NotImported = append(outcomeDTO.NotImported, adoptdtos.AdoptFindingDTO{Part: finding.Part, Reason: finding.Reason})
	}
	return outcomeDTO
}
