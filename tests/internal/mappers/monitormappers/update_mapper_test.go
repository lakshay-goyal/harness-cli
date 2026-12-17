package monitormappers_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	monitormappers "harness_cli/internal/mappers/monitormappers"

	"harness_cli/internal/models/monitormodels"
)

// Branch review B05: the update DTO keeps the --json keys and order of S63 D16, with the shadow run when one ran
// and null for a missing shadow run or list.
func TestToUpdateResultDTOKeepsTheJSONShape(t *testing.T) {
	differenceTime := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	testCases := []struct {
		name         string
		result       monitormodels.UpdateResult
		expectedJSON string
	}{
		{
			name: "with a shadow run",
			result: monitormodels.UpdateResult{
				UpdateID: "upd-1", Status: "canary", LiveVersion: "v1.0.0", CandidateVersion: "v1.1.0", Bump: "minor",
				ChangedNodeIDs: []string{"draft"}, ScopedNodeIDs: []string{"draft", "guard"}, ReportPath: "reports/verify-x.json",
				Shadow: &monitormodels.ShadowComparison{BaselineRunID: "b", CandidateRunID: "c", BaselineStatus: "pass", CandidateStatus: "pass",
					BaselineEffects: 2, CandidateEffects: 3, ExpectedDifferences: 1, UnexpectedDifferences: 0, Passed: true,
					Differences: []monitormodels.ShadowDifference{{At: differenceTime, NodeID: "post", Connector: "x", Operation: "create_post",
						BaselineCount: 1, CandidateCount: 2, Expected: true}}},
				CanaryRunsRequired: 3, GoodCanaryRuns: 1, Cause: "", Reasons: []string{"a"},
			},
			expectedJSON: `{"update_id":"upd-1","status":"canary","live_version":"v1.0.0","candidate_version":"v1.1.0","bump":"minor",` +
				`"changed_node_ids":["draft"],"scoped_node_ids":["draft","guard"],"report_path":"reports/verify-x.json",` +
				`"shadow":{"baseline_run_id":"b","candidate_run_id":"c","baseline_status":"pass","candidate_status":"pass",` +
				`"baseline_effects":2,"candidate_effects":3,"expected_differences":1,"unexpected_differences":0,` +
				`"differences":[{"at":"2026-11-28T09:00:00Z","node_id":"post","connector":"x","operation":"create_post",` +
				`"baseline_count":1,"candidate_count":2,"expected":true}],"passed":true},` +
				`"canary_runs_required":3,"good_canary_runs":1,"cause":"","reasons":["a"]}`,
		},
		{
			name:   "no shadow run and no lists",
			result: monitormodels.UpdateResult{UpdateID: "upd-2", Status: "aborted"},
			expectedJSON: `{"update_id":"upd-2","status":"aborted","live_version":"","candidate_version":"","bump":"",` +
				`"changed_node_ids":null,"scoped_node_ids":null,"report_path":"","shadow":null,"canary_runs_required":0,` +
				`"good_canary_runs":0,"cause":"","reasons":null}`,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			resultDTO := monitormappers.ToUpdateResultDTO(testCase.result)

			encoded, err := json.Marshal(resultDTO)

			if err != nil {
				t.Fatal(err)
			}
			if string(encoded) != testCase.expectedJSON {
				t.Errorf("expected\n%s\ngot\n%s", testCase.expectedJSON, encoded)
			}
		})
	}
}

// 012 slice 8, round 2: --json holds the line about corrected schema names, and no empty key without one.
func TestToUpdateResultDTOKeepsTheSchemaNote(t *testing.T) {
	for schemaNote, isShown := range map[string]bool{"": false, "Schema names corrected: digest is now Digest.": true} {
		jsonBytes, err := json.Marshal(monitormappers.ToUpdateResultDTO(monitormodels.UpdateResult{SchemaNote: schemaNote}))

		if err != nil || strings.Contains(string(jsonBytes), `"schema_note":"`+schemaNote+`"`) != isShown {
			t.Errorf("note %q: expected shown=%t, got %s and %v", schemaNote, isShown, jsonBytes, err)
		}
	}
}

// 012 slice 8 review 2, R02: --json holds the warnings, and no empty key without any.
func TestToUpdateResultDTOKeepsTheWarnings(t *testing.T) {
	withWarning, err := json.Marshal(monitormappers.ToUpdateResultDTO(monitormodels.UpdateResult{Warnings: []string{"lint warning L0-17: text"}}))
	without, otherErr := json.Marshal(monitormappers.ToUpdateResultDTO(monitormodels.UpdateResult{}))

	if err != nil || otherErr != nil || !strings.Contains(string(withWarning), `"warnings":["lint warning L0-17: text"]`) || strings.Contains(string(without), `"warnings"`) {
		t.Errorf("unexpected JSON %s and %s (%v, %v)", withWarning, without, err, otherErr)
	}
}
