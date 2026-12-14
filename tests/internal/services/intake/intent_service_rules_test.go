package intake_test

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// testContentHashProblemPrefix starts the V32 message; the reason after it comes from the JSON encoder.
const testContentHashProblemPrefix = "cannot compute the content hash: "

// expectedTimezoneProblemMessage is the V03 message for one owner_timezone value.
func expectedTimezoneProblemMessage(timezone string) string {
	return `owner_timezone must be an IANA time zone such as Europe/Berlin, got "` + timezone + `"`
}

// intentRuleTestCase changes the valid fixture and lists the exact problems CheckIntent must return.
type intentRuleTestCase struct {
	name             string
	changeIntent     func(intent *intakemodels.IntentContract)
	expectedProblems []sharedmodels.ValidationProblem
}

// runIntentRuleTestCases runs each case on a fresh copy of the PRD §7.1 fixture.
func runIntentRuleTestCases(t *testing.T, testCases []intentRuleTestCase) {
	t.Helper()

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intent := testutil.NewJobSearchIntent()
			testCase.changeIntent(intent)
			intentService := newTestIntentService(storage.NewMemoryFileStore())

			problems := intentService.CheckIntent(intent)

			assertSameProblems(t, testCase.expectedProblems, problems)
		})
	}
}

// assertSameProblems compares problem lists in order; nil and empty mean "no problems".
func assertSameProblems(t *testing.T, expectedProblems []sharedmodels.ValidationProblem, actualProblems []sharedmodels.ValidationProblem) {
	t.Helper()

	if len(expectedProblems) == 0 && len(actualProblems) == 0 {
		return
	}
	if !reflect.DeepEqual(actualProblems, expectedProblems) {
		t.Errorf("expected problems\n%+v\ngot\n%+v", expectedProblems, actualProblems)
	}
}

// expectedProblem is a short way to write one expected ValidationProblem.
func expectedProblem(path string, message string) sharedmodels.ValidationProblem {
	return sharedmodels.ValidationProblem{Path: path, Message: message}
}

