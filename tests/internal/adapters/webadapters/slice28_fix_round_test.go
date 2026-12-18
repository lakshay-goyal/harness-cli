package webadapters_test

import (
	"strings"
	"testing"

	"harness_cli/internal/adapters/webadapters"
	"harness_cli/internal/types"
)

// Fix round blocker 2: read_page stays bounded and keeps 3+ paragraphs or says unreadable for long title/links
// and multibyte text, never looping forever.
func TestSlice28FixReadPageBoundedForLongMetadataAndMultibyte(t *testing.T) {
	longTitle := strings.Repeat("Title é ", 2000)
	longURL := "https://docs.crewai.com/" + strings.Repeat("a", 4000)
	paragraphs := []string{strings.Repeat("é", 1600), strings.Repeat("ü", 1600), strings.Repeat("ö", 1600)}
	htmlContent := "<html><head><title>" + longTitle + "</title></head><body>" +
		strings.Join([]string{
			"<p>" + paragraphs[0] + "</p>", "<p>" + paragraphs[1] + "</p>", "<p>" + paragraphs[2] + "</p>",
			"<h1 id=\"one\"><a href=\"/" + strings.Repeat("b", 3000) + "\">" + strings.Repeat("Link ", 200) + "</a></h1>",
		}, "")
	page := types.FetchedPage{RequestedURL: longURL, FinalURL: longURL, StatusCode: 200, MediaType: "text/html", Content: htmlContent}
	extracted, err := webadapters.NewTextExtractor(nil).Extract(t.Context(), page)
	if err != nil {
		t.Fatalf("extract failed: %v", err)
	}

	result := webadapters.BuildReadPageResult(page, extracted, "é ü ö")
	formatted := webadapters.FormatReadPage(result)

	if len(formatted) > webadapters.ReadPageMaxChars {
		t.Errorf("formatted read_page is %d chars, want at most %d", len(formatted), webadapters.ReadPageMaxChars)
	}
	if !result.Unreadable && len(result.Paragraphs) < webadapters.ReadPageMinParagraphs {
		t.Errorf("expected at least 3 paragraphs or unreadable, got %d paragraphs (unreadable=%v)", len(result.Paragraphs), result.Unreadable)
	}
	if len(result.FinalURL) > 600 {
		t.Errorf("expected the URL capped, got %d runes", len([]rune(result.FinalURL)))
	}
}

// Fix minor: a host that merely spells out an official host or is a parent label is not an official site.
func TestSlice28FixOfficialSearchResultNeedsExactHostOrSubdomain(t *testing.T) {
	results := []types.WebSearchResult{
		{Title: "com", URL: "https://com/evil", Snippet: "x"},
		{Title: "suffix attack", URL: "https://docs.crewai.com.evil.example/x", Snippet: "x"},
		{Title: "official", URL: "https://docs.crewai.com/tokens", Snippet: "x"},
		{Title: "subdomain", URL: "https://api.docs.crewai.com/x", Snippet: "x"},
		{Title: "blog", URL: "https://blog.example.com/x", Snippet: "x"},
	}
	ranked := webadapters.RankSearchResults(results, []string{"https://docs.crewai.com/"})
	if len(ranked) < 2 || !strings.Contains(ranked[0].URL, "docs.crewai.com/tokens") || !strings.Contains(ranked[1].URL, "api.docs.crewai.com") {
		t.Errorf("expected official exact host and subdomain first, got %+v", ranked)
	}
}
