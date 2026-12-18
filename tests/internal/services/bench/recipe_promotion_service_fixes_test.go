package bench_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/testutil"
)

// recipePromotionFailingListRepository wraps a real repository and fails every listing with a disk-full error.
type recipePromotionFailingListRepository struct {
	types.ProposalRepository
}

// ListRecipeProposals always fails.
func (repository *recipePromotionFailingListRepository) ListRecipeProposals(recipeID string) ([]benchmodels.RecipeProposal, error) {
	return nil, testutil.ErrDiskFull
}

// F03 (R22): a proposal folder that cannot be read gives ErrLoadingRecipeProposals (exit 1) with the cause, in detect and in review.
func TestPromotionWrapsAProposalFolderThatCannotBeRead(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	harness.seedProject(recipePromotionCurrentDirectory, recipePromotionRecipeID)
	harness.service = harness.buildService(&recipePromotionFailingListRepository{ProposalRepository: harness.proposalRepository}, testutil.FixedClock())

	_, detectError := harness.detect(recipePromotionRequest())
	_, reviewError := recipePromotionReview(harness, &recipePromotionScriptedPrompter{})

	for _, err := range []error{detectError, reviewError} {
		var loadingError *bencherrors.ErrLoadingRecipeProposals
		if !errors.As(err, &loadingError) || !errors.Is(err, testutil.ErrDiskFull) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected ErrLoadingRecipeProposals with the cause and exit 1, got %v", err)
		}
	}
	if !strings.Contains(harness.logBuffer.String(), `"level":"ERROR"`) {
		t.Errorf("expected an error line in the log, got %q", harness.logBuffer.String())
	}
}

// F02 (D11): a failed save and a corrupt claims file are logged at error level with the id or path, and never with claim text.
func TestPromotionLogsFailuresWithoutClaimText(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	proposal := recipePromotionPendingProposal(harness, recipePromotionRecipeID, "v1.1.0")
	prompter := &recipePromotionScriptedPrompter{answers: map[string]string{"promote:" + proposal.ID: benchmodels.ProposalAnswerApprove}}
	harness.service = harness.buildService(&recipePromotionFailingProposalRepository{ProposalRepository: harness.proposalRepository, failApprovedSave: true}, testutil.FixedClock())

	_, err := recipePromotionReview(harness, prompter)

	if err == nil {
		t.Fatalf("expected the save to fail")
	}
	logText := harness.logBuffer.String()
	if !strings.Contains(logText, `"level":"ERROR"`) || !strings.Contains(logText, proposal.ID) || !strings.Contains(logText, "RECIPE.md") {
		t.Errorf("expected an error line with the proposal id and path, got %q", logText)
	}

	corruptHarness := newRecipePromotionHarness(t)
	corruptHarness.seedProject(recipePromotionCurrentDirectory, recipePromotionRecipeID)
	if writeError := corruptHarness.store(recipePromotionCurrentDirectory+"/.forge").MemoryFileStore.WriteFile("runs/current/work/research/claims.jsonl", []byte("{\"claim\": \"SECRET claim text\" broken\n")); writeError != nil {
		t.Fatalf("seeding failed: %v", writeError)
	}
	if _, detectError := corruptHarness.detect(recipePromotionRequest()); detectError == nil {
		t.Fatalf("expected the corrupt claims file to fail")
	}
	corruptLog := corruptHarness.logBuffer.String()
	if !strings.Contains(corruptLog, `"level":"ERROR"`) || !strings.Contains(corruptLog, recipePromotionCurrentDirectory) || strings.Contains(corruptLog, "SECRET") {
		t.Errorf("expected an error line with the directory and no claim text, got %q", corruptLog)
	}
}