// T09 (R09, R10, E11, E12, E13, finder E14–E17): header and trigger rules V01–V07.
func TestCheckIntentReportsHeaderAndTriggerProblems(t *testing.T) {
	const scheduleProblem = "a schedule trigger needs exactly one of every or cron"
	const cronProblem = "cron must have 5 fields (minute hour day month weekday)"
	runIntentRuleTestCases(t, []intentRuleTestCase{
		{name: "schema version missing", changeIntent: func(intent *intakemodels.IntentContract) { intent.SchemaVersion = 0 },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("schema_version", "unsupported version 0 (this Forge reads version 1)")}},
		{name: "schema version 2", changeIntent: func(intent *intakemodels.IntentContract) { intent.SchemaVersion = 2 },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("schema_version", "unsupported version 2 (this Forge reads version 1)")}},
		{name: "negative schema version", changeIntent: func(intent *intakemodels.IntentContract) { intent.SchemaVersion = -1 },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("schema_version", "unsupported version -1 (this Forge reads version 1)")}},
		{name: "blank goal", changeIntent: func(intent *intakemodels.IntentContract) { intent.Goal = "   " },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("goal", "goal is required")}},
		{name: "template time zone", changeIntent: func(intent *intakemodels.IntentContract) { intent.OwnerTimezone = "${user.timezone}" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("owner_timezone", expectedTimezoneProblemMessage("${user.timezone}"))}},
		{name: "Local time zone", changeIntent: func(intent *intakemodels.IntentContract) { intent.OwnerTimezone = "Local" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("owner_timezone", expectedTimezoneProblemMessage("Local"))}},
		{name: "empty time zone", changeIntent: func(intent *intakemodels.IntentContract) { intent.OwnerTimezone = "" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("owner_timezone", expectedTimezoneProblemMessage(""))}},
		{name: "blank time zone", changeIntent: func(intent *intakemodels.IntentContract) { intent.OwnerTimezone = "   " },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("owner_timezone", expectedTimezoneProblemMessage("   "))}},
		{name: "padded time zone", changeIntent: func(intent *intakemodels.IntentContract) { intent.OwnerTimezone = " UTC " },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("owner_timezone", expectedTimezoneProblemMessage(" UTC "))}},
		{name: "unknown time zone", changeIntent: func(intent *intakemodels.IntentContract) { intent.OwnerTimezone = "Mars/Olympus" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("owner_timezone", expectedTimezoneProblemMessage("Mars/Olympus"))}},
		{name: "UTC passes", changeIntent: func(intent *intakemodels.IntentContract) { intent.OwnerTimezone = "UTC" }},
		{name: "America/New_York passes", changeIntent: func(intent *intakemodels.IntentContract) { intent.OwnerTimezone = "America/New_York" }},
		{name: "unknown trigger type", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: "cron"}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("trigger.type", "trigger type must be one of schedule, webhook, poll, manual")}},
		{name: "unknown trigger type with every reports only the type", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: "hourly", Every: "1h"}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("trigger.type", "trigger type must be one of schedule, webhook, poll, manual")}},
		{name: "schedule with neither every nor cron", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("trigger", scheduleProblem)}},
		{name: "schedule with both every and cron", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Every: "weekday 08:00", Cron: "0 8 * * 1"}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("trigger", scheduleProblem)}},
		{name: "schedule with a blank every counts as no every", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Every: "   "}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("trigger", scheduleProblem)}},
		{name: "cron with 4 fields", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Cron: "0 8 * *"}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("trigger.cron", cronProblem)}},
		{name: "cron with 6 fields", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Cron: "0 8 * * 1 2026"}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("trigger.cron", cronProblem)}},
		{name: "cron with extra spaces between 5 fields passes", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Cron: " 0  8 * * 1 "}
		}},
		{name: "poll without every", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerPoll}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("trigger", "a poll trigger needs every")}},
		{name: "webhook with every", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerWebhook, Every: "5m"}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("trigger", "a webhook trigger takes no every or cron")}},
		{name: "manual with cron", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerManual, Cron: "0 8 * * 1"}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("trigger", "a manual trigger takes no every or cron")}},
		{name: "manual with a bad cron reports the cron shape first", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerManual, Cron: "0 8"}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("trigger.cron", cronProblem), expectedProblem("trigger", "a manual trigger takes no every or cron")}},
		{name: "poll with every passes", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerPoll, Every: "15m"}
		}},
		{name: "schedule with cron only passes", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Cron: "0 8 * * 1-5"}
		}},
		{name: "webhook passes", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerWebhook}
		}},
		{name: "manual passes", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerManual}
		}},
	})

	t.Run("poll with cron is reported on the trigger", func(t *testing.T) {
		intent := testutil.NewJobSearchIntent()
		intent.Trigger = intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerPoll, Every: "15m", Cron: "0 8 * * 1"}
		intentService := newTestIntentService(storage.NewMemoryFileStore())

		problems := intentService.CheckIntent(intent)

		if len(problems) != 1 || problems[0].Path != "trigger" || !strings.HasPrefix(problems[0].Message, "a poll trigger ") {
			t.Errorf("expected one \"a poll trigger …\" problem at trigger, got %+v", problems)
		}
	})
}

