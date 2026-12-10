package mappers

import (
	"harness_cli/internal/dtos"
	"harness_cli/internal/models"
)

// ToAdoptOutcomeDTO maps the adopt outcome to its DTO. Empty lists become [], never null.
func ToAdoptOutcomeDTO(outcome models.AdoptOutcome) dtos.AdoptOutcomeDTO {
	outcomeDTO := dtos.AdoptOutcomeDTO{
		SourcePath:    outcome.SourcePath,
		Kind:          outcome.Kind,
		SourceName:    outcome.SourceName,
		SpecID:        outcome.SpecID,
		NodeCount:     outcome.NodeCount,
		EdgeCount:     outcome.EdgeCount,
		Assumptions:   []dtos.AdoptAssumptionDTO{},
		NotImported:   []dtos.AdoptFindingDTO{},
		WrittenFiles:  append([]string{}, outcome.WrittenFiles...),
		VerifyVerdict: outcome.VerifyVerdict,
		ReportPath:    outcome.ReportPath,
	}
	for _, assumption := range outcome.Assumptions {
		outcomeDTO.Assumptions = append(outcomeDTO.Assumptions, dtos.AdoptAssumptionDTO{Slot: assumption.Slot, Value: assumption.Value, Assumed: assumption.Assumed})
	}
	for _, finding := range outcome.NotImported {
		outcomeDTO.NotImported = append(outcomeDTO.NotImported, dtos.AdoptFindingDTO{Part: finding.Part, Reason: finding.Reason})
	}
	return outcomeDTO
}
