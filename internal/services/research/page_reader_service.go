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

// pageReadMaterial is the saved text and heading links of one page, shared by all questions of a run.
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

// pageMaterial loads a page from memory, the saved cache, or one download, sharing all of them.
func (reader *pageReaderService) pageMaterial(ctx context.Context, pageURL string) (pageReadMaterial, error) {
	key := researchrepositories.PageCacheFileName(pageURL)
	if material, found := reader.savedMaterial(key); found {
		return material, nil
	}
	// Start or wait for one download of the same page.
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
	if reader.pageCache != nil {
		cachedText, err := reader.pageCache.FindPageText(pageURL)
		if err == nil {
			return reader.cachedMaterial(pageURL, cachedText)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return pageReadMaterial{}, researcherrors.NewErrLoadingPageCache(pageURL, err)
		}
	}
	return reader.fetchAndSave(ctx, pageURL)
}

// cachedMaterial builds material from a saved plain text page.
func (reader *pageReaderService) cachedMaterial(pageURL string, cachedText string) (pageReadMaterial, error) {
	finalURL := pageURL
	if reader.pageCache != nil {
		savedURL, err := reader.pageCache.FindPageFinalURL(pageURL)
		if err == nil && strings.TrimSpace(savedURL) != "" {
			finalURL = savedURL
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return pageReadMaterial{}, researcherrors.NewErrLoadingPageCache(pageURL, err)
		}
	}
	return pageReadMaterial{requestedURL: pageURL, finalURL: finalURL, text: cachedText, extractor: QuotePageExtractorCache}, nil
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
	finalURL := fetchedPage.FinalURL
	if finalURL == "" {
		finalURL = pageURL
	}
	cleanedFinalURL := redactPageText(reader.redactor, finalURL)
	cleanedText := redactPageText(reader.redactor, extracted.Text)
	if reader.pageCache != nil {
		if err := reader.pageCache.SavePageFinalURL(pageURL, cleanedFinalURL); err != nil {
			return pageReadMaterial{}, researcherrors.NewErrSavingPageCache(pageURL, err)
		}
		if err := reader.pageCache.SavePageText(pageURL, cleanedText); err != nil {
			return pageReadMaterial{}, researcherrors.NewErrSavingPageCache(pageURL, err)
		}
	}
	material := pageReadMaterial{requestedURL: pageURL, finalURL: cleanedFinalURL, title: extracted.Title,
		extractor: extracted.Extractor, text: cleanedText}
	if fetchedPage.MediaType == webadapters.MediaTypeHTML || fetchedPage.MediaType == webadapters.MediaTypeXHTML {
		material.headingLinks = webadapters.ExtractHeadingLinks(cleanedFinalURL, fetchedPage.Content)
	}
	return material, nil
}

// buildResultFromMaterial turns saved material and a question into numbered word-for-word paragraphs.
func buildResultFromMaterial(material pageReadMaterial, question string) types.ReadPageResult {
	page := types.FetchedPage{RequestedURL: material.requestedURL, FinalURL: material.finalURL,
		MediaType: webadapters.MediaTypePlainText, Content: material.text}
	extracted := types.ExtractedText{Text: material.text, Title: material.title, Extractor: material.extractor}
	result := webadapters.BuildReadPageResult(page, extracted, question)
	result.HeadingLinks = append([]types.HeadingLink{}, material.headingLinks...)
	fitReadPageResultWithLinks(&result)
	return result
}

// fitReadPageResultWithLinks keeps the formatted result within 3000 chars including saved heading links.
func fitReadPageResultWithLinks(result *types.ReadPageResult) {
	for len(webadapters.FormatReadPage(*result)) > webadapters.ReadPageMaxChars && len(result.Paragraphs) > 0 {
		last := len(result.Paragraphs) - 1
		text := result.Paragraphs[last].Text
		if len(text) > 20 {
			result.Paragraphs[last].Text = trimPageText(text, len(webadapters.FormatReadPage(*result))-webadapters.ReadPageMaxChars)
			continue
		}
		result.Paragraphs = result.Paragraphs[:last]
	}
}

// trimPageText cuts text by runes at a word boundary so the formatted result fits.
func trimPageText(text string, excessBytes int) string {
	if excessBytes <= 0 {
		return text
	}
	runes := []rune(text)
	target := len(runes) - excessBytes - 1
	if target < 16 {
		return text
	}
	if target > len(runes) {
		target = len(runes)
	}
	cut := strings.TrimSpace(string(runes[:target]))
	if space := strings.LastIndex(cut, " "); space > 0 {
		cut = strings.TrimSpace(cut[:space])
	}
	return cut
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

// ResearchToolbox runs Forge's own read_page and search_web tools for one research run. It keeps one saved
// search list and shares the PageReader's page list, so the same search or page is loaded once (S10-026).
type ResearchToolbox struct {
	reader       types.PageReader
	searcher     types.WebSearcher
	officialURLs []string
	mutex        sync.Mutex
	searches     map[string][]types.WebSearchResult
}

// NewResearchToolbox builds the tool executor of one research run.
func NewResearchToolbox(reader types.PageReader, searcher types.WebSearcher, officialURLs []string) *ResearchToolbox {
	return &ResearchToolbox{reader: reader, searcher: searcher, officialURLs: append([]string{}, officialURLs...),
		searches: map[string][]types.WebSearchResult{}}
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
	return webadapters.FormatReadPage(result), nil
}

// searchWeb parses {query}, reuses an earlier search and ranks at most five results official sites first.
func (toolbox *ResearchToolbox) searchWeb(ctx context.Context, inputJSON json.RawMessage) (string, error) {
	var input struct {
		Query string `json:"query"`
	}
	if err := json.Unmarshal(inputJSON, &input); err != nil || strings.TrimSpace(input.Query) == "" {
		return "", sharederrors.NewErrInvalidInput("query", "search_web needs a query")
	}
	queryKey := normalizeLookupQuestion(input.Query)
	toolbox.mutex.Lock()
	saved, found := toolbox.searches[queryKey]
	toolbox.mutex.Unlock()
	if !found {
		if toolbox.searcher == nil {
			return "", sharederrors.NewErrInvalidInput("search_web", "no search provider is configured; use WebSearch and read_page")
		}
		results, err := toolbox.searcher.Search(ctx, input.Query)
		if err != nil {
			return "", err
		}
		saved = webadapters.RankSearchResults(results, toolbox.officialURLs)
		toolbox.mutex.Lock()
		toolbox.searches[queryKey] = saved
		toolbox.mutex.Unlock()
	}
	return webadapters.FormatSearchResults(saved), nil
}
