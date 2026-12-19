package webadapters_test

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"harness_cli/internal/adapters/webadapters"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/types"
)

// webFetcherRecordedRequest is one request a webFetcherRecordingServer saw.
type webFetcherRecordedRequest struct {
	Path   string
	Header http.Header
}

// webFetcherRecordingServer is an httptest server that records every request it answers.
// Handlers run on server goroutines, so the record is guarded by a mutex.
type webFetcherRecordingServer struct {
	*httptest.Server
	mutex    sync.Mutex
	recorded []webFetcherRecordedRequest
}

// newWebFetcherRecordingServer starts a recording server that answers with handler and closes at test end.
func newWebFetcherRecordingServer(t *testing.T, handler http.HandlerFunc) *webFetcherRecordingServer {
	t.Helper()
	recordingServer := &webFetcherRecordingServer{}
	recordingServer.Server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		recordingServer.record(request)
		handler(writer, request)
	}))
	t.Cleanup(recordingServer.Close)
	return recordingServer
}

func (recordingServer *webFetcherRecordingServer) record(request *http.Request) {
	recordingServer.mutex.Lock()
	defer recordingServer.mutex.Unlock()
	recordingServer.recorded = append(recordingServer.recorded, webFetcherRecordedRequest{
		Path:   request.URL.RequestURI(),
		Header: request.Header.Clone(),
	})
}

// requestCount returns how many requests asked for exactly this path (with query).
func (recordingServer *webFetcherRecordingServer) requestCount(path string) int {
	recordingServer.mutex.Lock()
	defer recordingServer.mutex.Unlock()
	count := 0
	for _, recorded := range recordingServer.recorded {
		if recorded.Path == path {
			count++
		}
	}
	return count
}

// totalRequests returns how many requests the server saw.
func (recordingServer *webFetcherRecordingServer) totalRequests() int {
	recordingServer.mutex.Lock()
	defer recordingServer.mutex.Unlock()
	return len(recordingServer.recorded)
}

// lastRequestTo returns the last request for path, failing the test when there was none.
func (recordingServer *webFetcherRecordingServer) lastRequestTo(t *testing.T, path string) webFetcherRecordedRequest {
	t.Helper()
	recordingServer.mutex.Lock()
	defer recordingServer.mutex.Unlock()
	for index := len(recordingServer.recorded) - 1; index >= 0; index-- {
		if recordingServer.recorded[index].Path == path {
			return recordingServer.recorded[index]
		}
	}
	t.Fatalf("expected a request to %s, got none", path)
	return webFetcherRecordedRequest{}
}

// webFetcherTestSettings returns the production limits with loopback allowed, so httptest servers can be fetched.
func webFetcherTestSettings() types.WebFetcherSettings {
	settings := webadapters.DefaultWebFetcherSettings("dev")
	settings.AllowLoopbackForTests = true
	return settings
}

// webFetcherRobotsNotFound answers /robots.txt with 404 (allow all) and returns true when it did.
func webFetcherRobotsNotFound(writer http.ResponseWriter, request *http.Request) bool {
	if request.URL.Path != "/robots.txt" {
		return false
	}
	http.NotFound(writer, request)
	return true
}

// webFetcherPageHandler serves body with contentType on every path except /robots.txt (404).
func webFetcherPageHandler(contentType string, body string) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		if webFetcherRobotsNotFound(writer, request) {
			return
		}
		writer.Header().Set("Content-Type", contentType)
		_, _ = writer.Write([]byte(body))
	}
}

// webFetcherRefusalReason fails unless err is an ErrPageFetchRefused, and returns its reason.
func webFetcherRefusalReason(t *testing.T, err error) string {
	t.Helper()
	var refusedError *researcherrors.ErrPageFetchRefused
	if !errors.As(err, &refusedError) {
		t.Fatalf("expected ErrPageFetchRefused, got %v", err)
	}
	return refusedError.Reason
}

