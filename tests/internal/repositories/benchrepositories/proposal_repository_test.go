package benchrepositories_test

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	benchrepositories "harness_cli/internal/repositories/benchrepositories"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// proposalRepositoryTestBaseHash and proposalRepositoryTestSignature are the example hashes of spec S60 §4.5.
const (
	proposalRepositoryTestBaseHash  = "9b1f0c4e2d7a8b3c5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d"
	proposalRepositoryTestSignature = "5d41402abc4b2a76b9719d911017c5925d41402abc4b2a76b9719d911017c592"
	proposalRepositoryTestPath      = "proposals/recipes/social/x-posting/v1.1.0.md"
)

// proposalRepositoryExpectedFile is the exact file of spec S60 §4.5.
const proposalRepositoryExpectedFile = "---\n" +
	"schema_version: 1\n" +
	"id: social/x-posting/v1.1.0\n" +
	"recipe_id: social/x-posting\n" +
	"base_version: v1.0.0\n" +
	"base_hash: " + proposalRepositoryTestBaseHash + "\n" +
	"target_version: v1.1.0\n" +
	"status: pending\n" +
	"created_at: 2026-11-28T09:00:00Z\n" +
	"additions:\n" +
	"  - signature: " + proposalRepositoryTestSignature + "\n" +
	"    target: known_limits\n" +
	"    text: The X API free tier allows 17 posts per 24 hours per user.\n" +
	"    level: must\n" +
	"    facet: platform\n" +
	"    run_count: 3\n" +
	"    projects:\n" +
	"      - /work/x-poster-a\n" +
	"      - /work/x-poster-b\n" +
	"      - /work/x-poster-c\n" +
	"    source_urls:\n" +
	"      - https://docs.x.com/x-api/fundamentals/rate-limits\n" +
	"---\n" +
	"# Recipe update proposal: social/x-posting v1.0.0 to v1.1.0\n" +
	"\n" +
	"Status: pending. Review it with `forge recipes promote`. Forge reads only the front matter above; editing this text changes nothing.\n" +
	"\n" +
	"## Diff\n" +
	"```diff\n" +
	" known_limits:\n" +
	"+  - The X API free tier allows 17 posts per 24 hours per user.\n" +
	"```\n" +
	"\n" +
	"## Evidence\n" +
	"- The X API free tier allows 17 posts per 24 hours per user. (must, platform) seen in 3 projects; sources: https://docs.x.com/x-api/fundamentals/rate-limits\n"

// proposalRepositoryTestProposal returns the proposal of the §4.5 example.
func proposalRepositoryTestProposal() benchmodels.RecipeProposal {
	return benchmodels.RecipeProposal{
		SchemaVersion: benchmodels.CurrentRecipeProposalSchemaVersion,
		ID:            "social/x-posting/v1.1.0",
		RecipeID:      "social/x-posting",
		BaseVersion:   "v1.0.0",
		BaseHash:      proposalRepositoryTestBaseHash,
		TargetVersion: "v1.1.0",
		Status:        benchmodels.ProposalStatusPending,
		CreatedAt:     testutil.FixedTime,
		Additions: []benchmodels.ProposedAddition{{
			Signature:  proposalRepositoryTestSignature,
			Target:     benchmodels.ProposalTargetKnownLimits,
			Text:       "The X API free tier allows 17 posts per 24 hours per user.",
			Level:      "must",
			Facet:      "platform",
			RunCount:   3,
			Projects:   []string{"/work/x-poster-a", "/work/x-poster-b", "/work/x-poster-c"},
			SourceURLs: []string{"https://docs.x.com/x-api/fundamentals/rate-limits"},
		}},
	}
}

// proposalRepositoryTestProposalWithVersion returns the example proposal for another target version.
func proposalRepositoryTestProposalWithVersion(targetVersion string) benchmodels.RecipeProposal {
	proposal := proposalRepositoryTestProposal()
	proposal.TargetVersion = targetVersion
	proposal.ID = "social/x-posting/" + targetVersion
	return proposal
}

