package research

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/url"
	"time"
	"unicode/utf8"

	"harness_cli/internal/adapters/judgeadapters"
	"harness_cli/internal/adapters/webadapters"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/services/shared"
)

// The outcomes one source of a claim can have (spec S31 §4.2).
const (
	SourceOutcomeSupported          = "supported"
	SourceOutcomeNotSupported       = "not_supported"
	SourceOutcomeQuoteNotFound      = "quote_not_found"
	SourceOutcomeQuoteUnusable      = "quote_unusable"
	SourceOutcomeFetchFailed        = "fetch_failed"        // network error or HTTP status
	SourceOutcomeRobotsDisallowed   = "robots_disallowed"   // robots.txt said no
	SourceOutcomeUnsupportedContent = "unsupported_content" // incl. too_large, unsupported_url, blocked_address, too_many_redirects
	SourceOutcomeJudgeError         = "judge_error"
)

// Run limits and fixed values of the quote verifier (§4.2, R25).
const (
	pageExcerptRadius                    = 800
	maximumConsecutiveJudgeFailures      = 3
	maximumNetworkFailuresWithoutSuccess = 5
	quotePageExtractorCache              = "cache" // the page text came from research/pages, not a fetch
	quoteFetchNetworkDetail              = "network_error"
	quoteJudgeKeySeparator               = "\x00"
	quoteSourceHTTPSScheme               = "https"
	quoteJudgeAbortReason                = "the judge failed 3 times in a row"
	quoteNetworkAbortReason              = "5 page fetches failed with a network error and none succeeded"
	quoteRunIDAbortReason                = "could not make a run id"
)

// QuoteVerifierService checks that each claim's quotes are on the cited pages and support the claim.
type QuoteVerifierService interface {
	// VerifyClaims checks every claim, saves the merged list, and returns the checked claims in input order.
	VerifyClaims(ctx context.Context, claims []researchmodels.Claim) ([]researchmodels.Claim, error)
	// CheckClaim checks one claim and returns the detail. It does not save claims.
	CheckClaim(ctx context.Context, claim researchmodels.Claim) (ClaimCheck, error)
}

// QuoteVerifierSettings holds the judge model, from CoreConfig.HelperModel (S07).
type QuoteVerifierSettings struct {
	HelperModel string
}

// ClaimCheck is the detail of one checked claim (not stored).
type ClaimCheck struct {
	Claim          researchmodels.Claim // Status, Confidence, Corroboration, Stale, CheckedAt updated
	Sources        []SourceCheck
	LoadBearing    bool
	RecencyApplies bool
}

// SourceCheck is what happened to one source of a claim.
type SourceCheck struct {
	URL           string
	Domain        string  // registrable domain (§4.8)
	Outcome       string  // SourceOutcome* above
	Detail        string  // e.g. fetch refusal reason or HTTP code; never page text
	MatchScore    float64 // 1 for exact, the similarity for fuzzy, 0 when not found
	Extractor     string
	JudgeFellBack bool
}

type quoteVerifierService struct {
	researchRepository  researchrepositories.ResearchRepository
	pageCacheRepository researchrepositories.PageCacheRepository
	webFetcher          webadapters.WebFetcher
	textExtractor       webadapters.TextExtractor
	judgeAdapter        judgeadapters.JudgeAdapter
	settings            QuoteVerifierSettings
	logger              *slog.Logger
	currentTime         func() time.Time
}

// quoteVerificationRun is the memory of one VerifyClaims or CheckClaim call.
type quoteVerificationRun struct {
	runID                    string
	startedAt                time.Time                     // UTC; every checked claim gets it as CheckedAt
	pages                    map[string]quoteSourcePage    // by page cache file name, so one URL is loaded once
	judgedSources            map[string]judgedQuoteSupport // by claim text + quote + URL, so each is judged once
	consecutiveJudgeFailures int
	networkFailures          int
	anyFetchSucceeded        bool
}

