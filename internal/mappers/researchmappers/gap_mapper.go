package researchmappers

import (
	"strings"
	"unicode"

	"harness_cli/internal/dtos/researchdtos"
	"harness_cli/internal/models"
)

// ToGapAnalysisDTO turns a reference workflow and a gap list into what `forge gaps` shows.
// Every text from the model is sanitised, and the slices are never nil, so JSON shows [] and not null.
func ToGapAnalysisDTO(reference *models.ReferenceWorkflow, gaps *models.GapList, analyzed bool) researchdtos.GapAnalysisDTO {
	analysisDTO := researchdtos.GapAnalysisDTO{
		Reference: toGapReferenceStepDTOs(reference),
		Gaps:      []researchdtos.GapDTO{},
		Analyzed:  analyzed,
	}
	if gaps == nil {
		return analysisDTO
	}
	for _, gap := range gaps.Gaps {
		analysisDTO.Gaps = append(analysisDTO.Gaps, toGapDTO(gap))
		addGapToCounts(&analysisDTO, gap)
	}
	return analysisDTO
}

// ToGapDecisionCountsDTO counts the adopted, rejected, deferred and overridden gaps of a list (nil counts as empty).
func ToGapDecisionCountsDTO(gaps *models.GapList) researchdtos.GapDecisionCountsDTO {
	countsDTO := researchdtos.GapDecisionCountsDTO{}
	if gaps == nil {
		return countsDTO
	}
	for _, gap := range gaps.Gaps {
		switch gap.Decision {
		case models.GapDecisionAdopted:
			countsDTO.Adopted++
		case models.GapDecisionRejected:
			countsDTO.Rejected++
		case models.GapDecisionDeferred:
			countsDTO.Deferred++
		}
		if gap.Override {
			countsDTO.Overrides++
		}
	}
	return countsDTO
}

// toGapReferenceStepDTOs copies every step of the reference workflow, in order.
func toGapReferenceStepDTOs(reference *models.ReferenceWorkflow) []researchdtos.ReferenceStepDTO {
	stepDTOs := []researchdtos.ReferenceStepDTO{}
	if reference == nil {
		return stepDTOs
	}
	for _, step := range reference.Steps {
		stepDTOs = append(stepDTOs, researchdtos.ReferenceStepDTO{
			Order:    step.Order,
			Text:     sanitizeGapText(step.Text),
			ClaimIDs: copyGapClaimIDs(step.ClaimIDs),
		})
	}
	return stepDTOs
}

// toGapDTO copies one gap with every text sanitised.
func toGapDTO(gap models.Gap) researchdtos.GapDTO {
	return researchdtos.GapDTO{
		ID:           sanitizeGapText(gap.ID),
		Severity:     sanitizeGapText(gap.Severity),
		RequestSays:  sanitizeGapText(gap.RequestSays),
		PracticeSays: sanitizeGapText(gap.PracticeSays),
		ClaimIDs:     copyGapClaimIDs(gap.ClaimIDs),
		Decision:     sanitizeGapText(gap.Decision),
		Reason:       sanitizeGapText(gap.Reason),
		Override:     gap.Override,
	}
}

// addGapToCounts adds one gap to the severity counts and, when it waits for a decision, to the pending count.
func addGapToCounts(analysisDTO *researchdtos.GapAnalysisDTO, gap models.Gap) {
	switch gap.Severity {
	case models.GapSeverityMust:
		analysisDTO.Counts.Must++
	case models.GapSeverityShould:
		analysisDTO.Counts.Should++
	case models.GapSeverityCould:
		analysisDTO.Counts.Could++
	}
	if gap.Decision == models.GapDecisionPending {
		analysisDTO.Pending++
	}
}

// copyGapClaimIDs returns a sanitised copy of the claim ids, never nil.
func copyGapClaimIDs(claimIDs []string) []string {
	copied := []string{}
	for _, claimID := range claimIDs {
		copied = append(copied, sanitizeGapText(claimID))
	}
	return copied
}

// ToPlainGapText makes model text safe for a terminal with the same rule as every gap DTO, so the gap
// questions the service asks are cleaned exactly like the rows `forge gaps` prints.
func ToPlainGapText(text string) string {
	return sanitizeGapText(text)
}

// sanitizeGapText makes model text safe for a terminal: newlines and tabs become one space, every other
// control character (ESC, BEL, carriage return, DEL, C1 codes) is dropped, and the ends are trimmed.
func sanitizeGapText(text string) string {
	var cleaned strings.Builder
	for _, character := range text {
		if character == '\n' || character == '\t' {
			cleaned.WriteRune(' ')
			continue
		}
		if unicode.IsControl(character) {
			continue
		}
		cleaned.WriteRune(character)
	}
	return strings.TrimSpace(cleaned.String())
}
