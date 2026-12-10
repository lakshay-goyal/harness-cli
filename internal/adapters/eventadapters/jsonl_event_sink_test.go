package eventadapters_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/testutil"
)

// jsonlSinkTestRunID is the run id on every event these tests send.
const jsonlSinkTestRunID = "run-20261128T090000-a1b2c3"

// jsonlSinkTestSecret is a secret-looking word the redactor tests replace.
const jsonlSinkTestSecret = "sk-live-0123456789"

// errJSONLSinkTestWrite is the error the failing writer returns.
var errJSONLSinkTestWrite = errors.New("broken pipe")

// jsonlSinkTestRedactor replaces one word with a replacement in every line it sees.
type jsonlSinkTestRedactor struct {
	word        string
	replacement string
}

// RedactText replaces every copy of the word.
func (redactor jsonlSinkTestRedactor) RedactText(text string) string {
	if redactor.word == "" {
		return text
	}
	return strings.ReplaceAll(text, redactor.word, redactor.replacement)
}

// jsonlSinkTestFailingWriter accepts allowedBytes bytes in total, then fails; it counts every Write call.
type jsonlSinkTestFailingWriter struct {
	allowedBytes int
	written      bytes.Buffer
	writeCalls   int
}

// Write keeps what still fits and fails once the allowance is used up, like a pipe closed mid-line.
func (writer *jsonlSinkTestFailingWriter) Write(data []byte) (int, error) {
	writer.writeCalls++
	remaining := writer.allowedBytes - writer.written.Len()
	if len(data) <= remaining {
		writer.written.Write(data)
		return len(data), nil
	}
	if remaining > 0 {
		writer.written.Write(data[:remaining])
		return remaining, errJSONLSinkTestWrite
	}
	return 0, errJSONLSinkTestWrite
}

// jsonlSinkTestOrderSink records its name in a shared order list and returns its scripted error.
type jsonlSinkTestOrderSink struct {
	name   string
	order  *[]string
	events []eventadapters.Event
	err    error
}

// Emit records the call and the event, then returns the scripted error.
func (sink *jsonlSinkTestOrderSink) Emit(event eventadapters.Event) error {
	*sink.order = append(*sink.order, sink.name)
	sink.events = append(sink.events, event)
	return sink.err
}

// jsonlSinkTestEvent builds one S07 event with compact JSON data.
func jsonlSinkTestEvent(t *testing.T, eventType string, data any) eventadapters.Event {
	t.Helper()
	encodedData, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("could not encode event data: %v", err)
	}
	return eventadapters.Event{At: testutil.FixedTime, RunID: jsonlSinkTestRunID, Type: eventType, Data: encodedData, SchemaVersion: eventadapters.CurrentEventSchemaVersion}
}

// jsonlSinkTestLines splits the output into lines, failing unless every line ends with a newline.
func jsonlSinkTestLines(t *testing.T, output string) []string {
	t.Helper()
	if output == "" {
		return []string{}
	}
	if !strings.HasSuffix(output, "\n") {
		t.Fatalf("expected the output to end with a newline, got %q", output)
	}
	return strings.Split(strings.TrimSuffix(output, "\n"), "\n")
}

// jsonlSinkTestDecodeLine decodes one line into a generic map, failing when it is not one JSON object.
func jsonlSinkTestDecodeLine(t *testing.T, line string) map[string]json.RawMessage {
	t.Helper()
	decoded := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(line), &decoded); err != nil {
		t.Fatalf("expected a JSON object line, got %q: %v", line, err)
	}
	return decoded
}

// jsonlSinkTestDecodeExecLine decodes one line into an ExecLine.
func jsonlSinkTestDecodeExecLine(t *testing.T, line string) eventadapters.ExecLine {
	t.Helper()
	var execLine eventadapters.ExecLine
	if err := json.Unmarshal([]byte(line), &execLine); err != nil {
		t.Fatalf("expected an ExecLine, got %q: %v", line, err)
	}
	return execLine
}

// jsonlSinkTestEventCode returns the code inside the data of an error event.
func jsonlSinkTestEventCode(t *testing.T, event *eventadapters.Event) string {
	t.Helper()
	if event == nil {
		t.Fatalf("expected an event in the line")
	}
	var errorData eventadapters.ErrorData
	if err := json.Unmarshal(event.Data, &errorData); err != nil {
		t.Fatalf("expected error data, got %s: %v", event.Data, err)
	}
	return errorData.Code
}

