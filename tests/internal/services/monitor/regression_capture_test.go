package monitor_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	monitor "harness_cli/internal/services/monitor"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/services/shared"
)

// monitorTruncationSuffix is what TruncateUTF8 adds when it cuts (R05).
const monitorTruncationSuffix = "…[truncated]"

// monitorMaxOutputBytes is the R05 limit of one stored or judged output text.
const monitorMaxOutputBytes = 16384

// monitorCaptureFailedEntry is the final index line of the §4.1 example run, with a secret in its reason.
func monitorCaptureFailedEntry() deploymodels.RunIndexEntry {
	finishedAt := time.Date(2026, 11, 28, 13, 0, 4, 0, time.UTC)
	return deploymodels.RunIndexEntry{
		SchemaVersion: deploymodels.CurrentRunIndexSchemaVersion,
		RunID:         "run-20261128T130000-a1b2c3",
		Status:        deploymodels.RunStatusFailed,
		Trigger:       deploymodels.RunTriggerSchedule,
		FailedNode:    "publish",
		ErrorCode:     "unauthorized",
		Reason:        "x/create_post answered 401 for key " + monitorTestSecret(),
		StartedAt:     time.Date(2026, 11, 28, 13, 0, 0, 0, time.UTC),
		FinishedAt:    &finishedAt,
	}
}

// monitorCaptureSpans are the two §4.1 example spans; the draft output holds a secret.
func monitorCaptureSpans() []deploymodels.TraceSpan {
	draftSpan := monitorTestSpan("run-20261128T130000-a1b2c3", "draft", `{"text":"New post `+monitorTestSecret()+`"}`, 0.02)
	draftSpan.LatencyMS = 2100
	publishSpan := monitorTestSpan("run-20261128T130000-a1b2c3", "publish", "null", 0)
	publishSpan.LatencyMS = 310
	publishSpan.Status = "error"
	publishSpan.ErrorCode = "unauthorized"
	return []deploymodels.TraceSpan{draftSpan, publishSpan}
}

