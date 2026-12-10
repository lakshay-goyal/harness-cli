package shared

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
)

// costPriceDateLayout is how prices_as_of is written: 2026-11-03.
const costPriceDateLayout = "2006-01-02"

// guardUsage refuses a usage with a blank model or a negative token count.
func guardUsage(usage eventadapters.Usage) error {
	if strings.TrimSpace(usage.Model) == "" {
		return sharederrors.NewErrInvalidUsage("model", "is blank")
	}
	tokenFields := []struct {
		name  string
		count int
	}{
		{"input_tokens", usage.InputTokens},
		{"output_tokens", usage.OutputTokens},
		{"cache_read_tokens", usage.CacheReadTokens},
		{"cache_write_tokens", usage.CacheWriteTokens},
	}
	for _, tokenField := range tokenFields {
		if tokenField.count < 0 {
			return sharederrors.NewErrInvalidUsage(tokenField.name, "must be 0 or more")
		}
	}
	return nil
}

// guardProjectionInputs refuses a missing spec, a missing intent and a trigger that has no schedule.
func guardProjectionInputs(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) error {
	if spec == nil {
		return sharederrors.NewErrCostNotProjectable("there is no workflow spec", nil)
	}
	if intent == nil {
		return sharederrors.NewErrCostNotProjectable("there is no intent contract", nil)
	}
	triggerType := spec.Trigger.Type
	if triggerType != designmodels.SpecTriggerSchedule && triggerType != designmodels.SpecTriggerPoll {
		reason := fmt.Sprintf("a %q trigger has no schedule, so runs per month are unknown", triggerType)
		return sharederrors.NewErrCostNotProjectable(reason, nil)
	}
	return nil
}

// guardPriceTable checks the rules P02 to P10 of the price table, in order, and names the first broken one.
func guardPriceTable(priceTable sharedmodels.PriceTable) error {
	if err := guardPriceTableHeader(priceTable); err != nil {
		return err
	}
	if err := guardPriceTableModels(priceTable); err != nil {
		return err
	}
	if err := guardPriceTableDefaults(priceTable); err != nil {
		return err
	}
	return guardPriceTableEstimates(priceTable.Estimates)
}

// guardPriceTableHeader checks P02 to P05: version, source, currency, date and re-check period.
func guardPriceTableHeader(priceTable sharedmodels.PriceTable) error {
	if priceTable.SchemaVersion != sharedmodels.CurrentPriceTableSchemaVersion {
		reason := fmt.Sprintf("unsupported schema_version %d (want %d)", priceTable.SchemaVersion, sharedmodels.CurrentPriceTableSchemaVersion)
		return sharederrors.NewErrPricingTableInvalid(reason, nil)
	}
	if strings.TrimSpace(priceTable.Source) == "" {
		return sharederrors.NewErrPricingTableInvalid("source is empty", nil)
	}
	if priceTable.Currency != "USD" {
		return sharederrors.NewErrPricingTableInvalid("currency must be USD", nil)
	}
	if _, err := time.Parse(costPriceDateLayout, priceTable.PricesAsOf); err != nil {
		return sharederrors.NewErrPricingTableInvalid("prices_as_of must be a date like 2026-11-03", nil)
	}
	if priceTable.RecheckAfterDays <= 0 {
		return sharederrors.NewErrPricingTableInvalid("recheck_after_days must be above 0", nil)
	}
	return nil
}

// guardPriceTableModels checks P06 and P07: there are models, their ids are unique and their prices make sense.
func guardPriceTableModels(priceTable sharedmodels.PriceTable) error {
	if len(priceTable.Models) == 0 {
		return sharederrors.NewErrPricingTableInvalid("no models", nil)
	}
	seenModels := map[string]bool{}
	for index, modelPrice := range priceTable.Models {
		if strings.TrimSpace(modelPrice.Model) == "" {
			return sharederrors.NewErrPricingTableInvalid(fmt.Sprintf("model at models[%d] has no id", index), nil)
		}
		if seenModels[modelPrice.Model] {
			return sharederrors.NewErrPricingTableInvalid(fmt.Sprintf("model %q is listed twice", modelPrice.Model), nil)
		}
		seenModels[modelPrice.Model] = true
	}
	for _, modelPrice := range priceTable.Models {
		if err := guardModelPriceValues(modelPrice); err != nil {
			return err
		}
	}
	return nil
}

