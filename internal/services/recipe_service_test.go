package services

import (
	"bytes"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models"
	"harness_cli/internal/repositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// recipeServiceLockFileName is where the lock repository keeps forge.lock in the project store.
const recipeServiceLockFileName = "forge.lock"

// recipeServiceValidText is a correct RECIPE.md. Tests change one part of it with strings.Replace.
const recipeServiceValidText = `---
schema_version: 1
id: social/demo
version: v1.0.0
title: Demo recipe
description: A short description.
keywords: [demo thing, widget]
slots:
  - {id: first_slot, question: "Which?", options: [a, b], default: a, leverage: 50, required: true, intent_field: ""}
checklist:
  - Check one.
known_limits:
  - Limit one.
---
# Demo recipe

Body text.
`

// recipeServiceReadFailingStore is a memory store that has a lock file but cannot read it.
type recipeServiceReadFailingStore struct {
	*storage.MemoryFileStore
}

// ReadFile always fails.
func (recipeServiceReadFailingStore) ReadFile(string) ([]byte, error) {
	return nil, testutil.ErrDiskFull
}

// FileExists says the file is there.
func (recipeServiceReadFailingStore) FileExists(string) (bool, error) { return true, nil }

// recipeServiceWriteFailingStore is a memory store whose writes fail, so earlier bytes stay.
type recipeServiceWriteFailingStore struct {
	*storage.MemoryFileStore
}

// WriteFile always fails.
func (recipeServiceWriteFailingStore) WriteFile(string, []byte) error { return testutil.ErrDiskFull }

// recipeServiceCountingStore is a memory store that counts WriteFile calls.
type recipeServiceCountingStore struct {
	*storage.MemoryFileStore
	writeCount int
}

// WriteFile counts the call and saves the data.
func (store *recipeServiceCountingStore) WriteFile(relativePath string, data []byte) error {
	store.writeCount++
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// recipeServiceFakeRepository is a recipe repository that returns fixed answers and counts calls.
type recipeServiceFakeRepository struct {
	summaries  []models.RecipeSummary
	listError  error
	callCount  int
	foundCount int
}

// ListRecipeSummaries returns the fixed answer.
func (fake *recipeServiceFakeRepository) ListRecipeSummaries() ([]models.RecipeSummary, error) {
	fake.callCount++
	return fake.summaries, fake.listError
}

// FindRecipe counts the call and finds nothing.
func (fake *recipeServiceFakeRepository) FindRecipe(string) (*models.Recipe, error) {
	fake.callCount++
	fake.foundCount++
	return nil, nil
}

// recipeServiceOnEmbedded builds a real service over the embedded recipes and the given project store.
func recipeServiceOnEmbedded(projectStore storage.FileStore, logger *slog.Logger) RecipeService {
	recipeRepository := repositories.NewRecipeRepository(assets.RecipeFiles, assets.RecipeLibraryDirectory)
	return NewRecipeService(recipeRepository, repositories.NewLockRepository(projectStore), logger)
}

// recipeServiceOnFiles builds a real service over a fake file system of recipes (path to text).
func recipeServiceOnFiles(files map[string]string) RecipeService {
	fakeFiles := fstest.MapFS{}
	for path, content := range files {
		fakeFiles[path] = &fstest.MapFile{Data: []byte(content)}
	}
	recipeRepository := repositories.NewRecipeRepository(fakeFiles, "recipes")
	lockRepository := repositories.NewLockRepository(storage.NewMemoryFileStore())
	return NewRecipeService(recipeRepository, lockRepository, testutil.DiscardLogger())
}

// recipeServiceNewBufferLogger returns a logger that writes into the returned buffer.
func recipeServiceNewBufferLogger() (*slog.Logger, *bytes.Buffer) {
	var buffer bytes.Buffer
	return slog.New(slog.NewTextHandler(&buffer, nil)), &buffer
}

// recipeServiceWriteLock puts raw forge.lock bytes into the store.
func recipeServiceWriteLock(t *testing.T, fileStore storage.FileStore, content string) {
	t.Helper()

	if err := fileStore.WriteFile(recipeServiceLockFileName, []byte(content)); err != nil {
		t.Fatalf("could not write forge.lock: %v", err)
	}
}

// recipeServiceReadLock returns the forge.lock text, or "" when there is no file.
func recipeServiceReadLock(t *testing.T, fileStore storage.FileStore) string {
	t.Helper()

	content, err := fileStore.ReadFile(recipeServiceLockFileName)
	if err != nil {
		return ""
	}
	return string(content)
}

// recipeServiceEmbeddedHash returns the content hash of one embedded recipe.
func recipeServiceEmbeddedHash(t *testing.T, recipeID string) string {
	t.Helper()

	recipe, err := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger()).GetRecipe(recipeID)
	if err != nil {
		t.Fatalf("could not load %s: %v", recipeID, err)
	}
	return recipe.ContentHash
}

// T05 (R01, R05, R20): the embedded library holds exactly the three recipes and each passes every content rule.
func TestEmbeddedRecipesPassEveryContentRule(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())
	expectedIDs := []string{"email/lead-follow-up", "jobs/job-search", "social/x-posting"}
	headings := []string{"## When this recipe fits", "## Research to re-verify on every run", "## Ideal workflow", "## Key verification"}

	summaries, listError := recipeService.ListRecipes()

	if listError != nil {
		t.Fatalf("ListRecipes failed: %v", listError)
	}
	foundIDs := []string{}
	for _, summary := range summaries {
		foundIDs = append(foundIDs, summary.ID)
	}
	if !reflect.DeepEqual(foundIDs, expectedIDs) {
		t.Fatalf("expected ids %v, got %v", expectedIDs, foundIDs)
	}
	for _, recipeID := range expectedIDs {
		recipe, err := recipeService.GetRecipe(recipeID)
		if err != nil {
			t.Errorf("GetRecipe(%s) failed: %v", recipeID, err)
			continue
		}
		lastPosition := -1
		for _, heading := range headings {
			position := strings.Index(recipe.Body, heading)
			if position <= lastPosition {
				t.Errorf("%s: heading %q is missing or out of order", recipeID, heading)
			}
			lastPosition = position
		}
	}
}

