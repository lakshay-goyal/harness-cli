package webadapters_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"

	"harness_cli/internal/adapters/webadapters"
	"harness_cli/internal/apperrors/researcherrors"
)

// robotsForgeOverStarBody is the E24 robots.txt: a Forge group and a "*" group that disallows everything.
const robotsForgeOverStarBody = `User-agent: forge
Disallow: /private
Allow: /private/ok

User-agent: *
Disallow: /
`

// T08
func TestRobotsAllowsFollowsRFC9309(t *testing.T) {
	testCases := []struct {
		name          string
		robotsBody    string
		requestPath   string
		expectAllowed bool
	}{
		{"forge group allows the longer allow rule", robotsForgeOverStarBody, "/private/ok", true},
		{"forge group disallows the private path", robotsForgeOverStarBody, "/private/x", false},
		{"forge group wins over the star group", robotsForgeOverStarBody, "/public", true},
		{"star group used when no forge group", "User-agent: *\nDisallow: /tmp\n", "/tmp/a", false},
		{"star group allows other paths", "User-agent: *\nDisallow: /tmp\n", "/other", true},
		{"dollar anchors the end", "User-agent: *\nDisallow: /*.pdf$\n", "/doc.pdf", false},
		{"dollar does not match a longer path", "User-agent: *\nDisallow: /*.pdf$\n", "/doc.pdfx", true},
		{"dollar does not match a query", "User-agent: *\nDisallow: /*.pdf$\n", "/doc.pdf?x=1", true},
		{"star matches any run", "User-agent: *\nDisallow: /a*/b\n", "/a123/b/c", false},
		{"star still needs the rest", "User-agent: *\nDisallow: /a*/b\n", "/a/c", true},
		{"longest match wins for disallow", "User-agent: *\nAllow: /p\nDisallow: /p/q\n", "/p/q/r", false},
		{"shorter allow applies elsewhere", "User-agent: *\nAllow: /p\nDisallow: /p/q\n", "/p/x", true},
		{"longest match wins for allow", "User-agent: *\nDisallow: /p\nAllow: /p/q\n", "/p/q", true},
		{"allow wins a tie", "User-agent: *\nDisallow: /page\nAllow: /page\n", "/page", true},
		{"empty disallow matches nothing", "User-agent: *\nDisallow:\n", "/anything", true},
		{"no groups allow everything", "# nothing here\n", "/anything", true},
		{"empty file allows everything", "", "/anything", true},
		{"token match is case-insensitive", "USER-AGENT: FORGE\nDISALLOW: /x\n", "/x", false},
		{"forge groups are merged (first)", "User-agent: forge\nDisallow: /a\n\nUser-agent: Forge\nDisallow: /b\n", "/a", false},
		{"forge groups are merged (second)", "User-agent: forge\nDisallow: /a\n\nUser-agent: Forge\nDisallow: /b\n", "/b", false},
		{"several user-agent lines share one group", "User-agent: other\nUser-agent: forge\nDisallow: /m\n", "/m", false},
		{"other bots' groups are ignored", "User-agent: otherbot\nDisallow: /\n", "/page", true},
		{"query is part of the match", "User-agent: *\nDisallow: /search?q=\n", "/search?q=x", false},
		{"robots.txt is always allowed", "User-agent: *\nDisallow: /\n", "/robots.txt", true},
		{"comments are ignored", "User-agent: * # all bots\nDisallow: /c # private\n", "/c/x", false},
		{"a leading UTF-8 BOM is ignored", "\uFEFFUser-agent: *\nDisallow: /\n", "/x", false},
		{"windows line endings", "User-agent: *\r\nDisallow: /w\r\n", "/w", false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			allowed := webadapters.RobotsAllows(testCase.robotsBody, "Forge", testCase.requestPath)

			if allowed != testCase.expectAllowed {
				t.Errorf("expected allowed=%v for %s, got %v", testCase.expectAllowed, testCase.requestPath, allowed)
			}
		})
	}
}

// robotsServerWith starts a recording server whose /robots.txt is answered by robotsHandler and whose
// other paths serve a small HTML page.
func robotsServerWith(t *testing.T, robotsHandler http.HandlerFunc) *webFetcherRecordingServer {
	t.Helper()
	return newWebFetcherRecordingServer(t, func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasPrefix(request.URL.Path, "/robots") {
			robotsHandler(writer, request)
			return
		}
		writer.Header().Set("Content-Type", "text/html")
		_, _ = writer.Write([]byte("<p>page</p>"))
	})
}

// robotsTextHandler answers with a robots.txt body.
func robotsTextHandler(robotsBody string) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "text/plain")
		_, _ = writer.Write([]byte(robotsBody))
	}
}

