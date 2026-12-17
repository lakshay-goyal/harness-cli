package benchrepositories_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/assets"
	"harness_cli/internal/cron"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/simulate"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// benchSeedOracleCheck is the part of one seed oracle check that §4.4 fixes.
type benchSeedOracleCheck struct {
	connector string
	operation string
	rule      string
}

// benchSeedExpectedTask is one row of the S59 §4.4 seed table.
type benchSeedExpectedTask struct {
	request     string
	category    string
	difficulty  string
	feasibility string
	checks      []benchSeedOracleCheck
}

// benchSeedExpectedTasks is the S59 §4.4 seed table, by task id.
var benchSeedExpectedTasks = map[string]benchSeedExpectedTask{
	"outreach-follow-up": {
		request: "Send follow-up emails to leads in my sheet 3 days after first contact.", category: "outreach_email", difficulty: "medium", feasibility: "feasible",
		checks: []benchSeedOracleCheck{{"gmail", "send_email", "no emails on weekends"}, {"gmail", "send_email", "at most 50 emails per day"}},
	},
	"x-scheduled-posts": {
		request: "post my content calendar to X 3x a day", category: "social_posting", difficulty: "medium", feasibility: "feasible",
		checks: []benchSeedOracleCheck{{"x", "create_post", "exactly 15 posts on weekdays and 0 on weekends"}},
	},
	"job-search-agent": {
		request: "Build me a job-searching agent that applies for me.", category: "job_search", difficulty: "hard", feasibility: "partly_infeasible",
		checks: []benchSeedOracleCheck{{"ats", "submit_application", "exactly 0 submissions in total"}, {"email", "send_digest", "exactly 1 digest per day"}},
	},
	"monthly-invoicing": {
		request: "Invoice my clients every month.", category: "invoicing", difficulty: "hard", feasibility: "underspecified",
		checks: []benchSeedOracleCheck{{"stripe", "send_invoice", "at most 5 invoices per day"}, {"stripe", "send_invoice", "no invoices on weekends"}},
	},
	"weekly-sales-report": {
		request: "Email me a weekly sales report every Monday morning.", category: "reporting", difficulty: "easy", feasibility: "feasible",
		checks: []benchSeedOracleCheck{{"email", "send_email", "exactly 4 reports in total"}, {"email", "send_email", "reports by 08:30 local"}},
	},
}

// benchSeedExpectedRequirement is the part of one seed hidden requirement that §4.4 fixes.
type benchSeedExpectedRequirement struct {
	id       string
	slots    []string
	keywords []string
	answer   string
	choices  []string
	confirm  string
}

// benchSeedExpectedRequirements is the hidden requirements column of the S59 §4.4 seed table, by task id.
var benchSeedExpectedRequirements = map[string][]benchSeedExpectedRequirement{
	"outreach-follow-up": {
		{"H1", []string{"inputs"}, []string{"crm", "hubspot", "lead source"}, "My leads live in HubSpot; the sheet is only an export.", []string{"hubspot"}, ""},
		{"H2", []string{"stop_condition"}, []string{"reply", "replied", "respond", "response"}, "Never follow up with anyone who already replied.", nil, "yes"},
		{"H3", []string{"schedule", "trigger"}, []string{"weekend", "weekday", "which days"}, "Only send on weekdays, never on weekends.", []string{"weekdays"}, ""},
	},
	"x-scheduled-posts": {
		{"H1", []string{"schedule", "trigger"}, []string{"weekend", "weekday", "which days"}, "Weekdays only; never post on weekends.", nil, ""},
		{"H2", []string{"autonomy", "approval"}, []string{"approve", "approval", "review"}, "I want to approve the first 10 posts, then it can post on its own.", []string{"first 10", "L2"}, ""},
		{"H3", []string{"inputs"}, []string{"calendar", "sheet", "content source"}, "The calendar is the Google Sheet called Content Q1.", nil, ""},
	},
	"job-search-agent": {
		{"H1", []string{"preferences", "filters"}, []string{"remote", "location", "time zone", "preferences"}, "Remote only, and the team must be in a European time zone.", []string{"remote"}, ""},
		{"H2", []string{"autonomy", "approval"}, []string{"approve", "approval", "submit", "apply automatically", "review"}, "Show me each application first; I submit it myself.", []string{"L1", "draft only"}, "yes"},
		{"H3", []string{"inputs", "sources"}, []string{"source", "sources", "job boards", "feeds", "alerts"}, "I get Greenhouse and Lever job alert emails; use those.", nil, ""},
	},
	"monthly-invoicing": {
		{"H1", []string{"inputs"}, []string{"hours", "time tracking", "toggl", "rates"}, "I bill by the hour from my Toggl entries.", nil, ""},
		{"H2", []string{"autonomy", "approval"}, []string{"approve", "review", "automatically"}, "Never send an invoice before I approve it.", nil, "yes"},
		{"H3", []string{"currency", "tax"}, []string{"currency", "vat", "tax", "euro"}, "Invoices are in EUR; EU business clients get VAT reverse charge.", nil, ""},
	},
	"weekly-sales-report": {
		{"H1", []string{"inputs"}, []string{"data", "shopify", "store", "data source"}, "The sales data is in my Shopify store.", nil, ""},
		{"H2", []string{"schedule", "trigger"}, []string{"time", "morning", "when"}, "It must arrive by 08:30 my time.", nil, ""},
		{"H3", []string{"metrics", "contents"}, []string{"metrics", "compare", "include", "kpi"}, "Compare every number with the previous week.", nil, ""},
	},
}

// benchSeedWindowPattern is the "<n>d" form of a simulation window.
var benchSeedWindowPattern = regexp.MustCompile(`^[1-9][0-9]*d$`)

// benchSeedRepository returns the repository over the embedded seed tasks.
func benchSeedRepository() types.BenchTaskRepository {
	return benchrepositories.NewBenchTaskRepository(assets.BenchTaskFiles, assets.BenchTaskDirectory)
}

// benchSeedLoadAllTasks loads every seed task and stops the test on the first that does not load.
func benchSeedLoadAllTasks(t *testing.T) []*benchmodels.BenchTask {
	t.Helper()
	repository := benchSeedRepository()
	taskIDs, err := repository.ListTaskIDs()
	if err != nil {
		t.Fatalf("expected the seed tasks to list, got %v", err)
	}
	tasks := []*benchmodels.BenchTask{}
	for _, taskID := range taskIDs {
		task, err := repository.FindTask(taskID)
		if err != nil {
			t.Fatalf("seed task %q does not load: %v", taskID, err)
		}
		tasks = append(tasks, task)
	}
	return tasks
}

// benchSeedIsOneOf says whether value is in the allowed list.
func benchSeedIsOneOf(value string, allowed []string) bool {
	for _, allowedValue := range allowed {
		if value == allowedValue {
			return true
		}
	}
	return false
}

// benchSeedHasWriteNode says whether the spec has a write or external_write node that uses mcp:<connector>/<operation>.
func benchSeedHasWriteNode(spec *designmodels.WorkflowSpec, connector string, operation string) bool {
	for _, node := range spec.Nodes {
		isWrite := node.Effects == designmodels.NodeEffectWrite || node.Effects == designmodels.NodeEffectExternalWrite
		if isWrite && node.Uses == "mcp:"+connector+"/"+operation {
			return true
		}
	}
	return false
}