// T01
func TestIsPublicAddressRefusesPrivateAndSpecialRanges(t *testing.T) {
	testCases := []struct {
		address        string
		expectedPublic bool
	}{
		{"0.0.0.0", false},
		{"::", false},
		{"127.0.0.1", false},
		{"127.8.9.10", false},
		{"::1", false},
		{"10.0.0.5", false},
		{"172.16.0.1", false},
		{"172.31.255.255", false},
		{"192.168.1.1", false},
		{"fc00::1", false},
		{"fd12:3456::1", false},
		{"169.254.169.254", false},
		{"fe80::1", false},
		{"224.0.0.1", false},
		{"239.255.255.250", false},
		{"ff01::1", false},
		{"ff02::1", false},
		{"ff0e::1", false},
		{"0.1.2.3", false},
		{"100.64.0.1", false},
		{"100.127.255.254", false},
		{"192.0.0.8", false},
		{"192.0.2.1", false},
		{"198.18.0.1", false},
		{"198.19.255.255", false},
		{"198.51.100.1", false},
		{"203.0.113.1", false},
		{"240.0.0.1", false},
		{"255.255.255.255", false},
		{"64:ff9b::808:808", false},
		{"2001:db8::1", false},
		{"::ffff:127.0.0.1", false},
		{"::ffff:10.0.0.5", false},
		{"::ffff:169.254.169.254", false},
		{"8.8.8.8", true},
		{"1.1.1.1", true},
		{"172.32.0.1", true},
		{"100.128.0.1", true},
		{"2606:4700::1", true},
		{"::ffff:8.8.8.8", true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.address, func(t *testing.T) {
			address := netip.MustParseAddr(testCase.address)

			isPublic := webadapters.IsPublicAddress(address)

			if isPublic != testCase.expectedPublic {
				t.Errorf("expected IsPublicAddress(%s) = %v, got %v", testCase.address, testCase.expectedPublic, isPublic)
			}
		})
	}
}

// T02
func TestFetchRefusesUnsupportedURLsWithoutDialling(t *testing.T) {
	recordingServer := newWebFetcherRecordingServer(t, webFetcherPageHandler("text/html", "<p>never</p>"))
	serverHost := strings.TrimPrefix(recordingServer.URL, "http://")
	testCases := []struct {
		name     string
		pageURL  string
		settings types.WebFetcherSettings
	}{
		{"file scheme", "file:///etc/passwd", webFetcherTestSettings()},
		{"ftp scheme", "ftp://" + serverHost + "/", webFetcherTestSettings()},
		{"user info", "http://user:pw@" + serverHost + "/", webFetcherTestSettings()},
		{"port 8443 outside test mode", "https://192.0.2.1:8443/", webadapters.DefaultWebFetcherSettings("dev")},
		{"empty host", "http:///path", webFetcherTestSettings()},
		{"relative URL", "/relative/path", webFetcherTestSettings()},
		{"blank URL", "   ", webFetcherTestSettings()},
		{"unparsable URL", "http://[bad", webFetcherTestSettings()},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fetcher := webadapters.NewWebFetcher(testCase.settings)

			_, err := fetcher.Fetch(context.Background(), testCase.pageURL)

			if reason := webFetcherRefusalReason(t, err); reason != researcherrors.FetchRefusedUnsupportedURL {
				t.Errorf("expected reason %q, got %q", researcherrors.FetchRefusedUnsupportedURL, reason)
			}
		})
	}
	if recordingServer.totalRequests() != 0 {
		t.Errorf("expected the server to see 0 requests, got %d", recordingServer.totalRequests())
	}
}

