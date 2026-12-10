package services

import (
	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
)

// guardDiagramFlags checks --variant first, then --out, before anything is read.
func guardDiagramFlags(options SpecDiagramOptions) error {
	if options.VariantGiven {
		if err := guardDiagramVariant(options.Variant); err != nil {
			return err
		}
	}
	if options.OutputFileGiven {
		return guardGivenReportPath("out", options.OutputFile, diagramFileExtension)
	}
	return nil
}

// guardDiagramVariant accepts only the letters a, b and c (lower case).
func guardDiagramVariant(variant string) error {
	if variant == models.VariantLetterA || variant == models.VariantLetterB || variant == models.VariantLetterC {
		return nil
	}
	return apperrors.NewErrInvalidInput("variant", "must be a, b or c")
}
