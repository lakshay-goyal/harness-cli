package research

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"sync"

	"harness_cli/internal/adapters/webadapters"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/types"
)

// pageReadMaterial is the saved text, title and heading links of one page, shared by all questions of a run.
type pageReadMaterial struct {
	requestedURL string
	finalURL     string
	title        string
	extractor    string
	text         string
	headingLinks []types.HeadingLink
}

// pageReadCall is one page fetch in progress, so concurrent questions wait for one download.
type pageReadCall struct {
	done chan struct{}
}

type pageReaderService struct {
	fetcher   types.WebFetcher
	extractor types.TextExtractor
	pageCache types.PageCacheRepository
	redactor  types.EventRedactor
	mutex     sync.Mutex
	materials map[string]pageReadMaterial
	inFlight  map[string]*pageReadCall
}

// NewPageReader builds the shared safe page reader used by read_page and the quote cache.
func NewPageReader(fetcher types.WebFetcher, extractor types.TextExtractor, pageCache types.PageCacheRepository,
	redactor types.EventRedactor) types.PageReader {
	return &pageReaderService{fetcher: fetcher, extractor: extractor, pageCache: pageCache, redactor: redactor,
		materials: map[string]pageReadMaterial{}, inFlight: map[string]*pageReadCall{}}
}

// ReadPage returns the best paragraphs for question from the saved copy, or fetches the page once.
func (reader *pageReaderService) ReadPage(ctx context.Context, pageURL string, question string) (types.ReadPageResult, error) {
	material, err := reader.pageMaterial(ctx, pageURL)
	if err != nil {
		return types.ReadPageResult{}, err
	}
	return buildResultFromMaterial(material, question), nil
}

// ReadSavedPage returns the best paragraphs only from the in-memory or saved cache. It never fetches a page,
// so a model cannot cause a download outside the gate and budget.
func (reader *pageReaderService) ReadSavedPage(ctx context.Context, pageURL string, question string) (types.ReadPageResult, bool, error) {
	if err := ctx.Err(); err != nil {
		return types.ReadPageResult{}, false, err
	}
	key := researchrepositories.PageCacheFileName(pageURL)
	if material, found := reader.savedMaterial(key); found {
		return buildResultFromMaterial(material, question), true, nil
	}
	material, found, err := reader.loadSavedMaterial(pageURL)
	if err != nil || !found {
		return types.ReadPageResult{}, false, err
	}
	reader.mutex.Lock()
	reader.materials[key] = material
	reader.mutex.Unlock()
	return buildResultFromMaterial(material, question), true, nil
}

// pageMaterial loads a page from memory, the saved cache, or one download, sharing all of them.
func (reader *pageReaderService) pageMaterial(ctx context.Context, pageURL string) (pageReadMaterial, error) {
	key := researchrepositories.PageCacheFileName(pageURL)
	if material, found := reader.savedMaterial(key); found {
		return material, nil
	}
	for {
		reader.mutex.Lock()
		if material, found := reader.materials[key]; found {
			reader.mutex.Unlock()
			return material, nil
		}
		if call, busy := reader.inFlight[key]; busy {
			reader.mutex.Unlock()
			select {
			case <-call.done:
				continue
			case <-ctx.Done():
				return pageReadMaterial{}, ctx.Err()
			}
		}
		call := &pageReadCall{done: make(chan struct{})}
		reader.inFlight[key] = call
		reader.mutex.Unlock()
		material, err := reader.loadOrFetch(ctx, pageURL)
		reader.mutex.Lock()
		if err == nil {
			reader.materials[key] = material
		}
		delete(reader.inFlight, key)
		close(call.done)
		reader.mutex.Unlock()
		return material, err
	}
}

// savedMaterial returns an already loaded material under the lock.
func (reader *pageReaderService) savedMaterial(key string) (pageReadMaterial, bool) {
	reader.mutex.Lock()
	defer reader.mutex.Unlock()
	material, found := reader.materials[key]
	return material, found
}

// loadOrFetch reads the saved copy of a page, or fetches, extracts and saves it.
func (reader *pageReaderService) loadOrFetch(ctx context.Context, pageURL string) (pageReadMaterial, error) {
	material, found, err := reader.loadSavedMaterial(pageURL)
	if err != nil || found {
		return material, err
	}
	return reader.fetchAndSave(ctx, pageURL)
}

