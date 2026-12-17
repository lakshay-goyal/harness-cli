package benchmappers_test

import (
	"reflect"
	"testing"

	benchmappers "harness_cli/internal/mappers/benchmappers"

	"harness_cli/internal/models/benchmodels"
)

// scorecardMapperRate builds a rate with its value, or a nil value for a zero denominator.
func scorecardMapperRate(numerator int, denominator int) benchmodels.ScorecardRate {
	if denominator == 0 {
		return benchmodels.ScorecardRate{Numerator: numerator, Denominator: denominator}
	}
	value := float64(numerator) / float64(denominator)
	return benchmodels.ScorecardRate{Numerator: numerator, Denominator: denominator, Value: &value}
}

// scorecardMapperScoredRow is a scored row with distinct numbers in every field, so a copy mistake shows.
func scorecardMapperScoredRow() benchmodels.ScorecardTask {
	return benchmodels.ScorecardTask{
		TaskID:                  "social-posting-x",
		Status:                  benchmodels.ScorecardTaskScored,
		HiddenRequirementRecall: scorecardMapperRate(2, 3),
		QuestionsAsked:          4,
		GapRecall:               scorecardMapperRate(1, 1),
		GapPrecision:            scorecardMapperRate(0, 0),
		CitationSupport:         scorecardMapperRate(9, 10),
		SpecValidity:            scorecardMapperRate(2, 3),
		Verified:                true,
		OracleChecks:            scorecardMapperRate(1, 2),
		OracleFailedCheckIDs:    []string{"O2"},
		OracleReason:            "the simulation layer did not pass (fail)",
		FalsePass:               true,
		CostUSD:                 1.42,
		WallSeconds:             90,
		WithinLatencyTarget:     true,
	}
}

// T18a (R19, §4.7, D17): the DTO counts scored and blocked rows, copies every field and turns wall seconds into minutes.
func TestToScorecardDTOCopiesRowsHeadlineAndCounts(t *testing.T) {
	blockedRow := benchmodels.ScorecardTask{TaskID: "invoicing-monthly", Status: benchmodels.ScorecardTaskInfraBlocked, BlockedReason: "no_project_state"}
	headline := &benchmodels.ScorecardHeadline{
		TasksScored:             1,
		HiddenRequirementRecall: scorecardMapperRate(3, 4),
		GapPrecision:            scorecardMapperRate(0, 0),
		TotalCostUSD:            2.4,
		MeanCostUSD:             1.2,
		MeanWallMinutes:         13.75,
		MaxWallMinutes:          16,
	}
	scorecard := &benchmodels.Scorecard{
		RunDirectory:      "runs/r1",
		CitationCheck:     benchmodels.ScorecardCitationCheckSkipped,
		Tasks:             []benchmodels.ScorecardTask{scorecardMapperScoredRow(), blockedRow},
		BlockedTaskIDs:    []string{"invoicing-monthly"},
		HeadlinePublished: true,
		Headline:          headline,
	}

	scorecardDTO := benchmappers.ToScorecardDTO(scorecard)

	if scorecardDTO.RunDirectory != "runs/r1" || scorecardDTO.CitationCheck != "skipped" || scorecardDTO.ScoredCount != 1 || scorecardDTO.BlockedCount != 1 {
		t.Errorf("unexpected header %+v", scorecardDTO)
	}
	if !scorecardDTO.HeadlinePublished || !reflect.DeepEqual(scorecardDTO.BlockedTaskIDs, []string{"invoicing-monthly"}) || len(scorecardDTO.Tasks) != 2 {
		t.Errorf("unexpected flags or rows %+v", scorecardDTO)
	}
	scoredDTO := scorecardDTO.Tasks[0]
	if scoredDTO.TaskID != "social-posting-x" || scoredDTO.Status != "scored" || scoredDTO.QuestionsAsked != 4 || !scoredDTO.Verified ||
		!scoredDTO.FalsePass || scoredDTO.OracleSuccess || !scoredDTO.WithinLatencyTarget || scoredDTO.CostUSD != 1.42 {
		t.Errorf("unexpected scored row %+v", scoredDTO)
	}
	if scoredDTO.Recall.Numerator != 2 || scoredDTO.Recall.Denominator != 3 || scoredDTO.Recall.Value == nil ||
		scoredDTO.Citations.Numerator != 9 || scoredDTO.OracleChecks.Denominator != 2 || scoredDTO.SpecValidity.Numerator != 2 || scoredDTO.GapRecall.Denominator != 1 {
		t.Errorf("unexpected rates %+v", scoredDTO)
	}
	if scoredDTO.GapPrecision.Value != nil {
		t.Errorf("a nil rate value must stay nil, got %v", *scoredDTO.GapPrecision.Value)
	}
	if !reflect.DeepEqual(scoredDTO.OracleFailedCheckIDs, []string{"O2"}) {
		t.Errorf("expected failed ids [O2], got %v", scoredDTO.OracleFailedCheckIDs)
	}
	if scoredDTO.OracleReason != "the simulation layer did not pass (fail)" {
		t.Errorf("expected the oracle reason, got %q", scoredDTO.OracleReason)
	}
	if scoredDTO.WallMinutes != 1.5 {
		t.Errorf("expected 90 seconds to be 1.5 minutes, got %v", scoredDTO.WallMinutes)
	}
	if scorecardDTO.Tasks[1].Status != "infra_blocked" || scorecardDTO.Tasks[1].BlockedReason != "no_project_state" {
		t.Errorf("unexpected blocked row %+v", scorecardDTO.Tasks[1])
	}
	if scorecardDTO.Headline == nil || scorecardDTO.Headline.HiddenRequirementRecall.Numerator != 3 || scorecardDTO.Headline.TotalCostUSD != 2.4 ||
		scorecardDTO.Headline.MeanWallMinutes != 13.75 || scorecardDTO.Headline.MaxWallMinutes != 16 || scorecardDTO.Headline.GapPrecision.Value != nil {
		t.Errorf("unexpected headline %+v", scorecardDTO.Headline)
	}
}

// T18a (R19, R15): a withheld headline stays nil in the DTO.
func TestToScorecardDTOKeepsAWithheldHeadlineNil(t *testing.T) {
	scorecard := &benchmodels.Scorecard{
		RunDirectory:   "runs/r1",
		CitationCheck:  benchmodels.ScorecardCitationCheckRun,
		Tasks:          []benchmodels.ScorecardTask{{TaskID: "a", Status: benchmodels.ScorecardTaskInfraBlocked, BlockedReason: "no_events"}},
		BlockedTaskIDs: []string{"a"},
	}

	scorecardDTO := benchmappers.ToScorecardDTO(scorecard)

	if scorecardDTO.Headline != nil || scorecardDTO.HeadlinePublished {
		t.Errorf("expected no headline, got %+v", scorecardDTO.Headline)
	}
	if scorecardDTO.ScoredCount != 0 || scorecardDTO.BlockedCount != 1 {
		t.Errorf("expected 0 scored and 1 blocked, got %d and %d", scorecardDTO.ScoredCount, scorecardDTO.BlockedCount)
	}
}