// T06 (R05, E06 to E10, E17, E19 to E21): content-rule breaks give ErrRecipeInvalid with the field; edge values that are fine pass.
func TestGetRecipeRejectsRecipesThatBreakContentRules(t *testing.T) {
	longDescription := strings.Repeat("a", 1025)
	testCases := []struct {
		name       string
		oldText    string
		newText    string
		wantedPart string
	}{
		{"schema version 2", "schema_version: 1", "schema_version: 2", "schema_version"},
		{"schema version missing", "schema_version: 1\n", "", "schema_version"},
		{"version without v", "version: v1.0.0", "version: 1.0", "version"},
		{"blank title", "title: Demo recipe", "title: \"  \"", "title"},
		{"description with angle bracket", "A short description.", "A <b>bold</b> one.", "description"},
		{"description of 1025 characters", "A short description.", longDescription, "description"},
		{"description of 1025 multi-byte characters", "A short description.", strings.Repeat("é", 1025), "description"},
		{"blank description", "description: A short description.", "description: \"\"", "description"},
		{"keyword with capitals and hyphen", "keywords: [demo thing, widget]", "keywords: [Follow-Up]", "keywords"},
		{"keyword with double space", "keywords: [demo thing, widget]", "keywords: [\"demo  thing\"]", "keywords"},
		{"blank keyword", "keywords: [demo thing, widget]", "keywords: [\"  \"]", "keywords"},
		{"punctuation-only keyword", "keywords: [demo thing, widget]", "keywords: [\"!!!\"]", "keywords"},
		{"no keywords", "keywords: [demo thing, widget]", "keywords: []", "keywords"},
		{"repeated keyword", "keywords: [demo thing, widget]", "keywords: [widget, widget]", "keywords"},
		{"slot default not in options", "default: a,", "default: maybe,", "slots[0].default"},
		{"slot default differs only in case", "default: a,", "default: A,", "slots[0].default"},
		{"slot default is an unquoted number", "default: a,", "default: 10,", ""},
		{"slot leverage 90", "leverage: 50", "leverage: 90", "slots[0].leverage"},
		{"slot leverage minus 1", "leverage: 50", "leverage: -1", "slots[0].leverage"},
		{"slot id repeated", "  - {id: first_slot, question: \"Which?\", options: [a, b], default: a, leverage: 50, required: true, intent_field: \"\"}\n", "  - {id: first_slot, question: \"Which?\", options: [a, b], default: a, leverage: 50, required: true, intent_field: \"\"}\n  - {id: first_slot, question: \"Which?\", options: [a, b], default: a, leverage: 50, required: true, intent_field: \"\"}\n", "slots[1].id"},
		{"slot id with capitals", "id: first_slot", "id: First", "slots[0].id"},
		{"slot question blank", "question: \"Which?\"", "question: \"\"", "slots[0].question"},
		{"bad intent field", "intent_field: \"\"", "intent_field: Bad.Field", "slots[0].intent_field"},
		{"blank checklist entry", "  - Check one.", "  - \"\"", "checklist"},
		{"no known limits", "known_limits:\n  - Limit one.\n", "known_limits: []\n", "known_limits"},
		{"blank body", "# Demo recipe\n\nBody text.\n", "\n  \n", "body"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			text := strings.Replace(recipeServiceValidText, testCase.oldText, testCase.newText, 1)
			recipeService := recipeServiceOnFiles(map[string]string{"recipes/social/demo/RECIPE.md": text})

			_, err := recipeService.GetRecipe("social/demo")

			var invalidError *apperrors.ErrRecipeInvalid
			if !errors.As(err, &invalidError) {
				t.Fatalf("expected ErrRecipeInvalid, got %v", err)
			}
			if testCase.wantedPart != "" && invalidError.Field != testCase.wantedPart {
				t.Errorf("expected field %q, got %q", testCase.wantedPart, invalidError.Field)
			}
			if testCase.name == "slot id repeated" && !strings.Contains(invalidError.Reason, `"first_slot" is repeated`) {
				t.Errorf("expected a repeated-id reason, got %q", invalidError.Reason)
			}
			if apperrors.ExitCodeFor(err) != apperrors.ExitCodeInternalError {
				t.Errorf("expected exit code 1, got %d", apperrors.ExitCodeFor(err))
			}
		})
	}
}