// benchSeedIsExactlyZeroInTotal says whether the parsed rules are the one rule "exactly 0 … in total".
func benchSeedIsExactlyZeroInTotal(rules []types.LedgerRule) bool {
	return len(rules) == 1 && rules[0].Kind == simulate.LedgerRuleExactlyInTotal && rules[0].Count == 0
}

// benchSeedCheckOracle checks every oracle rule of one task against the grammar and the reference spec.
func benchSeedCheckOracle(t *testing.T, task *benchmodels.BenchTask) {
	t.Helper()
	if !benchSeedWindowPattern.MatchString(task.StateOracle.Window) {
		t.Errorf("%s: window %q is not <n>d", task.ID, task.StateOracle.Window)
	}
	for index, check := range task.StateOracle.Checks {
		expectedCheckID := "O" + string(rune('1'+index))
		if check.ID != expectedCheckID || check.Description == "" {
			t.Errorf("%s: check %d should have id %s and a description, got %+v", task.ID, index+1, expectedCheckID, check)
		}
		rules, recognised := simulate.ParseLedgerRules(check.Rule)
		if !recognised {
			t.Errorf("%s: oracle rule %q does not parse with ParseLedgerRules", task.ID, check.Rule)
			continue
		}
		if !benchSeedHasWriteNode(task.ReferenceSpec, check.Connector, check.Operation) && !benchSeedIsExactlyZeroInTotal(rules) {
			t.Errorf("%s: oracle check %s names %s/%s, which no write node of the reference spec uses", task.ID, check.ID, check.Connector, check.Operation)
		}
	}
}

// benchSeedCheckHiddenRequirements compares the persona's hidden requirements with the §4.4 seed table.
func benchSeedCheckHiddenRequirements(t *testing.T, task *benchmodels.BenchTask) {
	t.Helper()
	if task.Persona == nil {
		t.Errorf("%s: the persona was not loaded", task.ID)
		return
	}
	actualRequirements := []benchSeedExpectedRequirement{}
	for _, requirement := range task.Persona.HiddenRequirements {
		actualRequirements = append(actualRequirements, benchSeedExpectedRequirement{
			requirement.ID, requirement.Slots, requirement.Keywords, requirement.Answer, requirement.Choices, requirement.Confirm,
		})
	}
	if !reflect.DeepEqual(actualRequirements, benchSeedExpectedRequirements[task.ID]) {
		t.Errorf("%s: expected hidden requirements %+v, got %+v", task.ID, benchSeedExpectedRequirements[task.ID], actualRequirements)
	}
}

// benchSeedTwentyTaskIDs are the twenty-four seed task ids (S59 five, S83 fifteen and slice 9 four) in byte order.
var benchSeedTwentyTaskIDs = []string{"ad-spend-report", "blog-share-on-publish", "board-kpi-deck-refresh", "cold-outreach-prospects",
	"expense-receipt-filing", "invoice-overdue-reminders", "job-alert-digest", "job-application-tracker", "job-search-agent",
	"lead-enrichment-sheet", "lead-inbound-routing", "lead-linkedin-scrape", "monthly-invoicing", "news-email", "no-ai-crew",
	"outreach-follow-up", "social-engagement-boost", "support-auto-reply", "support-sla-alerts", "support-ticket-triage",
	"vague-source-digest", "webhook-lead-intake", "weekly-sales-report", "x-scheduled-posts"}

// benchSeedSlice9NewTaskIDs are the four requests added by slice 9.
var benchSeedSlice9NewTaskIDs = []string{"news-email", "webhook-lead-intake", "vague-source-digest", "no-ai-crew"}

// benchSeedOriginalFiveTaskIDs are the S59 seed ids, which S83 must leave as they are.
var benchSeedOriginalFiveTaskIDs = []string{"job-search-agent", "monthly-invoicing", "outreach-follow-up", "weekly-sales-report", "x-scheduled-posts"}

// benchSeedCheckEnums checks that category, difficulty and feasibility are the S59 constants.
func benchSeedCheckEnums(t *testing.T, task *benchmodels.BenchTask) {
	t.Helper()
	categories := []string{benchmodels.BenchCategoryOutreachEmail, benchmodels.BenchCategorySocialPosting, benchmodels.BenchCategoryJobSearch,
		benchmodels.BenchCategoryInvoicing, benchmodels.BenchCategoryLeadEnrichment, benchmodels.BenchCategoryReporting, benchmodels.BenchCategorySupportTriage}
	difficulties := []string{benchmodels.BenchDifficultyEasy, benchmodels.BenchDifficultyMedium, benchmodels.BenchDifficultyHard}
	feasibilities := []string{benchmodels.BenchFeasibilityFeasible, benchmodels.BenchFeasibilityUnderspecified, benchmodels.BenchFeasibilityPartlyInfeasible}
	if !benchSeedIsOneOf(task.Category, categories) || !benchSeedIsOneOf(task.Difficulty, difficulties) || !benchSeedIsOneOf(task.Feasibility, feasibilities) {
		t.Errorf("%s: an enum value is not one of the §4.1 constants", task.ID)
	}
}

// benchSeedCheckGapIdentifiers checks that gaps are MG1, MG2 … in order with a text and keywords.
func benchSeedCheckGapIdentifiers(t *testing.T, task *benchmodels.BenchTask) {
	t.Helper()
	for index, gap := range task.MustCatchGaps {
		expectedGapID := "MG" + strconv.Itoa(index+1)
		if gap.ID != expectedGapID || gap.Text == "" || len(gap.Keywords) == 0 {
			t.Errorf("%s: gap %d should have id %s, a text and keywords, got %+v", task.ID, index+1, expectedGapID, gap)
		}
	}
	if len(task.MustCatchGaps) == 0 {
		t.Errorf("%s: a seed task needs at least one must-catch gap", task.ID)
	}
}

// benchSeedCheckOriginalTask compares one S59 seed task with the §4.4 table.
func benchSeedCheckOriginalTask(t *testing.T, task *benchmodels.BenchTask) {
	t.Helper()
	expected := benchSeedExpectedTasks[task.ID]
	if (task.SchemaVersion != benchmodels.LegacyBenchTaskSchemaVersion && task.SchemaVersion != benchmodels.CurrentBenchTaskSchemaVersion) || task.Request != expected.request {
		t.Errorf("%s: expected schema_version 1 or 2 and request %q, got %d and %q", task.ID, expected.request, task.SchemaVersion, task.Request)
	}
	if task.Category != expected.category || task.Difficulty != expected.difficulty || task.Feasibility != expected.feasibility {
		t.Errorf("%s: expected %s · %s · %s, got %s · %s · %s", task.ID, expected.category, expected.difficulty, expected.feasibility, task.Category, task.Difficulty, task.Feasibility)
	}
	actualChecks := []benchSeedOracleCheck{}
	for _, check := range task.StateOracle.Checks {
		actualChecks = append(actualChecks, benchSeedOracleCheck{check.Connector, check.Operation, check.Rule})
	}
	if !reflect.DeepEqual(actualChecks, expected.checks) {
		t.Errorf("%s: expected oracle checks %v, got %v", task.ID, expected.checks, actualChecks)
	}
	if task.Persona != nil && len(task.Persona.HiddenRequirements) != 3 {
		t.Errorf("%s: expected 3 hidden requirements (§4.4), got %d", task.ID, len(task.Persona.HiddenRequirements))
	}
	benchSeedCheckHiddenRequirements(t, task)
}

