package intakecommands_test

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"

	intakecommands "harness_cli/internal/cli/intakecommands"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/dtos/intakedtos"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// recipesCommandNewService builds a real recipe service over the embedded recipes and a memory project store.
func recipesCommandNewService() types.RecipeService {
	recipeRepository := intakerepositories.NewRecipeRepository(assets.RecipeFiles, assets.RecipeLibraryDirectory)
	lockRepository := sharedrepositories.NewLockRepository(storage.NewMemoryFileStore())
	return intake.NewRecipeService(recipeRepository, lockRepository, testutil.DiscardLogger())
}

// recipesCommandNewEmptyService builds a recipe service over a library with no recipes.
func recipesCommandNewEmptyService() types.RecipeService {
	emptyFiles := fstest.MapFS{"recipes/README.md": &fstest.MapFile{Data: []byte("nothing here")}}
	recipeRepository := intakerepositories.NewRecipeRepository(emptyFiles, "recipes")
	lockRepository := sharedrepositories.NewLockRepository(storage.NewMemoryFileStore())
	return intake.NewRecipeService(recipeRepository, lockRepository, testutil.DiscardLogger())
}

// T13 (S82 R12; S14 T25 updated): the table has a header and the ten recipes in id order.
func TestRecipesListPrintsTenRowsSortedByID(t *testing.T) {
	result := clitest.RunCommand(t, intakecommands.NewRecipesCommand(recipesCommandNewService()), "", "list")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got %d: %s", result.ExitCode, result.Stderr)
	}
	lines := strings.Split(strings.TrimRight(result.Stdout, "\n"), "\n")
	if len(lines) != 11 || strings.Fields(lines[0])[0] != "ID" || strings.Fields(lines[0])[1] != "VERSION" || strings.Fields(lines[0])[2] != "TITLE" {
		t.Fatalf("expected a header and ten rows, got:\n%s", result.Stdout)
	}
	expectedIDs := []string{
		"connectors/gmail", "connectors/google-sheets", "email/cold-outreach", "email/lead-follow-up",
		"finance/invoice-reminders", "jobs/job-search", "reporting/weekly-report", "sales/lead-enrichment",
		"social/x-posting", "support/ticket-triage",
	}
	for index, expectedID := range expectedIDs {
		if !strings.HasPrefix(lines[index+1], expectedID) {
			t.Errorf("row %d should start with %s, got %q", index, expectedID, lines[index+1])
		}
	}
}

// T14 (S82 R12, E19, E20; S14 T26 updated): --json prints ten recipes, an empty library prints an empty list,
// and show works for a new connector recipe while an uppercase id exits 2.
func TestRecipesListJSONPrintsTenRecipes(t *testing.T) {
	result := clitest.RunCommand(t, intakecommands.NewRecipesCommand(recipesCommandNewService()), "", "list", "--json")
	emptyResult := clitest.RunCommand(t, intakecommands.NewRecipesCommand(recipesCommandNewEmptyService()), "", "list", "--json")

	var listDTO intakedtos.RecipeListDTO
	if err := json.Unmarshal([]byte(result.Stdout), &listDTO); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, result.Stdout)
	}
	if len(listDTO.Recipes) != 10 || result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Errorf("expected 10 recipes and exit 0, got %d and exit %d", len(listDTO.Recipes), result.ExitCode)
	}
	if !strings.Contains(emptyResult.Stdout, `"recipes": []`) || emptyResult.ExitCode != sharederrors.ExitCodeSuccess {
		t.Errorf("an empty library must print an empty list, got %q", emptyResult.Stdout)
	}

	showResult := clitest.RunCommand(t, intakecommands.NewRecipesCommand(recipesCommandNewService()), "", "show", "connectors/gmail")
	if showResult.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("show connectors/gmail: expected success, got %d: %s", showResult.ExitCode, showResult.Stderr)
	}
	if !strings.HasPrefix(showResult.Stdout, "Recipe:       connectors/gmail@v1.0.0\n") || !strings.Contains(showResult.Stdout, "## Key verification") {
		t.Errorf("unexpected show output:\n%s", showResult.Stdout)
	}
	upperResult := clitest.RunCommand(t, intakecommands.NewRecipesCommand(recipesCommandNewService()), "", "show", "Connectors/Gmail")
	if upperResult.ExitCode != sharederrors.ExitCodeInvalidInput || !strings.Contains(upperResult.Stderr, "recipe id") {
		t.Errorf("an uppercase id must exit 2 for recipe id, got %d and %q", upperResult.ExitCode, upperResult.Stderr)
	}
}

// T27 (R19): show prints the header line, the slot line as in the spec, and the body.
func TestRecipesShowPrintsTheFullRecipe(t *testing.T) {
	result := clitest.RunCommand(t, intakecommands.NewRecipesCommand(recipesCommandNewService()), "", "show", "social/x-posting")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got %d: %s", result.ExitCode, result.Stderr)
	}
	if !strings.HasPrefix(result.Stdout, "Recipe:       social/x-posting@v1.0.0\n") {
		t.Errorf("unexpected first line:\n%s", result.Stdout)
	}
	slotLine := "  - account_tier (required, leverage 85): Which X API access tier does the posting account have? [free | basic | pro | not sure] default: not sure\n"
	canaryLine := "  - canary_runs (optional, leverage 75, fills canary_runs): For how many first runs should you approve each post before it runs on its own? default: 10\n"
	for _, expected := range []string{slotLine, canaryLine, "Checklist:\n", "Known limits:\n", "## Ideal workflow"} {
		if !strings.Contains(result.Stdout, expected) {
			t.Errorf("the output is missing %q", expected)
		}
	}
}

