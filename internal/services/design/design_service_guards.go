package design

import (
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/services/shared"
)

// guardVariantCount accepts only 2 or 3 variants (R01).
func guardVariantCount(count int) error {
	if count < minimumVariantCount || count > maximumVariantCount {
		return sharederrors.NewErrInvalidInput("variants", "must be 2 or 3")
	}
	return nil
}

// guardVariantLetter accepts only the letters a, b and c, exactly as written (R20).
func guardVariantLetter(letter string) error {
	for _, knownLetter := range allVariantLetters() {
		if letter == knownLetter {
			return nil
		}
	}
	return sharederrors.NewErrInvalidInput("variant", "must be a, b or c")
}

// guardDifferentLetters refuses comparing a variant with itself (R22).
func guardDifferentLetters(leftLetter string, rightLetter string) error {
	if leftLetter == rightLetter {
		return sharederrors.NewErrInvalidInput("variants", "must be two different variants")
	}
	return nil
}

// guardVariantPickable refuses a variant that failed lint (D08). Review, cost and score never block a pick.
func guardVariantPickable(variant designmodels.DesignVariant) error {
	if variant.Lint.Passed {
		return nil
	}
	return designerrors.NewErrVariantNotPickable(variant.Record.Letter, variant.Lint.ErrorCount)
}

// guardSomeVariantPickable refuses to ask the pick question when no variant passed lint (R19).
func guardSomeVariantPickable(variants []designmodels.DesignVariant) error {
	letters := []string{}
	for _, variant := range variants {
		if variant.Lint.Passed {
			return nil
		}
		letters = append(letters, variant.Record.Letter)
	}
	return designerrors.NewErrNoPickableVariant(letters)
}

// guardVariantUnchanged checks that the saved spec still has the hash that the record and the review were made for (D03).
func (service *DesignServiceImpl) guardVariantUnchanged(variant designmodels.DesignVariant) error {
	currentHash, err := service.specService.SpecHash(variant.Spec)
	if err != nil {
		return err
	}
	if currentHash != variant.Record.SpecHash || currentHash != variant.Review.SpecHash {
		return designerrors.NewErrVariantChanged(variant.Record.Letter, service.variantRepository.VariantSpecPath(variant.Record.Letter))
	}
	return nil
}

// guardResearchIsForTarget refuses research that was done for another framework than the signed intent names. Without
// a gaps.json there is no research to check.
func guardResearchIsForTarget(gaps *researchmodels.GapList, intent *intakemodels.IntentContract) error {
	if gaps == nil || shared.IsMadeForTarget(gaps.Target, intent.Target) {
		return nil
	}
	researchFramework := ""
	if gaps.Target != nil {
		researchFramework = gaps.Target.Framework
	}
	return researcherrors.NewErrResearchForOtherFramework(researchFramework, intent.Target.Framework)
}