// T06 (R22, D05): the saved file equals the §4.5 example bytes; listing returns the same proposal.
func TestSaveAndListRecipeProposalsRoundTrip(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := benchrepositories.NewProposalRepository(fileStore)
	proposal := proposalRepositoryTestProposal()

	if err := repository.SaveRecipeProposal(&proposal); err != nil {
		t.Fatalf("SaveRecipeProposal failed: %v", err)
	}

	saved, err := fileStore.ReadFile(proposalRepositoryTestPath)
	if err != nil {
		t.Fatalf("the proposal file is missing: %v", err)
	}
	if string(saved) != proposalRepositoryExpectedFile {
		t.Errorf("file differs from the §4.5 example.\nwant:\n%s\ngot:\n%s", proposalRepositoryExpectedFile, saved)
	}
	listed, err := repository.ListRecipeProposals("social/x-posting")
	if err != nil || len(listed) != 1 {
		t.Fatalf("expected one listed proposal, got %v and %v", listed, err)
	}
	if listed[0].ID != proposal.ID || listed[0].Status != proposal.Status || !listed[0].CreatedAt.Equal(proposal.CreatedAt) ||
		len(listed[0].Additions) != 1 || listed[0].Additions[0].Text != proposal.Additions[0].Text || listed[0].Additions[0].RunCount != 3 ||
		len(listed[0].Additions[0].Projects) != 3 || listed[0].DecidedAt != nil {
		t.Errorf("listed proposal differs: %+v", listed[0])
	}
	expectedLocation := fileStore.RootDirectory() + "/" + proposalRepositoryTestPath
	if !strings.HasSuffix(repository.ProposalLocation(proposal.ID), proposalRepositoryTestPath) || !strings.HasPrefix(repository.ProposalLocation(proposal.ID), fileStore.RootDirectory()) {
		t.Errorf("expected a location like %s, got %s", expectedLocation, repository.ProposalLocation(proposal.ID))
	}
	if !strings.HasSuffix(repository.ApprovedRecipeLocation(proposal.ID), "proposals/recipes/social/x-posting/v1.1.0/RECIPE.md") {
		t.Errorf("unexpected approved recipe location %s", repository.ApprovedRecipeLocation(proposal.ID))
	}
}

// T61 (E41): proposals are listed by target version as integers, so v1.10.0 comes after v1.9.0.
func TestListRecipeProposalsSortsByVersionAsIntegers(t *testing.T) {
	repository := benchrepositories.NewProposalRepository(storage.NewMemoryFileStore())
	for _, version := range []string{"v1.10.0", "v1.2.0", "v1.9.0"} {
		proposal := proposalRepositoryTestProposalWithVersion(version)
		if err := repository.SaveRecipeProposal(&proposal); err != nil {
			t.Fatalf("save %s failed: %v", version, err)
		}
	}

	listed, err := repository.ListRecipeProposals("social/x-posting")

	if err != nil {
		t.Fatalf("list failed: %v", err)
	}
	actual := []string{}
	for _, proposal := range listed {
		actual = append(actual, proposal.TargetVersion)
	}
	if strings.Join(actual, ",") != "v1.2.0,v1.9.0,v1.10.0" {
		t.Errorf("expected integer order, got %v", actual)
	}
}

// T47 (E22, E49, E60, E61): text with newlines, a --- line, YAML characters and quotes survives a round trip;
// a decided proposal keeps its reason and a UTC time without sub-seconds.
func TestSaveAndListRecipeProposalsKeepSpecialCharacters(t *testing.T) {
	repository := benchrepositories.NewProposalRepository(storage.NewMemoryFileStore())
	proposal := proposalRepositoryTestProposal()
	trickyText := "- starts with a dash: has # hash, \"quotes\", 'single' and --- inside"
	proposal.Additions[0].Text = trickyText
	proposal.Status = benchmodels.ProposalStatusRejected
	proposal.RejectReason = "line one\n---\nline two: \"yes\" # not a comment"
	decidedAt := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	proposal.DecidedAt = &decidedAt

	if err := repository.SaveRecipeProposal(&proposal); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	listed, err := repository.ListRecipeProposals("social/x-posting")

	if err != nil || len(listed) != 1 {
		t.Fatalf("expected one proposal, got %v and %v", listed, err)
	}
	if listed[0].Additions[0].Text != trickyText {
		t.Errorf("text changed: %q", listed[0].Additions[0].Text)
	}
	if listed[0].RejectReason != proposal.RejectReason {
		t.Errorf("reason changed: %q", listed[0].RejectReason)
	}
	if listed[0].DecidedAt == nil || !listed[0].DecidedAt.Equal(decidedAt) {
		t.Errorf("decided_at changed: %v", listed[0].DecidedAt)
	}
}

// proposalRepositoryBrokenFile returns the example file with one replacement.
func proposalRepositoryBrokenFile(oldText string, newText string) string {
	return strings.Replace(proposalRepositoryExpectedFile, oldText, newText, 1)
}

