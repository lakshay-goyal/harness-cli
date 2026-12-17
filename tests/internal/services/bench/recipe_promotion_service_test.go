package bench_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Folders of the fake projects the promotion tests scan.
const (
	recipePromotionCurrentDirectory = "/work/current"
	recipePromotionSecondDirectory  = "/work/b"
	recipePromotionThirdDirectory   = "/work/c"
	recipePromotionFourthDirectory  = "/work/d"
	recipePromotionRecipeID         = "social/x-posting"
	recipePromotionOtherRecipeID    = "email/lead-follow-up"
	recipePromotionProposalsPrefix  = "proposals/recipes/"
	recipePromotionRecurringText    = "The X API free tier allows 17 posts per 24 hours per user."
)

// recipePromotionRecordingStore is a memory store that tells its harness about every write, so tests can prove "nothing was written".
type recipePromotionRecordingStore struct {
	*storage.MemoryFileStore
	harness   *recipePromotionHarness
	directory string
}

// WriteFile records the write and saves the data.
func (store *recipePromotionRecordingStore) WriteFile(relativePath string, data []byte) error {
	store.harness.writes = append(store.harness.writes, store.directory+"::"+relativePath)
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// AppendFile records the write and appends the data.
func (store *recipePromotionRecordingStore) AppendFile(relativePath string, data []byte) error {
	store.harness.writes = append(store.harness.writes, store.directory+"::"+relativePath)
	return store.MemoryFileStore.AppendFile(relativePath, data)
}

// recipePromotionHarness holds the fake project folders and the real service built on top of them.
type recipePromotionHarness struct {
	t                  *testing.T
	stores             map[string]*recipePromotionRecordingStore
	writes             []string
	openCount          int
	logBuffer          *bytes.Buffer
	recipeService      types.RecipeService
	proposalRepository types.ProposalRepository
	service            types.RecipePromotionService
}

// newRecipePromotionHarness builds the service over the embedded recipes and a memory store per folder.
func newRecipePromotionHarness(t *testing.T) *recipePromotionHarness {
	t.Helper()

	harness := &recipePromotionHarness{t: t, stores: map[string]*recipePromotionRecordingStore{}, logBuffer: &bytes.Buffer{}}
	recipeRepository := intakerepositories.NewRecipeRepository(assets.RecipeFiles, assets.RecipeLibraryDirectory)
	harness.recipeService = intake.NewRecipeService(recipeRepository, sharedrepositories.NewLockRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())
	harness.proposalRepository = benchrepositories.NewProposalRepository(harness.store(recipePromotionCurrentDirectory + "/.forge"))
	harness.service = harness.buildService(harness.proposalRepository, testutil.FixedClock())
	return harness
}

// buildService builds a promotion service with the given proposal repository and clock.
func (harness *recipePromotionHarness) buildService(proposalRepository types.ProposalRepository, clock func() time.Time) types.RecipePromotionService {
	logger := slog.New(slog.NewJSONHandler(harness.logBuffer, nil))
	openFileStore := func(rootDirectory string) types.FileStore {
		harness.openCount++
		return harness.store(rootDirectory)
	}
	return bench.NewRecipePromotionService(types.RecipePromotionDependencies{
		RecipeService:             harness.recipeService,
		ProposalRepository:        proposalRepository,
		ProjectEvidenceRepository: benchrepositories.NewProjectEvidenceRepository(openFileStore),
		CurrentTime:               clock,
		Logger:                    logger,
	}, types.RecipePromotionSettings{
		CurrentProjectDirectory: recipePromotionCurrentDirectory,
		CurrentForgeDirectory:   recipePromotionCurrentDirectory + "/.forge",
	})
}

// store returns the store of one folder, creating an empty one the first time.
func (harness *recipePromotionHarness) store(directory string) *recipePromotionRecordingStore {
	cleaned := filepath.Clean(directory)
	if harness.stores[cleaned] == nil {
		harness.stores[cleaned] = &recipePromotionRecordingStore{MemoryFileStore: storage.NewMemoryFileStore(), harness: harness, directory: cleaned}
	}
	return harness.stores[cleaned]
}

// seedProject makes a Forge project that pins one recipe and holds the given claims.
func (harness *recipePromotionHarness) seedProject(directory string, recipeID string, claims ...researchmodels.Claim) {
	harness.seedProjectFull(directory, []string{recipeID}, true, claims)
}

// seedProjectFull makes a Forge project with a chosen list of pinned recipes, with or without a forge.lock.
func (harness *recipePromotionHarness) seedProjectFull(directory string, pinnedRecipeIDs []string, writeLock bool, claims []researchmodels.Claim) {
	harness.t.Helper()

	forgeStore := harness.store(directory + "/.forge")
	if err := forgeStore.MemoryFileStore.WriteFile("state.json", []byte("{}")); err != nil {
		harness.t.Fatalf("seeding state.json failed: %v", err)
	}
	if len(claims) > 0 {
		if err := researchrepositories.NewResearchRepository(forgeStore.MemoryFileStore).AppendClaims(claims); err != nil {
			harness.t.Fatalf("seeding claims failed: %v", err)
		}
	}
	if !writeLock {
		return
	}
	lockedItems := []sharedmodels.LockedItem{}
	for _, recipeID := range pinnedRecipeIDs {
		recipe := harness.library(recipeID)
		lockedItems = append(lockedItems, sharedmodels.LockedItem{ID: recipeID, Version: recipe.Version, Hash: recipe.ContentHash})
	}
	lock := &sharedmodels.ForgeLock{SchemaVersion: sharedmodels.CurrentForgeLockSchemaVersion, Recipes: lockedItems}
	if err := sharedrepositories.NewLockRepository(harness.store(directory).MemoryFileStore).SaveLock(lock); err != nil {
		harness.t.Fatalf("seeding forge.lock failed: %v", err)
	}
}

// library returns one embedded recipe, or the id alone when the recipe is not in this build.
func (harness *recipePromotionHarness) library(recipeID string) *intakemodels.Recipe {
	harness.t.Helper()

	recipe, err := harness.recipeService.GetRecipe(recipeID)
	if err != nil {
		if recipeID == "nope/missing" {
			return &intakemodels.Recipe{ID: recipeID, Version: "v1.0.0", ContentHash: strings.Repeat("c", 64)}
		}
		harness.t.Fatalf("could not load %s: %v", recipeID, err)
	}
	return recipe
}

// seedRecurringClaim puts the same verified claim into the current project and into each given extra project.
func (harness *recipePromotionHarness) seedRecurringClaim(text string, facet string, extraDirectories ...string) {
	harness.seedProject(recipePromotionCurrentDirectory, recipePromotionRecipeID, recipePromotionClaim(text, facet))
	for _, directory := range extraDirectories {
		harness.seedProject(directory, recipePromotionRecipeID, recipePromotionClaim(text, facet))
	}
}

// saveProposal saves a proposal through the real repository without counting it as a service write.
func (harness *recipePromotionHarness) saveProposal(proposal benchmodels.RecipeProposal) {
	harness.t.Helper()

	if err := harness.proposalRepository.SaveRecipeProposal(&proposal); err != nil {
		harness.t.Fatalf("seeding proposal failed: %v", err)
	}
	harness.writes = nil
}

// listProposals returns the saved proposals of one recipe.
func (harness *recipePromotionHarness) listProposals(recipeID string) []benchmodels.RecipeProposal {
	harness.t.Helper()

	proposals, err := harness.proposalRepository.ListRecipeProposals(recipeID)
	if err != nil {
		harness.t.Fatalf("listing proposals failed: %v", err)
	}
	return proposals
}

// currentFileBytes returns one file of the current Forge folder, or nil when it is missing.
func (harness *recipePromotionHarness) currentFileBytes(relativePath string) []byte {
	data, err := harness.store(recipePromotionCurrentDirectory + "/.forge").MemoryFileStore.ReadFile(relativePath)
	if err != nil {
		return nil
	}
	return data
}

// detect runs DetectProposals with a background context.
func (harness *recipePromotionHarness) detect(request types.PromoteRecipesRequest) (benchmodels.RecipePromotionResult, error) {
	return harness.service.DetectProposals(context.Background(), request)
}

// recipePromotionClaim returns a verified, fresh claim with the given text and facet.
func recipePromotionClaim(text string, facet string) researchmodels.Claim {
	claim := testutil.NewTestClaim("C1", facet, researchmodels.ClaimLevelMust)
	claim.Fact = text
	return claim
}

// recipePromotionRequest returns a request that scans the given extra folders with the default minimum of 3 runs.
func recipePromotionRequest(extraDirectories ...string) types.PromoteRecipesRequest {
	return types.PromoteRecipesRequest{ExtraProjectDirectories: extraDirectories, MinimumRuns: bench.DefaultMinimumRuns}
}

// recipePromotionProposal returns a one-addition proposal for the library recipe with the given base hash and status.
func recipePromotionProposal(recipeID string, targetVersion string, status string, baseHash string) benchmodels.RecipeProposal {
	identifier := recipeID + "/" + targetVersion
	proposal := benchmodels.RecipeProposal{
		SchemaVersion: benchmodels.CurrentRecipeProposalSchemaVersion,
		ID:            identifier,
		RecipeID:      recipeID,
		BaseVersion:   "v1.0.0",
		BaseHash:      baseHash,
		TargetVersion: targetVersion,
		Status:        status,
		CreatedAt:     testutil.FixedTime,
		Additions: []benchmodels.ProposedAddition{{
			Signature: bench.ClaimSignature("seeded addition of " + identifier),
			Target:    benchmodels.ProposalTargetChecklist,
			Text:      "Seeded addition of " + identifier + ".",
			Level:     researchmodels.ClaimLevelMust,
			Facet:     researchmodels.ClaimFacetBestPractice,
			RunCount:  3,
			Projects:  []string{"/work/p1", "/work/p2", "/work/p3"},
		}},
	}
	if status != benchmodels.ProposalStatusPending {
		decidedAt := testutil.FixedTime
		proposal.DecidedAt = &decidedAt
	}
	return proposal
}

// recipePromotionAssertCreatedOne checks that exactly one proposal was created and returns it.
func recipePromotionAssertCreatedOne(t *testing.T, harness *recipePromotionHarness, result benchmodels.RecipePromotionResult, recipeID string) benchmodels.RecipeProposal {
	t.Helper()

	if len(result.CreatedProposals) != 1 {
		t.Fatalf("expected one created proposal, got %+v", result.CreatedProposals)
	}
	proposals := harness.listProposals(recipeID)
	for _, proposal := range proposals {
		if proposal.ID == result.CreatedProposals[0].ProposalID {
			return proposal
		}
	}
	t.Fatalf("the created proposal %s is not saved: %+v", result.CreatedProposals[0].ProposalID, proposals)
	return benchmodels.RecipeProposal{}
}

// T13 (R23, E04, E10, E11): a bad minimum or a blank --from value is invalid input (exit 2) with the field, before any store is opened.
func TestDetectProposalsRejectsBadMinimumRunsAndBlankFrom(t *testing.T) {
	testCases := []struct {
		name          string
		request       types.PromoteRecipesRequest
		expectedField string
	}{
		{"minimum 1", types.PromoteRecipesRequest{MinimumRuns: 1}, "min runs"},
		{"minimum 1001", types.PromoteRecipesRequest{MinimumRuns: 1001}, "min runs"},
		{"minimum 0 (not set by the caller)", types.PromoteRecipesRequest{MinimumRuns: 0}, "min runs"},
		{"negative minimum", types.PromoteRecipesRequest{MinimumRuns: -3}, "min runs"},
		{"blank from", types.PromoteRecipesRequest{MinimumRuns: 3, ExtraProjectDirectories: []string{"   "}}, "from"},
		{"empty from", types.PromoteRecipesRequest{MinimumRuns: 3, ExtraProjectDirectories: []string{"/work/b", ""}}, "from"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newRecipePromotionHarness(t)
			harness.seedProject(recipePromotionCurrentDirectory, recipePromotionRecipeID)

			_, err := harness.detect(testCase.request)

			var invalidInput *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInput) || invalidInput.Field != testCase.expectedField {
				t.Fatalf("expected invalid input for field %q, got %v", testCase.expectedField, err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
			}
			if harness.openCount != 0 || len(harness.writes) != 0 {
				t.Errorf("expected nothing read or written, got %d opens and writes %v", harness.openCount, harness.writes)
			}
		})
	}
}

