package benchmappers_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	benchmappers "harness_cli/internal/mappers/benchmappers"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/testutil"
)

// abResultMapperRate builds a rate with its value, or a nil value for a zero denominator.
func abResultMapperRate(numerator int, denominator int) benchmodels.ScorecardRate {
	if denominator == 0 {
		return benchmodels.ScorecardRate{Numerator: numerator, Denominator: denominator}
	}
	value := float64(numerator) / float64(denominator)
	return benchmodels.ScorecardRate{Numerator: numerator, Denominator: denominator, Value: &value}
}

// abResultMapperFullResult is a must-not-ship result with distinct values in every field, so a copy mistake shows.
func abResultMapperFullResult() *benchmodels.ABResult {
	baselineHeadline := benchmodels.ScorecardHeadline{
		TasksScored: 2, HiddenRequirementRecall: abResultMapperRate(3, 4), QuestionEfficiency: abResultMapperRate(3, 5),
		GapRecall: abResultMapperRate(1, 1), GapPrecision: abResultMapperRate(0, 0), CitationSupportRate: abResultMapperRate(9, 10),
		SpecValidityRate: abResultMapperRate(2, 3), VerifiedRate: abResultMapperRate(1, 2), OracleSuccessRate: abResultMapperRate(1, 2),
		FalsePassRate: abResultMapperRate(0, 1), TotalCostUSD: 0.6, MeanCostUSD: 0.3, MeanWallMinutes: 11.5, MaxWallMinutes: 16,
		LatencyTargetMetRate: abResultMapperRate(1, 1),
	}
	candidateHeadline := baselineHeadline
	candidateHeadline.VerifiedRate = abResultMapperRate(0, 2)
	return &benchmodels.ABResult{
		SchemaVersion: benchmodels.CurrentABResultSchemaVersion, RunID: "run-20261128T090000-a1b2c3",
		ResultPath: ".forge-bench/ab/run-20261128T090000-a1b2c3/ab_result.json",
		StartedAt:  testutil.FixedTime, FinishedAt: testutil.FixedTime.Add(90 * time.Second),
		Baseline:      benchmodels.ABArm{BinaryPath: "/opt/forge-0.9.0/forge", Version: "forge 0.9.0"},
		Candidate:     benchmodels.ABArm{BinaryPath: "/work/bin/forge", Version: "forge 0.10.0-dev"},
		TaskDirectory: "my tasks", Filter: "email", OutputDirectory: ".forge-bench", TaskTimeoutSeconds: 1800, Workers: 3,
		BaselineFirstCount: 1, CandidateFirstCount: 1,
		Pairs: []benchmodels.ABPair{
			{Index: 0, TaskID: "email-outreach", FirstArm: benchmodels.ABArmBaseline,
				Baseline:  benchmodels.ABArmRun{Order: 1, Status: "completed", BenchRunID: "run-b1", TaskFolder: ".forge-bench/runs/run-b1/email-outreach"},
				Candidate: benchmodels.ABArmRun{Order: 2, Status: "completed", BenchRunID: "run-c1", TaskFolder: ".forge-bench/runs/run-c1/email-outreach"}},
			{Index: 1, TaskID: "job-search", FirstArm: benchmodels.ABArmCandidate,
				Baseline:  benchmodels.ABArmRun{Order: 2, Status: "error_infra", InfraReason: "timeout", BenchRunID: "run-b2", TaskFolder: ".forge-bench/runs/run-b2/job-search"},
				Candidate: benchmodels.ABArmRun{Order: 1, Status: benchmodels.ABArmStatusNotRun}},
		},
		Verdict: benchmodels.ABVerdictMustNotShip,
		Reasons: []string{"verified_rate regressed: 0.5000 -> 0.0000"},
		Headline: &benchmodels.ABHeadline{
			Baseline: baselineHeadline, Candidate: candidateHeadline,
			Comparisons: []benchmodels.ABMetricComparison{
				{Name: "false_pass_rate", Direction: benchmodels.MetricDirectionLowerIsBetter, BaselineAvailable: true, CandidateAvailable: true, Status: benchmodels.ABComparisonUnchanged},
				{Name: "verified_rate", Direction: benchmodels.MetricDirectionHigherIsBetter, BaselineAvailable: true, BaselineValue: 0.5,
					CandidateAvailable: true, CandidateValue: 0, Status: benchmodels.ABComparisonRegressed, Reason: "verified_rate regressed: 0.5000 -> 0.0000"},
			},
		},
	}
}

