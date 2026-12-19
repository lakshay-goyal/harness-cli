package researchrepositories_test

import (
	"errors"
	"testing"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T01
func TestResearchErrorsReportTheirExitAndErrorCodes(t *testing.T) {
	testCases := []struct {
		name         string
		err          error
		expectedExit int
		expectedCode string
		expectedText string
	}{
		{
			name:         "corrupt with a line number",
			err:          researcherrors.NewErrResearchFileCorrupt("research/claims.jsonl", 3, "cannot decode: boom", nil),
			expectedExit: 1,
			expectedCode: "research_file_corrupt",
			expectedText: "research/claims.jsonl line 3 is corrupt: cannot decode: boom",
		},
		{
			name:         "corrupt with line zero",
			err:          researcherrors.NewErrResearchFileCorrupt("research/gaps.json", 0, "schema_version is missing", nil),
			expectedExit: 1,
			expectedCode: "research_file_corrupt",
			expectedText: "research/gaps.json is corrupt: schema_version is missing",
		},
		{
			name:         "unsupported version",
			err:          researcherrors.NewErrUnsupportedResearchVersion("research/gaps.json", 0, 2, 1),
			expectedExit: 1,
			expectedCode: "research_version_unsupported",
			expectedText: "research/gaps.json has schema_version 2, but this forge reads up to 1 (upgrade forge)",
		},
		{
			name:         "unsupported version with a line number",
			err:          researcherrors.NewErrUnsupportedResearchVersion("research/claims.jsonl", 2, 2, 1),
			expectedExit: 1,
			expectedCode: "research_version_unsupported",
			expectedText: "research/claims.jsonl line 2 has schema_version 2, but this forge reads up to 1 (upgrade forge)",
		},
		{
			name:         "artifact not found",
			err:          researcherrors.NewErrResearchArtifactNotFound("research/reference.json"),
			expectedExit: 3,
			expectedCode: "research_artifact_not_found",
			expectedText: `no research/reference.json yet; run the research first (run_research)`,
		},
		{
			name:         "saving",
			err:          researcherrors.NewErrSavingResearch("research/claims.jsonl", testutil.ErrDiskFull),
			expectedExit: 1,
			expectedCode: "research_save_failed",
			expectedText: "could not save research/claims.jsonl: disk full",
		},
		{
			name:         "loading",
			err:          researcherrors.NewErrLoadingResearch("research/claims.jsonl", testutil.ErrDiskFull),
			expectedExit: 1,
			expectedCode: "research_load_failed",
			expectedText: "could not load research/claims.jsonl: disk full",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if actualExit := sharederrors.ExitCodeFor(testCase.err); actualExit != testCase.expectedExit {
				t.Errorf("expected exit %d, got %d", testCase.expectedExit, actualExit)
			}
			errorCoder, isErrorCoder := testCase.err.(types.ErrorCoder)
			if !isErrorCoder {
				t.Fatalf("expected %T to implement ErrorCoder", testCase.err)
			}
			if errorCoder.ErrorCode() != testCase.expectedCode {
				t.Errorf("expected code %q, got %q", testCase.expectedCode, errorCoder.ErrorCode())
			}
			if testCase.err.Error() != testCase.expectedText {
				t.Errorf("expected message %q, got %q", testCase.expectedText, testCase.err.Error())
			}
		})
	}
}

// T02
func TestWrappingResearchErrorsUnwrapToTheirCause(t *testing.T) {
	testCases := []struct {
		name string
		err  error
	}{
		{name: "corrupt", err: researcherrors.NewErrResearchFileCorrupt("research/claims.jsonl", 1, "cannot decode: x", testutil.ErrDiskFull)},
		{name: "saving", err: researcherrors.NewErrSavingResearch("research/claims.jsonl", testutil.ErrDiskFull)},
		{name: "loading", err: researcherrors.NewErrLoadingResearch("research/claims.jsonl", testutil.ErrDiskFull)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if !errors.Is(testCase.err, testutil.ErrDiskFull) {
				t.Errorf("expected %v to unwrap to ErrDiskFull", testCase.err)
			}
		})
	}
}

// T33 (edge case E41): a corrupt error without a cause unwraps to nil.
func TestCorruptResearchErrorWithoutCauseUnwrapsToNil(t *testing.T) {
	err := researcherrors.NewErrResearchFileCorrupt("research/claims.jsonl", 2, "line is blank", nil)

	if unwrapped := errors.Unwrap(err); unwrapped != nil {
		t.Errorf("expected nil cause, got %v", unwrapped)
	}
}
