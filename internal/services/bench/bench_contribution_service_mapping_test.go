package bench

import (
	"reflect"
	"testing"

	"harness_cli/internal/adapters"
	"harness_cli/internal/models"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// benchContributionMappingTaskID is the task id of run run-20261128T130000-a1b2c3 (S76 §4.2).
const benchContributionMappingTaskID = "prod-157f0f67e47d"

// benchContributionMappingRequest is a validated request for the §4.5 example.
func benchContributionMappingRequest() requests.BenchContributeRequest {
	return requests.BenchContributeRequest{
		RunID: "run-20261128T130000-a1b2c3", ArgumentCount: 1, Consent: true,
		Category: models.BenchCategorySocialPosting, Difficulty: models.BenchDifficultyMedium, Feasibility: models.BenchFeasibilityFeasible,
	}
}

// benchContributionMappingFixture is the S55 example fixture of a run that failed at publish with a 401.
func benchContributionMappingFixture() *models.RegressionFixture {
	return &models.RegressionFixture{
		SchemaVersion: 1, RunID: "run-20261128T130000-a1b2c3", SpecHash: "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3",
		FailedNode: "publish", ErrorCode: "unauthorized", Reason: "x/create_post answered 401",
		StartedAt: testutil.FixedTime, CapturedAt: testutil.FixedTime,
	}
}

// benchContributionMappingOracle is the §4.5 example oracle.
func benchContributionMappingOracle() models.BenchStateOracle {
	return models.BenchStateOracle{Window: "7d", Checks: []models.BenchOracleCheck{{
		ID: "O1", Description: "from node publish verify.assert", Connector: "x", Operation: "create_post", Rule: "at most 3 posts per day",
	}}}
}

// benchContributionMappingSameStrings compares two string lists, treating nil and empty as equal.
func benchContributionMappingSameStrings(first []string, second []string) bool {
	if len(first) == 0 && len(second) == 0 {
		return true
	}
	return reflect.DeepEqual(first, second)
}

// T11 (R08, D14): the task id is "prod-" plus the first 12 lower-case hex characters of SHA-256 of the run id.
func TestContributionTaskIDIsProdPlusTwelveHexOfTheRunID(t *testing.T) {
	testCases := map[string]string{
		"run-20261128T130000-a1b2c3": "prod-157f0f67e47d",
		"run-20261201T080000-0a1b2c": "prod-ae4d316cd825",
	}

	for runID, expectedTaskID := range testCases {
		taskID := ContributionTaskID(runID)

		if taskID != expectedTaskID {
			t.Errorf("run %s: expected %s, got %s", runID, expectedTaskID, taskID)
		}
		if ContributionTaskID(runID) != taskID {
			t.Errorf("run %s: expected the same id on every call", runID)
		}
	}
}

// T12 (R12): the task carries the anonymized goal, the request's labels, the oracle, and one gap MG1 whose text
// names the failed node, error code and reason when set, with the lower-cased node and code as keywords.
func TestBuildContributionTaskMapsGoalAndFailureGap(t *testing.T) {
	testCases := []struct {
		name             string
		failedNode       string
		errorCode        string
		reason           string
		expectedText     string
		expectedKeywords []string
	}{
		{"node, code and reason", "publish", "unauthorized", "x/create_post answered 401",
			"The workflow failed in production at node publish with error unauthorized: x/create_post answered 401.", []string{"unauthorized", "publish"}},
		{"no node", "", "unauthorized", "x/create_post answered 401",
			"The workflow failed in production with error unauthorized: x/create_post answered 401.", []string{"unauthorized"}},
		{"no code", "publish", "", "x/create_post answered 401",
			"The workflow failed in production at node publish: x/create_post answered 401.", []string{"publish"}},
		{"no reason", "publish", "unauthorized", "",
			"The workflow failed in production at node publish with error unauthorized.", []string{"unauthorized", "publish"}},
		{"nothing set", "", "", "", "The workflow failed in production.", nil},
		{"code and node equal after lower-casing", "Publish", "PUBLISH", "",
			"The workflow failed in production at node Publish with error PUBLISH.", []string{"publish"}},
		{"reason with an email", "publish", "unauthorized", "answered 401 to jane@example.com",
			"The workflow failed in production at node publish with error unauthorized: answered 401 to [EMAIL].", []string{"unauthorized", "publish"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intent := testutil.NewXPostingIntent()
			intent.Goal = "Post my content calendar to X 3x a day for jane@example.com"
			fixture := benchContributionMappingFixture()
			fixture.FailedNode, fixture.ErrorCode, fixture.Reason = testCase.failedNode, testCase.errorCode, testCase.reason
			anonymizer := anonymizerTestNew(t)

			task := BuildContributionTask(benchContributionMappingTaskID, benchContributionMappingRequest(), intent, fixture, benchContributionMappingOracle(), anonymizer)

			if task.SchemaVersion != 1 || task.ID != benchContributionMappingTaskID || task.Request != "Post my content calendar to X 3x a day for [EMAIL]" {
				t.Errorf("unexpected header %d / %q / %q", task.SchemaVersion, task.ID, task.Request)
			}
			if task.Category != "social_posting" || task.Difficulty != "medium" || task.Feasibility != "feasible" {
				t.Errorf("unexpected labels %q / %q / %q", task.Category, task.Difficulty, task.Feasibility)
			}
			if task.PersonaFile != "" || task.ReferenceSpecFile != "" || task.Persona != nil || task.ReferenceSpec != nil {
				t.Errorf("expected default file names and no persona or reference spec yet, got %#v", task)
			}
			if !reflect.DeepEqual(task.StateOracle, benchContributionMappingOracle()) {
				t.Errorf("expected the oracle unchanged, got %#v", task.StateOracle)
			}
			if len(task.MustCatchGaps) != 1 || task.MustCatchGaps[0].ID != "MG1" {
				t.Fatalf("expected one gap MG1, got %#v", task.MustCatchGaps)
			}
			if task.MustCatchGaps[0].Text != testCase.expectedText {
				t.Errorf("expected gap text %q, got %q", testCase.expectedText, task.MustCatchGaps[0].Text)
			}
			if !benchContributionMappingSameStrings(task.MustCatchGaps[0].Keywords, testCase.expectedKeywords) {
				t.Errorf("expected keywords %q, got %q", testCase.expectedKeywords, task.MustCatchGaps[0].Keywords)
			}
		})
	}
}

// benchContributionMappingOracleSpec has write nodes with ledger asserts, a read node, a non-mcp node, a node with
// a blank operation and a node whose operation holds a slash, in that spec order.
func benchContributionMappingOracleSpec() *models.WorkflowSpec {
	return &models.WorkflowSpec{Version: 1, ID: "x-posts", Intent: ".forge/intent.yaml", Nodes: []models.SpecNode{
		{ID: "read_rows", Kind: models.NodeKindAction, Uses: "mcp:google-sheets/read_rows", Effects: models.NodeEffectRead,
			Verify: models.NodeVerify{Assert: []string{"ledger: at most 5 reads per day"}}},
		{ID: "record", Kind: models.NodeKindAction, Uses: "mcp:google-sheets/update_row", Effects: models.NodeEffectWrite, Covers: []string{"SC1"},
			Verify: models.NodeVerify{Assert: []string{"ledger: at most 3 rows per day"}}},
		{ID: "publish", Kind: models.NodeKindAction, Uses: "mcp:x/create_post", Effects: models.NodeEffectExternalWrite, Covers: []string{"SC4", "SC5", "SC6", "SC7"},
			Verify: models.NodeVerify{Assert: []string{"out.ok == true", "ledger: at most 3 posts per day", "ledger: sometimes", "ledger:   at most 3 posts per day  "}}},
		{ID: "notify", Kind: models.NodeKindAction, Uses: "http:slack", Effects: models.NodeEffectExternalWrite,
			Verify: models.NodeVerify{Assert: []string{"ledger: at most 1 messages per day"}}},
		{ID: "broken", Kind: models.NodeKindAction, Uses: "mcp:x/", Effects: models.NodeEffectWrite,
			Verify: models.NodeVerify{Assert: []string{"ledger: at most 2 posts per day"}}},
		{ID: "thread", Kind: models.NodeKindAction, Uses: "mcp:x/threads/create", Effects: models.NodeEffectWrite,
			Verify: models.NodeVerify{Assert: []string{"ledger: at most 4 threads per day"}}},
	}}
}

// benchContributionMappingOracleIntent has one deterministic and four simulated-clock criteria: one that parses,
// one that names a known term, one with a 7-digit count and one that repeats a node assert.
func benchContributionMappingOracleIntent() *models.IntentContract {
	intent := testutil.NewXPostingIntent()
	intent.SuccessCriteria = []models.SuccessCriterion{
		{ID: "SC1", Text: "rows match the calendar", Check: models.CriterionCheckDeterministic},
		{ID: "SC4", Text: "no posts on weekends", Check: models.CriterionCheckSimulatedClock},
		{ID: "SC5", Text: "at most 3 emails to Jane Doe per day", Check: models.CriterionCheckSimulatedClock},
		{ID: "SC6", Text: "at most 1234567 posts per day", Check: models.CriterionCheckSimulatedClock},
		{ID: "SC7", Text: "at most 3 posts per day", Check: models.CriterionCheckSimulatedClock},
	}
	return intent
}

// benchContributionMappingCheck builds one expected oracle check.
func benchContributionMappingCheck(checkID string, description string, connector string, operation string, rule string) models.BenchOracleCheck {
	return models.BenchOracleCheck{ID: checkID, Description: description, Connector: connector, Operation: operation, Rule: rule}
}

// T13 (R13, D08, E23, E24, finder E12, E23, E34): candidates are mcp write nodes with a non-blank connector and
// operation, failed node first, then spec order; ledger asserts then covering simulated-clock criteria; a rule that
// does not parse after anonymizing (a known term, a 7-digit count) is skipped; a repeated triple is kept once.
func TestBuildContributionOracleMapsLedgerAssertsAndCriteriaFailedNodeFirst(t *testing.T) {
	publishAssert := benchContributionMappingCheck("", "from node publish verify.assert", "x", "create_post", "at most 3 posts per day")
	publishCriterion := benchContributionMappingCheck("", "from success criterion SC4", "x", "create_post", "no posts on weekends")
	recordAssert := benchContributionMappingCheck("", "from node record verify.assert", "google-sheets", "update_row", "at most 3 rows per day")
	threadAssert := benchContributionMappingCheck("", "from node thread verify.assert", "x", "threads/create", "at most 4 threads per day")
	specOrder := []models.BenchOracleCheck{recordAssert, publishAssert, publishCriterion, threadAssert}
	testCases := []struct {
		name           string
		failedNodeID   string
		expectedChecks []models.BenchOracleCheck
	}{
		{"failed node first", "publish", []models.BenchOracleCheck{publishAssert, publishCriterion, recordAssert, threadAssert}},
		{"no failed node", "", specOrder},
		{"failed node not in the spec", "ghost", specOrder},
		{"failed node is a read node", "read_rows", specOrder},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			anonymizer := anonymizerTestNew(t, "Jane Doe")

			oracle := BuildContributionOracle(benchContributionMappingOracleSpec(), benchContributionMappingOracleIntent(), testCase.failedNodeID, anonymizer)

			expectedChecks := []models.BenchOracleCheck{}
			for checkIndex, check := range testCase.expectedChecks {
				check.ID = "O" + string(rune('1'+checkIndex))
				expectedChecks = append(expectedChecks, check)
			}
			if oracle.Window != "7d" {
				t.Errorf("expected window 7d, got %q", oracle.Window)
			}
			if !reflect.DeepEqual(oracle.Checks, expectedChecks) {
				t.Errorf("expected checks\n%#v\ngot\n%#v", expectedChecks, oracle.Checks)
			}
		})
	}
}

