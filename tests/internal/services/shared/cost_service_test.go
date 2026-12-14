package shared_test

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/testutil"
)

// costTestKnownNames is the sorted list of every price name of the embedded table.
const costTestKnownNames = "claude-haiku-5-5, claude-opus-5-5, claude-sonnet-5-5, tier:fast"

// costTestPriceUsage prices one usage with the real service and the embedded prices.
func costTestPriceUsage(t *testing.T, usage eventadapters.Usage) (float64, error) {
	t.Helper()

	return costTestNewService(t).PriceUsage(usage)
}

// costTestRequireInvalidUsage fails the test unless the error is an ErrInvalidUsage (exit 1) for the field.
func costTestRequireInvalidUsage(t *testing.T, cost float64, err error, expectedField string, expectedMessage string) {
	t.Helper()

	var invalidUsage *sharederrors.ErrInvalidUsage
	if !errors.As(err, &invalidUsage) {
		t.Fatalf("expected *apperrors.ErrInvalidUsage, got %T: %v", err, err)
	}
	if invalidUsage.Field != expectedField {
		t.Errorf("expected field %q, got %q", expectedField, invalidUsage.Field)
	}
	if sharederrors.ExitCodeFor(err) != 1 || invalidUsage.ErrorCode() != "invalid_usage" {
		t.Errorf("expected exit 1 and code invalid_usage, got %d and %q", sharederrors.ExitCodeFor(err), invalidUsage.ErrorCode())
	}
	if err.Error() != expectedMessage {
		t.Errorf("expected message %q, got %q", expectedMessage, err.Error())
	}
	if cost != 0 {
		t.Errorf("expected cost 0, got %v", cost)
	}
}

// costTestRequireUnknownModel fails the test unless the error is an ErrUnknownModelPrice (exit 2).
func costTestRequireUnknownModel(t *testing.T, err error) *sharederrors.ErrUnknownModelPrice {
	t.Helper()

	var unknownModel *sharederrors.ErrUnknownModelPrice
	if !errors.As(err, &unknownModel) {
		t.Fatalf("expected *apperrors.ErrUnknownModelPrice, got %T: %v", err, err)
	}
	if sharederrors.ExitCodeFor(err) != 2 || unknownModel.ErrorCode() != "unknown_model_price" {
		t.Errorf("expected exit 2 and code unknown_model_price, got %d and %q", sharederrors.ExitCodeFor(err), unknownModel.ErrorCode())
	}
	return unknownModel
}

// T03 (R04, E05, E06): all four token classes are priced, zero tokens cost 0, and usage.CostUSD is ignored.
func TestPriceUsageAddsAllFourTokenClasses(t *testing.T) {
	usage := eventadapters.Usage{
		Model: "claude-opus-5-5", InputTokens: 1000000, OutputTokens: 100000,
		CacheReadTokens: 2000000, CacheWriteTokens: 400000,
	}

	cost, err := costTestPriceUsage(t, usage)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !costTestClose(cost, 8.40) {
		t.Errorf("expected 8.40, got %v", cost)
	}

	zeroCost, zeroErr := costTestPriceUsage(t, eventadapters.Usage{Model: "claude-opus-5-5"})
	if zeroErr != nil || zeroCost != 0 {
		t.Errorf("expected 0 and no error for zero tokens, got %v, %v", zeroCost, zeroErr)
	}

	usage.CostUSD = 99
	ignoredCost, ignoredErr := costTestPriceUsage(t, usage)
	if ignoredErr != nil || !costTestClose(ignoredCost, 8.40) {
		t.Errorf("expected usage.CostUSD to be ignored (8.40), got %v, %v", ignoredCost, ignoredErr)
	}
}

// T04 (R04, E04): the alias tier:fast is priced as claude-haiku-5-5.
func TestPriceUsageResolvesTheTierFastAlias(t *testing.T) {
	cost, err := costTestPriceUsage(t, eventadapters.Usage{Model: "tier:fast", InputTokens: 1000000, OutputTokens: 1000000})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !costTestClose(cost, 0.60) {
		t.Errorf("expected 0.60, got %v", cost)
	}
}

