package verify_test

import (
	"slices"
	"testing"

	"harness_cli/internal/mappers/verifymappers"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
)

// S01-009: the notes that `forge verify` prints, not only the saved report, say that an export was converted and not
// tested. A partial run says it too, because its result is read in the same way.
func TestTheVerifyResultTheUserReadsSaysConvertedNotTested(t *testing.T) {
	for name, request := range map[string]requests.VerifyRequest{"full": {}, "partial": {NodeID: "fetch"}} {
		t.Run(name, func(t *testing.T) {
			fixture := newVerifyLadderServiceFixture(t)
			fixture.intent.Target = &sharedmodels.ProductTarget{Framework: "agent-sdk", Hosting: sharedmodels.HostingThisComputer}

			outcome, _ := fixture.run(t, request)

			if outcome.Report == nil {
				t.Fatal("verify saved no report")
			}
			notes := verifymappers.ToVerifyReportDTO(outcome.Report, outcome.ReportPath, outcome.HTMLReportPath, outcome.GateRecorded).Notes
			if !slices.Contains(notes, "agent-sdk: converted, not tested") {
				t.Errorf("notes = %q, want the text in the printed result", notes)
			}
		})
	}
}
