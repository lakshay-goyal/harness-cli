package design

import (
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// guardDiagramFlags checks --variant first, then --out, before anything is read.
func guardDiagramFlags(options types.SpecDiagramOptions) error {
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
	if variant == designmodels.VariantLetterA || variant == designmodels.VariantLetterB || variant == designmodels.VariantLetterC {
		return nil
	}
	return sharederrors.NewErrInvalidInput("variant", "must be a, b or c")
}