// T02 (R04, E23; finder E-03, E-23): each event is one versioned envelope line, seq counts from 1 with no gaps,
// and the event is copied unchanged, also when its data holds newlines, quotes or an unknown event type.
func TestJSONLEventSinkWritesVersionedEnvelopesWithSequence(t *testing.T) {
	var standardOutput bytes.Buffer
	sink := eventadapters.NewJSONLEventSink(&standardOutput, jsonlSinkTestRedactor{})
	events := []eventadapters.Event{
		jsonlSinkTestEvent(t, eventadapters.EventTypeQuestion, eventadapters.QuestionData{QuestionID: "q3", Text: "How much should run without you?"}),
		jsonlSinkTestEvent(t, eventadapters.EventTypeAnswer, eventadapters.AnswerData{QuestionID: "q3", Text: "line one\nline \"two\""}),
		jsonlSinkTestEvent(t, "pipeline_step", map[string]any{"step": 1, "phase": "intake", "status": "started"}),
	}

	for _, event := range events {
		if err := sink.Emit(event); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	}

	lines := jsonlSinkTestLines(t, standardOutput.String())
	if len(lines) != len(events) {
		t.Fatalf("expected %d lines, got %d: %q", len(events), len(lines), standardOutput.String())
	}
	expectedFirstLine := `{"schema_version":1,"kind":"event","seq":1,"event":{"at":"2026-11-28T09:00:00Z","run_id":"run-20261128T090000-a1b2c3","type":"question","data":{"question_id":"q3","text":"How much should run without you?"},"schema_version":1}}`
	if lines[0] != expectedFirstLine {
		t.Errorf("unexpected first line\nexpected %s\ngot      %s", expectedFirstLine, lines[0])
	}
	for index, line := range lines {
		decoded := jsonlSinkTestDecodeLine(t, line)
		if _, hasResult := decoded["result"]; hasResult {
			t.Errorf("line %d: an event line must not have a result: %s", index+1, line)
		}
		execLine := jsonlSinkTestDecodeExecLine(t, line)
		if execLine.SchemaVersion != eventadapters.CurrentExecLineSchemaVersion || execLine.Kind != eventadapters.ExecLineKindEvent {
			t.Errorf("line %d: unexpected envelope %s", index+1, line)
		}
		if execLine.Sequence != index+1 {
			t.Errorf("line %d: expected seq %d, got %d", index+1, index+1, execLine.Sequence)
		}
		expectedEvent, err := json.Marshal(events[index])
		if err != nil {
			t.Fatalf("could not encode the event: %v", err)
		}
		if string(decoded["event"]) != string(expectedEvent) {
			t.Errorf("line %d: expected the event unchanged\nexpected %s\ngot      %s", index+1, expectedEvent, decoded["event"])
		}
	}
	if sink.WriteError() != nil {
		t.Errorf("expected no write error, got %v", sink.WriteError())
	}
}

