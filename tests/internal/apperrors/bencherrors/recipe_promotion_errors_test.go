package bencherrors_test

import (
	"errors"
	"testing"

	bencherrors "harness_cli/internal/apperrors/bencherrors"

	"harness_cli/internal/apperrors/sharederrors"
)

// errRecipePromotionErrorsCause is the plain error wrapped by the promotion errors in the tests below.
var errRecipePromotionErrorsCause = errors.New("cause")

// T01 (R21, R22): each promotion error has its exit code, error code and message; wrapping errors keep the cause.
func TestRecipePromotionErrorsKeepExitCodesAndCauses(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedCode     string
		expectedExitCode int
		expectedMessage  string
	}{
		{"not a project", bencherrors.NewErrPromotionSourceNotProject("/tmp/empty"), "promotion_source_not_project", sharederrors.ExitCodeNotFound, `"/tmp/empty" is not a Forge project (no state.json in its Forge folder)`},
		{"loading evidence", bencherrors.NewErrLoadingPromotionEvidence("/work/a", errRecipePromotionErrorsCause), "loading_promotion_evidence_failed", sharederrors.ExitCodeInternalError, `could not read research evidence in "/work/a": cause`},
		{"proposal invalid", bencherrors.NewErrRecipeProposalInvalid("proposals/recipes/a/b/v1.1.0.md", `status "done" is unknown`), "recipe_proposal_invalid", sharederrors.ExitCodeInternalError, `recipe proposal "proposals/recipes/a/b/v1.1.0.md" is not usable: status "done" is unknown`},
		{"loading proposals", bencherrors.NewErrLoadingRecipeProposals(errRecipePromotionErrorsCause), "loading_recipe_proposals_failed", sharederrors.ExitCodeInternalError, "could not read recipe proposals: cause"},
		{"saving proposal", bencherrors.NewErrSavingRecipeProposal("proposals/recipes/a/b/v1.1.0.md", errRecipePromotionErrorsCause), "saving_recipe_proposal_failed", sharederrors.ExitCodeInternalError, `could not save "proposals/recipes/a/b/v1.1.0.md": cause`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			codedError, isCoded := testCase.err.(interface{ ErrorCode() string })
			if !isCoded || codedError.ErrorCode() != testCase.expectedCode {
				t.Errorf("expected error code %q", testCase.expectedCode)
			}
			if sharederrors.ExitCodeFor(testCase.err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(testCase.err))
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
		})
	}

	wrappingErrors := []error{
		bencherrors.NewErrLoadingPromotionEvidence("/work/a", errRecipePromotionErrorsCause),
		bencherrors.NewErrLoadingRecipeProposals(errRecipePromotionErrorsCause),
		bencherrors.NewErrSavingRecipeProposal("path", errRecipePromotionErrorsCause),
	}
	for _, wrappingError := range wrappingErrors {
		if !errors.Is(wrappingError, errRecipePromotionErrorsCause) {
			t.Errorf("%T does not keep its cause", wrappingError)
		}
	}
}