// T14 (R14, D10): one hidden requirement per non-blank constraint, then one per stated (not assumed) assumption with
// a slot and a value, ids H1, H2 …, with the seed gates; the persona passes S59's CheckPersona.
func TestBuildContributionPersonaUsesConstraintsStatedAssumptionsAndSeedGates(t *testing.T) {
	intent := testutil.NewXPostingIntent()
	intent.Constraints = []string{"never post on weekends", "   ", "Call +44 20 7946 0958 if it breaks"}
	intent.Assumptions = []models.Assumption{
		{Slot: "timezone", Value: "Europe/London", Assumed: false},
		{Slot: "tone", Value: "friendly", Assumed: true},
		{Slot: "", Value: "orphan value", Assumed: false},
		{Slot: "cadence", Value: "  ", Assumed: false},
		{Slot: "owner_email", Value: "jane@example.com", Assumed: false},
	}
	anonymizer := anonymizerTestNew(t)

	persona := BuildContributionPersona(benchContributionMappingTaskID, intent, anonymizer)

	expectedPersona := &models.Persona{
		SchemaVersion:         1,
		ID:                    "prod-157f0f67e47d-user",
		Name:                  "Production user (anonymized)",
		Background:            "Built from a failed production run. A reviewer must check every answer before use.",
		DefaultFreeTextAnswer: "No preference; use your best judgement.",
		HiddenRequirements: []models.HiddenRequirement{
			{ID: "H1", Text: "never post on weekends", Slots: []string{"constraints"}, Answer: "never post on weekends",
				Recall: models.PersonaRecall{Fields: []string{"constraints"}, ContainsAny: []string{"never post on weekends"}}},
			{ID: "H2", Text: "Call [PHONE] if it breaks", Slots: []string{"constraints"}, Answer: "Call [PHONE] if it breaks",
				Recall: models.PersonaRecall{Fields: []string{"constraints"}, ContainsAny: []string{"call [phone] if it breaks"}}},
			{ID: "H3", Text: "timezone: Europe/London", Slots: []string{"timezone"}, Answer: "Europe/London",
				Recall: models.PersonaRecall{Fields: []string{"assumptions"}, ContainsAny: []string{"europe/london"}}},
			{ID: "H4", Text: "owner_email: [EMAIL]", Slots: []string{"owner_email"}, Answer: "[EMAIL]",
				Recall: models.PersonaRecall{Fields: []string{"assumptions"}, ContainsAny: []string{"[email]"}}},
		},
		Gates: map[string]string{models.PersonaGateSignIntent: models.PersonaGateApprove, models.PersonaGateDesignPick: models.PersonaGatePickRecommended},
	}
	if !reflect.DeepEqual(persona, expectedPersona) {
		t.Errorf("expected\n%#v\ngot\n%#v", expectedPersona, persona)
	}
	if err := adapters.CheckPersona(persona); err != nil {
		t.Errorf("expected the persona to pass CheckPersona, got %v", err)
	}
}