// T10 (R11, finder E09, E18): input and output rules V08–V10.
func TestCheckIntentReportsNamedSourceProblems(t *testing.T) {
	const nameProblem = "name must be lowercase letters, digits and _ and start with a letter"
	const valueProblem = "give either a value or settings"
	runIntentRuleTestCases(t, []intentRuleTestCase{
		{name: "upper-case input name", changeIntent: func(intent *intakemodels.IntentContract) { intent.Inputs[0].Name = "Resume" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("inputs[0].name", nameProblem)}},
		{name: "input name starting with a digit", changeIntent: func(intent *intakemodels.IntentContract) { intent.Inputs[0].Name = "1resume" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("inputs[0].name", nameProblem)}},
		{name: "unicode input name", changeIntent: func(intent *intakemodels.IntentContract) { intent.Inputs[0].Name = "résumé" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("inputs[0].name", nameProblem)}},
		{name: "empty output name", changeIntent: func(intent *intakemodels.IntentContract) { intent.Outputs[1].Name = "" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("outputs[1].name", nameProblem)}},
		{name: "output name with a dash", changeIntent: func(intent *intakemodels.IntentContract) { intent.Outputs[0].Name = "job-tracker" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("outputs[0].name", nameProblem)}},
		{name: "input name used twice", changeIntent: func(intent *intakemodels.IntentContract) { intent.Inputs[1].Name = "resume" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("inputs[1].name", `name "resume" is used twice`)}},
		{name: "output name used twice", changeIntent: func(intent *intakemodels.IntentContract) { intent.Outputs[1].Name = "tracker" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("outputs[1].name", `name "tracker" is used twice`)}},
		{name: "the same name in inputs and outputs passes", changeIntent: func(intent *intakemodels.IntentContract) { intent.Outputs[0].Name = "resume" }},
		{name: "input with neither value nor settings", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Inputs[0] = intakemodels.NamedSource{Name: "resume"}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("inputs[0]", valueProblem)}},
		{name: "input with an empty text value", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Inputs[0] = intakemodels.NamedSource{Name: "resume", Value: ""}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("inputs[0]", valueProblem)}},
		{name: "output with both value and settings", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Outputs[0].Settings = map[string]any{"sheet": "Applications"}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("outputs[0]", valueProblem)}},
		{name: "one entry with a bad name and no value", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Inputs[0] = intakemodels.NamedSource{Name: "Resume"}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("inputs[0].name", nameProblem), expectedProblem("inputs[0]", valueProblem)}},
		{name: "problems in inputs come before problems in outputs", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Outputs[0].Name = "Tracker"
			intent.Inputs[1].Name = "Preferences"
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("inputs[1].name", nameProblem), expectedProblem("outputs[0].name", nameProblem)}},
		{name: "no inputs and no outputs pass", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Inputs = nil
			intent.Outputs = []intakemodels.NamedSource{}
		}},
	})
}

// T11 (R12, E14, E17, finder E19, E20): autonomy and canary rules V11–V13.
func TestCheckIntentReportsAutonomyAndCanaryProblems(t *testing.T) {
	const autonomyProblem = "autonomy must be one of L0, L1, L2, L3"
	const negativeCanaryProblem = "canary_runs cannot be negative"
	const canaryNeededProblem = "autonomy L2 needs canary_runs of at least 1"
	runIntentRuleTestCases(t, []intentRuleTestCase{
		{name: "lower-case l1", changeIntent: func(intent *intakemodels.IntentContract) { intent.Autonomy = "l1" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("autonomy", autonomyProblem)}},
		{name: "L4", changeIntent: func(intent *intakemodels.IntentContract) { intent.Autonomy = "L4" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("autonomy", autonomyProblem)}},
		{name: "empty autonomy", changeIntent: func(intent *intakemodels.IntentContract) { intent.Autonomy = "" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("autonomy", autonomyProblem)}},
		{name: "negative canary runs", changeIntent: func(intent *intakemodels.IntentContract) { intent.CanaryRuns = -1 },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("canary_runs", negativeCanaryProblem)}},
		{name: "L2 without canary runs", changeIntent: func(intent *intakemodels.IntentContract) { intent.Autonomy = intakemodels.AutonomyApproveFirstRuns },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("canary_runs", canaryNeededProblem)}},
		{name: "L2 with negative canary runs", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Autonomy = intakemodels.AutonomyApproveFirstRuns
			intent.CanaryRuns = -2
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("canary_runs", negativeCanaryProblem), expectedProblem("canary_runs", canaryNeededProblem)}},
		{name: "L0 passes", changeIntent: func(intent *intakemodels.IntentContract) { intent.Autonomy = intakemodels.AutonomyDraftOnly }},
		{name: "L1 passes", changeIntent: func(intent *intakemodels.IntentContract) { intent.Autonomy = intakemodels.AutonomyApproveEach }},
		{name: "L2 with 3 canary runs passes", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Autonomy = intakemodels.AutonomyApproveFirstRuns
			intent.CanaryRuns = 3
		}},
	})
}

// answerIrreversibleActionsForTest records the user's real answer about irreversible actions.
func answerIrreversibleActionsForTest(intent *intakemodels.IntentContract) {
	intent.Assumptions = append(intent.Assumptions, intakemodels.Assumption{
		Slot: intakemodels.IrreversibleActionsSlot, Value: "paying invoices", Assumed: false,
	})
}