// quoteSourcePage is the text of one cited page, or why it could not be had.
type quoteSourcePage struct {
	normalizedText string
	finalURL       string
	extractor      string
	failedOutcome  string // empty when the text is there
	failureDetail  string
}

// judgedQuoteSupport is the judge's decision about one found quote.
type judgedQuoteSupport struct {
	outcome  string
	fellBack bool
	failure  error // the judge's error, when it gave one
}

// quoteSupportMaterials is the judge's materials, in the key order of §4.7. All of it is untrusted data.
type quoteSupportMaterials struct {
	Claim       string `json:"claim"`
	Quote       string `json:"quote"`
	SourceURL   string `json:"source_url"`
	PageExcerpt string `json:"page_excerpt"`
}

// NewQuoteVerifierService builds the service from its repositories, adapters and settings.
func NewQuoteVerifierService(
	researchRepository researchrepositories.ResearchRepository,
	pageCacheRepository researchrepositories.PageCacheRepository,
	webFetcher webadapters.WebFetcher,
	textExtractor webadapters.TextExtractor,
	judgeAdapter judgeadapters.JudgeAdapter,
	settings QuoteVerifierSettings,
	logger *slog.Logger,
	currentTime func() time.Time,
) QuoteVerifierService {
	return &quoteVerifierService{
		researchRepository:  researchRepository,
		pageCacheRepository: pageCacheRepository,
		webFetcher:          webFetcher,
		textExtractor:       textExtractor,
		judgeAdapter:        judgeAdapter,
		settings:            settings,
		logger:              logger,
		currentTime:         currentTime,
	}
}

// VerifyClaims checks every claim's quotes against the cited pages, then saves the claims with their new
// status in research/claims.jsonl, all at once. Any run-stopping error leaves claims.jsonl as it was.
func (service *quoteVerifierService) VerifyClaims(ctx context.Context, claims []researchmodels.Claim) ([]researchmodels.Claim, error) {
	// 1. Nothing to check means nothing to fetch, judge or write.
	if len(claims) == 0 {
		return []researchmodels.Claim{}, nil
	}

	// 2. Every claim needs an id that is not repeated, at least one source, and a URL on every source.
	if err := guardClaimsCanBeChecked(claims); err != nil {
		return nil, service.failRun(err)
	}

	// 3. Load the saved claims first, so a corrupt file stops the run before any fetch.
	savedClaims, err := service.researchRepository.FindClaims()
	if err != nil {
		return nil, service.failRun(researcherrors.NewErrLoadingResearch(researchrepositories.ResearchClaimsFile, err))
	}

	// 4. Start the run: one run id, one clock reading, and an empty memory of pages and verdicts.
	run, err := service.startRun()
	if err != nil {
		return nil, err
	}

	// 5. Check every claim in order. The error is already logged where it happened.
	checkedClaims := []researchmodels.Claim{}
	for _, claim := range claims {
		claimCheck, err := service.checkClaim(ctx, run, claim)
		if err != nil {
			return nil, err
		}
		checkedClaims = append(checkedClaims, claimCheck.Claim)
	}

	// 6. Put the checked claims in place of the saved ones (new ids at the end) and save once.
	mergedClaims := mergeCheckedClaims(savedClaims, checkedClaims)
	if err := service.researchRepository.ReplaceClaims(mergedClaims); err != nil {
		return nil, service.failRun(researcherrors.NewErrSavingResearch(researchrepositories.ResearchClaimsFile, err))
	}
	return checkedClaims, nil
}

// CheckClaim checks one claim and returns what happened to each source. It does not save claims.
func (service *quoteVerifierService) CheckClaim(ctx context.Context, claim researchmodels.Claim) (ClaimCheck, error) {
	// 1. The claim needs an id, at least one source, and a URL on every source.
	if err := guardClaimCanBeChecked(quoteVerifierClaimField, claim); err != nil {
		return ClaimCheck{}, service.failRun(err)
	}

	// 2. Start the run.
	run, err := service.startRun()
	if err != nil {
		return ClaimCheck{}, err
	}

	// 3. Check the claim and return the detail.
	return service.checkClaim(ctx, run, claim)
}

