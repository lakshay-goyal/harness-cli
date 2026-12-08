package apperrors

import "testing"

// TestRecipeErrorsHaveTheDocumentedCodesAndMessages checks the §4.2 table of the recipe errors.
func TestRecipeErrorsHaveTheDocumentedCodesAndMessages(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedCode     string
		expectedExitCode int
		expectedMessage  string
	}{
		{"not found", NewErrRecipeNotFound("a/b"), "recipe_not_found", ExitCodeNotFound, `recipe "a/b" not found (run "forge recipes list")`},
		{"version not found", NewErrRecipeVersionNotFound("a/b", "v2.0.0", "v1.0.0"), "recipe_version_not_found", ExitCodeNotFound, `recipe "a/b" has version v1.0.0 in this Forge build, not v2.0.0`},
		{"invalid", NewErrRecipeInvalid("a/b/RECIPE.md", "title", "is blank"), "recipe_invalid", ExitCodeInternalError, "recipe library is broken: a/b/RECIPE.md: title is blank"},
		{"loading recipes", NewErrLoadingRecipes(recipeErrorsCause), "loading_recipes_failed", ExitCodeInternalError, "could not read the recipe library: cause"},
		{"lock conflict", NewErrRecipeLockConflict("social/x-posting", "v0.9.0", "hash", "v1.0.0"), "recipe_lock_conflict", ExitCodeConflict, `forge.lock already pins "social/x-posting" at v0.9.0; refusing to change it to v1.0.0`},
		{"loading lock", NewErrLoadingLock(recipeErrorsCause), "loading_lock_failed", ExitCodeInternalError, "could not read forge.lock: cause"},
		{"lock invalid", NewErrLockInvalid("bad"), "lock_invalid", ExitCodeInternalError, "forge.lock is not usable: bad"},
		{"saving lock", NewErrSavingLock(recipeErrorsCause), "saving_lock_failed", ExitCodeInternalError, "could not save forge.lock: cause"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			codedError, isCoded := testCase.err.(interface{ ErrorCode() string })
			if !isCoded || codedError.ErrorCode() != testCase.expectedCode {
				t.Errorf("expected error code %q", testCase.expectedCode)
			}
			if ExitCodeFor(testCase.err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, ExitCodeFor(testCase.err))
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
		})
	}
}

// recipeErrorsTestCause is a plain error used as the wrapped cause.
type recipeErrorsTestCause struct{}

func (recipeErrorsTestCause) Error() string { return "cause" }

var recipeErrorsCause error = recipeErrorsTestCause{}
