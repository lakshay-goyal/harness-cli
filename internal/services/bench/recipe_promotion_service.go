package bench

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/config"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
)

// PromoteRecipesRequest holds the command's input. The guard checks it (R23).
type PromoteRecipesRequest struct {
	ExtraProjectDirectories []string // absolute, from --from
	MinimumRuns             int      // --min-runs, default DefaultMinimumRuns
}

// Limits and defaults of recipe promotion.
const (
	DefaultMinimumRuns    = 3
	MinimumRunsLowerLimit = 2
	MinimumRunsUpperLimit = 1000
	MaxProposalAdditions  = 20
	MaxProposalSourceURLs = 5
	MaxProposedTextLength = 500
	DefaultRejectReason   = "rejected by reviewer"
)

// RecipePromotionService finds recurring verified claims and runs the human review of recipe proposals.
type RecipePromotionService interface {
	DetectProposals(ctx context.Context, request PromoteRecipesRequest) (benchmodels.RecipePromotionResult, error)
	ReviewProposals(ctx context.Context, prompter shared.Prompter) ([]benchmodels.ProposalDecision, error)
	// PromoteRecipes runs DetectProposals then ReviewProposals and joins the results.
	PromoteRecipes(ctx context.Context, request PromoteRecipesRequest, prompter shared.Prompter) (benchmodels.RecipePromotionResult, error)
}

// RecipePromotionDependencies holds everything the service needs, built once by the factory.
type RecipePromotionDependencies struct {
	RecipeService             intake.RecipeService
	ProposalRepository        benchrepositories.ProposalRepository
	ProjectEvidenceRepository benchrepositories.ProjectEvidenceRepository
	CurrentTime               func() time.Time
	Logger                    *slog.Logger
}

// RecipePromotionSettings holds the folders of the current project.
type RecipePromotionSettings struct {
	CurrentProjectDirectory string // absolute
	CurrentForgeDirectory   string // absolute
}

type recipePromotionService struct {
	dependencies RecipePromotionDependencies
	settings     RecipePromotionSettings
}

// recipePromotionCandidate is one recurring claim while it is being counted.
type recipePromotionCandidate struct {
	signature  string
	text       string
	level      string
	facet      string
	projects   []string
	sourceURLs []string
}

// NewRecipePromotionService creates the service.
func NewRecipePromotionService(dependencies RecipePromotionDependencies, settings RecipePromotionSettings) RecipePromotionService {
	return &recipePromotionService{dependencies: dependencies, settings: settings}
}

// PromoteRecipes is the feature behind `forge recipes promote`: find proposals, then ask the human.
func (service *recipePromotionService) PromoteRecipes(ctx context.Context, request PromoteRecipesRequest, prompter shared.Prompter) (benchmodels.RecipePromotionResult, error) {
	// 1. Find recurring claims and write proposals.
	result, err := service.DetectProposals(ctx, request)
	if err != nil {
		return result, err
	}
	// 2. Ask the human about every pending proposal.
	decisions, err := service.ReviewProposals(ctx, prompter)
	if err != nil {
		return result, err
	}
	// 3. Join both results.
	result.Decisions = decisions
	return result, nil
}

// DetectProposals counts verified claims across projects and saves one pending proposal per recipe.
func (service *recipePromotionService) DetectProposals(ctx context.Context, request PromoteRecipesRequest) (benchmodels.RecipePromotionResult, error) {
	result := benchmodels.RecipePromotionResult{}

	// 1. Check the request before reading any file.
	if err := guardPromoteRequest(request); err != nil {
		return result, err
	}
	// 2. Load the recipe library.
	summaries, err := service.dependencies.RecipeService.ListRecipes()
	if err != nil {
		return result, err
	}
	recipesByID, err := service.loadLibraryRecipes(summaries)
	if err != nil {
		return result, err
	}
	// 3. Find proposals whose recipe changed (read only; nothing is saved yet).
	staleProposals, err := service.findStaleProposals(summaries, recipesByID)
	if err != nil {
		return result, err
	}
	// 4. Scan every project and count the recurring claims.
	candidatesByRecipe, err := service.scanProjects(ctx, request, summaries, &result)
	if err != nil {
		return result, err
	}
	// 5. The scan worked, so now save the stale marks.
	if err := service.saveStaleProposals(staleProposals, &result); err != nil {
		return result, err
	}
	// 6. Save one proposal for each recipe that has recurring claims.
	err = service.proposeForEachRecipe(summaries, recipesByID, candidatesByRecipe, request.MinimumRuns, &result)
	return result, err
}