// T12 (R13, E15, E16, finder E21, E23): L3 is refused for financial irreversible actions and without an answer.
func TestCheckIntentRefusesL3ForIrreversibleFinancialActions(t *testing.T) {
	const noAnswerProblem = "L3 needs the user's answer about irreversible actions"
	runIntentRuleTestCases(t, []intentRuleTestCase{
		{name: "L3 with a financial action and an answer", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Autonomy = intakemodels.AutonomyAutomatic
			intent.IrreversibleActions = []intakemodels.IrreversibleAction{{Action: "pay invoice", Financial: true}}
			answerIrreversibleActionsForTest(intent)
		}, expectedProblems: []sharedmodels.ValidationProblem{
			expectedProblem("autonomy", `L3 is not allowed for irreversible financial actions ("pay invoice"); use L1 or L2`),
		}},
		{name: "L3 with two financial actions reports each", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Autonomy = intakemodels.AutonomyAutomatic
			intent.IrreversibleActions = []intakemodels.IrreversibleAction{
				{Action: "pay invoice", Financial: true},
				{Action: "send email", Financial: false},
				{Action: "buy ads", Financial: true},
			}
			answerIrreversibleActionsForTest(intent)
		}, expectedProblems: []sharedmodels.ValidationProblem{
			expectedProblem("autonomy", `L3 is not allowed for irreversible financial actions ("pay invoice"); use L1 or L2`),
			expectedProblem("autonomy", `L3 is not allowed for irreversible financial actions ("buy ads"); use L1 or L2`),
		}},
		{name: "L3 with no assumptions", changeIntent: func(intent *intakemodels.IntentContract) { intent.Autonomy = intakemodels.AutonomyAutomatic },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("autonomy", noAnswerProblem)}},
		{name: "L3 with only an assumed default", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Autonomy = intakemodels.AutonomyAutomatic
			intent.Assumptions = []intakemodels.Assumption{{Slot: intakemodels.IrreversibleActionsSlot, Value: "none", Assumed: true}}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("autonomy", noAnswerProblem)}},
		{name: "L3 with a financial action and no answer", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Autonomy = intakemodels.AutonomyAutomatic
			intent.IrreversibleActions = []intakemodels.IrreversibleAction{{Action: "pay invoice", Financial: true}}
		}, expectedProblems: []sharedmodels.ValidationProblem{
			expectedProblem("autonomy", `L3 is not allowed for irreversible financial actions ("pay invoice"); use L1 or L2`),
			expectedProblem("autonomy", noAnswerProblem),
		}},
		{name: "L3 with an answer and only non-financial actions passes", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Autonomy = intakemodels.AutonomyAutomatic
			intent.IrreversibleActions = []intakemodels.IrreversibleAction{{Action: "submit an application", Financial: false}}
			answerIrreversibleActionsForTest(intent)
		}},
		{name: "L2 with a financial action passes", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Autonomy = intakemodels.AutonomyApproveFirstRuns
			intent.CanaryRuns = 2
			intent.IrreversibleActions = []intakemodels.IrreversibleAction{{Action: "pay invoice", Financial: true}}
		}},
	})
}

// T13 (R14): blank irreversible actions and constraints (V16, V17).
func TestCheckIntentReportsBlankConstraintsAndActions(t *testing.T) {
	runIntentRuleTestCases(t, []intentRuleTestCase{
		{name: "blank constraint", changeIntent: func(intent *intakemodels.IntentContract) { intent.Constraints[1] = "   " },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("constraints[1]", "constraint is empty")}},
		{name: "blank action", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.IrreversibleActions = []intakemodels.IrreversibleAction{{Action: "send email"}, {Action: ""}}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("irreversible_actions[1].action", "action is required")}},
		{name: "both, action first", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Constraints[0] = ""
			intent.IrreversibleActions = []intakemodels.IrreversibleAction{{Action: " "}}
		}, expectedProblems: []sharedmodels.ValidationProblem{
			expectedProblem("irreversible_actions[0].action", "action is required"),
			expectedProblem("constraints[0]", "constraint is empty"),
		}},
	})
}

