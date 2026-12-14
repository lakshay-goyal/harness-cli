package intakerepositories_test

import (
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	intakerepositories "harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/types"

	"harness_cli/internal/assets"
)

// recipeLibraryTestDirectory is the folder name the recipe repository tests use inside their fake file system.
const recipeLibraryTestDirectory = "recipes"

// recipeRepositoryValidFrontMatter is a correct front matter block (without the closing line).
const recipeRepositoryValidFrontMatter = `schema_version: 1
id: %ID%
version: v1.0.0
title: %TITLE%
description: A short description.
keywords: [alpha thing]
slots:
  - {id: first_slot, question: "Which?", options: [a, b], default: a, leverage: 50, required: true, intent_field: ""}
checklist:
  - Check one.
known_limits:
  - Limit one.
`

// recipeRepositoryText builds a whole RECIPE.md text for one id, with the given line ending and body.
func recipeRepositoryText(recipeID string, title string, lineEnding string, body string) string {
	frontMatter := strings.ReplaceAll(recipeRepositoryValidFrontMatter, "%ID%", recipeID)
	frontMatter = strings.ReplaceAll(frontMatter, "%TITLE%", title)
	text := "---\n" + frontMatter + "---\n" + body
	return strings.ReplaceAll(text, "\n", lineEnding)
}

// recipeRepositoryNewForTest builds a repository over a map file system holding the given files.
func recipeRepositoryNewForTest(files map[string]string) types.RecipeRepository {
	fakeFiles := fstest.MapFS{}
	for path, content := range files {
		fakeFiles[path] = &fstest.MapFile{Data: []byte(content)}
	}
	return intakerepositories.NewRecipeRepository(fakeFiles, recipeLibraryTestDirectory)
}

// T01 (R02, R06, E02): two recipes, one with CRLF line ends, come back as summaries sorted by id.
func TestListRecipeSummariesReadsFrontMatterOnlySortedByID(t *testing.T) {
	repository := recipeRepositoryNewForTest(map[string]string{
		"recipes/social/zebra/RECIPE.md": recipeRepositoryText("social/zebra", "Zebra", "\r\n", "# Zebra\n\nBody.\n"),
		"recipes/email/apple/RECIPE.md":  recipeRepositoryText("email/apple", "Apple", "\n", "# Apple\n\nBody.\n"),
	})

	summaries, err := repository.ListRecipeSummaries()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(summaries) != 2 {
		t.Fatalf("expected 2 summaries, got %d", len(summaries))
	}
	if summaries[0].ID != "email/apple" || summaries[1].ID != "social/zebra" {
		t.Errorf("expected ids sorted, got %q then %q", summaries[0].ID, summaries[1].ID)
	}
	if summaries[1].Title != "Zebra" || summaries[1].Version != "v1.0.0" || len(summaries[1].Keywords) != 1 {
		t.Errorf("summary fields were not read from the CRLF front matter: %+v", summaries[1])
	}
}

// T02 (R03, R04, E01, E03, E04): broken front matter is an error naming the recipe path.
func TestRecipeRepositoryRejectsBrokenFrontMatter(t *testing.T) {
	validBody := "# Demo\n\nBody.\n"
	testCases := []struct {
		name string
		text string
	}{
		{"no opening line", "schema_version: 1\n---\n" + validBody},
		{"no closing line", "---\n" + strings.ReplaceAll(recipeRepositoryValidFrontMatter, "%ID%", "social/demo")},
		{"yaml that does not parse", "---\nschema_version: [1\n---\n" + validBody},
		{"unknown key", "---\n" + strings.ReplaceAll(strings.ReplaceAll(recipeRepositoryValidFrontMatter, "%ID%", "social/demo"), "%TITLE%", "T") + "author: me\n---\n" + validBody},
		{"repeated key", "---\n" + strings.ReplaceAll(strings.ReplaceAll(recipeRepositoryValidFrontMatter, "%ID%", "social/demo"), "%TITLE%", "T") + "title: again\n---\n" + validBody},
		{"empty front matter", "---\n---\n" + validBody},
		{"id differs from folder", recipeRepositoryText("social/other", "T", "\n", validBody)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			repository := recipeRepositoryNewForTest(map[string]string{"recipes/social/demo/RECIPE.md": testCase.text})

			_, listError := repository.ListRecipeSummaries()
			_, findError := repository.FindRecipe("social/demo")

			if listError == nil {
				t.Errorf("ListRecipeSummaries should fail")
			}
			if findError == nil {
				t.Fatalf("FindRecipe should fail")
			}
			if !strings.Contains(findError.Error(), "social/demo") {
				t.Errorf("the error should name the recipe path, got %q", findError.Error())
			}
		})
	}
}