// loadLibraryRecipes loads every library recipe once, so the later steps do not fetch them again.
func (service *recipePromotionService) loadLibraryRecipes(summaries []intakemodels.RecipeSummary) (map[string]*intakemodels.Recipe, error) {
	recipesByID := map[string]*intakemodels.Recipe{}
	for _, summary := range summaries {
		recipe, err := service.dependencies.RecipeService.GetRecipe(summary.ID)
		if err != nil {
			return nil, err
		}
		recipesByID[summary.ID] = recipe
	}
	return recipesByID, nil
}

// findStaleProposals returns the pending proposals whose base hash differs from the library recipe, already marked stale.
func (service *recipePromotionService) findStaleProposals(summaries []intakemodels.RecipeSummary, recipesByID map[string]*intakemodels.Recipe) ([]benchmodels.RecipeProposal, error) {
	staleProposals := []benchmodels.RecipeProposal{}
	for _, summary := range summaries {
		proposals, err := service.listProposals(summary.ID)
		if err != nil {
			return nil, err
		}
		for _, proposal := range proposals {
			if proposalIsStale(proposal, recipesByID[summary.ID]) {
				staleProposals = append(staleProposals, service.markDecided(proposal, benchmodels.ProposalStatusStale))
			}
		}
	}
	return staleProposals, nil
}

// scanProjects reads the current project and every --from folder once, in order, and counts claims per recipe.
func (service *recipePromotionService) scanProjects(ctx context.Context, request PromoteRecipesRequest, summaries []intakemodels.RecipeSummary, result *benchmodels.RecipePromotionResult) (map[string]map[string]*recipePromotionCandidate, error) {
	libraryRecipeIDs := map[string]bool{}
	for _, summary := range summaries {
		libraryRecipeIDs[summary.ID] = true
	}

	candidatesByRecipe := map[string]map[string]*recipePromotionCandidate{}
	for _, directory := range service.directoriesToScan(request) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		evidence, err := service.findEvidence(directory)
		if err != nil {
			return nil, err
		}
		result.ProjectsScanned++

		recipeID, skipReason := skipReasonForProject(evidence, libraryRecipeIDs)
		if skipReason != "" {
			result.SkippedProjects = append(result.SkippedProjects, benchmodels.SkippedProject{Directory: directory, Reason: skipReason})
			continue
		}
		service.countClaims(candidatesByRecipe, recipeID, evidence)
	}
	return candidatesByRecipe, nil
}

// directoriesToScan returns the current project first, then the --from folders, each cleaned and only once.
func (service *recipePromotionService) directoriesToScan(request PromoteRecipesRequest) []string {
	directories := []string{}
	alreadyListed := map[string]bool{}
	allDirectories := append([]string{service.settings.CurrentProjectDirectory}, request.ExtraProjectDirectories...)
	for _, directory := range allDirectories {
		cleanedDirectory := filepath.Clean(directory)
		if alreadyListed[cleanedDirectory] {
			continue
		}
		alreadyListed[cleanedDirectory] = true
		directories = append(directories, cleanedDirectory)
	}
	return directories
}

// findEvidence reads one project, turning "no state.json" and read failures into typed errors.
func (service *recipePromotionService) findEvidence(directory string) (*benchmodels.ProjectEvidence, error) {
	forgeDirectory := filepath.Join(directory, config.DefaultForgeDirectory)
	if directory == filepath.Clean(service.settings.CurrentProjectDirectory) {
		forgeDirectory = service.settings.CurrentForgeDirectory
	}
	evidence, err := service.dependencies.ProjectEvidenceRepository.FindProjectEvidence(directory, forgeDirectory)
	if err != nil {
		wrappedError := &bencherrors.ErrLoadingPromotionEvidence{Directory: directory, Err: err}
		// The cause is not logged: a corrupt claims line must never put claim text in the log (D11).
		service.dependencies.Logger.Error("could not read research evidence", "directory", directory, "code", wrappedError.ErrorCode())
		return nil, wrappedError
	}
	if evidence == nil {
		return nil, bencherrors.NewErrPromotionSourceNotProject(directory)
	}
	return evidence, nil
}

