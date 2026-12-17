package intake

import (
	"strconv"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
)

// The intent fields a slot may point at (the field table of the spec).
const (
	intentFieldNone          = ""
	intentFieldGoal          = "goal"
	intentFieldOwnerTimezone = "owner_timezone"
	intentFieldTriggerType   = "trigger.type"
	intentFieldTriggerEvery  = "trigger.every"
	intentFieldTriggerCron   = "trigger.cron"
	intentFieldAutonomy      = "autonomy"
	intentFieldCanaryRuns    = "canary_runs"
	intentFieldConstraints   = "constraints"
)

// slotConstraintSeparator joins the constraints into one text value.
const slotConstraintSeparator = "; "

// knownIntentFields lists every intent field a slot may point at.
var knownIntentFields = []string{
	intentFieldNone, intentFieldGoal, intentFieldOwnerTimezone, intentFieldTriggerType, intentFieldTriggerEvery,
	intentFieldTriggerCron, intentFieldAutonomy, intentFieldCanaryRuns, intentFieldConstraints,
}

// isIntentFieldKnown says whether the field is in the field table.
func isIntentFieldKnown(field string) bool {
	return shared.IsOneOf(field, knownIntentFields)
}

// isIntentFieldManyValued says whether the field takes several values at once.
func isIntentFieldManyValued(field string) bool {
	return field == intentFieldConstraints || field == intentFieldNone
}

// readIntentField says whether a structured intent field is filled, and its value as text.
func readIntentField(intent *intakemodels.IntentContract, field string) (bool, string) {
	switch field {
	case intentFieldGoal:
		return !IsBlank(intent.Goal), intent.Goal
	case intentFieldOwnerTimezone:
		return intent.OwnerTimezone != "", intent.OwnerTimezone
	case intentFieldTriggerType:
		return intent.Trigger.Type != "", intent.Trigger.Type
	case intentFieldTriggerEvery:
		return isTriggerEveryFilled(intent.Trigger), intent.Trigger.Every
	case intentFieldTriggerCron:
		return intent.Trigger.Cron != "", intent.Trigger.Cron
	case intentFieldAutonomy:
		return intent.Autonomy != "", string(intent.Autonomy)
	case intentFieldCanaryRuns:
		return intent.CanaryRuns > 0, strconv.Itoa(intent.CanaryRuns)
	case intentFieldConstraints:
		return len(intent.Constraints) > 0, strings.Join(intent.Constraints, slotConstraintSeparator)
	}
	return false, ""
}

// isTriggerEveryFilled is true when the schedule is known: an interval, a cron text, or a trigger that needs none.
func isTriggerEveryFilled(trigger intakemodels.IntentTrigger) bool {
	if trigger.Every != "" || trigger.Cron != "" {
		return true
	}
	return trigger.Type != "" && trigger.Type != intakemodels.IntentTriggerSchedule
}

// checkIntentFieldValue returns why a value cannot be stored in the field, or "" when it can.
func checkIntentFieldValue(field string, value string) string {
	switch field {
	case intentFieldAutonomy:
		levels := []string{string(intakemodels.AutonomyDraftOnly), string(intakemodels.AutonomyApproveEach), string(intakemodels.AutonomyApproveFirstRuns), string(intakemodels.AutonomyAutomatic)}
		return mustBeOneOfReason(value, levels)
	case intentFieldTriggerType:
		kinds := []string{intakemodels.IntentTriggerSchedule, intakemodels.IntentTriggerWebhook, intakemodels.IntentTriggerPoll, intakemodels.IntentTriggerManual}
		return mustBeOneOfReason(value, kinds)
	case intentFieldCanaryRuns:
		runs, err := strconv.Atoi(value)
		if err != nil || runs < 1 {
			return "must be a whole number of at least 1"
		}
	}
	return ""
}

// mustBeOneOfReason returns the "must be one of" reason when the value is not in the list, or "".
func mustBeOneOfReason(value string, allowedValues []string) string {
	if shared.IsOneOf(value, allowedValues) {
		return ""
	}
	return "must be one of: " + strings.Join(allowedValues, ", ")
}

// writeIntentField stores checked values in the field. It returns an error if a value cannot be stored.
func writeIntentField(intent *intakemodels.IntentContract, field string, values []string) error {
	value := values[0]
	switch field {
	case intentFieldGoal:
		intent.Goal = value
	case intentFieldOwnerTimezone:
		intent.OwnerTimezone = value
	case intentFieldTriggerType:
		intent.Trigger.Type = value
	case intentFieldTriggerEvery:
		intent.Trigger.Every = value
		setScheduleTypeWhenMissing(intent)
	case intentFieldTriggerCron:
		intent.Trigger.Cron = value
		setScheduleTypeWhenMissing(intent)
	case intentFieldAutonomy:
		intent.Autonomy = intakemodels.AutonomyLevel(value)
	case intentFieldCanaryRuns:
		runs, err := strconv.Atoi(value)
		if err != nil {
			return sharederrors.NewErrInvalidInput("answer.canary_runs", "must be a whole number of at least 1")
		}
		intent.CanaryRuns = runs
	case intentFieldConstraints:
		appendNewConstraints(intent, values)
	}
	return nil
}

// setScheduleTypeWhenMissing makes the trigger a schedule when it has no type yet.
func setScheduleTypeWhenMissing(intent *intakemodels.IntentContract) {
	if intent.Trigger.Type == "" {
		intent.Trigger.Type = intakemodels.IntentTriggerSchedule
	}
}

// appendNewConstraints adds each constraint that is not in the list yet.
func appendNewConstraints(intent *intakemodels.IntentContract, values []string) {
	for _, value := range values {
		if !shared.IsOneOf(value, intent.Constraints) {
			intent.Constraints = append(intent.Constraints, value)
		}
	}
}

// FindAssumption returns the first assumption recorded for the slot.
func FindAssumption(intent *intakemodels.IntentContract, slotID string) (intakemodels.Assumption, bool) {
	for _, assumption := range intent.Assumptions {
		if assumption.Slot == slotID {
			return assumption, true
		}
	}
	return intakemodels.Assumption{}, false
}

// upsertAssumption replaces the slot's assumption, or adds one when there is none.
func upsertAssumption(intent *intakemodels.IntentContract, slotID string, value string, assumed bool) {
	newAssumption := intakemodels.Assumption{Slot: slotID, Value: value, Assumed: assumed}
	for index, assumption := range intent.Assumptions {
		if assumption.Slot == slotID {
			intent.Assumptions[index] = newAssumption
			return
		}
	}
	intent.Assumptions = append(intent.Assumptions, newAssumption)
}

// upsertUnresolvedAssumption records a slot whose answer stayed too vague after one follow-up.
func upsertUnresolvedAssumption(intent *intakemodels.IntentContract, slotID string, value string) {
	newAssumption := intakemodels.Assumption{Slot: slotID, Value: value, Assumed: true, Unresolved: true}
	for index, assumption := range intent.Assumptions {
		if assumption.Slot == slotID {
			intent.Assumptions[index] = newAssumption
			return
		}
	}
	intent.Assumptions = append(intent.Assumptions, newAssumption)
}
