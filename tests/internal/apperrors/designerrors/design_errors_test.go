package designerrors_test

import (
	"errors"
	"testing"

	designerrors "harness_cli/internal/apperrors/designerrors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// Review B24: every design error keeps the exit code, error code and message the user sees.
func TestDesignErrorsHaveTheirExitCodesAndMessages(t *testing.T) {
	cause := errors.New("disk full")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
	}{
		{name: "variant not found", err: designerrors.NewErrVariantNotFound("B", "variants/B/spec.yaml"),
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorCode: "variant_not_found",
			expectedMessage: `variant "B" not found (variants/B/spec.yaml is missing); run the design first (run_design)`},
		{name: "variant file corrupt", err: designerrors.NewErrVariantFileCorrupt("variants/B/spec.yaml", "bad yaml", cause),
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorCode: "variant_file_corrupt",
			expectedMessage: "variants/B/spec.yaml cannot be used: bad yaml; run the design again (run_design)"},
		{name: "variant changed", err: designerrors.NewErrVariantChanged("B", "variants/B/spec.yaml"),
			expectedExitCode: sharederrors.ExitCodeConflict, expectedErrorCode: "variant_changed",
			expectedMessage: `variant "B" changed after it was checked (variants/B/spec.yaml no longer matches its record); run the design again (run_design)`},
		{name: "variant not pickable with one lint error", err: designerrors.NewErrVariantNotPickable("B", 1),
			expectedExitCode: sharederrors.ExitCodeCheckFailed, expectedErrorCode: "variant_not_pickable",
			expectedMessage: `variant "B" cannot be picked: it failed lint with 1 error (see variants/B/lint.json)`},
		{name: "variant not pickable with two lint errors", err: designerrors.NewErrVariantNotPickable("B", 2),
			expectedExitCode: sharederrors.ExitCodeCheckFailed, expectedErrorCode: "variant_not_pickable",
			expectedMessage: `variant "B" cannot be picked: it failed lint with 2 errors (see variants/B/lint.json)`},
		{name: "no pickable variant", err: designerrors.NewErrNoPickableVariant([]string{"A", "B", "C"}, nil),
			expectedExitCode: sharederrors.ExitCodeCheckFailed, expectedErrorCode: "no_pickable_variant",
			expectedMessage: "no design variant passed lint (A, B, C). Run the design again (run_design) with guidance that fixes these problems; research does not need to run again. Only when a problem is about what the person asked for, change it first (start_project with change_answers)"},
		{name: "no pickable variant with its lint problems", err: designerrors.NewErrNoPickableVariant([]string{"a"}, []string{"L0-07 SC1: no verify block", "L0-03 send: no approval"}),
			expectedExitCode: sharederrors.ExitCodeCheckFailed, expectedErrorCode: "no_pickable_variant",
			expectedMessage: "no design variant passed lint (a): L0-07 SC1: no verify block; L0-03 send: no approval. Run the design again (run_design) with guidance that fixes these problems; research does not need to run again. Only when a problem is about what the person asked for, change it first (start_project with change_answers)"},
		{name: "proposal invalid without problems", err: designerrors.NewErrVariantProposalInvalid("A", "minimal", nil),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "variant_proposal_invalid",
			expectedMessage: `the architect gave no usable proposal for variant "A" (minimal) after its repairs: no problem was recorded`},
		{name: "proposal invalid with three problems", err: designerrors.NewErrVariantProposalInvalid("A", "minimal", []string{"no nodes", "bad edge", "no trigger"}),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "variant_proposal_invalid",
			expectedMessage: `the architect gave no usable proposal for variant "A" (minimal) after its repairs: no nodes (and 2 more)`},
		{name: "agent stopped", err: designerrors.NewErrDesignAgentStopped("proposal", "max_turns"),
			expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedErrorCode: "design_agent_stopped",
			expectedMessage: "the architect stopped during the proposal (stop reason: max_turns)"},
		{name: "loading design input failed", err: designerrors.NewErrLoadingDesignInput("intent.yaml", cause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "design_input_load_failed",
			expectedMessage: "cannot read intent.yaml for the design: disk full"},
		{name: "loading variant failed", err: designerrors.NewErrLoadingVariant("B", "variants/B/spec.yaml", cause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "variant_load_failed",
			expectedMessage: "cannot read variants/B/spec.yaml: disk full"},
		{name: "saving variant failed", err: designerrors.NewErrSavingVariant("B", "variants/B/spec.yaml", cause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "variant_save_failed",
			expectedMessage: "cannot save variants/B/spec.yaml: disk full"},
		{name: "internal", err: designerrors.NewErrDesignInternal("scoring", cause),
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorCode: "design_internal",
			expectedMessage: "the design failed inside Forge (scoring): disk full"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualExitCode := sharederrors.ExitCodeFor(testCase.err)
			var errorCoder types.ErrorCoder
			isErrorCoder := errors.As(testCase.err, &errorCoder)

			if actualExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, actualExitCode)
			}
			if !isErrorCoder || errorCoder.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedErrorCode, testCase.err)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
		})
	}
}

// Review B24: the design errors that wrap a lower-level failure give it back through Unwrap.
func TestDesignWrappingErrorsUnwrapToTheirCause(t *testing.T) {
	cause := errors.New("disk full")
	wrappingErrors := []error{
		designerrors.NewErrVariantFileCorrupt("variants/B/spec.yaml", "bad yaml", cause),
		designerrors.NewErrLoadingDesignInput("intent.yaml", cause),
		designerrors.NewErrLoadingVariant("B", "variants/B/spec.yaml", cause),
		designerrors.NewErrSavingVariant("B", "variants/B/spec.yaml", cause),
		designerrors.NewErrDesignInternal("scoring", cause),
	}

	for _, wrappingError := range wrappingErrors {
		if !errors.Is(wrappingError, cause) {
			t.Errorf("expected %T to unwrap to its cause", wrappingError)
		}
	}
}
