package shared_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cron"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/testutil"
)

// costTestSource is the source URL of the embedded price table.
const costTestSource = "https://platform.claude.com/docs/en/about-claude/pricing"

// costTestDailyTrigger fires once a day at 09:00 UTC, which is exactly 30 times in a 720 hour window from 09:00 UTC.
var costTestDailyTrigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * *", Timezone: "UTC"}

// costTestSpec builds a spec with a trigger and nodes.
func costTestSpec(trigger designmodels.SpecTrigger, nodes ...designmodels.SpecNode) *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{Version: designmodels.CurrentWorkflowSpecVersion, ID: "cost-test", Trigger: trigger, Nodes: nodes}
}

// costTestProject projects a spec with the real service, the fixed clock and the job-search intent.
func costTestProject(t *testing.T, spec *designmodels.WorkflowSpec) (sharedmodels.CostProjection, error) {
	t.Helper()

	return costTestNewService(t).ProjectMonthlyCost(spec, testutil.NewJobSearchIntent())
}

// costTestMustProject projects a spec and fails the test on an error.
func costTestMustProject(t *testing.T, spec *designmodels.WorkflowSpec) sharedmodels.CostProjection {
	t.Helper()

	projection, err := costTestProject(t, spec)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	return projection
}

// costTestServiceWithClock builds the real service on the embedded prices with a clock at now.
func costTestServiceWithClock(t *testing.T, now time.Time) types.CostService {
	t.Helper()

	service, err := shared.NewCostService(costTestMarshal(t, costTestPriceTable(t)), costTestClockAt(now))
	if err != nil {
		t.Fatalf("expected the price table to be accepted, got %v", err)
	}
	return service
}

// costTestRequireNotProjectable fails the test unless the error is an ErrCostNotProjectable (exit 2) with the reason.
func costTestRequireNotProjectable(t *testing.T, projection sharedmodels.CostProjection, err error, expectedReason string) *sharederrors.ErrCostNotProjectable {
	t.Helper()

	var notProjectable *sharederrors.ErrCostNotProjectable
	if !errors.As(err, &notProjectable) {
		t.Fatalf("expected *apperrors.ErrCostNotProjectable, got %T: %v", err, err)
	}
	if sharederrors.ExitCodeFor(err) != 2 || notProjectable.ErrorCode() != "cost_not_projectable" {
		t.Errorf("expected exit 2 and code cost_not_projectable, got %d and %q", sharederrors.ExitCodeFor(err), notProjectable.ErrorCode())
	}
	if notProjectable.Reason != expectedReason {
		t.Errorf("expected reason %q, got %q", expectedReason, notProjectable.Reason)
	}
	if !strings.HasPrefix(err.Error(), "cannot project the monthly cost: "+expectedReason) {
		t.Errorf("unexpected message %q", err.Error())
	}
	if !reflect.DeepEqual(projection, sharedmodels.CostProjection{}) {
		t.Errorf("expected an empty projection, got %+v", projection)
	}
	return notProjectable
}

// costTestExpectedRuns counts the runs the cron package itself finds over 720 hours.
// The window is [now, now + 720h): both ends move back one nanosecond, exactly like the service.
func costTestExpectedRuns(t *testing.T, expression string, zoneName string, now time.Time) int {
	t.Helper()

	schedule, err := cron.Parse(expression)
	if err != nil {
		t.Fatalf("test schedule %q must parse: %v", expression, err)
	}
	location, err := cron.LoadZone(zoneName)
	if err != nil {
		t.Fatalf("test zone %q must load: %v", zoneName, err)
	}
	return cron.CountFireTimes(schedule, location, now.Add(-time.Nanosecond), now.Add(720*time.Hour-time.Nanosecond))
}

// costTestContainsText says whether the list holds exactly this text.
func costTestContainsText(texts []string, wanted string) bool {
	for _, text := range texts {
		if text == wanted {
			return true
		}
	}
	return false
}

// costTestIntentWithZone returns the job-search intent with another owner time zone.
func costTestIntentWithZone(zone string) *intakemodels.IntentContract {
	intent := testutil.NewJobSearchIntent()
	intent.OwnerTimezone = zone
	return intent
}

