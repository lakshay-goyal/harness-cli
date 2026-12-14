package logger_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"log/slog"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	logger "harness_cli/internal/logger"
	"harness_cli/internal/types"

	"harness_cli/internal/models/sharedmodels"
)

// Logger tests never import services (D02). They use a fake finder as the LiteralSecretFinder.
// Fixtures are built at run time by concatenation (D13).

func redactionSyntheticKey() string { return "sk-" + "ant-" + strings.Repeat("a1B2", 10) }

// redactionFixedScanner flags the word "banana" and synthetic keys.
type redactionFixedScanner struct{}

func (scanner redactionFixedScanner) FindLiteralSecrets(text string) []sharedmodels.SecretMatch {
	pattern := regexp.MustCompile("banana|sk-" + "ant-[A-Za-z0-9_-]+")
	var matches []sharedmodels.SecretMatch
	for _, location := range pattern.FindAllStringIndex(text, -1) {
		matches = append(matches, sharedmodels.SecretMatch{Rule: "fixed", Start: location[0], End: location[1]})
	}
	return matches
}

// redactionRangeFinder returns the ranges it was given, whatever they are.
type redactionRangeFinder struct{ ranges []sharedmodels.SecretMatch }

func (finder redactionRangeFinder) FindLiteralSecrets(text string) []sharedmodels.SecretMatch {
	return finder.ranges
}

// redactionRecordingState is shared by every handler made from one redactionRecordingHandler.
type redactionRecordingState struct {
	records       []slog.Record
	boundAttrs    []slog.Attr
	groups        []string
	minimumLevel  slog.Level
	errorToReturn error
}

// redactionRecordingHandler is a fake next handler that remembers what it was given.
type redactionRecordingHandler struct{ state *redactionRecordingState }

func newRedactionRecordingHandler(minimumLevel slog.Level) *redactionRecordingHandler {
	return &redactionRecordingHandler{state: &redactionRecordingState{minimumLevel: minimumLevel}}
}

func (handler *redactionRecordingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return level >= handler.state.minimumLevel
}

func (handler *redactionRecordingHandler) Handle(ctx context.Context, record slog.Record) error {
	handler.state.records = append(handler.state.records, record)
	return handler.state.errorToReturn
}

func (handler *redactionRecordingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	handler.state.boundAttrs = append(handler.state.boundAttrs, attrs...)
	return handler
}

func (handler *redactionRecordingHandler) WithGroup(name string) slog.Handler {
	handler.state.groups = append(handler.state.groups, name)
	return handler
}

// redactionAttrsOf collects the attributes of a record.
func redactionAttrsOf(record slog.Record) []slog.Attr {
	var attrs []slog.Attr
	record.Attrs(func(attr slog.Attr) bool {
		attrs = append(attrs, attr)
		return true
	})
	return attrs
}

// redactionHandleOne sends one record with the given attributes through a redacting handler
// and returns the attributes the next handler saw.
func redactionHandleOne(t *testing.T, finder types.LiteralSecretFinder, attrs ...slog.Attr) []slog.Attr {
	t.Helper()
	recorder := newRedactionRecordingHandler(slog.LevelDebug)
	handler := logger.NewRedactingHandler(recorder, finder)
	record := slog.NewRecord(time.Now(), slog.LevelInfo, "message", 0)
	record.AddAttrs(attrs...)
	if err := handler.Handle(context.Background(), record); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(recorder.state.records) != 1 {
		t.Fatalf("expected one record, got %d", len(recorder.state.records))
	}
	return redactionAttrsOf(recorder.state.records[0])
}

// redactionJSONLogger builds a logger with the redacting handler over a JSON handler.
func redactionJSONLogger(buffer *bytes.Buffer) *slog.Logger {
	return slog.New(logger.NewRedactingHandler(slog.NewJSONHandler(buffer, nil), redactionFixedScanner{}))
}

// redactionParseLine parses one JSON log line.
func redactionParseLine(t *testing.T, buffer *bytes.Buffer) map[string]any {
	t.Helper()
	parsed := map[string]any{}
	if err := json.Unmarshal(bytes.TrimSpace(buffer.Bytes()), &parsed); err != nil {
		t.Fatalf("cannot parse %q: %v", buffer.String(), err)
	}
	return parsed
}