// startRun makes the run id ("run-<UTC time>-<6 hex>") and the empty per-run memory.
func (service *quoteVerifierService) startRun() (*quoteVerificationRun, error) {
	startedAt := service.currentTime().UTC()
	// shared.NewPolicyRunID is shared with the use-policy feature (shared/use_policy_service.go); it makes run-<UTC>-<6 hex>.
	runID, err := shared.NewPolicyRunID(startedAt)
	if err != nil {
		return nil, service.abortRun(quoteRunIDAbortReason, err)
	}
	return &quoteVerificationRun{
		runID:         runID,
		startedAt:     startedAt,
		pages:         map[string]quoteSourcePage{},
		judgedSources: map[string]judgedQuoteSupport{},
	}, nil
}

// checkClaim checks every source of one claim, then decides its status, confidence, corroboration and
// staleness (R19, R20) and logs one line about it.
func (service *quoteVerifierService) checkClaim(ctx context.Context, run *quoteVerificationRun, claim researchmodels.Claim) (ClaimCheck, error) {
	if ctx.Err() != nil {
		return ClaimCheck{}, service.cancelRun(ctx.Err())
	}
	sourceChecks := []SourceCheck{}
	primaryHTTPSSupported := false
	for _, source := range claim.Sources {
		sourceCheck, finalURL, err := service.checkSource(ctx, run, claim, source)
		if err != nil {
			return ClaimCheck{}, err
		}
		if source.Primary && sourceCheck.Outcome == SourceOutcomeSupported && isHTTPSQuoteSource(finalURL) {
			primaryHTTPSSupported = true
		}
		sourceChecks = append(sourceChecks, sourceCheck)
		service.logger.Debug("quote source checked", "claim_id", claim.ID, "host", quoteSourceHost(source.URL),
			"outcome", sourceCheck.Outcome, "extractor", sourceCheck.Extractor)
	}

	loadBearing := IsLoadBearingClaim(claim)
	recencyApplies := ClaimRecencyApplies(claim)
	checkedClaim := claim
	checkedClaim.Status, checkedClaim.Confidence, checkedClaim.Corroboration = DecideClaimStatus(loadBearing, sourceChecks, primaryHTTPSSupported)
	checkedClaim.Stale = recencyApplies && IsClaimStale(claimRecencyDates(claim, sourceChecks), run.startedAt)
	checkedAt := run.startedAt
	checkedClaim.CheckedAt = &checkedAt
	service.logger.Info("claim checked", "claim_id", claim.ID, "status", checkedClaim.Status,
		"corroboration", checkedClaim.Corroboration, "stale", checkedClaim.Stale)
	return ClaimCheck{Claim: checkedClaim, Sources: sourceChecks, LoadBearing: loadBearing, RecencyApplies: recencyApplies}, nil
}

// checkSource checks one source: the quote must be usable, the page must be had, the quote must be on it, and
// the judge must say it supports the claim. It also returns the page's final URL, for the primary rule.
func (service *quoteVerifierService) checkSource(ctx context.Context, run *quoteVerificationRun, claim researchmodels.Claim, source researchmodels.ClaimSource) (SourceCheck, string, error) {
	sourceCheck := SourceCheck{URL: source.URL, Domain: RegistrableDomain(quoteSourceHost(source.URL))}
	normalizedQuote := NormalizeForMatching(source.Quote)
	if !isUsableQuote(normalizedQuote) {
		sourceCheck.Outcome = SourceOutcomeQuoteUnusable
		return sourceCheck, source.URL, nil
	}

	page, err := service.loadSourcePage(ctx, run, source.URL)
	if err != nil {
		return SourceCheck{}, "", err
	}
	sourceCheck.Extractor = page.extractor
	if page.failedOutcome != "" {
		sourceCheck.Outcome, sourceCheck.Detail = page.failedOutcome, page.failureDetail
		return sourceCheck, page.finalURL, nil
	}

	// The judge is only ever asked about a quote that is really on the page (R16).
	found, score, matchStart, matchEnd := FindQuote(page.normalizedText, normalizedQuote)
	if !found {
		sourceCheck.Outcome = SourceOutcomeQuoteNotFound
		return sourceCheck, page.finalURL, nil
	}
	sourceCheck.MatchScore = score

	excerpt := quotePageExcerpt(page.normalizedText, matchStart, matchEnd)
	judged, err := service.judgeQuoteSupport(ctx, run, claim, source, excerpt)
	if err != nil {
		return SourceCheck{}, "", err
	}
	sourceCheck.Outcome, sourceCheck.JudgeFellBack = judged.outcome, judged.fellBack
	return sourceCheck, page.finalURL, nil
}

