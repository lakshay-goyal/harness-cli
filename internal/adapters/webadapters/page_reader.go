package webadapters

import (
	"html"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"harness_cli/internal/types"
)

// The L10 read_page and search_web limits (S10 step 4).
const (
	ReadPageMinParagraphs = 3
	ReadPageMaxParagraphs = 5
	ReadPageMaxChars      = 3000
	SearchWebMaxResults   = 5
	searchShortTextRunes  = 240
	headingLinkLimit      = 8
	ReadPageMaxURLRunes   = 512
	ReadPageMaxTitleRunes = 200
	HeadingLinkTitleRunes = 160
	noReadableTextMessage = "page has no readable text"
)

var (
	htmlHeadingPattern = regexp.MustCompile(`(?is)<h([1-6])([^>]*)>(.*?)</h[1-6]>`)
	htmlAnchorPattern  = regexp.MustCompile(`(?is)<a\s+[^>]*href\s*=\s*["']([^"']+)["'][^>]*>(.*?)</a>`)
	htmlIDPattern      = regexp.MustCompile(`(?i)\bid\s*=\s*["']([^"']+)["']`)
	htmlTagPattern     = regexp.MustCompile(`(?s)<[^>]+>`)
)

// BuildReadPageResult picks the 3 to 5 paragraphs that best match the question, keeps them word for word,
// numbers them, and adds related heading links from an HTML page.
func BuildReadPageResult(page types.FetchedPage, extracted types.ExtractedText, question string) types.ReadPageResult {
	finalURL := page.FinalURL
	if finalURL == "" {
		finalURL = page.RequestedURL
	}
	result := types.ReadPageResult{
		RequestedURL: page.RequestedURL, FinalURL: finalURL, Title: extracted.Title, Extractor: extracted.Extractor,
	}
	paragraphs := pageTextParagraphs(extracted.Text)
	if len(paragraphs) == 0 {
		result.Unreadable = true
		result.Message = noReadableTextMessage
		return result
	}
	result.Paragraphs = selectBestParagraphs(paragraphs, question)
	if page.MediaType == MediaTypeHTML || page.MediaType == MediaTypeXHTML {
		result.HeadingLinks = ExtractHeadingLinks(finalURL, page.Content)
	}
	FitReadPageResult(&result)
	return result
}

// LimitReadPageMetadata bounds and cleans a page title and heading links before they are saved or returned.
func LimitReadPageMetadata(title string, links []types.HeadingLink) (string, []types.HeadingLink) {
	boundedTitle := truncateRunes(strings.Join(strings.Fields(title), " "), ReadPageMaxTitleRunes)
	boundedLinks := []types.HeadingLink{}
	seen := map[string]bool{}
	for _, link := range links {
		if len(boundedLinks) >= headingLinkLimit {
			break
		}
		link.Title = truncateRunes(strings.Join(strings.Fields(link.Title), " "), HeadingLinkTitleRunes)
		link.URL = truncateRunes(strings.TrimSpace(link.URL), ReadPageMaxURLRunes)
		if link.Title == "" || link.URL == "" || seen[link.URL] {
			continue
		}
		seen[link.URL] = true
		boundedLinks = append(boundedLinks, link)
	}
	return boundedTitle, boundedLinks
}

// pageTextParagraphs splits extracted text into non-empty paragraphs, keeping each text exactly as on the page.
func pageTextParagraphs(text string) []string {
	paragraphs := []string{}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			paragraphs = append(paragraphs, trimmed)
		}
	}
	return paragraphs
}

// selectBestParagraphs ranks paragraphs by meaningful question words, keeps the best 3 to 5 in page order.
func selectBestParagraphs(paragraphs []string, question string) []types.PageParagraph {
	questionWords := meaningfulPageWords(question)
	type scoredParagraph struct {
		index int
		score int
		text  string
	}
	scored := make([]scoredParagraph, len(paragraphs))
	for index, paragraph := range paragraphs {
		scored[index] = scoredParagraph{index: index, text: paragraph, score: paragraphQuestionScore(paragraph, questionWords)}
	}
	sort.SliceStable(scored, func(left int, right int) bool {
		if scored[left].score != scored[right].score {
			return scored[left].score > scored[right].score
		}
		return scored[left].index < scored[right].index
	})
	wanted := ReadPageMaxParagraphs
	if len(paragraphs) < wanted {
		wanted = len(paragraphs)
	}
	chosen := scored[:wanted]
	if len(chosen) < ReadPageMinParagraphs && len(paragraphs) >= ReadPageMinParagraphs {
		chosen = scored[:ReadPageMinParagraphs]
	}
	sort.SliceStable(chosen, func(left int, right int) bool { return chosen[left].index < chosen[right].index })
	result := make([]types.PageParagraph, 0, len(chosen))
	for _, paragraph := range chosen {
		result = append(result, types.PageParagraph{Number: len(result) + 1, Text: paragraph.text})
	}
	return result
}