// T07 (R07, E12, E21, E22): runs per month come from the trigger schedule, the right zone and cron.CountFireTimes.
func TestProjectMonthlyCostCountsRunsFromTheTriggerSchedule(t *testing.T) {
	t.Run("the x-posting spec has 60 runs and costs 0.027", func(t *testing.T) {
		projection := costTestMustProject(t, costTestLoadXPostingSpec(t))

		if projection.RunsPerMonth != 60 {
			t.Errorf("expected 60 runs, got %d", projection.RunsPerMonth)
		}
		if !costTestClose(projection.PerNode["draft"], 0.027) || !costTestClose(projection.TotalUSDPerMonth, 0.027) {
			t.Errorf("expected draft and total 0.027, got %v and %v", projection.PerNode["draft"], projection.TotalUSDPerMonth)
		}
	})
	t.Run("the every form is read when cron is blank", func(t *testing.T) {
		spec := costTestSpec(designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Every: "every 15 minutes", Timezone: "UTC"})

		projection := costTestMustProject(t, spec)

		if expected := costTestExpectedRuns(t, "every 15 minutes", "UTC", testutil.FixedTime); projection.RunsPerMonth != expected {
			t.Errorf("expected %d runs, got %d", expected, projection.RunsPerMonth)
		}
	})
	t.Run("a blank tz falls back to the owner time zone", func(t *testing.T) {
		spec := costTestSpec(designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * *"})

		projection, err := costTestNewService(t).ProjectMonthlyCost(spec, costTestIntentWithZone("America/New_York"))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		location, locationErr := cron.LoadZone("America/New_York")
		if locationErr != nil {
			t.Fatalf("expected the test zone to load, got %v", locationErr)
		}
		expectedFirst := "runs counted over the 720 hours from " + testutil.FixedTime.In(location).Format(time.RFC3339) + " in America/New_York: " +
			strconv.Itoa(costTestExpectedRuns(t, "0 9 * * *", "America/New_York", testutil.FixedTime)) + " runs"
		if len(projection.Assumptions) == 0 || projection.Assumptions[0] != expectedFirst {
			t.Errorf("expected first assumption %q, got %v", expectedFirst, projection.Assumptions)
		}
	})
	t.Run("a spring daylight saving change is left to the cron package", func(t *testing.T) {
		now := time.Date(2027, 3, 20, 12, 0, 0, 0, time.UTC)
		spec := costTestSpec(designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Every: "every 15 minutes", Timezone: "Europe/London"})

		projection, err := costTestServiceWithClock(t, now).ProjectMonthlyCost(spec, testutil.NewJobSearchIntent())

		expected := costTestExpectedRuns(t, "every 15 minutes", "Europe/London", now)
		if err != nil || projection.RunsPerMonth != expected {
			t.Errorf("expected %d runs, got %d (error %v)", expected, projection.RunsPerMonth, err)
		}
	})
}

// T08 (R12, E09, E10, E11, E13, E14): a trigger without a usable schedule is not projectable, with the S10 cause kept.
func TestProjectMonthlyCostRejectsTriggersWithoutAUsableSchedule(t *testing.T) {
	scheduleTrigger := func(cronText string, zone string) designmodels.SpecTrigger {
		return designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: cronText, Timezone: zone}
	}
	testCases := []struct {
		name         string
		spec         *designmodels.WorkflowSpec
		intent       *intakemodels.IntentContract
		reason       string
		invalidSched bool
		invalidZone  bool
	}{
		{"webhook", costTestSpec(designmodels.SpecTrigger{Type: designmodels.SpecTriggerWebhook}), testutil.NewJobSearchIntent(), `a "webhook" trigger has no schedule, so runs per month are unknown`, false, false},
		{"manual", costTestSpec(designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual}), testutil.NewJobSearchIntent(), `a "manual" trigger has no schedule, so runs per month are unknown`, false, false},
		{"neither cron nor every", costTestSpec(scheduleTrigger("", "UTC")), testutil.NewJobSearchIntent(), `the "schedule" trigger has neither cron nor every`, false, false},
		{"bad cron", costTestSpec(scheduleTrigger("61 * * * *", "UTC")), testutil.NewJobSearchIntent(), "the trigger schedule cannot be read", true, false},
		{"both zones blank", costTestSpec(scheduleTrigger("0 9 * * *", "")), costTestIntentWithZone(""), "the time zone cannot be used", false, true},
		{"tz Local", costTestSpec(scheduleTrigger("0 9 * * *", "Local")), testutil.NewJobSearchIntent(), "the time zone cannot be used", false, true},
		{"nil spec", nil, testutil.NewJobSearchIntent(), "there is no workflow spec", false, false},
		{"nil intent", costTestSpec(scheduleTrigger("0 9 * * *", "UTC")), nil, "there is no intent contract", false, false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			projection, err := costTestNewService(t).ProjectMonthlyCost(testCase.spec, testCase.intent)

			_ = costTestRequireNotProjectable(t, projection, err, testCase.reason)
			var invalidSchedule *sharederrors.ErrInvalidSchedule
			var invalidZone *sharederrors.ErrInvalidTimeZone
			if errors.As(err, &invalidSchedule) != testCase.invalidSched {
				t.Errorf("expected an ErrInvalidSchedule cause: %v, got error %v", testCase.invalidSched, err)
			}
			if errors.As(err, &invalidZone) != testCase.invalidZone {
				t.Errorf("expected an ErrInvalidTimeZone cause: %v, got error %v", testCase.invalidZone, err)
			}
		})
	}
}