// T05 (R05, E01, E02): a blank model or a negative token count is invalid usage, exit 1, cost 0.
func TestPriceUsageRejectsBlankModelAndNegativeTokens(t *testing.T) {
	blankCost, blankErr := costTestPriceUsage(t, eventadapters.Usage{Model: "", InputTokens: 5})
	costTestRequireInvalidUsage(t, blankCost, blankErr, "model", "invalid usage: model: is blank")

	negativeCost, negativeErr := costTestPriceUsage(t, eventadapters.Usage{Model: "claude-opus-5-5", OutputTokens: -1})
	costTestRequireInvalidUsage(t, negativeCost, negativeErr, "output_tokens", "invalid usage: output_tokens: must be 0 or more")
}

// T06 (R06, R20, E03): an unlisted model is an unknown price, exit 2, with sorted known names and a quoted model.
func TestPriceUsageReturnsUnknownModelPriceForUnlistedModels(t *testing.T) {
	for _, model := range []string{"gpt-x", "Claude-Opus-5-5"} {
		cost, err := costTestPriceUsage(t, eventadapters.Usage{Model: model, InputTokens: 1})

		unknownModel := costTestRequireUnknownModel(t, err)
		if cost != 0 {
			t.Errorf("model %q: expected cost 0, got %v", model, cost)
		}
		expectedNames := []string{"claude-haiku-5-5", "claude-opus-5-5", "claude-sonnet-5-5", "tier:fast"}
		if unknownModel.Model != model || unknownModel.NodeID != "" || !reflect.DeepEqual(unknownModel.KnownNames, expectedNames) {
			t.Errorf("model %q: unexpected error fields %+v", model, unknownModel)
		}
		expectedMessage := `no price for model "` + model + `"; known: ` + costTestKnownNames
		if err.Error() != expectedMessage {
			t.Errorf("expected message %q, got %q", expectedMessage, err.Error())
		}
	}

	_, err := costTestPriceUsage(t, eventadapters.Usage{Model: "gpt\x1b"})
	if _ = costTestRequireUnknownModel(t, err); strings.Contains(err.Error(), "\x1b") || !strings.Contains(err.Error(), `"gpt\x1b"`) {
		t.Errorf("expected the model to be quoted without a raw control character, got %q", err.Error())
	}
}

// T20 (R05, E01): a model of only spaces is blank too, so it is invalid usage (exit 1), not an unknown price.
func TestPriceUsageTreatsAWhitespaceModelAsBlank(t *testing.T) {
	cost, err := costTestPriceUsage(t, eventadapters.Usage{Model: "  \t ", InputTokens: 1})

	costTestRequireInvalidUsage(t, cost, err, "model", "invalid usage: model: is blank")
}

// T21 (R06, E04): model names match exactly: no trimming, no case folding, no half alias.
func TestPriceUsageMatchesModelNamesExactly(t *testing.T) {
	for _, model := range []string{" claude-opus-5-5", "claude-opus-5-5 ", "CLAUDE-OPUS-5-5", "Tier:fast", "tier:", "tier:fast "} {
		cost, err := costTestPriceUsage(t, eventadapters.Usage{Model: model, InputTokens: 1})

		unknownModel := costTestRequireUnknownModel(t, err)
		if cost != 0 || unknownModel.Model != model {
			t.Errorf("model %q: expected cost 0 and the same model in the error, got %v and %q", model, cost, unknownModel.Model)
		}
	}
}

