package shared_test

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// costTestClose says whether two amounts of money are equal enough (spec section 7: 1e-9).
func costTestClose(actual float64, expected float64) bool {
	return math.Abs(actual-expected) < 1e-9
}

// costTestClockAt returns a clock that always says the given time.
func costTestClockAt(now time.Time) func() time.Time {
	return func() time.Time { return now }
}

// costTestPriceTable decodes the embedded price table, so a test can break one field of it.
func costTestPriceTable(t *testing.T) sharedmodels.PriceTable {
	t.Helper()

	var priceTable sharedmodels.PriceTable
	if err := json.Unmarshal(assets.ModelPricesJSON, &priceTable); err != nil {
		t.Fatalf("the embedded price table must decode: %v", err)
	}
	return priceTable
}

// costTestMarshal turns a price table back into JSON bytes.
func costTestMarshal(t *testing.T, priceTable sharedmodels.PriceTable) []byte {
	t.Helper()

	data, err := json.Marshal(priceTable)
	if err != nil {
		t.Fatalf("could not write the price table: %v", err)
	}
	return data
}

// costTestNewService builds the real cost service on the embedded prices with the fixed clock.
func costTestNewService(t *testing.T) types.CostService {
	t.Helper()

	service, err := shared.NewCostService(assets.ModelPricesJSON, testutil.FixedClock())
	if err != nil {
		t.Fatalf("expected the embedded price table to be accepted, got %v", err)
	}
	return service
}

