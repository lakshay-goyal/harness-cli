package webadapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/adapters/webadapters"
	"harness_cli/internal/sidecar"
	"harness_cli/internal/types"
)

// textExtractorFakeCall is one Call the fake sidecar client received, with its params as JSON.
type textExtractorFakeCall struct {
	method     string
	paramsJSON string
}

// textExtractorFakeSidecarClient is a sidecar.Client that answers text.extract from a script.
type textExtractorFakeSidecarClient struct {
	capabilities []string
	answerText   string
	answerTitle  string
	answerError  error
	cancelCall   context.CancelFunc // when set, the call cancels the caller and returns the context error
	calls        []textExtractorFakeCall
}

func (client *textExtractorFakeSidecarClient) Call(ctx context.Context, method string, params any, result any) error {
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		return err
	}
	client.calls = append(client.calls, textExtractorFakeCall{method: method, paramsJSON: string(paramsJSON)})
	if client.cancelCall != nil {
		client.cancelCall()
		return ctx.Err()
	}
	if client.answerError != nil {
		return client.answerError
	}
	answerJSON, err := json.Marshal(map[string]string{"text": client.answerText, "title": client.answerTitle})
	if err != nil {
		return err
	}
	return json.Unmarshal(answerJSON, result)
}

func (client *textExtractorFakeSidecarClient) Capabilities() []string {
	return append([]string(nil), client.capabilities...)
}

func (client *textExtractorFakeSidecarClient) Hello() types.HelloResult {
	return types.HelloResult{ProtocolVersion: 1, Language: sidecar.LanguagePython, Capabilities: client.Capabilities()}
}

func (client *textExtractorFakeSidecarClient) Close(ctx context.Context) error { return nil }

// textExtractorHTMLPage builds a fetched HTML page for the extractor tests.
func textExtractorHTMLPage(content string) types.FetchedPage {
	return types.FetchedPage{
		RequestedURL: "https://docs.example.com/guide",
		FinalURL:     "https://docs.example.com/guide",
		StatusCode:   200,
		MediaType:    "text/html",
		Content:      content,
	}
}

// T11
func TestExtractTextFromHTMLKeepsVisibleTextOnly(t *testing.T) {
	testCases := []struct {
		name          string
		htmlContent   string
		expectedText  string
		expectedTitle string
	}{
		{
			"spec example",
			"<p>Bulk&nbsp;senders <b>must</b></p><script>x()</script><li>one-click</li>",
			"Bulk\u00a0senders must\none-click",
			"",
		},
		{"script content is hidden", `<p>Visible</p><script>var quote = "hidden quote";</script>`, "Visible", ""},
		{"script text that looks like a tag", "<script>if (a</b) {}</script><p>after</p>", "after", ""},
		{"malformed html never fails", "<p>open <b>never closed", "open never closed", ""},
		{"entities are decoded", "<p>Tom &amp; Jerry &lt;3 &#169; &copy;</p>", "Tom & Jerry <3 © ©", ""},
		{"comments are dropped", "<p>a <!-- hidden words --> b</p>", "a b", ""},
		{
			"title is kept apart and head is skipped",
			`<html><head><title>The Title</title><meta name="x" content="meta words"><style>p{color:red}</style></head><body><h1>Heading</h1><p>Body</p></body></html>`,
			"Heading\nBody",
			"The Title",
		},
		{"block tags become lines", "<div>one</div><div>two</div><span>three</span> <span>four</span>", "one\ntwo\nthree four", ""},
		{"br breaks a line", "<p>one<br>two</p>", "one\ntwo", ""},
		{"other hidden elements", "<p>x</p><noscript>n</noscript><template>t</template><svg><text>s</text></svg><style>q</style>", "x", ""},
		{"whitespace collapses and empty lines drop", "<p>  lots   of \n\t space  </p><div>  </div><p>next</p>", "lots of space\nnext", ""},
		{"doctype and processing instructions dropped", `<!DOCTYPE html><?xml version="1.0"?><p>doc</p>`, "doc", ""},
		{"upper case tags", "<P>Up</P><SCRIPT>hidden()</SCRIPT>", "Up", ""},
		{
			"a body content tag ends an open head",
			"<!doctype html><html><head><meta charset=utf-8><title>T</title><p>Bulk senders must support one-click unsubscribe",
			"Bulk senders must support one-click unsubscribe",
			"T",
		},
		{"empty input", "", "", ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			extracted := webadapters.ExtractTextFromHTML(testCase.htmlContent)

			if extracted.Text != testCase.expectedText {
				t.Errorf("expected text %q, got %q", testCase.expectedText, extracted.Text)
			}
			if extracted.Title != testCase.expectedTitle {
				t.Errorf("expected title %q, got %q", testCase.expectedTitle, extracted.Title)
			}
			if extracted.Extractor != webadapters.ExtractorGo {
				t.Errorf("expected extractor %q, got %q", webadapters.ExtractorGo, extracted.Extractor)
			}
		})
	}
}