// T03 (R07): the body is the text after the closing line, and the hash is 64 lowercase hex of the exact bytes.
func TestFindRecipeReturnsBodyAndContentHash(t *testing.T) {
	text := recipeRepositoryText("social/demo", "Demo", "\n", "# Demo\n\nBody text here.\n")
	repository := recipeRepositoryNewForTest(map[string]string{"recipes/social/demo/RECIPE.md": text})

	recipe, err := repository.FindRecipe("social/demo")

	if err != nil || recipe == nil {
		t.Fatalf("expected a recipe, got %v and %v", recipe, err)
	}
	if !strings.Contains(recipe.Body, "Body text here.") || strings.Contains(recipe.Body, "schema_version") {
		t.Errorf("body should hold only the text after the closing line, got %q", recipe.Body)
	}
	expectedSum := sha256.Sum256([]byte(text))
	if recipe.ContentHash != hex.EncodeToString(expectedSum[:]) {
		t.Errorf("expected hash %s, got %s", hex.EncodeToString(expectedSum[:]), recipe.ContentHash)
	}
	if len(recipe.ContentHash) != 64 || strings.Contains(recipe.ContentHash, "sha256:") || recipe.ContentHash != strings.ToLower(recipe.ContentHash) {
		t.Errorf("hash must be 64 lowercase hex characters without a prefix, got %q", recipe.ContentHash)
	}
	if recipe.ID != "social/demo" || len(recipe.Slots) != 1 {
		t.Errorf("front matter fields were not decoded: %+v", recipe)
	}
}

// T04 (R09, E15): a missing file gives (nil, nil).
func TestFindRecipeReturnsNilWhenTheFileIsMissing(t *testing.T) {
	repository := recipeRepositoryNewForTest(map[string]string{
		"recipes/social/demo/RECIPE.md": recipeRepositoryText("social/demo", "Demo", "\n", "# Demo\n\nBody.\n"),
	})

	recipe, err := repository.FindRecipe("social/unknown")

	if err != nil || recipe != nil {
		t.Errorf("expected (nil, nil), got %v and %v", recipe, err)
	}
}

// T32 (E01, E02, E05, E06, E07, E11): unusual file shapes are errors, never panics.
func TestRecipeRepositoryRejectsMalformedFileShapes(t *testing.T) {
	validFrontMatter := strings.ReplaceAll(strings.ReplaceAll(recipeRepositoryValidFrontMatter, "%ID%", "social/demo"), "%TITLE%", "T")
	testCases := []struct {
		name string
		path string
		text string
	}{
		{"empty file", "recipes/social/demo/RECIPE.md", ""},
		{"only a dash line", "recipes/social/demo/RECIPE.md", "---"},
		{"byte order mark before the opening line", "recipes/social/demo/RECIPE.md", "\xef\xbb\xbf---\n" + validFrontMatter + "---\nBody\n"},
		{"blank line before the opening line", "recipes/social/demo/RECIPE.md", "\n---\n" + validFrontMatter + "---\nBody\n"},
		{"closing line is the last line and the body is empty", "recipes/social/demo/RECIPE.md", "---\n" + validFrontMatter + "---"},
		{"front matter is a list", "recipes/social/demo/RECIPE.md", "---\n- a\n- b\n---\nBody\n"},
		{"front matter is a scalar", "recipes/social/demo/RECIPE.md", "---\njust text\n---\nBody\n"},
		{"front matter is null", "recipes/social/demo/RECIPE.md", "---\nnull\n---\nBody\n"},
		{"recipe one level too deep", "recipes/social/demo/extra/RECIPE.md", "---\n" + validFrontMatter + "---\nBody\n"},
		{"recipe one level too shallow", "recipes/demo/RECIPE.md", "---\n" + validFrontMatter + "---\nBody\n"},
		{"recipe at the library root", "recipes/RECIPE.md", "---\n" + validFrontMatter + "---\nBody\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			repository := recipeRepositoryNewForTest(map[string]string{testCase.path: testCase.text})

			_, err := repository.ListRecipeSummaries()

			if err == nil {
				t.Errorf("expected an error for %q", testCase.name)
			}
		})
	}
}

