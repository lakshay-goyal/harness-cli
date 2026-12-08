package mappers

import (
	"strings"
	"time"
	"unicode"

	"harness_cli/internal/dtos"
	"harness_cli/internal/models"
)

// controlCharacterReplacement stands in for every control character in text that came from intent.yaml,
// so a hand-edited file cannot move the cursor, change colours or fake extra output lines.
const controlCharacterReplacement = "?"

// ToIntentDTO turns a described contract into what `forge intent show` prints.
func ToIntentDTO(description models.IntentDescription) dtos.IntentDTO {
	intent := description.Intent
	intentDTO := dtos.IntentDTO{
		Location:          description.Location,
		Goal:              intentPrintableText(intent.Goal),
		OwnerTimezone:     intentPrintableText(intent.OwnerTimezone),
		TriggerType:       intentPrintableText(intent.Trigger.Type),
		TriggerEvery:      intentPrintableText(intent.Trigger.Every),
		TriggerCron:       intentPrintableText(intent.Trigger.Cron),
		Autonomy:          intentPrintableText(string(intent.Autonomy)),
		CanaryRuns:        intent.CanaryRuns,
		Inputs:            toNamedSourceNames(intent.Inputs),
		Outputs:           toNamedSourceNames(intent.Outputs),
		Constraints:       toPrintableTexts(intent.Constraints),
		BudgetUSDPerMonth: intent.Budget.LLMUSDPerMonth,
		SuccessCriteria:   toSuccessCriterionDTOs(intent.SuccessCriteria),
		ContentHash:       description.ContentHash,
	}
	if intent.Signature != nil {
		intentDTO.Signed = true
		intentDTO.SignedBy = intentPrintableText(intent.Signature.SignedBy)
		intentDTO.SignedAt = intent.Signature.SignedAt.UTC().Format(time.RFC3339)
		intentDTO.SignatureMatches = description.SignatureMatches
	}
	return intentDTO
}

// ToValidationProblemDTOs turns validation problems into printable lines; the result is never nil.
func ToValidationProblemDTOs(problems []models.ValidationProblem) []dtos.ValidationProblemDTO {
	problemDTOs := []dtos.ValidationProblemDTO{}
	for _, problem := range problems {
		problemDTOs = append(problemDTOs, dtos.ValidationProblemDTO{
			Path:    intentPrintableText(problem.Path),
			Message: intentPrintableText(problem.Message),
		})
	}
	return problemDTOs
}

// toNamedSourceNames keeps only the names of the inputs or outputs.
func toNamedSourceNames(sources []models.NamedSource) []string {
	names := []string{}
	for _, source := range sources {
		names = append(names, intentPrintableText(source.Name))
	}
	return names
}

// toPrintableTexts cleans every text in a list; the result is never nil.
func toPrintableTexts(texts []string) []string {
	printableTexts := []string{}
	for _, text := range texts {
		printableTexts = append(printableTexts, intentPrintableText(text))
	}
	return printableTexts
}

// toSuccessCriterionDTOs maps each criterion; the result is never nil.
func toSuccessCriterionDTOs(criteria []models.SuccessCriterion) []dtos.SuccessCriterionDTO {
	criterionDTOs := []dtos.SuccessCriterionDTO{}
	for _, criterion := range criteria {
		criterionDTOs = append(criterionDTOs, dtos.SuccessCriterionDTO{
			ID:     intentPrintableText(criterion.ID),
			Text:   intentPrintableText(criterion.Text),
			Check:  intentPrintableText(criterion.Check),
			Rubric: intentPrintableText(criterion.Rubric),
		})
	}
	return criterionDTOs
}

// intentPrintableText replaces every control character (Unicode category Cc, such as ESC or a newline) with "?".
func intentPrintableText(text string) string {
	var builder strings.Builder
	for _, character := range text {
		if unicode.IsControl(character) {
			builder.WriteString(controlCharacterReplacement)
			continue
		}
		builder.WriteRune(character)
	}
	return builder.String()
}
