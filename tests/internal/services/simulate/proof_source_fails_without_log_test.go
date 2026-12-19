package simulate_test

import (
	"context"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/simulate"
)

// stoppedRunRunner answers every scenario with one failed run that sent nothing and logged nothing.
type stoppedRunRunner struct{}

func (stoppedRunRunner) RunOnce(context.Context, simulate.ProofScenario) (simulate.ProofOutcome, error) {
	return simulate.ProofOutcome{Status: "failed", Framework: "n8n", FrameworkSteps: 5,
		Runs: []simulate.ProofRunOutcome{{Status: "failed", FailedNode: "fetch_ids"}}}, nil
}

// The trial run: a workflow with no failure-log step stops on a failed source, writes and sends nothing, and the
// failed run tells the person. That is the right handling, not "the failure was logged 0 times".
func TestSourceFailsPassesWhenAWorkflowWithoutAFailureLogStopsAndSendsNothing(t *testing.T) {
	scenarios := []simulate.ProofScenario{}
	for _, scenario := range simulate.ProofScenarios() {
		if scenario.RowID == verifymodels.ProofRowSourceFails {
			scenarios = append(scenarios, scenario)
		}
	}
	target := &sharedmodels.ProductTarget{Framework: "n8n"}
	noLog := &designmodels.WorkflowSpec{Target: target, Nodes: []designmodels.SpecNode{{ID: "fetch_ids", Kind: "action", Block: "http.read"}}}
	withLog := &designmodels.WorkflowSpec{Target: target, Nodes: []designmodels.SpecNode{{ID: "fetch_ids", Kind: "action", Block: "http.read"}, {ID: "log_failure", Kind: "action", Block: "log.write"}}}
	intent := &intakemodels.IntentContract{Target: target}

	sheet, err := simulate.RunProofScenarios(context.Background(), noLog, intent, "n8n", stoppedRunRunner{}, scenarios)
	logged, logErr := simulate.RunProofScenarios(context.Background(), withLog, intent, "n8n", stoppedRunRunner{}, scenarios)

	if err != nil || logErr != nil {
		t.Fatalf("RunProofScenarios: %v %v", err, logErr)
	}
	if row := proofRow(sheet, verifymodels.ProofRowSourceFails); row.Status != "passed" {
		t.Errorf("row = %+v, want passed without a failure-log step", row)
	}
	if row := proofRow(logged, verifymodels.ProofRowSourceFails); row.Status == "passed" {
		t.Errorf("row = %+v, want a workflow with a failure-log step still to log the failure once", row)
	}
}

// proofRow returns the sheet row with the id.
func proofRow(sheet *verifymodels.ProofSheet, rowID string) verifymodels.ProofRow {
	for _, row := range sheet.Rows {
		if row.ID == rowID {
			return row
		}
	}
	return verifymodels.ProofRow{}
}

// A workflow that sends nothing and has no approval step has nothing to refuse and nothing to approve: those rows
// pass instead of failing "the send was refused 0 times".
func TestRefusedSendAndApprovalRowsPassForAWorkflowThatSendsNothing(t *testing.T) {
	scenarios := []simulate.ProofScenario{}
	for _, scenario := range simulate.ProofScenarios() {
		if scenario.RowID == verifymodels.ProofRowOutputRefused || scenario.RowID == verifymodels.ProofRowApproval {
			scenarios = append(scenarios, scenario)
		}
	}
	target := &sharedmodels.ProductTarget{Framework: "n8n"}
	spec := &designmodels.WorkflowSpec{Target: target, Nodes: []designmodels.SpecNode{
		{ID: "fetch_ids", Kind: "action", Block: "http.read", Effects: "read"},
		{ID: "save", Kind: "action", Block: "file.write", Effects: "write"},
	}}

	sheet, err := simulate.RunProofScenarios(context.Background(), spec, &intakemodels.IntentContract{Target: target}, "n8n", stoppedRunRunner{}, scenarios)

	if err != nil {
		t.Fatalf("RunProofScenarios: %v", err)
	}
	for _, rowID := range []string{verifymodels.ProofRowOutputRefused, verifymodels.ProofRowApproval} {
		if row := proofRow(sheet, rowID); row.Status != "passed" {
			t.Errorf("row %s = %+v, want passed for a workflow that sends nothing", rowID, row)
		}
	}
}