// T12
func TestTextExtractorRoutesToTheSidecarWhenAnnounced(t *testing.T) {
	t.Run("html goes to text.extract", func(t *testing.T) {
		client := &textExtractorFakeSidecarClient{
			capabilities: []string{"agent.run", webadapters.TextExtractCapability},
			answerText:   "from python",
			answerTitle:  "Python Title",
		}
		extractor := webadapters.NewTextExtractor(client)

		extracted, err := extractor.Extract(context.Background(), textExtractorHTMLPage("<p>Hello</p>"))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if extracted.Text != "from python" || extracted.Title != "Python Title" {
			t.Errorf("expected the sidecar's answer, got %+v", extracted)
		}
		if extracted.Extractor != webadapters.ExtractorPython || extracted.FellBack {
			t.Errorf("expected extractor python without fallback, got %+v", extracted)
		}
		if len(client.calls) != 1 || client.calls[0].method != "text.extract" {
			t.Fatalf("expected one text.extract call, got %+v", client.calls)
		}
		var sentParams map[string]any
		if err := json.Unmarshal([]byte(client.calls[0].paramsJSON), &sentParams); err != nil {
			t.Fatalf("params are not a JSON object: %v", err)
		}
		if sentParams["html"] != "<p>Hello</p>" || sentParams["url"] != "https://docs.example.com/guide" {
			t.Errorf("expected params {html, url}, got %s", client.calls[0].paramsJSON)
		}
		if len(sentParams) != 2 {
			t.Errorf("expected exactly the html and url params, got %s", client.calls[0].paramsJSON)
		}
	})

	t.Run("plain text is returned as is", func(t *testing.T) {
		client := &textExtractorFakeSidecarClient{capabilities: []string{webadapters.TextExtractCapability}}
		extractor := webadapters.NewTextExtractor(client)
		page := textExtractorHTMLPage("plain <b>text</b> as is")
		page.MediaType = "text/plain"

		extracted, err := extractor.Extract(context.Background(), page)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if extracted.Text != "plain <b>text</b> as is" || extracted.Extractor != webadapters.ExtractorPlain {
			t.Errorf("expected the plain page unchanged, got %+v", extracted)
		}
		if len(client.calls) != 0 {
			t.Errorf("expected no sidecar call, got %d", len(client.calls))
		}
	})

	t.Run("exactly 1 MiB still goes to the sidecar", func(t *testing.T) {
		client := &textExtractorFakeSidecarClient{capabilities: []string{webadapters.TextExtractCapability}, answerText: "big"}
		extractor := webadapters.NewTextExtractor(client)
		content := "<p>" + strings.Repeat("a", webadapters.MaxSidecarExtractBytes-len("<p></p>")) + "</p>"

		extracted, err := extractor.Extract(context.Background(), textExtractorHTMLPage(content))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if extracted.Extractor != webadapters.ExtractorPython || len(client.calls) != 1 {
			t.Errorf("expected the sidecar for exactly %d bytes, got %+v with %d calls", webadapters.MaxSidecarExtractBytes, extracted.Extractor, len(client.calls))
		}
	})
}

// T13
func TestTextExtractorFallsBackToGo(t *testing.T) {
	smallHTML := "<p>Hello <b>world</b></p>"
	oversizeHTML := "<p>" + strings.Repeat("é", webadapters.MaxSidecarExtractBytes/2) + "</p>" // fewer runes than 1 MiB, more bytes
	testCases := []struct {
		name             string
		client           *textExtractorFakeSidecarClient // nil means no sidecar at all
		htmlContent      string
		expectedFellBack bool
		expectedCalls    int
	}{
		{"no sidecar", nil, smallHTML, false, 0},
		{"sidecar without text.extract", &textExtractorFakeSidecarClient{capabilities: []string{"agent.run"}}, smallHTML, false, 0},
		{"sidecar error", &textExtractorFakeSidecarClient{capabilities: []string{webadapters.TextExtractCapability}, answerError: errors.New("invalid params: html is not a string")}, smallHTML, true, 1},
		{"sidecar answers empty text for real html", &textExtractorFakeSidecarClient{capabilities: []string{webadapters.TextExtractCapability}, answerText: ""}, smallHTML, true, 1},
		{"html over 1 MiB in UTF-8 bytes", &textExtractorFakeSidecarClient{capabilities: []string{webadapters.TextExtractCapability}, answerText: "never"}, oversizeHTML, false, 0},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var client types.Client
			if testCase.client != nil {
				client = testCase.client
			}
			extractor := webadapters.NewTextExtractor(client)

			extracted, err := extractor.Extract(context.Background(), textExtractorHTMLPage(testCase.htmlContent))

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if extracted.Extractor != webadapters.ExtractorGo {
				t.Errorf("expected extractor go, got %q", extracted.Extractor)
			}
			if extracted.FellBack != testCase.expectedFellBack {
				t.Errorf("expected FellBack %v, got %v", testCase.expectedFellBack, extracted.FellBack)
			}
			if expectedText := webadapters.ExtractTextFromHTML(testCase.htmlContent).Text; extracted.Text != expectedText {
				t.Errorf("expected the Go extractor's text, got %q", extracted.Text)
			}
			if testCase.client != nil && len(testCase.client.calls) != testCase.expectedCalls {
				t.Errorf("expected %d sidecar calls, got %d", testCase.expectedCalls, len(testCase.client.calls))
			}
		})
	}

	t.Run("cancelled during the sidecar call", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		client := &textExtractorFakeSidecarClient{capabilities: []string{webadapters.TextExtractCapability}, cancelCall: cancel}
		extractor := webadapters.NewTextExtractor(client)

		extracted, err := extractor.Extract(ctx, textExtractorHTMLPage(smallHTML))

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if extracted.Text != "" || extracted.FellBack {
			t.Errorf("expected no fallback after cancellation, got %+v", extracted)
		}
	})
}