// loadSourcePage returns a page's text, loading each normalised URL at most once per run (R10).
func (service *quoteVerifierService) loadSourcePage(ctx context.Context, run *quoteVerificationRun, pageURL string) (quoteSourcePage, error) {
	pageKey := researchrepositories.PageCacheFileName(pageURL)
	if page, loaded := run.pages[pageKey]; loaded {
		return page, nil
	}
	page, err := service.readOrFetchPage(ctx, run, pageURL)
	if err != nil {
		return quoteSourcePage{}, err
	}
	run.pages[pageKey] = page
	return page, nil
}

// readOrFetchPage reads the cached text in research/pages, or fetches, extracts and caches the page.
func (service *quoteVerifierService) readOrFetchPage(ctx context.Context, run *quoteVerificationRun, pageURL string) (quoteSourcePage, error) {
	cachedText, err := service.pageCacheRepository.FindPageText(pageURL)
	if err == nil {
		return service.cachedSourcePage(pageURL, cachedText)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return quoteSourcePage{}, service.failRun(researcherrors.NewErrLoadingPageCache(pageURL, err))
	}
	return service.fetchAndCachePage(ctx, run, pageURL)
}

// cachedSourcePage builds a page from its cached text and the final URL saved beside it, so the primary-https
// rule gives the same answer as on the first run (E29). With no saved final URL it stays unknown, and a
// primary source on that page does not count (fail closed).
func (service *quoteVerifierService) cachedSourcePage(pageURL string, cachedText string) (quoteSourcePage, error) {
	finalURL, err := service.pageCacheRepository.FindPageFinalURL(pageURL)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return quoteSourcePage{}, service.failRun(researcherrors.NewErrLoadingPageCache(pageURL, err))
	}
	return quoteSourcePage{normalizedText: NormalizeForMatching(cachedText), finalURL: finalURL, extractor: quotePageExtractorCache}, nil
}

// fetchAndCachePage fetches the page, extracts its text and saves the final URL and the text before it is
// matched. A failed fetch is not cached.
func (service *quoteVerifierService) fetchAndCachePage(ctx context.Context, run *quoteVerificationRun, pageURL string) (quoteSourcePage, error) {
	fetchedPage, err := service.webFetcher.Fetch(ctx, pageURL)
	if err != nil {
		return service.pageForFetchFailure(ctx, run, err)
	}
	run.anyFetchSucceeded = true

	extracted, err := service.textExtractor.Extract(ctx, fetchedPage)
	if err != nil {
		return quoteSourcePage{}, service.cancelRun(err)
	}
	finalURL := fetchedPage.FinalURL
	if finalURL == "" {
		finalURL = pageURL
	}
	// The final URL is saved before the text, so a cached text always has its final URL.
	if err := service.pageCacheRepository.SavePageFinalURL(pageURL, finalURL); err != nil {
		return quoteSourcePage{}, service.failRun(researcherrors.NewErrSavingPageCache(pageURL, err))
	}
	if err := service.pageCacheRepository.SavePageText(pageURL, extracted.Text); err != nil {
		return quoteSourcePage{}, service.failRun(researcherrors.NewErrSavingPageCache(pageURL, err))
	}
	return quoteSourcePage{normalizedText: NormalizeForMatching(extracted.Text), finalURL: finalURL, extractor: extracted.Extractor}, nil
}