// paragraphQuestionScore counts the distinct meaningful question words that appear in a paragraph.
func paragraphQuestionScore(paragraph string, questionWords []string) int {
	if len(questionWords) == 0 {
		return 0
	}
	paragraphWords := map[string]bool{}
	for _, word := range pageWords(paragraph) {
		paragraphWords[word] = true
	}
	score := 0
	for _, word := range questionWords {
		if paragraphWords[word] {
			score++
		}
	}
	if score > 0 && strings.Contains(strings.ToLower(paragraph), strings.ToLower(strings.TrimSpace(strings.Join(questionWords[:min(2, len(questionWords))], " ")))) {
		score += 2
	}
	return score
}

// meaningfulPageWords returns lower-case words of three or more letters that are not common stop words.
func meaningfulPageWords(text string) []string {
	stopWords := map[string]bool{"the": true, "and": true, "for": true, "how": true, "does": true, "what": true,
		"are": true, "with": true, "you": true, "this": true, "that": true, "from": true, "why": true, "when": true,
		"which": true, "who": true, "can": true, "its": true, "into": true, "has": true, "have": true}
	seen := map[string]bool{}
	words := []string{}
	for _, word := range pageWords(text) {
		if utf8.RuneCountInString(word) < 3 || stopWords[word] || seen[word] {
			continue
		}
		seen[word] = true
		words = append(words, word)
	}
	return words
}

// pageWords splits text into lower-case letter/digit words.
func pageWords(text string) []string {
	words := []string{}
	current := strings.Builder{}
	for _, character := range strings.ToLower(text) {
		if unicode.IsLetter(character) || unicode.IsDigit(character) {
			current.WriteRune(character)
			continue
		}
		if current.Len() > 0 {
			words = append(words, current.String())
			current.Reset()
		}
	}
	if current.Len() > 0 {
		words = append(words, current.String())
	}
	return words
}

// ExtractHeadingLinks lists anchors for headings and links inside them, resolved against the page URL.
func ExtractHeadingLinks(pageURL string, htmlContent string) []types.HeadingLink {
	base, _ := url.Parse(pageURL)
	links := []types.HeadingLink{}
	seen := map[string]bool{}
	for _, match := range htmlHeadingPattern.FindAllStringSubmatch(htmlContent, -1) {
		addHeadingMatchLinks(&links, seen, base, match)
		if len(links) >= headingLinkLimit {
			break
		}
	}
	return links
}

func addHeadingMatchLinks(links *[]types.HeadingLink, seen map[string]bool, base *url.URL, match []string) {
	attributes, inner := match[2], match[3]
	title := cleanHTMLText(inner)
	anchor := headingAnchor(attributes, title)
	if anchor != "" && title != "" {
		addHeadingLink(links, seen, base, title, anchor)
	}
	for _, anchorMatch := range htmlAnchorPattern.FindAllStringSubmatch(inner, -1) {
		linkTitle := cleanHTMLText(anchorMatch[2])
		if linkTitle == "" {
			linkTitle = title
		}
		if linkTitle != "" {
			addHeadingLink(links, seen, base, linkTitle, anchorMatch[1])
		}
	}
}

func headingAnchor(attributes string, title string) string {
	if idMatch := htmlIDPattern.FindStringSubmatch(attributes); len(idMatch) == 2 {
		return "#" + idMatch[1]
	}
	if title == "" {
		return ""
	}
	return "#" + headingSlug(title)
}

// addHeadingLink resolves one heading link and adds it once, up to the limit.
func addHeadingLink(links *[]types.HeadingLink, seen map[string]bool, base *url.URL, title string, href string) {
	if len(*links) >= headingLinkLimit {
		return
	}
	resolved := href
	if base != nil {
		if parsed, err := base.Parse(href); err == nil {
			resolved = parsed.String()
		}
	}
	if seen[resolved] {
		return
	}
	seen[resolved] = true
	*links = append(*links, types.HeadingLink{Title: title, URL: resolved})
}

