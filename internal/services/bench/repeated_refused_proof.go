package bench

// Outcomes of the S10-064 repeated/refused calls proof.
const (
	RepeatedRefusedProofPassed = "passed"
	RepeatedRefusedProofFailed = "failed"
	RepeatedRefusedProofNotRun = "not_run"
)

// RepeatedRefusedProofInput is the saved bench evidence for repeated and refused tool calls.
type RepeatedRefusedProofInput struct {
	Measured      bool
	RepeatedCalls int
	RefusedCalls  int
}

// RepeatedRefusedProof says whether the bench showed zero repeated and refused calls, or why it was not run.
type RepeatedRefusedProof struct {
	Status        string
	Reason        string
	Action        string
	RepeatedCalls int
	RefusedCalls  int
}

// EvaluateRepeatedRefusedProof checks S10-064: repeated and refused calls are 0 in the bench. Without recorded
// bench data while the S08 baseline is BLOCKED it is honestly not_run with one owner action.
func EvaluateRepeatedRefusedProof(input RepeatedRefusedProofInput) RepeatedRefusedProof {
	if !input.Measured {
		return RepeatedRefusedProof{
			Status: RepeatedRefusedProofNotRun,
			Reason: "no recorded bench data has the repeated/refused calls measure; the S08 ten-request baseline is BLOCKED",
			Action: "Owner action: fix the old-main baseline probe, run the ten-request baseline and scorecard, then confirm repeated and refused calls are 0.",
		}
	}
	proof := RepeatedRefusedProof{RepeatedCalls: input.RepeatedCalls, RefusedCalls: input.RefusedCalls}
	if input.RepeatedCalls == 0 && input.RefusedCalls == 0 {
		proof.Status = RepeatedRefusedProofPassed
		return proof
	}
	proof.Status = RepeatedRefusedProofFailed
	proof.Reason = "repeated and refused calls must be 0"
	return proof
}
