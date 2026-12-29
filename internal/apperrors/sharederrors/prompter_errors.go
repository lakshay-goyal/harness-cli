package sharederrors

import (
	"errors"
	"fmt"
)

// Codes of the errors that say nobody can answer a question in this run. The agent reads them too.
const (
	ErrorCodePromptInputClosed = "prompt_input_closed"
	ErrorCodeAnswerMissing     = "answer_missing"
)

// IsMissingAnswer reports whether the error, or an error inside it, says that nobody can answer a question in this run.
func IsMissingAnswer(err error) bool {
	var inputClosed *ErrPromptInputClosed
	var answerMissing *ErrAnswerMissing
	return errors.As(err, &inputClosed) || errors.As(err, &answerMissing)
}

// ErrInvalidQuestion means a service built a question that breaks a rule (a caller bug).
type ErrInvalidQuestion struct {
	QuestionID string
	Reason     string
}

// NewErrInvalidQuestion creates an ErrInvalidQuestion.
func NewErrInvalidQuestion(questionID string, reason string) error {
	return &ErrInvalidQuestion{QuestionID: questionID, Reason: reason}
}

func (e *ErrInvalidQuestion) Error() string {
	return fmt.Sprintf("question %q is not valid: %s", e.QuestionID, e.Reason)
}

func (e *ErrInvalidQuestion) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrInvalidQuestion) ErrorCode() string { return "invalid_question" }

// ErrInvalidAnswer means an answer text is not a valid answer to the question.
type ErrInvalidAnswer struct {
	QuestionID string
	Value      string
	Reason     string
}

// NewErrInvalidAnswer creates an ErrInvalidAnswer.
func NewErrInvalidAnswer(questionID string, value string, reason string) error {
	return &ErrInvalidAnswer{QuestionID: questionID, Value: value, Reason: reason}
}

func (e *ErrInvalidAnswer) Error() string {
	return fmt.Sprintf("answer %q to question %q is not valid: %s", e.Value, e.QuestionID, e.Reason)
}

func (e *ErrInvalidAnswer) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrInvalidAnswer) ErrorCode() string { return "invalid_answer" }

// ErrTooManyInvalidAnswers means the user kept giving invalid answers to one question.
type ErrTooManyInvalidAnswers struct {
	QuestionID string
	Attempts   int
}

// NewErrTooManyInvalidAnswers creates an ErrTooManyInvalidAnswers.
func NewErrTooManyInvalidAnswers(questionID string, attempts int) error {
	return &ErrTooManyInvalidAnswers{QuestionID: questionID, Attempts: attempts}
}

func (e *ErrTooManyInvalidAnswers) Error() string {
	return fmt.Sprintf("question %q got %d invalid answers; stopping", e.QuestionID, e.Attempts)
}

func (e *ErrTooManyInvalidAnswers) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrTooManyInvalidAnswers) ErrorCode() string { return "too_many_invalid_answers" }

// ErrPromptInputClosed means the input ended before a question was answered.
type ErrPromptInputClosed struct {
	QuestionID string
}

// NewErrPromptInputClosed creates an ErrPromptInputClosed.
func NewErrPromptInputClosed(questionID string) error {
	return &ErrPromptInputClosed{QuestionID: questionID}
}

func (e *ErrPromptInputClosed) Error() string {
	return fmt.Sprintf("input ended before question %q was answered; answer it in the forge chat, or run forge -p with --answers <file>", e.QuestionID)
}

func (e *ErrPromptInputClosed) ExitCode() int     { return ExitCodeCancelled }
func (e *ErrPromptInputClosed) ErrorCode() string { return ErrorCodePromptInputClosed }

// ErrPromptCancelled means Ctrl-C, SIGTERM or a cancelled command ended the wait for the user's input.
type ErrPromptCancelled struct{}

// NewErrPromptCancelled creates an ErrPromptCancelled.
func NewErrPromptCancelled() error {
	return &ErrPromptCancelled{}
}

func (e *ErrPromptCancelled) Error() string     { return "cancelled while waiting for input" }
func (e *ErrPromptCancelled) ExitCode() int     { return ExitCodeCancelled }
func (e *ErrPromptCancelled) ErrorCode() string { return "prompt_cancelled" }

