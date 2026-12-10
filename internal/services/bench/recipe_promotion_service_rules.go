package bench

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/benchrepositories"
)

// NormalizeClaimText lowercases the text, keeps letters and digits, and turns every run of other characters into one space.
func NormalizeClaimText(text string) string {
	var normalized strings.Builder
	previousWasSeparator := true
	for _, character := range text {
		if unicode.IsLetter(character) || unicode.IsDigit(character) {
			normalized.WriteRune(unicode.ToLower(character))
			previousWasSeparator = false
			continue
		}
		if !previousWasSeparator {
			normalized.WriteRune(' ')
		}
		previousWasSeparator = true
	}
	return strings.TrimSpace(normalized.String())
}

// ClaimSignature returns the lowercase hex sha256 of the normalized claim text.
func ClaimSignature(text string) string {
	hash := sha256.Sum256([]byte(NormalizeClaimText(text)))
	return hex.EncodeToString(hash[:])
}

// ProposalTargetFor says which recipe section a claim of this facet belongs to.
func ProposalTargetFor(facet string) string {
	if facet == researchmodels.ClaimFacetPlatform || facet == researchmodels.ClaimFacetFailureModes {
		return benchmodels.ProposalTargetKnownLimits
	}
	return benchmodels.ProposalTargetChecklist
}

// NextMinorVersion turns "v1.0.0" into "v1.1.0". A bad shape is invalid input.
func NextMinorVersion(version string) (string, error) {
	major, minor, _, isValid := benchrepositories.ParseRecipeVersion(version)
	if !isValid {
		return "", sharederrors.NewErrInvalidInput("recipe version", fmt.Sprintf("%q must look like v1.0.0", version))
	}
	return fmt.Sprintf("v%d.%d.0", major, minor+1), nil
}

// CompareRecipeVersions returns -1, 0 or 1 by major, minor and patch compared as integers.
func CompareRecipeVersions(left string, right string) (int, error) {
	leftParts, err := recipeVersionParts(left)
	if err != nil {
		return 0, err
	}
	rightParts, err := recipeVersionParts(right)
	if err != nil {
		return 0, err
	}
	for position := range leftParts {
		if leftParts[position] < rightParts[position] {
			return -1, nil
		}
		if leftParts[position] > rightParts[position] {
			return 1, nil
		}
	}
	return 0, nil
}

// recipeVersionParts returns major, minor and patch of a version, or invalid input.
func recipeVersionParts(version string) ([3]int, error) {
	major, minor, patch, isValid := benchrepositories.ParseRecipeVersion(version)
	if !isValid {
		return [3]int{}, sharederrors.NewErrInvalidInput("recipe version", fmt.Sprintf("%q must look like v1.0.0", version))
	}
	return [3]int{major, minor, patch}, nil
}
