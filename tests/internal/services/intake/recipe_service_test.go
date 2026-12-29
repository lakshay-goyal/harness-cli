package intake_test

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/sharedrepositories"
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
	summaries  []intakemodels.RecipeSummary
	listError  error
	callCount  int
	foundCount int
}

// ListRecipeSummaries returns the fixed answer.
func (fake *recipeServiceFakeRepository) ListRecipeSummaries() ([]intakemodels.RecipeSummary, error) {
	fake.callCount++
	return fake.summaries, fake.listError
}

// FindRecipe counts the call and finds nothing.
func (fake *recipeServiceFakeRepository) FindRecipe(string) (*intakemodels.Recipe, error) {
	fake.callCount++
	fake.foundCount++
	return nil, nil
}

// recipeServiceOnEmbedded builds a real service over the embedded recipes and the given project store.
func recipeServiceOnEmbedded(projectStore types.FileStore, logger *slog.Logger) types.RecipeService {
	recipeRepository := intakerepositories.NewRecipeRepository(assets.RecipeFiles, assets.RecipeLibraryDirectory)
	return intake.NewRecipeService(recipeRepository, sharedrepositories.NewLockRepository(projectStore), logger)
}

// recipeServiceOnFiles builds a real service over a fake file system of recipes (path to text).
func recipeServiceOnFiles(files map[string]string) types.RecipeService {
	fakeFiles := fstest.MapFS{}
	for path, content := range files {
		fakeFiles[path] = &fstest.MapFile{Data: []byte(content)}
	}
	recipeRepository := intakerepositories.NewRecipeRepository(fakeFiles, "recipes")
	lockRepository := sharedrepositories.NewLockRepository(storage.NewMemoryFileStore())
	return intake.NewRecipeService(recipeRepository, lockRepository, testutil.DiscardLogger())
}

// recipeServiceNewBufferLogger returns a logger that writes into the returned buffer.
func recipeServiceNewBufferLogger() (*slog.Logger, *bytes.Buffer) {
	var buffer bytes.Buffer
	return slog.New(slog.NewTextHandler(&buffer, nil)), &buffer
}

// recipeServiceWriteLock puts raw forge.lock bytes into the store.
func recipeServiceWriteLock(t *testing.T, fileStore types.FileStore, content string) {
	t.Helper()

	if err := fileStore.WriteFile(recipeServiceLockFileName, []byte(content)); err != nil {
		t.Fatalf("could not write forge.lock: %v", err)
	}
}

// recipeServiceReadLock returns the forge.lock text, or "" when there is no file.
func recipeServiceReadLock(t *testing.T, fileStore types.FileStore) string {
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

// T02 (S82 R01, R02, R03, R11, E13, E14; S14 T05 updated): the embedded library holds exactly the ten recipes,
// each passes every content rule, has the five body headings in order, version v1.0.0 and schema_version 1.
func TestEmbeddedRecipesPassEveryContentRule(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())
	expectedIDs := recipeExpansionAllIDs()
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
		if recipe.Version != "v1.0.0" || recipe.SchemaVersion != 1 {
			t.Errorf("%s: expected v1.0.0 and schema 1, got %s and %d", recipeID, recipe.Version, recipe.SchemaVersion)
		}
		if !strings.HasPrefix(recipe.Body, "# "+recipe.Title+"\n") {
			t.Errorf("%s: the body must start with a level-1 heading equal to the title %q", recipeID, recipe.Title)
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

			var invalidError *intakeerrors.ErrRecipeInvalid
			if !errors.As(err, &invalidError) {
				t.Fatalf("expected ErrRecipeInvalid, got %v", err)
			}
			if testCase.wantedPart != "" && invalidError.Field != testCase.wantedPart {
				t.Errorf("expected field %q, got %q", testCase.wantedPart, invalidError.Field)
			}
			if testCase.name == "slot id repeated" && !strings.Contains(invalidError.Reason, `"first_slot" is repeated`) {
				t.Errorf("expected a repeated-id reason, got %q", invalidError.Reason)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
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

	var invalidError *intakeerrors.ErrRecipeInvalid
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
	var invalidError *intakeerrors.ErrRecipeInvalid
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

	var loadingError *intakeerrors.ErrLoadingRecipes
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
	validSummary := intakemodels.RecipeSummary{ID: "social/demo", Version: "v1.0.0", Title: "T", Description: "D", Keywords: []string{"demo"}}
	duplicateFake := &recipeServiceFakeRepository{summaries: []intakemodels.RecipeSummary{validSummary, validSummary}}
	failingFake := &recipeServiceFakeRepository{listError: testutil.ErrDiskFull}

	_, duplicateError := intake.NewRecipeService(duplicateFake, sharedrepositories.NewLockRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger()).ListRecipes()
	_, loadError := intake.NewRecipeService(failingFake, sharedrepositories.NewLockRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger()).ListRecipes()

	var invalidError *intakeerrors.ErrRecipeInvalid
	if !errors.As(duplicateError, &invalidError) || invalidError.Field != "id" || !strings.Contains(invalidError.Reason, "is used by two recipes") {
		t.Errorf("expected ErrRecipeInvalid for id, got %v", duplicateError)
	}
	var loadingError *intakeerrors.ErrLoadingRecipes
	if !errors.As(loadError, &loadingError) {
		t.Fatalf("expected ErrLoadingRecipes, got %v", loadError)
	}
	if !errors.Is(loadError, testutil.ErrDiskFull) {
		t.Errorf("the cause should be kept")
	}
	if sharederrors.ExitCodeFor(loadError) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1")
	}
}

// T12 (S82 R01; S14 T08 updated): ten summaries, sorted by id.
func TestListRecipesReturnsTenSummariesWithoutBodies(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())

	summaries, err := recipeService.ListRecipes()

	if err != nil || len(summaries) != 10 {
		t.Fatalf("expected 10 summaries, got %d and %v", len(summaries), err)
	}
	for index := 1; index < len(summaries); index++ {
		if summaries[index-1].ID >= summaries[index].ID {
			t.Errorf("summaries are not sorted by id: %v", summaries)
		}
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
		recipeService := intake.NewRecipeService(fakeRepository, sharedrepositories.NewLockRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())

		_, err := recipeService.GetRecipe(badID)

		var invalidError *sharederrors.ErrInvalidInput
		if !errors.As(err, &invalidError) || invalidError.Field != "recipe id" {
			t.Errorf("id %q: expected ErrInvalidInput for recipe id, got %v", badID, err)
		}
		if fakeRepository.callCount != 0 {
			t.Errorf("id %q: the repository must not be called", badID)
		}
	}

	_, notFoundError := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger()).GetRecipe("social/unknown")

	var notFound *intakeerrors.ErrRecipeNotFound
	if !errors.As(notFoundError, &notFound) || sharederrors.ExitCodeFor(notFoundError) != sharederrors.ExitCodeNotFound {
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

// Feature 013 (live run): a thing the person refuses is no wish for it. "No email" once started the email recipe, which
// asked how the leads agreed to be contacted.
func TestMatchRecipeIgnoresWhatThePersonDoesNotWant(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())
	testCases := map[string]string{
		"save the top 5 Hacker News stories to out/report.md. No email, no accounts": "",
		"save the top 5 stories to a file, do not send any emails":                   "",
		"save the top 5 stories to a file without an email":                          "",
		"send follow-up emails to leads with no answer after 3 days":                 "email/lead-follow-up",
		"save the top 5 stories to a file, no emails or tweets":                      "",
		// A refusal under a condition is a wish for the thing.
		"Answer new customer questions. Never send an email without my approval":               "email/lead-follow-up",
		"Every Friday make the numbers for my team. Don't send the report without my approval": "reporting/weekly-report",
		"Every day find new openings for me but do not apply without my yes":                   "jobs/job-search",
	}
	for goal, expectedID := range testCases {
		matched, err := recipeService.MatchRecipe(goal)

		matchedID := ""
		if matched != nil {
			matchedID = matched.ID
		}
		if err != nil || matchedID != expectedID {
			t.Errorf("goal %q: expected recipe %q, got %q and %v", goal, expectedID, matchedID, err)
		}
	}
}

