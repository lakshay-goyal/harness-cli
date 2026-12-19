package types

import (
	"context"
	"time"
)

// TextExtractor turns a fetched page into plain text.
type TextExtractor interface {
	// Extract returns the page's visible text. It returns an error only when the context is done.
	Extract(ctx context.Context, page FetchedPage) (ExtractedText, error)
}

// ExtractedText is the visible text of one page and which extractor produced it.
type ExtractedText struct {
	Text      string
	Title     string
	Extractor string // ExtractorPython | ExtractorGo | ExtractorPlain
	FellBack  bool   // the sidecar was asked and failed
}

// WebFetcher downloads one public web page safely. It never logs.
type WebFetcher interface {
	// Fetch downloads pageURL after the URL, address and robots.txt checks. A refusal is *apperrors.ErrPageFetchRefused;
	// a network failure is returned as the raw error.
	Fetch(ctx context.Context, pageURL string) (FetchedPage, error)
}

// FetchedPage is one downloaded page, already decoded to UTF-8.
type FetchedPage struct {
	RequestedURL string
	FinalURL     string // after redirects
	StatusCode   int
	MediaType    string // "text/html", "application/xhtml+xml" or "text/plain"
	Content      string // UTF-8; invalid bytes replaced with U+FFFD
}

// WebFetcherSettings holds the limits. AllowLoopbackForTests is false outside tests.
type WebFetcherSettings struct {
	UserAgent             string
	DialTimeout           time.Duration // 10s
	TLSHandshakeTimeout   time.Duration // 10s
	ResponseHeaderTimeout time.Duration // 15s
	RequestTimeout        time.Duration // 30s, whole request incl. redirects
	MaxRedirects          int           // 5
	MaxPageBytes          int64         // 5 << 20
	MaxRobotsBytes        int64         // 500 << 10
	AllowLoopbackForTests bool          // lets httptest servers on 127.0.0.1/::1 and any port through
}

// PageParagraph is one numbered paragraph read from a page, word for word.
type PageParagraph struct {
	Number int    `json:"number"`
	Text   string `json:"text"`
}

// HeadingLink is one link to a related heading on a page.
type HeadingLink struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// ReadPageResult is what the read_page tool returns for one page.
type ReadPageResult struct {
	RequestedURL string          `json:"requested_url"`
	FinalURL     string          `json:"final_url"`
	Title        string          `json:"title,omitempty"`
	Extractor    string          `json:"extractor,omitempty"`
	Paragraphs   []PageParagraph `json:"paragraphs,omitempty"`
	HeadingLinks []HeadingLink   `json:"heading_links,omitempty"`
	Unreadable   bool            `json:"unreadable,omitempty"`
	Message      string          `json:"message,omitempty"`
}

// WebSearchResult is one result of search_web: title, link and a short text, never a summary.
type WebSearchResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet,omitempty"`
}

// PageReader reads one page safely and returns its best paragraphs word for word. It shares the page cache.
type PageReader interface {
	ReadPage(ctx context.Context, pageURL string, question string) (ReadPageResult, error)
}

// WebSearcher runs one web search and returns raw results. Production may fall back to the SDK's WebSearch.
type WebSearcher interface {
	Search(ctx context.Context, query string) ([]WebSearchResult, error)
}