// T36 (E19, E21, E20): values on the edge of the rules are accepted.
func TestGetRecipeAcceptsValuesOnTheEdgeOfTheRules(t *testing.T) {
	testCases := []struct {
		name    string
		oldText string
		newText string
	}{
		{"leverage 89", "leverage: 50", "leverage: 89"},
		{"leverage 0", "leverage: 50", "leverage: 0"},
		{"description of exactly 1024 characters", "A short description.", strings.Repeat("a", 1024)},
		{"description of 1024 multi-byte characters", "A short description.", strings.Repeat("é", 1024)},
		{"default with an empty options list", "options: [a, b], default: a,", "options: [], default: anything,"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			text := strings.Replace(recipeServiceValidText, testCase.oldText, testCase.newText, 1)
			recipeService := recipeServiceOnFiles(map[string]string{"recipes/social/demo/RECIPE.md": text})

			recipe, err := recipeService.GetRecipe("social/demo")

			if err != nil || recipe == nil {
				t.Errorf("expected the recipe to load, got %v and %v", recipe, err)
			}
		})
	}
}

// T37 (E10): an id that fails the shape rule gives ErrRecipeInvalid naming the path.
func TestGetRecipeRejectsRecipeWhoseIDBreaksTheShapeRule(t *testing.T) {
	text := strings.Replace(recipeServiceValidText, "id: social/demo", "id: Social/Demo", 1)
	recipeService := recipeServiceOnFiles(map[string]string{"recipes/Social/Demo/RECIPE.md": text})

	_, err := recipeService.ListRecipes()

	var invalidError *apperrors.ErrRecipeInvalid
	if !errors.As(err, &invalidError) {
		t.Fatalf("expected ErrRecipeInvalid, got %v", err)
	}
	if !strings.Contains(invalidError.Path, "Social/Demo") {
		t.Errorf("the error should name the path, got %q", invalidError.Path)
	}
}

// T38 (E16): ListRecipes checks only summary fields, so broken slots show in GetRecipe and not in list.
func TestListRecipesDoesNotRunTheFullContentCheck(t *testing.T) {
	text := strings.Replace(recipeServiceValidText, "leverage: 50", "leverage: 90", 1)
	recipeService := recipeServiceOnFiles(map[string]string{"recipes/social/demo/RECIPE.md": text})

	summaries, listError := recipeService.ListRecipes()
	_, getError := recipeService.GetRecipe("social/demo")

	if listError != nil || len(summaries) != 1 {
		t.Errorf("list should work, got %v and %v", summaries, listError)
	}
	var invalidError *apperrors.ErrRecipeInvalid
	if !errors.As(getError, &invalidError) {
		t.Errorf("GetRecipe should fail the full check, got %v", getError)
	}
}

// T39 (E13): a missing library directory is ErrLoadingRecipes, and an empty library is an empty list.
func TestListRecipesReportsMissingLibraryAndAcceptsEmptyLibrary(t *testing.T) {
	missingService := recipeServiceOnFiles(map[string]string{"other/file.txt": "x"})
	emptyService := recipeServiceOnFiles(map[string]string{"recipes/README.md": "x"})

	_, missingError := missingService.ListRecipes()
	emptyList, emptyError := emptyService.ListRecipes()
	matched, matchError := emptyService.MatchRecipe("send emails")

	var loadingError *apperrors.ErrLoadingRecipes
	if !errors.As(missingError, &loadingError) {
		t.Errorf("expected ErrLoadingRecipes, got %v", missingError)
	}
	if emptyError != nil || len(emptyList) != 0 {
		t.Errorf("expected an empty list, got %v and %v", emptyList, emptyError)
	}
	if matched != nil || matchError != nil {
		t.Errorf("an empty library matches nothing, got %v and %v", matched, matchError)
	}
}

// T07 (R04, R03, E05): duplicate ids fail the whole list, and a read error is ErrLoadingRecipes with its cause.
func TestListRecipesFailsWholeWhenTwoRecipesShareAnID(t *testing.T) {
	validSummary := models.RecipeSummary{ID: "social/demo", Version: "v1.0.0", Title: "T", Description: "D", Keywords: []string{"demo"}}
	duplicateFake := &recipeServiceFakeRepository{summaries: []models.RecipeSummary{validSummary, validSummary}}
	failingFake := &recipeServiceFakeRepository{listError: testutil.ErrDiskFull}

	_, duplicateError := NewRecipeService(duplicateFake, repositories.NewLockRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger()).ListRecipes()
	_, loadError := NewRecipeService(failingFake, repositories.NewLockRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger()).ListRecipes()

	var invalidError *apperrors.ErrRecipeInvalid
	if !errors.As(duplicateError, &invalidError) || invalidError.Field != "id" || !strings.Contains(invalidError.Reason, "is used by two recipes") {
		t.Errorf("expected ErrRecipeInvalid for id, got %v", duplicateError)
	}
	var loadingError *apperrors.ErrLoadingRecipes
	if !errors.As(loadError, &loadingError) {
		t.Fatalf("expected ErrLoadingRecipes, got %v", loadError)
	}
	if !errors.Is(loadError, testutil.ErrDiskFull) {
		t.Errorf("the cause should be kept")
	}
	if apperrors.ExitCodeFor(loadError) != apperrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1")
	}
}