type redactionKeyStringer struct{ text string }

func (stringer redactionKeyStringer) String() string { return stringer.text }

type redactionPanicStringer struct{ text string }

func (stringer *redactionPanicStringer) String() string { return stringer.text }

type redactionValuer struct{ value slog.Value }

func (valuer redactionValuer) LogValue() slog.Value { return valuer.value }

type redactionSelfValuer struct{}

func (valuer redactionSelfValuer) LogValue() slog.Value { return slog.AnyValue(redactionSelfValuer{}) }

type redactionConfig struct{ Key string }

// T18 (R13)
func TestRedactingHandlerRedactsMessageAndStringAttributes(t *testing.T) {
	var buffer bytes.Buffer
	key := redactionSyntheticKey()
	redactionJSONLogger(&buffer).Info("start "+key, "note", "has "+key)
	parsed := redactionParseLine(t, &buffer)
	if parsed["msg"] != "start [REDACTED]" || parsed["note"] != "has [REDACTED]" {
		t.Errorf("unexpected line %v", parsed)
	}
	if strings.Contains(buffer.String(), key) {
		t.Error("the key leaked")
	}
}

// T19 (R13, E14)
func TestRedactingHandlerRedactsErrorAndStringerValues(t *testing.T) {
	var buffer bytes.Buffer
	key := redactionSyntheticKey()
	redactionJSONLogger(&buffer).Info("m",
		"error", errors.New("auth failed for "+key),
		"stringer", redactionKeyStringer{text: "str " + key})
	parsed := redactionParseLine(t, &buffer)
	if parsed["error"] != "auth failed for [REDACTED]" || parsed["stringer"] != "str [REDACTED]" {
		t.Errorf("unexpected line %v", parsed)
	}
}

// T20 (R13, E15, E29)
func TestRedactingHandlerResolvesLogValuersBeforeRedacting(t *testing.T) {
	var buffer bytes.Buffer
	key := redactionSyntheticKey()
	valuer := redactionValuer{value: slog.StringValue(key)}
	groupValuer := redactionValuer{value: slog.GroupValue(slog.String("inner", key))}
	redactionJSONLogger(&buffer).Info("m", "valuer", valuer, "group_valuer", groupValuer)
	if strings.Contains(buffer.String(), key) {
		t.Errorf("the key leaked: %s", buffer.String())
	}
	parsed := redactionParseLine(t, &buffer)
	if parsed["valuer"] != "[REDACTED]" {
		t.Errorf("unexpected valuer output %v", parsed["valuer"])
	}
}

// T20 (E29): a valuer that returns itself and a nil value do not hang or panic.
func TestRedactingHandlerSurvivesSelfReturningValuerAndNilValue(t *testing.T) {
	attrs := redactionHandleOne(t, redactionFixedScanner{},
		slog.Any("self", redactionSelfValuer{}), slog.Any("nothing", nil))
	if len(attrs) != 2 {
		t.Errorf("expected both attributes to arrive, got %d", len(attrs))
	}
}

// T21 (R13, R15, E16, E32)
func TestRedactingHandlerRedactsNestedGroupsAndBoundAttributes(t *testing.T) {
	var buffer bytes.Buffer
	key := redactionSyntheticKey()
	testLogger := redactionJSONLogger(&buffer)

	testLogger.Info("m", slog.Group("outer", slog.Group("inner", "k", key)))
	parsed := redactionParseLine(t, &buffer)
	outer, _ := parsed["outer"].(map[string]any)
	inner, _ := outer["inner"].(map[string]any)
	if inner["k"] != "[REDACTED]" {
		t.Errorf("nested group not redacted: %v", parsed)
	}

	buffer.Reset()
	testLogger.With("bound", key).With("second", key).Info("m")
	parsed = redactionParseLine(t, &buffer)
	if parsed["bound"] != "[REDACTED]" || parsed["second"] != "[REDACTED]" {
		t.Errorf("bound attributes not redacted: %v", parsed)
	}

	buffer.Reset()
	testLogger.WithGroup("g").With("bound", key).Info("m", "k", key)
	parsed = redactionParseLine(t, &buffer)
	group, _ := parsed["g"].(map[string]any)
	if group["k"] != "[REDACTED]" || group["bound"] != "[REDACTED]" {
		t.Errorf("group attributes not redacted: %v", parsed)
	}
	if strings.Contains(buffer.String(), key) {
		t.Error("the key leaked")
	}
}

