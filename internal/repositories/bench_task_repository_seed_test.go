package repositories_test

import (
	"bytes"
	"io/fs"
	"reflect"
	"regexp"
	"sort"
	"testing"

	"harness_cli/internal/adapters"
	"harness_cli/internal/assets"
	"harness_cli/internal/models"
	"harness_cli/internal/repositories"
	"harness_cli/internal/services"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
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
func benchSeedRepository() repositories.BenchTaskRepository {
	return repositories.NewBenchTaskRepository(assets.BenchTaskFiles, assets.BenchTaskDirectory)
}

// benchSeedLoadAllTasks loads every seed task and stops the test on the first that does not load.
func benchSeedLoadAllTasks(t *testing.T) []*models.BenchTask {
	t.Helper()
	repository := benchSeedRepository()
	taskIDs, err := repository.ListTaskIDs()
	if err != nil {
		t.Fatalf("expected the seed tasks to list, got %v", err)
	}
	tasks := []*models.BenchTask{}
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
func benchSeedHasWriteNode(spec *models.WorkflowSpec, connector string, operation string) bool {
	for _, node := range spec.Nodes {
		isWrite := node.Effects == models.NodeEffectWrite || node.Effects == models.NodeEffectExternalWrite
		if isWrite && node.Uses == "mcp:"+connector+"/"+operation {
			return true
		}
	}
	return false
}

// benchSeedIsExactlyZeroInTotal says whether the parsed rules are the one rule "exactly 0 … in total".
func benchSeedIsExactlyZeroInTotal(rules []services.LedgerRule) bool {
	return len(rules) == 1 && rules[0].Kind == services.LedgerRuleExactlyInTotal && rules[0].Count == 0
}

// benchSeedCheckOracle checks every oracle rule of one task against the grammar and the reference spec.
func benchSeedCheckOracle(t *testing.T, task *models.BenchTask) {
	t.Helper()
	if !benchSeedWindowPattern.MatchString(task.StateOracle.Window) {
		t.Errorf("%s: window %q is not <n>d", task.ID, task.StateOracle.Window)
	}
	for index, check := range task.StateOracle.Checks {
		expectedCheckID := "O" + string(rune('1'+index))
		if check.ID != expectedCheckID || check.Description == "" {
			t.Errorf("%s: check %d should have id %s and a description, got %+v", task.ID, index+1, expectedCheckID, check)
		}
		rules, recognised := services.ParseLedgerRules(check.Rule)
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
func benchSeedCheckHiddenRequirements(t *testing.T, task *models.BenchTask) {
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

// T08 (R01, R02, R16): the five seed tasks load, match the §4.4 table, and are consistent with S05, S44 and CheckPersona.
func TestSeedBenchTasksLoadAndAreConsistent(t *testing.T) {
	specService := services.NewSpecService(repositories.NewSpecRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())
	categories := []string{models.BenchCategoryOutreachEmail, models.BenchCategorySocialPosting, models.BenchCategoryJobSearch,
		models.BenchCategoryInvoicing, models.BenchCategoryLeadEnrichment, models.BenchCategoryReporting, models.BenchCategorySupportTriage}
	difficulties := []string{models.BenchDifficultyEasy, models.BenchDifficultyMedium, models.BenchDifficultyHard}
	feasibilities := []string{models.BenchFeasibilityFeasible, models.BenchFeasibilityUnderspecified, models.BenchFeasibilityPartlyInfeasible}

	taskIDs, listError := benchSeedRepository().ListTaskIDs()
	tasks := benchSeedLoadAllTasks(t)

	expectedIDs := []string{"job-search-agent", "monthly-invoicing", "outreach-follow-up", "weekly-sales-report", "x-scheduled-posts"}
	if listError != nil || !reflect.DeepEqual(taskIDs, expectedIDs) {
		t.Fatalf("expected seed ids %v, got %v (%v)", expectedIDs, taskIDs, listError)
	}
	for _, task := range tasks {
		expected := benchSeedExpectedTasks[task.ID]
		if task.SchemaVersion != models.CurrentBenchTaskSchemaVersion || task.Request != expected.request {
			t.Errorf("%s: expected schema_version 1 and request %q, got %d and %q", task.ID, expected.request, task.SchemaVersion, task.Request)
		}
		if task.Category != expected.category || task.Difficulty != expected.difficulty || task.Feasibility != expected.feasibility {
			t.Errorf("%s: expected %s · %s · %s, got %s · %s · %s", task.ID, expected.category, expected.difficulty, expected.feasibility, task.Category, task.Difficulty, task.Feasibility)
		}
		if !benchSeedIsOneOf(task.Category, categories) || !benchSeedIsOneOf(task.Difficulty, difficulties) || !benchSeedIsOneOf(task.Feasibility, feasibilities) {
			t.Errorf("%s: an enum value is not one of the §4.1 constants", task.ID)
		}
		for index, gap := range task.MustCatchGaps {
			expectedGapID := "MG" + string(rune('1'+index))
			if gap.ID != expectedGapID || gap.Text == "" || len(gap.Keywords) == 0 {
				t.Errorf("%s: gap %d should have id %s, a text and keywords, got %+v", task.ID, index+1, expectedGapID, gap)
			}
		}
		if len(task.MustCatchGaps) == 0 {
			t.Errorf("%s: a seed task needs at least one must-catch gap", task.ID)
		}
		actualChecks := []benchSeedOracleCheck{}
		for _, check := range task.StateOracle.Checks {
			actualChecks = append(actualChecks, benchSeedOracleCheck{check.Connector, check.Operation, check.Rule})
		}
		if !reflect.DeepEqual(actualChecks, expected.checks) {
			t.Errorf("%s: expected oracle checks %v, got %v", task.ID, expected.checks, actualChecks)
		}
		if err := adapters.CheckPersona(task.Persona); err != nil {
			t.Errorf("%s: the persona breaks a CheckPersona rule: %v", task.ID, err)
		}
		if task.Persona != nil && len(task.Persona.HiddenRequirements) != 3 {
			t.Errorf("%s: expected 3 hidden requirements (§4.4), got %d", task.ID, len(task.Persona.HiddenRequirements))
		}
		benchSeedCheckHiddenRequirements(t, task)
		if task.ReferenceSpec == nil {
			t.Fatalf("%s: the reference spec was not loaded", task.ID)
		}
		if problems := specService.CheckSpec(task.ReferenceSpec); len(problems) != 0 {
			t.Errorf("%s: the reference spec has %d CheckSpec problems: %+v", task.ID, len(problems), problems)
		}
		benchSeedCheckOracle(t, task)
	}
}

// T09 (R17): the seed set covers the five categories and holds the partly infeasible job-search task.
func TestSeedBenchTasksCoverTheFiveCategoriesAndTheInfeasibleJobSearch(t *testing.T) {
	tasks := benchSeedLoadAllTasks(t)

	categories := []string{}
	var jobSearchTask *models.BenchTask
	for _, task := range tasks {
		categories = append(categories, task.Category)
		if task.ID == "job-search-agent" {
			jobSearchTask = task
		}
	}
	sort.Strings(categories)

	expectedCategories := []string{"invoicing", "job_search", "outreach_email", "reporting", "social_posting"}
	if !reflect.DeepEqual(categories, expectedCategories) {
		t.Errorf("expected categories %v, got %v", expectedCategories, categories)
	}
	if jobSearchTask == nil {
		t.Fatalf("the job-search-agent task is missing")
	}
	if jobSearchTask.Feasibility != models.BenchFeasibilityPartlyInfeasible {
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

// T10 (R17, D11): the social-posting reference spec is S05's x_posting_valid.yaml byte for byte.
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

// T28 (R22, D17): every seed persona approves sign intent and the recommended design, and never acceptance.
func TestSeedPersonasListTheGatesNeededToReachSimulate(t *testing.T) {
	tasks := benchSeedLoadAllTasks(t)

	expectedGates := map[string]string{models.PersonaGateSignIntent: models.PersonaGateApprove, models.PersonaGateDesignPick: models.PersonaGatePickRecommended}
	if len(tasks) != 5 {
		t.Fatalf("expected 5 seed tasks, got %d", len(tasks))
	}
	for _, task := range tasks {
		if task.Persona == nil {
			t.Fatalf("%s: the persona was not loaded", task.ID)
		}
		if !reflect.DeepEqual(task.Persona.Gates, expectedGates) {
			t.Errorf("%s: expected gates %v, got %v", task.ID, expectedGates, task.Persona.Gates)
		}
		if _, listsAccept := task.Persona.Gates[models.PersonaGateAccept]; listsAccept {
			t.Errorf("%s: a seed persona must not list the accept gate", task.ID)
		}
		if err := adapters.CheckPersona(task.Persona); err != nil {
			t.Errorf("%s: the persona breaks a CheckPersona rule: %v", task.ID, err)
		}
	}
}
