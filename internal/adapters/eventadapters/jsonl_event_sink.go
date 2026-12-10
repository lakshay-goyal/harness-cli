package eventadapters

import (
	"encoding/json"
	"fmt"
	"io"
)

// CurrentExecLineSchemaVersion is the version of one forge exec stdout line.
const CurrentExecLineSchemaVersion = 1

// Kinds of stdout line.
const (
	ExecLineKindEvent  = "event"
	ExecLineKindResult = "result"
)

// Codes and texts of the lines written in place of a line the redactor broke (R14).
const (
	eventRedactionFailedCode    = "event_redaction_failed"
	eventRedactionFailedMessage = "the event could not be written after removing secrets"
	resultRedactionFailedCode   = "result_redaction_failed"
	jsonlLineEnd                = "\n"
)

// ExecLine is one stdout line of forge exec.
type ExecLine struct {
	SchemaVersion int         `json:"schema_version"`
	Kind          string      `json:"kind"`
	Sequence      int         `json:"seq"`
	Event         *Event      `json:"event,omitempty"`
	Result        *ExecResult `json:"result,omitempty"`
}

// TextRedactor removes secrets from text (S07's services.EventRedactor has this method).
type TextRedactor interface {
	RedactText(text string) string
}

// JSONLEventSink writes events and one final result as JSON lines. Not safe for concurrent use.
type JSONLEventSink struct {
	writer     io.Writer
	redactor   TextRedactor
	sequence   int
	writeError error // the first write error; later writes are skipped
}

// NewJSONLEventSink returns a sink that writes to writer and passes every line through redactor.
func NewJSONLEventSink(writer io.Writer, redactor TextRedactor) *JSONLEventSink {
	return &JSONLEventSink{writer: writer, redactor: redactor}
}

// Emit writes the event as one envelope line. A line the redactor breaks becomes an error event.
func (sink *JSONLEventSink) Emit(event Event) error {
	sink.sequence++
	line := ExecLine{SchemaVersion: CurrentExecLineSchemaVersion, Kind: ExecLineKindEvent, Sequence: sink.sequence, Event: &event}
	redactedText, isValid := sink.encodeAndRedact(line)
	if !isValid {
		line.Event = redactionFailedEvent(event)
		redactedText = encodeTrustedLine(line)
	}
	return sink.writeLine(redactedText)
}

// WriteResult writes the result as the last envelope line, with every nil list written as [].
// A result the redactor breaks becomes the minimal result with error code result_redaction_failed.
func (sink *JSONLEventSink) WriteResult(result ExecResult) error {
	sink.sequence++
	filledResult := fillExecResultLists(result)
	line := ExecLine{SchemaVersion: CurrentExecLineSchemaVersion, Kind: ExecLineKindResult, Sequence: sink.sequence, Result: &filledResult}
	redactedText, isValid := sink.encodeAndRedact(line)
	if !isValid {
		minimalResult := minimalExecResult(result)
		line.Result = &minimalResult
		redactedText = encodeTrustedLine(line)
	}
	return sink.writeLine(redactedText)
}

// WriteError returns the first write error, or nil.
func (sink *JSONLEventSink) WriteError() error {
	return sink.writeError
}

// encodeAndRedact encodes the line, passes the text through the redactor, and reports whether it is still valid JSON.
// A line that cannot be encoded at all (for example an event whose Data is not JSON) also reports false, so it
// is written with the same fixed event_redaction_failed or result_redaction_failed code: §4.4 names no other code,
// and the fixed line can never leak what the broken one held.
func (sink *JSONLEventSink) encodeAndRedact(line ExecLine) (string, bool) {
	encodedLine, err := json.Marshal(line)
	if err != nil {
		return "", false
	}
	redactedText := sink.redactor.RedactText(string(encodedLine))
	return redactedText, json.Valid([]byte(redactedText))
}

// writeLine writes one line with its newline, unless an earlier write already failed.
func (sink *JSONLEventSink) writeLine(text string) error {
	if sink.writeError != nil {
		return sink.writeError
	}
	if _, err := io.WriteString(sink.writer, text+jsonlLineEnd); err != nil {
		sink.writeError = err
		return err
	}
	return nil
}

// redactionFailedEvent is the error event written in place of an event whose redacted line is not JSON.
// It keeps only the time and run id of the original, so no secret can leak through it.
func redactionFailedEvent(original Event) *Event {
	errorData, err := json.Marshal(ErrorData{Message: eventRedactionFailedMessage, Code: eventRedactionFailedCode})
	if err != nil {
		errorData = json.RawMessage(`{}`)
	}
	return &Event{At: original.At, RunID: original.RunID, Type: EventTypeError, Data: errorData, SchemaVersion: CurrentEventSchemaVersion}
}

// minimalExecResult keeps only the fields of the result that cannot hold a secret (spec S72 §4.4).
func minimalExecResult(result ExecResult) ExecResult {
	minimalResult := ExecResult{
		SchemaVersion: result.SchemaVersion,
		ExecRunID:     result.ExecRunID,
		Status:        result.Status,
		ExitCode:      result.ExitCode,
		ErrorCode:     resultRedactionFailedCode,
		StartedAt:     result.StartedAt,
		FinishedAt:    result.FinishedAt,
	}
	return fillExecResultLists(minimalResult)
}

// fillExecResultLists returns a copy of the result where every nil list is empty, so it is written as [].
func fillExecResultLists(result ExecResult) ExecResult {
	if result.Phases == nil {
		result.Phases = []ExecPhaseStatus{}
	}
	if result.Overrides == nil {
		result.Overrides = []ExecOverride{}
	}
	if result.RevealedRequirementIDs == nil {
		result.RevealedRequirementIDs = []string{}
	}
	if result.PersonaApprovedGates == nil {
		result.PersonaApprovedGates = []string{}
	}
	if result.OutputSchema != nil && result.OutputSchema.Failures == nil {
		schemaCheck := *result.OutputSchema
		schemaCheck.Failures = []string{}
		result.OutputSchema = &schemaCheck
	}
	return result
}

// encodeTrustedLine encodes a line built only from Forge's own fixed text, so it skips the redactor.
// Encoding fails only for a time outside years 0-9999; then the bare envelope is written, so seq still counts.
func encodeTrustedLine(line ExecLine) string {
	encodedLine, err := json.Marshal(line)
	if err != nil {
		return fmt.Sprintf(`{"schema_version":%d,"kind":%q,"seq":%d}`, line.SchemaVersion, line.Kind, line.Sequence)
	}
	return string(encodedLine)
}

// TeeEventSink sends each event to every sink in order.
type TeeEventSink struct {
	sinks []EventSink
}

// NewTeeEventSink returns a sink that copies each event to every given sink.
func NewTeeEventSink(sinks ...EventSink) *TeeEventSink {
	return &TeeEventSink{sinks: sinks}
}

// Emit sends the event to every sink, even after one fails, and returns the first error.
func (sink *TeeEventSink) Emit(event Event) error {
	var firstError error
	for _, targetSink := range sink.sinks {
		err := targetSink.Emit(event)
		if err != nil && firstError == nil {
			firstError = err
		}
	}
	return firstError
}
