package intakemappers

import (
	"harness_cli/internal/dtos/intakedtos"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
)

// intakeIntentPath is the project-relative path of the intent contract that intake prints.
const intakeIntentPath = ".forge/intent.yaml"

// intentSignedTimeFormat shows the signing time in UTC, such as "2026-11-28 09:00 UTC".
const intentSignedTimeFormat = "2006-01-02 15:04 UTC"

// ToIntakeResultDTO maps a drafted intent to what `forge intake` prints. Lists are never nil.
func ToIntakeResultDTO(intent *intakemodels.IntentContract) intakedtos.IntakeResultDTO {
	resultDTO := intakedtos.IntakeResultDTO{
		IntentPath:      intakeIntentPath,
		Goal:            intent.Goal,
		RecipeID:        intent.RecipeID,
		Autonomy:        string(intent.Autonomy),
		RegulatedDomain: intent.RegulatedDomain,
		AnsweredSlots:   []string{},
		AssumedSlots:    []string{},
		Criteria:        []intakedtos.IntakeCriterionDTO{},
	}
	for _, assumption := range intent.Assumptions {
		if assumption.Assumed {
			resultDTO.AssumedSlots = append(resultDTO.AssumedSlots, assumption.Slot)
		} else {
			resultDTO.AnsweredSlots = append(resultDTO.AnsweredSlots, assumption.Slot)
		}
	}
	for _, criterion := range intent.SuccessCriteria {
		criterionDTO := intakedtos.IntakeCriterionDTO{ID: criterion.ID, Text: criterion.Text, Check: criterion.Check, Rubric: criterion.Rubric}
		resultDTO.Criteria = append(resultDTO.Criteria, criterionDTO)
	}
	return resultDTO
}

// ToIntentSignedDTO maps a signed intent to what `forge intent sign` prints; without a signature it is the zero DTO.
func ToIntentSignedDTO(intent *intakemodels.IntentContract) intakedtos.IntentSignedDTO {
	if intent == nil || intent.Signature == nil {
		return intakedtos.IntentSignedDTO{}
	}
	return intakedtos.IntentSignedDTO{
		IntentPath:  intakeIntentPath,
		SignedBy:    intent.Signature.SignedBy,
		SignedAt:    intent.Signature.SignedAt.UTC().Format(intentSignedTimeFormat),
		ContentHash: intent.Signature.ContentHash,
		Gate:        string(sharedmodels.GateIntentSigned),
	}
}

// ToDifficultySummaryDTO maps the service's difficulty summary to the command DTO.
func ToDifficultySummaryDTO(summary string) intakedtos.DifficultySummaryDTO {
	return intakedtos.DifficultySummaryDTO{Summary: summary}
}