// T43 (R23, E10): the limits 2 and 1000 are accepted.
func TestDetectProposalsAcceptsTheMinimumRunLimits(t *testing.T) {
	for _, minimumRuns := range []int{bench.MinimumRunsLowerLimit, bench.MinimumRunsUpperLimit} {
		harness := newRecipePromotionHarness(t)
		harness.seedProject(recipePromotionCurrentDirectory, recipePromotionRecipeID)

		_, err := harness.detect(types.PromoteRecipesRequest{MinimumRuns: minimumRuns})

		if err != nil {
			t.Errorf("minimum %d: expected no error, got %v", minimumRuns, err)
		}
	}
}

// T14 (R01, R07, R11, R12): a claim verified in three projects makes one pending proposal for the library recipe.
func TestDetectProposalsCreatesAProposalForAClaimVerifiedInThreeProjects(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	harness.seedRecurringClaim(recipePromotionRecurringText, researchmodels.ClaimFacetPlatform, recipePromotionSecondDirectory, recipePromotionThirdDirectory)

	result, err := harness.detect(recipePromotionRequest(recipePromotionSecondDirectory, recipePromotionThirdDirectory))

	if err != nil {
		t.Fatalf("DetectProposals failed: %v", err)
	}
	proposal := recipePromotionAssertCreatedOne(t, harness, result, recipePromotionRecipeID)
	library := harness.library(recipePromotionRecipeID)
	if result.ProjectsScanned != 3 || len(result.SkippedProjects) != 0 {
		t.Errorf("expected 3 scanned and none skipped, got %+v", result)
	}
	if proposal.ID != "social/x-posting/v1.1.0" || proposal.Status != benchmodels.ProposalStatusPending || proposal.TargetVersion != "v1.1.0" ||
		proposal.BaseVersion != library.Version || proposal.BaseHash != library.ContentHash || !proposal.CreatedAt.Equal(testutil.FixedTime) {
		t.Errorf("unexpected proposal header: %+v", proposal)
	}
	if len(proposal.Additions) != 1 {
		t.Fatalf("expected one addition, got %+v", proposal.Additions)
	}
	addition := proposal.Additions[0]
	expectedProjects := []string{recipePromotionCurrentDirectory, recipePromotionSecondDirectory, recipePromotionThirdDirectory}
	if addition.Text != recipePromotionRecurringText || addition.Level != researchmodels.ClaimLevelMust || addition.Facet != researchmodels.ClaimFacetPlatform ||
		addition.Target != benchmodels.ProposalTargetKnownLimits || addition.RunCount != 3 || addition.Signature != bench.ClaimSignature(recipePromotionRecurringText) ||
		strings.Join(addition.Projects, ",") != strings.Join(expectedProjects, ",") || len(addition.SourceURLs) != 1 {
		t.Errorf("unexpected addition: %+v", addition)
	}
	created := result.CreatedProposals[0]
	if created.AdditionCount != 1 || created.DeferredCount != 0 || created.Location != harness.proposalRepository.ProposalLocation(proposal.ID) {
		t.Errorf("unexpected created proposal summary: %+v", created)
	}
}

