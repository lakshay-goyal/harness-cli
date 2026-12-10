package design

import (
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
)

// guardVariantSpecUnchanged checks that the variant spec still has the hash that variant.json recorded, and returns that hash.
func (service *dataHandlingSummaryService) guardVariantSpecUnchanged(letter string, variantRecord *designmodels.VariantRecord, spec *designmodels.WorkflowSpec) (string, error) {
	currentHash, err := service.specService.SpecHash(spec)
	if err != nil {
		return "", err
	}
	if currentHash != variantRecord.SpecHash {
		return "", designerrors.NewErrVariantChanged(letter, service.variantRepository.VariantSpecPath(letter))
	}
	return currentHash, nil
}

// guardRecordMatchesSpec checks that the record was made for the spec that is in spec.yaml now.
func guardRecordMatchesSpec(record *designmodels.DataHandlingRecord, currentSpecHash string) error {
	if record.SpecHash == currentSpecHash {
		return nil
	}
	return designerrors.NewErrDataHandlingStale(record.SpecHash, currentSpecHash)
}

// guardDeclared refuses a variant that has nodes sending data out without a declared host (R14, fail closed).
func guardDeclared(record designmodels.DataHandlingRecord) error {
	if len(record.Summary.UndeclaredNodeIDs) == 0 {
		return nil
	}
	return designerrors.NewErrDataHandlingUndeclared(record.Variant, record.Summary.UndeclaredNodeIDs)
}

// isVariantLetter reports whether the text is one of the three design variant letters.
func isVariantLetter(text string) bool {
	return text == designmodels.VariantLetterA || text == designmodels.VariantLetterB || text == designmodels.VariantLetterC
}