// T05 (R05, E28, E29; finder EC41, EC42, EC43): the fixture copies the entry, the runtime record and every span;
// reasons and outputs are redacted; a missing record falls back to the deployment hash; no spans is an empty list;
// a 40 KiB multi-byte output is cut on a rune boundary; TruncateUTF8 keeps valid UTF-8 at every limit.
func TestBuildRegressionFixtureCopiesRedactsAndTruncates(t *testing.T) {
	capturedAt := time.Date(2026, 11, 28, 13, 5, 0, 0, time.UTC)

	t.Run("copies, redacts and uses the record", func(t *testing.T) {
		record := &deploymodels.RuntimeRunRecord{SchemaVersion: 1, RunID: "run-20261128T130000-a1b2c3", Version: "spec-9f2c41aa07be", SpecHash: "record-spec-hash"}

		fixture := monitor.BuildRegressionFixture(monitorCaptureFailedEntry(), record, monitorCaptureSpans(), "deployment-spec-hash", capturedAt, shared.NewSecretScanner())

		entry := monitorCaptureFailedEntry()
		if fixture.SchemaVersion != monitormodels.CurrentRegressionFixtureSchemaVersion || fixture.RunID != entry.RunID {
			t.Errorf("expected schema 1 and the run id, got %d and %q", fixture.SchemaVersion, fixture.RunID)
		}
		if fixture.SpecHash != "record-spec-hash" || fixture.Version != "spec-9f2c41aa07be" {
			t.Errorf("expected the record's hash and version, got %q and %q", fixture.SpecHash, fixture.Version)
		}
		if fixture.FailedNode != "publish" || fixture.ErrorCode != "unauthorized" {
			t.Errorf("expected failed node and error code copied, got %q and %q", fixture.FailedNode, fixture.ErrorCode)
		}
		if !fixture.StartedAt.Equal(entry.StartedAt) || fixture.FinishedAt == nil || !fixture.FinishedAt.Equal(*entry.FinishedAt) || !fixture.CapturedAt.Equal(capturedAt) {
			t.Errorf("expected start, finish and capture times copied, got %+v", fixture)
		}
		if strings.Contains(fixture.Reason, monitorTestSecret()) || fixture.Reason != "x/create_post answered 401 for key "+shared.RedactionMarker {
			t.Errorf("expected the reason redacted, got %q", fixture.Reason)
		}
		expectedSpans := []monitormodels.RegressionSpan{
			{NodeID: "draft", Status: "ok", LatencyMS: 2100, OutputText: `{"text":"New post ` + shared.RedactionMarker + `"}`},
			{NodeID: "publish", Status: "error", ErrorCode: "unauthorized", LatencyMS: 310, OutputText: "null"},
		}
		if !reflect.DeepEqual(fixture.Spans, expectedSpans) {
			t.Errorf("expected the spans %+v, got %+v", expectedSpans, fixture.Spans)
		}
	})

	t.Run("missing record uses the deployment hash", func(t *testing.T) {
		fixture := monitor.BuildRegressionFixture(monitorCaptureFailedEntry(), nil, monitorCaptureSpans(), "deployment-spec-hash", capturedAt, shared.NewSecretScanner())

		if fixture.SpecHash != "deployment-spec-hash" || fixture.Version != "" {
			t.Errorf("expected the deployment hash and no version, got %q and %q", fixture.SpecHash, fixture.Version)
		}
	})

	t.Run("no spans is an empty list", func(t *testing.T) {
		fixture := monitor.BuildRegressionFixture(monitorCaptureFailedEntry(), nil, nil, "deployment-spec-hash", capturedAt, shared.NewSecretScanner())

		data, err := json.Marshal(fixture)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if fixture.Spans == nil || !strings.Contains(string(data), `"spans":[]`) {
			t.Errorf("expected \"spans\": [] for a run that left no trace, got %s", data)
		}
	})

	t.Run("40 KiB multi-byte output is cut on a rune boundary", func(t *testing.T) {
		longOutput := `"` + strings.Repeat("日本", 7000) + `"`
		spans := []deploymodels.TraceSpan{monitorTestSpan("run-20261128T130000-a1b2c3", "draft", longOutput, 0)}

		fixture := monitor.BuildRegressionFixture(monitorCaptureFailedEntry(), nil, spans, "deployment-spec-hash", capturedAt, shared.NewSecretScanner())

		outputText := fixture.Spans[0].OutputText
		keptText := strings.TrimSuffix(outputText, monitorTruncationSuffix)
		if keptText == outputText {
			t.Fatalf("expected the %s suffix, got %d bytes", monitorTruncationSuffix, len(outputText))
		}
		if len(keptText) > monitorMaxOutputBytes || len(keptText) < monitorMaxOutputBytes-utf8.UTFMax {
			t.Errorf("expected about %d kept bytes, got %d", monitorMaxOutputBytes, len(keptText))
		}
		if !utf8.ValidString(outputText) || !strings.HasPrefix(longOutput, keptText) {
			t.Error("expected a valid UTF-8 prefix of the original output")
		}
	})

	truncateCases := []struct {
		name     string
		text     string
		maxBytes int
		expected string
	}{
		{name: "short text unchanged", text: "abc", maxBytes: 10, expected: "abc"},
		{name: "exactly the limit unchanged", text: "abcde", maxBytes: 5, expected: "abcde"},
		{name: "empty text", text: "", maxBytes: 0, expected: ""},
		{name: "ascii cut", text: "abcdef", maxBytes: 3, expected: "abc" + monitorTruncationSuffix},
		{name: "cut inside a three-byte rune", text: "a日b", maxBytes: 2, expected: "a" + monitorTruncationSuffix},
		{name: "cut inside a four-byte rune", text: "😀😀", maxBytes: 5, expected: "😀" + monitorTruncationSuffix},
		{name: "limit zero", text: "abc", maxBytes: 0, expected: monitorTruncationSuffix},
	}
	for _, testCase := range truncateCases {
		t.Run("TruncateUTF8 "+testCase.name, func(t *testing.T) {
			truncated := monitor.TruncateUTF8(testCase.text, testCase.maxBytes)

			if truncated != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, truncated)
			}
			if !utf8.ValidString(truncated) {
				t.Errorf("expected valid UTF-8, got %q", truncated)
			}
		})
	}
}
