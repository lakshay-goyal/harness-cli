package openrouteradapters

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"harness_cli/internal/types"
)

// Chat completion settings (ADR 0009: the forge agent talks to OpenRouter's OpenAI-compatible chat API).
const (
	chatCompletionsPath   = "/v1/chat/completions"
	chatConnectTimeout    = 30 * time.Second
	chatMaxErrorBodyBytes = 64 << 10
	chatMaxLineBytes      = 4 << 20
	serverSentDataPrefix  = "data:"
	serverSentDoneMarker  = "[DONE]"
	chatTitleHeader       = "X-Title"
	chatTitle             = "Forge"
	contentTypeHeader     = "Content-Type"
	jsonContentType       = "application/json"
)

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

// ChatStatusError is returned when OpenRouter answers a chat call with a status other than 200.
type ChatStatusError struct {
	StatusCode int
	Body       string
}

func (e *ChatStatusError) Error() string {
	return "OpenRouter answered the chat call with HTTP " + strconv.Itoa(e.StatusCode) + ": " + e.Body
}

// ChatStreamError is returned when OpenRouter reports an error inside the stream.
type ChatStreamError struct {
	Message string
}

func (e *ChatStreamError) Error() string {
	return "OpenRouter stopped the stream: " + e.Message
}

type chatClient struct {
	apiBaseURL string
	readAPIKey func() (string, error)
	httpClient *http.Client
}

// NewChatClient builds a client that posts to apiBaseURL + "/v1/chat/completions". readAPIKey returns the key
// `forge login` saved; it is read on every call so a /login during a session takes effect at once.
func NewChatClient(apiBaseURL string, readAPIKey func() (string, error)) types.ChatClient {
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: chatConnectTimeout}
	return &chatClient{
		apiBaseURL: apiBaseURL,
		readAPIKey: readAPIKey,
		httpClient: &http.Client{Transport: transport, CheckRedirect: refuseRedirects},
	}
}

// StreamChat posts the request and reads the server-sent events until the model stops.
func (client *chatClient) StreamChat(ctx context.Context, request types.ChatRequest, onDelta func(types.ChatDelta)) (types.ChatResponse, error) {
	if !isSafeChatBaseURL(client.apiBaseURL) {
		return types.ChatResponse{}, &ChatStreamError{Message: (&UnsafeBaseURLError{BaseURL: client.apiBaseURL}).Error()}
	}
	apiKey, err := client.readAPIKey()
	if err != nil {
		return types.ChatResponse{}, err
	}
	httpRequest, err := client.newHTTPRequest(ctx, request, apiKey)
	if err != nil {
		return types.ChatResponse{}, err
	}
	response, err := client.httpClient.Do(httpRequest)
	if err != nil {
		return types.ChatResponse{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return types.ChatResponse{}, readChatStatusError(response)
	}
	return readChatStream(response.Body, onDelta)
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
	Model     string                 `json:"model"`
	Messages  []types.ChatMessage    `json:"messages"`
	Tools     []types.ToolDefinition `json:"tools,omitempty"`
	Stream    bool                   `json:"stream"`
	Reasoning *chatReasoning         `json:"reasoning,omitempty"`
	Usage     chatUsageOption        `json:"usage"`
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
		Messages: request.Messages,
		Tools:    request.Tools,
		Stream:   true,
		Usage:    chatUsageOption{Include: true},
	}
	if request.ReasoningEffort != "" {
		body.Reasoning = &chatReasoning{Effort: request.ReasoningEffort}
	}
	return body
}

// readChatStatusError reads a bounded part of an error body into a ChatStatusError.
func readChatStatusError(response *http.Response) error {
	body, err := io.ReadAll(io.LimitReader(response.Body, chatMaxErrorBodyBytes))
	if err != nil {
		return err
	}
	return &ChatStatusError{StatusCode: response.StatusCode, Body: strings.TrimSpace(string(body))}
}

// chatStreamChunk is one server-sent event of the stream.
type chatStreamChunk struct {
	Choices []chatStreamChoice `json:"choices"`
	Usage   *chatStreamUsage   `json:"usage"`
	Error   *chatStreamFailure `json:"error"`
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

type chatStreamFailure struct {
	Message string `json:"message"`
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

// readChatStream reads every event line and builds the finished response.
func readChatStream(body io.Reader, onDelta func(types.ChatDelta)) (types.ChatResponse, error) {
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64<<10), chatMaxLineBytes)
	builder := newChatResponseBuilder()
	sawDone := false
	for scanner.Scan() {
		payload, isData := serverSentPayload(scanner.Text())
		if !isData {
			continue
		}
		if payload == serverSentDoneMarker {
			sawDone = true
			break
		}
		if err := builder.addChunk(payload, onDelta); err != nil {
			return types.ChatResponse{}, err
		}
	}
	if err := scanner.Err(); err != nil {
		return types.ChatResponse{}, err
	}
	response := builder.response()
	// A stream cut off before the end would leave half a tool call or an empty answer: refuse it.
	if !sawDone && response.FinishReason == "" {
		return types.ChatResponse{}, &ChatStreamError{Message: "the stream ended before the model finished"}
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