// T09 (R08, R09, E15, E16, E17, E19): llm and agent nodes are priced per run and added up.
func TestProjectMonthlyCostPricesLLMAndAgentNodes(t *testing.T) {
	t.Run("an llm node on tier:fast and an agent on opus with step_cap 3", func(t *testing.T) {
		spec := costTestSpec(costTestDailyTrigger,
			designmodels.SpecNode{ID: "action", Kind: designmodels.NodeKindAction},
			designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Model: "tier:fast"},
			designmodels.SpecNode{ID: "research", Kind: designmodels.NodeKindAgent, Model: "claude-opus-5-5", StepCap: 3},
		)

		projection := costTestMustProject(t, spec)

		if projection.RunsPerMonth != 30 {
			t.Fatalf("expected 30 runs, got %d", projection.RunsPerMonth)
		}
		if len(projection.PerNode) != 2 || !costTestClose(projection.PerNode["draft"], 30*0.00045) || !costTestClose(projection.PerNode["research"], 30*3*0.032) {
			t.Errorf("unexpected per-node costs %v", projection.PerNode)
		}
		expectedTotal := 30*0.00045 + 30*3*0.032
		if !costTestClose(projection.LLMUSDPerMonth, expectedTotal) || projection.APIUSDPerMonth != 0 || !costTestClose(projection.TotalUSDPerMonth, expectedTotal) {
			t.Errorf("unexpected totals %+v", projection)
		}
		for _, assumption := range projection.Assumptions {
			if strings.Contains(assumption, "has no step_cap") || strings.Contains(assumption, "has no model") {
				t.Errorf("expected no per-node default assumptions, got %v", projection.Assumptions)
			}
		}
	})
	t.Run("step_cap 0 counts the default 10 steps and says so", func(t *testing.T) {
		spec := costTestSpec(costTestDailyTrigger, designmodels.SpecNode{ID: "research", Kind: designmodels.NodeKindAgent, Model: "claude-opus-5-5", StepCap: 0})

		projection := costTestMustProject(t, spec)

		if !costTestClose(projection.PerNode["research"], 30*10*0.032) {
			t.Errorf("expected %v, got %v", 30*10*0.032, projection.PerNode["research"])
		}
		if !costTestContainsText(projection.Assumptions, "agent node research has no step_cap; counted as 10 steps") {
			t.Errorf("expected the step_cap assumption, got %v", projection.Assumptions)
		}
	})
	t.Run("only action nodes cost nothing", func(t *testing.T) {
		projection := costTestMustProject(t, costTestSpec(costTestDailyTrigger, designmodels.SpecNode{ID: "fetch", Kind: designmodels.NodeKindAction}))

		if projection.RunsPerMonth != 30 || projection.TotalUSDPerMonth != 0 || projection.LLMUSDPerMonth != 0 {
			t.Errorf("expected 30 runs and zero totals, got %+v", projection)
		}
		if projection.PerNode == nil || len(projection.PerNode) != 0 || projection.Assumptions == nil {
			t.Errorf("expected an empty non-nil PerNode and non-nil Assumptions, got %+v", projection)
		}
	})
	t.Run("an llm node without a model is priced on the default model", func(t *testing.T) {
		projection := costTestMustProject(t, costTestSpec(costTestDailyTrigger, designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM}))

		if !costTestClose(projection.PerNode["draft"], 30*0.018) {
			t.Errorf("expected %v, got %v", 30*0.018, projection.PerNode["draft"])
		}
		if !costTestContainsText(projection.Assumptions, "node draft has no model; priced as claude-opus-5-5") {
			t.Errorf("expected the default model assumption, got %v", projection.Assumptions)
		}
	})
}

