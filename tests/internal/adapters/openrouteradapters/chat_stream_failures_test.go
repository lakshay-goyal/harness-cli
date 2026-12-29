package openrouteradapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	openrouteradapters "harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/types"
)

// streamChatFrom makes one chat call to a server with this handler and this limit for silence.
func streamChatFrom(ctx context.Context, t *testing.T, idleLimit time.Duration, handler http.HandlerFunc) (types.ChatResponse, error) {
	t.Helper()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	client := openrouteradapters.NewChatClientWithIdleLimit(httpServer.URL, func() (string, error) { return "sk-or-test", nil }, idleLimit)
	return client.StreamChat(ctx, types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})
}

// sendLine writes one line of the stream and sends it at once.
func sendLine(writer http.ResponseWriter, line string) {
	_, _ = io.WriteString(writer, line+"\n\n")
	_ = http.NewResponseController(writer).Flush()
}

// 013 AL-2, MS-3, RE-5: an error inside the stream keeps its code, whatever its JSON type, and the provider's reason.
func TestStreamChatKeepsTheCodeAndReasonOfAnErrorInsideTheStream(t *testing.T) {
	testCases := []struct {
		name       string
		failure    string
		wantCode   int
		wantReason string
		wantText   string
	}{
		{"a number", `{"code":502,"message":"Provider returned error"}`, 502, "", "Provider returned error"},
		{"a number as text", `{"code":"429","message":"slow down"}`, 429, "", "slow down"},
		{"the name of a server error", `{"code":"server_error","message":"Provider disconnected"}`, 500, "", "Provider disconnected"},
		{"the name of a rate limit", `{"code":"rate_limit_exceeded","message":"slow down"}`, 429, "", "slow down"},
		{"another name", `{"code":"bad_thing","message":"no"}`, 0, "", "no"},
		{"no code", `{"message":"no"}`, 0, "", "no"},
		{"a null code and metadata that is no object", `{"code":null,"message":"no","metadata":"x"}`, 0, "", "no"},
		{"a reason as text", `{"code":429,"message":"Provider returned error","metadata":{"raw":"m is rate-limited upstream"}}`,
			429, "m is rate-limited upstream", "Provider returned error (m is rate-limited upstream)"},
		{"a reason as JSON in text", `{"code":429,"message":"Provider returned error","metadata":{"raw":"{\"error\":{\"message\":\"too many tokens\"}}"}}`,
			429, "too many tokens", "Provider returned error (too many tokens)"},
		{"a reason as JSON", `{"code":400,"message":"Provider returned error","metadata":{"raw":{"error":{"message":"too long"}}}}`,
			400, "too long", "Provider returned error (too long)"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			client := startStreamingServer(t, &streamingServer{events: []string{`data: {"error":` + testCase.failure + `}`}})

			_, err := client.StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})

			var streamError *openrouteradapters.ChatStreamError
			if !errors.As(err, &streamError) {
				t.Fatalf("StreamChat() error = %v, want ChatStreamError", err)
			}
			if streamError.Code != testCase.wantCode || streamError.ProviderReason != testCase.wantReason || streamError.EndedEarly {
				t.Errorf("error = %+v, want code %d and reason %q", streamError, testCase.wantCode, testCase.wantReason)
			}
			if err.Error() != "OpenRouter stopped the stream: "+testCase.wantText {
				t.Errorf("text = %q, want it to end with %q", err, testCase.wantText)
			}
		})
	}
}

// 013 AL-2: only a stream that really ended early is marked, because the same error type refuses an unsafe address.
func TestStreamChatMarksOnlyAStreamThatEndedEarly(t *testing.T) {
	cutStream := startStreamingServer(t, &streamingServer{events: []string{`data: {"choices":[{"delta":{"content":"Half"}}]}`}})
	unsafeAddress := openrouteradapters.NewChatClient("http://example.com/api", func() (string, error) { return "sk-or-test", nil })
	for name, testCase := range map[string]struct {
		client    types.ChatClient
		wantEarly bool
	}{"cut stream": {cutStream, true}, "unsafe address": {unsafeAddress, false}} {
		t.Run(name, func(t *testing.T) {
			_, err := testCase.client.StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})

			var streamError *openrouteradapters.ChatStreamError
			if !errors.As(err, &streamError) || streamError.EndedEarly != testCase.wantEarly || streamError.Code != 0 {
				t.Errorf("StreamChat() error = %+v, want ended early = %v", err, testCase.wantEarly)
			}
		})
	}
}