// loadSavedMaterial reads the saved text and optional title/links of a page without any network call.
func (reader *pageReaderService) loadSavedMaterial(pageURL string) (pageReadMaterial, bool, error) {
	if reader.pageCache == nil {
		return pageReadMaterial{}, false, nil
	}
	cachedText, err := reader.pageCache.FindPageText(pageURL)
	if errors.Is(err, fs.ErrNotExist) {
		return pageReadMaterial{}, false, nil
	}
	if err != nil {
		return pageReadMaterial{}, false, researcherrors.NewErrLoadingPageCache(pageURL, err)
	}
	material, err := reader.cachedMaterial(pageURL, cachedText)
	if err != nil {
		return pageReadMaterial{}, false, err
	}
	return material, true, nil
}

// cachedMaterial builds material from a saved plain text page and its saved metadata.
func (reader *pageReaderService) cachedMaterial(pageURL string, cachedText string) (pageReadMaterial, error) {
	finalURL, err := reader.cachedFinalURL(pageURL)
	if err != nil {
		return pageReadMaterial{}, err
	}
	material := pageReadMaterial{requestedURL: pageURL, finalURL: finalURL, text: cachedText, extractor: QuotePageExtractorCache}
	if reader.pageCache == nil {
		return material, nil
	}
	metadata, found, err := reader.pageCache.FindPageMetadata(pageURL)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return pageReadMaterial{}, researcherrors.NewErrLoadingPageCache(pageURL, err)
	}
	if !found {
		return material, nil
	}
	title, links := webadapters.LimitReadPageMetadata(metadata.Title, metadata.HeadingLinks)
	material.title = title
	material.headingLinks = links
	if metadata.Extractor != "" {
		material.extractor = metadata.Extractor
	}
	return material, nil
}

// cachedFinalURL returns the saved final URL of a page, or the requested URL when none is saved.
func (reader *pageReaderService) cachedFinalURL(pageURL string) (string, error) {
	if reader.pageCache == nil {
		return pageURL, nil
	}
	savedURL, err := reader.pageCache.FindPageFinalURL(pageURL)
	if err == nil && strings.TrimSpace(savedURL) != "" {
		return savedURL, nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", researcherrors.NewErrLoadingPageCache(pageURL, err)
	}
	return pageURL, nil
}

// fetchAndSave downloads one page with the shared WebFetcher limits, extracts, redacts and caches it.
func (reader *pageReaderService) fetchAndSave(ctx context.Context, pageURL string) (pageReadMaterial, error) {
	if reader.fetcher == nil || reader.extractor == nil {
		return pageReadMaterial{}, researcherrors.NewErrResearchInternal("page_reader", errors.New("web fetcher or text extractor is missing"))
	}
	fetchedPage, err := reader.fetcher.Fetch(ctx, pageURL)
	if err != nil {
		return pageReadMaterial{}, err
	}
	extracted, err := reader.extractor.Extract(ctx, fetchedPage)
	if err != nil {
		return pageReadMaterial{}, err
	}
	material, err := cleanAndSavePageMaterial(pageURL, fetchedPage, extracted, reader.pageCache, reader.redactor)
	if err != nil {
		return pageReadMaterial{}, researcherrors.NewErrSavingPageCache(pageURL, err)
	}
	return material, nil
}