// T03 (R05, R20; finder E-25, E-26): the result is written as the last line with kind result, the highest seq,
// and every nil list written as [] (never null), including the failures of the output schema check.
func TestJSONLEventSinkWritesResultAsLastLine(t *testing.T) {
	var standardOutput bytes.Buffer
	sink := eventadapters.NewJSONLEventSink(&standardOutput, jsonlSinkTestRedactor{})
	result := eventadapters.ExecResult{
		SchemaVersion: eventadapters.CurrentExecResultSchemaVersion,
		ExecRunID:     jsonlSinkTestRunID,
		Status:        "finished",
		OutputSchema:  &eventadapters.ExecOutputSchemaCheck{Path: "result-schema.json", Valid: true},
		StartedAt:     testutil.FixedTime,
		FinishedAt:    testutil.FixedTime,
	}

	emitError := sink.Emit(jsonlSinkTestEvent(t, eventadapters.EventTypeQuestion, eventadapters.QuestionData{QuestionID: "q1", Text: "Goal?"}))
	resultError := sink.WriteResult(result)

	if emitError != nil || resultError != nil {
		t.Fatalf("expected no errors, got %v and %v", emitError, resultError)
	}
	lines := jsonlSinkTestLines(t, standardOutput.String())
	if len(lines) != 2 {
		t.Fatalf("expected an event line and a result line, got %q", standardOutput.String())
	}
	lastLine := lines[1]
	execLine := jsonlSinkTestDecodeExecLine(t, lastLine)
	if execLine.Kind != eventadapters.ExecLineKindResult || execLine.Sequence != 2 || execLine.Result == nil {
		t.Fatalf("expected the result with seq 2 last, got %s", lastLine)
	}
	if _, hasEvent := jsonlSinkTestDecodeLine(t, lastLine)["event"]; hasEvent {
		t.Errorf("a result line must not have an event: %s", lastLine)
	}
	for _, expectedPart := range []string{
		`"phases":[]`, `"overrides":[]`, `"revealed_requirement_ids":[]`, `"persona_approved_gates":[]`, `"failures":[]`,
		`"started_at":"2026-11-28T09:00:00Z"`, `"finished_at":"2026-11-28T09:00:00Z"`, `"exit_code":0`, `"total_cost_usd":0`,
	} {
		if !strings.Contains(lastLine, expectedPart) {
			t.Errorf("expected %s in the result line, got %s", expectedPart, lastLine)
		}
	}
	if strings.Contains(lastLine, "null") {
		t.Errorf("expected no null in the result line, got %s", lastLine)
	}
}

// T03 (R05): a result without an output schema check leaves the output_schema key out.
func TestJSONLEventSinkLeavesOutTheOutputSchemaWhenNotChecked(t *testing.T) {
	var standardOutput bytes.Buffer
	sink := eventadapters.NewJSONLEventSink(&standardOutput, jsonlSinkTestRedactor{})

	err := sink.WriteResult(eventadapters.ExecResult{SchemaVersion: eventadapters.CurrentExecResultSchemaVersion, ExecRunID: jsonlSinkTestRunID, Status: eventadapters.ExecStatusFailed, ExitCode: 3})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	lines := jsonlSinkTestLines(t, standardOutput.String())
	if len(lines) != 1 {
		t.Fatalf("expected one result line, got %q", standardOutput.String())
	}
	if strings.Contains(lines[0], "output_schema") {
		t.Errorf("expected no output_schema key, got %s", lines[0])
	}
	if execLine := jsonlSinkTestDecodeExecLine(t, lines[0]); execLine.Sequence != 1 || execLine.Result.Status != "failed" {
		t.Errorf("expected a failed result with seq 1, got %s", lines[0])
	}
}

// T04 (R13, E17; finder E-29): after the first write error the sink keeps that error and writes nothing more,
// whether the pipe broke inside the first line, on a later line, or on the result line.
func TestJSONLEventSinkKeepsFirstWriteErrorAndSkipsLaterLines(t *testing.T) {
	testCases := []struct {
		name         string
		allowedBytes int
	}{
		{name: "closed before anything", allowedBytes: 0},
		{name: "closed inside the first line", allowedBytes: 10},
		{name: "closed after the first line", allowedBytes: -1}, // -1: allow exactly the first line
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			firstEvent := jsonlSinkTestEvent(t, eventadapters.EventTypeQuestion, eventadapters.QuestionData{QuestionID: "q1", Text: "Goal?"})
			allowedBytes := testCase.allowedBytes
			if allowedBytes < 0 {
				var oneLine bytes.Buffer
				if err := eventadapters.NewJSONLEventSink(&oneLine, jsonlSinkTestRedactor{}).Emit(firstEvent); err != nil {
					t.Fatalf("could not measure one line: %v", err)
				}
				allowedBytes = oneLine.Len()
			}
			writer := &jsonlSinkTestFailingWriter{allowedBytes: allowedBytes}
			sink := eventadapters.NewJSONLEventSink(writer, jsonlSinkTestRedactor{})

			_ = sink.Emit(firstEvent)
			_ = sink.Emit(jsonlSinkTestEvent(t, eventadapters.EventTypeAnswer, eventadapters.AnswerData{QuestionID: "q1", Text: "x"}))
			callsAfterFailure := writer.writeCalls
			bytesAfterFailure := writer.written.Len()
			_ = sink.Emit(jsonlSinkTestEvent(t, eventadapters.EventTypeAnswer, eventadapters.AnswerData{QuestionID: "q2", Text: "y"}))
			_ = sink.WriteResult(eventadapters.ExecResult{SchemaVersion: 1, ExecRunID: jsonlSinkTestRunID, Status: "finished"})

			if !errors.Is(sink.WriteError(), errJSONLSinkTestWrite) {
				t.Fatalf("expected the first write error to be kept, got %v", sink.WriteError())
			}
			if writer.writeCalls != callsAfterFailure || writer.written.Len() != bytesAfterFailure {
				t.Errorf("expected no writes after the failure, got %d calls (was %d) and %d bytes (was %d)",
					writer.writeCalls, callsAfterFailure, writer.written.Len(), bytesAfterFailure)
			}
			if bytesAfterFailure > allowedBytes {
				t.Errorf("expected at most %d bytes written, got %d", allowedBytes, bytesAfterFailure)
			}
		})
	}
}

