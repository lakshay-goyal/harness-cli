package openrouteradapters

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"harness_cli/internal/types"
)

// Chat completion settings (ADR 0009: the forge agent talks to OpenRouter's OpenAI-compatible chat API).
const (
	chatCompletionsPath   = "/v1/chat/completions"
	chatConnectTimeout    = 30 * time.Second // for the connection, and again for the first line of the answer
	chatTLSTimeout        = 10 * time.Second
	chatMaxErrorBodyBytes = 64 << 10
	chatMaxLineBytes      = 4 << 20
	serverSentDataPrefix  = "data:"
	serverSentDoneMarker  = "[DONE]"
	chatTitleHeader       = "X-Title"
	chatTitle             = "Forge"
	contentTypeHeader     = "Content-Type"
	jsonContentType       = "application/json"
)

// DefaultChatIdleLimit is how long an answer may stay silent. It is long, because some models think for minutes
// without sending a word.
const DefaultChatIdleLimit = 300 * time.Second

// The roles a chat message can have.
const (
	ChatRoleSystem    = "system"
	ChatRoleUser      = "user"
	ChatRoleAssistant = "assistant"
	ChatRoleTool      = "tool"
)

// toolTypeFunction is the only tool type the chat API knows.
const toolTypeFunction = "function"

// NewToolDefinition builds a function tool definition.
func NewToolDefinition(name string, description string, parameters json.RawMessage) types.ToolDefinition {
	return types.ToolDefinition{Type: toolTypeFunction, Function: types.ToolFunctionDefinition{Name: name, Description: description, Parameters: parameters}}
}

type chatClient struct {
	apiBaseURL string
	readAPIKey func() (string, error)
	httpClient *http.Client
	idleLimit  time.Duration
}

// NewChatClient builds a client that posts to apiBaseURL + "/v1/chat/completions". readAPIKey returns the key
// `forge login` saved; it is read on every call so a /login during a session takes effect at once.
func NewChatClient(apiBaseURL string, readAPIKey func() (string, error)) types.ChatClient {
	return NewChatClientWithIdleLimit(apiBaseURL, readAPIKey, DefaultChatIdleLimit)
}

// NewChatClientWithIdleLimit is NewChatClient with another limit for the silence between two lines of an answer.
func NewChatClientWithIdleLimit(apiBaseURL string, readAPIKey func() (string, error), idleLimit time.Duration) types.ChatClient {
	dialer := &net.Dialer{Timeout: chatConnectTimeout}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   chatTLSTimeout,
		ResponseHeaderTimeout: chatConnectTimeout,
		ForceAttemptHTTP2:     true, // a transport with its own dialer uses HTTP/1.1 without this
	}
	return &chatClient{
		apiBaseURL: apiBaseURL,
		readAPIKey: readAPIKey,
		httpClient: &http.Client{Transport: transport, CheckRedirect: refuseRedirects},
		idleLimit:  idleLimit,
	}
}

// StreamChat posts the request and reads the server-sent events until the model stops. A server that keeps the
// connection open but sends nothing for idleLimit ends the call with a ChatIdleError. An answer that began and then failed
// still returns what it used so far (types.ChatClient).
func (client *chatClient) StreamChat(ctx context.Context, request types.ChatRequest, onDelta func(types.ChatDelta)) (types.ChatResponse, error) {
	// 1. Check the address before the key is read, and build the request.
	if !isSafeChatBaseURL(client.apiBaseURL) {
		return types.ChatResponse{}, &ChatStreamError{Message: (&UnsafeBaseURLError{BaseURL: client.apiBaseURL}).Error()}
	}
	apiKey, err := client.readAPIKey()
	if err != nil {
		return types.ChatResponse{}, err
	}
	streamContext, stopStream := context.WithCancelCause(ctx)
	defer stopStream(nil)
	httpRequest, err := client.newHTTPRequest(streamContext, request, apiKey)
	if err != nil {
		return types.ChatResponse{}, err
	}

	// 2. Send it. The transport limits how long this may take.
	httpResponse, err := client.httpClient.Do(httpRequest)
	if err != nil {
		return types.ChatResponse{}, err
	}
	defer httpResponse.Body.Close()

	// 3. Read the answer. The timer stops the stream when no line arrives for idleLimit (ADR 0005).
	idleTimer := time.AfterFunc(client.idleLimit, func() { stopStream(&ChatIdleError{IdleLimit: client.idleLimit}) })
	defer idleTimer.Stop()
	response, err := readChatAnswer(httpResponse, onDelta, func() { idleTimer.Reset(client.idleLimit) })

	// 4. Say that the server went silent, but only when the caller did not cancel the call itself.
	var idleError *ChatIdleError
	if err != nil && ctx.Err() == nil && errors.As(context.Cause(streamContext), &idleError) {
		return response, idleError
	}
	return response, err
}

// readChatAnswer reads the stream of a good answer, or the reason of a refused one.
func readChatAnswer(httpResponse *http.Response, onDelta func(types.ChatDelta), onLine func()) (types.ChatResponse, error) {
	if httpResponse.StatusCode != http.StatusOK {
		return types.ChatResponse{}, readChatStatusError(httpResponse)
	}
	return readChatStream(httpResponse.Body, onDelta, onLine)
}

