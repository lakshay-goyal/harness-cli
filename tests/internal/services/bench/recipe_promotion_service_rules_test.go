package bench_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	bench "harness_cli/internal/services/bench"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/researchmodels"
)

// T02 (R05, E18, E19): the normalized text keeps letters and digits only, lowercased; empty text stays empty.
func TestNormalizeClaimTextKeepsLettersAndDigitsOnly(t *testing.T) {
	testCases := []struct {
		name     string
		text     string
		expected string
	}{
		{"spec example", "The X API free tier allows 17 posts / 24 h.", "the x api free tier allows 17 posts 24 h"},
		{"apostrophe splits", "X's", "x s"},
		{"unicode letters are kept and lowercased", "Привет, ÉCOLE Ünï 3x!", "привет école ünï 3x"},
		{"empty", "", ""},
		{"spaces only", "   \t\n ", ""},
		{"punctuation only", "...!!! --- ???", ""},
		{"runs of other characters become one space", "a --- b\n\n c", "a b c"},
		{"leading and trailing punctuation is trimmed", "  (hello)  ", "hello"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if actual := bench.NormalizeClaimText(testCase.text); actual != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, actual)
			}
		})
	}
}

// T03 (R05, R06, E17): texts that differ only in case and punctuation share one signature; 17 and 100 never merge.
func TestClaimSignatureIsSameForTextsThatDifferOnlyInCaseAndPunctuation(t *testing.T) {
	first := bench.ClaimSignature("The free tier allows 17 posts per day.")
	second := bench.ClaimSignature("the FREE tier allows 17 posts, per day!!")
	different := bench.ClaimSignature("The free tier allows 100 posts per day.")

	if first != second {
		t.Errorf("expected equal signatures, got %s and %s", first, second)
	}
	if first == different {
		t.Errorf("17 posts and 100 posts must not merge")
	}
	expectedHash := sha256.Sum256([]byte("the free tier allows 17 posts per day"))
	if first != hex.EncodeToString(expectedHash[:]) || len(first) != 64 {
		t.Errorf("expected the lowercase hex sha256 of the normalized text, got %s", first)
	}
}

// T04 (R08, E24): platform and failure_modes go to known_limits; every other facet (and an unknown one) to checklist.
func TestProposalTargetForMapsFacetsToRecipeSections(t *testing.T) {
	testCases := []struct {
		facet    string
		expected string
	}{
		{researchmodels.ClaimFacetPlatform, benchmodels.ProposalTargetKnownLimits},
		{researchmodels.ClaimFacetFailureModes, benchmodels.ProposalTargetKnownLimits},
		{researchmodels.ClaimFacetBestPractice, benchmodels.ProposalTargetChecklist},
		{researchmodels.ClaimFacetLegal, benchmodels.ProposalTargetChecklist},
		{researchmodels.ClaimFacetPriorArt, benchmodels.ProposalTargetChecklist},
		{researchmodels.ClaimFacetBenchmarks, benchmodels.ProposalTargetChecklist},
		{"something_new", benchmodels.ProposalTargetChecklist},
		{"", benchmodels.ProposalTargetChecklist},
	}
	for _, testCase := range testCases {
		if actual := bench.ProposalTargetFor(testCase.facet); actual != testCase.expected {
			t.Errorf("facet %q: expected %s, got %s", testCase.facet, testCase.expected, actual)
		}
	}
}

// T05 (R12, E26, E34): next minor and compare use integer parts; a bad shape is an invalid-input error (exit 2).
func TestNextMinorVersionAndCompareUseIntegerParts(t *testing.T) {
	nextCases := []struct{ version, expected string }{
		{"v1.0.0", "v1.1.0"},
		{"v1.9.0", "v1.10.0"},
		{"v2.3.4", "v2.4.0"},
	}
	for _, testCase := range nextCases {
		actual, err := bench.NextMinorVersion(testCase.version)
		if err != nil || actual != testCase.expected {
			t.Errorf("NextMinorVersion(%s): expected %s, got %q and %v", testCase.version, testCase.expected, actual, err)
		}
	}
	compareCases := []struct {
		left, right string
		expected    int
	}{
		{"v1.9.0", "v1.10.0", -1},
		{"v1.10.0", "v1.9.0", 1},
		{"v1.1.0", "v1.1.0", 0},
		{"v2.0.0", "v1.99.99", 1},
		{"v1.1.2", "v1.1.10", -1},
	}
	for _, testCase := range compareCases {
		actual, err := bench.CompareRecipeVersions(testCase.left, testCase.right)
		if err != nil || actual != testCase.expected {
			t.Errorf("CompareRecipeVersions(%s, %s): expected %d, got %d and %v", testCase.left, testCase.right, testCase.expected, actual, err)
		}
	}
	for _, badVersion := range []string{"1.0.0", "v1.0", "v1.0.0-beta", "", "vx.y.z"} {
		_, err := bench.NextMinorVersion(badVersion)
		var invalidInput *sharederrors.ErrInvalidInput
		if !errors.As(err, &invalidInput) || invalidInput.Field != "recipe version" || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
			t.Errorf("NextMinorVersion(%q): expected invalid input for field recipe version, got %v", badVersion, err)
		}
		if _, compareError := bench.CompareRecipeVersions(badVersion, "v1.0.0"); compareError == nil {
			t.Errorf("CompareRecipeVersions(%q, v1.0.0): expected an error", badVersion)
		}
	}
}