// T21 (E32): empty WithAttrs is harmless.
func TestRedactingHandlerWithEmptyAttrsStillWorks(t *testing.T) {
	var buffer bytes.Buffer
	testLogger := redactionJSONLogger(&buffer)
	testLogger.Handler().WithAttrs(nil)
	slog.New(testLogger.Handler().WithAttrs([]slog.Attr{})).Info("m", "k", redactionSyntheticKey())
	if strings.Contains(buffer.String(), redactionSyntheticKey()) {
		t.Error("the key leaked")
	}
}

// T22 (R13, E19)
func TestRedactingHandlerKeepsNonStringValuesUnchanged(t *testing.T) {
	when := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	attrs := redactionHandleOne(t, redactionFixedScanner{},
		slog.Int("count", 3), slog.Duration("elapsed", time.Second), slog.Bool("ok", true),
		slog.Float64("ratio", 1.5), slog.Time("when", when))
	if len(attrs) != 5 {
		t.Fatalf("expected five attributes, got %d", len(attrs))
	}
	if attrs[0].Value.Kind() != slog.KindInt64 || attrs[0].Value.Int64() != 3 {
		t.Errorf("count changed: %v", attrs[0])
	}
	if attrs[1].Value.Kind() != slog.KindDuration || attrs[1].Value.Duration() != time.Second {
		t.Errorf("elapsed changed: %v", attrs[1])
	}
	if attrs[2].Value.Kind() != slog.KindBool || !attrs[2].Value.Bool() {
		t.Errorf("ok changed: %v", attrs[2])
	}
	if attrs[3].Value.Kind() != slog.KindFloat64 || attrs[3].Value.Float64() != 1.5 {
		t.Errorf("ratio changed: %v", attrs[3])
	}
	if attrs[4].Value.Kind() != slog.KindTime || !attrs[4].Value.Time().Equal(when) {
		t.Errorf("when changed: %v", attrs[4])
	}
}

// T22 (E28): an any value is redacted through its string form, and only replaced when redaction changed it.
func TestRedactingHandlerRedactsAnyValuesThroughTheirStringForm(t *testing.T) {
	key := redactionSyntheticKey()
	attrs := redactionHandleOne(t, redactionFixedScanner{},
		slog.Any("secret_config", redactionConfig{Key: key}),
		slog.Any("clean_config", redactionConfig{Key: "fine"}))
	if attrs[0].Value.Kind() != slog.KindString || strings.Contains(attrs[0].Value.String(), key) {
		t.Errorf("a struct holding a key must become a redacted string, got %v", attrs[0].Value)
	}
	if attrs[1].Value.Kind() != slog.KindAny {
		t.Errorf("an unchanged any value must keep its type, got kind %v", attrs[1].Value.Kind())
	}
}

// T22 (E27): a typed nil Stringer and a panicking String must not crash the log call.
func TestRedactingHandlerSurvivesBrokenStringers(t *testing.T) {
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("Handle panicked: %v", recovered)
		}
	}()
	var typedNil *redactionPanicStringer
	redactionHandleOne(t, redactionFixedScanner{}, slog.Any("nil_stringer", typedNil))
}

// T23 (R13, E33)
func TestRedactingHandlerKeepsTimeLevelAndPC(t *testing.T) {
	recorder := newRedactionRecordingHandler(slog.LevelDebug)
	handler := logger.NewRedactingHandler(recorder, redactionFixedScanner{})
	moment := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	input := slog.NewRecord(moment, slog.LevelError, "msg banana", 42)
	input.AddAttrs(slog.String("a", "banana"))
	if err := handler.Handle(context.Background(), input); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	seen := recorder.state.records[0]
	if !seen.Time.Equal(moment) || seen.Level != slog.LevelError || seen.PC != 42 {
		t.Errorf("time, level or pc changed: %+v", seen)
	}
	if seen.Message != "msg [REDACTED]" {
		t.Errorf("unexpected message %q", seen.Message)
	}
	inputAttrs := redactionAttrsOf(input)
	if input.Message != "msg banana" || len(inputAttrs) != 1 || inputAttrs[0].Value.String() != "banana" {
		t.Error("the input record was changed")
	}
}