// T35 (R14, finder E07): two constraints that are equal after anonymizing still give two requirements H1 and H2,
// and the persona still passes CheckPersona (no exit 6 for a normal intent).
func TestBuildContributionPersonaKeepsConstraintsThatAnonymizeTheSame(t *testing.T) {
	intent := testutil.NewXPostingIntent()
	intent.Constraints = []string{"Jane Doe", "Bob Smith"}
	intent.Assumptions = nil
	anonymizer := anonymizerTestNew(t, "Jane Doe", "Bob Smith")

	persona := BuildContributionPersona(benchContributionMappingTaskID, intent, anonymizer)

	if len(persona.HiddenRequirements) != 2 || persona.HiddenRequirements[0].ID != "H1" || persona.HiddenRequirements[1].ID != "H2" {
		t.Fatalf("expected H1 and H2, got %#v", persona.HiddenRequirements)
	}
	for _, requirement := range persona.HiddenRequirements {
		if requirement.Text != "[PERSONAL]" || !reflect.DeepEqual(requirement.Recall.ContainsAny, []string{"[personal]"}) {
			t.Errorf("expected an anonymized requirement, got %#v", requirement)
		}
	}
	if err := adapters.CheckPersona(persona); err != nil {
		t.Errorf("expected the persona to pass CheckPersona, got %v", err)
	}
}

