package monitormappers_test

import (
	"testing"
	"time"

	monitormappers "harness_cli/internal/mappers/monitormappers"

	"harness_cli/internal/models/monitormodels"
)

// northStarMapperRate returns a pointer to a rate value.
func northStarMapperRate(rate float64) *float64 { return &rate }

// northStarMapperResult builds a result with the counts and a matching rate.
func northStarMapperResult(kept int, eligible int) *monitormodels.NorthStarResult {
	result := &monitormodels.NorthStarResult{
		MeasuredAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC),
		KeepDays:   monitormodels.NorthStarKeepDays,
		Generated:  eligible,
		Eligible:   eligible,
		Kept:       kept,
		Workflows:  []monitormodels.NorthStarWorkflow{},
	}
	if eligible > 0 {
		result.Rate = northStarMapperRate(float64(kept) / float64(eligible))
	}
	return result
}

// T23 (R16, R17): the DTO has the rate text, RFC 3339 UTC times and every workflow with its checks and reasons.
func TestToNorthStarDTOFormatsRateAndTimes(t *testing.T) {
	deployedAt := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	eligibleAt := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	result := northStarMapperResult(1, 2)
	result.TooYoung = 1
	result.NotDeployed = 1
	result.Workflows = []monitormodels.NorthStarWorkflow{
		{Directory: "/work/x-poster", Name: "x-poster", Status: monitormodels.NorthStarStatusKept, DeployedAt: &deployedAt, AgeDays: 58,
			Checks:  []monitormodels.NorthStarCheck{{Name: monitormodels.NorthStarCheckVerified, Status: monitormodels.NorthStarCheckPass, Reason: "verdict pass"}},
			Reasons: []string{}},
		{Directory: "/work/fresh", Name: "fresh", Status: monitormodels.NorthStarStatusTooYoung, DeployedAt: &deployedAt, EligibleAt: &eligibleAt, Reasons: []string{"too young"}},
		{Directory: "/work/draft", Name: "draft", Status: monitormodels.NorthStarStatusNotDeployed, Reasons: []string{"no deployment"}},
	}

	statusDTO := monitormappers.ToNorthStarDTO(result)

	if statusDTO.MeasuredAt != "2026-11-28T09:00:00Z" {
		t.Errorf("expected measured_at in RFC 3339 UTC, got %q", statusDTO.MeasuredAt)
	}
	if statusDTO.RateText != "50% (1 of 2 eligible)" {
		t.Errorf("expected the rate text, got %q", statusDTO.RateText)
	}
	if statusDTO.Rate == nil || *statusDTO.Rate != 0.5 {
		t.Errorf("expected rate 0.5, got %v", statusDTO.Rate)
	}
	if statusDTO.KeepDays != 14 || statusDTO.Generated != 2 || statusDTO.Eligible != 2 || statusDTO.Kept != 1 || statusDTO.TooYoung != 1 || statusDTO.NotDeployed != 1 {
		t.Errorf("expected the counts to be copied, got %+v", statusDTO)
	}
	if len(statusDTO.Workflows) != 3 {
		t.Fatalf("expected three workflows, got %d", len(statusDTO.Workflows))
	}
	kept := statusDTO.Workflows[0]
	if kept.DeployedAt != "2026-10-01T08:00:00Z" || kept.AgeDays != 58 || kept.EligibleAt != "" {
		t.Errorf("expected the kept workflow times, got %+v", kept)
	}
	if len(kept.Checks) != 1 || kept.Checks[0].Name != "verified" || kept.Checks[0].Status != "pass" || kept.Checks[0].Reason != "verdict pass" {
		t.Errorf("expected the check to be copied, got %+v", kept.Checks)
	}
	if kept.Reasons == nil {
		t.Error("expected empty reasons to be an empty list, not nil (JSON must print [])")
	}
	if statusDTO.Workflows[1].EligibleAt != "2026-12-10T08:00:00Z" {
		t.Errorf("expected eligible_at, got %q", statusDTO.Workflows[1].EligibleAt)
	}
	if statusDTO.Workflows[2].DeployedAt != "" || len(statusDTO.Workflows[2].Reasons) != 1 {
		t.Errorf("expected no deployed_at and one reason for the draft, got %+v", statusDTO.Workflows[2])
	}
}

// T23 (R15, E29): with no eligible workflow the rate is nil and the text says so; the list of workflows is never nil.
func TestToNorthStarDTOWithNoRateSaysNoEligibleWorkflowsYet(t *testing.T) {
	result := northStarMapperResult(0, 0)
	result.Workflows = nil

	statusDTO := monitormappers.ToNorthStarDTO(result)

	if statusDTO.Rate != nil {
		t.Errorf("expected a nil rate, got %v", *statusDTO.Rate)
	}
	if statusDTO.RateText != "no eligible workflows yet" {
		t.Errorf("expected 'no eligible workflows yet', got %q", statusDTO.RateText)
	}
	if statusDTO.Workflows == nil {
		t.Error("expected an empty workflow list, not nil")
	}
}

// T37 (R15, E38): the percent is rounded to a whole number, halves round up.
func TestFormatNorthStarRateRoundsToWholePercent(t *testing.T) {
	testCases := []struct {
		name     string
		kept     int
		eligible int
		expected string
	}{
		{name: "one of three", kept: 1, eligible: 3, expected: "33% (1 of 3 eligible)"},
		{name: "two of three", kept: 2, eligible: 3, expected: "67% (2 of 3 eligible)"},
		{name: "one of eight is a half", kept: 1, eligible: 8, expected: "13% (1 of 8 eligible)"},
		{name: "none of two", kept: 0, eligible: 2, expected: "0% (0 of 2 eligible)"},
		{name: "three of three", kept: 3, eligible: 3, expected: "100% (3 of 3 eligible)"},
		{name: "no eligible", kept: 0, eligible: 0, expected: "no eligible workflows yet"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := northStarMapperResult(testCase.kept, testCase.eligible)

			text := monitormappers.FormatNorthStarRate(result)

			if text != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, text)
			}
		})
	}
}

// T38 (R17, E18): times given in another time zone are printed in UTC.
func TestToNorthStarDTOPrintsEveryTimeInUTC(t *testing.T) {
	zone := time.FixedZone("IST", 5*3600+1800)
	deployedAt := time.Date(2026, 10, 1, 13, 30, 0, 0, zone) // 08:00 UTC
	eligibleAt := time.Date(2026, 10, 15, 13, 30, 0, 0, zone)
	result := northStarMapperResult(0, 0)
	result.MeasuredAt = time.Date(2026, 11, 28, 14, 30, 0, 0, zone)
	result.Workflows = []monitormodels.NorthStarWorkflow{
		{Directory: "/work/zone", Name: "zone", Status: monitormodels.NorthStarStatusTooYoung, DeployedAt: &deployedAt, EligibleAt: &eligibleAt, Reasons: []string{}},
	}

	statusDTO := monitormappers.ToNorthStarDTO(result)

	if statusDTO.MeasuredAt != "2026-11-28T09:00:00Z" {
		t.Errorf("expected measured_at in UTC, got %q", statusDTO.MeasuredAt)
	}
	workflow := statusDTO.Workflows[0]
	if workflow.DeployedAt != "2026-10-01T08:00:00Z" || workflow.EligibleAt != "2026-10-15T08:00:00Z" {
		t.Errorf("expected UTC times, got deployed %q and eligible %q", workflow.DeployedAt, workflow.EligibleAt)
	}
}