// ErrReadingPromptInput wraps a failure while reading the user's answer.
type ErrReadingPromptInput struct {
	Err error
}

// NewErrReadingPromptInput creates an ErrReadingPromptInput.
func NewErrReadingPromptInput(err error) error {
	return &ErrReadingPromptInput{Err: err}
}

func (e *ErrReadingPromptInput) Error() string {
	return fmt.Sprintf("could not read the answer: %v", e.Err)
}

func (e *ErrReadingPromptInput) Unwrap() error     { return e.Err }
func (e *ErrReadingPromptInput) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrReadingPromptInput) ErrorCode() string { return "prompt_input_read_failed" }

// ErrWritingPrompt wraps a failure while writing a question.
type ErrWritingPrompt struct {
	Err error
}

// NewErrWritingPrompt creates an ErrWritingPrompt.
func NewErrWritingPrompt(err error) error {
	return &ErrWritingPrompt{Err: err}
}

func (e *ErrWritingPrompt) Error() string {
	return fmt.Sprintf("could not write the question: %v", e.Err)
}

func (e *ErrWritingPrompt) Unwrap() error     { return e.Err }
func (e *ErrWritingPrompt) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrWritingPrompt) ErrorCode() string { return "prompt_output_write_failed" }

// ErrAnswerFileNotFound means the --answers file does not exist.
type ErrAnswerFileNotFound struct {
	Path string
}

// NewErrAnswerFileNotFound creates an ErrAnswerFileNotFound.
func NewErrAnswerFileNotFound(path string) error {
	return &ErrAnswerFileNotFound{Path: path}
}

func (e *ErrAnswerFileNotFound) Error() string {
	return fmt.Sprintf("answer file %q does not exist", e.Path)
}

func (e *ErrAnswerFileNotFound) ExitCode() int     { return ExitCodeNotFound }
func (e *ErrAnswerFileNotFound) ErrorCode() string { return "answer_file_not_found" }

// ErrReadingAnswerFile wraps a failure while reading the answer file.
type ErrReadingAnswerFile struct {
	Path string
	Err  error
}

// NewErrReadingAnswerFile creates an ErrReadingAnswerFile.
func NewErrReadingAnswerFile(path string, err error) error {
	return &ErrReadingAnswerFile{Path: path, Err: err}
}

func (e *ErrReadingAnswerFile) Error() string {
	return fmt.Sprintf("could not read answer file %q: %v", e.Path, e.Err)
}

func (e *ErrReadingAnswerFile) Unwrap() error     { return e.Err }
func (e *ErrReadingAnswerFile) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrReadingAnswerFile) ErrorCode() string { return "answer_file_read_failed" }

// ErrAnswerFileInvalid means the answer file is not in the format Forge reads.
type ErrAnswerFileInvalid struct {
	Path   string
	Reason string
	Err    error
}

// NewErrAnswerFileInvalid creates an ErrAnswerFileInvalid. The cause may be nil.
func NewErrAnswerFileInvalid(path string, reason string, err error) error {
	return &ErrAnswerFileInvalid{Path: path, Reason: reason, Err: err}
}

func (e *ErrAnswerFileInvalid) Error() string {
	return fmt.Sprintf("answer file %q is not valid: %s", e.Path, e.Reason)
}

func (e *ErrAnswerFileInvalid) Unwrap() error     { return e.Err }
func (e *ErrAnswerFileInvalid) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrAnswerFileInvalid) ErrorCode() string { return "answer_file_invalid" }

// ErrAnswerMissing means the answer file has no answer for a question that has no default.
type ErrAnswerMissing struct {
	QuestionID string
	Slot       string
	Path       string
}

// NewErrAnswerMissing creates an ErrAnswerMissing.
func NewErrAnswerMissing(questionID string, slot string, path string) error {
	return &ErrAnswerMissing{QuestionID: questionID, Slot: slot, Path: path}
}

func (e *ErrAnswerMissing) Error() string {
	return fmt.Sprintf("answer file %q has no answer for question %q (slot %q) and the question has no default", e.Path, e.QuestionID, e.Slot)
}

func (e *ErrAnswerMissing) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrAnswerMissing) ErrorCode() string { return ErrorCodeAnswerMissing }