// T23 (E33): a zero time and no attributes stay as they are.
func TestRedactingHandlerKeepsZeroTimeAndNoAttrs(t *testing.T) {
	recorder := newRedactionRecordingHandler(slog.LevelDebug)
	handler := logger.NewRedactingHandler(recorder, redactionFixedScanner{})
	input := slog.NewRecord(time.Time{}, slog.LevelInfo, "plain", 0)
	if err := handler.Handle(context.Background(), input); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	seen := recorder.state.records[0]
	if !seen.Time.IsZero() || seen.NumAttrs() != 0 || seen.Message != "plain" {
		t.Errorf("unexpected record %+v", seen)
	}
}

// T24 (R14, E17, E30)
func TestRedactingHandlerRedactsSensitiveKeysWithoutAPattern(t *testing.T) {
	keyNames := []string{"password", "passwd", "pwd", "secret", "token", "api_key", "apikey", "access_key",
		"private_key", "client_secret", "authorization", "cookie", "Api-Key", "API_KEY", "Password"}
	for _, keyName := range keyNames {
		attrs := redactionHandleOne(t, redactionFixedScanner{}, slog.String(keyName, "hunter2"))
		if attrs[0].Value.String() != "[REDACTED]" {
			t.Errorf("key %q: expected the marker, got %v", keyName, attrs[0].Value)
		}
	}
	nonString := redactionHandleOne(t, redactionFixedScanner{}, slog.Int("token", 12345))
	if nonString[0].Value.String() != "[REDACTED]" {
		t.Errorf("a number under a sensitive key must be replaced, got %v", nonString[0].Value)
	}
}

// Review F03 (PRD §14, orchestrator decision 2026-12-09, D44): env-style credential keys are hidden by key;
// look-alike keys are left alone.
func TestRedactingHandlerRedactsEnvironmentStyleCredentialKeys(t *testing.T) {
	testCases := []struct {
		keyName      string
		wantRedacted bool
	}{
		{"DB_PASSWORD", true},
		{"AWS_SECRET_ACCESS_KEY", true},
		{"OPENAI_API_KEY", true},
		{"access_token", true},
		{"github-token", true},
		{"tokens_used", false},
		{"secretary_name", false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.keyName, func(t *testing.T) {
			attrs := redactionHandleOne(t, redactionFixedScanner{}, slog.String(testCase.keyName, "hunter2"))

			gotRedacted := attrs[0].Value.String() == "[REDACTED]"
			if gotRedacted != testCase.wantRedacted {
				t.Errorf("redacted = %v, want %v (value %v)", gotRedacted, testCase.wantRedacted, attrs[0].Value)
			}
		})
	}
}

// T24 (R14): a group under a sensitive key is hidden whole, not walked.
func TestRedactingHandlerHidesGroupUnderSensitiveKey(t *testing.T) {
	attrs := redactionHandleOne(t, redactionFixedScanner{}, slog.Group("password", "value", "hunter2"))
	if attrs[0].Value.Kind() != slog.KindString || attrs[0].Value.String() != "[REDACTED]" {
		t.Errorf("expected the marker, got %v", attrs[0].Value)
	}
}

// T25 (R14, E18, E31)
func TestRedactingHandlerKeepsReferencesUnderSensitiveKeys(t *testing.T) {
	attrs := redactionHandleOne(t, redactionFixedScanner{},
		slog.String("token", "$GITHUB_TOKEN"), slog.String("secret", "!op read x"))
	if attrs[0].Value.String() != "$GITHUB_TOKEN" || attrs[1].Value.String() != "!op read x" {
		t.Errorf("references must be kept, got %v and %v", attrs[0].Value, attrs[1].Value)
	}
	stringerAttrs := redactionHandleOne(t, redactionFixedScanner{},
		slog.Any("token", redactionKeyStringer{text: "$X"}))
	if stringerAttrs[0].Value.String() != "[REDACTED]" {
		t.Errorf("the reference exemption is for string values only, got %v", stringerAttrs[0].Value)
	}
}