// Feature 013: an email the person wants under a condition or within a limit still chooses the email recipe.
func TestMatchRecipeKeepsAThingThatIsOnlyLimited(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())
	limits := []string{
		"Never send an email I have not approved",
		"Never send an email that I haven't approved",
		"Never send an email, unless I approve it",
		"Do not send an email, not even a short one, without my approval",
		"Never send an email to a customer of example.com without my approval",
		"Don't send any email till I say yes",
		"Don't send emails automatically, show me a draft first",
		"Never send an email on its own, I approve each one",
		"No emails longer than 100 words",
		"Do not send emails on weekends",
		"Don't send emails to people who already replied",
	}
	for _, limit := range limits {
		requireMatchedRecipe(t, recipeService, "Answer new customer questions. "+limit, "email/lead-follow-up")
	}
	// Work the person no longer wants to do by hand is the work they want automated.
	requireMatchedRecipe(t, recipeService, "I don't want to send follow-up emails to my leads by hand any more", "email/lead-follow-up")
	requireMatchedRecipe(t, recipeService, "I don't want to email customers manually any more, do it for me", "email/lead-follow-up")
	requireMatchedRecipe(t, recipeService, "I don't want to tweet by hand every day", "social/x-posting")
	requireMatchedRecipe(t, recipeService, "I don't want to send the report myself every Friday", "reporting/weekly-report")
}

// Feature 013: the usual ways to refuse an email, a tweet or Gmail choose no recipe for them.
func TestMatchRecipeDropsAThingThatIsRefused(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())
	refusals := []string{
		"I don't want an email", "I do not want any emails", "I don't need emails", "Do not send me an email",
		"Don't send me emails", "No need to email me", "Send it as a file, not by email", "Don't e-mail me",
		"Save it without email and without Slack", "No email and without any account",
		"Don't email me when it is done", "No email when it is done", "No email if possible",
		"No email, Slack or Twitter", "Don't use email, Slack or Twitter", "No emails and tweets", "No email or a tweet",
		"Don't use my Gmail", "Don't send it to my Gmail",
		"No email, and never change the file without my approval",
		"No email\nAsk me before you change the file",
		"No email, just a draft in a file", "Don't email me, just save a draft",
		"Save it as a file, not an email", "No more emails", "I don't want emails any more",
		"No emails and tweets. Ask me before you change the file",
	}
	for _, refusal := range refusals {
		requireMatchedRecipe(t, recipeService, "Every day save the top 5 stories to a file. "+refusal, "")
	}
}

