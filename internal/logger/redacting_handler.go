package logger

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sort"
	"strings"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/validators"
)

// LiteralSecretFinder finds literal secrets in text. services.SecretScanner satisfies it.
// This package never imports services, so the finder is declared here (an import cycle otherwise).
type LiteralSecretFinder interface {
	FindLiteralSecrets(text string) []sharedmodels.SecretMatch
}

// maxRedactionPasses bounds the repeat in RedactUntilStable. A marker can open a new word boundary,
// so each key glued right after a redacted one needs one more pass.
const maxRedactionPasses = 16

// redactingHandler hides secrets in every record before the next handler sees it.
type redactingHandler struct {
	next   slog.Handler
	finder LiteralSecretFinder
}

// RedactWithFinder replaces every range the finder returns with the redaction marker.
// It sorts a copy of the matches and merges overlaps, so a fake finder cannot break it.
// A nil finder hides the whole text (non-empty text becomes the marker).
func RedactWithFinder(text string, finder LiteralSecretFinder) string {
	if text == "" {
		return ""
	}
	if finder == nil {
		return sharedmodels.SecretRedactionMarker
	}
	ranges := validSortedRanges(finder.FindLiteralSecrets(text), len(text))
	if len(ranges) == 0 {
		return text
	}
	var builder strings.Builder
	cursor := 0
	for _, match := range ranges {
		builder.WriteString(text[cursor:match.Start])
		builder.WriteString(sharedmodels.SecretRedactionMarker)
		cursor = match.End
	}
	builder.WriteString(text[cursor:])
	return builder.String()
}

// RedactUntilStable repeats RedactWithFinder until the text stops changing, so a second call changes nothing.
// Text that still changes after maxRedactionPasses passes is hidden whole (fail closed).
func RedactUntilStable(text string, finder LiteralSecretFinder) string {
	redacted := text
	for pass := 0; pass < maxRedactionPasses; pass++ {
		next := RedactWithFinder(redacted, finder)
		if next == redacted {
			return redacted
		}
		redacted = next
	}
	return sharedmodels.SecretRedactionMarker
}

// validSortedRanges drops invalid ranges, then sorts and merges the rest.
func validSortedRanges(matches []sharedmodels.SecretMatch, textLength int) []sharedmodels.SecretMatch {
	var valid []sharedmodels.SecretMatch
	for _, match := range matches {
		if match.Start < 0 || match.End > textLength || match.Start >= match.End {
			continue
		}
		valid = append(valid, match)
	}
	return MergeSecretMatches(valid)
}

// MergeSecretMatches sorts a copy of the matches by start (longer first on ties) and merges overlapping
// or touching ones, keeping the rule of the first. The caller's slice is not changed.
// It is the one merge routine of the repo.
func MergeSecretMatches(matches []sharedmodels.SecretMatch) []sharedmodels.SecretMatch {
	sorted := make([]sharedmodels.SecretMatch, len(matches))
	copy(sorted, matches)
	sort.SliceStable(sorted, func(left int, right int) bool {
		if sorted[left].Start != sorted[right].Start {
			return sorted[left].Start < sorted[right].Start
		}
		return sorted[left].End > sorted[right].End
	})
	var merged []sharedmodels.SecretMatch
	for _, match := range sorted {
		lastIndex := len(merged) - 1
		if lastIndex >= 0 && match.Start <= merged[lastIndex].End {
			if match.End > merged[lastIndex].End {
				merged[lastIndex].End = match.End
			}
			continue
		}
		merged = append(merged, match)
	}
	return merged
}

// NewRedactingHandler wraps next so that every message and attribute is redacted first.
// A nil finder hides every message and text value (fail closed).
func NewRedactingHandler(next slog.Handler, finder LiteralSecretFinder) slog.Handler {
	return &redactingHandler{next: next, finder: finder}
}

// NewRedacting is New with redaction (stderr, text format).
func NewRedacting(level string, finder LiteralSecretFinder) *slog.Logger {
	return NewRedactingWithWriter(os.Stderr, level, finder)
}