// T08 (R06): three summaries, sorted by id.
func TestListRecipesReturnsSummariesWithoutBodies(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())

	summaries, err := recipeService.ListRecipes()

	if err != nil || len(summaries) != 3 {
		t.Fatalf("expected 3 summaries, got %d and %v", len(summaries), err)
	}
	if summaries[0].ID > summaries[1].ID || summaries[1].ID > summaries[2].ID {
		t.Errorf("summaries are not sorted by id: %v", summaries)
	}
	if summaries[0].Title == "" || summaries[0].Description == "" || len(summaries[0].Keywords) == 0 {
		t.Errorf("summary fields are missing: %+v", summaries[0])
	}
}

// T09 (R08, R09, E12, E22): bad ids are invalid input and never reach the repository; an unknown id is not found.
func TestGetRecipeChecksIDShapeThenExistence(t *testing.T) {
	badIDs := []string{"", "../etc", "Social/X", "social", "social/x/y", "social/x\n", "soçial/x", "social/\x00x", "  ", strings.Repeat("a", 33) + "/" + strings.Repeat("b", 32)}
	for _, badID := range badIDs {
		fakeRepository := &recipeServiceFakeRepository{}
		recipeService := NewRecipeService(fakeRepository, repositories.NewLockRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())

		_, err := recipeService.GetRecipe(badID)

		var invalidError *apperrors.ErrInvalidInput
		if !errors.As(err, &invalidError) || invalidError.Field != "recipe id" {
			t.Errorf("id %q: expected ErrInvalidInput for recipe id, got %v", badID, err)
		}
		if fakeRepository.callCount != 0 {
			t.Errorf("id %q: the repository must not be called", badID)
		}
	}

	_, notFoundError := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger()).GetRecipe("social/unknown")

	var notFound *apperrors.ErrRecipeNotFound
	if !errors.As(notFoundError, &notFound) || apperrors.ExitCodeFor(notFoundError) != apperrors.ExitCodeNotFound {
		t.Errorf("expected ErrRecipeNotFound exit 3, got %v", notFoundError)
	}
}

// T10 (R10, R20, E14, E17, E29): the three PRD requests match their own recipe.
func TestMatchRecipeFindsTheRecipeForEachWorkedExample(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())
	testCases := map[string]string{
		"send follow-up emails to leads in my sheet 3 days after first contact": "email/lead-follow-up",
		"post my content calendar to X three times a day":                       "social/x-posting",
		"build me a job-searching agent that applies for me":                    "jobs/job-search",
		"post my content calendar to X 3x a day":                                "social/x-posting",
		"Envoyer des EMAILS de suivi":                                           "email/lead-follow-up",
	}
	for goal, expectedID := range testCases {
		matched, err := recipeService.MatchRecipe(goal)

		if err != nil || matched == nil || matched.ID != expectedID {
			t.Errorf("goal %q: expected %s, got %v and %v", goal, expectedID, matched, err)
		}
	}
}

// T11 (R10, E26, E27, E28): words are runs of letters and digits, lowercase; keywords match only as contiguous runs.
func TestSplitIntoWordsAndContainsWordRun(t *testing.T) {
	wordTests := map[string][]string{
		"Follow-Up, now!": {"follow", "up", "now"},
		"3x a day":        {"3x", "a", "day"},
		"ÉMAIL":           {"émail"},
		"!!!":             {},
		"":                {},
	}
	for text, expectedWords := range wordTests {
		words := splitIntoWords(text)
		if len(words) != len(expectedWords) || (len(words) > 0 && !reflect.DeepEqual(words, expectedWords)) {
			t.Errorf("splitIntoWords(%q) = %v, want %v", text, words, expectedWords)
		}
	}
	goalWords := splitIntoWords("please follow, up on my 3x posts")
	if !containsWordRun(goalWords, []string{"follow", "up"}) {
		t.Errorf("a run split by a comma in the goal is still contiguous")
	}
	if containsWordRun(goalWords, []string{"up", "follow"}) || containsWordRun(goalWords, []string{"x"}) || containsWordRun(goalWords, []string{"follow", "on"}) {
		t.Errorf("only contiguous whole-word runs may match")
	}
}