// T14 (R15, E10, E18, E19, finder E24, E25): success criterion rules V18–V25.
func TestCheckIntentReportsUntestableSuccessCriteria(t *testing.T) {
	const idProblem = "id must look like SC1"
	const rubricPathProblem = "rubric must be a relative path inside the project"
	runIntentRuleTestCases(t, []intentRuleTestCase{
		{name: "no criteria", changeIntent: func(intent *intakemodels.IntentContract) { intent.SuccessCriteria = nil },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("success_criteria", "at least one success criterion is required")}},
		{name: "empty criteria list", changeIntent: func(intent *intakemodels.IntentContract) { intent.SuccessCriteria = []intakemodels.SuccessCriterion{} },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("success_criteria", "at least one success criterion is required")}},
		{name: "SC1, SC1, sc3, SC0", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.SuccessCriteria[1].ID = "SC1"
			intent.SuccessCriteria[2].ID = "sc3"
			intent.SuccessCriteria[3].ID = "SC0"
		}, expectedProblems: []sharedmodels.ValidationProblem{
			expectedProblem("success_criteria[1].id", `id "SC1" is used twice`),
			expectedProblem("success_criteria[2].id", idProblem),
			expectedProblem("success_criteria[3].id", idProblem),
		}},
		{name: "leading zero", changeIntent: func(intent *intakemodels.IntentContract) { intent.SuccessCriteria[0].ID = "SC01" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("success_criteria[0].id", idProblem)}},
		{name: "SC10 passes", changeIntent: func(intent *intakemodels.IntentContract) { intent.SuccessCriteria[3].ID = "SC10" }},
		{name: "blank text", changeIntent: func(intent *intakemodels.IntentContract) { intent.SuccessCriteria[1].Text = " " },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("success_criteria[1].text", "text is required")}},
		{name: "unknown check", changeIntent: func(intent *intakemodels.IntentContract) { intent.SuccessCriteria[0].Check = "llm" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("success_criteria[0].check", "check must be one of deterministic, judge, simulated-clock")}},
		{name: "judge with a blank rubric", changeIntent: func(intent *intakemodels.IntentContract) { intent.SuccessCriteria[2].Rubric = "" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("success_criteria[2].rubric", "a judge check needs a rubric")}},
		{name: "deterministic with a rubric", changeIntent: func(intent *intakemodels.IntentContract) { intent.SuccessCriteria[0].Rubric = "rubric/a.md" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("success_criteria[0].rubric", "only judge checks take a rubric")}},
		{name: "unknown check with a rubric", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.SuccessCriteria[0].Check = "llm"
			intent.SuccessCriteria[0].Rubric = "rubric/a.md"
		}, expectedProblems: []sharedmodels.ValidationProblem{
			expectedProblem("success_criteria[0].check", "check must be one of deterministic, judge, simulated-clock"),
			expectedProblem("success_criteria[0].rubric", "only judge checks take a rubric"),
		}},
		{name: "absolute rubric", changeIntent: func(intent *intakemodels.IntentContract) { intent.SuccessCriteria[2].Rubric = "/etc/passwd" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("success_criteria[2].rubric", rubricPathProblem)}},
		{name: "rubric going up", changeIntent: func(intent *intakemodels.IntentContract) { intent.SuccessCriteria[2].Rubric = "../judge/x.md" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("success_criteria[2].rubric", rubricPathProblem)}},
		{name: "rubric going up in the middle", changeIntent: func(intent *intakemodels.IntentContract) { intent.SuccessCriteria[2].Rubric = "rubric/../../x.md" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("success_criteria[2].rubric", rubricPathProblem)}},
		{name: "rubric going up with a backslash", changeIntent: func(intent *intakemodels.IntentContract) { intent.SuccessCriteria[2].Rubric = `..\x.md` },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("success_criteria[2].rubric", rubricPathProblem)}},
		{name: "rubric containing two dots anywhere", changeIntent: func(intent *intakemodels.IntentContract) { intent.SuccessCriteria[2].Rubric = "rubric/a..b.md" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("success_criteria[2].rubric", rubricPathProblem)}},
		{name: "two broken criteria report in list order", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.SuccessCriteria[3].Text = ""
			intent.SuccessCriteria[1].Check = "manual"
		}, expectedProblems: []sharedmodels.ValidationProblem{
			expectedProblem("success_criteria[1].check", "check must be one of deterministic, judge, simulated-clock"),
			expectedProblem("success_criteria[3].text", "text is required"),
		}},
	})
}

