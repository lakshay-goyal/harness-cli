package research

import (
	"fmt"
	"unicode/utf8"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
)

// guardHasVerifiedGapClaims refuses a gap analysis with no verified, fresh claim to build on (R03). When the judge
// could not check some of the claims, the error says how many, so the user fixes the judge instead of starting over (009 R10).
func guardHasVerifiedGapClaims(verifiedClaims []researchmodels.Claim, allClaims []researchmodels.Claim) error {
	if len(verifiedClaims) > 0 {
		return nil
	}
	claimsJudgeCouldNotCheck := countClaimsTheJudgeCouldNotCheck(allClaims)
	if claimsJudgeCouldNotCheck > 0 {
		return researcherrors.NewErrNoVerifiedClaimsAfterJudgeFailures(claimsJudgeCouldNotCheck)
	}
	return researcherrors.NewErrNoVerifiedClaims()
}

// countClaimsTheJudgeCouldNotCheck counts the claims whose unchecked reason is judge_error.
func countClaimsTheJudgeCouldNotCheck(claims []researchmodels.Claim) int {
	count := 0
	for _, claim := range claims {
		if claim.UncheckedReason == researchmodels.ClaimUncheckedReasonJudgeError {
			count++
		}
	}
	return count
}

// guardGapProposalHasSteps refuses an analysis whose steps all lost their citations (R10).
func guardGapProposalHasSteps(proposal gapProposal) error {
	if len(proposal.Steps) == 0 {
		return researcherrors.NewErrGapOutputInvalid("steps", "no step cites a verified claim", nil)
	}
	return nil
}

// guardGapsLeftToDecide refuses `forge gaps decide` when research has passed and no gap is open (R24),
// so nothing restarts research and no later phase is marked stale.
func guardGapsLeftToDecide(state *sharedmodels.ProjectState, gapList *researchmodels.GapList) error {
	researchPassed := state.Phases[sharedmodels.PhaseResearch].Status == sharedmodels.PhaseStatusPassed
	if researchPassed && len(gapsToAsk(gapList)) == 0 {
		return researcherrors.NewErrGapsAlreadyDecided()
	}
	return nil
}

// guardGapAnswerIsOption refuses an answer that is not one of the question's options; a confirm question
// takes yes or no (R21).
func guardGapAnswerIsOption(question sharedmodels.Question, value string) error {
	allowedValues := []string{sharedmodels.ConfirmAnswerYes, sharedmodels.ConfirmAnswerNo}
	if question.Kind != sharedmodels.QuestionKindConfirm {
		allowedValues = []string{}
		for _, option := range question.Options {
			allowedValues = append(allowedValues, option.Value)
		}
	}
	for _, allowedValue := range allowedValues {
		if value == allowedValue {
			return nil
		}
	}
	return sharederrors.NewErrInvalidInput(question.ID, fmt.Sprintf("%q is not one of the options", value))
}

// guardGapRejectReason needs a reject reason that is not blank and at most 500 characters (R18, D07).
func guardGapRejectReason(questionID string, trimmedReason string) error {
	if trimmedReason == "" {
		return sharederrors.NewErrInvalidInput(questionID, "is required")
	}
	if utf8.RuneCountInString(trimmedReason) > maxGapRejectReasonLength {
		return sharederrors.NewErrInvalidInput(questionID, fmt.Sprintf("must be at most %d characters", maxGapRejectReasonLength))
	}
	return nil
}

// guardAblatedGapsCanBeDecided refuses the no-research DecideGaps when research has already passed, or when
// gaps.json holds real gaps: those came from a real analysis and only the user may decide them (S75 R15).
func guardAblatedGapsCanBeDecided(state *sharedmodels.ProjectState, gapList *researchmodels.GapList) error {
	if state.Phases[sharedmodels.PhaseResearch].Status == sharedmodels.PhaseStatusPassed {
		return researcherrors.NewErrGapsAlreadyDecided()
	}
	if len(gapList.Gaps) > 0 {
		return bencherrors.NewErrAblatedResearchHasGaps(len(gapList.Gaps))
	}
	return nil
}