// 013 AL-2, MS-3: however a stream breaks off, it is a stream that ended early and may be tried again.
func TestStreamChatMarksABrokenStreamAsEndedEarly(t *testing.T) {
	const halfToolCall = `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"run_ver`
	for name, handler := range map[string]http.HandlerFunc{
		"cut between two lines": func(writer http.ResponseWriter, _ *http.Request) {
			sendLine(writer, ": OPENROUTER PROCESSING")
			panic(http.ErrAbortHandler) // closes the connection at once
		},
		"cut in the middle of a line": func(writer http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(writer, halfToolCall)
			_ = http.NewResponseController(writer).Flush()
			panic(http.ErrAbortHandler)
		},
		"ended in the middle of a line": func(writer http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(writer, halfToolCall)
		},
		// Stands for every read error Forge has no rule for, such as "stream error: ... INTERNAL_ERROR" of HTTP/2.
		"broken in the transport": func(writer http.ResponseWriter, _ *http.Request) {
			connection, _, err := http.NewResponseController(writer).Hijack()
			if err != nil {
				t.Errorf("Hijack() error = %v", err)
				return
			}
			defer connection.Close()
			_, _ = io.WriteString(connection, "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\nnot a chunk\r\n")
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := streamChatFrom(context.Background(), t, time.Minute, handler)

			var streamError *openrouteradapters.ChatStreamError
			if !errors.As(err, &streamError) || !streamError.EndedEarly {
				t.Fatalf("StreamChat() error = %v, want a ChatStreamError that ended early", err)
			}
		})
	}
}

// A broken line with more lines behind it is a fault of the server, not a stream that ended early.
func TestStreamChatKeepsTheErrorOfABrokenLineInTheMiddle(t *testing.T) {
	client := startStreamingServer(t, &streamingServer{events: []string{`data: {"choices":[{"del`, "data: [DONE]"}})

	_, err := client.StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})

	var syntaxError *json.SyntaxError
	if !errors.As(err, &syntaxError) {
		t.Fatalf("StreamChat() error = %v, want the JSON error", err)
	}
}

// The model was finished, so only the end marker is missing and the answer is good.
func TestStreamChatAcceptsAFinishedAnswerWithACutEndMarker(t *testing.T) {
	response, err := streamChatFrom(context.Background(), t, time.Minute, func(writer http.ResponseWriter, _ *http.Request) {
		sendLine(writer, `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`)
		_, _ = io.WriteString(writer, "data: [DO")
	})

	if err != nil || response.Message.Content != "ok" {
		t.Fatalf("response = %+v, error = %v; want the answer", response, err)
	}
}

// 013 AL-3, MS-2: a server that stays connected but says nothing ends the call with its own error.
func TestStreamChatEndsASilentStream(t *testing.T) {
	const idleLimit = 100 * time.Millisecond
	for name, handler := range map[string]http.HandlerFunc{
		"after one piece": func(writer http.ResponseWriter, request *http.Request) {
			sendLine(writer, `data: {"choices":[{"delta":{"reasoning":"hm"}}]}`)
			<-request.Context().Done()
		},
		"in the body of an error": func(writer http.ResponseWriter, request *http.Request) {
			writer.WriteHeader(http.StatusBadGateway)
			sendLine(writer, `{"error":`)
			<-request.Context().Done()
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()

			_, err := streamChatFrom(ctx, t, idleLimit, handler)

			var idleError *openrouteradapters.ChatIdleError
			if !errors.As(err, &idleError) || idleError.IdleLimit != idleLimit {
				t.Fatalf("StreamChat() error = %v, want ChatIdleError", err)
			}
		})
	}
}

// 013 AL-3: every line counts as a sign of life, keep-alive comments included.
func TestStreamChatKeepsAStreamThatSendsOnlyComments(t *testing.T) {
	const idleLimit = time.Second

	response, err := streamChatFrom(context.Background(), t, idleLimit, func(writer http.ResponseWriter, _ *http.Request) {
		// Together the pauses are longer than the limit, but no single one is.
		for range 24 {
			sendLine(writer, ": OPENROUTER PROCESSING")
			time.Sleep(50 * time.Millisecond)
		}
		sendLine(writer, `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`)
		sendLine(writer, "data: [DONE]")
	})

	if err != nil || response.Message.Content != "ok" {
		t.Fatalf("response = %+v, error = %v; want the answer", response, err)
	}
}