// costTestRequireInvalidTable fails the test unless err is an ErrPricingTableInvalid (exit 1) with the reason inside.
func costTestRequireInvalidTable(t *testing.T, service types.CostService, err error, expectedReason string) *sharederrors.ErrPricingTableInvalid {
	t.Helper()

	if service != nil {
		t.Errorf("expected a nil service, got %v", service)
	}
	var invalidTable *sharederrors.ErrPricingTableInvalid
	if !errors.As(err, &invalidTable) {
		t.Fatalf("expected *apperrors.ErrPricingTableInvalid, got %T: %v", err, err)
	}
	if sharederrors.ExitCodeFor(err) != 1 {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
	if invalidTable.ErrorCode() != "pricing_table_invalid" {
		t.Errorf("expected error code pricing_table_invalid, got %q", invalidTable.ErrorCode())
	}
	if !strings.Contains(invalidTable.Reason, expectedReason) {
		t.Errorf("expected the reason to contain %q, got %q", expectedReason, invalidTable.Reason)
	}
	if !strings.HasPrefix(err.Error(), "the pricing table is invalid: ") || !strings.Contains(err.Error(), expectedReason) {
		t.Errorf("unexpected message %q", err.Error())
	}
	return invalidTable
}

// costPriceTableCase breaks one rule of section 4.4 and says the reason text expected.
type costPriceTableCase struct {
	name           string
	breakTable     func(priceTable *sharedmodels.PriceTable)
	expectedReason string
}

// T02 (R02, R03, E07): every rule P02-P10 of the price table is checked and the first broken one is named.
func TestNewCostServiceRejectsInvalidPriceTables(t *testing.T) {
	testCases := []costPriceTableCase{
		{"P02 schema version", func(table *sharedmodels.PriceTable) { table.SchemaVersion = 2 }, "unsupported schema_version 2 (want 1)"},
		{"P03 blank source", func(table *sharedmodels.PriceTable) { table.Source = "" }, "source is empty"},
		{"P03 currency", func(table *sharedmodels.PriceTable) { table.Currency = "EUR" }, "currency must be USD"},
		{"P04 impossible date", func(table *sharedmodels.PriceTable) { table.PricesAsOf = "2026-13-40" }, "prices_as_of must be a date like 2026-11-03"},
		{"P04 one digit day", func(table *sharedmodels.PriceTable) { table.PricesAsOf = "2026-11-3" }, "prices_as_of must be a date like 2026-11-03"},
		{"P04 date with time", func(table *sharedmodels.PriceTable) { table.PricesAsOf = "2026-11-03T00:00:00Z" }, "prices_as_of must be a date like 2026-11-03"},
		{"P05 zero days", func(table *sharedmodels.PriceTable) { table.RecheckAfterDays = 0 }, "recheck_after_days must be above 0"},
		{"P05 negative days", func(table *sharedmodels.PriceTable) { table.RecheckAfterDays = -5 }, "recheck_after_days must be above 0"},
		{"P06 no models", func(table *sharedmodels.PriceTable) { table.Models = nil }, "no models"},
		{"P06 blank model id", func(table *sharedmodels.PriceTable) { table.Models[1].Model = "" }, "model at models[1] has no id"},
		{"P06 duplicate model id", func(table *sharedmodels.PriceTable) { table.Models[1].Model = table.Models[0].Model }, `model "claude-haiku-5-5" is listed twice`},
		{"P07 input price zero", func(table *sharedmodels.PriceTable) { table.Models[0].InputPerMillionUSD = 0 }, `model "claude-haiku-5-5": input_per_million_usd must be above 0`},
		{"P07 output price negative", func(table *sharedmodels.PriceTable) { table.Models[0].OutputPerMillionUSD = -1 }, `model "claude-haiku-5-5": output_per_million_usd must be above 0`},
		{"P07 cache read negative", func(table *sharedmodels.PriceTable) { table.Models[0].CacheReadPerMillionUSD = -1 }, `model "claude-haiku-5-5": cache_read_per_million_usd must be`},
		{"P07 cache write negative", func(table *sharedmodels.PriceTable) { table.Models[2].CacheWritePerMillionUSD = -1 }, `model "claude-sonnet-5-5": cache_write_per_million_usd must be`},
		{"P08 default model", func(table *sharedmodels.PriceTable) { table.DefaultModel = "gpt-x" }, `default_model "gpt-x" is not in models`},
		{"P09 alias target unknown", func(table *sharedmodels.PriceTable) { table.Aliases = map[string]string{"tier:fast": "x"} }, `alias "tier:fast" points to unknown model "x"`},
		{"P09 alias hides a model id", func(table *sharedmodels.PriceTable) {
			table.Aliases = map[string]string{"claude-opus-5-5": "claude-haiku-5-5"}
		}, `alias "claude-opus-5-5" hides a model id`},
		{"P09 blank alias key", func(table *sharedmodels.PriceTable) { table.Aliases = map[string]string{"": "claude-haiku-5-5"} }, "alias"},
		{"P10 llm input tokens", func(table *sharedmodels.PriceTable) { table.Estimates.LLMCall.InputTokens = 0 }, "estimates.llm_call.input_tokens must be above 0"},
		{"P10 llm output tokens", func(table *sharedmodels.PriceTable) { table.Estimates.LLMCall.OutputTokens = 0 }, "estimates.llm_call.output_tokens must be above 0"},
		{"P10 agent input tokens", func(table *sharedmodels.PriceTable) { table.Estimates.AgentStep.InputTokens = -1 }, "estimates.agent_step.input_tokens must be above 0"},
		{"P10 agent output tokens", func(table *sharedmodels.PriceTable) { table.Estimates.AgentStep.OutputTokens = 0 }, "estimates.agent_step.output_tokens must be above 0"},
		{"P10 default agent steps", func(table *sharedmodels.PriceTable) { table.Estimates.DefaultAgentSteps = 0 }, "estimates.default_agent_steps must be above 0"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			priceTable := costTestPriceTable(t)
			testCase.breakTable(&priceTable)

			service, err := shared.NewCostService(costTestMarshal(t, priceTable), testutil.FixedClock())

			_ = costTestRequireInvalidTable(t, service, err, testCase.expectedReason)
		})
	}
}