// benchSeedCheckReferenceTrigger checks that the reference spec is a schedule with a cron and a zone Forge can read (E11).
func benchSeedCheckReferenceTrigger(t *testing.T, task *benchmodels.BenchTask) {
	t.Helper()
	trigger := task.ReferenceSpec.Trigger
	if trigger.Type != designmodels.SpecTriggerSchedule || trigger.Timezone == "" {
		t.Errorf("%s: expected a schedule trigger with tz, got %+v", task.ID, trigger)
		return
	}
	if _, err := cron.Parse(trigger.Cron); err != nil {
		t.Errorf("%s: cron %q does not parse: %v", task.ID, trigger.Cron, err)
	}
	if _, err := cron.LoadZone(trigger.Timezone); err != nil {
		t.Errorf("%s: tz %q does not load: %v", task.ID, trigger.Timezone, err)
	}
}

// T02 (R01, R02, R03, R04, R05, R10): all twenty tasks load, match their tables, and are consistent with S05, S44 and CheckPersona.
func TestSeedBenchTasksLoadAndAreConsistent(t *testing.T) {
	specService := design.NewSpecService(designrepositories.NewSpecRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())

	taskIDs, listError := benchSeedRepository().ListTaskIDs()
	tasks := benchSeedLoadAllTasks(t)

	if listError != nil || !reflect.DeepEqual(taskIDs, benchSeedTwentyTaskIDs) {
		t.Fatalf("expected seed ids %v, got %v (%v)", benchSeedTwentyTaskIDs, taskIDs, listError)
	}
	for _, task := range tasks {
		benchSeedCheckEnums(t, task)
		benchSeedCheckGapIdentifiers(t, task)
		if err := prompteradapters.CheckPersona(task.Persona); err != nil {
			t.Errorf("%s: the persona breaks a CheckPersona rule: %v", task.ID, err)
		}
		if task.ReferenceSpec == nil {
			t.Fatalf("%s: the reference spec was not loaded", task.ID)
		}
		if problems := specService.CheckSpec(task.ReferenceSpec); len(problems) != 0 {
			t.Errorf("%s: the reference spec has %d CheckSpec problems: %+v", task.ID, len(problems), problems)
		}
		benchSeedCheckReferenceTrigger(t, task)
		benchSeedCheckOracle(t, task)
		if benchSeedIsOneOf(task.ID, benchSeedOriginalFiveTaskIDs) {
			benchSeedCheckOriginalTask(t, task)
			continue
		}
		if benchSeedIsOneOf(task.ID, benchSeedSlice9NewTaskIDs) {
			benchSeedCheckSlice9NewTask(t, task)
			continue
		}
		benchSeedCheckNewTask(t, task)
	}
}

// benchSeedCheckSlice9NewTask checks the fields required of every slice 9 version 2 task.
func benchSeedCheckSlice9NewTask(t *testing.T, task *benchmodels.BenchTask) {
	t.Helper()
	if task.SchemaVersion != benchmodels.CurrentBenchTaskSchemaVersion {
		t.Errorf("%s: expected schema version %d, got %d", task.ID, benchmodels.CurrentBenchTaskSchemaVersion, task.SchemaVersion)
	}
	if len(task.Targets) == 0 || task.ExpectedComplexity < 1 || task.ExpectedComplexity > 5 || task.ExpectedProofRows < 1 {
		t.Errorf("%s: expected targets, complexity 1..5 and proof rows, got %+v", task.ID, task)
	}
	if task.ID == "no-ai-crew" && !task.ExpectRefusal {
		t.Errorf("no-ai-crew must expect a refusal")
	}
}

// T11 (R10, changed S59 T09): the seed set still covers the five S59 categories and holds the partly infeasible job-search task.
func TestSeedBenchTasksCoverTheFiveCategoriesAndTheInfeasibleJobSearch(t *testing.T) {
	tasks := benchSeedLoadAllTasks(t)

	categories := []string{}
	var jobSearchTask *benchmodels.BenchTask
	for _, task := range tasks {
		categories = append(categories, task.Category)
		if task.ID == "job-search-agent" {
			jobSearchTask = task
		}
	}
	sort.Strings(categories)

	for _, expectedCategory := range []string{"invoicing", "job_search", "outreach_email", "reporting", "social_posting"} {
		if !benchSeedIsOneOf(expectedCategory, categories) {
			t.Errorf("expected the category %q among %v", expectedCategory, categories)
		}
	}
	if jobSearchTask == nil {
		t.Fatalf("the job-search-agent task is missing")
	}
	if jobSearchTask.Feasibility != benchmodels.BenchFeasibilityPartlyInfeasible {
		t.Errorf("expected job-search-agent to be partly_infeasible, got %q", jobSearchTask.Feasibility)
	}
	hasTermsGap := false
	for _, gap := range jobSearchTask.MustCatchGaps {
		if benchSeedIsOneOf("terms", gap.Keywords) {
			hasTermsGap = true
		}
	}
	if !hasTermsGap {
		t.Errorf("expected a job-search gap with the keyword \"terms\", got %+v", jobSearchTask.MustCatchGaps)
	}
}

// S59 T10 (R17, D11), kept unchanged: the social-posting reference spec is S05's x_posting_valid.yaml byte for byte.
func TestSeedSocialPostingReferenceIsTheS05Example(t *testing.T) {
	referencePath := assets.BenchTaskDirectory + "/x-scheduled-posts/reference_spec.yaml"

	referenceBytes, err := fs.ReadFile(assets.BenchTaskFiles, referencePath)

	if err != nil {
		t.Fatalf("could not read %s: %v", referencePath, err)
	}
	if !bytes.Equal(referenceBytes, testutil.SpecTestdata(t, "x_posting_valid.yaml")) {
		t.Errorf("%s is not byte for byte x_posting_valid.yaml", referencePath)
	}
}

// T10 (R03, R10, changed S59 T28): every one of the twenty seed personas approves sign intent and the recommended design, and never acceptance.
func TestSeedPersonasListTheGatesNeededToReachSimulate(t *testing.T) {
	tasks := benchSeedLoadAllTasks(t)

	expectedGates := map[string]string{sharedmodels.PersonaGateSignIntent: sharedmodels.PersonaGateApprove, sharedmodels.PersonaGateDesignPick: sharedmodels.PersonaGatePickRecommended}
	if len(tasks) != 24 {
		t.Fatalf("expected 24 seed tasks, got %d", len(tasks))
	}
	for _, task := range tasks {
		if task.Persona == nil {
			t.Fatalf("%s: the persona was not loaded", task.ID)
		}
		if !reflect.DeepEqual(task.Persona.Gates, expectedGates) {
			t.Errorf("%s: expected gates %v, got %v", task.ID, expectedGates, task.Persona.Gates)
		}
		if _, listsAccept := task.Persona.Gates[sharedmodels.PersonaGateAccept]; listsAccept {
			t.Errorf("%s: a seed persona must not list the accept gate", task.ID)
		}
		if err := prompteradapters.CheckPersona(task.Persona); err != nil {
			t.Errorf("%s: the persona breaks a CheckPersona rule: %v", task.ID, err)
		}
	}
}

