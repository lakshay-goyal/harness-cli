package deploy_test

import (
	"errors"
	"testing"

	deploy "harness_cli/internal/services/deploy"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/services/design"
)

// T01 (R01, D04; finder E47): only v<major>.<minor>.<patch> with 1–6 digit parts and no leading zero is a version.
func TestParseWorkflowVersionAcceptsOnlyStrictSemver(t *testing.T) {
	validCases := []struct {
		text string
		want deploymodels.WorkflowVersionNumber
	}{
		{text: "v0.0.1", want: deploymodels.WorkflowVersionNumber{Major: 0, Minor: 0, Patch: 1}},
		{text: "v1.10.0", want: deploymodels.WorkflowVersionNumber{Major: 1, Minor: 10, Patch: 0}},
		{text: "v999999.0.0", want: deploymodels.WorkflowVersionNumber{Major: 999999, Minor: 0, Patch: 0}},
		{text: "v1.2.3", want: deploymodels.WorkflowVersionNumber{Major: 1, Minor: 2, Patch: 3}},
	}
	for _, testCase := range validCases {
		t.Run(testCase.text, func(t *testing.T) {
			number, err := deploy.ParseWorkflowVersion(testCase.text)

			if err != nil {
				t.Fatalf("expected %q to parse, got %v", testCase.text, err)
			}
			if number != testCase.want {
				t.Errorf("expected %+v, got %+v", testCase.want, number)
			}
		})
	}

	invalidTexts := []string{
		"1.2.3", "v1.2", "v1.2.3.4", "v01.2.3", "v1.02.0", "v1.2.03", "v1.2.3-rc1", "v1.2.3+b", " v1.2.3", "v1.2.3 ",
		"v-1.2.3", "v+1.2.3", "v1234567.0.0", "", " ", "V1.2.3", "v1..3", "v1.2.", "va.b.c",
	}
	for _, invalidText := range invalidTexts {
		t.Run("invalid "+invalidText, func(t *testing.T) {
			_, err := deploy.ParseWorkflowVersion(invalidText)

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) || invalidInputError.Field != "version" {
				t.Fatalf("expected ErrInvalidInput field version for %q, got %v", invalidText, err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// T02 (R02; finder E59): versions are ordered by major, minor, patch as numbers, and Format writes them back.
func TestCompareWorkflowVersionsOrdersNumerically(t *testing.T) {
	testCases := []struct {
		name  string
		left  deploymodels.WorkflowVersionNumber
		right deploymodels.WorkflowVersionNumber
		want  int
	}{
		{name: "minor 10 is newer than minor 9", left: deploymodels.WorkflowVersionNumber{Major: 1, Minor: 10}, right: deploymodels.WorkflowVersionNumber{Major: 1, Minor: 9}, want: 1},
		{name: "minor 9 is older than minor 10", left: deploymodels.WorkflowVersionNumber{Major: 1, Minor: 9}, right: deploymodels.WorkflowVersionNumber{Major: 1, Minor: 10}, want: -1},
		{name: "major wins over minor and patch", left: deploymodels.WorkflowVersionNumber{Major: 2}, right: deploymodels.WorkflowVersionNumber{Major: 1, Minor: 99, Patch: 99}, want: 1},
		{name: "patch decides last", left: deploymodels.WorkflowVersionNumber{Major: 1, Minor: 2, Patch: 3}, right: deploymodels.WorkflowVersionNumber{Major: 1, Minor: 2, Patch: 4}, want: -1},
		{name: "equal", left: deploymodels.WorkflowVersionNumber{Major: 1, Minor: 2, Patch: 3}, right: deploymodels.WorkflowVersionNumber{Major: 1, Minor: 2, Patch: 3}, want: 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := deploy.CompareWorkflowVersions(testCase.left, testCase.right)

			if result != testCase.want {
				t.Errorf("expected %d, got %d", testCase.want, result)
			}
		})
	}

	formatted := deploy.FormatWorkflowVersion(deploymodels.WorkflowVersionNumber{Major: 1, Minor: 10, Patch: 0})

	if formatted != "v1.10.0" {
		t.Errorf("expected v1.10.0, got %q", formatted)
	}
}

// T03 (R03, D21; finder E65): major, minor and patch go through S52's NextVersion; other bumps are refused.
func TestNextWorkflowVersionAppliesEachBump(t *testing.T) {
	current := deploymodels.WorkflowVersionNumber{Major: 1, Minor: 2, Patch: 3}
	specDiffService := design.NewSpecDiffService()
	bumpCases := []struct {
		bump string
		want deploymodels.WorkflowVersionNumber
	}{
		{bump: deploymodels.WorkflowVersionBumpMajor, want: deploymodels.WorkflowVersionNumber{Major: 2}},
		{bump: deploymodels.WorkflowVersionBumpMinor, want: deploymodels.WorkflowVersionNumber{Major: 1, Minor: 3}},
		{bump: deploymodels.WorkflowVersionBumpPatch, want: deploymodels.WorkflowVersionNumber{Major: 1, Minor: 2, Patch: 4}},
	}
	for _, testCase := range bumpCases {
		t.Run(testCase.bump, func(t *testing.T) {
			next, err := deploy.NextWorkflowVersion(current, testCase.bump)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if next != testCase.want {
				t.Errorf("expected %+v, got %+v", testCase.want, next)
			}
			s52Next, err := specDiffService.NextVersion("v1.2.3", testCase.bump)
			if err != nil || deploy.FormatWorkflowVersion(next) != s52Next {
				t.Errorf("expected the same answer as S52 NextVersion (%q, %v), got %q", s52Next, err, deploy.FormatWorkflowVersion(next))
			}
		})
	}

	t.Run("past the part limit returns S52's error", func(t *testing.T) {
		_, err := deploy.NextWorkflowVersion(deploymodels.WorkflowVersionNumber{Major: 999999}, deploymodels.WorkflowVersionBumpMajor)

		var invalidInputError *sharederrors.ErrInvalidInput
		if !errors.As(err, &invalidInputError) {
			t.Fatalf("expected S52's ErrInvalidInput, got %v", err)
		}
	})

	for _, refusedBump := range []string{deploymodels.WorkflowVersionBumpInitial, "none", "huge", ""} {
		t.Run("refused "+refusedBump, func(t *testing.T) {
			_, err := deploy.NextWorkflowVersion(current, refusedBump)

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) || invalidInputError.Field != "bump" {
				t.Fatalf("expected ErrInvalidInput field bump for %q, got %v", refusedBump, err)
			}
		})
	}
}