// pageForFetchFailure turns a failed fetch into a source outcome. A cancelled run stops; a refusal only fails
// the source; a network error fails the source, and the fifth one with no success in the run stops it (R25).
func (service *quoteVerifierService) pageForFetchFailure(ctx context.Context, run *quoteVerificationRun, err error) (quoteSourcePage, error) {
	if ctx.Err() != nil {
		return quoteSourcePage{}, service.cancelRun(ctx.Err())
	}
	var refusedError *researcherrors.ErrPageFetchRefused
	if errors.As(err, &refusedError) {
		outcome, detail := sourceOutcomeForRefusal(refusedError)
		return quoteSourcePage{failedOutcome: outcome, failureDetail: detail}, nil
	}
	run.networkFailures++
	if !run.anyFetchSucceeded && run.networkFailures >= maximumNetworkFailuresWithoutSuccess {
		return quoteSourcePage{}, service.abortRun(quoteNetworkAbortReason, err)
	}
	return quoteSourcePage{failedOutcome: SourceOutcomeFetchFailed, failureDetail: quoteFetchNetworkDetail}, nil
}

// judgeQuoteSupport asks the judge whether a found quote supports the claim, once per claim text, quote and
// URL in a run (R14). Three judge failures in a row stop the run (R25).
func (service *quoteVerifierService) judgeQuoteSupport(ctx context.Context, run *quoteVerificationRun, claim researchmodels.Claim, source researchmodels.ClaimSource, excerpt string) (judgedQuoteSupport, error) {
	judgeKey := claim.Claim + quoteJudgeKeySeparator + source.Quote + quoteJudgeKeySeparator + source.URL
	if earlier, judged := run.judgedSources[judgeKey]; judged {
		return earlier, nil
	}
	judged := service.askJudge(ctx, run.runID, claim, source, excerpt)
	if ctx.Err() != nil {
		return judgedQuoteSupport{}, service.cancelRun(ctx.Err())
	}
	run.consecutiveJudgeFailures++
	if judged.outcome != SourceOutcomeJudgeError {
		run.consecutiveJudgeFailures = 0
	}
	if run.consecutiveJudgeFailures >= maximumConsecutiveJudgeFailures {
		return judgedQuoteSupport{}, service.abortRun(quoteJudgeAbortReason, judged.failure)
	}
	run.judgedSources[judgeKey] = judged
	return judged, nil
}

// askJudge makes one judge call with the fixed rubric and the untrusted text only inside the materials (R16).
// Any error or malformed verdict is a judge error.
func (service *quoteVerifierService) askJudge(ctx context.Context, runID string, claim researchmodels.Claim, source researchmodels.ClaimSource, excerpt string) judgedQuoteSupport {
	materialsJSON, err := encodeQuoteSupportMaterials(quoteSupportMaterials{
		Claim: claim.Claim, Quote: source.Quote, SourceURL: source.URL, PageExcerpt: excerpt,
	})
	if err != nil {
		return judgedQuoteSupport{outcome: SourceOutcomeJudgeError, failure: err}
	}
	result, err := service.judgeAdapter.Judge(ctx, judgeadapters.JudgeRequest{
		RunID:            runID,
		RubricText:       assets.QuoteSupportRubric,
		MaterialsJSON:    materialsJSON,
		OutputSchemaJSON: json.RawMessage(assets.QuoteSupportVerdictSchemaJSON),
		Model:            service.settings.HelperModel,
	})
	if err != nil {
		return judgedQuoteSupport{outcome: SourceOutcomeJudgeError, failure: err}
	}
	verdict, valid := parseQuoteSupportVerdict(result.VerdictJSON)
	if !valid {
		return judgedQuoteSupport{outcome: SourceOutcomeJudgeError, fellBack: result.FellBack}
	}
	return judgedQuoteSupport{outcome: sourceOutcomeForVerdict(verdict), fellBack: result.FellBack}
}