// benchContributionMappingTextSpec puts the known term "Jane Doe" in every field of a spec: the ones §4.5 lists
// and the structural ones that must stay unchanged. Every call returns a new spec.
func benchContributionMappingTextSpec(text func(prefix string, suffix string) string) *models.WorkflowSpec {
	return &models.WorkflowSpec{
		Version: 1, ID: "x-posts", Intent: text("intent of ", ""),
		Trigger: models.SpecTrigger{Type: models.SpecTriggerSchedule, Every: "Jane Doe"},
		Schemas: map[string]models.JSONSchemaSubset{
			"Row": {Type: "object", Description: text("rows of ", ""), Required: []string{"Jane Doe"}, Properties: map[string]models.JSONSchemaSubset{
				"name": {Type: "string", Description: text("", " name"), Enum: []string{text("", ""), "other"}, Format: "Jane Doe"},
			}},
			"List": {Type: "array", Items: &models.JSONSchemaSubset{Type: "string", Description: text("", " item"), Enum: []string{text("", "")}}},
		},
		Secrets: []string{"Jane Doe"},
		Nodes: []models.SpecNode{{
			ID: "guard", Kind: models.NodeKindCheck, Uses: "mcp:Jane Doe/x", Effects: models.NodeEffectWrite, Model: "Jane Doe",
			Prompt: text("Prompt for ", ""), In: map[string]string{"a": "Jane Doe.out"}, Out: models.NodeOutput{Schema: "Jane Doe"},
			Rules: []string{text("never mention ", ""), "ok"}, OnFail: "Jane Doe",
			Human:          &models.HumanGate{When: text("", " approves"), Channel: text("email ", ""), Timeout: "4h"},
			IdempotencyKey: "Jane Doe", Replay: models.NodeReplaySafe, Retry: &models.RetryPolicy{On: []string{"Jane Doe"}, Max: 3},
			RateLimit: "research://claims/Jane Doe", Timeout: "30s", Tools: []string{"Jane Doe"}, DataEgress: []string{"Jane Doe"}, Covers: []string{"Jane Doe"},
			Verify: models.NodeVerify{
				Fixtures: []string{text("fixtures/", ".csv")}, Assert: []string{text("ledger: ", "")}, Evals: text("evals/", ".jsonl"),
				Rubric: text("rubrics/", ".md"), Thresholds: map[string]float64{"Jane Doe": 1}, ContractTests: []string{text("", "")},
				Mutants: []string{text("", "")}, K: 5,
			},
		}},
		Edges:   [][2]string{{"Jane Doe", "guard"}},
		OnError: &models.SpecErrorPolicy{Notify: text("", "")},
	}
}

