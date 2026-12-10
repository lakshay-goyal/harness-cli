package webadapters

import (
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"harness_cli/internal/apperrors/researcherrors"
)

// The production limits of the web fetcher (spec S31 R04, R06).
const (
	defaultFetchDialTimeout           = 10 * time.Second
	defaultFetchTLSHandshakeTimeout   = 10 * time.Second
	defaultFetchResponseHeaderTimeout = 15 * time.Second
	defaultFetchRequestTimeout        = 30 * time.Second
	defaultFetchMaxRedirects          = 5
	defaultFetchMaxPageBytes          = 5 << 20
	defaultFetchMaxRobotsBytes        = 500 << 10
	fetchAcceptHeader                 = "text/html, application/xhtml+xml, text/plain;q=0.9"
	userAgentSuffix                   = " (quote verifier)"
)

// The media types and charsets a fetched page may have (R05).
const (
	MediaTypeHTML      = "text/html"
	MediaTypeXHTML     = "application/xhtml+xml"
	MediaTypePlainText = "text/plain"
	charsetUTF8        = "utf-8"
	charsetASCII       = "us-ascii"
	charsetLatin1      = "iso-8859-1"
	contentTypeHeader  = "Content-Type"
	charsetParameter   = "charset"
	replacementText    = "\uFFFD"
)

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

type webFetcher struct {
	settings      WebFetcherSettings
	httpClient    *http.Client
	robotsAnswers map[string]robotsAnswer // keyed by scheme://host:port, for the life of the fetcher (D07)
}

// DefaultWebFetcherSettings returns the production limits with "Forge/<forgeVersion> (quote verifier)".
func DefaultWebFetcherSettings(forgeVersion string) WebFetcherSettings {
	return WebFetcherSettings{
		UserAgent:             robotsProductToken + "/" + forgeVersion + userAgentSuffix,
		DialTimeout:           defaultFetchDialTimeout,
		TLSHandshakeTimeout:   defaultFetchTLSHandshakeTimeout,
		ResponseHeaderTimeout: defaultFetchResponseHeaderTimeout,
		RequestTimeout:        defaultFetchRequestTimeout,
		MaxRedirects:          defaultFetchMaxRedirects,
		MaxPageBytes:          defaultFetchMaxPageBytes,
		MaxRobotsBytes:        defaultFetchMaxRobotsBytes,
	}
}

// NewWebFetcher builds the fetcher. It keeps a robots cache keyed by scheme://host:port.
// The client has no proxy (Q01), no cookie jar and a dial guard that checks every resolved address (D05).
func NewWebFetcher(settings WebFetcherSettings) WebFetcher {
	fetcher := &webFetcher{settings: settings, robotsAnswers: map[string]robotsAnswer{}}
	dialer := &net.Dialer{
		Timeout: settings.DialTimeout,
		Control: dialGuard{allowLoopbackForTests: settings.AllowLoopbackForTests}.control,
	}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   settings.TLSHandshakeTimeout,
		ResponseHeaderTimeout: settings.ResponseHeaderTimeout,
		ForceAttemptHTTP2:     true,
	}
	fetcher.httpClient = &http.Client{
		Transport:     transport,
		Timeout:       settings.RequestTimeout,
		CheckRedirect: fetcher.checkRedirect,
	}
	return fetcher
}

// Fetch downloads one page: URL check, robots.txt, the request, then the status, type, size and charset checks.
func (fetcher *webFetcher) Fetch(ctx context.Context, pageURL string) (FetchedPage, error) {
	// 1. Only an absolute http(s) URL with a host, no user info and a default port may be fetched.
	parsedURL, err := checkPageURL(pageURL, fetcher.settings.AllowLoopbackForTests)
	if err != nil {
		return FetchedPage{}, err
	}

	// 2. The site's robots.txt must allow the path.
	if err := fetcher.checkRobots(ctx, parsedURL, pageURL); err != nil {
		return FetchedPage{}, refusalForURL(pageURL, err)
	}

	// 3. Ask for the page; every redirect hop and every dialled address is checked again.
	response, err := fetcher.send(ctx, pageURL)
	if err != nil {
		return FetchedPage{}, err
	}
	defer response.Body.Close()

	// 4. Only a 2xx text page in a known charset is accepted.
	mediaType, charset, err := checkPageResponse(pageURL, response)
	if err != nil {
		return FetchedPage{}, err
	}

	// 5. Read at most MaxPageBytes and decode the bytes to UTF-8.
	body, tooLarge, err := readCappedBody(response, fetcher.settings.MaxPageBytes)
	if err != nil {
		return FetchedPage{}, err
	}
	if tooLarge {
		return FetchedPage{}, researcherrors.NewErrPageFetchRefused(pageURL, researcherrors.FetchRefusedTooLarge, "")
	}
	return FetchedPage{
		RequestedURL: pageURL,
		FinalURL:     response.Request.URL.String(),
		StatusCode:   response.StatusCode,
		MediaType:    mediaType,
		Content:      decodePageBody(body, charset),
	}, nil
}