// cleanHTMLText strips tags and decodes entities, collapsing whitespace to single spaces.
func cleanHTMLText(content string) string {
	withoutTags := htmlTagPattern.ReplaceAllString(content, " ")
	decoded := html.UnescapeString(withoutTags)
	return strings.Join(strings.Fields(decoded), " ")
}

// headingSlug makes a lower-case hyphenated anchor from a heading title.
func headingSlug(title string) string {
	words := pageWords(title)
	return strings.Join(words, "-")
}

// FitReadPageResult bounds URLs, titles, links and paragraphs so FormatReadPage is at most 3000 characters and
// keeps at least 3 paragraphs (when the page had them) or marks the result unreadable. It always makes progress.
func FitReadPageResult(result *types.ReadPageResult) {
	if result.Unreadable {
		return
	}
	result.RequestedURL = truncateRunes(result.RequestedURL, ReadPageMaxURLRunes)
	result.FinalURL = truncateRunes(result.FinalURL, ReadPageMaxURLRunes)
	result.Title, result.HeadingLinks = LimitReadPageMetadata(result.Title, result.HeadingLinks)
	if len(result.Paragraphs) == 0 {
		markReadPageUnreadable(result)
		return
	}
	minParagraphs := ReadPageMinParagraphs
	if len(result.Paragraphs) < minParagraphs {
		minParagraphs = len(result.Paragraphs)
	}
	renumberParagraphs(result.Paragraphs)
	for step := 0; step < ReadPageMaxChars; step++ {
		formatted := FormatReadPage(*result)
		if len(formatted) <= ReadPageMaxChars {
			return
		}
		if len(result.HeadingLinks) > 0 {
			result.HeadingLinks = result.HeadingLinks[:len(result.HeadingLinks)-1]
			continue
		}
		if len(result.Paragraphs) > minParagraphs {
			longest := longestParagraphIndex(result.Paragraphs)
			result.Paragraphs = append(result.Paragraphs[:longest], result.Paragraphs[longest+1:]...)
			renumberParagraphs(result.Paragraphs)
			continue
		}
		longest := longestParagraphIndex(result.Paragraphs)
		if longest < 0 || !trimParagraphOnce(&result.Paragraphs[longest], len(formatted)-ReadPageMaxChars) {
			markReadPageUnreadable(result)
			return
		}
	}
	markReadPageUnreadable(result)
}

// trimParagraphOnce shortens one paragraph monotonically by at least one rune, preferring a word boundary.
func trimParagraphOnce(paragraph *types.PageParagraph, excessBytes int) bool {
	runes := []rune(paragraph.Text)
	if len(runes) <= 1 {
		return false
	}
	reduce := excessBytes
	if reduce < 1 {
		reduce = 1
	}
	target := len(runes) - reduce
	if target >= len(runes) {
		target = len(runes) - 1
	}
	if target < 1 {
		target = 1
	}
	trimmed := trimAtWordBoundary(paragraph.Text, target)
	if trimmed == "" {
		trimmed = string(runes[:target])
	}
	if trimmed == paragraph.Text {
		trimmed = string(runes[:target])
	}
	paragraph.Text = trimmed
	return true
}

// markReadPageUnreadable turns an over-limit or empty result into an honest unreadable page.
func markReadPageUnreadable(result *types.ReadPageResult) {
	result.Unreadable = true
	result.Message = noReadableTextMessage
	result.Paragraphs = nil
	result.HeadingLinks = nil
}

// truncateRunes cuts text to at most maxRunes characters, never inside a character.
func truncateRunes(text string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	return string([]rune(text)[:maxRunes])
}

// longestParagraphIndex returns the index of the longest paragraph text, or -1 when there are none.
func longestParagraphIndex(paragraphs []types.PageParagraph) int {
	longest := -1
	for index, paragraph := range paragraphs {
		if longest < 0 || len(paragraph.Text) > len(paragraphs[longest].Text) {
			longest = index
		}
	}
	return longest
}

// trimAtWordBoundary cuts text to at most maxRunes runes, never inside a character, preferring a space.
func trimAtWordBoundary(text string, maxRunes int) string {
	if utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	runes := []rune(text)
	cut := string(runes[:maxRunes])
	if space := strings.LastIndex(cut, " "); space > 0 {
		cut = cut[:space]
	}
	return strings.TrimSpace(cut)
}

