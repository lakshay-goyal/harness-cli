package intakemappers

import (
	"strings"
	"time"
	"unicode"

	"harness_cli/internal/dtos/intakedtos"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
)

// ControlCharacterReplacement stands in for every control character in text that came from intent.yaml,
// so a hand-edited file cannot move the cursor, change colours or fake extra output lines.
const ControlCharacterReplacement = "?"

// ToIntentDTO turns a described contract into what `forge intent show` prints.
func ToIntentDTO(description intakemodels.IntentDescription) intakedtos.IntentDTO {
	intent := description.Intent
	intentDTO := intakedtos.IntentDTO{
		Location:          description.Location,
		Goal:              IntentPrintableText(intent.Goal),
		OwnerTimezone:     IntentPrintableText(intent.OwnerTimezone),
		TriggerType:       IntentPrintableText(intent.Trigger.Type),
		TriggerEvery:      IntentPrintableText(intent.Trigger.Every),
		TriggerCron:       IntentPrintableText(intent.Trigger.Cron),
		Autonomy:          IntentPrintableText(string(intent.Autonomy)),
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
		intentDTO.SignedBy = IntentPrintableText(intent.Signature.SignedBy)
		intentDTO.SignedAt = intent.Signature.SignedAt.UTC().Format(time.RFC3339)
		intentDTO.SignatureMatches = description.SignatureMatches
	}
	return intentDTO
}

// ToValidationProblemDTOs turns validation problems into printable lines; the result is never nil.
func ToValidationProblemDTOs(problems []sharedmodels.ValidationProblem) []intakedtos.ValidationProblemDTO {
	problemDTOs := []intakedtos.ValidationProblemDTO{}
	for _, problem := range problems {
		problemDTOs = append(problemDTOs, intakedtos.ValidationProblemDTO{
			Path:    IntentPrintableText(problem.Path),
			Message: IntentPrintableText(problem.Message),
		})
	}
	return problemDTOs
}

// toNamedSourceNames keeps only the names of the inputs or outputs.
func toNamedSourceNames(sources []intakemodels.NamedSource) []string {
	names := []string{}
	for _, source := range sources {
		names = append(names, IntentPrintableText(source.Name))
	}
	return names
}

// toPrintableTexts cleans every text in a list; the result is never nil.
func toPrintableTexts(texts []string) []string {
	printableTexts := []string{}
	for _, text := range texts {
		printableTexts = append(printableTexts, IntentPrintableText(text))
	}
	return printableTexts
}

// toSuccessCriterionDTOs maps each criterion; the result is never nil.
func toSuccessCriterionDTOs(criteria []intakemodels.SuccessCriterion) []intakedtos.SuccessCriterionDTO {
	criterionDTOs := []intakedtos.SuccessCriterionDTO{}
	for _, criterion := range criteria {
		criterionDTOs = append(criterionDTOs, intakedtos.SuccessCriterionDTO{
			ID:       IntentPrintableText(criterion.ID),
			Text:     IntentPrintableText(criterion.Text),
			Check:    IntentPrintableText(criterion.Check),
			Rubric:   IntentPrintableText(criterion.Rubric),
			Origin:   IntentPrintableText(criterion.Origin),
			Evidence: IntentPrintableText(criterion.Evidence),
		})
	}
	return criterionDTOs
}

// IntentPrintableText replaces every control character (Unicode category Cc, such as ESC or a newline) with "?".
func IntentPrintableText(text string) string {
	var builder strings.Builder
	for _, character := range text {
		if unicode.IsControl(character) {
			builder.WriteString(ControlCharacterReplacement)
			continue
		}
		builder.WriteRune(character)
	}
	return builder.String()
}