// benchContributionMappingWith returns a text builder that puts word between prefix and suffix.
func benchContributionMappingWith(word string) func(prefix string, suffix string) string {
	return func(prefix string, suffix string) string { return prefix + word + suffix }
}

// benchContributionMappingHasEveryPart says whether a copy of benchContributionMappingTextSpec still has every
// slice, map and pointer the deep-copy test changes.
func benchContributionMappingHasEveryPart(spec *models.WorkflowSpec) bool {
	if spec == nil || len(spec.Nodes) != 1 || spec.OnError == nil || len(spec.Secrets) == 0 || len(spec.Edges) == 0 {
		return false
	}
	node := spec.Nodes[0]
	if len(node.Rules) == 0 || node.In == nil || node.Human == nil || node.Retry == nil || len(node.Retry.On) == 0 {
		return false
	}
	if node.Verify.Thresholds == nil || len(node.Covers) == 0 {
		return false
	}
	rowSchema, listSchema := spec.Schemas["Row"], spec.Schemas["List"]
	return rowSchema.Properties != nil && len(rowSchema.Required) > 0 && listSchema.Items != nil
}

// T15 (R15, E40): the copy has the task id, the listed free-text fields anonymized (rules[] included) and every
// other field unchanged; it is a deep copy; the x-posting copy with a known term in a rule still passes CheckSpec.
func TestAnonymizeReferenceSpecReplacesIDAndListedTextFieldsOnly(t *testing.T) {
	t.Run("listed fields only", func(t *testing.T) {
		originalSpec := benchContributionMappingTextSpec(benchContributionMappingWith("Jane Doe"))
		anonymizer := anonymizerTestNew(t, "Jane Doe")

		copiedSpec := AnonymizeReferenceSpec(originalSpec, benchContributionMappingTaskID, anonymizer)

		expectedSpec := benchContributionMappingTextSpec(benchContributionMappingWith("[PERSONAL]"))
		expectedSpec.ID = benchContributionMappingTaskID
		if !reflect.DeepEqual(copiedSpec, expectedSpec) {
			t.Errorf("expected\n%#v\ngot\n%#v", expectedSpec, copiedSpec)
		}
		if !reflect.DeepEqual(originalSpec, benchContributionMappingTextSpec(benchContributionMappingWith("Jane Doe"))) {
			t.Errorf("the input spec must not change")
		}
	})

	t.Run("deep copy", func(t *testing.T) {
		originalSpec := benchContributionMappingTextSpec(benchContributionMappingWith("Jane Doe"))
		copiedSpec := AnonymizeReferenceSpec(originalSpec, benchContributionMappingTaskID, anonymizerTestNew(t))
		if !benchContributionMappingHasEveryPart(copiedSpec) {
			t.Fatalf("expected a copy with every part of the input, got %#v", copiedSpec)
		}

		copiedSpec.Nodes[0].Rules[0] = "changed"
		copiedSpec.Nodes[0].In["a"] = "changed"
		copiedSpec.Nodes[0].Human.Timeout = "changed"
		copiedSpec.Nodes[0].Retry.On[0] = "changed"
		copiedSpec.Nodes[0].Verify.Thresholds["Jane Doe"] = 0.5
		copiedSpec.Nodes[0].Covers[0] = "changed"
		copiedSpec.Schemas["Row"].Properties["name"] = models.JSONSchemaSubset{Type: "changed"}
		copiedSpec.Schemas["Row"].Required[0] = "changed"
		copiedSpec.Schemas["List"].Items.Type = "changed"
		copiedSpec.Secrets[0] = "changed"
		copiedSpec.Edges[0][0] = "changed"
		copiedSpec.OnError.Notify = "changed"
		copiedSpec.Schemas["New"] = models.JSONSchemaSubset{Type: "string"}

		if !reflect.DeepEqual(originalSpec, benchContributionMappingTextSpec(benchContributionMappingWith("Jane Doe"))) {
			t.Errorf("changing the copy changed the input spec:\n%#v", originalSpec)
		}
	})

	t.Run("x-posting copy passes CheckSpec", func(t *testing.T) {
		specRepository := designrepositories.NewSpecRepository(testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml"))
		xPostingSpec, err := specRepository.FindSpec("spec.yaml")
		if err != nil {
			t.Fatalf("could not load the x-posting spec: %v", err)
		}
		xPostingSpec.Nodes[2].Rules[0] = "never mention Jane Doe"
		specService := design.NewSpecService(designrepositories.NewSpecRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())

		copiedSpec := AnonymizeReferenceSpec(xPostingSpec, benchContributionMappingTaskID, anonymizerTestNew(t, "Jane Doe"))

		if copiedSpec == nil || len(copiedSpec.Nodes) != len(xPostingSpec.Nodes) || len(copiedSpec.Nodes[2].Rules) == 0 {
			t.Fatalf("expected a copy with every node and rule, got %#v", copiedSpec)
		}
		if copiedSpec.ID != benchContributionMappingTaskID || copiedSpec.Nodes[2].Rules[0] != "never mention [PERSONAL]" {
			t.Errorf("expected the task id and an anonymized rule, got %q and %q", copiedSpec.ID, copiedSpec.Nodes[2].Rules[0])
		}
		if problems := specService.CheckSpec(copiedSpec); len(problems) != 0 {
			t.Errorf("expected 0 CheckSpec problems, got %v", problems)
		}
	})
}