// T04 (R13): a sink whose writer never fails has no write error.
func TestJSONLEventSinkWithoutFailuresHasNoWriteError(t *testing.T) {
	var standardOutput bytes.Buffer
	sink := eventadapters.NewJSONLEventSink(&standardOutput, jsonlSinkTestRedactor{})

	err := sink.WriteResult(eventadapters.ExecResult{SchemaVersion: 1, ExecRunID: jsonlSinkTestRunID, Status: "finished"})

	if err != nil || sink.WriteError() != nil {
		t.Errorf("expected no errors, got %v and %v", err, sink.WriteError())
	}
	if lines := jsonlSinkTestLines(t, standardOutput.String()); len(lines) != 1 {
		t.Errorf("expected the result line written, got %q", standardOutput.String())
	}
}

// T05 (R14, E18; finder E-24): every line goes through the redactor; a line the redactor breaks becomes an
// error event event_redaction_failed (seq still counts), or for the result the minimal result_redaction_failed.
func TestJSONLEventSinkRedactsAndReplacesBrokenLines(t *testing.T) {
	secretEvent := jsonlSinkTestEvent(t, eventadapters.EventTypeAnswer, eventadapters.AnswerData{QuestionID: "q1", Text: "token " + jsonlSinkTestSecret})
	plainEvent := jsonlSinkTestEvent(t, eventadapters.EventTypeAnswer, eventadapters.AnswerData{QuestionID: "q2", Text: "plain"})
	secretResult := eventadapters.ExecResult{
		SchemaVersion: 1, ExecRunID: jsonlSinkTestRunID, Status: "stopped", ExitCode: 7, ErrorCode: "pipeline_phase_blocked",
		ErrorMessage: "blocked by " + jsonlSinkTestSecret, PersonaApprovedGates: []string{"sign_intent"},
	}
	testCases := []struct {
		name        string
		replacement string
		check       func(t *testing.T, lines []string)
	}{
		{
			name:        "secret replaced, JSON still valid",
			replacement: "[REDACTED]",
			check: func(t *testing.T, lines []string) {
				t.Helper()

				first := jsonlSinkTestDecodeExecLine(t, lines[0])
				if first.Event == nil || first.Event.Type != eventadapters.EventTypeAnswer || !strings.Contains(lines[0], "[REDACTED]") {
					t.Errorf("expected the redacted answer event, got %s", lines[0])
				}
				last := jsonlSinkTestDecodeExecLine(t, lines[2])
				if last.Result == nil || !strings.Contains(last.Result.ErrorMessage, "[REDACTED]") || last.Result.ErrorCode != "pipeline_phase_blocked" {
					t.Errorf("expected the redacted full result, got %s", lines[2])
				}
			},
		},
		{
			name:        "redactor breaks the JSON",
			replacement: `"broken`,
			check: func(t *testing.T, lines []string) {
				t.Helper()

				first := jsonlSinkTestDecodeExecLine(t, lines[0])
				if first.Kind != eventadapters.ExecLineKindEvent || first.Event == nil || first.Event.Type != eventadapters.EventTypeError {
					t.Fatalf("expected an error event in place of the broken line, got %s", lines[0])
				}
				if code := jsonlSinkTestEventCode(t, first.Event); code != "event_redaction_failed" {
					t.Errorf("expected code event_redaction_failed, got %q", code)
				}
				last := jsonlSinkTestDecodeExecLine(t, lines[2])
				if last.Kind != eventadapters.ExecLineKindResult || last.Result == nil {
					t.Fatalf("expected the minimal result, got %s", lines[2])
				}
				if last.Result.ErrorCode != "result_redaction_failed" || last.Result.ExecRunID != jsonlSinkTestRunID ||
					last.Result.Status != "stopped" || last.Result.ExitCode != 7 || last.Result.ErrorMessage != "" {
					t.Errorf("unexpected minimal result %s", lines[2])
				}
				for _, emptyList := range []string{`"phases":[]`, `"overrides":[]`, `"revealed_requirement_ids":[]`, `"persona_approved_gates":[]`} {
					if !strings.Contains(lines[2], emptyList) {
						t.Errorf("expected %s in the minimal result, got %s", emptyList, lines[2])
					}
				}
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var standardOutput bytes.Buffer
			sink := eventadapters.NewJSONLEventSink(&standardOutput, jsonlSinkTestRedactor{word: jsonlSinkTestSecret, replacement: testCase.replacement})

			_ = sink.Emit(secretEvent)
			_ = sink.Emit(plainEvent)
			_ = sink.WriteResult(secretResult)

			output := standardOutput.String()
			lines := jsonlSinkTestLines(t, output)
			if len(lines) != 3 {
				t.Fatalf("expected three lines, got %q", output)
			}
			if strings.Contains(output, jsonlSinkTestSecret) {
				t.Errorf("expected the secret never on stdout, got %q", output)
			}
			for index, line := range lines {
				if !json.Valid([]byte(line)) {
					t.Fatalf("line %d is not valid JSON: %s", index+1, line)
				}
				if sequence := jsonlSinkTestDecodeExecLine(t, line).Sequence; sequence != index+1 {
					t.Errorf("line %d: expected seq %d, got %d", index+1, index+1, sequence)
				}
			}
			testCase.check(t, lines)
		})
	}
}