// countClaims adds the verified, fresh claims of one project to the counts. A signature counts once per project.
func (service *recipePromotionService) countClaims(candidatesByRecipe map[string]map[string]*recipePromotionCandidate, recipeID string, evidence *benchmodels.ProjectEvidence) {
	if candidatesByRecipe[recipeID] == nil {
		candidatesByRecipe[recipeID] = map[string]*recipePromotionCandidate{}
	}
	countedInThisProject := map[string]bool{}
	for _, claim := range evidence.Claims {
		if !claimCountsForPromotion(claim) || NormalizeClaimText(claim.Claim) == "" {
			continue
		}
		signature := ClaimSignature(claim.Claim)
		candidate := candidatesByRecipe[recipeID][signature]
		if candidate == nil {
			candidate = &recipePromotionCandidate{signature: signature, text: recipePromotionCollapseWhitespace(claim.Claim), level: claim.Level, facet: claim.Facet}
			candidatesByRecipe[recipeID][signature] = candidate
		}
		if !countedInThisProject[signature] {
			countedInThisProject[signature] = true
			candidate.projects = append(candidate.projects, evidence.Directory)
		}
		addSourceURLs(candidate, claim)
	}
}

// addSourceURLs keeps up to five distinct, non-blank URLs in first-seen order.
func addSourceURLs(candidate *recipePromotionCandidate, claim researchmodels.Claim) {
	for _, source := range claim.Sources {
		if len(candidate.sourceURLs) >= MaxProposalSourceURLs {
			return
		}
		if strings.TrimSpace(source.URL) == "" || recipePromotionContainsText(candidate.sourceURLs, source.URL) {
			continue
		}
		candidate.sourceURLs = append(candidate.sourceURLs, source.URL)
	}
}

// saveStaleProposals saves the stale marks and lists their ids in the result.
func (service *recipePromotionService) saveStaleProposals(staleProposals []benchmodels.RecipeProposal, result *benchmodels.RecipePromotionResult) error {
	for _, proposal := range staleProposals {
		proposalToSave := proposal
		if err := service.saveProposal(&proposalToSave); err != nil {
			return err
		}
		result.StaleProposals = append(result.StaleProposals, proposal.ID)
	}
	return nil
}

// proposeForEachRecipe walks the recipes in id order and saves a proposal where there is something to propose.
func (service *recipePromotionService) proposeForEachRecipe(summaries []intakemodels.RecipeSummary, recipesByID map[string]*intakemodels.Recipe, candidatesByRecipe map[string]map[string]*recipePromotionCandidate, minimumRuns int, result *benchmodels.RecipePromotionResult) error {
	for _, summary := range summaries {
		if len(candidatesByRecipe[summary.ID]) == 0 {
			continue
		}
		recipe := recipesByID[summary.ID]
		// Listed again on purpose: the stale marks were saved after the first listing.
		proposals, err := service.listProposals(summary.ID)
		if err != nil {
			return err
		}
		keptCandidates := service.keepUsableCandidates(candidatesByRecipe[summary.ID], recipe, proposals, minimumRuns)
		if len(keptCandidates) == 0 {
			continue
		}
		if err := service.proposeOrHoldBack(recipe, proposals, keptCandidates, result); err != nil {
			return err
		}
	}
	return nil
}

// keepUsableCandidates drops candidates that are too rare, already known, rejected before, too long or unsafe.
// The result is ordered by run count (highest first), then by signature.
func (service *recipePromotionService) keepUsableCandidates(candidates map[string]*recipePromotionCandidate, recipe *intakemodels.Recipe, proposals []benchmodels.RecipeProposal, minimumRuns int) []*recipePromotionCandidate {
	orderedCandidates := []*recipePromotionCandidate{}
	for _, candidate := range candidates {
		orderedCandidates = append(orderedCandidates, candidate)
	}
	sort.Slice(orderedCandidates, func(first int, second int) bool {
		if len(orderedCandidates[first].projects) != len(orderedCandidates[second].projects) {
			return len(orderedCandidates[first].projects) > len(orderedCandidates[second].projects)
		}
		return orderedCandidates[first].signature < orderedCandidates[second].signature
	})

	knownSignatures := findKnownSignatures(recipe, proposals)
	keptCandidates := []*recipePromotionCandidate{}
	for _, candidate := range orderedCandidates {
		if len(candidate.projects) < minimumRuns || knownSignatures[candidate.signature] {
			continue
		}
		if displayTextIsUnsafe(candidate.text) {
			service.dependencies.Logger.Info("dropped a recurring claim that is too long or has angle brackets", "signature", candidate.signature)
			continue
		}
		keptCandidates = append(keptCandidates, candidate)
	}
	return keptCandidates
}