// T10 (R13, E18): an unknown model on a node is an unknown price that carries the node id.
func TestProjectMonthlyCostReturnsUnknownModelPriceWithTheNodeID(t *testing.T) {
	spec := costTestSpec(costTestDailyTrigger, designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Model: "tier:smart"})

	projection, err := costTestProject(t, spec)

	unknownModel := costTestRequireUnknownModel(t, err)
	if unknownModel.NodeID != "draft" || unknownModel.Model != "tier:smart" {
		t.Errorf("expected node draft and model tier:smart, got %+v", unknownModel)
	}
	expectedMessage := `no price for model "tier:smart" (node "draft"); known: ` + costTestKnownNames
	if err.Error() != expectedMessage {
		t.Errorf("expected message %q, got %q", expectedMessage, err.Error())
	}
	if !reflect.DeepEqual(projection, sharedmodels.CostProjection{}) {
		t.Errorf("expected an empty projection, got %+v", projection)
	}
}

// T11 (R10, R20, E20): the assumptions come in the fixed order and with the exact texts of section 4.5.
func TestProjectMonthlyCostListsAssumptionsInAFixedOrder(t *testing.T) {
	spec := costTestSpec(costTestDailyTrigger,
		designmodels.SpecNode{ID: "write_post", Kind: designmodels.NodeKindLLM},
		designmodels.SpecNode{ID: "each_row", Kind: designmodels.NodeKindMap},
		designmodels.SpecNode{ID: "researcher", Kind: designmodels.NodeKindAgent, Model: "claude-opus-5-5"},
	)

	projection := costTestMustProject(t, spec)

	expected := []string{
		"runs counted over the 720 hours from 2026-11-28T09:00:00Z in UTC: 30 runs",
		"prices are list prices as of 2026-11-03 from " + costTestSource,
		"each llm call is estimated at 2000 input and 500 output tokens",
		"each agent step is estimated at 4000 input and 800 output tokens",
		"node write_post has no model; priced as claude-opus-5-5",
		"agent node researcher has no step_cap; counted as 10 steps",
		"map node each_row: the nodes it repeats are counted once per run; real cost grows with the number of items",
		"connector and API calls are not priced; api_usd_per_month is 0",
	}
	if !reflect.DeepEqual(projection.Assumptions, expected) {
		t.Errorf("expected assumptions\n%q\ngot\n%q", expected, projection.Assumptions)
	}
	if projection.PricesAsOf != "2026-11-03" || projection.PricesStale {
		t.Errorf("expected prices as of 2026-11-03 and not stale, got %q, %v", projection.PricesAsOf, projection.PricesStale)
	}
	if !costTestClose(projection.PerNode["write_post"], 30*0.018) {
		t.Errorf("a map node must not multiply the cost; got %v", projection.PerNode)
	}
}

// T12 (R11, E23): prices are stale only when the clock is later than prices_as_of plus 365 x 24 hours.
func TestProjectMonthlyCostFlagsPricesOlderThanTheRecheckPeriod(t *testing.T) {
	spec := costTestSpec(costTestDailyTrigger)
	staleAssumption := "prices are older than 365 days; re-check them at " + costTestSource
	testCases := []struct {
		name  string
		now   time.Time
		stale bool
	}{
		{"on the boundary", time.Date(2027, 11, 3, 0, 0, 0, 0, time.UTC), false},
		{"a day later", time.Date(2027, 11, 4, 0, 0, 0, 0, time.UTC), true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			projection, err := costTestServiceWithClock(t, testCase.now).ProjectMonthlyCost(spec, testutil.NewJobSearchIntent())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if projection.PricesStale != testCase.stale {
				t.Errorf("expected PricesStale %v, got %v", testCase.stale, projection.PricesStale)
			}
			lastAssumption := projection.Assumptions[len(projection.Assumptions)-1]
			if testCase.stale != (lastAssumption == staleAssumption) {
				t.Errorf("expected the stale assumption present %v, last assumption is %q", testCase.stale, lastAssumption)
			}
		})
	}
}

