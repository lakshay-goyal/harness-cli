package bench_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/benchmodels"
	bench "harness_cli/internal/services/bench"
)

// S10-064: bench has a measure for repeated and refused calls, passing only at zero, and a proof that is
// honestly not_run with the owner action while the live baseline is blocked.
func TestSlice28BenchRepeatedAndRefusedCallsMeasureAndNotRunProof(t *testing.T) {
	task := slice9Task("news-email", "typescript")
	input := slice9MeasureInput(&task)
	input.RepeatedCalls = 0
	input.RefusedCalls = 0
	input.ToolCallHygieneMeasured = true

	measures := bench.EvaluateMeasures(input)
	measure := slice9FindMeasure(t, measures, benchmodels.MeasureRepeatedRefusedCalls)
	if measure.Outcome != benchmodels.MeasureOutcomePassed || measure.Value != 0 {
		t.Errorf("expected repeated/refused measure passed at 0, got %+v", measure)
	}

	bad := input
	bad.RepeatedCalls = 1
	badMeasures := bench.EvaluateMeasures(bad)
	badMeasure := slice9FindMeasure(t, badMeasures, benchmodels.MeasureRepeatedRefusedCalls)
	if badMeasure.Outcome != benchmodels.MeasureOutcomeFailed {
		t.Errorf("expected repeated calls to fail the measure, got %+v", badMeasure)
	}
	bad.RefusedCalls = 1
	bad.RepeatedCalls = 0
	if got := slice9FindMeasure(t, bench.EvaluateMeasures(bad), benchmodels.MeasureRepeatedRefusedCalls); got.Outcome != benchmodels.MeasureOutcomeFailed {
		t.Errorf("expected refused calls to fail the measure, got %+v", got)
	}

	unmeasured := input
	unmeasured.ToolCallHygieneMeasured = false
	if got := slice9FindMeasure(t, bench.EvaluateMeasures(unmeasured), benchmodels.MeasureRepeatedRefusedCalls); got.Outcome != benchmodels.MeasureOutcomeNotMeasured || got.Reason == "" ||
		!strings.Contains(strings.ToLower(got.Reason), "not_run") || !strings.Contains(strings.ToLower(got.Reason), "owner") || !strings.Contains(strings.ToLower(got.Reason), "baseline") {
		t.Errorf("expected not_measured NOT_RUN with baseline/owner action, got %+v", got)
	}

	proof := bench.EvaluateRepeatedRefusedProof(bench.RepeatedRefusedProofInput{Measured: false})
	if proof.Status != bench.RepeatedRefusedProofNotRun || proof.Reason == "" || !strings.Contains(strings.ToLower(proof.Action), "owner") || !strings.Contains(strings.ToLower(proof.Action), "baseline") {
		t.Errorf("expected NOT_RUN proof with owner action naming the blocked baseline, got %+v", proof)
	}
	passed := bench.EvaluateRepeatedRefusedProof(bench.RepeatedRefusedProofInput{Measured: true, RepeatedCalls: 0, RefusedCalls: 0})
	if passed.Status != bench.RepeatedRefusedProofPassed {
		t.Errorf("expected passed proof, got %+v", passed)
	}
}