// T12 (R11, E15, E16, E25): a tie, no match, a punctuation-only goal and a huge unrelated goal give nil and no error.
func TestMatchRecipeReturnsNilOnTieOrNoMatch(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())
	goals := []string{"email me job alerts", "water my plants", "!!!", strings.Repeat("lorem ipsum ", 10000)}
	for _, goal := range goals {
		matched, err := recipeService.MatchRecipe(goal)

		if matched != nil || err != nil {
			t.Errorf("goal of %d bytes: expected nil, nil, got %v and %v", len(goal), matched, err)
		}
	}
}

// T13 (R12, E13, E30): a blank goal is invalid input for field goal, and the error never repeats the goal.
func TestMatchRecipeWithBlankGoalReturnsInvalidInput(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())
	for _, goal := range []string{"", "   ", "\n\t"} {
		_, err := recipeService.MatchRecipe(goal)

		var invalidError *apperrors.ErrInvalidInput
		if !errors.As(err, &invalidError) || invalidError.Field != "goal" {
			t.Errorf("goal %q: expected ErrInvalidInput for goal, got %v", goal, err)
		}
	}
}

// T40 (E26, E28): each keyword counts once however often the goal repeats it, and overlapping keywords add up.
func TestMatchRecipeScoresEachKeywordOnceAndDecomposedAccents(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())

	repeated, repeatedError := recipeService.MatchRecipe("email email job")
	overlapping, overlappingError := recipeService.MatchRecipe("job search and a job search")
	decomposed, decomposedError := recipeService.MatchRecipe("send EMAILS to leads cafe\u0301")

	if repeatedError != nil || repeated != nil {
		t.Errorf("email scores 1 once and job scores 1, so this is a tie: got %v, %v", repeated, repeatedError)
	}
	if overlappingError != nil || overlapping == nil || overlapping.ID != "jobs/job-search" {
		t.Errorf("expected jobs/job-search, got %v and %v", overlapping, overlappingError)
	}
	if decomposedError != nil || decomposed == nil || decomposed.ID != "email/lead-follow-up" {
		t.Errorf("combining marks must not break matching, got %v and %v", decomposed, decomposedError)
	}
}

// T14 (R13, E23, E33): the lock gets two recipes sorted by id and the connector entry is kept.
func TestPinRecipeWritesSortedLockKeepingOtherEntries(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	recipeServiceWriteLock(t, fileStore, "schema_version: 1\nrecipes:\n  - id: jobs/job-search\n    version: v0.5.0\n    hash: "+strings.Repeat("b", 64)+"\nconnectors:\n  - id: gmail\n    version: v2.0.0\n    hash: "+strings.Repeat("c", 64)+"\nprompts: []\n")
	recipeService := recipeServiceOnEmbedded(fileStore, testutil.DiscardLogger())

	err := recipeService.PinRecipe("email/lead-follow-up", "v1.0.0")

	if err == nil {
		// The unrelated jobs entry stays at v0.5.0 and the new email entry sorts before it.
		text := recipeServiceReadLock(t, fileStore)
		emailPosition := strings.Index(text, "email/lead-follow-up")
		jobsPosition := strings.Index(text, "jobs/job-search")
		if emailPosition < 0 || jobsPosition < 0 || emailPosition > jobsPosition {
			t.Errorf("recipes are not sorted by id:\n%s", text)
		}
		if !strings.Contains(text, "id: gmail") || !strings.Contains(text, "version: v0.5.0") {
			t.Errorf("other entries were not kept:\n%s", text)
		}
		if !strings.Contains(text, "hash: "+recipeServiceEmbeddedHash(t, "email/lead-follow-up")) {
			t.Errorf("the lock hash must equal the recipe content hash:\n%s", text)
		}
		return
	}
	t.Fatalf("PinRecipe failed: %v", err)
}

// T41 (E31, E32, E33, E39): an out-of-order lock is re-sorted, a null list becomes [], and a duplicate id is refused.
func TestPinRecipeNormalizesOddButValidLocks(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	recipeServiceWriteLock(t, fileStore, "schema_version: 1\nrecipes:\n  - {id: social/x-posting, version: v0.1.0, hash: "+strings.Repeat("d", 64)+"}\n  - {id: jobs/job-search, version: v0.5.0, hash: "+strings.Repeat("b", 64)+"}\nconnectors: null\n")
	recipeService := recipeServiceOnEmbedded(fileStore, testutil.DiscardLogger())

	err := recipeService.PinRecipe("email/lead-follow-up", "v1.0.0")

	if err != nil {
		t.Fatalf("PinRecipe failed: %v", err)
	}
	text := recipeServiceReadLock(t, fileStore)
	if strings.Contains(text, "null") || !strings.Contains(text, "connectors: []") || !strings.Contains(text, "prompts: []") {
		t.Errorf("null lists must be written as []:\n%s", text)
	}
	if !(strings.Index(text, "email/") < strings.Index(text, "jobs/") && strings.Index(text, "jobs/") < strings.Index(text, "social/")) {
		t.Errorf("the whole list must be sorted by id:\n%s", text)
	}

	duplicateStore := storage.NewMemoryFileStore()
	duplicateText := "schema_version: 1\nrecipes:\n  - {id: social/x-posting, version: v1.0.0, hash: " + recipeServiceEmbeddedHash(t, "social/x-posting") + "}\n  - {id: social/x-posting, version: v0.9.0, hash: " + strings.Repeat("e", 64) + "}\n"
	recipeServiceWriteLock(t, duplicateStore, duplicateText)
	duplicateError := recipeServiceOnEmbedded(duplicateStore, testutil.DiscardLogger()).PinRecipe("jobs/job-search", "v1.0.0")
	if duplicateError == nil {
		t.Errorf("a lock with a duplicate id must be refused")
	}
	if recipeServiceReadLock(t, duplicateStore) != duplicateText {
		t.Errorf("the lock must stay unchanged")
	}
}