// F06 (R01): the current project is read from the configured Forge folder, not always from <dir>/.forge.
func TestDetectProposalsReadsTheCurrentProjectFromTheConfiguredForgeFolder(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	customForgeDirectory := recipePromotionCurrentDirectory + "/state-dir"
	if err := harness.store(customForgeDirectory).MemoryFileStore.WriteFile("state.json", []byte("{}")); err != nil {
		t.Fatalf("seeding state.json failed: %v", err)
	}
	claim := recipePromotionClaim(recipePromotionRecurringText, researchmodels.ClaimFacetPlatform)
	if err := researchrepositories.NewResearchRepository(harness.store(customForgeDirectory).MemoryFileStore).AppendClaims([]researchmodels.Claim{claim}); err != nil {
		t.Fatalf("seeding claims failed: %v", err)
	}
	lock := &sharedmodels.ForgeLock{SchemaVersion: sharedmodels.CurrentForgeLockSchemaVersion, Recipes: []sharedmodels.LockedItem{{ID: recipePromotionRecipeID, Version: "v1.0.0", Hash: strings.Repeat("a", 64)}}}
	if err := sharedrepositories.NewLockRepository(harness.store(recipePromotionCurrentDirectory).MemoryFileStore).SaveLock(lock); err != nil {
		t.Fatalf("seeding forge.lock failed: %v", err)
	}
	harness.seedProject(recipePromotionSecondDirectory, recipePromotionRecipeID, claim)
	harness.seedProject(recipePromotionThirdDirectory, recipePromotionRecipeID, claim)
	harness.service = bench.NewRecipePromotionService(types.RecipePromotionDependencies{
		RecipeService:             harness.recipeService,
		ProposalRepository:        harness.proposalRepository,
		ProjectEvidenceRepository: benchrepositories.NewProjectEvidenceRepository(func(rootDirectory string) types.FileStore { return harness.store(rootDirectory) }),
		CurrentTime:               testutil.FixedClock(),
		Logger:                    testutil.DiscardLogger(),
	}, types.RecipePromotionSettings{CurrentProjectDirectory: recipePromotionCurrentDirectory, CurrentForgeDirectory: customForgeDirectory})

	result, err := harness.detect(recipePromotionRequest(recipePromotionSecondDirectory, recipePromotionThirdDirectory))

	if err != nil {
		t.Fatalf("DetectProposals failed: %v", err)
	}
	if result.ProjectsScanned != 3 || len(result.CreatedProposals) != 1 {
		t.Errorf("expected three scanned projects and one proposal, got %+v", result)
	}
}

// F01 (R02): a --from path that is a plain file is "not a Forge project" (exit 3), read from the real disk.
func TestDetectProposalsReturnsNotProjectForAPlainFile(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	currentDirectory := t.TempDir()
	if err := os.MkdirAll(filepath.Join(currentDirectory, ".forge"), 0o750); err != nil {
		t.Fatalf("seeding the Forge folder failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(currentDirectory, ".forge", "state.json"), []byte("{}"), 0o600); err != nil {
		t.Fatalf("seeding state.json failed: %v", err)
	}
	plainFile := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(plainFile, []byte("just notes"), 0o600); err != nil {
		t.Fatalf("seeding the plain file failed: %v", err)
	}
	service := bench.NewRecipePromotionService(types.RecipePromotionDependencies{
		RecipeService:             harness.recipeService,
		ProposalRepository:        harness.proposalRepository,
		ProjectEvidenceRepository: benchrepositories.NewProjectEvidenceRepository(benchrepositories.OpenLocalFileStore),
		CurrentTime:               testutil.FixedClock(),
		Logger:                    testutil.DiscardLogger(),
	}, types.RecipePromotionSettings{CurrentProjectDirectory: currentDirectory, CurrentForgeDirectory: filepath.Join(currentDirectory, ".forge")})

	_, err := service.DetectProposals(context.Background(), recipePromotionRequest(plainFile))

	var notProject *bencherrors.ErrPromotionSourceNotProject
	if !errors.As(err, &notProject) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound {
		t.Errorf("expected ErrPromotionSourceNotProject (exit 3), got %v", err)
	}
}

// F11: a blank reject reason falls back to the default reason.
func TestReviewProposalsRejectWithABlankReasonSavesTheDefaultReason(t *testing.T) {
	harness := newRecipePromotionHarness(t)
	proposal := recipePromotionPendingProposal(harness, recipePromotionRecipeID, "v1.1.0")
	prompter := &recipePromotionScriptedPrompter{answers: map[string]string{
		"promote:" + proposal.ID:       benchmodels.ProposalAnswerReject,
		"reject_reason:" + proposal.ID: "   ",
	}}

	if _, err := recipePromotionReview(harness, prompter); err != nil {
		t.Fatalf("ReviewProposals failed: %v", err)
	}

	saved := harness.listProposals(recipePromotionRecipeID)[0]
	if saved.RejectReason != bench.DefaultRejectReason {
		t.Errorf("expected the default reason, got %q", saved.RejectReason)
	}
}