// cleanAndSavePageMaterial redacts a fetched page, bounds its title and heading links, saves final URL, text and
// metadata together, and returns the material used by both the page reader and quote verifier cache.
func cleanAndSavePageMaterial(pageURL string, fetchedPage types.FetchedPage, extracted types.ExtractedText,
	pageCache types.PageCacheRepository, redactor types.EventRedactor) (pageReadMaterial, error) {
	finalURL := fetchedPage.FinalURL
	if finalURL == "" {
		finalURL = pageURL
	}
	cleanedFinalURL := redactPageText(redactor, finalURL)
	cleanedText := redactPageText(redactor, extracted.Text)
	cleanedTitle := redactPageText(redactor, extracted.Title)
	headingLinks := []types.HeadingLink{}
	if fetchedPage.MediaType == webadapters.MediaTypeHTML || fetchedPage.MediaType == webadapters.MediaTypeXHTML {
		headingLinks = webadapters.ExtractHeadingLinks(cleanedFinalURL, fetchedPage.Content)
	}
	for index := range headingLinks {
		headingLinks[index].Title = redactPageText(redactor, headingLinks[index].Title)
		headingLinks[index].URL = redactPageText(redactor, headingLinks[index].URL)
	}
	cleanedTitle, headingLinks = webadapters.LimitReadPageMetadata(cleanedTitle, headingLinks)
	metadata := types.PageCacheMetadata{Title: cleanedTitle, Extractor: extracted.Extractor, HeadingLinks: headingLinks}
	if pageCache != nil {
		if err := pageCache.SavePageFinalURL(pageURL, cleanedFinalURL); err != nil {
			return pageReadMaterial{}, err
		}
		if err := pageCache.SavePageText(pageURL, cleanedText); err != nil {
			return pageReadMaterial{}, err
		}
		if err := pageCache.SavePageMetadata(pageURL, metadata); err != nil {
			return pageReadMaterial{}, err
		}
	}
	return pageReadMaterial{requestedURL: pageURL, finalURL: cleanedFinalURL, title: cleanedTitle,
		extractor: extracted.Extractor, text: cleanedText, headingLinks: headingLinks}, nil
}

// buildResultFromMaterial turns saved material and a question into numbered word-for-word paragraphs.
func buildResultFromMaterial(material pageReadMaterial, question string) types.ReadPageResult {
	page := types.FetchedPage{RequestedURL: material.requestedURL, FinalURL: material.finalURL,
		MediaType: webadapters.MediaTypePlainText, Content: material.text}
	extracted := types.ExtractedText{Text: material.text, Title: material.title, Extractor: material.extractor}
	result := webadapters.BuildReadPageResult(page, extracted, question)
	result.HeadingLinks = append([]types.HeadingLink{}, material.headingLinks...)
	webadapters.FitReadPageResult(&result)
	return result
}

// ReadPageWithOfficialFallback reads pageURL; when it has no readable text or fails, it tries the next official
// link, so a page that needs JavaScript never stops the question.
func ReadPageWithOfficialFallback(ctx context.Context, reader types.PageReader, pageURL string, officialURLs []string, question string) (types.ReadPageResult, error) {
	candidates := []string{pageURL}
	seen := map[string]bool{pageURL: true}
	for _, officialURL := range officialURLs {
		if !seen[officialURL] {
			seen[officialURL] = true
			candidates = append(candidates, officialURL)
		}
	}
	var lastResult types.ReadPageResult
	var lastError error
	for _, candidate := range candidates {
		result, err := reader.ReadPage(ctx, candidate, question)
		if err != nil {
			lastError = err
			continue
		}
		if !result.Unreadable {
			return result, nil
		}
		lastResult = result
	}
	if lastResult.Unreadable {
		return lastResult, nil
	}
	if lastError != nil {
		return types.ReadPageResult{}, lastError
	}
	return types.ReadPageResult{RequestedURL: pageURL, Unreadable: true, Message: webadapters.FormatReadPage(types.ReadPageResult{Unreadable: true})}, nil
}

// searchCall is one search in progress, so concurrent identical queries wait for one search.
type searchCall struct {
	done    chan struct{}
	results []types.WebSearchResult
	err     error
}

// ResearchToolbox runs Forge's own read_page and search_web tools for one research run. It keeps one saved
// search list and shares the PageReader's page list, so the same search or page is loaded once (S10-026).
type ResearchToolbox struct {
	reader       types.PageReader
	searcher     types.WebSearcher
	officialURLs []string
	mutex        sync.Mutex
	searches     map[string][]types.WebSearchResult
	searchCalls  map[string]*searchCall
	savedPages   map[string]types.ReadPageResult
}

// NewResearchToolbox builds the tool executor of one research run.
func NewResearchToolbox(reader types.PageReader, searcher types.WebSearcher, officialURLs []string) *ResearchToolbox {
	return &ResearchToolbox{reader: reader, searcher: searcher, officialURLs: append([]string{}, officialURLs...),
		searches: map[string][]types.WebSearchResult{}, searchCalls: map[string]*searchCall{},
		savedPages: map[string]types.ReadPageResult{}}
}