// T17 (R14, E18, E39): the second pin does not write, even when the file was hand-formatted.
func TestPinRecipeTwiceLeavesTheLockUnchanged(t *testing.T) {
	countingStore := &recipeServiceCountingStore{MemoryFileStore: storage.NewMemoryFileStore()}
	recipeService := recipeServiceOnEmbedded(countingStore, testutil.DiscardLogger())
	firstError := recipeService.PinRecipe("social/x-posting", "v1.0.0")
	bytesAfterFirst := recipeServiceReadLock(t, countingStore)
	writesAfterFirst := countingStore.writeCount

	secondError := recipeService.PinRecipe("social/x-posting", "v1.0.0")

	if firstError != nil || secondError != nil {
		t.Fatalf("unexpected errors: %v %v", firstError, secondError)
	}
	if countingStore.writeCount != writesAfterFirst || recipeServiceReadLock(t, countingStore) != bytesAfterFirst {
		t.Errorf("the second pin must not write")
	}

	handFormattedStore := &recipeServiceCountingStore{MemoryFileStore: storage.NewMemoryFileStore()}
	handText := "# my lock\nschema_version: 1\nrecipes: [{hash: " + recipeServiceEmbeddedHash(t, "social/x-posting") + ", version: v1.0.0, id: social/x-posting}]\n"
	recipeServiceWriteLock(t, handFormattedStore, handText)
	handFormattedStore.writeCount = 0
	handError := recipeServiceOnEmbedded(handFormattedStore, testutil.DiscardLogger()).PinRecipe("social/x-posting", "v1.0.0")
	if handError != nil || handFormattedStore.writeCount != 0 || recipeServiceReadLock(t, handFormattedStore) != handText {
		t.Errorf("an equal pin must leave a hand-formatted lock byte for byte, got %v", handError)
	}
}

// T18 (R15, E19, E34): another pinned version or hash is a conflict, exit 4, and the file stays.
func TestPinRecipeAtOtherPinnedVersionReturnsLockConflict(t *testing.T) {
	testCases := map[string]string{
		"other version": "schema_version: 1\nrecipes:\n  - {id: social/x-posting, version: v0.9.0, hash: " + strings.Repeat("a", 64) + "}\n",
		"other hash":    "schema_version: 1\nrecipes:\n  - {id: social/x-posting, version: v1.0.0, hash: " + strings.Repeat("a", 64) + "}\n",
	}
	for name, lockText := range testCases {
		t.Run(name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			recipeServiceWriteLock(t, fileStore, lockText)

			err := recipeServiceOnEmbedded(fileStore, testutil.DiscardLogger()).PinRecipe("social/x-posting", "v1.0.0")

			var conflictError *apperrors.ErrRecipeLockConflict
			if !errors.As(err, &conflictError) || apperrors.ExitCodeFor(err) != apperrors.ExitCodeConflict {
				t.Errorf("expected ErrRecipeLockConflict exit 4, got %v", err)
			}
			if name == "other version" && err.Error() != `forge.lock already pins "social/x-posting" at v0.9.0; refusing to change it to v1.0.0` {
				t.Errorf("unexpected conflict message: %v", err)
			}
			if recipeServiceReadLock(t, fileStore) != lockText {
				t.Errorf("the lock must stay unchanged")
			}
		})
	}
}

// T19 (R16, E20, E35): badly shaped versions are invalid input; a well formed other version is not found.
func TestPinRecipeRejectsBadAndUnknownVersions(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())
	for _, badVersion := range []string{"1.0", "v1", "", "V1.0.0", "v1.0.0-rc1", "v1.0.0+build", " v1.0.0", "v1.0.0\n"} {
		err := recipeService.PinRecipe("social/x-posting", badVersion)

		var invalidError *apperrors.ErrInvalidInput
		if !errors.As(err, &invalidError) || invalidError.Field != "recipe version" {
			t.Errorf("version %q: expected ErrInvalidInput for recipe version, got %v", badVersion, err)
		}
	}

	for _, otherVersion := range []string{"v2.0.0", "v01.0.0"} {
		err := recipeService.PinRecipe("social/x-posting", otherVersion)

		var versionError *apperrors.ErrRecipeVersionNotFound
		if !errors.As(err, &versionError) || apperrors.ExitCodeFor(err) != apperrors.ExitCodeNotFound {
			t.Errorf("version %s: expected ErrRecipeVersionNotFound exit 3, got %v", otherVersion, err)
			continue
		}
		if versionError.AvailableVersion != "v1.0.0" || !strings.Contains(err.Error(), "v1.0.0") {
			t.Errorf("the error should name v1.0.0, got %v", err)
		}
	}
}