// T09
func TestFetchAppliesRobotsAndCachesItPerHost(t *testing.T) {
	t.Run("disallowed path is refused and the page is not requested", func(t *testing.T) {
		recordingServer := robotsServerWith(t, robotsTextHandler("User-agent: *\nDisallow: /private\n"))
		fetcher := webadapters.NewWebFetcher(webFetcherTestSettings())

		_, refusedError := fetcher.Fetch(context.Background(), recordingServer.URL+"/private/page")
		_, firstError := fetcher.Fetch(context.Background(), recordingServer.URL+"/public")
		_, secondError := fetcher.Fetch(context.Background(), recordingServer.URL+"/public2")

		if reason := webFetcherRefusalReason(t, refusedError); reason != researcherrors.FetchRefusedRobotsDisallowed {
			t.Errorf("expected reason %q, got %q", researcherrors.FetchRefusedRobotsDisallowed, reason)
		}
		if recordingServer.requestCount("/private/page") != 0 {
			t.Error("expected the disallowed page never to be requested")
		}
		if firstError != nil || secondError != nil {
			t.Fatalf("expected allowed pages to be fetched, got %v and %v", firstError, secondError)
		}
		if count := recordingServer.requestCount("/robots.txt"); count != 1 {
			t.Errorf("expected robots.txt once for the host, got %d", count)
		}
	})

	t.Run("robots 404 allows everything", func(t *testing.T) {
		recordingServer := robotsServerWith(t, http.NotFound)
		fetcher := webadapters.NewWebFetcher(webFetcherTestSettings())

		page, err := fetcher.Fetch(context.Background(), recordingServer.URL+"/any")

		if err != nil {
			t.Fatalf("expected the page to be fetched, got %v", err)
		}
		if page.Content != "<p>page</p>" {
			t.Errorf("expected the page content, got %q", page.Content)
		}
	})

	t.Run("robots 503 disallows everything and is remembered", func(t *testing.T) {
		recordingServer := robotsServerWith(t, func(writer http.ResponseWriter, request *http.Request) {
			http.Error(writer, "down", http.StatusServiceUnavailable)
		})
		fetcher := webadapters.NewWebFetcher(webFetcherTestSettings())

		_, firstError := fetcher.Fetch(context.Background(), recordingServer.URL+"/one")
		_, secondError := fetcher.Fetch(context.Background(), recordingServer.URL+"/two")

		for _, err := range []error{firstError, secondError} {
			if reason := webFetcherRefusalReason(t, err); reason != researcherrors.FetchRefusedRobotsDisallowed {
				t.Errorf("expected reason %q, got %q", researcherrors.FetchRefusedRobotsDisallowed, reason)
			}
		}
		if recordingServer.requestCount("/one")+recordingServer.requestCount("/two") != 0 {
			t.Error("expected no page to be requested")
		}
		if count := recordingServer.requestCount("/robots.txt"); count != 1 {
			t.Errorf("expected the 503 answer to be kept for the fetcher's life, robots asked %d times", count)
		}
	})

	t.Run("robots unreachable returns the raw network error", func(t *testing.T) {
		closedServer := robotsServerWith(t, http.NotFound)
		closedURL := closedServer.URL
		closedServer.Close()
		fetcher := webadapters.NewWebFetcher(webFetcherTestSettings())

		_, err := fetcher.Fetch(context.Background(), closedURL+"/page")

		if err == nil {
			t.Fatal("expected an error when robots.txt cannot be reached")
		}
		var refusedError *researcherrors.ErrPageFetchRefused
		if errors.As(err, &refusedError) {
			t.Fatalf("expected the raw network error, got ErrPageFetchRefused %v", err)
		}
		var networkError net.Error
		if !errors.As(err, &networkError) {
			t.Errorf("expected a net.Error, got %T %v", err, err)
		}
	})

	t.Run("only the first 500 KiB of robots is parsed", func(t *testing.T) {
		padding := strings.Repeat("# "+strings.Repeat("p", 97)+"\n", 6*1024) // 600 KiB of comment lines
		robotsBody := "User-agent: *\nDisallow: /early\n" + padding + "Disallow: /late\n"
		recordingServer := robotsServerWith(t, robotsTextHandler(robotsBody))
		fetcher := webadapters.NewWebFetcher(webFetcherTestSettings())

		_, earlyError := fetcher.Fetch(context.Background(), recordingServer.URL+"/early")
		_, lateError := fetcher.Fetch(context.Background(), recordingServer.URL+"/late")

		if reason := webFetcherRefusalReason(t, earlyError); reason != researcherrors.FetchRefusedRobotsDisallowed {
			t.Errorf("expected /early disallowed, got %q", reason)
		}
		if lateError != nil {
			t.Errorf("expected the rule after 500 KiB to be ignored, got %v", lateError)
		}
	})

	t.Run("robots redirects are followed", func(t *testing.T) {
		recordingServer := robotsServerWith(t, func(writer http.ResponseWriter, request *http.Request) {
			switch request.URL.Path {
			case "/robots.txt":
				http.Redirect(writer, request, "/robots-step", http.StatusMovedPermanently)
			case "/robots-step":
				http.Redirect(writer, request, "/robots-final", http.StatusFound)
			default:
				robotsTextHandler("User-agent: *\nDisallow: /x\n")(writer, request)
			}
		})
		fetcher := webadapters.NewWebFetcher(webFetcherTestSettings())

		_, err := fetcher.Fetch(context.Background(), recordingServer.URL+"/x")

		if reason := webFetcherRefusalReason(t, err); reason != researcherrors.FetchRefusedRobotsDisallowed {
			t.Errorf("expected the redirected robots rules to apply, got %q", reason)
		}
	})

	t.Run("a robots redirect loop disallows everything", func(t *testing.T) {
		recordingServer := robotsServerWith(t, func(writer http.ResponseWriter, request *http.Request) {
			http.Redirect(writer, request, "/robots.txt", http.StatusFound)
		})
		fetcher := webadapters.NewWebFetcher(webFetcherTestSettings())

		_, err := fetcher.Fetch(context.Background(), recordingServer.URL+"/page")

		if reason := webFetcherRefusalReason(t, err); reason != researcherrors.FetchRefusedRobotsDisallowed {
			t.Errorf("expected reason %q, got %q", researcherrors.FetchRefusedRobotsDisallowed, reason)
		}
		if recordingServer.requestCount("/page") != 0 {
			t.Error("expected the page never to be requested")
		}
	})
}