// T03
func TestFetchRefusesLoopbackWhenTestModeIsOff(t *testing.T) {
	recordingServer := newWebFetcherRecordingServer(t, webFetcherPageHandler("text/html", "<p>never</p>"))
	defaultSettings := webadapters.DefaultWebFetcherSettings("dev")
	if defaultSettings.AllowLoopbackForTests {
		t.Fatal("expected AllowLoopbackForTests to be false in the default settings")
	}
	testCases := []struct {
		name           string
		pageURL        string
		settings       types.WebFetcherSettings
		expectedReason string
	}{
		{"httptest URL with its own port", recordingServer.URL + "/page", defaultSettings, researcherrors.FetchRefusedUnsupportedURL},
		{"IPv4 loopback", "http://127.0.0.1/page", defaultSettings, researcherrors.FetchRefusedBlockedAddress},
		{"IPv6 loopback literal", "http://[::1]/page", defaultSettings, researcherrors.FetchRefusedBlockedAddress},
		{"IPv4-mapped loopback literal", "http://[::ffff:127.0.0.1]/page", defaultSettings, researcherrors.FetchRefusedBlockedAddress},
		{"explicit port 80 on loopback", "http://127.0.0.1:80/page", defaultSettings, researcherrors.FetchRefusedBlockedAddress},
		{"localhost name", "http://localhost/page", defaultSettings, researcherrors.FetchRefusedBlockedAddress},
		{"IPv6 literal with another port", "http://[::1]:8080/page", defaultSettings, researcherrors.FetchRefusedUnsupportedURL},
		{"private address in test mode", "http://10.0.0.5/page", webFetcherTestSettings(), researcherrors.FetchRefusedBlockedAddress},
		{"metadata address in test mode", "http://169.254.169.254/latest", webFetcherTestSettings(), researcherrors.FetchRefusedBlockedAddress},
		{"shared address space in test mode", "http://100.64.0.1/page", webFetcherTestSettings(), researcherrors.FetchRefusedBlockedAddress},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fetcher := webadapters.NewWebFetcher(testCase.settings)

			_, err := fetcher.Fetch(context.Background(), testCase.pageURL)

			if reason := webFetcherRefusalReason(t, err); reason != testCase.expectedReason {
				t.Errorf("expected reason %q, got %q", testCase.expectedReason, reason)
			}
		})
	}
	if recordingServer.totalRequests() != 0 {
		t.Errorf("expected the server to see 0 requests, got %d", recordingServer.totalRequests())
	}
}

// TestDefaultWebFetcherSettingsHoldTheProductionLimits backs T03: the defaults are the R04/R06 values.
func TestDefaultWebFetcherSettingsHoldTheProductionLimits(t *testing.T) {
	settings := webadapters.DefaultWebFetcherSettings("1.2.3")

	if settings.UserAgent != "Forge/1.2.3 (quote verifier)" {
		t.Errorf("expected the Forge user agent, got %q", settings.UserAgent)
	}
	if settings.DialTimeout != 10*time.Second || settings.TLSHandshakeTimeout != 10*time.Second {
		t.Errorf("expected 10s dial and TLS timeouts, got %v and %v", settings.DialTimeout, settings.TLSHandshakeTimeout)
	}
	if settings.ResponseHeaderTimeout != 15*time.Second || settings.RequestTimeout != 30*time.Second {
		t.Errorf("expected 15s header and 30s request timeouts, got %v and %v", settings.ResponseHeaderTimeout, settings.RequestTimeout)
	}
	if settings.MaxRedirects != 5 {
		t.Errorf("expected 5 redirects, got %d", settings.MaxRedirects)
	}
	if settings.MaxPageBytes != 5<<20 || settings.MaxRobotsBytes != 500<<10 {
		t.Errorf("expected 5 MiB and 500 KiB caps, got %d and %d", settings.MaxPageBytes, settings.MaxRobotsBytes)
	}
	if settings.AllowLoopbackForTests {
		t.Error("expected AllowLoopbackForTests false")
	}
}

// webFetcherRedirectHandler serves the redirect scenarios of T04.
func webFetcherRedirectHandler(writer http.ResponseWriter, request *http.Request) {
	if webFetcherRobotsNotFound(writer, request) {
		return
	}
	switch {
	case request.URL.Path == "/to-file":
		http.Redirect(writer, request, "file:///etc/passwd", http.StatusFound)
	case request.URL.Path == "/to-private":
		http.Redirect(writer, request, "http://10.0.0.5/secret", http.StatusFound)
	case strings.HasPrefix(request.URL.Path, "/hop/"):
		hopsLeft, err := strconv.Atoi(strings.TrimPrefix(request.URL.Path, "/hop/"))
		if err != nil || hopsLeft == 0 {
			writer.Header().Set("Content-Type", "text/plain")
			_, _ = writer.Write([]byte("arrived"))
			return
		}
		http.Redirect(writer, request, fmt.Sprintf("/hop/%d", hopsLeft-1), http.StatusFound)
	default:
		http.NotFound(writer, request)
	}
}