// T20 (R17, E21, E31, E37): schema 2 is ErrLockInvalid; broken YAML, unknown key, empty file and unreadable file are ErrLoadingLock; file unchanged.
func TestPinRecipeWithUnusableLockReturnsLoadOrInvalidError(t *testing.T) {
	invalidTexts := map[string]string{"schema 2": "schema_version: 2\nrecipes: []\n", "schema missing": "recipes: []\n"}
	loadingTexts := map[string]string{"broken yaml": "schema_version: [1\n", "unknown key": "schema_version: 1\nmystery: 1\n", "empty file": ""}
	for name, lockText := range invalidTexts {
		fileStore := storage.NewMemoryFileStore()
		recipeServiceWriteLock(t, fileStore, lockText)

		err := recipeServiceOnEmbedded(fileStore, testutil.DiscardLogger()).PinRecipe("social/x-posting", "v1.0.0")

		var invalidError *apperrors.ErrLockInvalid
		if !errors.As(err, &invalidError) || recipeServiceReadLock(t, fileStore) != lockText {
			t.Errorf("%s: expected ErrLockInvalid and an unchanged file, got %v", name, err)
		}
	}
	for name, lockText := range loadingTexts {
		fileStore := storage.NewMemoryFileStore()
		recipeServiceWriteLock(t, fileStore, lockText)

		err := recipeServiceOnEmbedded(fileStore, testutil.DiscardLogger()).PinRecipe("social/x-posting", "v1.0.0")

		var loadingError *apperrors.ErrLoadingLock
		if !errors.As(err, &loadingError) || recipeServiceReadLock(t, fileStore) != lockText {
			t.Errorf("%s: expected ErrLoadingLock and an unchanged file, got %v", name, err)
		}
	}
	unreadableStore := recipeServiceReadFailingStore{MemoryFileStore: storage.NewMemoryFileStore()}
	unreadableError := recipeServiceOnEmbedded(unreadableStore, testutil.DiscardLogger()).PinRecipe("social/x-posting", "v1.0.0")
	var loadingError *apperrors.ErrLoadingLock
	if !errors.As(unreadableError, &loadingError) || !errors.Is(unreadableError, testutil.ErrDiskFull) {
		t.Errorf("an unreadable lock should be ErrLoadingLock with its cause, got %v", unreadableError)
	}
}

// T21 (R17, E22, E38): a failed write is ErrSavingLock with its cause, logged, and an old lock stays.
func TestPinRecipeReturnsSavingErrorWhenStorageFails(t *testing.T) {
	logger, logBuffer := recipeServiceNewBufferLogger()

	err := recipeServiceOnEmbedded(testutil.FailingFileStore{}, logger).PinRecipe("social/x-posting", "v1.0.0")

	var savingError *apperrors.ErrSavingLock
	if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected ErrSavingLock with its cause, got %v", err)
	}
	if apperrors.ExitCodeFor(err) != apperrors.ExitCodeInternalError || !strings.Contains(logBuffer.String(), "level=ERROR") {
		t.Errorf("expected exit 1 and an error log, got %d and %q", apperrors.ExitCodeFor(err), logBuffer.String())
	}

	oldText := "schema_version: 1\nrecipes: []\n"
	failingStore := recipeServiceWriteFailingStore{MemoryFileStore: storage.NewMemoryFileStore()}
	recipeServiceWriteLock(t, failingStore.MemoryFileStore, oldText)
	keepError := recipeServiceOnEmbedded(failingStore, testutil.DiscardLogger()).PinRecipe("social/x-posting", "v1.0.0")
	if keepError == nil || recipeServiceReadLock(t, failingStore.MemoryFileStore) != oldText {
		t.Errorf("the old lock must stay when saving fails, got %v", keepError)
	}
}

// T22 (R09, E36): an unknown recipe is not found and no lock file is created; it wins over a broken lock.
func TestPinRecipeForUnknownRecipeReturnsNotFound(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()

	err := recipeServiceOnEmbedded(fileStore, testutil.DiscardLogger()).PinRecipe("social/unknown", "v1.0.0")

	var notFound *apperrors.ErrRecipeNotFound
	if !errors.As(err, &notFound) {
		t.Errorf("expected ErrRecipeNotFound, got %v", err)
	}
	if exists, _ := fileStore.FileExists(recipeServiceLockFileName); exists {
		t.Errorf("no lock file may be created")
	}

	brokenStore := storage.NewMemoryFileStore()
	recipeServiceWriteLock(t, brokenStore, "schema_version: [1\n")
	mixedError := recipeServiceOnEmbedded(brokenStore, testutil.DiscardLogger()).PinRecipe("social/unknown", "v1.0.0")
	if !errors.As(mixedError, &notFound) {
		t.Errorf("an unknown recipe must win over a broken lock, got %v", mixedError)
	}

	badIDError := recipeServiceOnEmbedded(fileStore, testutil.DiscardLogger()).PinRecipe("../etc", "v1.0.0")
	var invalidError *apperrors.ErrInvalidInput
	if !errors.As(badIDError, &invalidError) || invalidError.Field != "recipe id" {
		t.Errorf("expected ErrInvalidInput for recipe id, got %v", badIDError)
	}
}