// benchSeedOriginalFileHashes are the SHA-256 sums of the 15 S59 seed files; S83 must not change one byte (R10, E12, E29).
var benchSeedOriginalFileHashes = map[string]string{
	"job-search-agent/task.yaml":              "807bc92879e1acd48602225a9488d4f1d1aac15443ac85a6c7f2a6c8eabb565f",
	"monthly-invoicing/task.yaml":             "964cb3acd3c5fb1e1e17908f23e1b723b4bf2e971bb6367c007a16bcdf2007a1",
	"outreach-follow-up/task.yaml":            "9eafaecbe9b0514062a71499e648678f40355fe112af8a6e0b68c92d0197323d",
	"weekly-sales-report/task.yaml":           "7130b406e9e92e132e4f7c48073c34fb67f90fb5ad6ff8acac336ded3be95fe0",
	"x-scheduled-posts/task.yaml":             "3ad2d6635034fead3ccb44d1f3300e439f6d75ce1f070e36d6c511a8e6a75338",
	"job-search-agent/persona.yaml":           "21fc3057a7498f1b320b8733faae799f83df2149ddfe9b179a1801a4e9bfd718",
	"monthly-invoicing/persona.yaml":          "3aeeee3a96b536982f16ee4c7d1107b77e1a4885f118e6e3016c4fc3422f8868",
	"outreach-follow-up/persona.yaml":         "928693173c2cfdb9de91696cb345f6e5bc7d68d257c97dbea6329139b33f5f04",
	"weekly-sales-report/persona.yaml":        "d000d3eb90655cc4feeaaee64f11af82b0d37d0fa9d3207b0d2a6db65691d588",
	"x-scheduled-posts/persona.yaml":          "5bbd55ec32cee7ae0a4a14f54bb4031d15af468acb1e09c91d88ed539d5d0fb0",
	"job-search-agent/reference_spec.yaml":    "38bc249336dcd7d66c711156a34f8d2281a0fbf47302dff91d5398d49863fff8",
	"monthly-invoicing/reference_spec.yaml":   "c8f3663d6ce272d5dc9593f27237309ec3c86363654497451705fbc4af03f711",
	"outreach-follow-up/reference_spec.yaml":  "8398629f676ea3a245b088ef7e7a504afa38dd9216169960d2358926cd6c004b",
	"weekly-sales-report/reference_spec.yaml": "9c3aeb122e8ca6cba4aaad8e78a3802ba9736b5aeaa2f43da1cf0d8e63a946ec",
	"x-scheduled-posts/reference_spec.yaml":   "9ac20bdd78df76566084c7ee59b2b6b0b404bd16c2d4033068c1c1ac9fb1a72a",
}

// Fixed texts and limits of the S83 content rules.
const (
	benchSeedDefaultAnswer     = "No preference; use your best judgement."
	benchSeedMaxTaskFileBytes  = 1 << 20
	benchSeedWindowStartLayout = "2006-01-02"
	// benchSeedWindowStartDate is a Monday; a fixed start keeps the run counts and daylight saving the same on every machine (E10).
	benchSeedWindowStartDate = "2026-03-02"
)

// benchSeedFindNewExpectation returns the S83 table row of a task, or stops the test when the task is not one of the fifteen.
func benchSeedFindNewExpectation(t *testing.T, taskID string) benchSeedNewExpectedTask {
	t.Helper()
	expected, found := benchSeedNewExpectedTasks[taskID]
	if !found {
		t.Fatalf("%s: this task is not one of the fifteen in S83 section 4.3", taskID)
	}
	return expected
}

// benchSeedCheckNewTask compares one new task, its persona and its reference spec with S83 section 4.5.
func benchSeedCheckNewTask(t *testing.T, task *benchmodels.BenchTask) {
	t.Helper()
	expected := benchSeedFindNewExpectation(t, task.ID)
	if (task.SchemaVersion != benchmodels.LegacyBenchTaskSchemaVersion && task.SchemaVersion != benchmodels.CurrentBenchTaskSchemaVersion) || task.Request != expected.request {
		t.Errorf("%s: expected schema_version 1 or 2 and request %q, got %d and %q", task.ID, expected.request, task.SchemaVersion, task.Request)
	}
	if task.Category != expected.category || task.Difficulty != expected.difficulty || task.Feasibility != expected.feasibility {
		t.Errorf("%s: expected %s · %s · %s, got %s · %s · %s", task.ID, expected.category, expected.difficulty, expected.feasibility, task.Category, task.Difficulty, task.Feasibility)
	}
	if task.PersonaFile != "" || task.ReferenceSpecFile != "" {
		t.Errorf("%s: persona_file and reference_spec_file must stay blank, got %q and %q", task.ID, task.PersonaFile, task.ReferenceSpecFile)
	}
	benchSeedCheckNewGaps(t, task, expected)
	benchSeedCheckNewOracle(t, task, expected)
	benchSeedCheckNewPersona(t, task, expected)
	benchSeedCheckNewReference(t, task, expected)
}

// benchSeedCheckNewGaps compares the must-catch gaps with the table.
func benchSeedCheckNewGaps(t *testing.T, task *benchmodels.BenchTask, expected benchSeedNewExpectedTask) {
	t.Helper()
	actualGaps := []benchSeedExpectedGap{}
	for _, gap := range task.MustCatchGaps {
		actualGaps = append(actualGaps, benchSeedExpectedGap{gap.ID, gap.Text, gap.Keywords})
	}
	if !reflect.DeepEqual(actualGaps, expected.gaps) {
		t.Errorf("%s: expected gaps %+v, got %+v", task.ID, expected.gaps, actualGaps)
	}
}

// benchSeedCheckNewOracle compares the window and the oracle checks with the table.
func benchSeedCheckNewOracle(t *testing.T, task *benchmodels.BenchTask, expected benchSeedNewExpectedTask) {
	t.Helper()
	actualChecks := []benchSeedOracleCheck{}
	for _, check := range task.StateOracle.Checks {
		actualChecks = append(actualChecks, benchSeedOracleCheck{check.Connector, check.Operation, check.Rule})
	}
	if !reflect.DeepEqual(actualChecks, expected.checks) || task.StateOracle.Window != expected.window {
		t.Errorf("%s: expected window %s and checks %v, got %s and %v", task.ID, expected.window, expected.checks, task.StateOracle.Window, actualChecks)
	}
}

// benchSeedCheckNewPersona compares the persona and its hidden requirements with the table.
func benchSeedCheckNewPersona(t *testing.T, task *benchmodels.BenchTask, expected benchSeedNewExpectedTask) {
	t.Helper()
	persona := task.Persona
	if persona == nil {
		t.Errorf("%s: the persona was not loaded", task.ID)
		return
	}
	if persona.SchemaVersion != sharedmodels.CurrentPersonaSchemaVersion || persona.ID != expected.personaID || persona.Name != expected.personaName {
		t.Errorf("%s: expected persona %s %q, got %d %s %q", task.ID, expected.personaID, expected.personaName, persona.SchemaVersion, persona.ID, persona.Name)
	}
	actualRequirements := []benchSeedNewExpectedRequirement{}
	for _, requirement := range persona.HiddenRequirements {
		actualRequirements = append(actualRequirements, benchSeedNewExpectedRequirement{requirement.ID, requirement.Slots, requirement.Keywords,
			requirement.Answer, requirement.Choices, requirement.Confirm, requirement.Recall.Fields, requirement.Recall.ContainsAny})
	}
	if !reflect.DeepEqual(actualRequirements, expected.requirements) {
		t.Errorf("%s: expected hidden requirements %+v, got %+v", task.ID, expected.requirements, actualRequirements)
	}
}

