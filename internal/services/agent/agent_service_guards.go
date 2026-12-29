package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
	"harness_cli/internal/validators"
)

// The reasons why a text with a secret is refused. The second one also says what to do instead.
const (
	secretInTextReason   = "it looks like it holds a secret; secrets belong in .env, never in chat"
	secretInPromptReason = secretInTextReason + ". Nothing was sent. Write the value into the file .env in the project folder, " +
		"then send your message without it"
)

// maxUserPromptLength bounds one prompt, so a pasted file cannot fill the model's context by accident.
const maxUserPromptLength = 20000

// reasoningRefusalWords are the words a provider's 400 answer holds when it refuses saved reasoning blocks.
var reasoningRefusalWords = []string{"reasoning", "thinking", "signature"}

// The finish reasons Forge acts on. Every other reason (stop, tool_calls …) and a missing one mean that the model is done.
const (
	finishReasonLength        = "length"
	finishReasonContentFilter = "content_filter"
	finishReasonError         = "error"
	finishReasonNetworkError  = "network_error"
)

// answerEnding is what Forge does with one answer of the model.
type answerEnding int

const (
	answerIsComplete      answerEnding = iota // text that ends the turn
	answerCallsTools                          // tool calls to run
	answerHasCutToolCalls                     // the answer hit the output limit, so its tool calls may be cut too
	answerIsIncomplete                        // a cut text, or no text and no tool call
)

// endingOfAnswer looks at the answer and at the reason why the model stopped.
func endingOfAnswer(response types.ChatResponse) answerEnding {
	wasCut := response.FinishReason == finishReasonLength
	hasToolCalls := len(response.Message.ToolCalls) > 0
	if hasToolCalls && wasCut {
		return answerHasCutToolCalls
	}
	if hasToolCalls {
		return answerCallsTools
	}
	if wasCut || strings.TrimSpace(response.Message.Content) == "" {
		return answerIsIncomplete
	}
	return answerIsComplete
}

// guardProviderDidNotStopAnswer refuses an answer the provider ended: a content filter, or a failure on its side.
func (service *AgentServiceImpl) guardProviderDidNotStopAnswer(response types.ChatResponse) error {
	if !isStoppedByProvider(response.FinishReason) {
		return nil
	}
	service.dependencies.Logger.Error("the provider stopped the model's answer", "finish_reason", response.FinishReason)
	return agenterrors.NewErrAgentAnswerStopped(response.FinishReason)
}

// isStoppedByProvider reports whether the finish reason says that the provider ended the answer, so it may be half.
func isStoppedByProvider(finishReason string) bool {
	return finishReason == finishReasonContentFilter || finishReason == finishReasonError || finishReason == finishReasonNetworkError
}

// guardUserPrompt checks that the prompt is not blank and not too long.
func guardUserPrompt(userPrompt string) error {
	if err := validators.RequireNotBlank("prompt", userPrompt); err != nil {
		return err
	}
	if len(userPrompt) > maxUserPromptLength {
		return sharederrors.NewErrInvalidInput("prompt", "is longer than 20000 characters")
	}
	return nil
}

// guardPromptHoldsNoKey refuses a prompt with a key or a password in it: it would go to the model provider with every
// later call, and the workflow would still not have it. Only known patterns count, so a link to a sheet passes.
func (service *AgentServiceImpl) guardPromptHoldsNoKey(userPrompt string) error {
	if !shared.HoldsKeyValue(userPrompt) {
		return nil
	}
	service.dependencies.Logger.Warn("refused a prompt that looks like it holds a secret")
	return sharederrors.NewErrInvalidInput("prompt", secretInPromptReason)
}

// isReasoningRefusal reports whether the model call failed with HTTP 400 because of the reasoning blocks.
func isReasoningRefusal(err error) bool {
	var statusError *openrouteradapters.ChatStatusError
	if !errors.As(err, &statusError) || statusError.StatusCode != http.StatusBadRequest {
		return false
	}
	lowerBody := strings.ToLower(statusError.Body)
	for _, word := range reasoningRefusalWords {
		if strings.Contains(lowerBody, word) {
			return true
		}
	}
	return false
}

// tooLongPhrases are parts of the 400 answers that mean that the conversation does not fit, in lower case.
var tooLongPhrases = []string{
	"maximum context length", "context_length_exceeded", "prompt is too long", "prompt too long", "input is too long",
	"exceeds the context window", "exceeds the maximum number of tokens", "reduce the length of the messages",
}

// isTooLongRefusal reports whether the model refused the conversation because it is too long: HTTP 413, or HTTP 400 with a
// known phrase. Any other status never counts, because a rate limit (429) can talk about tokens too.
func isTooLongRefusal(err error) bool {
	statusCode, reason := statusAndReasonOf(err)
	if statusCode == http.StatusRequestEntityTooLarge {
		return true
	}
	if statusCode != http.StatusBadRequest {
		return false
	}
	lowerReason := strings.ToLower(reason)
	for _, phrase := range tooLongPhrases {
		if strings.Contains(lowerReason, phrase) {
			return true
		}
	}
	return false
}

