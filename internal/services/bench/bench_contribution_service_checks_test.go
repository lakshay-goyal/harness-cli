package bench

import (
	"errors"
	"fmt"
	"testing"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// benchContributionChecksSpecService is a real S05 spec service; CheckContributionDraft only calls CheckSpec.
func benchContributionChecksSpecService() design.SpecService {
	return design.NewSpecService(designrepositories.NewSpecRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())
}

// benchContributionChecksReferenceSpec is the S05 x-posting spec with the task id as its id.
func benchContributionChecksReferenceSpec(t *testing.T) *models.WorkflowSpec {
	t.Helper()
	specRepository := designrepositories.NewSpecRepository(testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml"))
	spec, err := specRepository.FindSpec("spec.yaml")
	if err != nil {
		t.Fatalf("could not load the x-posting spec: %v", err)
	}
	spec.ID = benchContributionMappingTaskID
	return spec
}

// benchContributionChecksValidDraft is a draft that passes every §4.6 rule: the §4.5 example task, persona and
// reference spec.
func benchContributionChecksValidDraft(t *testing.T) *models.BenchTask {
	t.Helper()
	task := &models.BenchTask{
		SchemaVersion: 1, ID: benchContributionMappingTaskID, Request: "Post my content calendar to X 3x a day for [EMAIL]",
		Category: models.BenchCategorySocialPosting, Difficulty: models.BenchDifficultyMedium, Feasibility: models.BenchFeasibilityFeasible,
		MustCatchGaps: []models.BenchGap{{ID: "MG1", Text: "The workflow failed in production at node publish.", Keywords: []string{"publish"}}},
		StateOracle:   benchContributionMappingOracle(),
	}
	task.Persona = &models.Persona{
		SchemaVersion: 1, ID: benchContributionMappingTaskID + "-user", Name: "Production user (anonymized)",
		DefaultFreeTextAnswer: "No preference; use your best judgement.",
		HiddenRequirements: []models.HiddenRequirement{{ID: "H1", Text: "never post on weekends", Slots: []string{"constraints"}, Answer: "never post on weekends",
			Recall: models.PersonaRecall{Fields: []string{"constraints"}, ContainsAny: []string{"never post on weekends"}}}},
		Gates: map[string]string{models.PersonaGateSignIntent: models.PersonaGateApprove, models.PersonaGateDesignPick: models.PersonaGatePickRecommended},
	}
	task.ReferenceSpec = benchContributionChecksReferenceSpec(t)
	return task
}

// benchContributionChecksBrokenSpecReason is the rule 7 reason CheckContributionDraft must give for a spec.
func benchContributionChecksBrokenSpecReason(t *testing.T, spec *models.WorkflowSpec) string {
	t.Helper()
	problems := benchContributionChecksSpecService().CheckSpec(spec)
	if len(problems) < 2 {
		t.Fatalf("the broken spec must have at least 2 problems, got %v", problems)
	}
	return fmt.Sprintf("reference spec: %s: %s (and %d more)", problems[0].Path, problems[0].Message, len(problems)-1)
}

// T16 (R16, §4.6): each broken rule 1–10 gives ErrBenchContributionDraftInvalid (exit 6) with its exact reason;
// a valid draft and an "exactly 0 … in total" check on a connector no node uses both pass.
func TestCheckContributionDraftReportsTheFirstBrokenRule(t *testing.T) {
	brokenSpec := benchContributionChecksReferenceSpec(t)
	brokenSpec.Version = 2
	brokenSpec.Nodes[0].Kind = "bogus"
	brokenSpecReason := benchContributionChecksBrokenSpecReason(t, brokenSpec)
	testCases := []struct {
		name           string
		change         func(task *models.BenchTask)
		expectedReason string // "" = the draft passes
	}{
		{"valid draft", func(task *models.BenchTask) {}, ""},
		{"1 bad task id", func(task *models.BenchTask) { task.ID = "Prod_1" }, `task id "Prod_1" must match [a-z0-9][a-z0-9-]*`},
		{"2 schema version", func(task *models.BenchTask) { task.SchemaVersion = 2 }, "schema_version is 2, expected 1"},
		{"3 blank request", func(task *models.BenchTask) { task.Request = "  " }, "request is blank"},
		{"4 category", func(task *models.BenchTask) { task.Category = "dating" }, `category "dating" is not a ForgeBench category`},
		{"4 difficulty", func(task *models.BenchTask) { task.Difficulty = "brutal" }, `difficulty "brutal" is not easy, medium or hard`},
		{"4 feasibility", func(task *models.BenchTask) { task.Feasibility = "maybe" }, `feasibility "maybe" is not feasible, underspecified or partly_infeasible`},
		{"5 no gap", func(task *models.BenchTask) { task.MustCatchGaps = nil }, "a draft needs at least one must-catch gap"},
		{"5 gap without keyword", func(task *models.BenchTask) { task.MustCatchGaps[0].Keywords = []string{"  "} },
			"must-catch gap MG1 has no keyword (the failed run names no failed node and no error code)"},
		{"6 persona missing", func(task *models.BenchTask) { task.Persona = nil }, "persona is missing"},
		{"6 persona invalid", func(task *models.BenchTask) { task.Persona.HiddenRequirements = nil },
			`persona: persona "prod-157f0f67e47d-user" is not valid: a persona needs at least one hidden requirement`},
		{"7 reference spec missing", func(task *models.BenchTask) { task.ReferenceSpec = nil }, "reference spec is missing"},
		{"7 reference spec with problems", func(task *models.BenchTask) { task.ReferenceSpec = brokenSpec }, brokenSpecReason},
		{"8 no oracle check", func(task *models.BenchTask) { task.StateOracle.Checks = nil },
			"the state oracle has no check: no write node has a ledger: assertion or a simulated-clock criterion"},
		{"9 rule does not parse", func(task *models.BenchTask) { task.StateOracle.Checks[0].Rule = "sometimes" },
			"oracle check O1 rule is not a recognised ledger rule"},
		{"10 check names a read node", func(task *models.BenchTask) {
			task.StateOracle.Checks[0].Connector, task.StateOracle.Checks[0].Operation = "google-sheets", "read_rows"
		}, "oracle check O1 names google-sheets/read_rows, which no write node of the reference spec uses"},
		{"10 exactly 0 in total may name any connector", func(task *models.BenchTask) {
			task.StateOracle.Checks[0].Connector, task.StateOracle.Checks[0].Operation = "slack", "post_message"
			task.StateOracle.Checks[0].Rule = "exactly 0 posts in total"
		}, ""},
		{"first broken rule wins", func(task *models.BenchTask) { task.Request = ""; task.Persona = nil }, "request is blank"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			task := benchContributionChecksValidDraft(t)
			testCase.change(task)

			err := CheckContributionDraft(task, benchContributionChecksSpecService())

			if testCase.expectedReason == "" {
				if err != nil {
					t.Errorf("expected the draft to pass, got %v", err)
				}
				return
			}
			var invalidError *bencherrors.ErrBenchContributionDraftInvalid
			if !errors.As(err, &invalidError) {
				t.Fatalf("expected ErrBenchContributionDraftInvalid, got %v", err)
			}
			if invalidError.Reason != testCase.expectedReason {
				t.Errorf("expected reason %q, got %q", testCase.expectedReason, invalidError.Reason)
			}
			if invalidError.TaskID != task.ID || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCheckFailed {
				t.Errorf("expected task id %q and exit 6, got %q and %d", task.ID, invalidError.TaskID, sharederrors.ExitCodeFor(err))
			}
		})
	}
}