// T27 (D08, E14): the service is pure: the spec is not changed and every result is fresh.
func TestProjectMonthlyCostIsPureAndReturnsFreshResults(t *testing.T) {
	spec := costTestSpec(costTestDailyTrigger, designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Model: "tier:fast"})
	before, beforeErr := json.Marshal(spec)
	if beforeErr != nil {
		t.Fatalf("expected the spec to encode, got %v", beforeErr)
	}
	service := costTestNewService(t)
	intent := testutil.NewJobSearchIntent()

	first, firstErr := service.ProjectMonthlyCost(spec, intent)
	first.PerNode["draft"] = 999
	first.Assumptions[0] = "changed by the caller"
	second, secondErr := service.ProjectMonthlyCost(spec, intent)

	if firstErr != nil || secondErr != nil {
		t.Fatalf("expected no errors, got %v and %v", firstErr, secondErr)
	}
	after, afterErr := json.Marshal(spec)
	if afterErr != nil {
		t.Fatalf("expected the spec to encode, got %v", afterErr)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("the spec was changed:\n%s\n%s", before, after)
	}
	if !costTestClose(second.PerNode["draft"], 30*0.00045) || second.Assumptions[0] == "changed by the caller" {
		t.Errorf("expected a fresh result on the second call, got %+v", second)
	}
}

// T28 (R07, R12, E15, E16): the trigger type matches exactly; poll works like schedule.
func TestProjectMonthlyCostMatchesTriggerTypesExactly(t *testing.T) {
	for _, triggerType := range []string{"Schedule", " schedule", "schedule ", "cron"} {
		spec := costTestSpec(designmodels.SpecTrigger{Type: triggerType, Cron: "0 9 * * *", Timezone: "UTC"})

		projection, err := costTestProject(t, spec)

		_ = costTestRequireNotProjectable(t, projection, err, "a "+strconv.Quote(triggerType)+" trigger has no schedule, so runs per month are unknown")
	}

	pollSpec := costTestSpec(designmodels.SpecTrigger{Type: designmodels.SpecTriggerPoll, Every: "every 1 hours", Timezone: "UTC"})
	if projection := costTestMustProject(t, pollSpec); projection.RunsPerMonth != 720 {
		t.Errorf("expected 720 poll runs, got %d", projection.RunsPerMonth)
	}

	emptyPollSpec := costTestSpec(designmodels.SpecTrigger{Type: designmodels.SpecTriggerPoll, Timezone: "UTC"})
	projection, err := costTestProject(t, emptyPollSpec)
	_ = costTestRequireNotProjectable(t, projection, err, `the "poll" trigger has neither cron nor every`)
}

// T29 (R07, E17, E18): a blank cron (even only spaces) falls back to every; a set cron wins over every.
func TestProjectMonthlyCostPrefersCronAndTreatsSpacesAsBlank(t *testing.T) {
	spacesCron := costTestSpec(designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "   ", Every: "every 1 hours", Timezone: "UTC"})
	bothSet := costTestSpec(designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * *", Every: "every 1 hours", Timezone: "UTC"})

	if projection := costTestMustProject(t, spacesCron); projection.RunsPerMonth != 720 {
		t.Errorf("expected the every form (720 runs) for a spaces-only cron, got %d", projection.RunsPerMonth)
	}
	if projection := costTestMustProject(t, bothSet); projection.RunsPerMonth != 30 {
		t.Errorf("expected cron to win (30 runs), got %d", projection.RunsPerMonth)
	}
}

// T30 (R12, E19): an every shorthand that the cron package refuses is not projectable and keeps the cause.
func TestProjectMonthlyCostKeepsTheScheduleErrorOfARefusedEveryForm(t *testing.T) {
	for _, every := range []string{"every 0 minutes", "every banana", "every 7 minutes"} {
		spec := costTestSpec(designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Every: every, Timezone: "UTC"})

		projection, err := costTestProject(t, spec)

		_ = costTestRequireNotProjectable(t, projection, err, "the trigger schedule cannot be read")
		var invalidSchedule *sharederrors.ErrInvalidSchedule
		if !errors.As(err, &invalidSchedule) {
			t.Errorf("%q: expected an ErrInvalidSchedule cause, got %v", every, err)
		}
	}
}

