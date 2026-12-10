package designmappers

import (
	"strings"
	"unicode"

	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/models/designmodels"
)

// specControlCharacterReplacement is printed in place of every control character that came from a spec file.
// The same value is used by specControlCharacterReplacement in internal/apperrors/designerrors/spec_errors.go.
const specControlCharacterReplacement = "?"

// ToSpecDTO turns a described spec into what `forge spec show` prints.
// Text from the spec file has its control characters replaced, and no list is nil.
func ToSpecDTO(description designmodels.SpecDescription) designdtos.SpecDTO {
	spec := description.Spec
	if spec == nil {
		spec = &designmodels.WorkflowSpec{}
	}
	return designdtos.SpecDTO{
		Location:        specPrintableText(description.Location),
		Path:            specPrintableText(description.Path),
		ID:              specPrintableText(spec.ID),
		Version:         spec.Version,
		Intent:          specPrintableText(spec.Intent),
		TriggerType:     specPrintableText(spec.Trigger.Type),
		TriggerCron:     specPrintableText(spec.Trigger.Cron),
		TriggerEvery:    specPrintableText(spec.Trigger.Every),
		TriggerTimezone: specPrintableText(spec.Trigger.Timezone),
		Nodes:           toSpecNodeDTOs(spec.Nodes),
		Edges:           toPrintableEdges(spec.Edges),
		Secrets:         toPrintableSpecTexts(spec.Secrets),
		ContentHash:     description.ContentHash,
	}
}

// ToSpecCheckDTO turns a spec check into what `forge spec validate` prints.
// The problem lines have their control characters replaced, and the list is never nil.
func ToSpecCheckDTO(specCheck designmodels.SpecCheck) designdtos.SpecCheckDTO {
	return designdtos.SpecCheckDTO{
		Path:        specPrintableText(specCheck.Path),
		Problems:    ToSpecValidationProblemDTOs(specCheck.Problems),
		ContentHash: specCheck.ContentHash,
	}
}

// ToSpecValidationProblemDTOs turns validation problems into printable lines. The list is never nil.
func ToSpecValidationProblemDTOs(problems []designmodels.SpecValidationProblem) []designdtos.SpecValidationProblemDTO {
	problemDTOs := []designdtos.SpecValidationProblemDTO{}
	for _, problem := range problems {
		problemDTOs = append(problemDTOs, designdtos.SpecValidationProblemDTO{
			Path:    specPrintableText(problem.Path),
			Message: specPrintableText(problem.Message),
		})
	}
	return problemDTOs
}

// toSpecNodeDTOs turns the nodes into node lines; a blank effects shows as "none".
func toSpecNodeDTOs(nodes []designmodels.SpecNode) []designdtos.SpecNodeDTO {
	nodeDTOs := []designdtos.SpecNodeDTO{}
	for _, node := range nodes {
		effects := node.Effects
		if strings.TrimSpace(effects) == "" {
			effects = designmodels.NodeEffectNone
		}
		nodeDTOs = append(nodeDTOs, designdtos.SpecNodeDTO{
			ID:      specPrintableText(node.ID),
			Kind:    specPrintableText(node.Kind),
			Effects: specPrintableText(effects),
			Uses:    specPrintableText(node.Uses),
		})
	}
	return nodeDTOs
}

// toPrintableEdges copies the edges with printable endpoints. The list is never nil.
func toPrintableEdges(edges [][2]string) [][2]string {
	printableEdges := [][2]string{}
	for _, edge := range edges {
		printableEdges = append(printableEdges, [2]string{specPrintableText(edge[0]), specPrintableText(edge[1])})
	}
	return printableEdges
}

// toPrintableSpecTexts copies a list of texts with control characters replaced. The list is never nil.
func toPrintableSpecTexts(texts []string) []string {
	printableTexts := []string{}
	for _, text := range texts {
		printableTexts = append(printableTexts, specPrintableText(text))
	}
	return printableTexts
}

// specPrintableText replaces every control character (Unicode category Cc) with "?", so text
// from a spec file cannot move the cursor or change terminal colours when printed.
// The same loop is in printableDecoderReason in internal/apperrors/designerrors/spec_errors.go
// (mappers may not import apperrors); change both together.
func specPrintableText(text string) string {
	var builder strings.Builder
	for _, character := range text {
		if unicode.IsControl(character) {
			builder.WriteString(specControlCharacterReplacement)
			continue
		}
		builder.WriteRune(character)
	}
	return builder.String()
}