// Feature 013: a refusal ends at its line, and what follows an "and" can be a wish.
func TestWithoutRefusedThingsKeepsTheWishesAroundARefusal(t *testing.T) {
	testCases := map[string]string{
		"Login: no\nEmail: yes":                "email",
		"No email and tweet the top story":     "tweet",
		"No email, save the top story as text": "save",
		"Don't forget to email me":             "email",
	}
	for text, wantedWord := range testCases {
		words := intake.SplitIntoWords(intake.WithoutRefusedThings(text))
		if !slices.Contains(words, wantedWord) {
			t.Errorf("text %q: words = %v, want %q kept", text, words, wantedWord)
		}
	}
}

// requireMatchedRecipe checks which recipe a goal chooses; "" means none.
func requireMatchedRecipe(t *testing.T, recipeService types.RecipeService, goal string, expectedID string) {
	t.Helper()
	matched, err := recipeService.MatchRecipe(goal)
	matchedID := ""
	if matched != nil {
		matchedID = matched.ID
	}
	if err != nil || matchedID != expectedID {
		t.Errorf("goal %q: expected recipe %q, got %q and %v", goal, expectedID, matchedID, err)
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
		words := intake.SplitIntoWords(text)
		if len(words) != len(expectedWords) || (len(words) > 0 && !reflect.DeepEqual(words, expectedWords)) {
			t.Errorf("splitIntoWords(%q) = %v, want %v", text, words, expectedWords)
		}
	}
	goalWords := intake.SplitIntoWords("please follow, up on my 3x posts")
	if !intake.ContainsWordRun(goalWords, []string{"follow", "up"}) {
		t.Errorf("a run split by a comma in the goal is still contiguous")
	}
	if intake.ContainsWordRun(goalWords, []string{"up", "follow"}) || intake.ContainsWordRun(goalWords, []string{"x"}) || intake.ContainsWordRun(goalWords, []string{"follow", "on"}) {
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

		var invalidError *sharederrors.ErrInvalidInput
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
	if strings.Index(text, "email/") >= strings.Index(text, "jobs/") || strings.Index(text, "jobs/") >= strings.Index(text, "social/") {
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

			var conflictError *intakeerrors.ErrRecipeLockConflict
			if !errors.As(err, &conflictError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeConflict {
				t.Errorf("expected ErrRecipeLockConflict exit 4, got %v", err)
			}
			if name == "other version" && err.Error() != `forge.lock already pins "social/x-posting" at v0.9.0; refusing to change it to v1.0.0` {
				t.Errorf("unexpected conflict message: %v", err)
			}
			if recipeServiceReadLock(t, fileStore) != lockText {
				t.Errorf("the lock must stay unchanged")
			}
			guardError := recipeServiceOnEmbedded(fileStore, testutil.DiscardLogger()).GuardRecipeCanBePinned("social/x-posting", "v1.0.0")
			if !errors.As(guardError, &conflictError) || guardError.Error() != err.Error() {
				t.Errorf("the check before a pin gave %v, want the same conflict", guardError)
			}
		})
	}
}

// SE-3 (feature 013): the check before a pin accepts a recipe that is not pinned yet and writes no forge.lock.
func TestGuardRecipeCanBePinnedWritesNothing(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()

	err := recipeServiceOnEmbedded(fileStore, testutil.DiscardLogger()).GuardRecipeCanBePinned("social/x-posting", "v1.0.0")

	files, listError := fileStore.ListFiles(".")
	if err != nil || listError != nil || len(files) != 0 {
		t.Errorf("err = %v, files = %v (%v), want no error and no file", err, files, listError)
	}
}

// T19 (R16, E20, E35): badly shaped versions are invalid input; a well formed other version is not found.
func TestPinRecipeRejectsBadAndUnknownVersions(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())
	for _, badVersion := range []string{"1.0", "v1", "", "V1.0.0", "v1.0.0-rc1", "v1.0.0+build", " v1.0.0", "v1.0.0\n"} {
		err := recipeService.PinRecipe("social/x-posting", badVersion)

		var invalidError *sharederrors.ErrInvalidInput
		if !errors.As(err, &invalidError) || invalidError.Field != "recipe version" {
			t.Errorf("version %q: expected ErrInvalidInput for recipe version, got %v", badVersion, err)
		}
	}

	for _, otherVersion := range []string{"v2.0.0", "v01.0.0"} {
		err := recipeService.PinRecipe("social/x-posting", otherVersion)

		var versionError *intakeerrors.ErrRecipeVersionNotFound
		if !errors.As(err, &versionError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound {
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

		var invalidError *intakeerrors.ErrLockInvalid
		if !errors.As(err, &invalidError) || recipeServiceReadLock(t, fileStore) != lockText {
			t.Errorf("%s: expected ErrLockInvalid and an unchanged file, got %v", name, err)
		}
	}
	for name, lockText := range loadingTexts {
		fileStore := storage.NewMemoryFileStore()
		recipeServiceWriteLock(t, fileStore, lockText)

		err := recipeServiceOnEmbedded(fileStore, testutil.DiscardLogger()).PinRecipe("social/x-posting", "v1.0.0")

		var loadingError *intakeerrors.ErrLoadingLock
		if !errors.As(err, &loadingError) || recipeServiceReadLock(t, fileStore) != lockText {
			t.Errorf("%s: expected ErrLoadingLock and an unchanged file, got %v", name, err)
		}
	}
	unreadableStore := recipeServiceReadFailingStore{MemoryFileStore: storage.NewMemoryFileStore()}
	unreadableError := recipeServiceOnEmbedded(unreadableStore, testutil.DiscardLogger()).PinRecipe("social/x-posting", "v1.0.0")
	var loadingError *intakeerrors.ErrLoadingLock
	if !errors.As(unreadableError, &loadingError) || !errors.Is(unreadableError, testutil.ErrDiskFull) {
		t.Errorf("an unreadable lock should be ErrLoadingLock with its cause, got %v", unreadableError)
	}
}

// T21 (R17, E22, E38): a failed write is ErrSavingLock with its cause, logged, and an old lock stays.
func TestPinRecipeReturnsSavingErrorWhenStorageFails(t *testing.T) {
	logger, logBuffer := recipeServiceNewBufferLogger()

	err := recipeServiceOnEmbedded(testutil.FailingFileStore{}, logger).PinRecipe("social/x-posting", "v1.0.0")

	var savingError *intakeerrors.ErrSavingLock
	if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected ErrSavingLock with its cause, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || !strings.Contains(logBuffer.String(), "level=ERROR") {
		t.Errorf("expected exit 1 and an error log, got %d and %q", sharederrors.ExitCodeFor(err), logBuffer.String())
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

	var notFound *intakeerrors.ErrRecipeNotFound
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
	var invalidError *sharederrors.ErrInvalidInput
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
				var invalidError *intakeerrors.ErrRecipeInvalid
				if !errors.As(err, &invalidError) {
					t.Fatalf("expected ErrRecipeInvalid, got %v", err)
				}
				if invalidError.Field != "front matter" || !strings.Contains(invalidError.Path, "social/demo") || invalidError.Reason == "" {
					t.Errorf("unexpected error fields: %+v", invalidError)
				}
				if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
					t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
				}
			}
		})
	}
}

