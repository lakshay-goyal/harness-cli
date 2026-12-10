package design

import (
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models"
	"harness_cli/internal/services/shared"
)

// guardDiagramFlags checks --variant first, then --out, before anything is read.
func guardDiagramFlags(options SpecDiagramOptions) error {
	if options.VariantGiven {
		if err := guardDiagramVariant(options.Variant); err != nil {
			return err
		}
	}
	if options.OutputFileGiven {
		return shared.GuardGivenReportPath("out", options.OutputFile, diagramFileExtension)
	}
	return nil
}

// guardDiagramVariant accepts only the letters a, b and c (lower case).
func guardDiagramVariant(variant string) error {
	if variant == models.VariantLetterA || variant == models.VariantLetterB || variant == models.VariantLetterC {
		return nil
	}
	return sharederrors.NewErrInvalidInput("variant", "must be a, b or c")
}
