package mappers

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/models"
	"harness_cli/internal/testutil"
)

// abResultMapperRate builds a rate with its value, or a nil value for a zero denominator.
func abResultMapperRate(numerator int, denominator int) models.ScorecardRate {
	if denominator == 0 {
		return models.ScorecardRate{Numerator: numerator, Denominator: denominator}
	}
	value := float64(numerator) / float64(denominator)
	return models.ScorecardRate{Numerator: numerator, Denominator: denominator, Value: &value}
}

// abResultMapperFullResult is a must-not-ship result with distinct values in every field, so a copy mistake shows.
func abResultMapperFullResult() *models.ABResult {
	baselineHeadline := models.ScorecardHeadline{
		TasksScored: 2, HiddenRequirementRecall: abResultMapperRate(3, 4), QuestionEfficiency: abResultMapperRate(3, 5),
		GapRecall: abResultMapperRate(1, 1), GapPrecision: abResultMapperRate(0, 0), CitationSupportRate: abResultMapperRate(9, 10),
		SpecValidityRate: abResultMapperRate(2, 3), VerifiedRate: abResultMapperRate(1, 2), OracleSuccessRate: abResultMapperRate(1, 2),
		FalsePassRate: abResultMapperRate(0, 1), TotalCostUSD: 0.6, MeanCostUSD: 0.3, MeanWallMinutes: 11.5, MaxWallMinutes: 16,
		LatencyTargetMetRate: abResultMapperRate(1, 1),
	}
	candidateHeadline := baselineHeadline
	candidateHeadline.VerifiedRate = abResultMapperRate(0, 2)
	return &models.ABResult{
		SchemaVersion: models.CurrentABResultSchemaVersion, RunID: "run-20261128T090000-a1b2c3",
		ResultPath: ".forge-bench/ab/run-20261128T090000-a1b2c3/ab_result.json",
		StartedAt:  testutil.FixedTime, FinishedAt: testutil.FixedTime.Add(90 * time.Second),
		Baseline:      models.ABArm{BinaryPath: "/opt/forge-0.9.0/forge", Version: "forge 0.9.0"},
		Candidate:     models.ABArm{BinaryPath: "/work/bin/forge", Version: "forge 0.10.0-dev"},
		TaskDirectory: "my tasks", Filter: "email", OutputDirectory: ".forge-bench", TaskTimeoutSeconds: 1800, Workers: 3,
		BaselineFirstCount: 1, CandidateFirstCount: 1,
		Pairs: []models.ABPair{
			{Index: 0, TaskID: "email-outreach", FirstArm: models.ABArmBaseline,
				Baseline:  models.ABArmRun{Order: 1, Status: "completed", BenchRunID: "run-b1", TaskFolder: ".forge-bench/runs/run-b1/email-outreach"},
				Candidate: models.ABArmRun{Order: 2, Status: "completed", BenchRunID: "run-c1", TaskFolder: ".forge-bench/runs/run-c1/email-outreach"}},
			{Index: 1, TaskID: "job-search", FirstArm: models.ABArmCandidate,
				Baseline:  models.ABArmRun{Order: 2, Status: "error_infra", InfraReason: "timeout", BenchRunID: "run-b2", TaskFolder: ".forge-bench/runs/run-b2/job-search"},
				Candidate: models.ABArmRun{Order: 1, Status: models.ABArmStatusNotRun}},
		},
		Verdict: models.ABVerdictMustNotShip,
		Reasons: []string{"verified_rate regressed: 0.5000 -> 0.0000"},
		Headline: &models.ABHeadline{
			Baseline: baselineHeadline, Candidate: candidateHeadline,
			Comparisons: []models.ABMetricComparison{
				{Name: "false_pass_rate", Direction: models.MetricDirectionLowerIsBetter, BaselineAvailable: true, CandidateAvailable: true, Status: models.ABComparisonUnchanged},
				{Name: "verified_rate", Direction: models.MetricDirectionHigherIsBetter, BaselineAvailable: true, BaselineValue: 0.5,
					CandidateAvailable: true, CandidateValue: 0, Status: models.ABComparisonRegressed, Reason: "verified_rate regressed: 0.5000 -> 0.0000"},
			},
		},
	}
}

// T25 (R20, N52): every field is copied (the DTO encodes to the same JSON as the model), and nil pairs and
// reasons become empty lists while a nil headline stays null.
func TestToABResultDTOCopiesFieldsAndEmptySlices(t *testing.T) {
	t.Run("every field copied", func(t *testing.T) {
		result := abResultMapperFullResult()

		resultDTO := ToABResultDTO(result)

		modelJSON, modelError := json.Marshal(result)
		dtoJSON, dtoError := json.Marshal(resultDTO)
		if modelError != nil || dtoError != nil {
			t.Fatalf("expected both to encode, got %v and %v", modelError, dtoError)
		}
		if string(dtoJSON) != string(modelJSON) {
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
		result.Verdict = models.ABVerdictNoHeadline

		resultDTO := ToABResultDTO(result)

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
		result.Ablation = models.AblationL1Only
		result.Verdict = models.ABVerdictAblated

		resultDTO := ToABResultDTO(result)

		if resultDTO.Ablation != "l1-only" || resultDTO.Verdict != "ablated" {
			t.Errorf("expected ablation l1-only and verdict ablated, got %q %q", resultDTO.Ablation, resultDTO.Verdict)
		}
		modelJSON, modelError := json.Marshal(result)
		dtoJSON, dtoError := json.Marshal(resultDTO)
		if modelError != nil || dtoError != nil {
			t.Fatalf("expected both to encode, got %v and %v", modelError, dtoError)
		}
		if string(dtoJSON) != string(modelJSON) {
			t.Errorf("expected the DTO JSON to equal the model JSON:\nwant %s\ngot  %s", modelJSON, dtoJSON)
		}
		candidateIndex := strings.Index(string(dtoJSON), `"candidate":`)
		ablationIndex := strings.Index(string(dtoJSON), `"ablation":"l1-only"`)
		taskDirectoryIndex := strings.Index(string(dtoJSON), `"task_directory":`)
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

		dtoJSON, err := json.Marshal(ToABResultDTO(result))

		if err != nil {
			t.Fatalf("expected the DTO to encode, got %v", err)
		}
		if strings.Contains(string(dtoJSON), `"ablation"`) {
			t.Errorf("expected no ablation key, got %s", dtoJSON)
		}
	})
}
