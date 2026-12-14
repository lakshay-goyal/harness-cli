package cron_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	cron "harness_cli/internal/cron"

	"harness_cli/internal/assets"
)

// conformanceExpectedError is the expect_error object of a parse case.
type conformanceExpectedError struct {
	Field string `json:"field"`
	Kind  string `json:"kind"`
}

// conformanceParseCase is one parse case of cron_cases.json.
type conformanceParseCase struct {
	ID              string                    `json:"id"`
	Expression      string                    `json:"expression"`
	ExpectCanonical *string                   `json:"expect_canonical"`
	ExpectError     *conformanceExpectedError `json:"expect_error"`
}

// conformanceFireCase is one fire case of cron_cases.json.
type conformanceFireCase struct {
	ID              string   `json:"id"`
	Expression      string   `json:"expression"`
	Timezone        string   `json:"timezone"`
	From            string   `json:"from"`
	Until           string   `json:"until"`
	ExpectCount     *int     `json:"expect_count"`
	ExpectFireTimes []string `json:"expect_fire_times"`
}

// conformanceFile is the whole cron_cases.json file.
type conformanceFile struct {
	SchemaVersion int                    `json:"schema_version"`
	Rules         map[string]string      `json:"rules"`
	ParseCases    []conformanceParseCase `json:"parse_cases"`
	FireCases     []conformanceFireCase  `json:"fire_cases"`
}

// requiredConformanceIDs are the cases spec section 4 says the file must hold.
var requiredConformanceIDs = []string{
	"prd-spec-trigger", "names-mixed-case", "intent-weekday", "daily-short-hour", "every-15-minutes",
	"every-1-hour", "minute-out-of-range", "dow-out-of-range", "reversed-range", "step-on-value",
	"step-zero", "six-fields", "macro", "never-fires-feb-30", "uneven-every", "bad-time",
	"new-york-gap-fixed-time", "new-york-repeat-fixed-time", "new-york-gap-quarter-hour",
	"new-york-repeat-quarter-hour", "berlin-gap", "lord-howe-half-hour-gap", "lord-howe-half-hour-repeat",
	"apia-skipped-day", "prd-trigger-week", "prd-trigger-30-days", "weekday-kolkata", "day-or-rule",
	"day-31", "leap-day", "leap-day-century", "every-5-minutes-fall", "every-5-minutes-spring",
	"every-6-hours-gap", "window-bounds", "empty-window",
}

// decodeConformanceFile reads the file and rejects any key the format does not allow.
func decodeConformanceFile(data []byte) (conformanceFile, error) {
	var file conformanceFile
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&file); err != nil {
		return conformanceFile{}, fmt.Errorf("decoding conformance file: %w", err)
	}
	return file, nil
}

// checkConformanceFile returns the first consistency problem; the message names the case id.
func checkConformanceFile(file conformanceFile) error {
	if file.SchemaVersion != 1 {
		return fmt.Errorf("schema_version must be 1, got %d", file.SchemaVersion)
	}
	seenIDs := map[string]bool{}
	for _, parseCase := range file.ParseCases {
		if seenIDs[parseCase.ID] {
			return fmt.Errorf("duplicate id %q", parseCase.ID)
		}
		seenIDs[parseCase.ID] = true
		if (parseCase.ExpectCanonical == nil) == (parseCase.ExpectError == nil) {
			return fmt.Errorf("case %q needs exactly one of expect_canonical and expect_error", parseCase.ID)
		}
	}
	for _, fireCase := range file.FireCases {
		if err := checkFireCase(fireCase, seenIDs); err != nil {
			return err
		}
	}
	return nil
}

// checkFireCase checks one fire case and records its id.
func checkFireCase(fireCase conformanceFireCase, seenIDs map[string]bool) error {
	if seenIDs[fireCase.ID] {
		return fmt.Errorf("duplicate id %q", fireCase.ID)
	}
	seenIDs[fireCase.ID] = true
	if fireCase.ExpectCount == nil {
		return fmt.Errorf("case %q has no expect_count", fireCase.ID)
	}
	if fireCase.ExpectFireTimes != nil && len(fireCase.ExpectFireTimes) != *fireCase.ExpectCount {
		return fmt.Errorf("case %q has expect_count %d but %d expect_fire_times", fireCase.ID, *fireCase.ExpectCount, len(fireCase.ExpectFireTimes))
	}
	for _, text := range append([]string{fireCase.From, fireCase.Until}, fireCase.ExpectFireTimes...) {
		if _, err := time.Parse(time.RFC3339, text); err != nil {
			return fmt.Errorf("case %q has a bad RFC 3339 time %q", fireCase.ID, text)
		}
	}
	return nil
}

// loadEmbeddedConformanceFile decodes the real embedded file or fails the test.
func loadEmbeddedConformanceFile(t *testing.T) conformanceFile {
	t.Helper()
	if len(assets.CronConformanceJSON) == 0 {
		t.Fatal("expected assets.CronConformanceJSON to hold the embedded file")
	}
	file, err := decodeConformanceFile(assets.CronConformanceJSON)
	if err != nil {
		t.Fatalf("expected the file to decode, got %v", err)
	}
	return file
}