// T31 (R12, R20, E20): an unknown or hostile zone name is refused and shown quoted.
func TestProjectMonthlyCostQuotesAHostileTimeZoneName(t *testing.T) {
	for _, zone := range []string{"Mars/Olympus", "UTC\x1b[31m"} {
		spec := costTestSpec(designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * *", Timezone: zone})

		projection, err := costTestProject(t, spec)

		_ = costTestRequireNotProjectable(t, projection, err, "the time zone cannot be used")
		var invalidZone *sharederrors.ErrInvalidTimeZone
		if !errors.As(err, &invalidZone) {
			t.Errorf("zone %q: expected an ErrInvalidTimeZone cause, got %v", zone, err)
		}
		if strings.ContainsRune(err.Error(), '\x1b') {
			t.Errorf("zone %q: the message must not hold a raw control character: %q", zone, err.Error())
		}
	}
}

// T32 (R07, E21): a schedule that does not fire inside the window gives 0 runs and zero costs, not an error.
func TestProjectMonthlyCostGivesZeroRunsForAScheduleThatDoesNotFireInTheWindow(t *testing.T) {
	spec := costTestSpec(designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 0 29 2 *", Timezone: "UTC"},
		designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Model: "tier:fast"})

	projection := costTestMustProject(t, spec)

	if projection.RunsPerMonth != 0 || projection.TotalUSDPerMonth != 0 || projection.PerNode["draft"] != 0 {
		t.Errorf("expected zero runs and costs, got %+v", projection)
	}
}

// T33 (R07, E22): a schedule that fires every minute stays finite and agrees with the cron package.
func TestProjectMonthlyCostCountsAnEveryMinuteSchedule(t *testing.T) {
	spec := costTestSpec(designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "* * * * *", Timezone: "UTC"},
		designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Model: "tier:fast"})

	projection := costTestMustProject(t, spec)

	expected := costTestExpectedRuns(t, "* * * * *", "UTC", testutil.FixedTime)
	if projection.RunsPerMonth != expected || expected < 43000 {
		t.Errorf("expected %d runs (about 43200), got %d", expected, projection.RunsPerMonth)
	}
	if !costTestClose(projection.TotalUSDPerMonth, float64(expected)*0.00045) {
		t.Errorf("unexpected total %v", projection.TotalUSDPerMonth)
	}
}

// T34 (R07, E23): a fire time exactly at now is left out and one exactly at now + 720 hours is counted.
func TestProjectMonthlyCostWindowExcludesNowAndIncludesTheEnd(t *testing.T) {
	projection := costTestMustProject(t, costTestSpec(costTestDailyTrigger))

	if projection.RunsPerMonth != 30 {
		t.Errorf("expected 30 runs (not 29 or 31) from 09:00 to 09:00 thirty days later, got %d", projection.RunsPerMonth)
	}
}

// T35 (R11, E26): staleness is judged in UTC even when the clock carries another zone.
func TestProjectMonthlyCostJudgesStalenessInUTCForAZonedClock(t *testing.T) {
	plusFive := time.FixedZone("plus5", 5*60*60)
	testCases := []struct {
		name  string
		now   time.Time
		stale bool
	}{
		{"before the UTC boundary", time.Date(2027, 11, 3, 2, 0, 0, 0, plusFive), false},
		{"after the UTC boundary", time.Date(2027, 11, 4, 2, 0, 0, 0, plusFive), true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			projection, err := costTestServiceWithClock(t, testCase.now).ProjectMonthlyCost(costTestSpec(costTestDailyTrigger), testutil.NewJobSearchIntent())

			if err != nil || projection.PricesStale != testCase.stale {
				t.Errorf("expected PricesStale %v, got %v (error %v)", testCase.stale, projection.PricesStale, err)
			}
		})
	}
}

// T36 (R12, E27): a spec with nil nodes gives non-nil PerNode and Assumptions.
func TestProjectMonthlyCostHandlesASpecWithNoNodes(t *testing.T) {
	spec := &designmodels.WorkflowSpec{Trigger: costTestDailyTrigger, Nodes: nil}

	projection := costTestMustProject(t, spec)

	if projection.PerNode == nil || projection.Assumptions == nil || projection.TotalUSDPerMonth != 0 || projection.RunsPerMonth != 30 {
		t.Errorf("unexpected projection %+v", projection)
	}
}