// T15 (R01, E02): a folder given twice, or equal to the current project, is scanned once (also with a trailing slash or dots).
func TestDetectProposalsScansARepeatedDirectoryOnce(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	harness.seedRecurringClaim(recipePromotionRecurringText, researchmodels.ClaimFacetPlatform, recipePromotionSecondDirectory)

	result, err := harness.detect(types.PromoteRecipesRequest{
		MinimumRuns: 2,
		ExtraProjectDirectories: []string{
			recipePromotionSecondDirectory, recipePromotionSecondDirectory + "/", "/work/x/../b",
			recipePromotionCurrentDirectory, recipePromotionCurrentDirectory + "/",
		},
	})

	if err != nil {
		t.Fatalf("DetectProposals failed: %v", err)
	}
	proposal := recipePromotionAssertCreatedOne(t, harness, result, recipePromotionRecipeID)
	if result.ProjectsScanned != 2 || proposal.Additions[0].RunCount != 2 || len(proposal.Additions[0].Projects) != 2 {
		t.Errorf("expected 2 scanned projects and 2 runs, got %d, %+v", result.ProjectsScanned, proposal.Additions[0])
	}
}

// T16 (R05, R06, E07, E08): only verified, fresh claims count, and once per project.
func TestDetectProposalsCountsOnlyVerifiedFreshClaimsOncePerProject(t *testing.T) {
	buildHarness := func(t *testing.T) *recipePromotionHarness {
		t.Helper()

		harness := newRecipePromotionHarness(t)
		verified := recipePromotionClaim(recipePromotionRecurringText, researchmodels.ClaimFacetPlatform)
		repeated := recipePromotionClaim(strings.ToUpper(recipePromotionRecurringText), researchmodels.ClaimFacetPlatform)
		singleSource := verified
		singleSource.Status = researchmodels.ClaimStatusSingleSource
		stale := verified
		stale.Stale = true
		harness.seedProject(recipePromotionCurrentDirectory, recipePromotionRecipeID, verified, repeated)
		harness.seedProject(recipePromotionSecondDirectory, recipePromotionRecipeID, verified)
		harness.seedProject(recipePromotionThirdDirectory, recipePromotionRecipeID, singleSource)
		harness.seedProject(recipePromotionFourthDirectory, recipePromotionRecipeID, stale)
		return harness
	}
	extraDirectories := []string{recipePromotionSecondDirectory, recipePromotionThirdDirectory, recipePromotionFourthDirectory}

	harness := buildHarness(t)
	result, err := harness.detect(recipePromotionRequest(extraDirectories...))
	if err != nil || len(result.CreatedProposals) != 0 {
		t.Errorf("expected no proposal with only two real runs at minimum 3, got %+v and %v", result.CreatedProposals, err)
	}

	harness = buildHarness(t)
	result, err = harness.detect(types.PromoteRecipesRequest{MinimumRuns: 2, ExtraProjectDirectories: extraDirectories})
	if err != nil {
		t.Fatalf("DetectProposals failed: %v", err)
	}
	proposal := recipePromotionAssertCreatedOne(t, harness, result, recipePromotionRecipeID)
	if proposal.Additions[0].RunCount != 2 {
		t.Errorf("expected 2 runs (the duplicate counts once, the other two do not count), got %d", proposal.Additions[0].RunCount)
	}
}