// T04
func TestFetchChecksEveryRedirectHop(t *testing.T) {
	recordingServer := newWebFetcherRecordingServer(t, webFetcherRedirectHandler)
	testCases := []struct {
		name           string
		path           string
		expectedReason string
	}{
		{"redirect to file", "/to-file", researcherrors.FetchRefusedUnsupportedURL},
		{"redirect to a private address", "/to-private", researcherrors.FetchRefusedBlockedAddress},
		{"six redirects", "/hop/6", researcherrors.FetchRefusedTooManyRedirects},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fetcher := webadapters.NewWebFetcher(webFetcherTestSettings())

			_, err := fetcher.Fetch(context.Background(), recordingServer.URL+testCase.path)

			if reason := webFetcherRefusalReason(t, err); reason != testCase.expectedReason {
				t.Errorf("expected reason %q, got %q", testCase.expectedReason, reason)
			}
		})
	}

	t.Run("five redirects succeed", func(t *testing.T) {
		fetcher := webadapters.NewWebFetcher(webFetcherTestSettings())

		page, err := fetcher.Fetch(context.Background(), recordingServer.URL+"/hop/5")

		if err != nil {
			t.Fatalf("expected 5 redirects to succeed, got %v", err)
		}
		if page.RequestedURL != recordingServer.URL+"/hop/5" {
			t.Errorf("expected the requested URL to be kept, got %q", page.RequestedURL)
		}
		if page.FinalURL != recordingServer.URL+"/hop/0" {
			t.Errorf("expected the final URL after redirects, got %q", page.FinalURL)
		}
		if page.Content != "arrived" || page.StatusCode != http.StatusOK {
			t.Errorf("expected the final page, got status %d content %q", page.StatusCode, page.Content)
		}
	})
}

// T05
func TestFetchRefusesBodiesOverTheCap(t *testing.T) {
	maximumPageBytes := 5 << 20
	exactBody := strings.Repeat("a", maximumPageBytes)
	recordingServer := newWebFetcherRecordingServer(t, func(writer http.ResponseWriter, request *http.Request) {
		if webFetcherRobotsNotFound(writer, request) {
			return
		}
		writer.Header().Set("Content-Type", "text/plain")
		if request.URL.Path == "/too-large" {
			_, _ = writer.Write([]byte(exactBody + "a"))
			return
		}
		_, _ = writer.Write([]byte(exactBody))
	})
	fetcher := webadapters.NewWebFetcher(webFetcherTestSettings())

	page, exactError := fetcher.Fetch(context.Background(), recordingServer.URL+"/exact")
	_, tooLargeError := fetcher.Fetch(context.Background(), recordingServer.URL+"/too-large")

	if exactError != nil {
		t.Fatalf("expected exactly 5 MiB to succeed, got %v", exactError)
	}
	if len(page.Content) != maximumPageBytes {
		t.Errorf("expected %d bytes of content, got %d", maximumPageBytes, len(page.Content))
	}
	if reason := webFetcherRefusalReason(t, tooLargeError); reason != researcherrors.FetchRefusedTooLarge {
		t.Errorf("expected reason %q, got %q", researcherrors.FetchRefusedTooLarge, reason)
	}
}