// T33 (E03, E04): later dash lines stay in the body, and the hash covers the raw CRLF bytes.
func TestFindRecipeKeepsLaterDashLinesAndHashesRawBytes(t *testing.T) {
	text := recipeRepositoryText("social/demo", "Demo", "\r\n", "# Demo\n\n---\n\nAfter the rule.\n")
	repository := recipeRepositoryNewForTest(map[string]string{"recipes/social/demo/RECIPE.md": text})

	recipe, err := repository.FindRecipe("social/demo")

	if err != nil || recipe == nil {
		t.Fatalf("expected a recipe, got %v and %v", recipe, err)
	}
	if !strings.Contains(recipe.Body, "---") || !strings.Contains(recipe.Body, "After the rule.") {
		t.Errorf("the body lost its own dash line: %q", recipe.Body)
	}
	expectedSum := sha256.Sum256([]byte(text))
	if recipe.ContentHash != hex.EncodeToString(expectedSum[:]) {
		t.Errorf("the hash must cover the raw CRLF bytes, got %s", recipe.ContentHash)
	}
}

// T34 (E12, E13, E14): other files are ignored, an empty library is an empty list, a missing library is an error.
func TestListRecipeSummariesIgnoresOtherFilesAndReportsMissingLibrary(t *testing.T) {
	repository := recipeRepositoryNewForTest(map[string]string{
		"recipes/README.md":                 "notes",
		"recipes/social/demo/fixtures/a.md": "fixture",
		"recipes/social/demo/NOTES.md":      "not a recipe",
	})
	emptyList, emptyError := repository.ListRecipeSummaries()
	missingRepository := recipeRepositoryNewForTest(map[string]string{"other/file.txt": "x"})
	_, missingError := missingRepository.ListRecipeSummaries()

	if emptyError != nil || emptyList == nil || len(emptyList) != 0 {
		t.Errorf("expected an empty, non-nil list and no error, got %v and %v", emptyList, emptyError)
	}
	if missingError == nil {
		t.Errorf("a missing library directory must be an error, not an empty list")
	}
}

// F06: a closing line with no line break after it gets its own reason, not "no closing line".
func TestSplitFrontMatterNamesTheMissingLineBreakAfterTheClosingLine(t *testing.T) {
	_, _, err := intakerepositories.SplitFrontMatter("---\nid: a\n---")

	if err == nil || !strings.Contains(err.Error(), "followed by a line break") {
		t.Errorf("expected the line-break reason, got %v", err)
	}
}

// T01 (S82 R01, M-E14, M-E30): the real embedded library holds ten recipes sorted by id, found by walking the folders.
func TestRecipeRepositoryListsTenEmbeddedRecipesSortedByID(t *testing.T) {
	repository := intakerepositories.NewRecipeRepository(assets.RecipeFiles, assets.RecipeLibraryDirectory)
	expectedIDs := []string{
		"connectors/gmail",
		"connectors/google-sheets",
		"email/cold-outreach",
		"email/lead-follow-up",
		"finance/invoice-reminders",
		"jobs/job-search",
		"reporting/weekly-report",
		"sales/lead-enrichment",
		"social/x-posting",
		"support/ticket-triage",
	}

	summaries, err := repository.ListRecipeSummaries()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	foundIDs := []string{}
	for _, summary := range summaries {
		foundIDs = append(foundIDs, summary.ID)
		if summary.Version != "v1.0.0" {
			t.Errorf("%s: expected version v1.0.0, got %s", summary.ID, summary.Version)
		}
	}
	if !reflect.DeepEqual(foundIDs, expectedIDs) {
		t.Fatalf("expected ids %v, got %v", expectedIDs, foundIDs)
	}
	// A recipe id equals its folder, so FindRecipe on each id must find the file.
	for _, recipeID := range expectedIDs {
		recipe, findError := repository.FindRecipe(recipeID)
		if findError != nil || recipe == nil || recipe.ID != recipeID {
			t.Errorf("FindRecipe(%s) should find its own file, got %v and %v", recipeID, recipe, findError)
		}
	}
}
