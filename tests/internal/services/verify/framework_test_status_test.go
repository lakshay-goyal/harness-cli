package verify_test

import (
	"slices"
	"testing"

	"harness_cli/internal/mappers/verifymappers"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
)

// S01-009: since slice 22 the Agent SDK product is built and tested directly; the printed notes say so for both a
// full and a partial verify and never call it converted.
func TestTheVerifyResultTheUserReadsSaysTestedForDirectAgentSDK(t *testing.T) {
	for name, request := range map[string]requests.VerifyRequest{"full": {}, "partial": {NodeID: "fetch"}} {
		t.Run(name, func(t *testing.T) {
			fixture := newVerifyLadderServiceFixture(t)
			fixture.intent.Target = &sharedmodels.ProductTarget{Framework: "agent-sdk", Hosting: sharedmodels.HostingThisComputer}

			outcome, _ := fixture.run(t, request)

			if outcome.Report == nil {
				t.Fatal("verify saved no report")
			}
			notes := verifymappers.ToVerifyReportDTO(outcome.Report, outcome.ReportPath, outcome.HTMLReportPath, outcome.GateRecorded).Notes
			if !slices.Contains(notes, "tested folder: exports/agent-sdk (tested)") {
				t.Errorf("notes = %q, want the tested folder in the printed result", notes)
			}
			if slices.Contains(notes, "agent-sdk: converted, not tested") {
				t.Errorf("notes = %q; agent-sdk is tested directly", notes)
			}
		})
	}
}