// proposeOrHoldBack saves a new proposal for the recipe, or records why it may not get one.
func (service *recipePromotionService) proposeOrHoldBack(recipe *intakemodels.Recipe, proposals []benchmodels.RecipeProposal, candidates []*recipePromotionCandidate, result *benchmodels.RecipePromotionResult) error {
	heldBackReason, err := findHeldBackReason(proposals, recipe.Version)
	if err != nil {
		return err
	}
	if heldBackReason != "" {
		result.HeldBackRecipes = append(result.HeldBackRecipes, benchmodels.HeldBackRecipe{RecipeID: recipe.ID, Reason: heldBackReason})
		return nil
	}

	targetVersion, err := nextTargetVersion(recipe.Version, proposals)
	if err != nil {
		return err
	}
	keptCandidates, deferredCount := splitAtAdditionLimit(candidates)
	proposal := service.buildProposal(recipe, targetVersion, keptCandidates)
	if err := service.saveProposal(&proposal); err != nil {
		return err
	}
	result.CreatedProposals = append(result.CreatedProposals, benchmodels.CreatedProposal{
		ProposalID:    proposal.ID,
		Location:      service.dependencies.ProposalRepository.ProposalLocation(proposal.ID),
		AdditionCount: len(proposal.Additions),
		DeferredCount: deferredCount,
	})
	return nil
}

// nextTargetVersion is the minor version after the library version and every existing proposal target.
func nextTargetVersion(libraryVersion string, proposals []benchmodels.RecipeProposal) (string, error) {
	highestVersion := libraryVersion
	for _, proposal := range proposals {
		comparison, err := CompareRecipeVersions(proposal.TargetVersion, highestVersion)
		if err != nil {
			return "", err
		}
		if comparison > 0 {
			highestVersion = proposal.TargetVersion
		}
	}
	return NextMinorVersion(highestVersion)
}

// splitAtAdditionLimit returns the first MaxProposalAdditions candidates and how many were left out.
func splitAtAdditionLimit(candidates []*recipePromotionCandidate) ([]*recipePromotionCandidate, int) {
	if len(candidates) <= MaxProposalAdditions {
		return candidates, 0
	}
	return candidates[:MaxProposalAdditions], len(candidates) - MaxProposalAdditions
}

// buildProposal turns the kept candidates into one pending proposal for the next version of the recipe.
func (service *recipePromotionService) buildProposal(recipe *intakemodels.Recipe, targetVersion string, candidates []*recipePromotionCandidate) benchmodels.RecipeProposal {
	additions := []benchmodels.ProposedAddition{}
	for _, candidate := range candidates {
		additions = append(additions, benchmodels.ProposedAddition{
			Signature:  candidate.signature,
			Target:     ProposalTargetFor(candidate.facet),
			Text:       candidate.text,
			Level:      candidate.level,
			Facet:      candidate.facet,
			RunCount:   len(candidate.projects),
			Projects:   candidate.projects,
			SourceURLs: recipePromotionNonNilTexts(candidate.sourceURLs),
		})
	}
	return benchmodels.RecipeProposal{
		SchemaVersion: benchmodels.CurrentRecipeProposalSchemaVersion,
		ID:            recipe.ID + "/" + targetVersion,
		RecipeID:      recipe.ID,
		BaseVersion:   recipe.Version,
		BaseHash:      recipe.ContentHash,
		TargetVersion: targetVersion,
		Status:        benchmodels.ProposalStatusPending,
		CreatedAt:     service.now(),
		Additions:     additions,
	}
}

// ReviewProposals asks the human about every pending proposal and applies the answer.
func (service *recipePromotionService) ReviewProposals(ctx context.Context, prompter shared.Prompter) ([]benchmodels.ProposalDecision, error) {
	decisions := []benchmodels.ProposalDecision{}

	// 1. Load the recipe library.
	summaries, err := service.dependencies.RecipeService.ListRecipes()
	if err != nil {
		return decisions, err
	}
	// 2. Go through the recipes in id order, and each recipe's proposals in version order.
	for _, summary := range summaries {
		recipe, err := service.dependencies.RecipeService.GetRecipe(summary.ID)
		if err != nil {
			return decisions, err
		}
		proposals, err := service.listProposals(summary.ID)
		if err != nil {
			return decisions, err
		}
		// 3. Review each pending proposal.
		for _, proposal := range proposals {
			if proposal.Status != benchmodels.ProposalStatusPending {
				continue
			}
			decision, err := service.reviewOneProposal(ctx, prompter, recipe, proposal)
			if err != nil {
				return decisions, err
			}
			decisions = append(decisions, decision)
		}
	}
	return decisions, nil
}