// renumberParagraphs numbers paragraphs 1, 2, 3 in page order after one is dropped.
func renumberParagraphs(paragraphs []types.PageParagraph) {
	for index := range paragraphs {
		paragraphs[index].Number = index + 1
	}
}

// FormatReadPage formats a read_page result: numbered paragraphs word for word plus related heading links.
func FormatReadPage(result types.ReadPageResult) string {
	if result.Unreadable {
		return unreadablePageMessage(result.Message)
	}
	lines := formatReadPageHeader(result)
	if len(result.Paragraphs) > 0 {
		lines = append(lines, "")
	}
	for _, paragraph := range result.Paragraphs {
		lines = append(lines, paragraphNumberLine(paragraph))
	}
	return appendReadPageHeadingLines(lines, result.HeadingLinks)
}

func unreadablePageMessage(message string) string {
	if message == "" {
		return noReadableTextMessage
	}
	return message
}

func formatReadPageHeader(result types.ReadPageResult) []string {
	lines := []string{}
	finalURL := truncateRunes(result.FinalURL, ReadPageMaxURLRunes)
	title := truncateRunes(result.Title, ReadPageMaxTitleRunes)
	if finalURL != "" {
		lines = append(lines, "URL: "+finalURL)
	}
	if title != "" {
		lines = append(lines, "Title: "+title)
	}
	return lines
}

func appendReadPageHeadingLines(lines []string, links []types.HeadingLink) string {
	if len(links) == 0 {
		return strings.Join(lines, "\n")
	}
	lines = append(lines, "", "Related headings:")
	for _, link := range links {
		if link.Title != "" && link.URL != "" {
			lines = append(lines, "- "+truncateRunes(link.Title, HeadingLinkTitleRunes)+": "+truncateRunes(link.URL, ReadPageMaxURLRunes))
		}
		if len(strings.Join(lines, "\n")) > ReadPageMaxChars {
			break
		}
	}
	return strings.Join(lines, "\n")
}

// paragraphNumberLine renders one numbered paragraph.
func paragraphNumberLine(paragraph types.PageParagraph) string {
	return strconv.Itoa(paragraph.Number) + ". " + paragraph.Text
}

// QuoteForParagraph returns the exact paragraph text of a read_page result, for Go to copy as the claim quote.
func QuoteForParagraph(result types.ReadPageResult, number int) (string, bool) {
	for _, paragraph := range result.Paragraphs {
		if paragraph.Number == number && strings.TrimSpace(paragraph.Text) != "" {
			return paragraph.Text, true
		}
	}
	return "", false
}

// RankSearchResults orders official sites first, removes duplicate URLs and keeps at most five results.
func RankSearchResults(results []types.WebSearchResult, officialURLs []string) []types.WebSearchResult {
	officialHosts := []string{}
	for _, officialURL := range officialURLs {
		if parsed, err := url.Parse(officialURL); err == nil && parsed.Hostname() != "" {
			officialHosts = append(officialHosts, strings.ToLower(parsed.Hostname()))
		}
	}
	official := []types.WebSearchResult{}
	other := []types.WebSearchResult{}
	seen := map[string]bool{}
	for _, result := range results {
		if result.URL == "" || seen[result.URL] {
			continue
		}
		seen[result.URL] = true
		result.Snippet = trimAtWordBoundary(strings.TrimSpace(result.Snippet), searchShortTextRunes)
		if isOfficialSearchResult(result.URL, officialHosts) {
			official = append(official, result)
			continue
		}
		other = append(other, result)
	}
	official = append(official, other...)
	ranked := official
	if len(ranked) > SearchWebMaxResults {
		ranked = ranked[:SearchWebMaxResults]
	}
	return ranked
}

// isOfficialSearchResult reports whether a result URL belongs to an official site.
func isOfficialSearchResult(resultURL string, officialHosts []string) bool {
	parsed, err := url.Parse(resultURL)
	if err != nil {
		return false
	}
	resultHost := strings.ToLower(parsed.Hostname())
	for _, officialHost := range officialHosts {
		if resultHost == officialHost || strings.HasSuffix(resultHost, "."+officialHost) {
			return true
		}
	}
	return false
}

// FormatSearchResults prints search_web results as title, link and short text, with no summary.
func FormatSearchResults(results []types.WebSearchResult) string {
	lines := []string{}
	for index, result := range results {
		if index > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, result.Title, result.URL)
		if result.Snippet != "" {
			lines = append(lines, result.Snippet)
		}
	}
	return strings.Join(lines, "\n")
}