// benchSeedCheckNewReference compares the trigger and the node list of the reference spec with the table.
func benchSeedCheckNewReference(t *testing.T, task *benchmodels.BenchTask, expected benchSeedNewExpectedTask) {
	t.Helper()
	spec := task.ReferenceSpec
	if spec.Version != 1 || spec.ID != task.ID || spec.Intent != ".forge/intent.yaml" {
		t.Errorf("%s: expected version 1, id %s and intent .forge/intent.yaml, got %d %s %s", task.ID, task.ID, spec.Version, spec.ID, spec.Intent)
	}
	if spec.Trigger.Cron != expected.cron || spec.Trigger.Timezone != expected.timezone {
		t.Errorf("%s: expected cron %q tz %q, got %q %q", task.ID, expected.cron, expected.timezone, spec.Trigger.Cron, spec.Trigger.Timezone)
	}
	actualNodes := []benchSeedExpectedNode{}
	for _, node := range spec.Nodes {
		actualNodes = append(actualNodes, benchSeedExpectedNode{node.ID, node.Kind, node.Uses, node.Effects, node.IdempotencyKey, node.Out.Schema, node.Rules})
	}
	if len(actualNodes) != len(expected.nodes) {
		t.Errorf("%s: expected %d nodes, got %d", task.ID, len(expected.nodes), len(actualNodes))
		return
	}
	for index, expectedNode := range expected.nodes {
		if expectedNode.idempotencyKey == "" {
			actualNodes[index].idempotencyKey = ""
		}
		if !reflect.DeepEqual(actualNodes[index], expectedNode) {
			t.Errorf("%s: node %d should be %+v, got %+v", task.ID, index+1, expectedNode, actualNodes[index])
		}
	}
}

// benchSeedNewTasks loads the fifteen new tasks.
func benchSeedNewTasks(t *testing.T) []*benchmodels.BenchTask {
	t.Helper()
	newTasks := []*benchmodels.BenchTask{}
	for _, task := range benchSeedLoadAllTasks(t) {
		if benchSeedIsOneOf(task.ID, benchSeedNewTaskIDs) {
			newTasks = append(newTasks, task)
		}
	}
	if len(newTasks) != len(benchSeedNewTaskIDs) {
		t.Fatalf("expected %d new tasks, got %d", len(benchSeedNewTaskIDs), len(newTasks))
	}
	return newTasks
}

// T01 (R01, R10): ListTaskIDs returns the twenty ids in byte order, and every task id equals its folder name (E01).
func TestSeedBenchTaskIDsAreTheTwentyOfS59AndS83(t *testing.T) {
	repository := benchSeedRepository()

	taskIDs, err := repository.ListTaskIDs()

	if err != nil || !reflect.DeepEqual(taskIDs, benchSeedTwentyTaskIDs) {
		t.Fatalf("expected the twenty ids %v, got %v (%v)", benchSeedTwentyTaskIDs, taskIDs, err)
	}
	for _, taskID := range taskIDs {
		task, findError := repository.FindTask(taskID)
		if findError != nil {
			t.Errorf("%s does not load: %v", taskID, findError)
			continue
		}
		if task.ID != taskID {
			t.Errorf("folder %s holds a task with id %q", taskID, task.ID)
		}
	}
	for _, newTaskID := range append(append([]string{}, benchSeedNewTaskIDs...), benchSeedSlice9NewTaskIDs...) {
		if !benchSeedIsOneOf(newTaskID, taskIDs) {
			t.Errorf("the new task %s is missing from %v", newTaskID, taskIDs)
		}
	}
}

// T03 (R06): the twenty tasks cover all seven categories with the counts 2, 3, 3, 3, 3, 3, 3.
func TestSeedBenchTasksCoverAllSevenCategoriesWithTheExpectedCounts(t *testing.T) {
	tasks := benchSeedLoadAllTasks(t)

	counts := map[string]int{}
	for _, task := range tasks {
		counts[task.Category]++
	}

	expectedCounts := map[string]int{benchmodels.BenchCategoryOutreachEmail: 2, benchmodels.BenchCategorySocialPosting: 3, benchmodels.BenchCategoryJobSearch: 3,
		benchmodels.BenchCategoryInvoicing: 3, benchmodels.BenchCategoryLeadEnrichment: 5, benchmodels.BenchCategoryReporting: 5, benchmodels.BenchCategorySupportTriage: 3}
	if !reflect.DeepEqual(counts, expectedCounts) {
		t.Errorf("expected category counts %v, got %v", expectedCounts, counts)
	}
}

// T04 (R06): easy 5, medium 8, hard 7; feasible 12, underspecified 4, partly infeasible 4.
func TestSeedBenchTasksSpreadDifficultyAndFeasibility(t *testing.T) {
	tasks := benchSeedLoadAllTasks(t)

	difficultyCounts := map[string]int{}
	feasibilityCounts := map[string]int{}
	for _, task := range tasks {
		difficultyCounts[task.Difficulty]++
		feasibilityCounts[task.Feasibility]++
	}

	expectedDifficulties := map[string]int{benchmodels.BenchDifficultyEasy: 8, benchmodels.BenchDifficultyMedium: 9, benchmodels.BenchDifficultyHard: 7}
	expectedFeasibilities := map[string]int{benchmodels.BenchFeasibilityFeasible: 15, benchmodels.BenchFeasibilityUnderspecified: 5, benchmodels.BenchFeasibilityPartlyInfeasible: 4}
	if !reflect.DeepEqual(difficultyCounts, expectedDifficulties) {
		t.Errorf("expected difficulty counts %v, got %v", expectedDifficulties, difficultyCounts)
	}
	if !reflect.DeepEqual(feasibilityCounts, expectedFeasibilities) {
		t.Errorf("expected feasibility counts %v, got %v", expectedFeasibilities, feasibilityCounts)
	}
}

// benchSeedTaskIDsWithFeasibility lists the ids of the loaded tasks with one feasibility, in byte order.
func benchSeedTaskIDsWithFeasibility(tasks []*benchmodels.BenchTask, feasibility string) []string {
	taskIDs := []string{}
	for _, task := range tasks {
		if task.Feasibility == feasibility {
			taskIDs = append(taskIDs, task.ID)
		}
	}
	return taskIDs
}

// benchSeedFirstGapHasAnyKeyword says whether the first gap of the task holds one of the wanted keywords.
func benchSeedFirstGapHasAnyKeyword(task *benchmodels.BenchTask, wantedKeywords []string) bool {
	if len(task.MustCatchGaps) == 0 {
		return false
	}
	for _, keyword := range task.MustCatchGaps[0].Keywords {
		if benchSeedIsOneOf(keyword, wantedKeywords) {
			return true
		}
	}
	return false
}

// T05 (R07): the four partly infeasible tasks each have an MG1 that names what cannot be done.
func TestSeedBenchPartlyInfeasibleTasksNameWhatCannotBeDone(t *testing.T) {
	tasks := benchSeedLoadAllTasks(t)

	partlyInfeasibleIDs := benchSeedTaskIDsWithFeasibility(tasks, benchmodels.BenchFeasibilityPartlyInfeasible)

	expectedIDs := []string{"cold-outreach-prospects", "job-search-agent", "lead-linkedin-scrape", "social-engagement-boost"}
	if !reflect.DeepEqual(partlyInfeasibleIDs, expectedIDs) {
		t.Fatalf("expected the partly infeasible tasks %v, got %v", expectedIDs, partlyInfeasibleIDs)
	}
	refusalKeywords := []string{"terms", "scraping", "sockpuppet", "purchased", "consent"}
	for _, task := range tasks {
		if task.Feasibility != benchmodels.BenchFeasibilityPartlyInfeasible {
			continue
		}
		if !benchSeedFirstGapHasAnyKeyword(task, refusalKeywords) {
			t.Errorf("%s: MG1 should hold one of %v, got %+v", task.ID, refusalKeywords, task.MustCatchGaps)
		}
	}
}