// F03: library and lock-existence failures are reported, never swallowed.
func TestRecipeServiceReportsLibraryAndLockExistenceFailures(t *testing.T) {
	failingFake := &recipeServiceFakeRepository{listError: testutil.ErrDiskFull}
	lockRepository := sharedrepositories.NewLockRepository(storage.NewMemoryFileStore())

	matched, matchError := intake.NewRecipeService(failingFake, lockRepository, testutil.DiscardLogger()).MatchRecipe("send emails")

	var loadingRecipesError *intakeerrors.ErrLoadingRecipes
	if matched != nil || !errors.As(matchError, &loadingRecipesError) {
		t.Errorf("expected ErrLoadingRecipes, got %v and %v", matched, matchError)
	}

	existsStore := recipeServiceExistsFailingStore{MemoryFileStore: storage.NewMemoryFileStore()}
	pinError := recipeServiceOnEmbedded(existsStore, testutil.DiscardLogger()).PinRecipe("social/x-posting", "v1.0.0")

	var loadingLockError *intakeerrors.ErrLoadingLock
	if !errors.As(pinError, &loadingLockError) || !errors.Is(pinError, testutil.ErrDiskFull) {
		t.Errorf("expected ErrLoadingLock with its cause, got %v", pinError)
	}
	if intake.ContainsWordRun([]string{"a"}, nil) {
		t.Errorf("an empty run never matches")
	}
}

// recipeExpansionAllIDs lists the ten recipe ids of the library in id order.
func recipeExpansionAllIDs() []string {
	return []string{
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
}

// recipeExpansionNewIDs lists the seven recipes S82 adds.
func recipeExpansionNewIDs() []string {
	return []string{
		"sales/lead-enrichment",
		"finance/invoice-reminders",
		"reporting/weekly-report",
		"support/ticket-triage",
		"email/cold-outreach",
		"connectors/gmail",
		"connectors/google-sheets",
	}
}

// recipeExpansionLoad loads one embedded recipe through the real service or stops the test.
func recipeExpansionLoad(t *testing.T, recipeID string) *intakemodels.Recipe {
	t.Helper()

	recipe, err := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger()).GetRecipe(recipeID)
	if err != nil {
		t.Fatalf("could not load %s: %v", recipeID, err)
	}
	return recipe
}

// recipeExpansionFrontMatterKeys returns the top-level keys of a recipe's front matter, in file order.
func recipeExpansionFrontMatterKeys(t *testing.T, recipeID string) []string {
	t.Helper()

	fileBytes, err := fs.ReadFile(assets.RecipeFiles, assets.RecipeLibraryDirectory+"/"+recipeID+"/RECIPE.md")
	if err != nil {
		t.Fatalf("could not read %s: %v", recipeID, err)
	}
	keys := []string{}
	dashLines := 0
	for _, line := range strings.Split(string(fileBytes), "\n") {
		if strings.TrimSpace(line) == "---" {
			dashLines++
			continue
		}
		if dashLines != 1 || strings.HasPrefix(line, " ") || !strings.Contains(line, ":") {
			continue
		}
		keys = append(keys, strings.SplitN(line, ":", 2)[0])
	}
	return keys
}

// recipeExpansionFailAfterStore is a memory store whose writes fail once allowedWrites have been made.
type recipeExpansionFailAfterStore struct {
	*storage.MemoryFileStore
	allowedWrites int
	writeCount    int
}