// T17 (R02, E03): a folder without state.json gives ErrPromotionSourceNotProject (exit 3) and nothing is written.
func TestDetectProposalsReturnsNotProjectForAFolderWithoutState(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	harness.seedRecurringClaim(recipePromotionRecurringText, researchmodels.ClaimFacetPlatform)

	_, err := harness.detect(recipePromotionRequest("/tmp/empty"))

	var notProject *bencherrors.ErrPromotionSourceNotProject
	if !errors.As(err, &notProject) || notProject.Directory != "/tmp/empty" {
		t.Fatalf("expected ErrPromotionSourceNotProject for /tmp/empty, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound || len(harness.writes) != 0 {
		t.Errorf("expected exit 3 and no writes, got %d and %v", sharederrors.ExitCodeFor(err), harness.writes)
	}
}

// T42 (R02, E04): the current project without state.json is also not a project (exit 3).
func TestDetectProposalsReturnsNotProjectWhenTheCurrentProjectIsNotInitialised(t *testing.T) {
	harness := newRecipePromotionHarness(t)

	_, err := harness.detect(recipePromotionRequest())

	var notProject *bencherrors.ErrPromotionSourceNotProject
	if !errors.As(err, &notProject) || notProject.Directory != recipePromotionCurrentDirectory || len(harness.writes) != 0 {
		t.Errorf("expected ErrPromotionSourceNotProject for the current folder and no writes, got %v and %v", err, harness.writes)
	}
}

// T18 (R03, E05, E14, E38): a corrupt claims file gives ErrLoadingPromotionEvidence (exit 1) with the directory and cause,
// for --from and for the current project, and even stale marks are not written.
func TestDetectProposalsWrapsEvidenceErrorsAndWritesNothing(t *testing.T) {
	for _, corruptDirectory := range []string{recipePromotionSecondDirectory, recipePromotionCurrentDirectory} {
		t.Run(corruptDirectory, func(t *testing.T) {
			harness := newRecipePromotionHarness(t)
			harness.seedRecurringClaim(recipePromotionRecurringText, researchmodels.ClaimFacetPlatform, recipePromotionSecondDirectory)
			harness.saveProposal(recipePromotionProposal(recipePromotionRecipeID, "v1.1.0", benchmodels.ProposalStatusPending, strings.Repeat("b", 64)))
			if err := harness.store(corruptDirectory+"/.forge").MemoryFileStore.WriteFile("runs/current/work/research/claims.jsonl", []byte("{broken\n")); err != nil {
				t.Fatalf("seeding failed: %v", err)
			}

			_, err := harness.detect(recipePromotionRequest(recipePromotionSecondDirectory))

			var evidenceError *bencherrors.ErrLoadingPromotionEvidence
			if !errors.As(err, &evidenceError) || evidenceError.Directory != corruptDirectory {
				t.Fatalf("expected ErrLoadingPromotionEvidence for %s, got %v", corruptDirectory, err)
			}
			var corruptError *researcherrors.ErrResearchFileCorrupt
			if !errors.As(err, &corruptError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("expected the corrupt-file cause and exit 1, got %v", err)
			}
			if !strings.Contains(err.Error(), corruptDirectory) || len(harness.writes) != 0 {
				t.Errorf("expected the directory in the message and no writes, got %q and %v", err.Error(), harness.writes)
			}
		})
	}
}

// T46 (R03, E15): a corrupt forge.lock is an evidence error (exit 1), not a skipped project.
func TestDetectProposalsReturnsAnEvidenceErrorForACorruptLock(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	harness.seedRecurringClaim(recipePromotionRecurringText, researchmodels.ClaimFacetPlatform, recipePromotionSecondDirectory)
	if err := harness.store(recipePromotionSecondDirectory).MemoryFileStore.WriteFile("forge.lock", []byte("schema_version: [broken")); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}

	result, err := harness.detect(recipePromotionRequest(recipePromotionSecondDirectory))

	var evidenceError *bencherrors.ErrLoadingPromotionEvidence
	if !errors.As(err, &evidenceError) || evidenceError.Directory != recipePromotionSecondDirectory || len(result.SkippedProjects) != 0 || len(harness.writes) != 0 {
		t.Errorf("expected ErrLoadingPromotionEvidence and no writes, got %v and %v", err, harness.writes)
	}
}

