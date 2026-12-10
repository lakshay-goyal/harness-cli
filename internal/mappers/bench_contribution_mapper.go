package mappers

import (
	"harness_cli/internal/dtos"
	"harness_cli/internal/models"
)

// benchContributionRecordFile is contribution.json, the file the service writes last
// (the same name as repositories.BenchContributionRecordFileName; mappers do not import repositories).
// The record lists only the three draft files, so the mapper adds it for the user.
const benchContributionRecordFile = "contribution.json"

// ToBenchContributionDTO turns a written draft into what the user sees: the record's files plus
// contribution.json last, the counts in rule order and the review notes. It copies every slice, so the DTO
// never shares memory with the result.
func ToBenchContributionDTO(result *models.BenchContributionResult) dtos.BenchContributionDTO {
	files := append([]string{}, result.Record.Files...)
	files = append(files, benchContributionRecordFile)
	return dtos.BenchContributionDTO{
		TaskID:        result.Record.TaskID,
		Folder:        result.Folder,
		Files:         files,
		Anonymization: toBenchContributionCountDTOs(result.Record.Anonymization),
		ReviewNotes:   append([]string{}, result.Record.ReviewNotes...),
	}
}

// toBenchContributionCountDTOs copies the anonymizer counts in the order they came, one row per rule.
func toBenchContributionCountDTOs(counts []models.AnonymizationCount) []dtos.BenchContributionCountDTO {
	rows := []dtos.BenchContributionCountDTO{}
	for _, count := range counts {
		rows = append(rows, dtos.BenchContributionCountDTO{Rule: count.Rule, Count: count.Count})
	}
	return rows
}