// Execute runs one Forge tool call and returns the text the model reads.
func (toolbox *ResearchToolbox) Execute(ctx context.Context, toolName string, inputJSON json.RawMessage) (string, error) {
	switch toolName {
	case "read_page":
		return toolbox.readPage(ctx, inputJSON)
	case "search_web":
		return toolbox.searchWeb(ctx, inputJSON)
	default:
		return "", sharederrors.NewErrInvalidInput("tool_name", fmt.Sprintf("unsupported Forge tool %q", toolName))
	}
}

// readPage parses {url, question}, reads the saved copy or page and formats numbered paragraphs.
func (toolbox *ResearchToolbox) readPage(ctx context.Context, inputJSON json.RawMessage) (string, error) {
	var input struct {
		URL      string `json:"url"`
		Question string `json:"question"`
	}
	if err := json.Unmarshal(inputJSON, &input); err != nil || strings.TrimSpace(input.URL) == "" {
		return "", sharederrors.NewErrInvalidInput("url", "read_page needs a url")
	}
	if toolbox.reader == nil {
		return "", researcherrors.NewErrResearchInternal("page_reader", errors.New("page reader is missing"))
	}
	result, err := ReadPageWithOfficialFallback(ctx, toolbox.reader, strings.TrimSpace(input.URL), toolbox.officialURLs, input.Question)
	if err != nil {
		return "", err
	}
	if !result.Unreadable {
		toolbox.rememberPage(result)
	}
	return webadapters.FormatReadPage(result), nil
}

// rememberPage keeps the read_page result returned to the model, keyed by requested and final URL.
func (toolbox *ResearchToolbox) rememberPage(result types.ReadPageResult) {
	toolbox.mutex.Lock()
	defer toolbox.mutex.Unlock()
	for _, pageURL := range []string{result.RequestedURL, result.FinalURL} {
		key := normalizeLookupQuestion(pageURL)
		if key != "" {
			toolbox.savedPages[key] = result
		}
	}
}

// SavedPage returns the read_page result already returned to the model for url, without any fetch.
func (toolbox *ResearchToolbox) SavedPage(pageURL string) (types.ReadPageResult, bool) {
	toolbox.mutex.Lock()
	defer toolbox.mutex.Unlock()
	result, found := toolbox.savedPages[normalizeLookupQuestion(pageURL)]
	return result, found
}

// searchWeb parses {query}, reuses an earlier search or waits for one in progress, and ranks official sites first.
func (toolbox *ResearchToolbox) searchWeb(ctx context.Context, inputJSON json.RawMessage) (string, error) {
	var input struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(inputJSON, &input); err != nil || strings.TrimSpace(input.Query) == "" {
		return "", sharederrors.NewErrInvalidInput("query", "search_web needs a query")
	}
	queryKey := normalizeLookupQuestion(input.Query)
	results, err := toolbox.searchSavedOrRun(ctx, queryKey, input.Query)
	if err != nil {
		return "", err
	}
	return webadapters.FormatSearchResults(results), nil
}

// searchSavedOrRun returns the saved search result, waits for an identical search in progress, or runs it once.
func (toolbox *ResearchToolbox) searchSavedOrRun(ctx context.Context, queryKey string, query string) ([]types.WebSearchResult, error) {
	toolbox.mutex.Lock()
	if saved, found := toolbox.searches[queryKey]; found {
		toolbox.mutex.Unlock()
		return saved, nil
	}
	if call, busy := toolbox.searchCalls[queryKey]; busy {
		toolbox.mutex.Unlock()
		select {
		case <-call.done:
			return call.results, call.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if toolbox.searcher == nil {
		toolbox.mutex.Unlock()
		return nil, sharederrors.NewErrInvalidInput("search_web", "no search provider is configured; use WebSearch and read_page")
	}
	call := &searchCall{done: make(chan struct{})}
	toolbox.searchCalls[queryKey] = call
	toolbox.mutex.Unlock()
	rawResults, err := toolbox.searcher.Search(ctx, query)
	if err == nil {
		call.results = webadapters.RankSearchResults(rawResults, toolbox.officialURLs)
	}
	call.err = err
	toolbox.mutex.Lock()
	if err == nil {
		toolbox.searches[queryKey] = call.results
	}
	delete(toolbox.searchCalls, queryKey)
	close(call.done)
	toolbox.mutex.Unlock()
	return call.results, call.err
}
