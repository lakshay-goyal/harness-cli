package webadapters

import (
	"context"
	"errors"
	"strings"

	"harness_cli/internal/sidecar"
)

// The extractor names and the sidecar limits (spec S31 §4.1).
const (
	ExtractorPython        = "python"
	ExtractorGo            = "go"
	ExtractorPlain         = "plain"
	TextExtractCapability  = "text.extract"
	MaxSidecarExtractBytes = 1 << 20
)

// errSidecarExtractedNoText means the sidecar answered, but with no text at all.
var errSidecarExtractedNoText = errors.New("the sidecar extracted no text")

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

// textExtractParams and textExtractResult are the text.extract call shape (§4.1).
type textExtractParams struct {
	HTML string `json:"html"`
	URL  string `json:"url"`
}

type textExtractResult struct {
	Text  string `json:"text"`
	Title string `json:"title"`
}

type textExtractor struct {
	sidecarClient sidecar.Client // nil when no Python sidecar runs
}

// NewTextExtractor uses the sidecar when it announces text.extract. sidecarClient may be nil.
func NewTextExtractor(sidecarClient sidecar.Client) TextExtractor {
	return &textExtractor{sidecarClient: sidecarClient}
}

// Extract returns plain text as it is, sends small HTML pages to the Python sidecar when it can extract,
// and uses the Go extractor otherwise or when the sidecar call fails (R07).
func (extractor *textExtractor) Extract(ctx context.Context, page FetchedPage) (ExtractedText, error) {
	// 1. A plain-text page is already text.
	if page.MediaType == MediaTypePlainText {
		return ExtractedText{Text: page.Content, Extractor: ExtractorPlain}, nil
	}

	// 2. Without a sidecar that can extract this page, the Go extractor does it.
	if !extractor.sidecarCanExtract(page) {
		return ExtractTextFromHTML(page.Content), nil
	}

	// 3. Ask the sidecar.
	extracted, err := extractor.extractWithSidecar(ctx, page)
	if err == nil {
		return extracted, nil
	}

	// 4. A cancelled caller gets the context error; any other failure falls back to Go.
	if ctx.Err() != nil {
		return ExtractedText{}, ctx.Err()
	}
	fallback := ExtractTextFromHTML(page.Content)
	fallback.FellBack = true
	return fallback, nil
}

// sidecarCanExtract reports whether a sidecar is there, announces text.extract and the page is small enough.
func (extractor *textExtractor) sidecarCanExtract(page FetchedPage) bool {
	if extractor.sidecarClient == nil || len(page.Content) > MaxSidecarExtractBytes {
		return false
	}
	for _, capability := range extractor.sidecarClient.Capabilities() {
		if capability == TextExtractCapability {
			return true
		}
	}
	return false
}

// extractWithSidecar makes the text.extract call. Blank text counts as a failure, so the Go extractor gets a try.
func (extractor *textExtractor) extractWithSidecar(ctx context.Context, page FetchedPage) (ExtractedText, error) {
	var result textExtractResult
	params := textExtractParams{HTML: page.Content, URL: page.RequestedURL}
	if err := extractor.sidecarClient.Call(ctx, TextExtractCapability, params, &result); err != nil {
		return ExtractedText{}, err
	}
	if strings.TrimSpace(result.Text) == "" {
		return ExtractedText{}, errSidecarExtractedNoText
	}
	return ExtractedText{Text: result.Text, Title: result.Title, Extractor: ExtractorPython}, nil
}