// encodeQuoteSupportMaterials writes the materials as compact JSON without HTML escaping, so "<" and "&"
// reach the judge as they are.
func encodeQuoteSupportMaterials(materials quoteSupportMaterials) (json.RawMessage, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(materials); err != nil {
		return nil, err
	}
	return json.RawMessage(bytes.TrimSpace(buffer.Bytes())), nil
}

// quotePageExcerpt returns the match with up to pageExcerptRadius characters on each side.
func quotePageExcerpt(normalizedPage string, matchStart int, matchEnd int) string {
	excerptStart := matchStart
	for count := 0; count < pageExcerptRadius && excerptStart > 0; count++ {
		_, size := utf8.DecodeLastRuneInString(normalizedPage[:excerptStart])
		excerptStart -= size
	}
	excerptEnd := matchEnd
	for count := 0; count < pageExcerptRadius && excerptEnd < len(normalizedPage); count++ {
		_, size := utf8.DecodeRuneInString(normalizedPage[excerptEnd:])
		excerptEnd += size
	}
	return normalizedPage[excerptStart:excerptEnd]
}

// claimRecencyDates returns the published dates of the supported sources, or of every source when none is supported.
func claimRecencyDates(claim researchmodels.Claim, sourceChecks []SourceCheck) []string {
	supportedDates := []string{}
	allDates := []string{}
	for index, source := range claim.Sources {
		allDates = append(allDates, source.Published)
		if sourceChecks[index].Outcome == SourceOutcomeSupported {
			supportedDates = append(supportedDates, source.Published)
		}
	}
	if len(supportedDates) > 0 {
		return supportedDates
	}
	return allDates
}

// mergeCheckedClaims replaces saved claims with the checked ones of the same id, in place, and appends
// checked claims with new ids in input order.
func mergeCheckedClaims(savedClaims []researchmodels.Claim, checkedClaims []researchmodels.Claim) []researchmodels.Claim {
	mergedClaims := append([]researchmodels.Claim{}, savedClaims...)
	positionByID := map[string]int{}
	for index, claim := range mergedClaims {
		positionByID[claim.ID] = index
	}
	for _, checkedClaim := range checkedClaims {
		if position, saved := positionByID[checkedClaim.ID]; saved {
			mergedClaims[position] = checkedClaim
			continue
		}
		positionByID[checkedClaim.ID] = len(mergedClaims)
		mergedClaims = append(mergedClaims, checkedClaim)
	}
	return mergedClaims
}

// quoteSourceHost returns the host name of a URL, or "" when it does not parse. Only the host is ever logged.
func quoteSourceHost(pageURL string) string {
	parsedURL, err := url.Parse(pageURL)
	if err != nil {
		return ""
	}
	return parsedURL.Hostname()
}

// isHTTPSQuoteSource reports whether a URL uses https.
func isHTTPSQuoteSource(pageURL string) bool {
	parsedURL, err := url.Parse(pageURL)
	return err == nil && parsedURL.Scheme == quoteSourceHTTPSScheme
}

// failRun logs a failure by its error code only (error texts can hold URLs) and returns it.
func (service *quoteVerifierService) failRun(err error) error {
	// shared.PolicyErrorCode is shared with the use-policy feature (shared/use_policy_service.go); it reads ErrorCode() of any error.
	service.logger.Error("quote verification failed", "error_code", shared.PolicyErrorCode(err))
	return err
}

// abortRun logs one warning and returns ErrQuoteVerificationAborted (exit 9).
func (service *quoteVerifierService) abortRun(reason string, err error) error {
	service.logger.Warn("quote verification aborted", "reason", reason)
	return researcherrors.NewErrQuoteVerificationAborted(reason, err)
}

// cancelRun logs one warning and returns ErrQuoteVerificationCancelled (exit 10).
func (service *quoteVerifierService) cancelRun(err error) error {
	service.logger.Warn("quote verification cancelled")
	return researcherrors.NewErrQuoteVerificationCancelled(err)
}