// newHTTPRequest encodes the body and sets the headers.
func (client *chatClient) newHTTPRequest(ctx context.Context, request types.ChatRequest, apiKey string) (*http.Request, error) {
	body, err := json.Marshal(newChatRequestBody(request))
	if err != nil {
		return nil, err
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, client.apiBaseURL+chatCompletionsPath, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set(AuthorizationHeader, bearerPrefix+apiKey)
	httpRequest.Header.Set(contentTypeHeader, jsonContentType)
	httpRequest.Header.Set(chatTitleHeader, chatTitle)
	return httpRequest, nil
}

// chatRequestBody is the JSON body of one chat call.
type chatRequestBody struct {
	Model     string            `json:"model"`
	Messages  []chatBodyMessage `json:"messages"`
	Tools     []chatBodyTool    `json:"tools,omitempty"`
	Stream    bool              `json:"stream"`
	Reasoning *chatReasoning    `json:"reasoning,omitempty"`
	Usage     chatUsageOption   `json:"usage"`
}

type chatReasoning struct {
	Effort string `json:"effort"`
}

type chatUsageOption struct {
	Include bool `json:"include"`
}

// newChatRequestBody turns a request into the body OpenRouter expects, with the model id on the wire form.
func newChatRequestBody(request types.ChatRequest) chatRequestBody {
	body := chatRequestBody{
		Model:    ToOpenRouterModel(request.Model),
		Messages: newChatBodyMessages(request.Messages),
		Tools:    newChatBodyTools(request.Tools),
		Stream:   true,
		Usage:    chatUsageOption{Include: true},
	}
	if request.ReasoningEffort != "" {
		body.Reasoning = &chatReasoning{Effort: request.ReasoningEffort}
	}
	addCacheMarks(&body)
	return body
}

// readChatStatusError reads a bounded part of an error body into a ChatStatusError.
func readChatStatusError(response *http.Response) error {
	body, err := io.ReadAll(io.LimitReader(response.Body, chatMaxErrorBodyBytes))
	if err != nil {
		return err
	}
	return &ChatStatusError{StatusCode: response.StatusCode, Body: strings.TrimSpace(string(body)), RetryAfter: retryAfterOf(response.Header)}
}

// chatStreamChunk is one server-sent event of the stream.
type chatStreamChunk struct {
	ID      string             `json:"id"` // OpenRouter's id of the call, the same in every event
	Choices []chatStreamChoice `json:"choices"`
	Usage   *chatStreamUsage   `json:"usage"`
	Error   *chatFailure       `json:"error"`
}

// chatStreamUsage is what the call used. Cost is nil when OpenRouter sent none, which is not the same as free.
// Reasoning tokens may arrive top-level or inside completion_tokens_details (OpenAI-compatible usage).
type chatStreamUsage struct {
	PromptTokens            int                          `json:"prompt_tokens"`
	CompletionTokens        int                          `json:"completion_tokens"`
	Cost                    *float64                     `json:"cost"`
	ReasoningTokens         *int                         `json:"reasoning_tokens,omitempty"`
	CompletionTokensDetails *chatCompletionTokensDetails `json:"completion_tokens_details,omitempty"`
}

// chatCompletionTokensDetails is the nested token breakdown OpenRouter or its providers may send.
type chatCompletionTokensDetails struct {
	ReasoningTokens *int `json:"reasoning_tokens,omitempty"`
}

type chatStreamChoice struct {
	Delta        chatStreamDelta `json:"delta"`
	FinishReason *string         `json:"finish_reason"`
}

type chatStreamDelta struct {
	Content          string                `json:"content"`
	Reasoning        string                `json:"reasoning"`
	ToolCalls        []chatStreamToolCall  `json:"tool_calls"`
	ReasoningDetails []chatReasoningDetail `json:"reasoning_details"`
}

type chatStreamToolCall struct {
	Index    int                    `json:"index"`
	ID       string                 `json:"id"`
	Function types.ToolCallFunction `json:"function"`
}

// readChatStream reads every event line and builds the finished response. It calls onLine for every line, keep-alive
// comments included. With an error it returns what the answer used until then.
func readChatStream(body io.Reader, onDelta func(types.ChatDelta), onLine func()) (types.ChatResponse, error) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64<<10), chatMaxLineBytes)
	builder := newChatResponseBuilder()
	sawDone := false
	for scanner.Scan() {
		onLine()
		payload, isData := serverSentPayload(scanner.Text())
		if !isData {
			continue
		}
		if payload == serverSentDoneMarker {
			sawDone = true
			break
		}
		err := builder.addChunk(payload, onDelta)
		if isBrokenJSON(err) && !scanner.Scan() {
			break // no line follows, so the stream was cut in the middle of this one
		}
		if err != nil {
			return builder.failedResponse(), err
		}
	}
	if err := scanner.Err(); err != nil {
		return builder.failedResponse(), errorOfStreamRead(err)
	}
	response := builder.response()
	// A stream cut off before the end would leave half a tool call or an empty answer: refuse it.
	if !sawDone && response.FinishReason == "" {
		return builder.failedResponse(), &ChatStreamError{Message: "the stream ended before the model finished", EndedEarly: true}
	}
	return response, nil
}

// isSafeChatBaseURL reports whether the key may be sent to this base URL: https anywhere, or plain http only to
// this computer (the tests' local server).
func isSafeChatBaseURL(apiBaseURL string) bool {
	parsedURL, err := url.Parse(apiBaseURL)
	if err != nil || parsedURL.Host == "" {
		return false
	}
	if parsedURL.Scheme == "https" {
		return true
	}
	hostName := parsedURL.Hostname()
	isLoopback := hostName == "localhost" || hostName == "127.0.0.1" || hostName == "::1"
	return parsedURL.Scheme == "http" && isLoopback
}

// serverSentPayload returns the text after "data:" and whether the line was a data line. Comment lines
// (": OPENROUTER PROCESSING") and blank lines are not data.
func serverSentPayload(line string) (string, bool) {
	if !strings.HasPrefix(line, serverSentDataPrefix) {
		return "", false
	}
	return strings.TrimSpace(strings.TrimPrefix(line, serverSentDataPrefix)), true
}