// T23 (R11, E30): the match outcome is logged with a word count and never the goal text.
func TestMatchRecipeLogsTheOutcome(t *testing.T) {
	logger, logBuffer := recipeServiceNewBufferLogger()
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), logger)

	_, _ = recipeService.MatchRecipe("post my content calendar to X three times a day SECRETTOKEN")
	_, _ = recipeService.MatchRecipe("email me job alerts SECRETTOKEN")
	_, _ = recipeService.MatchRecipe("water my plants SECRETTOKEN")

	logText := logBuffer.String()
	for _, expectedMessage := range []string{"recipe matched", "recipe match ambiguous", "no recipe matched", "goal_words="} {
		if !strings.Contains(logText, expectedMessage) {
			t.Errorf("the log is missing %q:\n%s", expectedMessage, logText)
		}
	}
	if strings.Contains(strings.ToLower(logText), "secrettoken") || strings.Contains(logText, "content calendar") {
		t.Errorf("the log must never hold the goal text:\n%s", logText)
	}
}

// recipeServiceExistsFailingStore is a memory store whose FileExists always fails.
type recipeServiceExistsFailingStore struct {
	*storage.MemoryFileStore
}

// FileExists always fails.
func (recipeServiceExistsFailingStore) FileExists(string) (bool, error) {
	return false, testutil.ErrDiskFull
}

// F01 (R03, R04, E01, E03, E04): a broken RECIPE.md becomes ErrRecipeInvalid on the "front matter" field.
func TestRecipeServiceTurnsBrokenFrontMatterIntoRecipeInvalid(t *testing.T) {
	testCases := map[string]string{
		"no opening line":     "schema_version: 1\n",
		"no closing line":     "---\nschema_version: 1\nid: social/demo\n",
		"yaml does not parse": "---\nschema_version: [1\n---\nBody\n",
		"unknown key":         strings.Replace(recipeServiceValidText, "schema_version: 1\n", "schema_version: 1\nauthor: me\n", 1),
		"repeated key":        strings.Replace(recipeServiceValidText, "schema_version: 1\n", "schema_version: 1\nschema_version: 1\n", 1),
		"empty front matter":  "---\n---\nBody\n",
		"id differs":          strings.Replace(recipeServiceValidText, "id: social/demo", "id: social/other", 1),
	}
	for name, text := range testCases {
		t.Run(name, func(t *testing.T) {
			recipeService := recipeServiceOnFiles(map[string]string{"recipes/social/demo/RECIPE.md": text})

			_, listError := recipeService.ListRecipes()
			_, getError := recipeService.GetRecipe("social/demo")

			for _, err := range []error{listError, getError} {
				var invalidError *apperrors.ErrRecipeInvalid
				if !errors.As(err, &invalidError) {
					t.Fatalf("expected ErrRecipeInvalid, got %v", err)
				}
				if invalidError.Field != "front matter" || !strings.Contains(invalidError.Path, "social/demo") || invalidError.Reason == "" {
					t.Errorf("unexpected error fields: %+v", invalidError)
				}
				if apperrors.ExitCodeFor(err) != apperrors.ExitCodeInternalError {
					t.Errorf("expected exit code 1, got %d", apperrors.ExitCodeFor(err))
				}
			}
		})
	}
}

// F03: library and lock-existence failures are reported, never swallowed.
func TestRecipeServiceReportsLibraryAndLockExistenceFailures(t *testing.T) {
	failingFake := &recipeServiceFakeRepository{listError: testutil.ErrDiskFull}
	lockRepository := repositories.NewLockRepository(storage.NewMemoryFileStore())

	matched, matchError := NewRecipeService(failingFake, lockRepository, testutil.DiscardLogger()).MatchRecipe("send emails")

	var loadingRecipesError *apperrors.ErrLoadingRecipes
	if matched != nil || !errors.As(matchError, &loadingRecipesError) {
		t.Errorf("expected ErrLoadingRecipes, got %v and %v", matched, matchError)
	}

	existsStore := recipeServiceExistsFailingStore{MemoryFileStore: storage.NewMemoryFileStore()}
	pinError := recipeServiceOnEmbedded(existsStore, testutil.DiscardLogger()).PinRecipe("social/x-posting", "v1.0.0")

	var loadingLockError *apperrors.ErrLoadingLock
	if !errors.As(pinError, &loadingLockError) || !errors.Is(pinError, testutil.ErrDiskFull) {
		t.Errorf("expected ErrLoadingLock with its cause, got %v", pinError)
	}
	if containsWordRun([]string{"a"}, nil) {
		t.Errorf("an empty run never matches")
	}
}
