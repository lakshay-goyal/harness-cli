package bench

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/types"
)

// guardPromoteRequest checks the shape of the request before any file is read (R23).
func guardPromoteRequest(request types.PromoteRecipesRequest) error {
	if request.MinimumRuns < MinimumRunsLowerLimit || request.MinimumRuns > MinimumRunsUpperLimit {
		reason := fmt.Sprintf("must be between %d and %d", MinimumRunsLowerLimit, MinimumRunsUpperLimit)
		return sharederrors.NewErrInvalidInput("min runs", reason)
	}
	for _, directory := range request.ExtraProjectDirectories {
		if strings.TrimSpace(directory) == "" {
			return sharederrors.NewErrInvalidInput("from", "must not be blank")
		}
	}
	return nil
}

// skipReasonForProject returns the pinned recipe id of a project, or the reason the project is skipped (R04).
func skipReasonForProject(evidence *benchmodels.ProjectEvidence, libraryRecipeIDs map[string]bool) (string, string) {
	if evidence.LockMissing {
		return "", "forge.lock is missing"
	}
	if len(evidence.PinnedRecipes) == 0 {
		return "", "forge.lock pins no recipe"
	}
	if len(evidence.PinnedRecipes) > 1 {
		return "", fmt.Sprintf("forge.lock pins %d recipes; promotion needs exactly one", len(evidence.PinnedRecipes))
	}
	pinnedID := evidence.PinnedRecipes[0].ID
	if !libraryRecipeIDs[pinnedID] {
		return "", fmt.Sprintf("pinned recipe %q is not in this Forge build", pinnedID)
	}
	return pinnedID, ""
}

// claimCountsForPromotion is true for verified claims that are not stale (R05).
func claimCountsForPromotion(claim researchmodels.Claim) bool {
	return claim.Status == researchmodels.ClaimStatusVerified && !claim.Stale
}

// displayTextIsUnsafe is true when the text is too long or holds angle brackets (R10).
func displayTextIsUnsafe(displayText string) bool {
	if utf8.RuneCountInString(displayText) > MaxProposedTextLength {
		return true
	}
	return strings.ContainsAny(displayText, "<>")
}

// findHeldBackReason says why a recipe may not get a new proposal, or "" when it may (R13).
// A pending proposal wins over an approved one that is not in this build yet.
func findHeldBackReason(proposals []benchmodels.RecipeProposal, libraryVersion string) (string, error) {
	for _, proposal := range proposals {
		if proposal.Status == benchmodels.ProposalStatusPending {
			return fmt.Sprintf("proposal %s is waiting for review", proposal.ID), nil
		}
	}
	for _, proposal := range proposals {
		if proposal.Status != benchmodels.ProposalStatusApproved {
			continue
		}
		comparison, err := CompareRecipeVersions(proposal.TargetVersion, libraryVersion)
		if err != nil {
			return "", err
		}
		if comparison > 0 {
			return fmt.Sprintf("approved proposal %s is not in this Forge build yet", proposal.ID), nil
		}
	}
	return "", nil
}

// findKnownSignatures returns the signatures of the recipe's entries and of every rejected addition (R09).
func findKnownSignatures(recipe *intakemodels.Recipe, proposals []benchmodels.RecipeProposal) map[string]bool {
	signatures := map[string]bool{}
	for _, entry := range recipe.Checklist {
		signatures[ClaimSignature(entry)] = true
	}
	for _, entry := range recipe.KnownLimits {
		signatures[ClaimSignature(entry)] = true
	}
	for _, proposal := range proposals {
		if proposal.Status != benchmodels.ProposalStatusRejected {
			continue
		}
		for _, addition := range proposal.Additions {
			signatures[addition.Signature] = true
		}
	}
	return signatures
}

// proposalIsStale is true when a pending proposal was made for an older version of the recipe than the library holds (R19).
func proposalIsStale(proposal benchmodels.RecipeProposal, recipe *intakemodels.Recipe) bool {
	return proposal.Status == benchmodels.ProposalStatusPending && proposal.BaseHash != recipe.ContentHash
}
