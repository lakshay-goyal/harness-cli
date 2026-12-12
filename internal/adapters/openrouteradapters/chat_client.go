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

// ChatClient streams one chat completion from OpenRouter, with tool calls and the model's reasoning.
type ChatClient interface {
	// StreamChat sends the conversation and calls onDelta for every piece of reasoning or text as it arrives.
	// It returns the whole assistant message once the model stops.
	StreamChat(ctx context.Context, request ChatRequest, onDelta func(ChatDelta)) (ChatResponse, error)
}

// ChatMessage is one message of the conversation, in the chat API's shape.
type ChatMessage struct {
	Role             string          `json:"role"`
	Content          string          `json:"content"`
	ToolCalls        []ToolCall      `json:"tool_calls,omitempty"`
	ToolCallID       string          `json:"tool_call_id,omitempty"`
	ReasoningDetails json.RawMessage `json:"reasoning_details,omitempty"`
}

// ToolCall is one call the model asks for.
type ToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ToolCallFunction `json:"function"`
}

// ToolCallFunction is the name of the called tool and its arguments as JSON text.
type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolDefinition describes one tool the model may call.
type ToolDefinition struct {
	Type     string                 `json:"type"`
	Function ToolFunctionDefinition `json:"function"`
}

// ToolFunctionDefinition is a tool's name, what it does, and the JSON Schema of its arguments.
type ToolFunctionDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// NewToolDefinition builds a function tool definition.
func NewToolDefinition(name string, description string, parameters json.RawMessage) ToolDefinition {
	return ToolDefinition{Type: toolTypeFunction, Function: ToolFunctionDefinition{Name: name, Description: description, Parameters: parameters}}
}

// ChatRequest is one call: the model, the conversation, the tools and how hard the model should think.
type ChatRequest struct {
	Model           string
	Messages        []ChatMessage
	Tools           []ToolDefinition
	ReasoningEffort string // "" turns reasoning off; otherwise low, medium or high
}

// ChatDelta is one streamed piece: reasoning text or answer text.
type ChatDelta struct {
	ReasoningText string
	ContentText   string
}

// ChatUsage is what one call used.
type ChatUsage struct {
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	CostUSD          float64 `json:"cost"`
}

// ChatResponse is the finished assistant message and why the model stopped.
type ChatResponse struct {
	Message      ChatMessage
	FinishReason string
	Usage        ChatUsage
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
func NewChatClient(apiBaseURL string, readAPIKey func() (string, error)) ChatClient {
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: chatConnectTimeout}
	return &chatClient{
		apiBaseURL: apiBaseURL,
		readAPIKey: readAPIKey,
		httpClient: &http.Client{Transport: transport, CheckRedirect: refuseRedirects},
	}
}

// StreamChat posts the request and reads the server-sent events until the model stops.
func (client *chatClient) StreamChat(ctx context.Context, request ChatRequest, onDelta func(ChatDelta)) (ChatResponse, error) {
	if !isSafeChatBaseURL(client.apiBaseURL) {
		return ChatResponse{}, &ChatStreamError{Message: "refusing to send the API key to " + client.apiBaseURL + " (https, or http on this computer only)"}
	}
	apiKey, err := client.readAPIKey()
	if err != nil {
		return ChatResponse{}, err
	}
	httpRequest, err := client.newHTTPRequest(ctx, request, apiKey)
	if err != nil {
		return ChatResponse{}, err
	}
	response, err := client.httpClient.Do(httpRequest)
	if err != nil {
		return ChatResponse{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return ChatResponse{}, readChatStatusError(response)
	}
	return readChatStream(response.Body, onDelta)
}

// newHTTPRequest encodes the body and sets the headers.
func (client *chatClient) newHTTPRequest(ctx context.Context, request ChatRequest, apiKey string) (*http.Request, error) {
	body, err := json.Marshal(newChatRequestBody(request))
	if err != nil {
		return nil, err
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, client.apiBaseURL+chatCompletionsPath, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpRequest.Header.Set(authorizationHeader, bearerPrefix+apiKey)
	httpRequest.Header.Set(contentTypeHeader, jsonContentType)
	httpRequest.Header.Set(chatTitleHeader, chatTitle)
	return httpRequest, nil
}

// chatRequestBody is the JSON body of one chat call.
type chatRequestBody struct {
	Model     string           `json:"model"`
	Messages  []ChatMessage    `json:"messages"`
	Tools     []ToolDefinition `json:"tools,omitempty"`
	Stream    bool             `json:"stream"`
	Reasoning *chatReasoning   `json:"reasoning,omitempty"`
	Usage     chatUsageOption  `json:"usage"`
}

type chatReasoning struct {
	Effort string `json:"effort"`
}

type chatUsageOption struct {
	Include bool `json:"include"`
}

// newChatRequestBody turns a request into the body OpenRouter expects, with the model id on the wire form.
func newChatRequestBody(request ChatRequest) chatRequestBody {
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
	Usage   *ChatUsage         `json:"usage"`
	Error   *chatStreamFailure `json:"error"`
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
	Index    int              `json:"index"`
	ID       string           `json:"id"`
	Function ToolCallFunction `json:"function"`
}

// readChatStream reads every event line and builds the finished response.
func readChatStream(body io.Reader, onDelta func(ChatDelta)) (ChatResponse, error) {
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
			return ChatResponse{}, err
		}
	}
	if err := scanner.Err(); err != nil {
		return ChatResponse{}, err
	}
	response := builder.response()
	// A stream cut off before the end would leave half a tool call or an empty answer: refuse it.
	if !sawDone && response.FinishReason == "" {
		return ChatResponse{}, &ChatStreamError{Message: "the stream ended before the model finished"}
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