// T26 (R15)
func TestRedactingHandlerWithEmptyGroupReturnsSameHandler(t *testing.T) {
	handler := logger.NewRedactingHandler(newRedactionRecordingHandler(slog.LevelDebug), redactionFixedScanner{})
	if handler.WithGroup("") != handler {
		t.Error("WithGroup(\"\") must return the receiver")
	}
	if handler.WithGroup("g") == handler {
		t.Error("WithGroup(\"g\") must return a new handler")
	}
}

// T26 (R15): WithAttrs redacts before passing to the next handler.
func TestRedactingHandlerWithAttrsRedactsBeforeTheNextHandler(t *testing.T) {
	recorder := newRedactionRecordingHandler(slog.LevelDebug)
	handler := logger.NewRedactingHandler(recorder, redactionFixedScanner{})
	boundHandler := handler.WithAttrs([]slog.Attr{slog.String("a", "banana"), slog.String("password", "hunter2")})
	if boundHandler == nil {
		t.Fatal("expected a handler")
	}
	if len(recorder.state.boundAttrs) != 2 ||
		recorder.state.boundAttrs[0].Value.String() != "[REDACTED]" ||
		recorder.state.boundAttrs[1].Value.String() != "[REDACTED]" {
		t.Errorf("next handler saw unredacted bound attributes: %v", recorder.state.boundAttrs)
	}
	boundHandler.WithGroup("g")
	if len(recorder.state.groups) != 1 || recorder.state.groups[0] != "g" {
		t.Errorf("group was not passed on: %v", recorder.state.groups)
	}
}

// T27 (R16, E20)
func TestRedactingHandlerDelegatesEnabledAndHandleErrors(t *testing.T) {
	recorder := newRedactionRecordingHandler(slog.LevelWarn)
	handler := logger.NewRedactingHandler(recorder, redactionFixedScanner{})
	if handler.Enabled(context.Background(), slog.LevelInfo) {
		t.Error("info must be disabled at warn")
	}
	if !handler.Enabled(context.Background(), slog.LevelWarn) {
		t.Error("warn must be enabled at warn")
	}
	sentinelError := errors.New("next handler failed")
	recorder.state.errorToReturn = sentinelError
	record := slog.NewRecord(time.Now(), slog.LevelWarn, "m", 0)
	if err := handler.Handle(context.Background(), record); !errors.Is(err, sentinelError) {
		t.Errorf("expected the next handler's error, got %v", err)
	}
}

// redactionFailingWriter always fails.
type redactionFailingWriter struct{ err error }

func (writer redactionFailingWriter) Write(data []byte) (int, error) { return 0, writer.err }

// T27 (E34): a failing writer's error comes back unchanged.
func TestRedactingHandlerReturnsWriterErrors(t *testing.T) {
	writeError := errors.New("disk full")
	handler := logger.NewRedactingHandler(slog.NewTextHandler(redactionFailingWriter{err: writeError}, nil), redactionFixedScanner{})
	record := slog.NewRecord(time.Now(), slog.LevelWarn, "m banana", 0)
	if err := handler.Handle(context.Background(), record); !errors.Is(err, writeError) {
		t.Errorf("expected the writer error, got %v", err)
	}
}