// NewRedactingWithWriter is NewWithWriter with redaction.
func NewRedactingWithWriter(writer io.Writer, level string, finder LiteralSecretFinder) *slog.Logger {
	handlerOptions := &slog.HandlerOptions{Level: parseLogLevel(level)}
	textHandler := slog.NewTextHandler(writer, handlerOptions)
	return slog.New(NewRedactingHandler(textHandler, finder))
}

// Enabled answers exactly as the next handler does.
func (handler *redactingHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return handler.next.Enabled(ctx, level)
}

// Handle passes a redacted copy of the record to the next handler. The input record is not changed.
func (handler *redactingHandler) Handle(ctx context.Context, record slog.Record) error {
	message := RedactUntilStable(record.Message, handler.finder)
	redactedRecord := slog.NewRecord(record.Time, record.Level, message, record.PC)
	record.Attrs(func(attr slog.Attr) bool {
		redactedRecord.AddAttrs(redactAttribute(attr, handler.finder))
		return true
	})
	return handler.next.Handle(ctx, redactedRecord)
}

// WithAttrs redacts the attributes before the next handler stores them.
func (handler *redactingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	redacted := redactAttributes(attrs, handler.finder)
	return &redactingHandler{next: handler.next.WithAttrs(redacted), finder: handler.finder}
}

// WithGroup starts a group on the next handler. An empty name changes nothing.
func (handler *redactingHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return handler
	}
	return &redactingHandler{next: handler.next.WithGroup(name), finder: handler.finder}
}

// redactAttributes redacts a list of attributes.
func redactAttributes(attrs []slog.Attr, finder LiteralSecretFinder) []slog.Attr {
	redacted := make([]slog.Attr, 0, len(attrs))
	for _, attr := range attrs {
		redacted = append(redacted, redactAttribute(attr, finder))
	}
	return redacted
}

// redactAttribute redacts one attribute: sensitive keys are hidden whole (groups too), other groups are walked, text is scanned.
func redactAttribute(attr slog.Attr, finder LiteralSecretFinder) slog.Attr {
	value := attr.Value.Resolve()
	if isSensitiveKeyName(attr.Key) {
		return redactSensitiveValue(attr.Key, value)
	}
	if value.Kind() == slog.KindGroup {
		return slog.Attr{Key: attr.Key, Value: slog.GroupValue(redactAttributes(value.Group(), finder)...)}
	}
	return slog.Attr{Key: attr.Key, Value: redactValue(value, finder)}
}

// redactSensitiveValue hides the whole value, except a string that is a secret reference.
func redactSensitiveValue(key string, value slog.Value) slog.Attr {
	if value.Kind() == slog.KindString {
		if _, isReference := validators.ParseSecretReference(value.String()); isReference {
			return slog.Attr{Key: key, Value: value}
		}
	}
	return slog.String(key, sharedmodels.SecretRedactionMarker)
}

// redactValue scans text values; numbers, booleans, times and durations stay as they are.
func redactValue(value slog.Value, finder LiteralSecretFinder) slog.Value {
	if value.Kind() == slog.KindString {
		return slog.StringValue(RedactUntilStable(value.String(), finder))
	}
	if value.Kind() != slog.KindAny {
		return value
	}
	// fmt.Sprint survives typed-nil pointers and panicking String methods.
	text := fmt.Sprint(value.Any())
	redactedText := RedactUntilStable(text, finder)
	if redactedText == text {
		return value
	}
	return slog.StringValue(redactedText)
}

// isSensitiveKeyName says whether an attribute key names a secret ("Api-Key" counts): a key of the R14
// list, or an env-style credential name such as "DB_PASSWORD" (validators.IsCredentialKeyName, PRD §14).
func isSensitiveKeyName(key string) bool {
	normalised := strings.ReplaceAll(strings.ToLower(key), "-", "_")
	switch normalised {
	case "password", "passwd", "pwd", "secret", "token", "api_key", "apikey", "access_key",
		"private_key", "client_secret", "authorization", "cookie":
		return true
	}
	return validators.IsCredentialKeyName(key)
}