// T06
func TestFetchAcceptsOnlyTextMediaTypesAndKnownCharsets(t *testing.T) {
	testCases := []struct {
		name              string
		contentType       string // "-" means no Content-Type header at all
		status            int
		body              string
		expectedReason    string // "" means success
		expectedDetail    string
		expectedMediaType string
		expectedContent   string
	}{
		{"html utf-8", "text/html; charset=utf-8", 200, "<p>héllo</p>", "", "", "text/html", "<p>héllo</p>"},
		{"xhtml", "application/xhtml+xml", 200, "<p>x</p>", "", "", "application/xhtml+xml", "<p>x</p>"},
		{"plain without charset", "text/plain", 200, "plain text", "", "", "text/plain", "plain text"},
		{"markdown read as plain text", "text/markdown; charset=utf-8", 200, "# n8n Docs\n- [HTTP](https://docs.n8n.io/http.md)", "", "", "text/plain", "# n8n Docs\n- [HTTP](https://docs.n8n.io/http.md)"},
		{"upper case type and quoted charset", "TEXT/HTML; charset=\"UTF-8\"", 200, "<p>x</p>", "", "", "text/html", "<p>x</p>"},
		{"us-ascii", "text/plain; charset=us-ascii", 200, "ascii", "", "", "text/plain", "ascii"},
		{"iso-8859-1 decoded", "text/plain; charset=iso-8859-1", 200, "caf\xe9", "", "", "text/plain", "café"},
		{"pdf", "application/pdf", 200, "%PDF-1.7", researcherrors.FetchRefusedUnsupportedContent, "", "", ""},
		{"shift_jis", "text/html; charset=shift_jis", 200, "<p>x</p>", researcherrors.FetchRefusedUnsupportedContent, "", "", ""},
		{"missing content type", "-", 200, "<p>x</p>", researcherrors.FetchRefusedUnsupportedContent, "", "", ""},
		{"not found", "text/html", 404, "<p>gone</p>", researcherrors.FetchRefusedHTTPStatus, "404", "", ""},
		{"server error", "text/html", 500, "<p>oops</p>", researcherrors.FetchRefusedHTTPStatus, "500", "", ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			recordingServer := newWebFetcherRecordingServer(t, func(writer http.ResponseWriter, request *http.Request) {
				if webFetcherRobotsNotFound(writer, request) {
					return
				}
				writer.Header()["Content-Type"] = nil // stops net/http from sniffing a type
				if testCase.contentType != "-" {
					writer.Header().Set("Content-Type", testCase.contentType)
				}
				writer.WriteHeader(testCase.status)
				_, _ = writer.Write([]byte(testCase.body))
			})
			fetcher := webadapters.NewWebFetcher(webFetcherTestSettings())

			page, err := fetcher.Fetch(context.Background(), recordingServer.URL+"/page")

			if testCase.expectedReason == "" {
				if err != nil {
					t.Fatalf("expected success, got %v", err)
				}
				if page.MediaType != testCase.expectedMediaType || page.Content != testCase.expectedContent {
					t.Errorf("expected %q %q, got %q %q", testCase.expectedMediaType, testCase.expectedContent, page.MediaType, page.Content)
				}
				return
			}
			var refusedError *researcherrors.ErrPageFetchRefused
			if !errors.As(err, &refusedError) {
				t.Fatalf("expected ErrPageFetchRefused, got %v", err)
			}
			if refusedError.Reason != testCase.expectedReason || refusedError.Detail != testCase.expectedDetail {
				t.Errorf("expected %q/%q, got %q/%q", testCase.expectedReason, testCase.expectedDetail, refusedError.Reason, refusedError.Detail)
			}
		})
	}

	t.Run("invalid UTF-8 is replaced", func(t *testing.T) {
		recordingServer := newWebFetcherRecordingServer(t, webFetcherPageHandler("text/plain; charset=utf-8", "ok \xff\xfe end"))
		fetcher := webadapters.NewWebFetcher(webFetcherTestSettings())

		page, err := fetcher.Fetch(context.Background(), recordingServer.URL+"/page")

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if !utf8.ValidString(page.Content) || !strings.Contains(page.Content, "\ufffd") {
			t.Errorf("expected valid UTF-8 with U+FFFD, got %q", page.Content)
		}
		if !strings.HasPrefix(page.Content, "ok ") || !strings.HasSuffix(page.Content, " end") {
			t.Errorf("expected the valid text to be kept, got %q", page.Content)
		}
	})
}