// T25 (R20, N52): every field is copied (the DTO encodes to the same JSON as the model), and nil pairs and
// reasons become empty lists while a nil headline stays null.
func TestToABResultDTOCopiesFieldsAndEmptySlices(t *testing.T) {
	t.Run("every field copied", func(t *testing.T) {
		result := abResultMapperFullResult()

		resultDTO := benchmappers.ToABResultDTO(result)

		modelJSON, modelError := json.Marshal(result)
		dtoJSON, dtoError := json.Marshal(resultDTO)
		if modelError != nil || dtoError != nil {
			t.Fatalf("expected both to encode, got %v and %v", modelError, dtoError)
		}
		if !bytes.Equal(dtoJSON, modelJSON) {
			t.Errorf("expected the DTO JSON to equal the model JSON:\nwant %s\ngot  %s", modelJSON, dtoJSON)
		}
		if resultDTO.RunID != result.RunID || resultDTO.Verdict != result.Verdict || len(resultDTO.Pairs) != 2 {
			t.Errorf("expected run id, verdict and two pairs copied, got %+v", resultDTO)
		}
	})
	t.Run("nil lists become empty and a nil headline stays null", func(t *testing.T) {
		result := abResultMapperFullResult()
		result.Pairs = nil
		result.Reasons = nil
		result.Headline = nil
		result.Verdict = benchmodels.ABVerdictNoHeadline

		resultDTO := benchmappers.ToABResultDTO(result)

		if resultDTO.Pairs == nil || len(resultDTO.Pairs) != 0 || resultDTO.Reasons == nil || len(resultDTO.Reasons) != 0 {
			t.Errorf("expected empty, non-nil pairs and reasons, got %#v and %#v", resultDTO.Pairs, resultDTO.Reasons)
		}
		dtoJSON, err := json.Marshal(resultDTO)
		if err != nil {
			t.Fatalf("expected the DTO to encode, got %v", err)
		}
		for _, expectedText := range []string{`"pairs":[]`, `"reasons":[]`, `"headline":null`} {
			if !strings.Contains(string(dtoJSON), expectedText) {
				t.Errorf("expected %s in %s", expectedText, dtoJSON)
			}
		}
	})
}

// T35 (S75 R28, R33, D10, E03, E17; finder E15): the DTO copies the ablation and the "ablated" verdict, encodes
// to the same JSON as the model, puts "ablation" right after "candidate", and a result without an ablation has no
// "ablation" key at all.
func TestToABResultDTOCopiesTheAblation(t *testing.T) {
	t.Run("ablated result", func(t *testing.T) {
		result := abResultMapperFullResult()
		result.Ablation = benchmodels.AblationL1Only
		result.Verdict = benchmodels.ABVerdictAblated

		resultDTO := benchmappers.ToABResultDTO(result)

		if resultDTO.Ablation != "l1-only" || resultDTO.Verdict != "ablated" {
			t.Errorf("expected ablation l1-only and verdict ablated, got %q %q", resultDTO.Ablation, resultDTO.Verdict)
		}
		modelJSON, modelError := json.Marshal(result)
		dtoJSON, dtoError := json.Marshal(resultDTO)
		if modelError != nil || dtoError != nil {
			t.Fatalf("expected both to encode, got %v and %v", modelError, dtoError)
		}
		if !bytes.Equal(dtoJSON, modelJSON) {
			t.Errorf("expected the DTO JSON to equal the model JSON:\nwant %s\ngot  %s", modelJSON, dtoJSON)
		}
		candidateIndex := bytes.Index(dtoJSON, []byte(`"candidate":`))
		ablationIndex := bytes.Index(dtoJSON, []byte(`"ablation":"l1-only"`))
		taskDirectoryIndex := bytes.Index(dtoJSON, []byte(`"task_directory":`))
		if candidateIndex < 0 || ablationIndex < candidateIndex || taskDirectoryIndex < ablationIndex {
			t.Errorf("expected \"ablation\" right after \"candidate\", got %s", dtoJSON)
		}
		if !strings.Contains(string(dtoJSON), `"verdict":"ablated"`) {
			t.Errorf("expected the verdict ablated in %s", dtoJSON)
		}
	})

	t.Run("blank ablation leaves no key (E03)", func(t *testing.T) {
		result := abResultMapperFullResult()
		result.Ablation = ""

		dtoJSON, err := json.Marshal(benchmappers.ToABResultDTO(result))

		if err != nil {
			t.Fatalf("expected the DTO to encode, got %v", err)
		}
		if strings.Contains(string(dtoJSON), `"ablation"`) {
			t.Errorf("expected no ablation key, got %s", dtoJSON)
		}
	})
}
