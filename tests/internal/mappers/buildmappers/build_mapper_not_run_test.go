package buildmappers_test

import (
	"encoding/json"
	"testing"

	buildmappers "harness_cli/internal/mappers/buildmappers"

	"harness_cli/internal/models/buildmodels"
)

// buildResultWithExport decodes an export from JSON into a build result, so a model without the new field is a
// failed assertion below and not a compile error.
func buildResultWithExport(t *testing.T, exportJSON string) buildmodels.BuildResult {
	t.Helper()

	result := buildMapperResult()
	if err := json.Unmarshal([]byte(exportJSON), &result.Export); err != nil {
		t.Fatalf("could not decode the export: %v", err)
	}
	return result
}

// T7 (S01-107): a crewai export whose framework is not installed reaches the DTO as "built, not run"; a ready one does not.
func TestBuildDTOCarriesBuiltNotRunForAnExportWithoutItsFramework(t *testing.T) {
	testCases := []struct {
		name       string
		exportJSON string
		want       bool
	}{
		{name: "not run", exportJSON: `{"framework":"crewai","exported":true,"directory":"exports/crewai","files":31,"checked":true,"built_not_run":true}`, want: true},
		{name: "ready", exportJSON: `{"framework":"crewai","exported":true,"directory":"exports/crewai","files":31,"checked":true,"built_not_run":false}`, want: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := buildResultWithExport(t, testCase.exportJSON)

			encoded, err := json.Marshal(buildmappers.ToBuildDTO(result))

			if err != nil {
				t.Fatalf("could not encode the DTO: %v", err)
			}
			var fields struct {
				Export map[string]any `json:"export"`
			}
			if err := json.Unmarshal(encoded, &fields); err != nil {
				t.Fatalf("could not decode the DTO: %v", err)
			}
			if notRun, _ := fields.Export["built_not_run"].(bool); notRun != testCase.want {
				t.Errorf("export.built_not_run = %v in %s, want %v", fields.Export["built_not_run"], encoded, testCase.want)
			}
		})
	}
}

// F14: the reason can hold what a program printed, so its control characters never reach a terminal.
func TestBuildDTOCleansTheNotRunReason(t *testing.T) {
	result := buildMapperResult()
	result.Export = buildmodels.FrameworkExport{Framework: "crewai", BuiltNotRun: true, NotRunReason: "mcp says \x1b[2Jno"}

	if reason := buildmappers.ToBuildDTO(result).Export.NotRunReason; reason != "mcp says ?[2Jno" {
		t.Errorf("reason = %q, want it without the control character", reason)
	}
}
