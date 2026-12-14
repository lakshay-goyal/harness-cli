package monitorcommands_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	monitorcommands "harness_cli/internal/cli/monitorcommands"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/deploymodels"
)

// deployCommandRunLog is a log with one index row, run.json, one span and a short output.
func deployCommandRunLog() *deploymodels.RunLog {
	return &deploymodels.RunLog{
		RunID: deployCommandRunID,
		Entries: []deploymodels.RunIndexEntry{{RunID: deployCommandRunID, Status: deploymodels.RunStatusSucceeded, Trigger: deploymodels.RunTriggerSchedule, Canary: true,
			StartedAt: time.Date(2026, 11, 30, 12, 0, 2, 0, time.UTC)}},
		Record: &deploymodels.RuntimeRunRecord{RunID: deployCommandRunID, Version: "1.0.0", SpecHash: "9f2c0e1a", Mode: "live", Status: "succeeded"},
		Spans:  []deploymodels.TraceSpan{{NodeID: "draft", Status: "ok", LatencyMS: 1840, CostUSD: 0.0123, Output: json.RawMessage(`{"text":"hi"}`)}},
		Output: "=== schedule attempt at 2026-11-30T12:00:02Z (exit 0) ===\nposted\n",
	}
}

// T46 (R33, R36, §4.8; finder E43): forge logs needs exactly one run id (0 or 2 → exit 2), prints the index rows, a
// `Version: … Spec: …` line, one row per span (`draft ok 1840ms $0.0123`), then `--- output ---` and the log; --json
// prints one object whose spans carry their output.
func TestLogsCommandNeedsOneRunIDAndPrintsLog(t *testing.T) {
	for _, arguments := range [][]string{{}, {deployCommandRunID, "run-20261130T120002-ffffff"}} {
		runQueryService := &deployCommandFakeRunQueryService{runLog: deployCommandRunLog()}

		result := clitest.RunCommand(t, monitorcommands.NewLogsCommand(runQueryService), "", arguments...)

		if result.ExitCode != sharederrors.ExitCodeInvalidInput || len(runQueryService.loggedRunIDs) != 0 {
			t.Errorf("%d arguments: expected exit 2 before the service, got %d", len(arguments), result.ExitCode)
		}
	}

	t.Run("text", func(t *testing.T) {
		runQueryService := &deployCommandFakeRunQueryService{runLog: deployCommandRunLog()}

		result := clitest.RunCommand(t, monitorcommands.NewLogsCommand(runQueryService), "", deployCommandRunID)

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got %d (%q)", result.ExitCode, result.Stderr)
		}
		if !reflect.DeepEqual(runQueryService.loggedRunIDs, []string{deployCommandRunID}) {
			t.Errorf("expected the run id passed on, got %v", runQueryService.loggedRunIDs)
		}
		lines := deployCommandNormalisedLines(result.Stdout)
		deployCommandRequireLineOrder(t, lines, []string{
			deployCommandRunID + " succeeded schedule canary 2026-11-30T12:00:02Z",
			"Version: 1.0.0 Spec: 9f2c0e1a",
			"draft ok 1840ms $0.0123",
			"--- output ---",
			"=== schedule attempt at 2026-11-30T12:00:02Z (exit 0) ===",
			"posted",
		})
	})

	t.Run("json", func(t *testing.T) {
		runQueryService := &deployCommandFakeRunQueryService{runLog: deployCommandRunLog()}

		result := clitest.RunCommand(t, monitorcommands.NewLogsCommand(runQueryService), "", deployCommandRunID, "--json")

		object := deployCommandRequireOneJSONObject(t, result.Stdout)
		var spans []struct {
			NodeID string          `json:"node_id"`
			Output json.RawMessage `json:"output"`
		}
		if err := json.Unmarshal(object["spans"], &spans); err != nil || len(spans) != 1 || spans[0].NodeID != "draft" {
			t.Fatalf("expected one span in --json, got %s (%v)", object["spans"], err)
		}
		if strings.Join(strings.Fields(string(spans[0].Output)), "") != `{"text":"hi"}` {
			t.Errorf("expected the span output in --json, got %s", spans[0].Output)
		}
	})

	t.Run("unknown run", func(t *testing.T) {
		runQueryService := &deployCommandFakeRunQueryService{err: deployerrors.NewErrRunNotFound(deployCommandRunID)}

		result := clitest.RunCommand(t, monitorcommands.NewLogsCommand(runQueryService), "", deployCommandRunID)

		if result.ExitCode != sharederrors.ExitCodeNotFound || result.Stdout != "" {
			t.Errorf("expected exit 3 and no stdout, got %d and %q", result.ExitCode, result.Stdout)
		}
	})
}

// deployCommandRequireLineOrder fails the test unless every expected line appears, in this order.
func deployCommandRequireLineOrder(t *testing.T, lines []string, expected []string) {
	t.Helper()

	nextLine := 0
	for _, expectedLine := range expected {
		found := false
		for nextLine < len(lines) {
			nextLine++
			if lines[nextLine-1] == expectedLine {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected line %q (in order) in\n%s", expectedLine, strings.Join(lines, "\n"))
			return
		}
	}
}