// WriteFile saves the data until the allowed number of writes is used up, then fails.
func (store *recipeExpansionFailAfterStore) WriteFile(relativePath string, data []byte) error {
	if store.writeCount >= store.allowedWrites {
		return testutil.ErrDiskFull
	}
	store.writeCount++
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// T03 (S82 R02): each new recipe has the title, keywords, slot ids and entry counts of the spec.
func TestNewRecipesHaveTheFrontMatterOfTheSpec(t *testing.T) {
	testCases := []struct {
		id             string
		title          string
		keywords       []string
		slotIDs        []string
		checklistCount int
		limitsCount    int
	}{
		{"sales/lead-enrichment", "Enrich leads with company and contact data",
			[]string{"enrich", "enriching", "enrichment", "lead enrichment", "enrich leads", "company data", "contact data", "lead data"},
			[]string{"enrichment_source", "lead_store", "fields_to_add", "overwrite_rule", "people_in_leads", "lookup_again_after"}, 8, 3},
		{"finance/invoice-reminders", "Invoice payment reminders",
			[]string{"invoice", "invoices", "invoicing", "invoice reminder", "invoice reminders", "payment reminder", "payment reminders", "overdue invoice", "overdue invoices", "unpaid invoice", "unpaid invoices"},
			[]string{"invoice_source", "paid_signal", "sending_mailbox", "reminder_schedule", "never_remind", "reminder_tone"}, 8, 3},
		{"reporting/weekly-report", "Scheduled report from your data",
			[]string{"report", "reports", "reporting", "weekly report", "weekly reports", "monthly report", "monthly reports", "summary report", "status report"},
			[]string{"data_sources", "report_metrics", "report_audience", "delivery_channel", "missing_data_rule", "compare_with"}, 7, 3},
		{"support/ticket-triage", "Support ticket triage",
			[]string{"triage", "triaging", "ticket triage", "support ticket", "support tickets", "helpdesk", "help desk", "support inbox", "support requests", "customer support"},
			[]string{"ticket_source", "ticket_categories", "person_only_topics", "urgency_rules", "reply_mode", "unsure_rule", "reply_time_promise"}, 7, 3},
		{"email/cold-outreach", "Cold outreach emails",
			[]string{"cold outreach", "cold emails", "first email", "first touch", "prospecting", "prospect", "prospects", "outbound email"},
			[]string{"list_origin", "contact_basis", "sending_mailbox", "offer_summary", "personalisation_facts", "physical_address", "daily_send_cap"}, 8, 3},
		{"connectors/gmail", "Gmail connector notes",
			[]string{"gmail", "google mail"},
			[]string{"gmail_account", "mail_access", "credential_reference", "mail_scope", "reply_handling"}, 8, 3},
		{"connectors/google-sheets", "Google Sheets connector notes",
			[]string{"google sheets", "google sheet", "spreadsheet", "spreadsheets"},
			[]string{"sheet_location", "sheet_columns", "sheet_access", "status_column", "shared_editing"}, 8, 3},
	}
	for _, testCase := range testCases {
		t.Run(testCase.id, func(t *testing.T) {
			recipe := recipeExpansionLoad(t, testCase.id)

			if recipe.Title != testCase.title {
				t.Errorf("title: expected %q, got %q", testCase.title, recipe.Title)
			}
			if !reflect.DeepEqual(recipe.Keywords, testCase.keywords) {
				t.Errorf("keywords: expected %v, got %v", testCase.keywords, recipe.Keywords)
			}
			expectedKeyOrder := []string{"schema_version", "id", "version", "title", "description", "keywords", "trigger", "source", "output", "processing", "framework", "slots", "checklist", "known_limits"}
			actualKeyOrder := recipeExpansionFrontMatterKeys(t, testCase.id)
			if !reflect.DeepEqual(actualKeyOrder, expectedKeyOrder) {
				t.Errorf("front matter keys: expected %v, got %v", expectedKeyOrder, actualKeyOrder)
			}
			slotIDs := []string{}
			for _, slot := range recipe.Slots {
				slotIDs = append(slotIDs, slot.ID)
			}
			if !reflect.DeepEqual(slotIDs, testCase.slotIDs) {
				t.Errorf("slot ids: expected %v, got %v", testCase.slotIDs, slotIDs)
			}
			if len(recipe.Checklist) != testCase.checklistCount || len(recipe.KnownLimits) != testCase.limitsCount {
				t.Errorf("expected %d checklist and %d known_limits entries, got %d and %d", testCase.checklistCount, testCase.limitsCount, len(recipe.Checklist), len(recipe.KnownLimits))
			}
		})
	}
}

// T03b (S82 M-E18): the shared_editing options of the sheet recipe stay the strings yes, no and not sure, with default "not sure".
func TestNewRecipeSlotOptionsStayStrings(t *testing.T) {
	sheetRecipe := recipeExpansionLoad(t, "connectors/google-sheets")
	foundSharedEditing := false
	for _, slot := range sheetRecipe.Slots {
		if slot.ID != "shared_editing" {
			continue
		}
		foundSharedEditing = true
		if !reflect.DeepEqual(slot.Options, []string{"yes", "no", "not sure"}) || slot.Default != "not sure" {
			t.Errorf("shared_editing: unexpected options %v default %q", slot.Options, slot.Default)
		}
	}
	if !foundSharedEditing {
		t.Errorf("connectors/google-sheets has no shared_editing slot")
	}
}

// T04 (S82 R04, E15, M-E19, M-E21, M-E22): new slots never reuse a base slot id, have leverage 0-89, an empty intent_field and at least four per recipe.
func TestRecipeSlotsNeverReuseABaseSlotID(t *testing.T) {
	baseSlotIDs := map[string]bool{
		"autonomy": true, "irreversible_actions": true, "accounts": true, "goal": true, "schedule": true,
		"outputs": true, "inputs": true, "budget": true, "owner_timezone": true, "failure_notify": true, "constraints": true,
	}
	for _, recipeID := range recipeExpansionNewIDs() {
		recipe := recipeExpansionLoad(t, recipeID)
		if len(recipe.Slots) < 4 {
			t.Errorf("%s: expected at least four slots, got %d", recipeID, len(recipe.Slots))
		}
		for _, slot := range recipe.Slots {
			if baseSlotIDs[slot.ID] {
				t.Errorf("%s: slot id %s is a base slot id", recipeID, slot.ID)
			}
			if slot.Leverage < 0 || slot.Leverage > 89 {
				t.Errorf("%s: slot %s has leverage %d outside 0-89", recipeID, slot.ID, slot.Leverage)
			}
			if slot.IntentField != "" {
				t.Errorf("%s: slot %s has intent_field %q, expected empty", recipeID, slot.ID, slot.IntentField)
			}
		}
	}
}

// recipeExpansionMinimumKeywordCount is a sanity floor: the ten recipes together hold well over sixty distinct keywords.
const recipeExpansionMinimumKeywordCount = 60

// recipeExpansionTextsWithoutAllowedDigits returns the text parts that R05 scans, with RFC 8058, L0-L3 and SC1-SC9 removed.
func recipeExpansionTextsWithoutAllowedDigits(recipe *intakemodels.Recipe) []string {
	texts := []string{recipe.Description, recipe.Body}
	texts = append(texts, recipe.Checklist...)
	texts = append(texts, recipe.KnownLimits...)
	allowedForms := regexp.MustCompile(`RFC 8058|\bL[0-3]\b|\bSC[1-9]\b`)
	cleanedTexts := []string{}
	for _, text := range texts {
		cleanedTexts = append(cleanedTexts, allowedForms.ReplaceAllString(text, ""))
	}
	return cleanedTexts
}

// T05 (S82 R05, E16, M-E24, M-E26): the seven new recipes hold no digit outside the allowed forms,
// and a recipe that speaks of limits, quotas, rules or tiers says to re-verify or re-check them.
func TestNewRecipesStateNoPlatformNumbers(t *testing.T) {
	digitPattern := regexp.MustCompile(`[0-9]`)
	for _, recipeID := range recipeExpansionNewIDs() {
		recipe := recipeExpansionLoad(t, recipeID)
		for _, text := range recipeExpansionTextsWithoutAllowedDigits(recipe) {
			if digitPattern.MatchString(text) {
				t.Errorf("%s: a digit was found in %q", recipeID, text)
			}
		}
		checklistAndLimits := []string{}
		checklistAndLimits = append(checklistAndLimits, recipe.Checklist...)
		checklistAndLimits = append(checklistAndLimits, recipe.KnownLimits...)
		checkedText := strings.ToLower(strings.Join(checklistAndLimits, "\n"))
		allText := strings.ToLower(recipe.Description + "\n" + recipe.Body + "\n" + checkedText)
		namesAPlatformRule := false
		for _, word := range []string{"limit", "quota", "rule", "tier"} {
			if strings.Contains(allText, word) {
				namesAPlatformRule = true
			}
		}
		if namesAPlatformRule && !strings.Contains(checkedText, "re-verif") && !strings.Contains(checkedText, "re-check") {
			t.Errorf("%s: names limits or rules but never says re-verify or re-check in checklist or known_limits", recipeID)
		}
	}
}

// T06 (S82 R06, E18, M-E27): every <library domain>/<name> token in a body or checklist is an existing recipe id.
func TestRecipeTextOnlyNamesRecipeIDsThatExist(t *testing.T) {
	existingIDs := map[string]bool{}
	for _, recipeID := range recipeExpansionAllIDs() {
		existingIDs[recipeID] = true
	}
	libraryDomains := map[string]bool{"connectors": true, "email": true, "finance": true, "jobs": true, "reporting": true, "sales": true, "social": true, "support": true}
	tokenPattern := regexp.MustCompile(`[a-z0-9-]+/[a-z0-9-]+`)
	for _, recipeID := range recipeExpansionAllIDs() {
		recipe := recipeExpansionLoad(t, recipeID)
		text := recipe.Body + "\n" + strings.Join(recipe.Checklist, "\n")
		for _, token := range tokenPattern.FindAllString(text, -1) {
			domain := strings.Split(token, "/")[0]
			if libraryDomains[domain] && !existingIDs[token] {
				t.Errorf("%s: names %q, which is not a recipe id", recipeID, token)
			}
		}
	}
	coldOutreach := recipeExpansionLoad(t, "email/cold-outreach")
	if !strings.Contains(coldOutreach.Body, "email/lead-follow-up") {
		t.Errorf("email/cold-outreach must name email/lead-follow-up")
	}
}

// T07 (S82 R07, M-E06, E17): no normalized keyword belongs to two of the ten recipes, and none repeats inside a recipe.
func TestNoKeywordIsSharedByTwoRecipes(t *testing.T) {
	ownerOfKeyword := map[string]string{}
	for _, recipeID := range recipeExpansionAllIDs() {
		recipe := recipeExpansionLoad(t, recipeID)
		for _, keyword := range recipe.Keywords {
			normalizedKeyword := strings.Join(intake.SplitIntoWords(keyword), " ")
			owner, taken := ownerOfKeyword[normalizedKeyword]
			if taken {
				t.Errorf("keyword %q is in both %s and %s", normalizedKeyword, owner, recipeID)
			}
			ownerOfKeyword[normalizedKeyword] = recipeID
		}
	}
	if len(ownerOfKeyword) < recipeExpansionMinimumKeywordCount {
		t.Errorf("expected the ten recipes to hold many keywords, got only %d", len(ownerOfKeyword))
	}
}

// T08 (S82 R08, E01, E02, E12): each recipe matches its own sample request; a tie would give nil, so a winner is a strict winner.
func TestMatchRecipeFindsEachRecipeFromItsSampleRequest(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())
	testCases := []struct {
		goal       string
		expectedID string
	}{
		{"Enrich new leads with company data from my sheet", "sales/lead-enrichment"},
		{"Remind clients about overdue invoices every week", "finance/invoice-reminders"},
		{"Send me a weekly report of new signups every Monday", "reporting/weekly-report"},
		{"Triage incoming support tickets and route them to the right team", "support/ticket-triage"},
		{"Start cold outreach to new prospects with a personalised first email", "email/cold-outreach"},
		{"Label and archive newsletters in my Gmail inbox", "connectors/gmail"},
		{"Add a row to my Google Sheet whenever a form comes in", "connectors/google-sheets"},
		{"Send follow-up emails to leads in my sheet 3 days after first contact.", "email/lead-follow-up"},
		{"Post my content calendar to X three times a day.", "social/x-posting"},
		{"Build me a job-searching agent that applies for me.", "jobs/job-search"},
		{"Send invoice reminder emails to customers", "finance/invoice-reminders"},
	}
	for _, testCase := range testCases {
		matched, err := recipeService.MatchRecipe(testCase.goal)

		if err != nil || matched == nil || matched.ID != testCase.expectedID {
			t.Errorf("goal %q: expected %s, got %v and %v", testCase.goal, testCase.expectedID, matched, err)
		}
	}
}

