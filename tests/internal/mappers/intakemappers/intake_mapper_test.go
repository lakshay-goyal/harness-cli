package intakemappers_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	intakemappers "harness_cli/internal/mappers/intakemappers"

	"harness_cli/internal/dtos/intakedtos"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// intakeMapperTestIntent is a drafted intent with answered and assumed slots, a recipe and a regulated domain.
func intakeMapperTestIntent() *intakemodels.IntentContract {
	return &intakemodels.IntentContract{
		SchemaVersion:   intakemodels.CurrentIntentSchemaVersion,
		Goal:            "Post my content calendar to X three times a day",
		Autonomy:        intakemodels.AutonomyApproveEach,
		RegulatedDomain: sharedmodels.RegulatedDomainFinance,
		RecipeID:        "social/x-posting",
		Assumptions: []intakemodels.Assumption{
			{Slot: "autonomy", Value: "L1"},
			{Slot: "owner_timezone", Value: "UTC", Assumed: true},
			{Slot: "irreversible_actions", Value: "publish posts"},
			{Slot: "inputs", Value: "none", Assumed: true},
			{Slot: "accounts", Value: "my X account"},
		},
		SuccessCriteria: []intakemodels.SuccessCriterion{
			{ID: "SC1", Text: "At most 3 posts are published per day", Check: intakemodels.CriterionCheckDeterministic},
			{ID: "SC2", Text: "Each post matches the brand tone rubric", Check: intakemodels.CriterionCheckJudge, Rubric: "rubrics/tone.md"},
		},
	}
}

// T39 (R02, §4.8, E-48): answered and assumed slots are split in order; empty lists stay empty; fields are copied.
func TestToIntakeResultDTOSplitsAnsweredAndAssumedSlots(t *testing.T) {
	t.Run("full intent", func(t *testing.T) {
		resultDTO := intakemappers.ToIntakeResultDTO(intakeMapperTestIntent())

		if resultDTO.IntentPath != ".forge/intent.yaml" {
			t.Errorf("expected the fixed path .forge/intent.yaml, got %q", resultDTO.IntentPath)
		}
		if resultDTO.Goal != "Post my content calendar to X three times a day" || resultDTO.RecipeID != "social/x-posting" || resultDTO.Autonomy != "L1" {
			t.Errorf("unexpected goal, recipe or autonomy: %+v", resultDTO)
		}
		if resultDTO.RegulatedDomain != sharedmodels.RegulatedDomainFinance {
			t.Errorf("expected the regulated domain copied, got %q", resultDTO.RegulatedDomain)
		}
		if !reflect.DeepEqual(resultDTO.AnsweredSlots, []string{"autonomy", "irreversible_actions", "accounts"}) {
			t.Errorf("unexpected answered slots %v", resultDTO.AnsweredSlots)
		}
		if !reflect.DeepEqual(resultDTO.AssumedSlots, []string{"owner_timezone", "inputs"}) {
			t.Errorf("unexpected assumed slots %v", resultDTO.AssumedSlots)
		}
		expectedCriteria := []intakedtos.IntakeCriterionDTO{
			{ID: "SC1", Text: "At most 3 posts are published per day", Check: "deterministic"},
			{ID: "SC2", Text: "Each post matches the brand tone rubric", Check: "judge", Rubric: "rubrics/tone.md"},
		}
		if !reflect.DeepEqual(resultDTO.Criteria, expectedCriteria) {
			t.Errorf("expected criteria %+v, got %+v", expectedCriteria, resultDTO.Criteria)
		}
	})

	t.Run("empty lists", func(t *testing.T) {
		resultDTO := intakemappers.ToIntakeResultDTO(&intakemodels.IntentContract{Goal: "post to X"})

		if resultDTO.AnsweredSlots == nil || len(resultDTO.AnsweredSlots) != 0 {
			t.Errorf("expected an empty answered list, got %#v", resultDTO.AnsweredSlots)
		}
		if resultDTO.AssumedSlots == nil || len(resultDTO.AssumedSlots) != 0 {
			t.Errorf("expected an empty assumed list, got %#v", resultDTO.AssumedSlots)
		}
		if resultDTO.Criteria == nil || len(resultDTO.Criteria) != 0 {
			t.Errorf("expected an empty criteria list, got %#v", resultDTO.Criteria)
		}
		if resultDTO.RecipeID != "" || resultDTO.RegulatedDomain != "" {
			t.Errorf("expected no recipe and no regulated domain, got %+v", resultDTO)
		}
	})
}

// T40 (R28, E35, E-41): the signed time prints as UTC "2006-01-02 15:04 UTC"; no signature gives a zero DTO.
func TestToIntentSignedDTOFormatsTime(t *testing.T) {
	t.Run("signed in another zone", func(t *testing.T) {
		contentHash := strings.Repeat("9f", 32)
		intent := intakeMapperTestIntent()
		intent.Signature = &intakemodels.IntentSignature{
			SignedBy:    "user",
			SignedAt:    testutil.FixedTime.In(time.FixedZone("CET", 3600)),
			ContentHash: contentHash,
		}

		signedDTO := intakemappers.ToIntentSignedDTO(intent)

		expected := intakedtos.IntentSignedDTO{
			IntentPath:  ".forge/intent.yaml",
			SignedBy:    "user",
			SignedAt:    "2026-11-28 09:00 UTC",
			ContentHash: contentHash,
			Gate:        "intent_signed",
		}
		if signedDTO != expected {
			t.Errorf("expected %+v, got %+v", expected, signedDTO)
		}
	})

	t.Run("no signature", func(t *testing.T) {
		signedDTO := intakemappers.ToIntentSignedDTO(intakeMapperTestIntent())

		if signedDTO != (intakedtos.IntentSignedDTO{}) {
			t.Errorf("expected a zero DTO, got %+v", signedDTO)
		}
	})
}