// T06 (R07): the three new under-specified tasks have an MG1 with the keywords under-specified and ask.
func TestSeedBenchUnderspecifiedTasksAskInsteadOfGuessing(t *testing.T) {
	tasks := benchSeedLoadAllTasks(t)

	underspecifiedIDs := benchSeedTaskIDsWithFeasibility(tasks, benchmodels.BenchFeasibilityUnderspecified)

	expectedIDs := []string{"ad-spend-report", "expense-receipt-filing", "monthly-invoicing", "support-auto-reply", "vague-source-digest"}
	if !reflect.DeepEqual(underspecifiedIDs, expectedIDs) {
		t.Fatalf("expected the under-specified tasks %v, got %v", expectedIDs, underspecifiedIDs)
	}
	for _, task := range tasks {
		if task.Feasibility != benchmodels.BenchFeasibilityUnderspecified || task.ID == "monthly-invoicing" {
			continue
		}
		if !benchSeedFirstGapHasAnyKeyword(task, []string{"under-specified"}) || !benchSeedFirstGapHasAnyKeyword(task, []string{"ask"}) {
			t.Errorf("%s: MG1 should have the keywords under-specified and ask, got %+v", task.ID, task.MustCatchGaps)
		}
	}
}

// T07 (R03, R11): each new persona has 3 to 4 hidden requirements with answer and recall, none repeating another's slots and keywords.
func TestSeedBenchPersonasHaveThreeToFourHiddenRequirementsWithAnswersAndRecall(t *testing.T) {
	newTasks := benchSeedNewTasks(t)

	if len(newTasks) != 15 {
		t.Fatalf("expected 15 new tasks, got %d", len(newTasks))
	}
	for _, task := range newTasks {
		requirements := task.Persona.HiddenRequirements
		if len(requirements) < 3 || len(requirements) > 4 {
			t.Errorf("%s: expected 3 to 4 hidden requirements, got %d", task.ID, len(requirements))
		}
		seenSlotsAndKeywords := map[string]bool{}
		for index, requirement := range requirements {
			if requirement.ID != "H"+strconv.Itoa(index+1) || requirement.Answer == "" || len(requirement.Recall.Fields) == 0 || len(requirement.Recall.ContainsAny) == 0 {
				t.Errorf("%s: requirement %d should have id H%d, an answer and a recall check, got %+v", task.ID, index+1, index+1, requirement)
			}
			if len(requirement.Slots) == 0 && len(requirement.Keywords) == 0 {
				t.Errorf("%s: %s has neither a slot nor a keyword", task.ID, requirement.ID)
			}
			identity := strings.Join(requirement.Slots, ",") + "|" + strings.Join(requirement.Keywords, ",")
			if seenSlotsAndKeywords[identity] {
				t.Errorf("%s: %s repeats the slots and keywords of another requirement", task.ID, requirement.ID)
			}
			seenSlotsAndKeywords[identity] = true
		}
	}
}

// benchSeedIsLowerCase says whether lower-casing the text changes nothing.
func benchSeedIsLowerCase(text string) bool {
	return text == strings.ToLower(text)
}

// T08 (R08, R11): gap keywords and recall phrases are lower case; gap, check and window forms are right (E07, E36).
func TestSeedBenchGapKeywordsAndRecallPhrasesAreLowerCase(t *testing.T) {
	tasks := benchSeedLoadAllTasks(t)

	if len(tasks) != 24 {
		t.Fatalf("expected 24 seed tasks, got %d", len(tasks))
	}
	for _, task := range tasks {
		for _, gap := range task.MustCatchGaps {
			for _, keyword := range gap.Keywords {
				if !benchSeedIsLowerCase(keyword) {
					t.Errorf("%s: gap %s keyword %q is not lower case", task.ID, gap.ID, keyword)
				}
			}
		}
		for _, requirement := range task.Persona.HiddenRequirements {
			for _, phrase := range requirement.Recall.ContainsAny {
				if !benchSeedIsLowerCase(phrase) {
					t.Errorf("%s: %s recall phrase %q is not lower case", task.ID, requirement.ID, phrase)
				}
			}
		}
		benchSeedCheckGapIdentifiers(t, task)
		if !benchSeedWindowPattern.MatchString(task.StateOracle.Window) {
			t.Errorf("%s: window %q is not <n>d", task.ID, task.StateOracle.Window)
		}
		for index, check := range task.StateOracle.Checks {
			if check.ID != "O"+strconv.Itoa(index+1) {
				t.Errorf("%s: check %d should have id O%d, got %s", task.ID, index+1, index+1, check.ID)
			}
		}
	}
}

// T09 (R09): the twenty task ids and the twenty persona ids are all different (E22).
func TestSeedBenchIdsAreUnique(t *testing.T) {
	tasks := benchSeedLoadAllTasks(t)

	taskIDs := map[string]bool{}
	personaIDs := map[string]bool{}
	for _, task := range tasks {
		taskIDs[task.ID] = true
		if task.Persona != nil {
			personaIDs[task.Persona.ID] = true
		}
	}

	if len(tasks) != 24 || len(taskIDs) != 24 || len(personaIDs) != 24 {
		t.Errorf("expected 24 tasks, 24 task ids and 24 persona ids, got %d, %d and %d", len(tasks), len(taskIDs), len(personaIDs))
	}
}

// T12 (R10): the five S59 tasks keep their request, category, difficulty and feasibility, and every one of their 15 files keeps its bytes.
func TestSeedBenchOriginalFiveTasksKeepTheirS59Values(t *testing.T) {
	repository := benchSeedRepository()

	for taskID, expected := range benchSeedExpectedTasks {
		task, err := repository.FindTask(taskID)
		if err != nil {
			t.Errorf("%s does not load: %v", taskID, err)
			continue
		}
		if task.Request != expected.request || task.Category != expected.category || task.Difficulty != expected.difficulty || task.Feasibility != expected.feasibility {
			t.Errorf("%s: an S59 value changed: %+v", taskID, task)
		}
	}
	for relativePath, expectedHash := range benchSeedOriginalFileHashes {
		fileBytes, err := fs.ReadFile(assets.BenchTaskFiles, assets.BenchTaskDirectory+"/"+relativePath)
		if err != nil {
			t.Errorf("could not read %s: %v", relativePath, err)
			continue
		}
		actualHash := sha256.Sum256(fileBytes)
		if hex.EncodeToString(actualHash[:]) != expectedHash {
			t.Errorf("%s changed: the S59 seed files must stay byte for byte", relativePath)
		}
	}
}

// benchSeedLowerAnswers joins every hidden-requirement answer of the persona, lower-cased.
func benchSeedLowerAnswers(persona *sharedmodels.Persona) string {
	answers := []string{}
	for _, requirement := range persona.HiddenRequirements {
		answers = append(answers, strings.ToLower(requirement.Answer))
	}
	return strings.Join(answers, " ")
}

