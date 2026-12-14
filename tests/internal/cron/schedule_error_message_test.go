package cron_test

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	cron "harness_cli/internal/cron"

	"harness_cli/internal/apperrors/sharederrors"
)

// T21
func TestInvalidScheduleMessageEscapesAndShortensTheExpression(t *testing.T) {
	err := sharederrors.NewErrInvalidSchedule("60 * * * *", cron.FieldMinute, cron.KindOutOfRange, "60 is outside 0-59")
	want := `invalid schedule "60 * * * *": minute: 60 is outside 0-59`
	if err.Error() != want {
		t.Errorf("expected %q, got %q", want, err.Error())
	}

	escaped := sharederrors.NewErrInvalidSchedule("0 0 *\n*\x1b", cron.FieldExpression, cron.KindSyntax, "bad").Error()
	if strings.ContainsAny(escaped, "\n\x1b") {
		t.Errorf("expected control characters to be escaped, got %q", escaped)
	}
	if !strings.Contains(escaped, `\n`) || !strings.Contains(escaped, `\x1b`) {
		t.Errorf("expected \\n and \\x1b in the message, got %q", escaped)
	}

	_, parseError := cron.Parse("0 9 * * \x1b")
	if parseError == nil || strings.Contains(parseError.Error(), "\x1b") {
		t.Errorf("expected Parse to give an error with the ESC byte escaped, got %q", parseError)
	}

	_, tooLongError := cron.Parse(strings.Repeat("1,", 150) + "1 * * * *")
	requireScheduleError(t, tooLongError, cron.FieldExpression, cron.KindTooLong)
	if !strings.Contains(tooLongError.Error(), "…") {
		t.Errorf("expected the shortened expression to end with an ellipsis, got %q", tooLongError.Error())
	}
	if len(tooLongError.Error()) > 200 {
		t.Errorf("expected a short message, got %d bytes", len(tooLongError.Error()))
	}
}

// T27 (edge case E04: the cut is at 80 bytes and never splits a character)
func TestInvalidScheduleMessageCutsAtEightyBytesWithoutSplittingCharacters(t *testing.T) {
	exactlyEighty := strings.Repeat("a", 80)
	message := sharederrors.NewErrInvalidSchedule(exactlyEighty, cron.FieldExpression, cron.KindSyntax, "bad").Error()
	if strings.Contains(message, "…") || !strings.Contains(message, exactlyEighty) {
		t.Errorf("expected 80 bytes to be shown in full, got %q", message)
	}

	eightyOne := strings.Repeat("a", 81)
	message = sharederrors.NewErrInvalidSchedule(eightyOne, cron.FieldExpression, cron.KindSyntax, "bad").Error()
	if !strings.Contains(message, exactlyEighty+"…") || strings.Contains(message, eightyOne) {
		t.Errorf("expected 80 bytes then an ellipsis, got %q", message)
	}

	// Byte 80 falls in the middle of a two-byte character here.
	message = sharederrors.NewErrInvalidSchedule("a"+strings.Repeat("é", 50), cron.FieldExpression, cron.KindSyntax, "bad").Error()
	if !utf8.ValidString(message) {
		t.Errorf("expected valid UTF-8, got %q", message)
	}
	if strings.Contains(message, `\x`) || !strings.Contains(message, "…") {
		t.Errorf("expected a clean cut with an ellipsis, got %q", message)
	}
}

// T46 (edge case E42: codes, Unwrap, and no nil pointer inside a non-nil error)
func TestScheduleAndZoneErrorsReportExitCodeErrorCodeAndCause(t *testing.T) {
	scheduleErr := sharederrors.NewErrInvalidSchedule("x", cron.FieldMinute, cron.KindSyntax, "bad")
	var scheduleError *sharederrors.ErrInvalidSchedule
	if !errors.As(scheduleErr, &scheduleError) || scheduleError == nil {
		t.Fatalf("expected a non-nil ErrInvalidSchedule, got %v", scheduleErr)
	}
	if scheduleError.ExitCode() != 2 || scheduleError.ErrorCode() != "invalid_schedule" {
		t.Errorf("unexpected codes %d %q", scheduleError.ExitCode(), scheduleError.ErrorCode())
	}

	withoutCause := sharederrors.NewErrInvalidTimeZone("Mars/Base", "unknown time zone", nil)
	var zoneError *sharederrors.ErrInvalidTimeZone
	if !errors.As(withoutCause, &zoneError) || zoneError == nil {
		t.Fatalf("expected a non-nil ErrInvalidTimeZone, got %v", withoutCause)
	}
	if zoneError.ExitCode() != 2 || zoneError.ErrorCode() != "invalid_time_zone" {
		t.Errorf("unexpected codes %d %q", zoneError.ExitCode(), zoneError.ErrorCode())
	}
	if errors.Unwrap(withoutCause) != nil {
		t.Error("expected Unwrap to return nil when there is no cause")
	}
	wantMessage := `invalid time zone "Mars/Base": unknown time zone`
	if withoutCause.Error() != wantMessage {
		t.Errorf("expected %q, got %q", wantMessage, withoutCause.Error())
	}

	cause := errors.New("file not found")
	withCause := sharederrors.NewErrInvalidTimeZone("Mars/Base", "unknown time zone", cause)
	if !errors.Is(withCause, cause) {
		t.Error("expected the cause to be kept")
	}
}