// T19 (R04, E06, E25, E67, E68): projects without exactly one usable pin are skipped with the exact reason and still counted as scanned.
func TestDetectProposalsSkipsProjectsWithoutExactlyOnePinnedRecipe(t *testing.T) {
	testCases := []struct {
		name           string
		pinnedRecipes  []string
		writeLock      bool
		expectedReason string
	}{
		{"no lock", nil, false, "forge.lock is missing"},
		{"lock pins nothing", []string{}, true, "forge.lock pins no recipe"},
		{"two pins", []string{recipePromotionRecipeID, recipePromotionOtherRecipeID}, true, "forge.lock pins 2 recipes; promotion needs exactly one"},
		{"unknown recipe", []string{"nope/missing"}, true, `pinned recipe "nope/missing" is not in this Forge build`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newRecipePromotionHarness(t)
			harness.seedProject(recipePromotionCurrentDirectory, recipePromotionRecipeID)
			harness.seedProjectFull(recipePromotionSecondDirectory, testCase.pinnedRecipes, testCase.writeLock, nil)

			result, err := harness.detect(recipePromotionRequest(recipePromotionSecondDirectory))

			if err != nil {
				t.Fatalf("DetectProposals failed: %v", err)
			}
			expected := []benchmodels.SkippedProject{{Directory: recipePromotionSecondDirectory, Reason: testCase.expectedReason}}
			if len(result.SkippedProjects) != 1 || result.SkippedProjects[0] != expected[0] {
				t.Errorf("expected %+v, got %+v", expected, result.SkippedProjects)
			}
			if result.ProjectsScanned != 2 {
				t.Errorf("expected the skipped project to count as scanned (2), got %d", result.ProjectsScanned)
			}
		})
	}
}

// T20 (R09, R10, E09, E10, E13, E17, E18, D11): known entries, rejected signatures, long text and angle brackets are dropped;
// the log holds the signature of the long and angled ones but no claim text.
func TestDetectProposalsDropsKnownRejectedLongAndAngledClaims(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	knownText := "CHARACTER limits differ, by account type!"
	rejectedText := "A claim a reviewer already rejected earlier."
	longText := strings.Repeat("a", 501)
	angledText := "Never post <script>alert(1)</script> into the queue."
	emptyText := "... --- !!!"
	goodText := "Always keep a buffer queue of approved posts."
	checklistText := "KEEP a buffer queue, and a human kill switch - avoid identical cadence across accounts"
	texts := []string{knownText, rejectedText, longText, angledText, emptyText, goodText, checklistText}
	for _, directory := range []string{recipePromotionCurrentDirectory, recipePromotionSecondDirectory, recipePromotionThirdDirectory} {
		claims := []researchmodels.Claim{}
		for _, text := range texts {
			claims = append(claims, recipePromotionClaim(text, researchmodels.ClaimFacetBestPractice))
		}
		harness.seedProject(directory, recipePromotionRecipeID, claims...)
	}
	rejected := recipePromotionProposal(recipePromotionRecipeID, "v1.1.0", benchmodels.ProposalStatusRejected, strings.Repeat("a", 64))
	rejected.Additions[0].Signature = bench.ClaimSignature(rejectedText)
	harness.saveProposal(rejected)

	result, err := harness.detect(recipePromotionRequest(recipePromotionSecondDirectory, recipePromotionThirdDirectory))

	if err != nil {
		t.Fatalf("DetectProposals failed: %v", err)
	}
	proposal := recipePromotionAssertCreatedOne(t, harness, result, recipePromotionRecipeID)
	if proposal.TargetVersion != "v1.2.0" || len(proposal.Additions) != 1 || proposal.Additions[0].Text != goodText {
		t.Errorf("expected only the good claim in v1.2.0, got %+v", proposal)
	}
	logText := harness.logBuffer.String()
	for _, droppedText := range []string{knownText, rejectedText, angledText, "<script>", checklistText} {
		if strings.Contains(logText, droppedText) {
			t.Errorf("the log must not hold claim text %q", droppedText)
		}
	}
	for _, droppedText := range []string{longText, angledText} {
		if !strings.Contains(logText, bench.ClaimSignature(droppedText)) {
			t.Errorf("expected an info line with the signature of %.20q", droppedText)
		}
	}
}

// T48 (R10, E20, E23): the 500 character cap counts characters of the whitespace-collapsed text; the collapsed text is what is saved.
func TestDetectProposalsMeasuresTheLengthCapInCharactersAfterCollapsingWhitespace(t *testing.T) {
	testCases := []struct {
		name         string
		text         string
		expectedText string
	}{
		{"500 multi-byte characters with messy whitespace are kept", strings.Repeat("é", 250) + "  \n\t  " + strings.Repeat("é", 249), strings.Repeat("é", 250) + " " + strings.Repeat("é", 249)},
		{"500 plain characters are kept", strings.Repeat("b", 500), strings.Repeat("b", 500)},
		{"501 characters are dropped", strings.Repeat("é", 250) + " " + strings.Repeat("é", 250), ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newRecipePromotionHarness(t)
			harness.seedRecurringClaim(testCase.text, researchmodels.ClaimFacetBestPractice, recipePromotionSecondDirectory, recipePromotionThirdDirectory)

			result, err := harness.detect(recipePromotionRequest(recipePromotionSecondDirectory, recipePromotionThirdDirectory))

			if err != nil {
				t.Fatalf("DetectProposals failed: %v", err)
			}
			if testCase.expectedText == "" {
				if len(result.CreatedProposals) != 0 {
					t.Errorf("expected the text to be dropped, got %+v", result.CreatedProposals)
				}
				return
			}
			proposal := recipePromotionAssertCreatedOne(t, harness, result, recipePromotionRecipeID)
			if proposal.Additions[0].Text != testCase.expectedText {
				t.Errorf("expected the collapsed text to be saved, got %q", proposal.Additions[0].Text)
			}
		})
	}
}