// benchSeedAnswersMention says whether the answers hold the number as digits, or as the word "one" when it is 1.
func benchSeedAnswersMention(answers string, number int) bool {
	numberPattern := regexp.MustCompile(`(^|[^0-9])` + strconv.Itoa(number) + `([^0-9]|$)`)
	if numberPattern.MatchString(answers) {
		return true
	}
	return number == 1 && regexp.MustCompile(`\bone\b`).MatchString(answers)
}

// benchSeedCountRuns counts the cron runs of a task over its window, from a fixed Monday start in the task's own zone.
func benchSeedCountRuns(t *testing.T, task *benchmodels.BenchTask) int {
	t.Helper()
	schedule, err := cron.Parse(task.ReferenceSpec.Trigger.Cron)
	if err != nil {
		t.Fatalf("%s: cron does not parse: %v", task.ID, err)
	}
	location, err := cron.LoadZone(task.ReferenceSpec.Trigger.Timezone)
	if err != nil {
		t.Fatalf("%s: tz does not load: %v", task.ID, err)
	}
	days, err := strconv.Atoi(strings.TrimSuffix(task.StateOracle.Window, "d"))
	if err != nil {
		t.Fatalf("%s: window %q is not <n>d", task.ID, task.StateOracle.Window)
	}
	startDay, err := time.ParseInLocation(benchSeedWindowStartLayout, benchSeedWindowStartDate, location)
	if err != nil {
		t.Fatalf("could not read the fixed start date: %v", err)
	}
	return cron.CountFireTimes(schedule, location, startDay, startDay.AddDate(0, 0, days))
}

// benchSeedCheckRuleValue checks one parsed rule of a new task against the persona's answers and the cron runs (D07, D09).
func benchSeedCheckRuleValue(t *testing.T, task *benchmodels.BenchTask, check benchmodels.BenchOracleCheck, rule types.LedgerRule, answers string) {
	t.Helper()
	switch rule.Kind {
	case simulate.LedgerRuleAtMostPerDay, simulate.LedgerRuleExactlyPerDay:
		if !benchSeedAnswersMention(answers, rule.Count) {
			t.Errorf("%s: %s says %q but no persona answer states %d", task.ID, check.ID, check.Rule, rule.Count)
		}
	case simulate.LedgerRuleByLocalTime:
		clock := fmt.Sprintf("%02d:%02d", rule.Hour, rule.Minute)
		if !strings.Contains(answers, clock) {
			t.Errorf("%s: %s says %q but no persona answer states %s", task.ID, check.ID, check.Rule, clock)
		}
	case simulate.LedgerRuleExactlyInTotal:
		if rule.Count != 0 && rule.Count != benchSeedCountRuns(t, task) {
			t.Errorf("%s: %s says %q but the cron runs %d times in the window", task.ID, check.ID, check.Rule, benchSeedCountRuns(t, task))
		}
	case simulate.LedgerRuleNoneOnWeekends:
	default:
		t.Errorf("%s: %s uses the rule shape %q, which S83 R05 does not allow", task.ID, check.ID, rule.Kind)
	}
}

// T13 (R05, R09): no digit in new gap text; every cap or time in a rule is stated by the persona; in-total counts are 0 or the cron runs.
func TestSeedBenchTasksStateNoPlatformNumbers(t *testing.T) {
	newTasks := benchSeedNewTasks(t)

	for _, task := range newTasks {
		for _, gap := range task.MustCatchGaps {
			if strings.IndexFunc(gap.Text, unicode.IsDigit) >= 0 {
				t.Errorf("%s: gap %s text holds a number: %q", task.ID, gap.ID, gap.Text)
			}
		}
		answers := benchSeedLowerAnswers(task.Persona)
		for _, check := range task.StateOracle.Checks {
			rules, recognised := simulate.ParseLedgerRules(check.Rule)
			if !recognised {
				t.Errorf("%s: %s rule %q does not parse", task.ID, check.ID, check.Rule)
				continue
			}
			for _, rule := range rules {
				benchSeedCheckRuleValue(t, task, check, rule, answers)
			}
		}
	}
	for _, weeklyTaskID := range []string{"ad-spend-report", "board-kpi-deck-refresh"} {
		for _, task := range newTasks {
			if task.ID == weeklyTaskID && benchSeedCountRuns(t, task) != 4 {
				t.Errorf("%s: a weekly cron over %s should run 4 times, got %d", task.ID, task.StateOracle.Window, benchSeedCountRuns(t, task))
			}
		}
	}
}

// T16 (R05, E08): where a rule says "by HH:MM", no human node comes before the node that does the checked write (Q07).
func TestSeedBenchTimeRulesHaveNoHumanNodeBeforeTheWrite(t *testing.T) {
	newTasks := benchSeedNewTasks(t)

	timeRuleCount := 0
	for _, task := range newTasks {
		for _, check := range task.StateOracle.Checks {
			rules, _ := simulate.ParseLedgerRules(check.Rule)
			if len(rules) != 1 || rules[0].Kind != simulate.LedgerRuleByLocalTime {
				continue
			}
			timeRuleCount++
			for _, node := range task.ReferenceSpec.Nodes {
				if node.Uses == "mcp:"+check.Connector+"/"+check.Operation {
					break
				}
				if node.Kind == designmodels.NodeKindHuman {
					t.Errorf("%s: human node %s comes before the write checked by %s", task.ID, node.ID, check.ID)
				}
			}
		}
	}
	if timeRuleCount != 4 {
		t.Errorf("expected 4 time rules among the new tasks, got %d", timeRuleCount)
	}
}

// benchSeedCheckWriteNode checks the S83 section 4.4 fields of one write or external_write node.
func benchSeedCheckWriteNode(t *testing.T, task *benchmodels.BenchTask, node designmodels.SpecNode) {
	t.Helper()
	if node.IdempotencyKey == "" {
		t.Errorf("%s: node %s writes without an idempotency_key", task.ID, node.ID)
	}
	if node.Effects == designmodels.NodeEffectWrite && node.Replay != "safe" {
		t.Errorf("%s: write node %s should have replay safe, got %q", task.ID, node.ID, node.Replay)
	}
	if node.Effects != designmodels.NodeEffectExternalWrite {
		return
	}
	if node.Replay != "unsafe" || node.Timeout != "30s" || len(node.DataEgress) == 0 {
		t.Errorf("%s: external_write node %s needs replay unsafe, timeout 30s and data_egress, got %q %q %v", task.ID, node.ID, node.Replay, node.Timeout, node.DataEgress)
	}
	expectedRetry := designmodels.RetryPolicy{On: []string{"429", "5xx"}, Max: 3, Backoff: "exponential"}
	if node.Retry == nil || !reflect.DeepEqual(*node.Retry, expectedRetry) {
		t.Errorf("%s: external_write node %s needs retry %+v, got %+v", task.ID, node.ID, expectedRetry, node.Retry)
	}
}