// guardModelPriceValues checks P07: input and output prices are above 0, cache prices are 0 or more, all finite.
func guardModelPriceValues(modelPrice sharedmodels.ModelPrice) error {
	if !costPriceIsPositiveAndFinite(modelPrice.InputPerMillionUSD) {
		return sharederrors.NewErrPricingTableInvalid(fmt.Sprintf("model %q: input_per_million_usd must be above 0", modelPrice.Model), nil)
	}
	if !costPriceIsPositiveAndFinite(modelPrice.OutputPerMillionUSD) {
		return sharederrors.NewErrPricingTableInvalid(fmt.Sprintf("model %q: output_per_million_usd must be above 0", modelPrice.Model), nil)
	}
	if !costPriceIsZeroOrMoreAndFinite(modelPrice.CacheReadPerMillionUSD) {
		return sharederrors.NewErrPricingTableInvalid(fmt.Sprintf("model %q: cache_read_per_million_usd must be 0 or more", modelPrice.Model), nil)
	}
	if !costPriceIsZeroOrMoreAndFinite(modelPrice.CacheWritePerMillionUSD) {
		return sharederrors.NewErrPricingTableInvalid(fmt.Sprintf("model %q: cache_write_per_million_usd must be 0 or more", modelPrice.Model), nil)
	}
	return nil
}

// guardPriceTableDefaults checks P08 and P09: the default model and every alias point at a listed model.
func guardPriceTableDefaults(priceTable sharedmodels.PriceTable) error {
	if !costTableListsModel(priceTable, priceTable.DefaultModel) {
		return sharederrors.NewErrPricingTableInvalid(fmt.Sprintf("default_model %q is not in models", priceTable.DefaultModel), nil)
	}
	aliasNames := make([]string, 0, len(priceTable.Aliases))
	for aliasName := range priceTable.Aliases {
		aliasNames = append(aliasNames, aliasName)
	}
	sort.Strings(aliasNames)
	for _, aliasName := range aliasNames {
		if strings.TrimSpace(aliasName) == "" {
			return sharederrors.NewErrPricingTableInvalid("alias name is blank", nil)
		}
		if costTableListsModel(priceTable, aliasName) {
			return sharederrors.NewErrPricingTableInvalid(fmt.Sprintf("alias %q hides a model id", aliasName), nil)
		}
		if !costTableListsModel(priceTable, priceTable.Aliases[aliasName]) {
			reason := fmt.Sprintf("alias %q points to unknown model %q", aliasName, priceTable.Aliases[aliasName])
			return sharederrors.NewErrPricingTableInvalid(reason, nil)
		}
	}
	return nil
}

// guardPriceTableEstimates checks P10: every token estimate and the default step count are above 0.
func guardPriceTableEstimates(estimates sharedmodels.CostEstimates) error {
	checks := []struct {
		name  string
		value int
	}{
		{"estimates.llm_call.input_tokens", estimates.LLMCall.InputTokens},
		{"estimates.llm_call.output_tokens", estimates.LLMCall.OutputTokens},
		{"estimates.agent_step.input_tokens", estimates.AgentStep.InputTokens},
		{"estimates.agent_step.output_tokens", estimates.AgentStep.OutputTokens},
		{"estimates.default_agent_steps", estimates.DefaultAgentSteps},
	}
	for _, check := range checks {
		if check.value <= 0 {
			return sharederrors.NewErrPricingTableInvalid(check.name+" must be above 0", nil)
		}
	}
	return nil
}

// costTableListsModel reports whether the table lists a model with exactly this id.
func costTableListsModel(priceTable sharedmodels.PriceTable, model string) bool {
	for _, modelPrice := range priceTable.Models {
		if modelPrice.Model == model {
			return true
		}
	}
	return false
}

// costPriceIsPositiveAndFinite reports whether the number is above 0 and is not NaN or infinite.
func costPriceIsPositiveAndFinite(value float64) bool {
	return value > 0 && !math.IsInf(value, 0)
}

// costPriceIsZeroOrMoreAndFinite reports whether the number is 0 or more and is not NaN or infinite.
func costPriceIsZeroOrMoreAndFinite(value float64) bool {
	return value >= 0 && !math.IsInf(value, 0)
}