// T09 (S82 R09, M-E01, E03 to E09): requests that matched or did not match before give the same result with ten recipes.
func TestMatchRecipeKeepsEarlierResultsWithTenRecipes(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())
	testCases := []struct {
		goal       string
		expectedID string // "" means no match
	}{
		{"post my content calendar to X 3x a day", "social/x-posting"},
		{"Summarise the Berlin weather forecast for me every morning", ""},
		{"email me job alerts", ""},
		{"water my plants", ""},
		{"email my purchased list every day", "email/lead-follow-up"},
		{"post every day at 9am", "social/x-posting"},
		{"post to X", "social/x-posting"},
		{"Apply to remote senior backend roles that fit me, with tailored materials", "jobs/job-search"},
		{"send a cold email to my leads", "email/lead-follow-up"},
	}
	for _, testCase := range testCases {
		matched, err := recipeService.MatchRecipe(testCase.goal)

		if err != nil {
			t.Errorf("goal %q: unexpected error %v", testCase.goal, err)
			continue
		}
		if testCase.expectedID == "" && matched != nil {
			t.Errorf("goal %q: expected no match, got %s", testCase.goal, matched.ID)
		}
		if testCase.expectedID != "" && (matched == nil || matched.ID != testCase.expectedID) {
			t.Errorf("goal %q: expected %s, got %v", testCase.goal, testCase.expectedID, matched)
		}
	}

	_, blankError := recipeService.MatchRecipe("  ")
	var invalidError *sharederrors.ErrInvalidInput
	if !errors.As(blankError, &invalidError) || invalidError.Field != "goal" {
		t.Errorf("a blank goal must stay ErrInvalidInput for goal, got %v", blankError)
	}
	// Ten recipes must be loaded for this table to mean anything.
	summaries, listError := recipeService.ListRecipes()
	if listError != nil || len(summaries) != 10 {
		t.Errorf("expected ten recipes, got %d and %v", len(summaries), listError)
	}
}