// checkRedirect is the client's redirect hook: at most MaxRedirects hops, each one checked like the first URL.
func (fetcher *webFetcher) checkRedirect(request *http.Request, via []*http.Request) error {
	if len(via) > fetcher.settings.MaxRedirects {
		return researcherrors.NewErrPageFetchRefused(request.URL.String(), researcherrors.FetchRefusedTooManyRedirects, strconv.Itoa(len(via)))
	}
	_, err := checkPageURL(request.URL.String(), fetcher.settings.AllowLoopbackForTests)
	return err
}

// send makes one GET with the neutral headers (R06). A refusal from a redirect or the dial guard comes back
// as *apperrors.ErrPageFetchRefused for targetURL; any other failure is the raw error.
func (fetcher *webFetcher) send(ctx context.Context, targetURL string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, http.NoBody)
	if err != nil {
		return nil, researcherrors.NewErrPageFetchRefused(targetURL, researcherrors.FetchRefusedUnsupportedURL, "request")
	}
	request.Header.Set("User-Agent", fetcher.settings.UserAgent)
	request.Header.Set("Accept", fetchAcceptHeader)
	response, err := fetcher.httpClient.Do(request)
	if err != nil {
		return nil, refusalForURL(targetURL, err)
	}
	return response, nil
}

// refusalForURL returns a refusal found inside err, re-addressed to pageURL, or err itself when there is none.
func refusalForURL(pageURL string, err error) error {
	var refusedError *researcherrors.ErrPageFetchRefused
	if !errors.As(err, &refusedError) {
		return err
	}
	return researcherrors.NewErrPageFetchRefused(pageURL, refusedError.Reason, refusedError.Detail)
}

// checkPageResponse accepts only status 2xx, an HTML, XHTML or plain-text media type and a known charset (R05).
func checkPageResponse(pageURL string, response *http.Response) (string, string, error) {
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return "", "", researcherrors.NewErrPageFetchRefused(pageURL, researcherrors.FetchRefusedHTTPStatus, strconv.Itoa(response.StatusCode))
	}
	mediaType, parameters, err := mime.ParseMediaType(response.Header.Get(contentTypeHeader))
	if err != nil {
		return "", "", researcherrors.NewErrPageFetchRefused(pageURL, researcherrors.FetchRefusedUnsupportedContent, "")
	}
	if !isSupportedMediaType(mediaType) {
		return "", "", researcherrors.NewErrPageFetchRefused(pageURL, researcherrors.FetchRefusedUnsupportedContent, "")
	}
	charset := strings.ToLower(parameters[charsetParameter])
	if !isSupportedCharset(charset) {
		return "", "", researcherrors.NewErrPageFetchRefused(pageURL, researcherrors.FetchRefusedUnsupportedContent, "")
	}
	return mediaType, charset, nil
}

// isSupportedMediaType reports whether a page may be HTML, XHTML or plain text.
func isSupportedMediaType(mediaType string) bool {
	return mediaType == MediaTypeHTML || mediaType == MediaTypeXHTML || mediaType == MediaTypePlainText
}

// isSupportedCharset reports whether a charset is absent, UTF-8, ASCII or ISO-8859-1.
func isSupportedCharset(charset string) bool {
	return charset == "" || charset == charsetUTF8 || charset == charsetASCII || charset == charsetLatin1
}

// readCappedBody reads at most maximumBytes of the body. tooLarge is true when the body had more.
func readCappedBody(response *http.Response, maximumBytes int64) ([]byte, bool, error) {
	body, err := io.ReadAll(io.LimitReader(response.Body, maximumBytes+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(body)) > maximumBytes {
		return body[:maximumBytes], true, nil
	}
	return body, false, nil
}

// decodePageBody turns the body into UTF-8: ISO-8859-1 bytes map one to one onto runes, and invalid UTF-8
// bytes become U+FFFD.
func decodePageBody(body []byte, charset string) string {
	if charset != charsetLatin1 {
		return strings.ToValidUTF8(string(body), replacementText)
	}
	var decoded strings.Builder
	for _, latin1Byte := range body {
		decoded.WriteRune(rune(latin1Byte))
	}
	return decoded.String()
}