// T15 (R16, E20): budget and failure policy rules V26–V29.
func TestCheckIntentReportsBudgetAndFailurePolicyProblems(t *testing.T) {
	const budgetProblem = "budget must be a number greater than 0"
	const eventProblem = "event must be lowercase letters, digits and _"
	runIntentRuleTestCases(t, []intentRuleTestCase{
		{name: "zero budget", changeIntent: func(intent *intakemodels.IntentContract) { intent.Budget.LLMUSDPerMonth = 0 },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("budget.llm_usd_per_month", budgetProblem)}},
		{name: "negative budget", changeIntent: func(intent *intakemodels.IntentContract) { intent.Budget.LLMUSDPerMonth = -5 },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("budget.llm_usd_per_month", budgetProblem)}},
		{name: "small budget passes", changeIntent: func(intent *intakemodels.IntentContract) { intent.Budget.LLMUSDPerMonth = 0.01 }},
		{name: "blank notify", changeIntent: func(intent *intakemodels.IntentContract) { intent.FailurePolicy.Notify = "  " },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("failure_policy.notify", "failure_policy needs a notify channel")}},
		{name: "no events", changeIntent: func(intent *intakemodels.IntentContract) { intent.FailurePolicy.On = nil },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("failure_policy.on", "failure_policy needs at least one event")}},
		{name: "empty event list", changeIntent: func(intent *intakemodels.IntentContract) { intent.FailurePolicy.On = []string{} },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("failure_policy.on", "failure_policy needs at least one event")}},
		{name: "bad event names", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.FailurePolicy.On = []string{"auth_error", "Auth-Error", "auth error", ""}
		}, expectedProblems: []sharedmodels.ValidationProblem{
			expectedProblem("failure_policy.on[1]", eventProblem),
			expectedProblem("failure_policy.on[2]", eventProblem),
			expectedProblem("failure_policy.on[3]", eventProblem),
		}},
	})
}

// T16 (R17): assumption slot rules V30, V31.
func TestCheckIntentReportsBadAssumptionSlots(t *testing.T) {
	const slotProblem = "slot must be lowercase words (letters, digits, _) joined by dots, starting with a letter"
	runIntentRuleTestCases(t, []intentRuleTestCase{
		{name: "upper-case slot", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Assumptions = []intakemodels.Assumption{{Slot: "Budget", Value: "15", Assumed: true}}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("assumptions[0].slot", slotProblem)}},
		{name: "empty slot", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Assumptions = []intakemodels.Assumption{{Slot: "budget", Value: "15"}, {Slot: "", Value: "x"}}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("assumptions[1].slot", slotProblem)}},
		{name: "slot recorded twice", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Assumptions = []intakemodels.Assumption{{Slot: "budget", Value: "15"}, {Slot: "budget", Value: "20"}}
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("assumptions[1].slot", `slot "budget" is recorded twice`)}},
		{name: "good slots pass", changeIntent: func(intent *intakemodels.IntentContract) {
			intent.Assumptions = []intakemodels.Assumption{{Slot: "budget", Value: "15"}, {Slot: "owner_timezone_2", Value: "UTC", Assumed: true}}
		}},
	})
}

