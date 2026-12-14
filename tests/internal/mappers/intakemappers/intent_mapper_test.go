package intakemappers_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	intakemappers "harness_cli/internal/mappers/intakemappers"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// mapperTestContentHash stands in for a real content hash.
var mapperTestContentHash = strings.Repeat("ab", 32)

// newIntentDescriptionForMapperTest wraps a contract the way DescribeIntent does.
func newIntentDescriptionForMapperTest(intent *intakemodels.IntentContract) intakemodels.IntentDescription {
	return intakemodels.IntentDescription{Intent: intent, Location: "memory:///intent.yaml", ContentHash: mapperTestContentHash}
}

// T24 (R26, E23, E24): control characters become "?" in every printed value, unicode stays,
// and nil lists become empty lists.
func TestToIntentDTOReplacesControlCharacters(t *testing.T) {
	t.Run("control characters", func(t *testing.T) {
		intent := testutil.NewJobSearchIntent()
		intent.Goal = "\x1b[31mred goal"
		intent.Constraints[0] = "line one\nline two"
		intent.SuccessCriteria[2].Text = "cite\tspecifics\x07"
		intent.SuccessCriteria[2].Rubric = "rubric/\x1bcover.md"
		intent.Trigger.Every = "weekday\r08:00"

		intentDTO := intakemappers.ToIntentDTO(newIntentDescriptionForMapperTest(intent))

		if intentDTO.Goal != "?[31mred goal" {
			t.Errorf("expected the goal %q, got %q", "?[31mred goal", intentDTO.Goal)
		}
		if intentDTO.Constraints[0] != "line one?line two" {
			t.Errorf("expected the constraint %q, got %q", "line one?line two", intentDTO.Constraints[0])
		}
		if intentDTO.SuccessCriteria[2].Text != "cite?specifics?" || intentDTO.SuccessCriteria[2].Rubric != "rubric/?cover.md" {
			t.Errorf("expected cleaned criterion text and rubric, got %+v", intentDTO.SuccessCriteria[2])
		}
		if intentDTO.TriggerEvery != "weekday?08:00" {
			t.Errorf("expected the trigger %q, got %q", "weekday?08:00", intentDTO.TriggerEvery)
		}
		encodedDTO, err := json.Marshal(intentDTO)
		if err != nil {
			t.Fatalf("expected the DTO to encode, got %v", err)
		}
		if strings.Contains(string(encodedDTO), `\u001b`) || !strings.Contains(string(encodedDTO), "?[31mred goal") {
			t.Errorf("expected the JSON to hold \"?[31m\" and no escape character, got %s", encodedDTO)
		}
	})

	t.Run("every text field from intent.yaml", func(t *testing.T) {
		intent := testutil.NewJobSearchIntent()
		intent.OwnerTimezone = "Europe/\x1bBerlin"
		intent.Trigger.Type = "schedule\x1b"
		intent.Trigger.Cron = "0 8 * * \x1b1"
		intent.Autonomy = "L1\x1b"
		intent.Inputs[0].Name = "resume\x1b"
		intent.Outputs[1].Name = "drafts\x1b"
		intent.Constraints[2] = "only\x1b sources"
		intent.SuccessCriteria[1].ID = "SC2\x1b"
		intent.SuccessCriteria[1].Check = "deterministic\x1b"
		intent.SuccessCriteria[2].Rubric = "rubric/\x1bcover.md"
		intent.Signature = &intakemodels.IntentSignature{SignedBy: "\x1b[2Juser", SignedAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)}

		intentDTO := intakemappers.ToIntentDTO(newIntentDescriptionForMapperTest(intent))

		printedTexts := map[string]string{
			"owner_timezone": intentDTO.OwnerTimezone, "trigger_type": intentDTO.TriggerType, "trigger_cron": intentDTO.TriggerCron,
			"autonomy": intentDTO.Autonomy, "input name": intentDTO.Inputs[0], "output name": intentDTO.Outputs[1],
			"constraint": intentDTO.Constraints[2], "criterion id": intentDTO.SuccessCriteria[1].ID,
			"criterion check": intentDTO.SuccessCriteria[1].Check, "criterion rubric": intentDTO.SuccessCriteria[2].Rubric,
			"signed_by": intentDTO.SignedBy,
		}
		for fieldName, printedText := range printedTexts {
			if strings.Contains(printedText, "\x1b") || !strings.Contains(printedText, "?") {
				t.Errorf("expected the %s to have the escape character replaced by ?, got %q", fieldName, printedText)
			}
		}
	})

	t.Run("unicode is printed unchanged", func(t *testing.T) {
		intent := testutil.NewJobSearchIntent()
		intent.Goal = "Bewerbungen für Köln ✓"

		intentDTO := intakemappers.ToIntentDTO(newIntentDescriptionForMapperTest(intent))

		if intentDTO.Goal != "Bewerbungen für Köln ✓" {
			t.Errorf("expected the unicode goal unchanged, got %q", intentDTO.Goal)
		}
		if intentDTO.SuccessCriteria[0].Text != "≥80% of surfaced jobs match all hard preferences" {
			t.Errorf("expected the unicode criterion unchanged, got %q", intentDTO.SuccessCriteria[0].Text)
		}
	})

	t.Run("fields and names", func(t *testing.T) {
		intentDTO := intakemappers.ToIntentDTO(newIntentDescriptionForMapperTest(testutil.NewJobSearchIntent()))

		if intentDTO.Location != "memory:///intent.yaml" || intentDTO.ContentHash != mapperTestContentHash {
			t.Errorf("expected the location and hash to be copied, got %q and %q", intentDTO.Location, intentDTO.ContentHash)
		}
		if strings.Join(intentDTO.Inputs, ",") != "resume,preferences" || strings.Join(intentDTO.Outputs, ",") != "tracker,drafts" {
			t.Errorf("expected source names only, got inputs %v and outputs %v", intentDTO.Inputs, intentDTO.Outputs)
		}
		if intentDTO.TriggerType != "schedule" || intentDTO.Autonomy != "L1" || intentDTO.BudgetUSDPerMonth != 15 {
			t.Errorf("unexpected trigger, autonomy or budget: %+v", intentDTO)
		}
		if intentDTO.Signed || intentDTO.SignedAt != "" || intentDTO.SignedBy != "" {
			t.Errorf("expected an unsigned DTO, got signed=%v by %q at %q", intentDTO.Signed, intentDTO.SignedBy, intentDTO.SignedAt)
		}
	})

	t.Run("nil lists become empty lists", func(t *testing.T) {
		intent := testutil.NewJobSearchIntent()
		intent.Inputs = nil
		intent.Outputs = nil
		intent.Constraints = nil
		intent.SuccessCriteria = nil

		intentDTO := intakemappers.ToIntentDTO(newIntentDescriptionForMapperTest(intent))

		encodedDTO, err := json.Marshal(intentDTO)
		if err != nil {
			t.Fatalf("expected the DTO to encode, got %v", err)
		}
		for _, expectedPart := range []string{`"inputs":[]`, `"outputs":[]`, `"constraints":[]`, `"success_criteria":[]`} {
			if !strings.Contains(string(encodedDTO), expectedPart) {
				t.Errorf("expected %s in the JSON, got %s", expectedPart, encodedDTO)
			}
		}
	})

	t.Run("validation problems", func(t *testing.T) {
		problems := []sharedmodels.ValidationProblem{{Path: "autonomy", Message: "L3 is not allowed (\"pay\x1b[31m\ninvoice\")"}}

		problemDTOs := intakemappers.ToValidationProblemDTOs(problems)
		emptyProblemDTOs := intakemappers.ToValidationProblemDTOs(nil)

		if len(problemDTOs) != 1 || problemDTOs[0].Path != "autonomy" || problemDTOs[0].Message != "L3 is not allowed (\"pay?[31m?invoice\")" {
			t.Errorf("expected one cleaned problem, got %+v", problemDTOs)
		}
		if emptyProblemDTOs == nil || len(emptyProblemDTOs) != 0 {
			t.Errorf("expected an empty non-nil list, got %#v", emptyProblemDTOs)
		}
	})
}

// T36 (R22, R23, finder E31): a signature made in another zone is printed in RFC 3339 UTC.
func TestToIntentDTOPrintsSignedAtInUTC(t *testing.T) {
	indiaZone := time.FixedZone("IST", 5*60*60+30*60)
	intent := testutil.NewJobSearchIntent()
	intent.Signature = &intakemodels.IntentSignature{
		SignedBy:    "user",
		SignedAt:    time.Date(2026, 11, 28, 9, 0, 0, 0, indiaZone),
		ContentHash: mapperTestContentHash,
	}
	description := newIntentDescriptionForMapperTest(intent)
	description.SignatureMatches = true

	intentDTO := intakemappers.ToIntentDTO(description)

	if intentDTO.SignedAt != "2026-11-28T03:30:00Z" {
		t.Errorf("expected signed_at 2026-11-28T03:30:00Z, got %q", intentDTO.SignedAt)
	}
	if !intentDTO.Signed || intentDTO.SignedBy != "user" || !intentDTO.SignatureMatches {
		t.Errorf("expected signed by user with a matching signature, got %+v", intentDTO)
	}
}