// T10 (S82 R08, E10, E11): a domain recipe beats a connector recipe when it scores higher; the known limit is pinned.
func TestMatchRecipePrefersTheDomainRecipeOverAConnectorRecipe(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())
	testCases := map[string]string{
		"Weekly report from my Google Sheet":  "reporting/weekly-report",
		"Enrich new leads from Google Sheets": "connectors/google-sheets",
	}
	for goal, expectedID := range testCases {
		matched, err := recipeService.MatchRecipe(goal)

		if err != nil || matched == nil || matched.ID != expectedID {
			t.Errorf("goal %q: expected %s, got %v and %v", goal, expectedID, matched, err)
		}
	}
}

// T16 (S82 M-E02, new row): uppercase, punctuation and hyphens are normalised for the new keywords.
func TestMatchRecipeNormalisesCaseAndHyphensForNewKeywords(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())
	testCases := map[string]string{
		"GMAIL!":                        "connectors/gmail",
		"Use Google-Sheets for my data": "connectors/google-sheets",
		"WEEKLY-REPORT":                 "reporting/weekly-report",
		"e-mail":                        "",
	}
	for goal, expectedID := range testCases {
		matched, err := recipeService.MatchRecipe(goal)

		if err != nil {
			t.Errorf("goal %q: unexpected error %v", goal, err)
			continue
		}
		if expectedID == "" && matched != nil {
			t.Errorf("goal %q: expected no match, got %s", goal, matched.ID)
		}
		if expectedID != "" && (matched == nil || matched.ID != expectedID) {
			t.Errorf("goal %q: expected %s, got %v", goal, expectedID, matched)
		}
	}
}