// T21 (R08, R11, E11, E27, E28): at most 20 additions, highest run count first then by signature; the rest are deferred.
func TestDetectProposalsCapsAdditionsAtTwentyAndReportsDeferred(t *testing.T) {
	testCases := []struct {
		name             string
		candidateCount   int
		expectedDeferred int
	}{
		{"23 candidates", 23, 3},
		{"21 candidates", 21, 1},
		{"exactly 20 candidates", 20, 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newRecipePromotionHarness(t)
			directories := []string{recipePromotionCurrentDirectory, recipePromotionSecondDirectory, recipePromotionThirdDirectory, recipePromotionFourthDirectory}
			for directoryIndex, directory := range directories {
				claims := []researchmodels.Claim{}
				for candidateIndex := 0; candidateIndex < testCase.candidateCount; candidateIndex++ {
					// The last candidates recur in 3 projects, the others in 4, so ordering by run count matters.
					if directoryIndex == 3 && candidateIndex >= testCase.candidateCount-3 {
						continue
					}
					facet := researchmodels.ClaimFacetBestPractice
					if candidateIndex%2 == 0 {
						facet = researchmodels.ClaimFacetFailureModes
					}
					claims = append(claims, recipePromotionClaim(fmt.Sprintf("Recurring claim number %d about posting", candidateIndex), facet))
				}
				harness.seedProject(directory, recipePromotionRecipeID, claims...)
			}

			result, err := harness.detect(recipePromotionRequest(directories[1:]...))

			if err != nil {
				t.Fatalf("DetectProposals failed: %v", err)
			}
			proposal := recipePromotionAssertCreatedOne(t, harness, result, recipePromotionRecipeID)
			if len(proposal.Additions) != bench.MaxProposalAdditions || result.CreatedProposals[0].AdditionCount != bench.MaxProposalAdditions || result.CreatedProposals[0].DeferredCount != testCase.expectedDeferred {
				t.Fatalf("expected 20 additions and %d deferred, got %d and %+v", testCase.expectedDeferred, len(proposal.Additions), result.CreatedProposals[0])
			}
			for position, addition := range proposal.Additions {
				if addition.Target != bench.ProposalTargetFor(addition.Facet) {
					t.Errorf("addition %d: target %s does not follow facet %s", position, addition.Target, addition.Facet)
				}
				if position == 0 {
					continue
				}
				previous := proposal.Additions[position-1]
				if addition.RunCount > previous.RunCount || (addition.RunCount == previous.RunCount && addition.Signature < previous.Signature) {
					t.Errorf("addition %d is out of order: %d/%s after %d/%s", position, addition.RunCount, addition.Signature, previous.RunCount, previous.Signature)
				}
			}
		})
	}
}

// T22 (R13, E12, E14, E31, E32, E33): a pending or an unshipped approved proposal holds the recipe back with the exact reason;
// pending wins over approved; an approved proposal at the library version does not hold back; no candidates means no hold back.
func TestDetectProposalsHoldsBackRecipesWithPendingOrUnshippedApprovedProposals(t *testing.T) {
	libraryHashFor := func(harness *recipePromotionHarness) string {
		return harness.library(recipePromotionRecipeID).ContentHash
	}
	testCases := []struct {
		name            string
		proposals       func(hash string) []benchmodels.RecipeProposal
		claimText       string
		expectedReason  string
		expectedCreated bool
	}{
		{"pending", func(hash string) []benchmodels.RecipeProposal {
			return []benchmodels.RecipeProposal{recipePromotionProposal(recipePromotionRecipeID, "v1.1.0", benchmodels.ProposalStatusPending, hash)}
		}, recipePromotionRecurringText, "proposal social/x-posting/v1.1.0 is waiting for review", false},
		{"approved above the library", func(hash string) []benchmodels.RecipeProposal {
			return []benchmodels.RecipeProposal{recipePromotionProposal(recipePromotionRecipeID, "v1.1.0", benchmodels.ProposalStatusApproved, hash)}
		}, recipePromotionRecurringText, "approved proposal social/x-posting/v1.1.0 is not in this Forge build yet", false},
		{"pending and approved: pending reason wins", func(hash string) []benchmodels.RecipeProposal {
			return []benchmodels.RecipeProposal{
				recipePromotionProposal(recipePromotionRecipeID, "v1.1.0", benchmodels.ProposalStatusApproved, hash),
				recipePromotionProposal(recipePromotionRecipeID, "v1.2.0", benchmodels.ProposalStatusPending, hash),
			}
		}, recipePromotionRecurringText, "proposal social/x-posting/v1.2.0 is waiting for review", false},
		{"approved at the library version does not hold back", func(hash string) []benchmodels.RecipeProposal {
			return []benchmodels.RecipeProposal{recipePromotionProposal(recipePromotionRecipeID, "v1.0.0", benchmodels.ProposalStatusApproved, hash)}
		}, recipePromotionRecurringText, "", true},
		{"pending but every candidate is dropped", func(hash string) []benchmodels.RecipeProposal {
			return []benchmodels.RecipeProposal{recipePromotionProposal(recipePromotionRecipeID, "v1.1.0", benchmodels.ProposalStatusPending, hash)}
		}, "Character limits differ by account type.", "", false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newRecipePromotionHarness(t)
			harness.seedRecurringClaim(testCase.claimText, researchmodels.ClaimFacetPlatform, recipePromotionSecondDirectory, recipePromotionThirdDirectory)
			for _, proposal := range testCase.proposals(libraryHashFor(harness)) {
				harness.saveProposal(proposal)
			}
			existingCount := len(harness.listProposals(recipePromotionRecipeID))

			result, err := harness.detect(recipePromotionRequest(recipePromotionSecondDirectory, recipePromotionThirdDirectory))

			if err != nil {
				t.Fatalf("DetectProposals failed: %v", err)
			}
			if testCase.expectedCreated {
				proposal := recipePromotionAssertCreatedOne(t, harness, result, recipePromotionRecipeID)
				if proposal.TargetVersion != "v1.1.0" || len(result.HeldBackRecipes) != 0 {
					t.Errorf("expected a new v1.1.0 and no hold back, got %+v and %+v", proposal.TargetVersion, result.HeldBackRecipes)
				}
				return
			}
			if len(result.CreatedProposals) != 0 || len(harness.listProposals(recipePromotionRecipeID)) != existingCount || len(harness.writes) != 0 {
				t.Errorf("expected no new proposal and no writes, got %+v and %v", result.CreatedProposals, harness.writes)
			}
			if testCase.expectedReason == "" {
				if len(result.HeldBackRecipes) != 0 {
					t.Errorf("expected no hold back when no candidate is left, got %+v", result.HeldBackRecipes)
				}
				return
			}
			expected := benchmodels.HeldBackRecipe{RecipeID: recipePromotionRecipeID, Reason: testCase.expectedReason}
			if len(result.HeldBackRecipes) != 1 || result.HeldBackRecipes[0] != expected {
				t.Errorf("expected %+v, got %+v", expected, result.HeldBackRecipes)
			}
		})
	}
}

