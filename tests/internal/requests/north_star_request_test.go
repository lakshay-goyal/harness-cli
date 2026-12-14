package requests_test

import (
	"errors"
	"testing"

	requests "harness_cli/internal/requests"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// northStarRequestAssertProjectDirError checks the error is an invalid input on the field project-dir.
func northStarRequestAssertProjectDirError(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error, got none")
	}
	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) {
		t.Fatalf("expected ErrInvalidInput, got %T: %v", err, err)
	}
	if invalidInput.Field != "project-dir" {
		t.Errorf("expected field project-dir, got %q", invalidInput.Field)
	}
	if err.(types.ExitCoder).ExitCode() != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code 2, got %d", err.(types.ExitCoder).ExitCode())
	}
}

// T01 (R02, E02, E03): a blank folder and two names for one folder each fail on project-dir.
func TestNorthStarRequestRejectsBlankAndDuplicateFolders(t *testing.T) {
	testCases := []struct {
		name        string
		directories []string
	}{
		{name: "empty string", directories: []string{""}},
		{name: "spaces only", directories: []string{"  "}},
		{name: "blank second folder", directories: []string{"a", "\t"}},
		{name: "same folder twice", directories: []string{"a", "a"}},
		{name: "trailing slash and dot", directories: []string{"a", "./a/"}},
		{name: "parent segment", directories: []string{"a", "b/../a"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := requests.NorthStarRequest{ProjectDirectories: testCase.directories}

			err := request.Validate()

			northStarRequestAssertProjectDirError(t, err)
		})
	}
}

// T01 (happy path): different folders are accepted.
func TestNorthStarRequestAcceptsDifferentFolders(t *testing.T) {
	request := requests.NorthStarRequest{ProjectDirectories: []string{"a", "b", "/abs/c"}}

	err := request.Validate()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
}

// T40 (R02, E02): a blank default folder (an empty FORGE_PROJECT_DIR) and an empty list are refused, never turned into ".".
func TestNorthStarRequestRejectsAnEmptyFolderListAndABlankDefault(t *testing.T) {
	testCases := []struct {
		name        string
		directories []string
	}{
		{name: "empty list", directories: []string{}},
		{name: "nil list", directories: nil},
		{name: "blank default folder", directories: []string{" "}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := requests.NorthStarRequest{ProjectDirectories: testCase.directories}

			err := request.Validate()

			northStarRequestAssertProjectDirError(t, err)
		})
	}
}