// T17 (R18, R20, E21, E22, finder E29): hash and signature rules V32–V36.
func TestCheckIntentReportsSignatureProblems(t *testing.T) {
	testCases := []struct {
		name             string
		changeSigned     func(intent *intakemodels.IntentContract)
		expectedProblems []sharedmodels.ValidationProblem
	}{
		{name: "a correct signature passes", changeSigned: func(intent *intakemodels.IntentContract) {}},
		{name: "blank signer", changeSigned: func(intent *intakemodels.IntentContract) { intent.Signature.SignedBy = " " },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("signature.signed_by", "signed_by is required")}},
		{name: "zero signing time", changeSigned: func(intent *intakemodels.IntentContract) { intent.Signature.SignedAt = time.Time{} },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("signature.signed_at", "signed_at is required")}},
		{name: "upper-case hash", changeSigned: func(intent *intakemodels.IntentContract) {
			intent.Signature.ContentHash = strings.ToUpper(intent.Signature.ContentHash)
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("signature.content_hash", "content_hash must be 64 lowercase hex characters")}},
		{name: "63-character hash", changeSigned: func(intent *intakemodels.IntentContract) {
			intent.Signature.ContentHash = intent.Signature.ContentHash[:63]
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("signature.content_hash", "content_hash must be 64 lowercase hex characters")}},
		{name: "empty hash", changeSigned: func(intent *intakemodels.IntentContract) { intent.Signature.ContentHash = "" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("signature.content_hash", "content_hash must be 64 lowercase hex characters")}},
		{name: "well-formed but wrong hash", changeSigned: func(intent *intakemodels.IntentContract) {
			intent.Signature.ContentHash = strings.Repeat("0", 64)
		}, expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("signature.content_hash", "the intent changed after it was signed; sign it again")}},
		{name: "goal edited after signing", changeSigned: func(intent *intakemodels.IntentContract) { intent.Goal = "a goal edited by hand" },
			expectedProblems: []sharedmodels.ValidationProblem{expectedProblem("signature.content_hash", "the intent changed after it was signed; sign it again")}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intentService := newTestIntentService(storage.NewMemoryFileStore())
			intent := testutil.NewJobSearchIntent()
			signIntentForServiceTest(t, intentService, intent)
			testCase.changeSigned(intent)

			problems := intentService.CheckIntent(intent)

			assertSameProblems(t, testCase.expectedProblems, problems)
		})
	}

	t.Run("unhashable settings", func(t *testing.T) {
		intentService := newTestIntentService(storage.NewMemoryFileStore())
		intent := testutil.NewJobSearchIntent()
		intent.Inputs[1].Settings["limit"] = math.NaN()

		problems := intentService.CheckIntent(intent)

		if len(problems) != 1 || problems[0].Path != "(intent)" || !strings.HasPrefix(problems[0].Message, testContentHashProblemPrefix) {
			t.Errorf("expected one %q problem at (intent), got %+v", testContentHashProblemPrefix, problems)
		}
	})

	t.Run("signed correctly, then unhashable settings", func(t *testing.T) {
		intentService := newTestIntentService(storage.NewMemoryFileStore())
		intent := testutil.NewJobSearchIntent()
		signIntentForServiceTest(t, intentService, intent)
		intent.Inputs[1].Settings["limit"] = math.NaN()

		problems := intentService.CheckIntent(intent)

		if len(problems) != 1 || problems[0].Path != "(intent)" || !strings.HasPrefix(problems[0].Message, testContentHashProblemPrefix) {
			t.Errorf("expected only the %q problem at (intent) and no signature.content_hash problem, got %+v", testContentHashProblemPrefix, problems)
		}
	})
}

// T35 (R16, R20, finder E11): a NaN or infinite budget is a budget problem and also a hash problem, in that order.
func TestCheckIntentReportsANonFiniteBudgetAsBudgetAndHashProblems(t *testing.T) {
	testCases := []struct {
		name   string
		budget float64
	}{
		{name: "NaN", budget: math.NaN()},
		{name: "positive infinity", budget: math.Inf(1)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intentService := newTestIntentService(storage.NewMemoryFileStore())
			intent := testutil.NewJobSearchIntent()
			intent.Budget.LLMUSDPerMonth = testCase.budget

			problems := intentService.CheckIntent(intent)

			if len(problems) != 2 {
				t.Fatalf("expected two problems, got %+v", problems)
			}
			if problems[0] != expectedProblem("budget.llm_usd_per_month", "budget must be a number greater than 0") {
				t.Errorf("expected the budget problem first, got %+v", problems[0])
			}
			if problems[1].Path != "(intent)" || !strings.HasPrefix(problems[1].Message, testContentHashProblemPrefix) {
				t.Errorf("expected the hash problem second, got %+v", problems[1])
			}
		})
	}
}