// T24 (R02, E06, E07, E08): bad JSON is refused with the decode error kept as the cause; trailing whitespace is fine.
func TestNewCostServiceDecodesThePriceJSONStrictly(t *testing.T) {
	validJSON := string(assets.ModelPricesJSON)
	compactJSON := string(costTestMarshal(t, costTestPriceTable(t)))
	badInputs := []struct {
		name string
		data []byte
	}{
		{"nil bytes", nil},
		{"empty", []byte("")},
		{"only whitespace", []byte(" \n\t ")},
		{"open brace", []byte("{")},
		{"null", []byte("null")},
		{"unknown field", []byte(strings.Replace(compactJSON, `"currency"`, `"extra":1,"currency"`, 1))},
		{"trailing object", []byte(validJSON + "{}")},
		{"second value after newlines", []byte(validJSON + "\n\n" + validJSON)},
		{"byte order mark", []byte("\xef\xbb\xbf" + validJSON)},
		{"overflowing number", []byte(strings.Replace(compactJSON, `"input_per_million_usd":0.1,`, `"input_per_million_usd":1e999,`, 1))},
		{"string where a number belongs", []byte(strings.Replace(compactJSON, `"recheck_after_days":365`, `"recheck_after_days":"365"`, 1))},
	}

	for _, badInput := range badInputs {
		t.Run(badInput.name, func(t *testing.T) {
			service, err := shared.NewCostService(badInput.data, testutil.FixedClock())

			_ = costTestRequireInvalidTable(t, service, err, "")
		})
	}

	t.Run("trailing whitespace is accepted", func(t *testing.T) {
		service, err := shared.NewCostService([]byte(validJSON+"\n  \t\n"), testutil.FixedClock())

		if err != nil || service == nil {
			t.Fatalf("expected trailing whitespace to be accepted, got service %v, error %v", service, err)
		}
	})
	t.Run("a broken JSON keeps its decode error as the cause", func(t *testing.T) {
		_, err := shared.NewCostService([]byte("{"), testutil.FixedClock())

		var invalidTable *sharederrors.ErrPricingTableInvalid
		if !errors.As(err, &invalidTable) || invalidTable.Cause == nil || errors.Unwrap(invalidTable) == nil {
			t.Fatalf("expected the decode error as the cause, got %v", err)
		}
		if !strings.Contains(invalidTable.Reason, "cannot decode") {
			t.Errorf("expected a reason starting with cannot decode, got %q", invalidTable.Reason)
		}
	})
}

// T25 (R03, E11): when several rules are broken the first one in the order P01-P10 is reported.
func TestNewCostServiceReportsTheFirstBrokenRule(t *testing.T) {
	priceTable := costTestPriceTable(t)
	priceTable.Source = ""
	priceTable.DefaultModel = "gpt-x"
	priceTable.Estimates.DefaultAgentSteps = 0

	service, err := shared.NewCostService(costTestMarshal(t, priceTable), testutil.FixedClock())

	_ = costTestRequireInvalidTable(t, service, err, "source is empty")
	var invalidTable *sharederrors.ErrPricingTableInvalid
	errors.As(err, &invalidTable)
	if strings.Contains(invalidTable.Reason, "default_model") {
		t.Errorf("expected only the first broken rule, got %q", invalidTable.Reason)
	}
}

// T26 (E12): a nil clock does not make the service panic; it falls back to the real clock.
func TestNewCostServiceWithANilClockFallsBackToTheRealClock(t *testing.T) {
	service, err := shared.NewCostService(assets.ModelPricesJSON, nil)
	if err != nil || service == nil {
		t.Fatalf("expected a service for a nil clock, got service %v, error %v", service, err)
	}
	spec := &designmodels.WorkflowSpec{Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * *", Timezone: "UTC"}}

	projection, err := service.ProjectMonthlyCost(spec, testutil.NewJobSearchIntent())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if projection.RunsPerMonth < 29 || projection.RunsPerMonth > 31 {
		t.Errorf("expected about 30 daily runs in 720 hours, got %d", projection.RunsPerMonth)
	}
}