// statusAndReasonOf returns the HTTP status and the text of a model error, sent as an answer or inside the stream. The
// status of every other error is 0.
func statusAndReasonOf(err error) (int, string) {
	var statusError *openrouteradapters.ChatStatusError
	if errors.As(err, &statusError) {
		return statusError.StatusCode, statusError.Body
	}
	var streamError *openrouteradapters.ChatStreamError
	if errors.As(err, &streamError) {
		return streamError.Code, streamError.Message + " " + streamError.ProviderReason
	}
	return 0, ""
}

// guardToolMayRunAgain reports whether a tool may run again: it has failed fewer than maxToolFailuresInARow times
// in a row, and it has not returned the same error twice in a row. After the same error twice, only a tool whose
// arguments can fix the failure may run again, and only with other arguments (run_design with guidance …). A call that was
// refused for its arguments never ran, so for every tool the corrected call may run. A step that needs an answer nobody
// can give in this run is refused at once, because every new try would do its paid work again and stop there again.
func guardToolMayRunAgain(toolName string, failures toolFailureRecord, arguments string) bool {
	if failures.failuresInARow >= maxToolFailuresInARow || stoppedForAMissingAnswer(toolName, failures, arguments) {
		return false
	}
	if failures.sameErrorInARow < maxSameToolErrorsInARow {
		return true
	}
	if canonicalArguments(arguments) == failures.lastArguments {
		return false
	}
	return toolsFixedByChangedArguments[toolName] || isArgumentRefusal(failures.lastErrorCode)
}

// stoppedForAMissingAnswer reports whether the tool stopped at a question that nobody can answer in this run: the answer
// file has no entry for it, the input is closed, or only a person may say yes. ask_user may try again, because another
// question can have an answer. start_project may try once more with other arguments, because they can hold the answer.
func stoppedForAMissingAnswer(toolName string, failures toolFailureRecord, arguments string) bool {
	if waitsForAPersonsYes(toolName, failures.lastErrorCode) {
		return true
	}
	if toolName == "ask_user" || failures.missingAnswers == 0 {
		return false
	}
	hasOneMoreTry := toolName == "start_project" && failures.missingAnswers == 1
	return !hasOneMoreTry || canonicalArguments(arguments) == failures.missingAnswerArguments
}

// waitsForAPersonsYes reports whether repair_spec stopped because no person is there to confirm its design change.
func waitsForAPersonsYes(toolName string, errorCode string) bool {
	return toolName == repairSpecToolName && errorCode == designerrors.ErrorCodeSpecChangeNotConfirmed
}

// isArgumentRefusal reports whether a tool call was refused because of its arguments, before the tool did anything.
func isArgumentRefusal(errorCode string) bool {
	return errorCode == agenterrors.ErrorCodeUnknownToolArgument || errorCode == agenterrors.ErrorCodeInvalidToolArguments
}

// toolsFixedByChangedArguments are the tools whose arguments can fix what failed: guidance for a design, a changed
// answer, a smaller repair, another file, a valid simulation window, a question or a note with every field. run_research
// is not among them: its only argument, from_scratch, never fixes a failure and only the person may start research over
// (D1713).
var toolsFixedByChangedArguments = map[string]bool{
	"run_design": true, "start_project": true, repairSpecToolName: true,
	"read_project_file": true, "grep_project": true, "list_project_files": true,
	"run_simulation": true, "collect_acceptance": true,
	"ask_user": true, "remember": true, "forget_memory": true,
}

// canonicalArguments writes tool arguments the same way whatever their spacing or key order, so a call that only
// moves keys or spaces around counts as the same call. Arguments that are not JSON are compared trimmed.
func canonicalArguments(arguments string) string {
	var decoded any
	if err := json.Unmarshal([]byte(arguments), &decoded); err != nil {
		return strings.TrimSpace(arguments)
	}
	canonical, err := json.Marshal(decoded)
	if err != nil {
		return strings.TrimSpace(arguments)
	}
	return string(canonical)
}

// transientRetryWaits are the waits before each retry of a model call that failed for a moment.
var transientRetryWaits = []time.Duration{1 * time.Second, 3 * time.Second, 10 * time.Second}

// longestRetryWait is the longest time Forge waits by itself. When the server asks for more, the person decides.
const longestRetryWait = 60 * time.Second

// nextRetryWait returns how long to wait before the next try: the longer of Forge's own wait and the time the server
// asks for. It returns false when no try is left or the server asks for more than longestRetryWait.
func nextRetryWait(attempt int, err error) (time.Duration, bool) {
	if attempt >= len(transientRetryWaits) {
		return 0, false
	}
	wait := max(transientRetryWaits[attempt], waitAskedByServer(err))
	return wait, wait <= longestRetryWait
}

// waitAskedByServer returns the Retry-After time of the error, or 0 when it has none.
func waitAskedByServer(err error) time.Duration {
	var statusError *openrouteradapters.ChatStatusError
	if errors.As(err, &statusError) {
		return statusError.RetryAfter
	}
	return 0
}