// T22 (R05, E02): a negative count in each of the four token fields names that field.
func TestPriceUsageNamesTheNegativeTokenField(t *testing.T) {
	testCases := []struct {
		field string
		usage eventadapters.Usage
	}{
		{"input_tokens", eventadapters.Usage{Model: "claude-opus-5-5", InputTokens: -1}},
		{"output_tokens", eventadapters.Usage{Model: "claude-opus-5-5", OutputTokens: -1}},
		{"cache_read_tokens", eventadapters.Usage{Model: "claude-opus-5-5", CacheReadTokens: -1}},
		{"cache_write_tokens", eventadapters.Usage{Model: "claude-opus-5-5", CacheWriteTokens: -1}},
	}

	for _, testCase := range testCases {
		cost, err := costTestPriceUsage(t, testCase.usage)

		costTestRequireInvalidUsage(t, cost, err, testCase.field, "invalid usage: "+testCase.field+": must be 0 or more")
	}
}

// T23 (R04, E03): token counts near the largest int still give a finite, positive price.
func TestPriceUsageStaysFiniteForHugeTokenCounts(t *testing.T) {
	hugeCount := math.MaxInt / 4
	usage := eventadapters.Usage{Model: "claude-opus-5-5", InputTokens: hugeCount, OutputTokens: hugeCount, CacheReadTokens: hugeCount, CacheWriteTokens: hugeCount}

	cost, err := costTestPriceUsage(t, usage)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if math.IsInf(cost, 0) || math.IsNaN(cost) || cost <= 0 {
		t.Errorf("expected a finite positive cost, got %v", cost)
	}
}

// T17 (R19, E22): L0-08 with the real cost service accepts the x-posting spec: 60 runs, 0.027 USD, no findings.
func TestCostBudgetRuleWithTheCostServicePassesTheXPostingSpec(t *testing.T) {
	spec := costTestLoadXPostingSpec(t)
	rule := lintrules.NewCostBudgetRule(costTestNewService(t))
	intent := testutil.NewJobSearchIntent()

	findings := rule.Check(lintrules.LintInput{Spec: spec, Intent: intent, Now: testutil.FixedTime})

	if len(findings) != 0 {
		t.Errorf("expected no findings, got %+v", findings)
	}
	projection, err := costTestNewService(t).ProjectMonthlyCost(spec, intent)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if projection.RunsPerMonth != 60 || !costTestClose(projection.TotalUSDPerMonth, 0.027) {
		t.Errorf("expected 60 runs and 0.027 USD, got %d runs and %v USD", projection.RunsPerMonth, projection.TotalUSDPerMonth)
	}
}

// T18 (R17, R19): an opus agent node with step_cap 50 pushes the cost to 96 USD, so L0-08 names that node.
func TestCostBudgetRuleWithTheCostServiceFailsAnExpensiveAgentSpec(t *testing.T) {
	spec := costTestLoadXPostingSpec(t)
	spec.Nodes = append(spec.Nodes, designmodels.SpecNode{ID: "researcher", Kind: designmodels.NodeKindAgent, Model: "claude-opus-5-5", StepCap: 50})
	rule := lintrules.NewCostBudgetRule(costTestNewService(t))

	findings := rule.Check(lintrules.LintInput{Spec: spec, Intent: testutil.NewJobSearchIntent(), Now: testutil.FixedTime})

	expected := []designmodels.LintFinding{{
		RuleID:   "L0-08",
		Severity: designmodels.LintSeverityError,
		NodeID:   "researcher",
		Path:     fmt.Sprintf("nodes[%d]", len(spec.Nodes)-1),
		Message:  "projected cost $96.03 per month is over the budget of $15.00 (most expensive node: researcher at $96.00)",
	}}
	if !reflect.DeepEqual(findings, expected) {
		t.Errorf("expected %+v, got %+v", expected, findings)
	}
}

// costTestLoadXPostingSpec reads the S05 x-posting test spec through the real spec repository.
func costTestLoadXPostingSpec(t *testing.T) *designmodels.WorkflowSpec {
	t.Helper()

	fileStore := testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", designmodels.DefaultSpecPath)
	spec, err := designrepositories.NewSpecRepository(fileStore).FindSpec(designmodels.DefaultSpecPath)
	if err != nil {
		t.Fatalf("could not load the x-posting spec: %v", err)
	}
	return spec
}