// T37 (R08, E28): a node kind written in another case or not known is ignored, not priced and not an error.
func TestProjectMonthlyCostIgnoresNodesOfOtherKinds(t *testing.T) {
	spec := costTestSpec(costTestDailyTrigger,
		designmodels.SpecNode{ID: "upper", Kind: "LLM", Model: "gpt-x"},
		designmodels.SpecNode{ID: "odd", Kind: "mystery", Model: "gpt-x"},
		designmodels.SpecNode{ID: "none", Kind: ""},
	)

	projection := costTestMustProject(t, spec)

	if len(projection.PerNode) != 0 || projection.TotalUSDPerMonth != 0 {
		t.Errorf("expected nothing priced, got %+v", projection)
	}
}

// T38 (R08, E29): a negative step_cap counts as the default 10 steps and the assumption shows it.
func TestProjectMonthlyCostTreatsANegativeStepCapAsTheDefault(t *testing.T) {
	spec := costTestSpec(costTestDailyTrigger, designmodels.SpecNode{ID: "research", Kind: designmodels.NodeKindAgent, Model: "claude-opus-5-5", StepCap: -1})

	projection := costTestMustProject(t, spec)

	if !costTestClose(projection.PerNode["research"], 30*10*0.032) {
		t.Errorf("expected the default 10 steps, got %v", projection.PerNode["research"])
	}
	if !costTestContainsText(projection.Assumptions, "agent node research has no step_cap; counted as 10 steps") {
		t.Errorf("expected the step_cap assumption, got %v", projection.Assumptions)
	}
}

// T39 (R08, E19, E30): repeated ids add up; a blank id uses nodes[i]; a real id nodes[2] shares that key.
func TestProjectMonthlyCostKeysCostsByNodeIDAndPosition(t *testing.T) {
	spec := costTestSpec(costTestDailyTrigger,
		designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Model: "tier:fast"},
		designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Model: "tier:fast"},
		designmodels.SpecNode{ID: "", Kind: designmodels.NodeKindLLM, Model: "tier:fast"},
		designmodels.SpecNode{ID: "nodes[2]", Kind: designmodels.NodeKindLLM, Model: "tier:fast"},
	)

	projection := costTestMustProject(t, spec)

	perNode := 30 * 0.00045
	if len(projection.PerNode) != 2 || !costTestClose(projection.PerNode["draft"], 2*perNode) || !costTestClose(projection.PerNode["nodes[2]"], 2*perNode) {
		t.Errorf("expected draft and nodes[2] at %v each, got %v", 2*perNode, projection.PerNode)
	}
	if !costTestClose(projection.TotalUSDPerMonth, 4*perNode) {
		t.Errorf("expected total %v, got %v", 4*perNode, projection.TotalUSDPerMonth)
	}
}

// T40 (R13, E31): a padded model name is unknown; a blank node id is named by its position.
func TestProjectMonthlyCostNamesTheNodeOfAnUnknownModelEvenWithoutAnID(t *testing.T) {
	spec := costTestSpec(costTestDailyTrigger,
		designmodels.SpecNode{ID: "ok", Kind: designmodels.NodeKindLLM, Model: "tier:fast"},
		designmodels.SpecNode{ID: "", Kind: designmodels.NodeKindAgent, Model: " claude-opus-5-5"},
	)

	_, err := costTestProject(t, spec)

	unknownModel := costTestRequireUnknownModel(t, err)
	if unknownModel.NodeID != "nodes[1]" || unknownModel.Model != " claude-opus-5-5" {
		t.Errorf("expected node nodes[1] and the padded model, got %+v", unknownModel)
	}
}