// reviewOneProposal marks the proposal stale when its recipe changed; otherwise it asks and applies the answer.
func (service *recipePromotionService) reviewOneProposal(ctx context.Context, prompter shared.Prompter, recipe *intakemodels.Recipe, proposal benchmodels.RecipeProposal) (benchmodels.ProposalDecision, error) {
	if err := ctx.Err(); err != nil {
		return benchmodels.ProposalDecision{}, err
	}
	if proposalIsStale(proposal, recipe) {
		staleProposal := service.markDecided(proposal, benchmodels.ProposalStatusStale)
		err := service.saveProposal(&staleProposal)
		return benchmodels.ProposalDecision{ProposalID: proposal.ID, Status: benchmodels.ProposalStatusStale}, err
	}

	answer, err := service.askAboutProposal(prompter, proposal)
	if err != nil {
		return benchmodels.ProposalDecision{}, err
	}
	switch answer {
	case benchmodels.ProposalAnswerApprove:
		return service.approveProposal(recipe, proposal)
	case benchmodels.ProposalAnswerReject:
		return service.rejectProposal(prompter, proposal)
	}
	return benchmodels.ProposalDecision{ProposalID: proposal.ID, Status: benchmodels.ProposalStatusPending}, nil
}

// askAboutProposal asks the approve / reject / later question. No answer means "later".
func (service *recipePromotionService) askAboutProposal(prompter shared.Prompter, proposal benchmodels.RecipeProposal) (string, error) {
	location := service.dependencies.ProposalRepository.ProposalLocation(proposal.ID)
	question := sharedmodels.Question{
		ID:   "promote:" + proposal.ID,
		Text: fmt.Sprintf("Promote the recipe update %s (%s to %s)?", proposal.ID, proposal.BaseVersion, proposal.TargetVersion),
		Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{
			{Value: benchmodels.ProposalAnswerApprove, Label: "Approve: write the new recipe version"},
			{Value: benchmodels.ProposalAnswerReject, Label: "Reject: never propose these claims again"},
			{Value: benchmodels.ProposalAnswerLater, Label: "Later: decide next time"},
		},
		Default: benchmodels.ProposalAnswerLater,
		Why:     "Proposal file: " + location + "\n" + benchrepositories.RenderProposalDiff(proposal),
	}
	answer, err := prompter.Ask(question)
	if err != nil {
		return "", err
	}
	if len(answer.Values) == 0 {
		return benchmodels.ProposalAnswerLater, nil
	}
	return answer.Values[0], nil
}

// approveProposal writes the new recipe file first, and only then saves the proposal as approved.
func (service *recipePromotionService) approveProposal(libraryRecipe *intakemodels.Recipe, proposal benchmodels.RecipeProposal) (benchmodels.ProposalDecision, error) {
	newRecipe := applyProposalToRecipe(libraryRecipe, proposal)
	if err := service.dependencies.ProposalRepository.SaveApprovedRecipe(proposal.ID, &newRecipe); err != nil {
		location := service.dependencies.ProposalRepository.ApprovedRecipeLocation(proposal.ID)
		service.dependencies.Logger.Error("could not save the approved recipe", "proposal", proposal.ID, "path", location, "error", err)
		return benchmodels.ProposalDecision{}, bencherrors.NewErrSavingRecipeProposal(location, err)
	}

	approvedProposal := service.markDecided(proposal, benchmodels.ProposalStatusApproved)
	if err := service.saveProposal(&approvedProposal); err != nil {
		return benchmodels.ProposalDecision{}, err
	}
	return benchmodels.ProposalDecision{
		ProposalID:     proposal.ID,
		Status:         benchmodels.ProposalStatusApproved,
		RecipeLocation: service.dependencies.ProposalRepository.ApprovedRecipeLocation(proposal.ID),
	}, nil
}