// T07 (R22, E21, E22, E43): every kind of broken proposal file gives ErrRecipeProposalInvalid with the exact reason.
func TestListRecipeProposalsRejectsBrokenFiles(t *testing.T) {
	testCases := []struct {
		name           string
		fileText       string
		expectedReason string
	}{
		{"bad yaml", "---\nid: [unclosed\n---\nbody\n", "front matter: "},
		{"unknown key", proposalRepositoryBrokenFile("status: pending\n", "status: pending\nsurprise: 1\n"), "front matter: "},
		{"schema 2", proposalRepositoryBrokenFile("schema_version: 1", "schema_version: 2"), "schema_version 2 is not 1"},
		{"unknown status", proposalRepositoryBrokenFile("status: pending", "status: done"), `status "done" is unknown`},
		{"unknown target", proposalRepositoryBrokenFile("target: known_limits", "target: body"), `target "body" is unknown`},
		{"id differs from path", proposalRepositoryBrokenFile("id: social/x-posting/v1.1.0", "id: social/x-posting/v1.2.0"), `id "social/x-posting/v1.2.0" does not match its path`},
		{"bad target version", proposalRepositoryBrokenFile("target_version: v1.1.0", "target_version: 1.1"), `target_version "1.1" must look like v1.0.0`},
		{"bad base version", proposalRepositoryBrokenFile("base_version: v1.0.0", "base_version: v1.0.0-beta"), `base_version "v1.0.0-beta" must look like v1.0.0`},
		{"prefixed base hash", proposalRepositoryBrokenFile("base_hash: "+proposalRepositoryTestBaseHash, "base_hash: sha256:"+proposalRepositoryTestBaseHash), "base_hash must be 64 lowercase hex characters"},
		{"short base hash", proposalRepositoryBrokenFile("base_hash: "+proposalRepositoryTestBaseHash, "base_hash: abc123"), "base_hash must be 64 lowercase hex characters"},
		{"uppercase base hash", proposalRepositoryBrokenFile("base_hash: "+proposalRepositoryTestBaseHash, "base_hash: "+strings.ToUpper(proposalRepositoryTestBaseHash)), "base_hash must be 64 lowercase hex characters"},
		{"recipe id differs from id", proposalRepositoryBrokenFile("recipe_id: social/x-posting", "recipe_id: social/other"), `recipe_id "social/other" does not match its id`},
		{"target version differs from id", proposalRepositoryBrokenFile("target_version: v1.1.0", "target_version: v1.2.0"), `target_version "v1.2.0" does not match its id`},
		{"no additions", strings.Split(proposalRepositoryExpectedFile, "additions:\n")[0] + "additions: []\n---\nbody\n", "has no additions"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile(proposalRepositoryTestPath, []byte(testCase.fileText)); err != nil {
				t.Fatalf("seeding failed: %v", err)
			}

			_, err := benchrepositories.NewProposalRepository(fileStore).ListRecipeProposals("social/x-posting")

			var invalidError *bencherrors.ErrRecipeProposalInvalid
			if !errors.As(err, &invalidError) {
				t.Fatalf("expected ErrRecipeProposalInvalid, got %v", err)
			}
			if !strings.Contains(invalidError.Path, proposalRepositoryTestPath) {
				t.Errorf("expected the path in the error, got %q", invalidError.Path)
			}
			if !strings.HasPrefix(invalidError.Reason, testCase.expectedReason) && !strings.Contains(invalidError.Reason, testCase.expectedReason) {
				t.Errorf("expected reason %q, got %q", testCase.expectedReason, invalidError.Reason)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("expected exit 1, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// T08 (R22): a recipe with no proposal folder has an empty, non-nil list.
func TestListRecipeProposalsReturnsEmptyListWhenFolderIsMissing(t *testing.T) {
	listed, err := benchrepositories.NewProposalRepository(storage.NewMemoryFileStore()).ListRecipeProposals("social/x-posting")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if listed == nil || len(listed) != 0 {
		t.Errorf("expected an empty non-nil list, got %#v", listed)
	}
}

// T55 (E40): only .md files directly in the recipe folder are proposals; other files and sub-folders are ignored,
// and a proposal of another recipe is not listed.
func TestListRecipeProposalsIgnoresOtherFilesAndFolders(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := benchrepositories.NewProposalRepository(fileStore)
	proposal := proposalRepositoryTestProposal()
	if err := repository.SaveRecipeProposal(&proposal); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	for _, strayPath := range []string{
		"proposals/recipes/social/x-posting/v1.1.0/RECIPE.md",
		"proposals/recipes/social/x-posting/notes.txt",
		"proposals/recipes/social/x-posting-other/v1.1.0.md",
	} {
		if err := fileStore.WriteFile(strayPath, []byte("not a proposal")); err != nil {
			t.Fatalf("seeding failed: %v", err)
		}
	}

	listed, err := repository.ListRecipeProposals("social/x-posting")

	if err != nil || len(listed) != 1 || listed[0].ID != proposal.ID {
		t.Errorf("expected only the real proposal, got %+v and %v", listed, err)
	}
}

// T09 (R16): the approved RECIPE.md is a file the S14 recipe repository reads back with the new version and the same body.
func TestSaveApprovedRecipeWritesAFileTheRecipeLibraryCanRead(t *testing.T) {
	libraryRepository := intakerepositories.NewRecipeRepository(assets.RecipeFiles, assets.RecipeLibraryDirectory)
	recipe, err := libraryRepository.FindRecipe("social/x-posting")
	if err != nil || recipe == nil {
		t.Fatalf("could not load the embedded recipe: %v", err)
	}
	approved := *recipe
	approved.Version = "v1.1.0"
	approved.KnownLimits = append(append([]string{}, recipe.KnownLimits...), "The X API free tier allows 17 posts per 24 hours per user.")
	fileStore := storage.NewMemoryFileStore()
	repository := benchrepositories.NewProposalRepository(fileStore)

	if err := repository.SaveApprovedRecipe("social/x-posting/v1.1.0", &approved); err != nil {
		t.Fatalf("SaveApprovedRecipe failed: %v", err)
	}

	data, err := fileStore.ReadFile("proposals/recipes/social/x-posting/v1.1.0/RECIPE.md")
	if err != nil {
		t.Fatalf("the RECIPE.md is missing: %v", err)
	}
	fakeLibrary := fstest.MapFS{"recipes/social/x-posting/RECIPE.md": &fstest.MapFile{Data: data}}
	reloaded, err := intakerepositories.NewRecipeRepository(fakeLibrary, "recipes").FindRecipe("social/x-posting")
	if err != nil || reloaded == nil {
		t.Fatalf("the library cannot read the file: %v", err)
	}
	if reloaded.Version != "v1.1.0" || reloaded.Body != recipe.Body {
		t.Errorf("expected version v1.1.0 and the same body, got %s", reloaded.Version)
	}
	if len(reloaded.KnownLimits) != len(recipe.KnownLimits)+1 || len(reloaded.Checklist) != len(recipe.Checklist) {
		t.Errorf("expected one more known limit, got %v", reloaded.KnownLimits)
	}
}

// T10 (R21, E16, E48): storage errors come back raw from save, approved save and list.
func TestProposalRepositoryReturnsStorageErrorsRaw(t *testing.T) {
	repository := benchrepositories.NewProposalRepository(testutil.FailingFileStore{})
	proposal := proposalRepositoryTestProposal()
	recipe := intakemodels.Recipe{ID: "social/x-posting", Version: "v1.1.0"}

	if err := repository.SaveRecipeProposal(&proposal); !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("save: expected disk full, got %v", err)
	}
	if err := repository.SaveApprovedRecipe(proposal.ID, &recipe); !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("approved save: expected disk full, got %v", err)
	}
	if _, err := repository.ListRecipeProposals("social/x-posting"); !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("list: expected disk full, got %v", err)
	}
}

// T56 (R16, E47): RenderProposalDiff lists checklist before known_limits, one + line per addition, only for targets that have additions.
func TestRenderProposalDiffListsChecklistThenKnownLimits(t *testing.T) {
	proposal := proposalRepositoryTestProposal()
	proposal.Additions = append(proposal.Additions, benchmodels.ProposedAddition{Signature: strings.Repeat("a", 64), Target: benchmodels.ProposalTargetChecklist, Text: "Check the thing."})

	diff := benchrepositories.RenderProposalDiff(proposal)

	expected := " checklist:\n+  - Check the thing.\n known_limits:\n+  - The X API free tier allows 17 posts per 24 hours per user.\n"
	if strings.TrimRight(diff, "\n")+"\n" != expected {
		t.Errorf("expected:\n%s\ngot:\n%s", expected, diff)
	}
	proposal.Additions = proposal.Additions[:1]
	if strings.Contains(benchrepositories.RenderProposalDiff(proposal), "checklist:") {
		t.Errorf("a target without additions must not appear")
	}
}