// T28 (R19): --json prints the RecipeDetailDTO.
func TestRecipesShowJSONPrintsRecipeDetailDTO(t *testing.T) {
	result := clitest.RunCommand(t, intakecommands.NewRecipesCommand(recipesCommandNewService()), "", "show", "jobs/job-search", "--json")

	var detailDTO intakedtos.RecipeDetailDTO
	if err := json.Unmarshal([]byte(result.Stdout), &detailDTO); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, result.Stdout)
	}
	if len(detailDTO.Slots) == 0 || len(detailDTO.Checklist) == 0 || len(detailDTO.KnownLimits) == 0 || len(detailDTO.ContentHash) != 64 {
		t.Errorf("detail is incomplete: %+v", detailDTO)
	}
	for _, key := range []string{`"known_limits"`, `"content_hash"`, `"intent_field"`} {
		if !strings.Contains(result.Stdout, key) {
			t.Errorf("the JSON is missing %s", key)
		}
	}
}

// T29 (R19, R09, E11): an unknown id exits 3 with the message and prints nothing on stdout.
func TestRecipesShowUnknownIDExitsNotFound(t *testing.T) {
	result := clitest.RunCommand(t, intakecommands.NewRecipesCommand(recipesCommandNewService()), "", "show", "social/unknown")

	if result.ExitCode != sharederrors.ExitCodeNotFound {
		t.Errorf("expected exit 3, got %d", result.ExitCode)
	}
	if !strings.Contains(result.Stderr, `Error: recipe "social/unknown" not found (run "forge recipes list")`) {
		t.Errorf("unexpected stderr %q", result.Stderr)
	}
	if result.Stdout != "" {
		t.Errorf("stdout must be empty, got %q", result.Stdout)
	}
}

// T30 (R19, R08, E12, E24): a bad id exits 2, and extra arguments to list are a usage error.
func TestRecipesShowBadIDExitsInvalidInput(t *testing.T) {
	longID := strings.Repeat("a", 33) + "/" + strings.Repeat("b", 32)
	for _, badID := range []string{"../etc", "Social/X", longID, ""} {
		result := clitest.RunCommand(t, intakecommands.NewRecipesCommand(recipesCommandNewService()), "", "show", badID)

		if result.ExitCode != sharederrors.ExitCodeInvalidInput || !strings.Contains(result.Stderr, "recipe id") {
			t.Errorf("id %q: expected exit 2 for recipe id, got %d and %q", badID, result.ExitCode, result.Stderr)
		}
	}

	listResult := clitest.RunCommand(t, intakecommands.NewRecipesCommand(recipesCommandNewService()), "", "list", "extra")

	if listResult.ExitCode == sharederrors.ExitCodeSuccess || listResult.Stdout != "" {
		t.Errorf("list extra must be a usage error with no stdout, got %d and %q", listResult.ExitCode, listResult.Stdout)
	}
}

// T42 (E23, E24): show with no id or two ids is a usage error with nothing on stdout; an unknown flag fails too.
func TestRecipesShowAndListRejectWrongArgumentsAndFlags(t *testing.T) {
	argumentLists := [][]string{{"show"}, {"show", "a/b", "c/d"}, {"list", "--bogus"}, {"bogus"}}
	for _, arguments := range argumentLists {
		result := clitest.RunCommand(t, intakecommands.NewRecipesCommand(recipesCommandNewService()), "", arguments...)

		if result.ExitCode == sharederrors.ExitCodeSuccess || result.Stdout != "" {
			t.Errorf("%v: expected a failure with empty stdout, got %d and %q", arguments, result.ExitCode, result.Stdout)
		}
	}
}

// T43 (E24, E40): no subcommand prints help that lists list and show; list and show need no project.
func TestRecipesWithoutSubcommandPrintsHelpAndNeedsNoProject(t *testing.T) {
	helpResult := clitest.RunCommand(t, intakecommands.NewRecipesCommand(recipesCommandNewService()), "")
	listResult := clitest.RunCommand(t, intakecommands.NewRecipesCommand(recipesCommandNewService()), "", "list")

	if helpResult.ExitCode != sharederrors.ExitCodeSuccess {
		t.Errorf("expected exit 0, got %d: %s", helpResult.ExitCode, helpResult.Stderr)
	}
	if !strings.Contains(helpResult.Stdout, "list") || !strings.Contains(helpResult.Stdout, "show") {
		t.Errorf("help should list both subcommands, got %q", helpResult.Stdout)
	}
	if listResult.ExitCode != sharederrors.ExitCodeSuccess {
		t.Errorf("list must work with no project, got %d: %s", listResult.ExitCode, listResult.Stderr)
	}
}

// F03: `forge recipes list` over a library that cannot be read exits 1 and prints nothing.
func TestRecipesListFailsWhenTheLibraryCannotBeRead(t *testing.T) {
	recipeRepository := intakerepositories.NewRecipeRepository(fstest.MapFS{}, "recipes")
	lockRepository := sharedrepositories.NewLockRepository(storage.NewMemoryFileStore())
	brokenService := intake.NewRecipeService(recipeRepository, lockRepository, testutil.DiscardLogger())

	result := clitest.RunCommand(t, intakecommands.NewRecipesCommand(brokenService), "", "list")

	if result.ExitCode != sharederrors.ExitCodeInternalError || result.Stdout != "" {
		t.Errorf("expected exit 1 and empty stdout, got %d and %q", result.ExitCode, result.Stdout)
	}
}