// applyProposalToRecipe copies the recipe, sets the target version and appends the additions. The body is unchanged.
func applyProposalToRecipe(libraryRecipe *intakemodels.Recipe, proposal benchmodels.RecipeProposal) intakemodels.Recipe {
	newRecipe := *libraryRecipe
	newRecipe.Version = proposal.TargetVersion
	newRecipe.Checklist = append([]string{}, libraryRecipe.Checklist...)
	newRecipe.KnownLimits = append([]string{}, libraryRecipe.KnownLimits...)
	for _, addition := range proposal.Additions {
		if addition.Target == benchmodels.ProposalTargetChecklist {
			newRecipe.Checklist = append(newRecipe.Checklist, addition.Text)
			continue
		}
		newRecipe.KnownLimits = append(newRecipe.KnownLimits, addition.Text)
	}
	return newRecipe
}

// rejectProposal asks for a reason and saves the proposal as rejected.
func (service *recipePromotionService) rejectProposal(prompter shared.Prompter, proposal benchmodels.RecipeProposal) (benchmodels.ProposalDecision, error) {
	reasonAnswer, err := prompter.Ask(sharedmodels.Question{
		ID:      "reject_reason:" + proposal.ID,
		Text:    "Why do you reject " + proposal.ID + "?",
		Kind:    sharedmodels.QuestionKindFreeText,
		Default: DefaultRejectReason,
	})
	if err != nil {
		return benchmodels.ProposalDecision{}, err
	}

	rejectedProposal := service.markDecided(proposal, benchmodels.ProposalStatusRejected)
	rejectedProposal.RejectReason = DefaultRejectReason
	if len(reasonAnswer.Values) > 0 && strings.TrimSpace(reasonAnswer.Values[0]) != "" {
		rejectedProposal.RejectReason = reasonAnswer.Values[0]
	}
	if err := service.saveProposal(&rejectedProposal); err != nil {
		return benchmodels.ProposalDecision{}, err
	}
	return benchmodels.ProposalDecision{ProposalID: proposal.ID, Status: benchmodels.ProposalStatusRejected}, nil
}

// listProposals reads a recipe's proposals. A broken proposal file keeps its own typed error.
func (service *recipePromotionService) listProposals(recipeID string) ([]benchmodels.RecipeProposal, error) {
	proposals, err := service.dependencies.ProposalRepository.ListRecipeProposals(recipeID)
	var invalidError *bencherrors.ErrRecipeProposalInvalid
	if errors.As(err, &invalidError) {
		return nil, err
	}
	if err != nil {
		service.dependencies.Logger.Error("could not read recipe proposals", "recipe", recipeID, "error", err)
		return nil, bencherrors.NewErrLoadingRecipeProposals(err)
	}
	return proposals, nil
}

// saveProposal saves one proposal and logs the new status (never the claim text).
func (service *recipePromotionService) saveProposal(proposal *benchmodels.RecipeProposal) error {
	if err := service.dependencies.ProposalRepository.SaveRecipeProposal(proposal); err != nil {
		location := service.dependencies.ProposalRepository.ProposalLocation(proposal.ID)
		service.dependencies.Logger.Error("could not save the recipe proposal", "proposal", proposal.ID, "path", location, "error", err)
		return bencherrors.NewErrSavingRecipeProposal(location, err)
	}
	service.dependencies.Logger.Info("recipe proposal saved", "proposal", proposal.ID, "status", proposal.Status)
	return nil
}

// markDecided returns a copy of the proposal with the new status and the decision time.
func (service *recipePromotionService) markDecided(proposal benchmodels.RecipeProposal, status string) benchmodels.RecipeProposal {
	decidedAt := service.now()
	proposal.Status = status
	proposal.DecidedAt = &decidedAt
	return proposal
}

// now returns the clock time in UTC, cut to whole seconds.
func (service *recipePromotionService) now() time.Time {
	return service.dependencies.CurrentTime().UTC().Truncate(time.Second)
}

// recipePromotionCollapseWhitespace turns every run of whitespace into one space and trims the ends.
func recipePromotionCollapseWhitespace(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// recipePromotionContainsText reports whether the list holds the text.
func recipePromotionContainsText(texts []string, text string) bool {
	for _, existingText := range texts {
		if existingText == text {
			return true
		}
	}
	return false
}

// recipePromotionNonNilTexts returns an empty list for nil, so YAML shows [].
func recipePromotionNonNilTexts(texts []string) []string {
	if texts == nil {
		return []string{}
	}
	return texts
}
