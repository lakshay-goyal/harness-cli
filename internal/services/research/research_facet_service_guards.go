package research

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// researchForgottenNotice is what the person reads when saved research is not used any more.
const researchForgottenNotice = "The saved research was made for another contract or framework and is not used. Forge researches again from the start."

// Limits of one facet answer (spec S30 §4.5).
const (
	maxFacetClaimRunes        = 500
	maxFacetQuoteRunes        = 1000
	maxFacetSourcesPerClaim   = 5
	maxFacetURLBytes          = 2000
	maxFacetAppliesToTags     = 10
	researchAllowlistPrefix   = ".forge/research/"
	researchParentFolderMark  = ".."
	researchWebSearchToolName = "WebSearch"
	researchWebFetchToolName  = "WebFetch"
	facetsNotStagedReason     = "facets_not_staged"
)

// researchPublishedDatePattern is a publication date: YYYY-MM or YYYY-MM-DD.
var researchPublishedDatePattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}(-[0-9]{2})?$`)

// facetClaimsOutput is the model's structured answer for one facet (internal/assets/schemas/facet_claims.schema.json).
type facetClaimsOutput struct {
	Facet   string                   `json:"facet"`
	Claims  []types.FacetClaimOutput `json:"claims"`
	Unknown *string                  `json:"unknown,omitempty"`
}

// guardResearchIntentSigned allows research only for a signed intent that did not change since, with the
// latest intent_signed gate approved. Lookup errors are returned unchanged.
func (service *researchFacetService) guardResearchIntentSigned(intent *intakemodels.IntentContract) error {
	if intent == nil {
		return researcherrors.NewErrResearchIntentNotSigned("no intent")
	}
	if intent.Signature == nil {
		return researcherrors.NewErrResearchIntentNotSigned("intent has no signature")
	}
	if strings.TrimSpace(intent.Signature.ContentHash) == "" {
		return researcherrors.NewErrResearchIntentNotSigned("signature has no content hash")
	}
	currentHash, err := service.intentService.IntentHash(intent)
	if err != nil {
		return err
	}
	if currentHash != intent.Signature.ContentHash {
		return researcherrors.NewErrResearchIntentNotSigned("intent changed after it was signed")
	}
	state, err := service.phaseService.CurrentState()
	if err != nil {
		return err
	}
	if latestResearchIntentSignedDecision(state.Gates) != sharedmodels.GateDecisionApproved {
		return researcherrors.NewErrResearchIntentNotSigned("gate intent_signed is not approved")
	}
	return nil
}

// latestResearchIntentSignedDecision returns the last intent_signed decision (gates are oldest first), or "".
func latestResearchIntentSignedDecision(gates []sharedmodels.GateRecord) string {
	latestDecision := ""
	for _, gate := range gates {
		if gate.Gate == sharedmodels.GateIntentSigned {
			latestDecision = gate.Decision
		}
	}
	return latestDecision
}

// loadResearcherProfile loads the researcher profile and its system prompt. S08 errors are returned unchanged.
func (service *researchFacetService) loadResearcherProfile() (types.ResearcherRunSettings, error) {
	profile, err := service.profileService.GetProfile(sharedmodels.ProfileResearcher)
	if err != nil {
		return types.ResearcherRunSettings{}, err
	}
	systemPrompt, err := service.profileService.GetSystemPrompt(*profile)
	if err != nil {
		return types.ResearcherRunSettings{}, err
	}
	tokenBudget := service.settings.FacetTokenBudget
	if tokenBudget == 0 {
		tokenBudget = profile.TokenBudget
	}
	return types.ResearcherRunSettings{Profile: profile, SystemPrompt: systemPrompt, TokenBudget: tokenBudget}, nil
}

// guardResearcherProfileSafe refuses a profile that cannot search and read pages (Forge's tools or the SDK
// fallback pair), could write outside .forge/research/, or has no token budget.
func guardResearcherProfileSafe(researcher types.ResearcherRunSettings) error {
	hasForgeTools := ResearchListHas(researcher.Profile.AllowedTools, "read_page") && ResearchListHas(researcher.Profile.AllowedTools, "search_web")
	hasSDKTools := ResearchListHas(researcher.Profile.AllowedTools, researchWebSearchToolName) && ResearchListHas(researcher.Profile.AllowedTools, researchWebFetchToolName)
	if !hasForgeTools && !hasSDKTools {
		return researcherrors.NewErrResearchProfileUnsafe("allowed tools must include read_page and search_web")
	}
	for _, entry := range researcher.Profile.WriteAllowlist {
		if !strings.HasPrefix(entry, researchAllowlistPrefix) {
			return researcherrors.NewErrResearchProfileUnsafe(fmt.Sprintf("write allowlist entry %q is outside %s", entry, researchAllowlistPrefix))
		}
		if strings.Contains(entry, researchParentFolderMark) {
			return researcherrors.NewErrResearchProfileUnsafe(fmt.Sprintf("write allowlist entry %q must not contain %s", entry, researchParentFolderMark))
		}
	}
	if researcher.TokenBudget <= 0 {
		return researcherrors.NewErrResearchProfileUnsafe(fmt.Sprintf("token budget must be above 0, got %d", researcher.TokenBudget))
	}
	return nil
}

// ResearchListHas reports whether the list holds the value.
func ResearchListHas(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// loadOrStartFacetProgress loads research/facets.json, or starts a new one with six pending facets when it
// does not exist. Progress of another intent is a conflict; a malformed facet list is corrupt. Progress for another
// framework is forgotten with its claims: the user signed again for the new framework, so its answers are not used.
func (service *researchFacetService) loadOrStartFacetProgress(intent *intakemodels.IntentContract, now time.Time) (*researchmodels.FacetProgress, error) {
	intentHash := intent.Signature.ContentHash
	progress, err := service.facetProgressRepository.FindFacetProgress()
	if errors.Is(err, fs.ErrNotExist) {
		return newFacetProgress(intent, now), nil
	}
	if err != nil {
		return nil, wrapFacetLoadError(researchrepositories.FacetProgressFile, err)
	}
	if err := guardFacetProgressShape(progress); err != nil {
		return nil, err
	}
	if isProgressForOtherFramework(progress, intent) {
		service.logger.Warn("the saved research is for another framework and is not used", "saved_intent_hash", progress.IntentHash)
		service.sendNotice(researchForgottenNotice, now)
		return service.startAgainForOtherFramework(intent, now)
	}
	if progress.IntentHash != intentHash {
		return nil, researcherrors.NewErrFacetProgressForOtherIntent(progress.IntentHash, intentHash)
	}
	return progress, nil
}

// sendNotice tells the person something Forge did on its own. A failed event is only logged: the research goes on.
func (service *researchFacetService) sendNotice(text string, now time.Time) {
	runID, err := NewResearchRunID(now)
	if err == nil {
		err = shared.EmitNotice(service.eventSink, runID, now, text)
	}
	if err != nil {
		service.logger.Warn("could not send a notice", "error", err)
	}
}

// isProgressForOtherFramework reports whether the saved progress was made before the user signed for another
// framework. Progress from before the target existed names none: it belongs to this contract only when the hash agrees.
func isProgressForOtherFramework(progress *researchmodels.FacetProgress, intent *intakemodels.IntentContract) bool {
	if progress.Target == nil {
		return intent.Target != nil && progress.IntentHash != intent.Signature.ContentHash
	}
	return !shared.IsMadeForTarget(progress.Target, intent.Target)
}

// startAgainForOtherFramework forgets the claims first and the progress last, so a crash in between is noticed and
// repeated by the next run.
func (service *researchFacetService) startAgainForOtherFramework(intent *intakemodels.IntentContract, now time.Time) (*researchmodels.FacetProgress, error) {
	if err := service.researchRepository.ReplaceClaims([]researchmodels.Claim{}); err != nil {
		return nil, researcherrors.NewErrSavingResearch(researchrepositories.ClaimsLocation(service.researchRepository), err)
	}
	if err := service.ResetFacets(); err != nil {
		return nil, err
	}
	return newFacetProgress(intent, now), nil
}

// newFacetProgress is a fresh progress for one signed intent: six pending facets in PRD order.
func newFacetProgress(intent *intakemodels.IntentContract, now time.Time) *researchmodels.FacetProgress {
	progress := &researchmodels.FacetProgress{
		SchemaVersion: researchmodels.CurrentFacetProgressSchemaVersion,
		IntentHash:    intent.Signature.ContentHash,
		Target:        intent.Target,
		CreatedAt:     now,
		UpdatedAt:     now,
		Facets:        []researchmodels.FacetRecord{},
	}
	for _, facet := range researchmodels.ResearchFacetNames() {
		progress.Facets = append(progress.Facets, researchmodels.FacetRecord{Facet: facet, Status: researchmodels.FacetStatusPending})
	}
	return progress
}

// guardFacetProgressShape requires exactly six records, in PRD order, each with a known status.
func guardFacetProgressShape(progress *researchmodels.FacetProgress) error {
	facetNames := researchmodels.ResearchFacetNames()
	if len(progress.Facets) != len(facetNames) {
		return researcherrors.NewErrFacetProgressCorrupt(researchrepositories.FacetProgressFile,
			fmt.Sprintf("expected %d facet records, found %d", len(facetNames), len(progress.Facets)), nil)
	}
	for index, record := range progress.Facets {
		if record.Facet != facetNames[index] {
			return researcherrors.NewErrFacetProgressCorrupt(researchrepositories.FacetProgressFile,
				fmt.Sprintf("facet record %d is %q, expected %q", index+1, record.Facet, facetNames[index]), nil)
		}
		if !ResearchListHas(researchmodels.FacetStatuses(), record.Status) {
			return researcherrors.NewErrFacetProgressCorrupt(researchrepositories.FacetProgressFile,
				fmt.Sprintf("facet %s has unknown status %q", record.Facet, record.Status), nil)
		}
	}
	return nil
}

// wrapFacetLoadError keeps the repository's corrupt and version errors, and wraps any other read failure.
func wrapFacetLoadError(fileName string, err error) error {
	if isTypedFacetFileError(err) {
		return err
	}
	return researcherrors.NewErrLoadingFacetProgress(fileName, err)
}

// isTypedFacetFileError reports whether the repository already classified the file as corrupt or too new.
func isTypedFacetFileError(err error) bool {
	var corruptError *researcherrors.ErrFacetProgressCorrupt
	var versionError *researcherrors.ErrUnsupportedFacetProgressVersion
	return errors.As(err, &corruptError) || errors.As(err, &versionError)
}

// guardFacetRunsSucceeded picks the one error of a fan-out, in this order: cancelled, a staged output
// that could not be saved, then failed facets named in PRD order.
func guardFacetRunsSucceeded(ctx context.Context, progress *researchmodels.FacetProgress, runs []*FacetRun) error {
	if ctx.Err() != nil {
		return researcherrors.NewErrResearchCancelled(ctx.Err())
	}
	for _, run := range runs {
		if run.Result.stagedSaveError != nil {
			return researcherrors.NewErrSavingFacetProgress(run.outputPath(), run.Result.stagedSaveError)
		}
	}
	failedFacets := []string{}
	failureReasons := []string{}
	for _, record := range progress.Facets {
		if record.Status == researchmodels.FacetStatusFailed {
			failedFacets = append(failedFacets, record.Facet)
			failureReasons = append(failureReasons, record.FailureReason)
		}
	}
	if len(failedFacets) > 0 {
		return researcherrors.NewErrResearchFacetsFailed(failedFacets, failureReasons)
	}
	return nil
}

// GuardAllFacetsStagedOrAppended allows the append only when all six facets are staged or appended, so
// claims.jsonl never holds half a research run (D06).
func GuardAllFacetsStagedOrAppended(progress *researchmodels.FacetProgress) error {
	for _, record := range progress.Facets {
		if record.Status != researchmodels.FacetStatusStaged && record.Status != researchmodels.FacetStatusAppended {
			return researcherrors.NewErrResearchInternal(facetsNotStagedReason,
				errors.New("facet "+record.Facet+" is "+record.Status+", not staged or appended"))
		}
	}
	return nil
}

// decodeFacetClaimsOutput reads the model's answer strictly: one JSON object, no unknown key, no trailing data.
func decodeFacetClaimsOutput(structuredOutput []byte) (facetClaimsOutput, string) {
	decoder := json.NewDecoder(bytes.NewReader(structuredOutput))
	decoder.DisallowUnknownFields()
	var output facetClaimsOutput
	if err := decoder.Decode(&output); err != nil {
		return facetClaimsOutput{}, "output: cannot decode: " + err.Error()
	}
	var trailingValue json.RawMessage
	if err := decoder.Decode(&trailingValue); err != io.EOF {
		return facetClaimsOutput{}, "output: unexpected data after the JSON object"
	}
	return output, ""
}

// checkFacetClaimsOutput returns the first broken §4.5 rule about the answer as a whole as "<path>: <problem>", or ""
// when every rule holds. splitFacetClaims checks the claims one by one.
func checkFacetClaimsOutput(output facetClaimsOutput, askedFacet string) string {
	if output.Unknown != nil {
		if strings.TrimSpace(*output.Unknown) == "" {
			return "unknown: needs a reason"
		}
		if output.Facet != "" && output.Facet != askedFacet {
			return fmt.Sprintf("facet: expected %s, got %s", askedFacet, output.Facet)
		}
		return ""
	}
	if output.Facet != askedFacet {
		return fmt.Sprintf("facet: expected %s, got %s", askedFacet, output.Facet)
	}
	if output.Claims == nil {
		return "claims: is required"
	}
	if len(output.Claims) > maxClaimsPerFacet {
		return fmt.Sprintf("claims: at most %d claims, got %d", maxClaimsPerFacet, len(output.Claims))
	}
	return ""
}

// splitFacetClaims returns the claims that pass every rule, and what is wrong with each of the others.
func splitFacetClaims(claims []types.FacetClaimOutput) ([]types.FacetClaimOutput, []string) {
	goodClaims := []types.FacetClaimOutput{}
	badClaims := []string{}
	for claimIndex, claim := range claims {
		problem := CheckFacetClaim(claim, fmt.Sprintf("claims[%d]", claimIndex))
		if problem != "" {
			badClaims = append(badClaims, problem)
			continue
		}
		goodClaims = append(goodClaims, claim)
	}
	return goodClaims, badClaims
}

// CheckFacetClaim checks one claim: fact, meaning, level, sources, then applies_to.
func CheckFacetClaim(claim types.FacetClaimOutput, path string) string {
	if !researchRuneCountWithin(claim.Fact, maxFacetClaimRunes) {
		return fmt.Sprintf("%s.fact: must be 1 to %d characters", path, maxFacetClaimRunes)
	}
	if !researchRuneCountWithin(claim.Meaning, maxFacetClaimRunes) {
		return fmt.Sprintf("%s.meaning: must be 1 to %d characters", path, maxFacetClaimRunes)
	}
	if _, problems := shared.CheckClosedAnswerNames(map[string]string{"level": claim.Level}, map[string][]string{"level": {researchmodels.ClaimLevelMust, researchmodels.ClaimLevelShould, researchmodels.ClaimLevelCould, researchmodels.ClaimLevelInfo}}); len(problems) > 0 {
		return fmt.Sprintf("%s.level: %q is not must, should, could or info", path, claim.Level)
	}
	if len(claim.Sources) < 1 || len(claim.Sources) > maxFacetSourcesPerClaim {
		return fmt.Sprintf("%s.sources: must hold 1 to %d sources, got %d", path, maxFacetSourcesPerClaim, len(claim.Sources))
	}
	for sourceIndex, source := range claim.Sources {
		if problem := checkFacetSource(source, fmt.Sprintf("%s.sources[%d]", path, sourceIndex)); problem != "" {
			return problem
		}
	}
	return checkFacetClaimAppliesTo(claim.AppliesTo, path)
}

// checkFacetClaimAppliesTo checks the tag list of one claim.
func checkFacetClaimAppliesTo(tags []string, path string) string {
	if len(tags) > maxFacetAppliesToTags {
		return fmt.Sprintf("%s.applies_to: at most %d tags, got %d", path, maxFacetAppliesToTags, len(tags))
	}
	for _, tag := range tags {
		if !intake.LowercaseNamePattern.MatchString(tag) {
			return fmt.Sprintf("%s.applies_to: %q must match ^[a-z][a-z0-9_]*$", path, tag)
		}
	}
	return ""
}

// checkFacetSource checks one source: an http(s) URL with a host, a quote, and an optional publication date.
func checkFacetSource(source types.FacetSourceOutput, path string) string {
	if problem := checkFacetSourceURL(source.URL); problem != "" {
		return path + ".url: " + problem
	}
	if !researchRuneCountWithin(source.Quote, maxFacetQuoteRunes) {
		return fmt.Sprintf("%s.quote: must be 1 to %d characters", path, maxFacetQuoteRunes)
	}
	if source.Published != "" && !researchPublishedDatePattern.MatchString(source.Published) {
		return fmt.Sprintf("%s.published: %q must be YYYY-MM or YYYY-MM-DD", path, source.Published)
	}
	return ""
}

// checkFacetSourceURL returns what is wrong with a source URL, or "".
func checkFacetSourceURL(sourceURL string) string {
	if len(sourceURL) > maxFacetURLBytes {
		return fmt.Sprintf("longer than %d bytes", maxFacetURLBytes)
	}
	parsedURL, err := url.Parse(sourceURL)
	if err != nil {
		return "cannot be parsed"
	}
	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		return "must start with http:// or https://"
	}
	if parsedURL.Host == "" {
		return "has no host"
	}
	return ""
}

// researchRuneCountWithin reports whether the text, after trimming white space, has 1 to maxRunes characters.
func researchRuneCountWithin(text string, maxRunes int) bool {
	runeCount := utf8.RuneCountInString(strings.TrimSpace(text))
	return runeCount >= 1 && runeCount <= maxRunes
}

// facetRunStopFailure returns the failure code and reason for a run that did not complete, or "" when it did.
// The code is the stop reason; a stop reason Forge does not know counts as "error".
func facetRunStopFailure(stopReason string) (string, string) {
	if stopReason == coreadapters.StopReasonCompleted {
		return "", ""
	}
	failureCode := stopReason
	if !ResearchListHas(coreadapters.StopReasons, stopReason) {
		failureCode = coreadapters.StopReasonError
	}
	return failureCode, "stopped at " + stopReason
}

// GuardFrameworkPythonExists makes sure the picked framework has a Python, or a yes to download one. It calls no model. A
// framework that does not run on Python, or a nil guard, passes.
func GuardFrameworkPythonExists(ctx context.Context, pythonGuard types.ProductPythonGuard, intent *intakemodels.IntentContract, prompter types.Prompter) error {
	if pythonGuard == nil {
		return nil
	}
	framework, err := intake.FrameworkOf(intent)
	if err != nil {
		return err
	}
	if !intake.IsPythonFamilyFramework(framework) {
		return nil
	}
	return pythonGuard.GuardPythonCanBeUsed(ctx, framework, prompter)
}

// GuardResearchCanStart is the same check for callers that start the phase themselves. They call it before StartPhase
// and ResetFacets, so a missing Python never throws away research that was already paid for.
func GuardResearchCanStart(ctx context.Context, pythonGuard types.ProductPythonGuard, intentService types.IntentService, prompter types.Prompter) error {
	if pythonGuard == nil {
		return nil
	}
	intent, err := intentService.GetIntent()
	if err != nil {
		// Not lost: StartPhase, which comes next, says better why there is no intent yet, and the caller loads it again.
		return nil //nolint:nilerr // the next steps report it
	}
	return GuardFrameworkPythonExists(ctx, pythonGuard, intent, prompter)
}