// T23 (R12, E13, E34): the new target is the version after every existing proposal, including rejected and stale ones.
func TestDetectProposalsTargetsTheVersionAfterEveryExistingProposal(t *testing.T) {
	testCases := []struct {
		name           string
		existingTarget string
		existingStatus string
		expected       string
	}{
		{"rejected v1.1.0", "v1.1.0", benchmodels.ProposalStatusRejected, "v1.2.0"},
		{"stale v1.5.0", "v1.5.0", benchmodels.ProposalStatusStale, "v1.6.0"},
		{"rejected v1.9.0 goes to v1.10.0", "v1.9.0", benchmodels.ProposalStatusRejected, "v1.10.0"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newRecipePromotionHarness(t)
			harness.seedRecurringClaim(recipePromotionRecurringText, researchmodels.ClaimFacetPlatform, recipePromotionSecondDirectory, recipePromotionThirdDirectory)
			harness.saveProposal(recipePromotionProposal(recipePromotionRecipeID, testCase.existingTarget, testCase.existingStatus, strings.Repeat("a", 64)))

			result, err := harness.detect(recipePromotionRequest(recipePromotionSecondDirectory, recipePromotionThirdDirectory))

			if err != nil {
				t.Fatalf("DetectProposals failed: %v", err)
			}
			proposal := recipePromotionAssertCreatedOne(t, harness, result, recipePromotionRecipeID)
			if proposal.TargetVersion != testCase.expected || proposal.ID != recipePromotionRecipeID+"/"+testCase.expected {
				t.Errorf("expected target %s, got %s (%s)", testCase.expected, proposal.TargetVersion, proposal.ID)
			}
		})
	}
}

// T24 (R14, E15, E37): a pending proposal with an old base hash becomes stale with DecidedAt before the held-back check,
// so new candidates still get a proposal; the second run does not mark it again.
func TestDetectProposalsMarksPendingProposalsWithAnOldBaseHashStale(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	harness.seedRecurringClaim(recipePromotionRecurringText, researchmodels.ClaimFacetPlatform, recipePromotionSecondDirectory, recipePromotionThirdDirectory)
	harness.saveProposal(recipePromotionProposal(recipePromotionRecipeID, "v1.1.0", benchmodels.ProposalStatusPending, strings.Repeat("b", 64)))

	result, err := harness.detect(recipePromotionRequest(recipePromotionSecondDirectory, recipePromotionThirdDirectory))

	if err != nil {
		t.Fatalf("DetectProposals failed: %v", err)
	}
	if len(result.StaleProposals) != 1 || result.StaleProposals[0] != "social/x-posting/v1.1.0" || len(result.HeldBackRecipes) != 0 {
		t.Errorf("expected the old proposal listed as stale and no hold back, got %+v", result)
	}
	proposals := harness.listProposals(recipePromotionRecipeID)
	if len(proposals) != 2 || proposals[0].Status != benchmodels.ProposalStatusStale || proposals[0].DecidedAt == nil || !proposals[0].DecidedAt.Equal(testutil.FixedTime) {
		t.Fatalf("expected v1.1.0 stale with DecidedAt, got %+v", proposals)
	}
	if proposals[1].TargetVersion != "v1.2.0" || proposals[1].Status != benchmodels.ProposalStatusPending {
		t.Errorf("expected a new pending v1.2.0, got %+v", proposals[1])
	}
	harness.writes = nil

	secondResult, err := harness.detect(recipePromotionRequest(recipePromotionSecondDirectory, recipePromotionThirdDirectory))

	if err != nil || len(secondResult.StaleProposals) != 0 {
		t.Errorf("expected the stale proposal not to be marked again, got %+v and %v", secondResult.StaleProposals, err)
	}
}

// T25 (R24, E23, E38): a cancelled context returns context.Canceled unchanged and writes nothing, not even stale marks.
func TestDetectProposalsStopsWhenTheContextIsCancelled(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	harness.seedRecurringClaim(recipePromotionRecurringText, researchmodels.ClaimFacetPlatform, recipePromotionSecondDirectory, recipePromotionThirdDirectory)
	harness.saveProposal(recipePromotionProposal(recipePromotionRecipeID, "v1.1.0", benchmodels.ProposalStatusPending, strings.Repeat("b", 64)))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := harness.service.DetectProposals(ctx, recipePromotionRequest(recipePromotionSecondDirectory, recipePromotionThirdDirectory))

	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled unchanged, got %v", err)
	}
	if len(harness.writes) != 0 {
		t.Errorf("expected nothing written, got %v", harness.writes)
	}
}

// T40 (R01, E01): with only the current project nothing recurs; one project is scanned and nothing is written.
func TestDetectProposalsWithOnlyTheCurrentProjectFindsNothing(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	harness.seedRecurringClaim(recipePromotionRecurringText, researchmodels.ClaimFacetPlatform)

	result, err := harness.detect(recipePromotionRequest())

	if err != nil || result.ProjectsScanned != 1 || len(result.CreatedProposals) != 0 || len(result.HeldBackRecipes) != 0 || len(harness.writes) != 0 {
		t.Errorf("expected one scanned project and nothing else, got %+v, %v and writes %v", result, err, harness.writes)
	}
}