// T28 (R12, E13)
func TestRedactingHandlerWithNilFinderHidesAllText(t *testing.T) {
	attrs := redactionHandleOne(t, nil,
		slog.String("text", "hello"), slog.Int("count", 3),
		slog.Any("error", errors.New("boom")), slog.Any("stringer", redactionKeyStringer{text: "x"}),
		slog.Any("config", redactionConfig{Key: "k"}), slog.String("empty", ""))
	for _, index := range []int{0, 2, 3, 4} {
		if attrs[index].Value.String() != "[REDACTED]" {
			t.Errorf("attribute %q must be hidden, got %v", attrs[index].Key, attrs[index].Value)
		}
	}
	if attrs[1].Value.Kind() != slog.KindInt64 || attrs[1].Value.Int64() != 3 {
		t.Errorf("a number must stay, got %v", attrs[1].Value)
	}
	if attrs[5].Value.String() != "" {
		t.Errorf("an empty string needs no hiding, got %v", attrs[5].Value)
	}

	recorder := newRedactionRecordingHandler(slog.LevelDebug)
	record := slog.NewRecord(time.Now(), slog.LevelInfo, "a message", 0)
	if err := logger.NewRedactingHandler(recorder, nil).Handle(context.Background(), record); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if recorder.state.records[0].Message != "[REDACTED]" {
		t.Errorf("message must be hidden, got %q", recorder.state.records[0].Message)
	}
	if logger.RedactWithFinder("text", nil) != "[REDACTED]" || logger.RedactWithFinder("", nil) != "" {
		t.Error("a nil finder must hide non-empty text and leave empty text")
	}
}

// T28 (R12): a fake finder with unsorted, overlapping ranges cannot break the output.
func TestRedactWithFinderSurvivesUnsortedAndOverlappingRanges(t *testing.T) {
	text := "abc secret xyz"
	finder := redactionRangeFinder{ranges: []sharedmodels.SecretMatch{{Start: 8, End: 12}, {Start: 4, End: 10}, {Start: 6, End: 9}}}
	actual := logger.RedactWithFinder(text, finder)
	if !strings.HasPrefix(actual, "abc [REDACTED]") || strings.Contains(actual, "secret") {
		t.Errorf("unexpected output %q", actual)
	}
}

// T28 (E25): out-of-range, reversed and duplicate ranges are skipped without a panic.
func TestRedactWithFinderIgnoresInvalidRanges(t *testing.T) {
	text := "abc secret xyz"
	finder := redactionRangeFinder{ranges: []sharedmodels.SecretMatch{
		{Start: 100, End: 200}, {Start: 8, End: 4}, {Start: 4, End: 10}, {Start: 4, End: 10}}}
	if actual := logger.RedactWithFinder(text, finder); actual != "abc [REDACTED] xyz" {
		t.Errorf("unexpected output %q", actual)
	}
	negative := redactionRangeFinder{ranges: []sharedmodels.SecretMatch{{Start: -3, End: 2}, {Start: 4, End: 10}}}
	if actual := logger.RedactWithFinder(text, negative); strings.Contains(actual, "secret") {
		t.Errorf("the valid range must still be redacted, got %q", actual)
	}
}

// T28 (R12): the merge works on a copy, so a caller's slice keeps its order and values.
func TestMergeSecretMatchesLeavesTheInputUnchanged(t *testing.T) {
	input := []sharedmodels.SecretMatch{{Rule: "b", Start: 8, End: 12}, {Rule: "a", Start: 4, End: 10}}

	merged := logger.MergeSecretMatches(input)

	if len(merged) != 1 || merged[0].Start != 4 || merged[0].End != 12 {
		t.Errorf("expected one merged range 4..12, got %+v", merged)
	}
	if input[0].Rule != "b" || input[0].Start != 8 || input[1].Rule != "a" || input[1].End != 10 {
		t.Errorf("the input slice was changed: %+v", input)
	}
}

// R11 (review F02): the repeat stops when the text settles, and hides text that never settles (fail closed).
func TestRedactUntilStableHidesTextThatNeverSettles(t *testing.T) {
	if actual := logger.RedactUntilStable("eat banana", redactionFixedScanner{}); actual != "eat [REDACTED]" {
		t.Errorf("expected the settled text, got %q", actual)
	}
	if actual := logger.RedactUntilStable("", nil); actual != "" {
		t.Errorf("empty text needs no hiding, got %q", actual)
	}
	neverSettles := redactionRangeFinder{ranges: []sharedmodels.SecretMatch{{Start: 0, End: 1}}}
	if actual := logger.RedactUntilStable("abc secret xyz", neverSettles); actual != "[REDACTED]" {
		t.Errorf("text that keeps changing must be hidden whole, got %q", actual)
	}
}