// T11 (S82 R10, M-E32, M-E35): pinning all ten gives ten entries sorted by id with the content hashes,
// and a second pass writes nothing.
func TestPinRecipeWritesAnEntryForEveryEmbeddedRecipe(t *testing.T) {
	countingStore := &recipeServiceCountingStore{MemoryFileStore: storage.NewMemoryFileStore()}
	recipeService := recipeServiceOnEmbedded(countingStore, testutil.DiscardLogger())
	allIDs := recipeExpansionAllIDs()
	hexPattern := regexp.MustCompile(`^[0-9a-f]{64}$`)

	// Pin in reverse order so the sorting is the service's work.
	for index := len(allIDs) - 1; index >= 0; index-- {
		if err := recipeService.PinRecipe(allIDs[index], "v1.0.0"); err != nil {
			t.Fatalf("PinRecipe(%s) failed: %v", allIDs[index], err)
		}
	}

	lockText := recipeServiceReadLock(t, countingStore)
	lastPosition := -1
	for _, recipeID := range allIDs {
		position := strings.Index(lockText, "id: "+recipeID+"\n")
		if position <= lastPosition {
			t.Errorf("%s is missing or out of order in the lock:\n%s", recipeID, lockText)
		}
		lastPosition = position
		hash := recipeServiceEmbeddedHash(t, recipeID)
		if !hexPattern.MatchString(hash) || !strings.Contains(lockText, "hash: "+hash) {
			t.Errorf("%s: the lock must hold the content hash %q", recipeID, hash)
		}
	}
	if strings.Count(lockText, "version: v1.0.0") != 10 {
		t.Errorf("expected ten pinned entries, lock is:\n%s", lockText)
	}

	writesAfterFirstPass := countingStore.writeCount
	for _, recipeID := range allIDs {
		if err := recipeService.PinRecipe(recipeID, "v1.0.0"); err != nil {
			t.Fatalf("second PinRecipe(%s) failed: %v", recipeID, err)
		}
	}
	if countingStore.writeCount != writesAfterFirstPass || recipeServiceReadLock(t, countingStore) != lockText {
		t.Errorf("a second pass must not write")
	}
}

// T11b (S82 R10, M-E34): a new recipe refuses a well formed other version and a badly shaped version.
func TestPinRecipeRefusesAnotherVersionOfANewRecipe(t *testing.T) {
	recipeService := recipeServiceOnEmbedded(storage.NewMemoryFileStore(), testutil.DiscardLogger())

	otherVersionError := recipeService.PinRecipe("sales/lead-enrichment", "v1.0.1")
	var versionNotFoundError *intakeerrors.ErrRecipeVersionNotFound
	if !errors.As(otherVersionError, &versionNotFoundError) || versionNotFoundError.AvailableVersion != "v1.0.0" {
		t.Errorf("version v1.0.1 must give ErrRecipeVersionNotFound naming v1.0.0, got %v", otherVersionError)
	}
	badShapeError := recipeService.PinRecipe("sales/lead-enrichment", "1.0.0")
	var invalidVersionError *sharederrors.ErrInvalidInput
	if !errors.As(badShapeError, &invalidVersionError) || invalidVersionError.Field != "recipe version" {
		t.Errorf("version 1.0.0 must give ErrInvalidInput for recipe version, got %v", badShapeError)
	}
}

// T17 (S82 M-E33, new row): when the fifth write fails, the first four pins stay in the lock and the error is ErrSavingLock.
func TestPinRecipeKeepsEarlierPinsWhenALaterWriteFails(t *testing.T) {
	failAfterStore := &recipeExpansionFailAfterStore{MemoryFileStore: storage.NewMemoryFileStore(), allowedWrites: 4}
	recipeService := recipeServiceOnEmbedded(failAfterStore, testutil.DiscardLogger())
	allIDs := recipeExpansionAllIDs()
	var lastError error

	for _, recipeID := range allIDs[:5] {
		lastError = recipeService.PinRecipe(recipeID, "v1.0.0")
	}

	var savingError *intakeerrors.ErrSavingLock
	if !errors.As(lastError, &savingError) {
		t.Fatalf("expected ErrSavingLock on the fifth pin, got %v", lastError)
	}
	lockText := recipeServiceReadLock(t, failAfterStore.MemoryFileStore)
	for _, recipeID := range allIDs[:4] {
		if !strings.Contains(lockText, "id: "+recipeID+"\n") {
			t.Errorf("the earlier pin %s must stay in the lock:\n%s", recipeID, lockText)
		}
	}
	if strings.Contains(lockText, "id: "+allIDs[4]+"\n") {
		t.Errorf("the failed pin must not be in the lock:\n%s", lockText)
	}
}

// T18 (S82 M-E40, new row): the embedded library has exactly ten recipe files, so a stray extra recipe folder fails here.
func TestEmbeddedLibraryHoldsExactlyTenRecipeFiles(t *testing.T) {
	recipeCount := 0
	walkError := fs.WalkDir(assets.RecipeFiles, assets.RecipeLibraryDirectory, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && entry.Name() == "RECIPE.md" {
			recipeCount++
		}
		return nil
	})

	if walkError != nil || recipeCount != 10 {
		t.Errorf("expected ten RECIPE.md files, got %d and %v", recipeCount, walkError)
	}
}