// T07
func TestFetchSendsTheNeutralUserAgentAndNoCookies(t *testing.T) {
	recordingServer := newWebFetcherRecordingServer(t, func(writer http.ResponseWriter, request *http.Request) {
		http.SetCookie(writer, &http.Cookie{Name: "session", Value: "tracked"})
		if webFetcherRobotsNotFound(writer, request) {
			return
		}
		writer.Header().Set("Content-Type", "text/html")
		_, _ = writer.Write([]byte("<p>page</p>"))
	})
	fetcher := webadapters.NewWebFetcher(webFetcherTestSettings())

	_, firstError := fetcher.Fetch(context.Background(), recordingServer.URL+"/first")
	_, secondError := fetcher.Fetch(context.Background(), recordingServer.URL+"/second")

	if firstError != nil || secondError != nil {
		t.Fatalf("expected both fetches to succeed, got %v and %v", firstError, secondError)
	}
	secondRequest := recordingServer.lastRequestTo(t, "/second")
	if userAgent := secondRequest.Header.Get("User-Agent"); userAgent != "Forge/dev (quote verifier)" {
		t.Errorf("expected the Forge user agent, got %q", userAgent)
	}
	if accept := secondRequest.Header.Get("Accept"); accept != "text/html, application/xhtml+xml, text/plain;q=0.9" {
		t.Errorf("expected the fixed Accept header, got %q", accept)
	}
	for _, identifyingHeader := range []string{"Cookie", "Authorization", "Referer", "From", "Proxy-Authorization"} {
		if value := secondRequest.Header.Get(identifyingHeader); value != "" {
			t.Errorf("expected no %s header, got %q", identifyingHeader, value)
		}
	}
}

// webFetcherIsTimeout reports whether err is a deadline or a timeout network error.
func webFetcherIsTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var networkError net.Error
	return errors.As(err, &networkError) && networkError.Timeout()
}

// T10
func TestFetchStopsAtTheRequestTimeout(t *testing.T) {
	recordingServer := newWebFetcherRecordingServer(t, func(writer http.ResponseWriter, request *http.Request) {
		if webFetcherRobotsNotFound(writer, request) {
			return
		}
		select {
		case <-request.Context().Done():
		case <-time.After(3 * time.Second):
		}
	})
	settings := webFetcherTestSettings()
	settings.DialTimeout = 50 * time.Millisecond
	settings.TLSHandshakeTimeout = 50 * time.Millisecond
	settings.ResponseHeaderTimeout = 50 * time.Millisecond
	settings.RequestTimeout = 50 * time.Millisecond
	fetcher := webadapters.NewWebFetcher(settings)
	startedAt := time.Now()

	_, err := fetcher.Fetch(context.Background(), recordingServer.URL+"/slow")

	if !webFetcherIsTimeout(err) {
		t.Fatalf("expected a timeout error, got %v", err)
	}
	if elapsed := time.Since(startedAt); elapsed > 2*time.Second {
		t.Errorf("expected the fetch to stop quickly, took %v", elapsed)
	}
}

// T38
func TestFetchStopsWhenTheBodyStallsAfterTheHeaders(t *testing.T) {
	recordingServer := newWebFetcherRecordingServer(t, func(writer http.ResponseWriter, request *http.Request) {
		if webFetcherRobotsNotFound(writer, request) {
			return
		}
		writer.Header().Set("Content-Type", "text/plain")
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte("first bytes "))
		if flusher, ok := writer.(http.Flusher); ok {
			flusher.Flush()
		}
		select {
		case <-request.Context().Done():
		case <-time.After(3 * time.Second):
		}
	})
	settings := webFetcherTestSettings()
	settings.RequestTimeout = 100 * time.Millisecond
	fetcher := webadapters.NewWebFetcher(settings)
	startedAt := time.Now()

	_, err := fetcher.Fetch(context.Background(), recordingServer.URL+"/stalls")

	if !webFetcherIsTimeout(err) {
		t.Fatalf("expected a timeout error while reading the body, got %v", err)
	}
	if elapsed := time.Since(startedAt); elapsed > 2*time.Second {
		t.Errorf("expected the fetch to stop quickly, took %v", elapsed)
	}
}
