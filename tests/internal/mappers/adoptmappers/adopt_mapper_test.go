package adoptmappers_test

import (
	"encoding/json"
	"testing"

	adoptmappers "harness_cli/internal/mappers/adoptmappers"

	"harness_cli/internal/models/adoptmodels"
	"harness_cli/internal/models/intakemodels"
)

// Branch review B05: the adopt DTO keeps the --json keys and order, and empty lists print as [], never null.
func TestToAdoptOutcomeDTOKeepsTheJSONShape(t *testing.T) {
	testCases := []struct {
		name         string
		outcome      adoptmodels.AdoptOutcome
		expectedJSON string
	}{
		{
			name: "every field",
			outcome: adoptmodels.AdoptOutcome{
				SourcePath: "flows/lead.json", Kind: "n8n", SourceName: "Lead reply", SpecID: "lead-reply", NodeCount: 3, EdgeCount: 2,
				Assumptions:  []intakemodels.Assumption{{Slot: "spec.trigger", Value: "every day", Assumed: true}},
				NotImported:  []adoptmodels.AdoptFinding{{Part: `node "Format"`, Reason: "the code body is not imported"}},
				WrittenFiles: []string{"spec.yaml"}, VerifyVerdict: "pass", ReportPath: "reports/verify-2026-11-28T09-00.json",
			},
			expectedJSON: `{"source_path":"flows/lead.json","kind":"n8n","source_name":"Lead reply","spec_id":"lead-reply","node_count":3,` +
				`"edge_count":2,"assumptions":[{"slot":"spec.trigger","value":"every day","assumed":true}],` +
				`"not_imported":[{"part":"node \"Format\"","reason":"the code body is not imported"}],"written_files":["spec.yaml"],` +
				`"verify_verdict":"pass","report_path":"reports/verify-2026-11-28T09-00.json"}`,
		},
		{
			name:    "empty lists",
			outcome: adoptmodels.AdoptOutcome{SpecID: "lead-reply"},
			expectedJSON: `{"source_path":"","kind":"","source_name":"","spec_id":"lead-reply","node_count":0,"edge_count":0,` +
				`"assumptions":[],"not_imported":[],"written_files":[],"verify_verdict":"","report_path":""}`,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			outcomeDTO := adoptmappers.ToAdoptOutcomeDTO(testCase.outcome)

			encoded, err := json.Marshal(outcomeDTO)

			if err != nil {
				t.Fatal(err)
			}
			if string(encoded) != testCase.expectedJSON {
				t.Errorf("expected\n%s\ngot\n%s", testCase.expectedJSON, encoded)
			}
		})
	}
}