// T06 (R11, D07): the tee sends each event to every sink in order, tries them all, and returns the first error.
func TestTeeEventSinkEmitsToEverySinkAndReturnsFirstError(t *testing.T) {
	order := []string{}
	firstError := errors.New("event log full")
	secondError := errors.New("stdout closed")
	firstSink := &jsonlSinkTestOrderSink{name: "first", order: &order}
	failingSink := &jsonlSinkTestOrderSink{name: "failing", order: &order, err: firstError}
	lastSink := &jsonlSinkTestOrderSink{name: "last", order: &order, err: secondError}
	teeSink := eventadapters.NewTeeEventSink(firstSink, failingSink, lastSink)
	event := jsonlSinkTestEvent(t, eventadapters.EventTypeQuestion, eventadapters.QuestionData{QuestionID: "q1", Text: "Goal?"})

	err := teeSink.Emit(event)

	if !errors.Is(err, firstError) || errors.Is(err, secondError) {
		t.Errorf("expected the first error only, got %v", err)
	}
	if strings.Join(order, ",") != "first,failing,last" {
		t.Errorf("expected every sink tried in order, got %v", order)
	}
	for _, sink := range []*jsonlSinkTestOrderSink{firstSink, failingSink, lastSink} {
		if len(sink.events) != 1 || sink.events[0].RunID != event.RunID || string(sink.events[0].Data) != string(event.Data) {
			t.Errorf("sink %s: expected the event once, got %v", sink.name, sink.events)
		}
	}
}

// T06 (R11): a tee whose sinks all succeed returns nil.
func TestTeeEventSinkWithoutFailuresReturnsNil(t *testing.T) {
	order := []string{}
	teeSink := eventadapters.NewTeeEventSink(&jsonlSinkTestOrderSink{name: "only", order: &order})

	err := teeSink.Emit(jsonlSinkTestEvent(t, eventadapters.EventTypeQuestion, eventadapters.QuestionData{QuestionID: "q1", Text: "Goal?"}))

	if err != nil || len(order) != 1 {
		t.Errorf("expected one successful emit, got %v and %v", err, order)
	}
}