// T49 (R07, E25, E26, E66): the first project in scan order supplies text, level and facet; source URLs are distinct,
// non-blank, first-seen, at most 5; a project pinned to an older recipe version still counts.
func TestDetectProposalsTakesTextFromTheFirstProjectAndCapsDistinctURLs(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	first := recipePromotionClaim("Same claim, original wording.", researchmodels.ClaimFacetPlatform)
	first.Sources = []researchmodels.ClaimSource{{URL: "https://e.com/1"}, {URL: "https://e.com/2"}}
	second := recipePromotionClaim("same claim original wording", researchmodels.ClaimFacetLegal)
	second.Level = researchmodels.ClaimLevelCould
	second.Sources = []researchmodels.ClaimSource{{URL: "https://e.com/2"}, {URL: "https://e.com/3"}, {URL: ""}}
	third := recipePromotionClaim("SAME CLAIM: ORIGINAL WORDING!", researchmodels.ClaimFacetBestPractice)
	third.Sources = []researchmodels.ClaimSource{{URL: "https://e.com/4"}, {URL: "https://e.com/5"}, {URL: "https://e.com/6"}, {URL: "https://e.com/7"}}
	harness.seedProject(recipePromotionCurrentDirectory, recipePromotionRecipeID, first)
	harness.seedProject(recipePromotionSecondDirectory, recipePromotionRecipeID, second)
	harness.seedProject(recipePromotionThirdDirectory, recipePromotionRecipeID, third)
	oldPinLock := &sharedmodels.ForgeLock{SchemaVersion: 1, Recipes: []sharedmodels.LockedItem{{ID: recipePromotionRecipeID, Version: "v0.9.0", Hash: strings.Repeat("d", 64)}}}
	if err := sharedrepositories.NewLockRepository(harness.store(recipePromotionThirdDirectory).MemoryFileStore).SaveLock(oldPinLock); err != nil {
		t.Fatalf("seeding failed: %v", err)
	}

	result, err := harness.detect(recipePromotionRequest(recipePromotionSecondDirectory, recipePromotionThirdDirectory))

	if err != nil {
		t.Fatalf("DetectProposals failed: %v", err)
	}
	addition := recipePromotionAssertCreatedOne(t, harness, result, recipePromotionRecipeID).Additions[0]
	expectedURLs := "https://e.com/1,https://e.com/2,https://e.com/3,https://e.com/4,https://e.com/5"
	if addition.Text != "Same claim, original wording." || addition.Facet != researchmodels.ClaimFacetPlatform || addition.Level != researchmodels.ClaimLevelMust || addition.RunCount != 3 {
		t.Errorf("expected the first project's text, level and facet, got %+v", addition)
	}
	if strings.Join(addition.SourceURLs, ",") != expectedURLs {
		t.Errorf("expected urls %s, got %v", expectedURLs, addition.SourceURLs)
	}
}

// T50 (R07, E30, D10): rejected signatures are remembered per recipe; another recipe may still propose the same claim.
func TestDetectProposalsKeepsRejectedSignaturesPerRecipe(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	for _, directory := range []string{recipePromotionCurrentDirectory, recipePromotionSecondDirectory, recipePromotionThirdDirectory} {
		harness.seedProject(directory, recipePromotionOtherRecipeID, recipePromotionClaim(recipePromotionRecurringText, researchmodels.ClaimFacetBestPractice))
	}
	rejected := recipePromotionProposal(recipePromotionRecipeID, "v1.1.0", benchmodels.ProposalStatusRejected, strings.Repeat("a", 64))
	rejected.Additions[0].Signature = bench.ClaimSignature(recipePromotionRecurringText)
	harness.saveProposal(rejected)

	result, err := harness.detect(recipePromotionRequest(recipePromotionSecondDirectory, recipePromotionThirdDirectory))

	if err != nil {
		t.Fatalf("DetectProposals failed: %v", err)
	}
	proposal := recipePromotionAssertCreatedOne(t, harness, result, recipePromotionOtherRecipeID)
	if proposal.RecipeID != recipePromotionOtherRecipeID || proposal.Additions[0].Target != benchmodels.ProposalTargetChecklist {
		t.Errorf("expected a checklist proposal for the other recipe, got %+v", proposal)
	}
}

// T51 (R13, R11, E35): a second detection run holds the recipe back and leaves the proposal file byte for byte the same.
func TestDetectProposalsIsIdempotent(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	harness.seedRecurringClaim(recipePromotionRecurringText, researchmodels.ClaimFacetPlatform, recipePromotionSecondDirectory, recipePromotionThirdDirectory)
	request := recipePromotionRequest(recipePromotionSecondDirectory, recipePromotionThirdDirectory)
	if _, err := harness.detect(request); err != nil {
		t.Fatalf("first run failed: %v", err)
	}
	path := "proposals/recipes/social/x-posting/v1.1.0.md"
	before := harness.currentFileBytes(path)
	harness.writes = nil

	result, err := harness.detect(request)

	if err != nil || len(result.CreatedProposals) != 0 || len(result.HeldBackRecipes) != 1 {
		t.Fatalf("expected a hold back and nothing created, got %+v and %v", result, err)
	}
	if !bytes.Equal(before, harness.currentFileBytes(path)) || len(harness.writes) != 0 {
		t.Errorf("expected the proposal file unchanged and no writes, got %v", harness.writes)
	}
}

// T62 (R12, E60, E61): created_at is written in UTC without sub-seconds, whatever the clock's zone.
func TestDetectProposalsWritesTimesInUTCWithoutSubSeconds(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	localZone := time.FixedZone("local", 5*3600+1800)
	messyClock := func() time.Time { return testutil.FixedTime.In(localZone).Add(123 * time.Millisecond) }
	harness.service = harness.buildService(harness.proposalRepository, messyClock)
	harness.seedRecurringClaim(recipePromotionRecurringText, researchmodels.ClaimFacetPlatform, recipePromotionSecondDirectory, recipePromotionThirdDirectory)

	if _, err := harness.detect(recipePromotionRequest(recipePromotionSecondDirectory, recipePromotionThirdDirectory)); err != nil {
		t.Fatalf("DetectProposals failed: %v", err)
	}

	fileText := string(harness.currentFileBytes("proposals/recipes/social/x-posting/v1.1.0.md"))
	if !strings.Contains(fileText, "created_at: 2026-11-28T09:00:00Z\n") {
		t.Errorf("expected created_at in UTC seconds, got:\n%s", fileText)
	}
}
