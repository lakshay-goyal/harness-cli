package sharedmappers_test

import (
	"encoding/json"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// 013 HE-5: the whole JSON of one `forge -p --json` run. Scripts read these names, so the test spells them out.
func TestToPrintSessionDTOHasTheNamesScriptsRead(t *testing.T) {
	state := &sharedmodels.ProjectState{BuildCostUSD: 1.5, UnknownCostTokens: 40, Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
		sharedmodels.PhaseIntake: {Status: sharedmodels.PhaseStatusPassed},
		sharedmodels.PhaseBuild:  {Status: sharedmodels.PhaseStatusBlocked, BlockedReason: "a step failed"},
	}}
	state.CostIsEstimate = true

	sessionDTO := sharedmappers.ToPrintSessionDTO(sharedmappers.PrintSessionParts{
		ExitCode: sharederrors.ExitCodeCheckFailed, Answer: "The build failed.", Question: "Go on?", ReportPath: ".forge/reports/verify-1.json",
		Usage: types.SessionUsage{CostUSD: 0.25, UnknownCostTokens: 7, HasUnknownCost: true}, State: state,
	})

	encoded, err := json.Marshal(sessionDTO)
	if err != nil {
		t.Fatal(err)
	}
	expected := `{"status":"failed","exit_code":6,"answer":"The build failed.","question":"Go on?","phases":[` +
		`{"phase":"intake","status":"passed","blocked_reason":""},{"phase":"research","status":"pending","blocked_reason":""},` +
		`{"phase":"design","status":"pending","blocked_reason":""},{"phase":"build","status":"blocked","blocked_reason":"a step failed"},` +
		`{"phase":"verify","status":"pending","blocked_reason":""},{"phase":"simulate","status":"pending","blocked_reason":""},` +
		`{"phase":"deploy","status":"pending","blocked_reason":""},{"phase":"monitor","status":"pending","blocked_reason":""}],` +
		`"cost":{"chat":{"known_usd":0.25,"unknown_cost_tokens":7,"has_unknown_cost":true,"is_estimate":false},` +
		`"project":{"known_usd":1.5,"unknown_cost_tokens":40,"has_unknown_cost":false,"is_estimate":true}},` +
		`"report_path":".forge/reports/verify-1.json"}`
	if string(encoded) != expected {
		t.Errorf("JSON = %s\nwant   %s", encoded, expected)
	}
}

// 013 HE-5: the status follows the exit code, and a folder without a project has an empty list of phases, not null.
func TestToPrintSessionDTOStatusFollowsTheExitCode(t *testing.T) {
	expectedStatuses := map[int]string{
		sharederrors.ExitCodeSuccess: "done", sharederrors.ExitCodeBlocked: "needs_person",
		sharederrors.ExitCodeDependencyUnavailable: "failed", sharederrors.ExitCodeCancelled: "failed",
	}
	for exitCode, expectedStatus := range expectedStatuses {
		sessionDTO := sharedmappers.ToPrintSessionDTO(sharedmappers.PrintSessionParts{ExitCode: exitCode})

		if sessionDTO.Status != expectedStatus || sessionDTO.ExitCode != exitCode || sessionDTO.Phases == nil {
			t.Errorf("exit code %d gives %+v, want status %s and a list of phases", exitCode, sessionDTO, expectedStatus)
		}
	}
}