// T22
func TestCronConformanceFileIsConsistent(t *testing.T) {
	file := loadEmbeddedConformanceFile(t)

	if err := checkConformanceFile(file); err != nil {
		t.Errorf("expected a consistent file, got %v", err)
	}

	presentIDs := map[string]bool{}
	for _, parseCase := range file.ParseCases {
		presentIDs[parseCase.ID] = true
	}
	for _, fireCase := range file.FireCases {
		presentIDs[fireCase.ID] = true
	}
	for _, requiredID := range requiredConformanceIDs {
		if !presentIDs[requiredID] {
			t.Errorf("expected the file to hold case %q", requiredID)
		}
	}
	for _, ruleName := range []string{"window", "day_rule", "gap", "repeat"} {
		if file.Rules[ruleName] == "" {
			t.Errorf("expected a rule text for %q", ruleName)
		}
	}
}

// T23
func TestCronPackagePassesEveryConformanceCase(t *testing.T) {
	file := loadEmbeddedConformanceFile(t)

	for _, parseCase := range file.ParseCases {
		t.Run("parse "+parseCase.ID, func(t *testing.T) {
			schedule, err := cron.Parse(parseCase.Expression)

			if parseCase.ExpectError != nil {
				requireScheduleError(t, err, parseCase.ExpectError.Field, parseCase.ExpectError.Kind)
				return
			}
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if parseCase.ExpectCanonical != nil && schedule.Canonical != *parseCase.ExpectCanonical {
				t.Errorf("expected canonical %q, got %q", *parseCase.ExpectCanonical, schedule.Canonical)
			}
		})
	}

	for _, fireCase := range file.FireCases {
		t.Run("fire "+fireCase.ID, func(t *testing.T) {
			schedule := mustParseSchedule(t, fireCase.Expression)
			location := mustLoadZone(t, fireCase.Timezone)
			from := mustParseTime(t, fireCase.From)
			until := mustParseTime(t, fireCase.Until)

			got := cron.NextFireTimes(schedule, location, from, until)

			if fireCase.ExpectCount == nil || len(got) != *fireCase.ExpectCount {
				t.Fatalf("expected count %v, got %d", fireCase.ExpectCount, len(got))
			}
			if cron.CountFireTimes(schedule, location, from, until) != len(got) {
				t.Error("expected CountFireTimes to equal the number of fire times")
			}
			for index, wantText := range fireCase.ExpectFireTimes {
				if !got[index].Equal(mustParseTime(t, wantText)) {
					t.Errorf("fire time %d: expected instant %s, got %s", index, wantText, got[index])
				}
				if gotText := got[index].In(location).Format(time.RFC3339); gotText != wantText {
					t.Errorf("fire time %d: expected offset text %s, got %s", index, wantText, gotText)
				}
			}
		})
	}
}

// T45 (edge case E39, spec E21: the consistency check rejects bad files and names the case)
func TestCronConformanceCheckRejectsBadFiles(t *testing.T) {
	testCases := []struct {
		name        string
		json        string
		wantMessage string
	}{
		{"missing schema version", `{"rules":{},"parse_cases":[],"fire_cases":[]}`, "schema_version"},
		{"schema version 2", `{"schema_version":2,"parse_cases":[],"fire_cases":[]}`, "schema_version"},
		{
			"count differs from the times", `{"schema_version":1,"fire_cases":[{"id":"bad-count","expression":"daily 09:00","timezone":"UTC",
			"from":"2026-01-01T00:00:00Z","until":"2026-01-02T00:00:00Z","expect_count":2,"expect_fire_times":["2026-01-01T09:00:00Z"]}]}`,
			"bad-count",
		},
		{
			"duplicate ids", `{"schema_version":1,"parse_cases":[{"id":"twin","expression":"* * * * *","expect_canonical":"* * * * *"},
			{"id":"twin","expression":"* * * * *","expect_canonical":"* * * * *"}]}`,
			"twin",
		},
		{
			"both expectations", `{"schema_version":1,"parse_cases":[{"id":"both","expression":"* * * * *","expect_canonical":"* * * * *",
			"expect_error":{"field":"minute","kind":"syntax"}}]}`,
			"both",
		},
		{"neither expectation", `{"schema_version":1,"parse_cases":[{"id":"neither","expression":"* * * * *"}]}`, "neither"},
		{
			"fire case without a count", `{"schema_version":1,"fire_cases":[{"id":"no-count","expression":"daily 09:00","timezone":"UTC",
			"from":"2026-01-01T00:00:00Z","until":"2026-01-02T00:00:00Z"}]}`,
			"no-count",
		},
		{
			"bad time", `{"schema_version":1,"fire_cases":[{"id":"bad-time","expression":"daily 09:00","timezone":"UTC",
			"from":"yesterday","until":"2026-01-02T00:00:00Z","expect_count":0}]}`,
			"bad-time",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			file, err := decodeConformanceFile([]byte(testCase.json))
			if err == nil {
				err = checkConformanceFile(file)
			}

			if err == nil {
				t.Fatal("expected the check to fail")
			}
			if !strings.Contains(err.Error(), testCase.wantMessage) {
				t.Errorf("expected the error to mention %q, got %v", testCase.wantMessage, err)
			}
		})
	}

	_, err := decodeConformanceFile([]byte(`{"schema_version":1,"surprise":true}`))
	if err == nil {
		t.Error("expected an unknown key to be rejected")
	}
}