// transientErrorTexts are parts of the connection errors that Go's HTTP client gives no type for, in lower case. All but
// the first two are HTTP/2's words for a connection that broke before the answer came.
var transientErrorTexts = []string{
	"timeout awaiting response headers", "connection reset",
	"stream error: stream id", "http2: client connection lost", "http2: transport received goaway",
	"http2: server sent goaway",
}

// isTransientModelError reports whether a model call failed for a moment: a transient status, a stream that ended
// early or went silent, or a connection that could not be made, timed out or broke before the answer came.
func isTransientModelError(err error) bool {
	var statusError *openrouteradapters.ChatStatusError
	if errors.As(err, &statusError) {
		return isTransientStatus(statusError.StatusCode)
	}
	var streamError *openrouteradapters.ChatStreamError
	if errors.As(err, &streamError) {
		return streamError.EndedEarly || isTransientStatus(streamError.Code)
	}
	var idleError *openrouteradapters.ChatIdleError
	var nameLookupError *net.DNSError
	if errors.As(err, &idleError) || errors.As(err, &nameLookupError) {
		return true
	}
	var networkError net.Error
	if errors.As(err, &networkError) && networkError.Timeout() {
		return true
	}
	return isBrokenConnection(err) || hasTransientErrorText(err)
}

// hasTransientErrorText reports whether the error holds one of the transientErrorTexts.
func hasTransientErrorText(err error) bool {
	lowerText := strings.ToLower(err.Error())
	for _, transientText := range transientErrorTexts {
		if strings.Contains(lowerText, transientText) {
			return true
		}
	}
	return false
}

// isTransientStatus reports whether an HTTP status says "try again soon": 408, 429 and every 5xx except 501, which
// means that the server never does what was asked.
func isTransientStatus(statusCode int) bool {
	if statusCode == http.StatusRequestTimeout || statusCode == http.StatusTooManyRequests {
		return true
	}
	return statusCode >= 500 && statusCode <= 599 && statusCode != http.StatusNotImplemented
}

// isBrokenConnection reports whether the connection was refused, reset or closed.
func isBrokenConnection(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.EPIPE)
}

// adviceByStatus says what the person can do about a model error, by its HTTP status.
var adviceByStatus = map[int]string{
	http.StatusUnauthorized:    "Save a new OpenRouter key: /login in the chat, or forge login",
	http.StatusPaymentRequired: "Add credits at https://openrouter.ai/credits, then " + agenterrors.GoOnAdvice,
	http.StatusNotFound:        "Pick another model " + agenterrors.WhereToPickModelAdvice,
	http.StatusTooManyRequests: "Wait a moment, then " + agenterrors.GoOnAdvice,
}

// adviceForModelError returns the next step after a failed model call, or "" when Forge knows none.
func adviceForModelError(err error) string {
	if wait := waitAskedByServer(err); wait > longestRetryWait {
		minutes := int(math.Ceil(wait.Minutes()))
		return fmt.Sprintf("Wait about %d minutes, then %s", minutes, agenterrors.GoOnAdvice)
	}
	statusCode, _ := statusAndReasonOf(err)
	return adviceByStatus[statusCode]
}

// arrivedPieces remembers what the person already got of one try of a model call.
type arrivedPieces struct {
	hasReasoning bool
	answerBegan  bool // answer text or a piece of a tool call arrived
}

// wrap returns the delta callback that notes what arrived before passing the delta on. With no onDelta nobody watches the
// call, so nothing is noted.
func (arrived *arrivedPieces) wrap(onDelta func(types.ChatDelta)) func(types.ChatDelta) {
	return func(delta types.ChatDelta) {
		if onDelta == nil {
			return
		}
		if delta.ReasoningText != "" {
			arrived.hasReasoning = true
		}
		if delta.ContentText != "" || delta.HasToolCallPiece {
			arrived.answerBegan = true
		}
		onDelta(delta)
	}
}

// lostWhileThinkingNotice is what the person reads between the reasoning of a lost try and that of the next one.
const lostWhileThinkingNotice = "The connection to the model was lost while it was thinking. Forge asks again in %d s."

// tellPersonModelWasLost shows the notice on the screen and in the lines of forge -p. A failed event is only logged: the
// turn goes on.
func (service *AgentServiceImpl) tellPersonModelWasLost(wait time.Duration) {
	if service.dependencies.EventSink == nil {
		return
	}
	notice := fmt.Sprintf(lostWhileThinkingNotice, int(math.Ceil(wait.Seconds())))
	err := shared.EmitNotice(service.dependencies.EventSink, service.dependencies.EventRunID(), service.dependencies.CurrentTime().UTC(), notice)
	if err != nil {
		service.dependencies.Logger.Warn("could not tell the person that the model was lost", "error", err)
	}
}

// waitUnlessCancelled waits for the duration and reports false when the context ends first.
func waitUnlessCancelled(ctx context.Context, wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