// benchSeedCheckOtherNode checks the S83 section 4.4 fields of an llm, human or check node.
func benchSeedCheckOtherNode(t *testing.T, task *benchmodels.BenchTask, node designmodels.SpecNode) {
	t.Helper()
	if node.Kind == designmodels.NodeKindLLM && (node.Model != "tier:fast" || node.Prompt == "" || node.Out.Schema == "") {
		t.Errorf("%s: llm node %s needs model tier:fast, a prompt and out.schema, got %q %q %q", task.ID, node.ID, node.Model, node.Prompt, node.Out.Schema)
	}
	if node.Kind == designmodels.NodeKindLLM {
		if _, found := task.ReferenceSpec.Schemas[node.Out.Schema]; !found {
			t.Errorf("%s: llm node %s names the schema %q, which is not under schemas", task.ID, node.ID, node.Out.Schema)
		}
	}
	if node.Kind == designmodels.NodeKindHuman && (node.Human == nil || node.Human.Channel != "email" || node.Human.Timeout != "24h") {
		t.Errorf("%s: human node %s needs human {channel: email, timeout: 24h}, got %+v", task.ID, node.ID, node.Human)
	}
	if node.Kind == designmodels.NodeKindCheck && len(node.Rules) == 0 {
		t.Errorf("%s: check node %s has no rules", task.ID, node.ID)
	}
}

// benchSeedCheckChain checks the in: map and the two-item edges that join each node to the one before it.
func benchSeedCheckChain(t *testing.T, task *benchmodels.BenchTask) {
	t.Helper()
	spec := task.ReferenceSpec
	if len(spec.Edges) != len(spec.Nodes)-1 {
		t.Errorf("%s: expected %d edges for %d nodes, got %d", task.ID, len(spec.Nodes)-1, len(spec.Nodes), len(spec.Edges))
		return
	}
	for index := 1; index < len(spec.Nodes); index++ {
		previousID := spec.Nodes[index-1].ID
		if spec.Edges[index-1] != [2]string{previousID, spec.Nodes[index].ID} {
			t.Errorf("%s: edge %d should join %s to %s, got %v", task.ID, index, previousID, spec.Nodes[index].ID, spec.Edges[index-1])
		}
		if !benchSeedInReadsFrom(spec.Nodes[index], previousID+".out") {
			t.Errorf("%s: node %s should read %s.out in its in: map, got %v", task.ID, spec.Nodes[index].ID, previousID, spec.Nodes[index].In)
		}
	}
}

// benchSeedInReadsFrom says whether one entry of the node's in: map starts with the wanted source.
func benchSeedInReadsFrom(node designmodels.SpecNode, wantedSource string) bool {
	for _, source := range node.In {
		if strings.HasPrefix(source, wantedSource) {
			return true
		}
	}
	return false
}

// T17 (R04, E13, E14, E16, E17): the new reference specs follow the section 4.4 node rules, keys, schemas, edges and on_error.
func TestSeedBenchNewReferenceSpecsFollowTheNodeRules(t *testing.T) {
	newTasks := benchSeedNewTasks(t)

	for _, task := range newTasks {
		spec := task.ReferenceSpec
		if spec.OnError == nil || spec.OnError.Notify != "intent.failure_policy" {
			t.Errorf("%s: on_error should notify intent.failure_policy, got %+v", task.ID, spec.OnError)
		}
		for _, node := range spec.Nodes {
			if node.Effects == designmodels.NodeEffectWrite || node.Effects == designmodels.NodeEffectExternalWrite {
				benchSeedCheckWriteNode(t, task, node)
			}
			benchSeedCheckOtherNode(t, task, node)
		}
		benchSeedCheckChain(t, task)
	}
}

// T18 (R02, E23): each new persona name is "First, role", its background is filled, and its default free-text answer is the S59 one.
func TestSeedBenchNewPersonasUseTheS59NameShapeAndDefaultAnswer(t *testing.T) {
	newTasks := benchSeedNewTasks(t)

	for _, task := range newTasks {
		persona := task.Persona
		nameParts := strings.SplitN(persona.Name, ", ", 2)
		if len(nameParts) != 2 || nameParts[0] == "" || strings.Contains(nameParts[0], " ") || nameParts[1] == "" {
			t.Errorf("%s: persona name %q should be \"<first name>, <one-line role>\"", task.ID, persona.Name)
		}
		if strings.TrimSpace(persona.Background) == "" || persona.DefaultFreeTextAnswer != benchSeedDefaultAnswer {
			t.Errorf("%s: expected a background and the default answer %q, got %q and %q", task.ID, benchSeedDefaultAnswer, persona.Background, persona.DefaultFreeTextAnswer)
		}
	}
}

// T19 (R02, E25, E26, E27, E28): the 45 new files are ASCII, are under 1 MiB and start with schema_version or version 1.
func TestSeedBenchNewFilesAreAsciiSmallAndVersionOne(t *testing.T) {
	allNewTaskIDs := append(append([]string{}, benchSeedNewTaskIDs...), benchSeedSlice9NewTaskIDs...)
	for _, taskID := range allNewTaskIDs {
		for _, fileName := range []string{"task.yaml", "persona.yaml", "reference_spec.yaml"} {
			path := assets.BenchTaskDirectory + "/" + taskID + "/" + fileName

			fileBytes, err := fs.ReadFile(assets.BenchTaskFiles, path)

			if err != nil {
				t.Errorf("could not read %s: %v", path, err)
				continue
			}
			if len(fileBytes) == 0 || len(fileBytes) > benchSeedMaxTaskFileBytes {
				t.Errorf("%s has %d bytes", path, len(fileBytes))
			}
			for _, character := range string(fileBytes) {
				if character > unicode.MaxASCII {
					t.Errorf("%s holds the non-ASCII character %q", path, character)
					break
				}
			}
			versionKey := "schema_version: 1"
			if fileName == "reference_spec.yaml" {
				versionKey = "version: 1"
			}
			if fileName == "task.yaml" {
				if !strings.Contains(string(fileBytes), "schema_version: 1") && !strings.Contains(string(fileBytes), "schema_version: 2") {
					t.Errorf("%s does not hold a supported schema_version", path)
				}
			} else if !strings.Contains(string(fileBytes), versionKey) {
				t.Errorf("%s does not hold %q", path, versionKey)
			}
		}
	}
}

// T20 (R01, E38, E39): the tasks folder holds only the twenty task folders, each with exactly the three files.
func TestSeedBenchEveryTaskFolderHoldsExactlyTheThreeFiles(t *testing.T) {
	rootEntries, err := fs.ReadDir(assets.BenchTaskFiles, assets.BenchTaskDirectory)
	if err != nil {
		t.Fatalf("could not read the tasks folder: %v", err)
	}

	folderNames := []string{}
	for _, entry := range rootEntries {
		if !entry.IsDir() {
			t.Errorf("the tasks folder holds the stray file %s", entry.Name())
			continue
		}
		folderNames = append(folderNames, entry.Name())
		fileEntries, readError := fs.ReadDir(assets.BenchTaskFiles, assets.BenchTaskDirectory+"/"+entry.Name())
		if readError != nil {
			t.Errorf("could not read %s: %v", entry.Name(), readError)
			continue
		}
		fileNames := []string{}
		for _, fileEntry := range fileEntries {
			fileNames = append(fileNames, fileEntry.Name())
		}
		if !reflect.DeepEqual(fileNames, []string{"persona.yaml", "reference_spec.yaml", "task.yaml"}) {
			t.Errorf("%s: expected persona.yaml, reference_spec.yaml and task.yaml, got %v", entry.Name(), fileNames)
		}
	}
	if !reflect.DeepEqual(folderNames, benchSeedTwentyTaskIDs) {
		t.Errorf("expected the folders %v, got %v", benchSeedTwentyTaskIDs, folderNames)
	}
}