// T41 (R20, E33): node ids that are not plain names are quoted in assumptions; plain and long ids are not.
func TestProjectMonthlyCostQuotesUnsafeNodeIDsInAssumptions(t *testing.T) {
	longPlainID := strings.Repeat("a", 300)
	spec := costTestSpec(costTestDailyTrigger,
		designmodels.SpecNode{ID: "a\x1bb", Kind: designmodels.NodeKindLLM},
		designmodels.SpecNode{ID: "café \U0001F600", Kind: designmodels.NodeKindLLM},
		designmodels.SpecNode{ID: longPlainID, Kind: designmodels.NodeKindLLM},
		designmodels.SpecNode{ID: "each\x1brow", Kind: designmodels.NodeKindMap},
	)

	projection := costTestMustProject(t, spec)

	for _, expected := range []string{
		"node " + strconv.Quote("a\x1bb") + " has no model; priced as claude-opus-5-5",
		"node " + strconv.Quote("café \U0001F600") + " has no model; priced as claude-opus-5-5",
		"node " + longPlainID + " has no model; priced as claude-opus-5-5",
		"map node " + strconv.Quote("each\x1brow") + ": the nodes it repeats are counted once per run; real cost grows with the number of items",
	} {
		if !costTestContainsText(projection.Assumptions, expected) {
			t.Errorf("expected the assumption %q in %q", expected, projection.Assumptions)
		}
	}
	for _, assumption := range projection.Assumptions {
		if strings.ContainsRune(assumption, '\x1b') {
			t.Errorf("an assumption holds a raw control character: %q", assumption)
		}
	}
}

// CF-2: a block runtime reads the model of its settings, so that model is priced, whatever the step itself says.
func TestProjectMonthlyCostPricesTheModelInTheSettingsOfABlockStep(t *testing.T) {
	blockStep := func(stepModel string, settingsModel string) designmodels.SpecNode {
		return designmodels.SpecNode{ID: "write", Kind: designmodels.NodeKindLLM, Block: "text.write", Model: stepModel,
			Settings: map[string]any{"prompt": "Write one line.", "model": settingsModel}}
	}
	expected := costTestMustProject(t, costTestSpec(costTestDailyTrigger, blockStep("", "claude-opus-5-5")))

	for name, node := range map[string]designmodels.SpecNode{
		"the step names a cheaper model": blockStep("tier:fast", "claude-opus-5-5"),
		"only the step names a model":    blockStep("claude-opus-5-5", ""),
	} {
		projection := costTestMustProject(t, costTestSpec(costTestDailyTrigger, node))
		if !costTestClose(projection.TotalUSDPerMonth, expected.TotalUSDPerMonth) {
			t.Errorf("%s: expected the Opus price $%v, got $%v", name, expected.TotalUSDPerMonth, projection.TotalUSDPerMonth)
		}
	}
	if strings.Contains(strings.Join(expected.Assumptions, "\n"), "has no model") {
		t.Errorf("the step names a model in its settings, got %v", expected.Assumptions)
	}

	_, err := costTestProject(t, costTestSpec(costTestDailyTrigger, blockStep("tier:fast", "no/such-model")))
	var unknownModel *sharederrors.ErrUnknownModelPrice
	if !errors.As(err, &unknownModel) || unknownModel.NodeID != "write" || unknownModel.Model != "no/such-model" {
		t.Errorf("expected ErrUnknownModelPrice for no/such-model in step write, got %v", err)
	}
}

// CF-2: with the real price table, a scheduled block step on a model without a price is only a warning of L0-08, and a
// dear step next to it still breaks the budget.
func TestCostBudgetRuleWithTheCostServiceWarnsAboutAModelWithoutAPrice(t *testing.T) {
	unpricedStep := designmodels.SpecNode{ID: "write", Kind: designmodels.NodeKindLLM, Block: "text.write",
		Settings: map[string]any{"prompt": "Write one line.", "model": "openrouter/auto"}}
	dearStep := designmodels.SpecNode{ID: "researcher", Kind: designmodels.NodeKindAgent, Model: "claude-opus-5-5", StepCap: 50}
	severitiesOf := func(nodes ...designmodels.SpecNode) []string {
		rule := lintrules.NewCostBudgetRule(costTestNewService(t))
		severities := []string{}
		for _, finding := range rule.Check(types.LintInput{Spec: costTestSpec(costTestDailyTrigger, nodes...), Intent: testutil.NewJobSearchIntent()}) {
			severities = append(severities, finding.NodeID+" "+finding.Severity)
		}
		return severities
	}

	if severities := severitiesOf(unpricedStep); !reflect.DeepEqual(severities, []string{"write warning"}) {
		t.Errorf("expected one warning for write, got %v", severities)
	}
	if severities := severitiesOf(unpricedStep, dearStep); !reflect.DeepEqual(severities, []string{"write warning", "researcher error"}) {
		t.Errorf("expected a warning for write and an error for researcher, got %v", severities)
	}
}