// 013 AL-3: Esc during a silent stream stays a cancel, it is not a silent server.
func TestStreamChatCancelledByTheCallerIsNotAnIdleError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	_, err := streamChatFrom(ctx, t, time.Minute, func(writer http.ResponseWriter, request *http.Request) {
		sendLine(writer, ": OPENROUTER PROCESSING")
		cancel()
		<-request.Context().Done()
	})

	var idleError *openrouteradapters.ChatIdleError
	if !errors.Is(err, context.Canceled) || errors.As(err, &idleError) {
		t.Fatalf("StreamChat() error = %v, want context.Canceled", err)
	}
}

// 013 RE-3: Retry-After is a number of seconds or a date. A value nobody can use counts as no value.
func TestStreamChatReadsRetryAfter(t *testing.T) {
	inNinetySeconds := time.Now().Add(90 * time.Second).UTC().Format(http.TimeFormat)
	testCases := []struct {
		name    string
		header  string
		minimum time.Duration
		maximum time.Duration
	}{
		{"seconds", "20", 20 * time.Second, 20 * time.Second},
		{"seconds with spaces", " 20 ", 20 * time.Second, 20 * time.Second},
		{"a date", inNinetySeconds, 60 * time.Second, 90 * time.Second},
		{"a date in the past", "Wed, 21 Oct 2015 07:28:00 GMT", 0, 0},
		{"blank", "", 0, 0},
		{"zero", "0", 0, 0},
		{"negative", "-5", 0, 0},
		{"no number", "abc", 0, 0},
		{"a number that is too large for a duration", "99999999999999", 24 * time.Hour, 1000000 * time.Hour},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := streamChatFrom(context.Background(), t, time.Minute, func(writer http.ResponseWriter, _ *http.Request) {
				if testCase.header != "" {
					writer.Header().Set("Retry-After", testCase.header)
				}
				writer.WriteHeader(http.StatusTooManyRequests)
			})

			var statusError *openrouteradapters.ChatStatusError
			if !errors.As(err, &statusError) {
				t.Fatalf("StreamChat() error = %v, want ChatStatusError", err)
			}
			if statusError.RetryAfter < testCase.minimum || statusError.RetryAfter > testCase.maximum {
				t.Errorf("RetryAfter = %s, want %s to %s", statusError.RetryAfter, testCase.minimum, testCase.maximum)
			}
		})
	}
}

