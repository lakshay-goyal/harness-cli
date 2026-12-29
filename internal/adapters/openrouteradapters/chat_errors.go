package openrouteradapters

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	// maxErrorTextRunes is how much of a provider's error text the person reads.
	maxErrorTextRunes = 300
	// noReasonText is shown when an error came without any text.
	noReasonText = "no reason given"
	// retryAfterHeader is the header in which a server says when to come back.
	retryAfterHeader = "Retry-After"
	// maxRetryAfterSeconds bounds the header's number (30 days), so it always fits in a time.Duration.
	maxRetryAfterSeconds = 30 * 24 * 60 * 60
)

// statusOfErrorName gives the HTTP status of the errors that OpenRouter names with a word instead of a number.
var statusOfErrorName = map[string]int{
	"server_error":        http.StatusInternalServerError,
	"rate_limit_exceeded": http.StatusTooManyRequests,
}

// ChatStatusError is returned when OpenRouter answers a chat call with a status other than 200.
type ChatStatusError struct {
	StatusCode int
	Body       string        // the whole answer, for the checks that look for words in it
	RetryAfter time.Duration // how long OpenRouter asks to wait; 0 when it named no usable time
}

func (e *ChatStatusError) Error() string {
	return "OpenRouter answered the chat call with HTTP " + strconv.Itoa(e.StatusCode) + ": " + readableErrorText(e.Body)
}

// ChatStreamError is returned when OpenRouter reports an error inside the stream, when the stream ends too early, and
// when the address is not safe. Only the first two can pass by themselves, so they are marked with Code and EndedEarly.
type ChatStreamError struct {
	Message        string
	Code           int    // the HTTP status OpenRouter named for the failure; 0 when it named none
	ProviderReason string // what the provider behind OpenRouter said; "" when OpenRouter did not pass it on
	EndedEarly     bool   // the stream ended before the model finished
}

func (e *ChatStreamError) Error() string {
	return "OpenRouter stopped the stream: " + joinReasons(e.Message, e.ProviderReason)
}

// ChatIdleError is returned when OpenRouter keeps the connection open but sends nothing for too long.
type ChatIdleError struct {
	IdleLimit time.Duration
}

func (e *ChatIdleError) Error() string {
	return "OpenRouter sent nothing for " + e.IdleLimit.String()
}

// chatErrorBody is the JSON OpenRouter sends for an error, as the body of an answer or as one event of the stream.
type chatErrorBody struct {
	Error *chatFailure `json:"error"`
}

// chatFailure is the error itself. Code can be a number or a text, and Metadata can hold the provider's own answer.
type chatFailure struct {
	Code     json.RawMessage `json:"code"`
	Message  string          `json:"message"`
	Metadata json.RawMessage `json:"metadata"`
}

// newChatStreamError turns an error event of the stream into a ChatStreamError.
func newChatStreamError(failure chatFailure) *ChatStreamError {
	return &ChatStreamError{Message: failure.Message, Code: statusOfFailure(failure.Code), ProviderReason: providerReasonOf(failure)}
}

// isBrokenJSON reports whether an event of the stream could not be read, because its JSON is not complete or not valid.
func isBrokenJSON(err error) bool {
	var syntaxError *json.SyntaxError
	return errors.As(err, &syntaxError)
}

// errorOfStreamRead turns an error of the connection into a stream that ended early, whatever the protocol calls it.
// A cancelled call and a line that is too long keep their own error, because another try would not help.
func errorOfStreamRead(err error) error {
	wasCancelled := errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
	if wasCancelled || errors.Is(err, bufio.ErrTooLong) {
		return err
	}
	return &ChatStreamError{Message: "the connection broke before the model finished: " + err.Error(), EndedEarly: true}
}

// statusOfFailure reads the code of a failure: 429, "429" or a known name. Anything else is 0.
func statusOfFailure(code json.RawMessage) int {
	codeText := strings.Trim(string(code), `"`)
	if status, isKnownName := statusOfErrorName[codeText]; isKnownName {
		return status
	}
	status, err := strconv.Atoi(codeText)
	if err != nil {
		return 0
	}
	return status
}

// providerReasonOf returns what the provider behind OpenRouter said (metadata.raw), or "". The provider's answer is a
// text or JSON, and the text is often JSON again with the reason in error.message.
func providerReasonOf(failure chatFailure) string {
	var metadata struct {
		Raw json.RawMessage `json:"raw"`
	}
	if err := json.Unmarshal(failure.Metadata, &metadata); err != nil || len(metadata.Raw) == 0 {
		return ""
	}
	rawText := string(metadata.Raw)
	var plainText string
	if err := json.Unmarshal(metadata.Raw, &plainText); err == nil {
		rawText = plainText
	}
	var providerBody chatErrorBody
	if err := json.Unmarshal([]byte(rawText), &providerBody); err == nil && providerBody.Error != nil && providerBody.Error.Message != "" {
		rawText = providerBody.Error.Message
	}
	return shortenErrorText(rawText)
}

// readableErrorText is the reason inside the body of an error answer. A body that is not OpenRouter's JSON, such as an
// HTML page, is shown as it is, but only its start.
func readableErrorText(body string) string {
	var errorBody chatErrorBody
	if err := json.Unmarshal([]byte(body), &errorBody); err != nil || errorBody.Error == nil {
		return joinReasons(body, "")
	}
	return joinReasons(errorBody.Error.Message, providerReasonOf(*errorBody.Error))
}

// joinReasons is OpenRouter's message with the provider's reason behind it, when that says something more.
func joinReasons(message string, providerReason string) string {
	message = shortenErrorText(message)
	if message == "" && providerReason == "" {
		return noReasonText
	}
	if message == "" {
		return providerReason
	}
	if providerReason == "" || strings.Contains(message, providerReason) {
		return message
	}
	return message + " (" + providerReason + ")"
}

// shortenErrorText puts a text on one line and keeps its first maxErrorTextRunes characters. It never cuts inside a
// word: half a key at the end would not be recognized as a secret any more.
func shortenErrorText(text string) string {
	oneLine := strings.Join(strings.Fields(text), " ")
	runes := []rune(oneLine)
	if len(runes) <= maxErrorTextRunes {
		return oneLine
	}
	end := maxErrorTextRunes
	for end > 0 && canBeInsideAKey(runes[end-1]) {
		end--
	}
	return strings.TrimSpace(string(runes[:end])) + "…"
}

// canBeInsideAKey reports whether a character can be part of a key or a password. A space and a quote end one, and
// letters outside ASCII are never in one; Chinese text, for example, has no spaces to cut at.
func canBeInsideAKey(character rune) bool {
	return character != ' ' && character != '"' && character <= unicode.MaxASCII
}

// retryAfterOf reads how long the server asks to wait: a number of seconds or a date. It returns 0 for no value, a value
// it cannot read and a time that is already over.
func retryAfterOf(header http.Header) time.Duration {
	value := strings.TrimSpace(header.Get(retryAfterHeader))
	if seconds, err := strconv.Atoi(value); err == nil {
		seconds = min(max(seconds, 0), maxRetryAfterSeconds)
		return time.Duration(seconds) * time.Second
	}
	date, err := http.ParseTime(value)
	if err != nil {
		return 0
	}
	return max(time.Until(date), 0)
}
