package webadapters_test

import (
	"strings"
	"testing"

	"harness_cli/internal/adapters/webadapters"
	"harness_cli/internal/types"
)

// T2: read_page keeps 3 to 5 numbered paragraphs word for word, caps at 3000 chars and lists heading links.
func TestSlice28ReadPageSelectsWordForWordNumberedParagraphsAndHeadings(t *testing.T) {
	paragraphs := []string{
		"Alpha paragraph about sending email reports with one click unsubscribe.",
		"Beta paragraph about feed dates and parsing an RSS item.",
		"CrewAI returns used tokens in the result token_usage field of a crew run.",
		"Delta paragraph about retry limits and idempotency keys for sends.",
		"Epsilon paragraph about approval steps and the resume checkpoint.",
		"Zeta paragraph about logging failures without secrets.",
	}
	htmlContent := "<html><head><title>Guide</title></head><body>" +
		"<h1 id=\"overview\">Overview</h1><a href=\"/docs/tokens#usage\">Used tokens</a>" +
		"<h2 id=\"tokens\">How CrewAI returns used tokens</h2><p>" + paragraphs[2] + "</p>" +
		"<p>" + paragraphs[0] + "</p><p>" + paragraphs[1] + "</p><p>" + paragraphs[3] + "</p>" +
		"<p>" + paragraphs[4] + "</p><p>" + paragraphs[5] + "</p></body></html>"
	page := types.FetchedPage{RequestedURL: "https://docs.crewai.com/guide", FinalURL: "https://docs.crewai.com/guide",
		StatusCode: 200, MediaType: "text/html", Content: htmlContent}
	extracted, err := webadapters.NewTextExtractor(nil).Extract(t.Context(), page)
	if err != nil {
		t.Fatalf("extract failed: %v", err)
	}
	question := "How does CrewAI return used tokens?"

	result := webadapters.BuildReadPageResult(page, extracted, question)
	formatted := webadapters.FormatReadPage(result)

	if result.Unreadable || len(result.Paragraphs) < 3 || len(result.Paragraphs) > 5 {
		t.Fatalf("expected 3 to 5 readable paragraphs, got %d (unreadable=%v)", len(result.Paragraphs), result.Unreadable)
	}
	if len(formatted) > 3000 {
		t.Errorf("read_page result is %d chars, want at most 3000", len(formatted))
	}
	for index, paragraph := range result.Paragraphs {
		if paragraph.Number != index+1 {
			t.Errorf("paragraph %d has number %d", index, paragraph.Number)
		}
		if !strings.Contains(extracted.Text, paragraph.Text) {
			t.Errorf("paragraph %q is not word for word on the saved page", paragraph.Text)
		}
		if !strings.Contains(formatted, paragraph.Text) {
			t.Errorf("formatted result misses paragraph %q", paragraph.Text)
		}
	}
	quote, ok := webadapters.QuoteForParagraph(result, 1)
	if !ok || quote != result.Paragraphs[0].Text || !strings.Contains(extracted.Text, quote) {
		t.Errorf("expected paragraph 1 quote from the page, got %q ok=%v", quote, ok)
	}
	foundRelated := false
	for _, link := range result.HeadingLinks {
		if strings.Contains(link.URL, "docs.crewai.com") && (strings.Contains(strings.ToLower(link.Title), "token") || strings.Contains(link.URL, "#tokens")) {
			foundRelated = true
		}
	}
	if !foundRelated {
		t.Errorf("expected a related heading link to the tokens heading, got %+v", result.HeadingLinks)
	}
}

// T2: an unreadable page says so and search_web keeps at most 5 results, official sites first, no summary.
func TestSlice28UnreadablePageAndOfficialFirstSearch(t *testing.T) {
	page := types.FetchedPage{RequestedURL: "https://example.com/empty", StatusCode: 200, MediaType: "text/html", Content: "<html><head></head><body><script>x()</script></body></html>"}
	extracted, err := webadapters.NewTextExtractor(nil).Extract(t.Context(), page)
	if err != nil {
		t.Fatalf("extract failed: %v", err)
	}
	result := webadapters.BuildReadPageResult(page, extracted, "How does it work?")
	if !result.Unreadable || !strings.Contains(result.Message, "no readable text") {
		t.Errorf("expected an unreadable page message, got %+v", result)
	}
	if formatted := webadapters.FormatReadPage(result); !strings.Contains(formatted, "no readable text") {
		t.Errorf("expected formatted message, got %q", formatted)
	}

	results := []types.WebSearchResult{
		{Title: "Blog one", URL: "https://blog.example.com/a", Snippet: "short"},
		{Title: "CrewAI docs", URL: "https://docs.crewai.com/tokens", Snippet: "official short"},
		{Title: "Blog two", URL: "https://blog.example.com/b", Snippet: "short"},
		{Title: "CrewAI docs again", URL: "https://docs.crewai.com/tokens", Snippet: "duplicate"},
		{Title: "CrewAI API", URL: "https://docs.crewai.com/api", Snippet: "short"},
		{Title: "Blog three", URL: "https://blog.example.com/c", Snippet: "short"},
		{Title: "Blog four", URL: "https://blog.example.com/d", Snippet: "short"},
	}
	ranked := webadapters.RankSearchResults(results, []string{"https://docs.crewai.com/"})
	if len(ranked) != 5 {
		t.Fatalf("expected at most 5 results, got %d", len(ranked))
	}
	if !strings.Contains(ranked[0].URL, "docs.crewai.com") || !strings.Contains(ranked[1].URL, "docs.crewai.com") {
		t.Errorf("expected official sites first, got %+v", ranked)
	}
	formatted := webadapters.FormatSearchResults(ranked)
	for _, result := range ranked {
		if !strings.Contains(formatted, result.Title) || !strings.Contains(formatted, result.URL) {
			t.Errorf("formatted search results miss %+v", result)
		}
	}
	if strings.Contains(strings.ToLower(formatted), "summary:") {
		t.Errorf("search_web must not add a summary: %q", formatted)
	}
}