// 013 RE-5: the text of a status error is the reason in the body, or the start of a body that is not JSON.
func TestChatStatusErrorTextIsShortAndReadable(t *testing.T) {
	longWords := strings.Repeat("word ", 5000)
	longChinese := strings.Repeat("错", 400)
	testCases := []struct {
		name string
		body string
		want string
	}{
		{"OpenRouter's reason", `{"error":{"message":"Insufficient credits","code":402}}`, "Insufficient credits"},
		{"the provider's reason too", `{"error":{"message":"Provider returned error","metadata":{"raw":"{\"error\":{\"message\":\"quota\"}}"}}}`, "Provider returned error (quota)"},
		{"the same reason twice", `{"error":{"message":"quota reached","metadata":{"raw":"quota reached"}}}`, "quota reached"},
		{"only the provider's reason", `{"error":{"metadata":{"raw":"quota"}}}`, "quota"},
		{"an HTML page", "<html>\n  <title>Bad gateway</title>\n</html>", "<html> <title>Bad gateway</title> </html>"},
		{"a long text", longWords, strings.TrimSpace(longWords[:300]) + "…"},
		{"a long reason", `{"error":{"message":"` + longWords + `"}}`, strings.TrimSpace(longWords[:300]) + "…"},
		{"a long text without spaces", longChinese, strings.Repeat("错", 300) + "…"},
		{"a long text with only one space", "错误 " + longChinese, "错误 " + strings.Repeat("错", 297) + "…"},
		{"no body", "", "no reason given"},
		{"another JSON", `{"detail":"x"}`, `{"detail":"x"}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := &openrouteradapters.ChatStatusError{StatusCode: 402, Body: testCase.body}

			if want := "OpenRouter answered the chat call with HTTP 402: " + testCase.want; err.Error() != want {
				t.Errorf("text = %q, want %q", err, want)
			}
		})
	}
}

// A text is never cut inside a word, so half a key can never stay at the end where no redactor finds it any more.
func TestChatStatusErrorNeverCutsAWordInHalf(t *testing.T) {
	const key = "sk-or-v1-0123456789abcdef0123456789abcdef"
	for name, textBefore := range map[string]string{"after a space": strings.Repeat("x", 280) + " ", "after Chinese text": strings.Repeat("错", 280)} {
		t.Run(name, func(t *testing.T) {
			err := &openrouteradapters.ChatStatusError{StatusCode: 400, Body: textBefore + key + " is not valid"}

			if strings.Contains(err.Error(), "sk-or") {
				t.Errorf("text = %q, want no half key", err)
			}
		})
	}
}

// 013 MS-7: ADR 0009 sends reasoning blocks back unchanged, so two blocks never become one.
func TestStreamChatKeepsReasoningBlocksApart(t *testing.T) {
	testCases := []struct {
		name   string
		pieces []string
		want   string
	}{
		{"a summary and an encrypted block with the same index",
			[]string{`{"type":"reasoning.summary","summary":"Plan: ","index":0}`, `{"type":"reasoning.summary","summary":"ask","index":0}`,
				`{"type":"reasoning.encrypted","data":"QUJD","id":"a","index":0}`},
			`[{"type":"reasoning.summary","summary":"Plan: ask","index":0},{"type":"reasoning.encrypted","data":"QUJD","id":"a","index":0}]`},
		{"two encrypted blocks with the same index",
			[]string{`{"type":"reasoning.encrypted","data":"QUJD","id":"a","index":0}`, `{"type":"reasoning.encrypted","data":"REVG","id":"b","index":0}`},
			`[{"type":"reasoning.encrypted","data":"QUJD","id":"a","index":0},{"type":"reasoning.encrypted","data":"REVG","id":"b","index":0}]`},
		{"a late signature joins its block",
			[]string{`{"type":"reasoning.text","text":"hm","index":0}`, `{"type":"reasoning.encrypted","data":"QUJD","index":0}`,
				`{"type":"reasoning.text","signature":"sig","index":0}`},
			`[{"type":"reasoning.text","text":"hm","signature":"sig","index":0},{"type":"reasoning.encrypted","data":"QUJD","index":0}]`},
		{"a piece without a type joins the last block with its index",
			[]string{`{"type":"reasoning.text","text":"one","index":0}`, `{"type":"reasoning.text","text":"two","index":1}`, `{"signature":"sig","index":0}`},
			`[{"type":"reasoning.text","text":"one","signature":"sig","index":0},{"type":"reasoning.text","text":"two","index":1}]`},
		{"blocks keep the order they arrived in",
			[]string{`{"type":"reasoning.text","text":"one","index":1}`, `{"type":"reasoning.text","text":"two","index":0}`},
			`[{"type":"reasoning.text","text":"one","index":1},{"type":"reasoning.text","text":"two","index":0}]`},
		{"pieces that never name a type are one block",
			[]string{`{"text":"one ","index":0}`, `{"text":"two","index":0}`}, `[{"text":"one two","index":0}]`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			events := []string{}
			for _, piece := range testCase.pieces {
				events = append(events, `data: {"choices":[{"delta":{"reasoning_details":[`+piece+`]}}]}`)
			}
			events = append(events, `data: {"choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`, "data: [DONE]")
			client := startStreamingServer(t, &streamingServer{events: events})

			response, err := client.StreamChat(context.Background(), types.ChatRequest{Model: "m"}, func(types.ChatDelta) {})

			if err != nil || string(response.Message.ReasoningDetails) != testCase.want {
				t.Errorf("reasoning = %s (%v), want %s", response.Message.ReasoningDetails, err, testCase.want)
			}
			if !json.Valid(response.Message.ReasoningDetails) {
				t.Errorf("reasoning = %s, want valid JSON", response.Message.ReasoningDetails)
			}
		})
	}
}