// T29 (R13)
func TestRedactingHandlerUsesTheGivenScanner(t *testing.T) {
	var buffer bytes.Buffer
	redactionJSONLogger(&buffer).Info("eat banana", "fruit", "banana split")
	parsed := redactionParseLine(t, &buffer)
	if parsed["msg"] != "eat [REDACTED]" || parsed["fruit"] != "[REDACTED] split" {
		t.Errorf("unexpected line %v", parsed)
	}
}

// T30 (R17)
func TestNewRedactingWithWriterWritesRedactedTextAtLevel(t *testing.T) {
	var buffer bytes.Buffer
	key := redactionSyntheticKey()
	testLogger := logger.NewRedactingWithWriter(&buffer, "warn", redactionFixedScanner{})
	testLogger.Debug("debug " + key)
	if buffer.Len() != 0 {
		t.Errorf("a debug line must be dropped at warn, got %q", buffer.String())
	}
	testLogger.Warn("warn "+key, "k", key)
	if !strings.Contains(buffer.String(), "[REDACTED]") || strings.Contains(buffer.String(), key) {
		t.Errorf("unexpected output %q", buffer.String())
	}
}

// T30 (E35): a bad level falls back to warn, like NewWithWriter.
func TestNewRedactingWithWriterFallsBackToWarnForBadLevels(t *testing.T) {
	for _, level := range []string{"", "DEBUG", "nonsense"} {
		var buffer bytes.Buffer
		testLogger := logger.NewRedactingWithWriter(&buffer, level, redactionFixedScanner{})
		testLogger.Info("info line")
		if buffer.Len() != 0 {
			t.Errorf("level %q: info must be dropped, got %q", level, buffer.String())
		}
		testLogger.Warn("warn line")
		if !strings.Contains(buffer.String(), "warn line") {
			t.Errorf("level %q: warn must be written, got %q", level, buffer.String())
		}
	}
}

// T30b (E36): many goroutines log at once; nothing leaks and nothing is lost.
// It starts goroutines because one redacting logger is shared by the whole process, and only real
// concurrent calls let `go test -race` prove the handler is safe. ADR 0005, "Amendment 2026-12-09 (tests)",
// allows this in a _test.go file.
func TestRedactingLoggerIsSafeForConcurrentUse(t *testing.T) {
	var buffer bytes.Buffer
	key := redactionSyntheticKey()
	testLogger := logger.NewRedactingWithWriter(&buffer, "info", redactionFixedScanner{})
	const workers = 8
	const linesPerWorker = 50
	var waitGroup sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		waitGroup.Add(1)
		go func(workerNumber int) {
			defer waitGroup.Done()
			workerLogger := testLogger.With("worker", workerNumber)
			for line := 0; line < linesPerWorker; line++ {
				workerLogger.Info(fmt.Sprintf("line %d %s", line, key), "k", key)
			}
		}(worker)
	}
	waitGroup.Wait()
	if strings.Contains(buffer.String(), key) {
		t.Error("the key leaked")
	}
	if lineCount := strings.Count(buffer.String(), "\n"); lineCount != workers*linesPerWorker {
		t.Errorf("expected %d lines, got %d", workers*linesPerWorker, lineCount)
	}
}

// T32 (R12, D02, E37)
func TestLoggerPackageDoesNotImportServices(t *testing.T) {
	loggerSourceFolder := filepath.Join("..", "..", "..", "internal", "logger")
	goFiles, err := filepath.Glob(filepath.Join(loggerSourceFolder, "*.go"))
	if err != nil || len(goFiles) == 0 {
		t.Fatalf("cannot list the package files: %v", err)
	}
	for _, goFile := range goFiles {
		parsedFile, parseErr := parser.ParseFile(token.NewFileSet(), goFile, nil, parser.ImportsOnly)
		if parseErr != nil {
			t.Fatalf("cannot parse %s: %v", goFile, parseErr)
		}
		for _, importSpec := range parsedFile.Imports {
			importPath := strings.Trim(importSpec.Path.Value, `"`)
			if strings.HasSuffix(importPath, "internal/services") {
				t.Errorf("%s imports %s, which would make an import cycle", goFile, importPath)
			}
		}
	}
}
