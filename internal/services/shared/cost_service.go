package shared

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cron"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/types"
)

// projectionWindow is how far ahead runs are counted: 720 hours, the "month" of the projection.
const projectionWindow = 720 * time.Hour

// costTokensPerPricedUnit is the number of tokens a price is quoted for (USD per million tokens).
const costTokensPerPricedUnit = 1000000.0

type costService struct {
	priceTable  sharedmodels.PriceTable
	modelPrices types.ModelPriceLookup // nil means only the embedded price table is used
	clock       func() time.Time
}

// NewCostService decodes and checks the price table once. Pass assets.ModelPricesJSON in production.
// A nil clock means the real clock.
func NewCostService(pricingJSON []byte, clock func() time.Time) (types.CostService, error) {
	return NewCostServiceWithModelPrices(pricingJSON, nil, clock)
}

// NewCostServiceWithModelPrices is NewCostService with the lookup that prices agent runs too, so a projection at design
// time and the cost of a run use the same price. The table still gives the default model and the token estimates.
func NewCostServiceWithModelPrices(pricingJSON []byte, modelPrices types.ModelPriceLookup, clock func() time.Time) (types.CostService, error) {
	priceTable, err := decodePriceTable(pricingJSON)
	if err != nil {
		return nil, err
	}
	if err := guardPriceTable(priceTable); err != nil {
		return nil, err
	}
	if clock == nil {
		clock = time.Now
	}
	return &costService{priceTable: priceTable, modelPrices: modelPrices, clock: clock}, nil
}

// PriceUsage turns the tokens of one usage into USD. It ignores usage.CostUSD.
func (service *costService) PriceUsage(usage types.Usage) (float64, error) {
	// 1. Check the usage itself.
	if err := guardUsage(usage); err != nil {
		return 0, err
	}
	// 2. Find the price of the model.
	modelPrice, found := service.findPrice(usage.Model)
	if !found {
		return 0, sharederrors.NewErrUnknownModelPrice(usage.Model, "", knownPriceNames(service.priceTable))
	}
	// 3. Add up the four token classes.
	return priceTokens(modelPrice, usage.InputTokens, usage.OutputTokens, usage.CacheReadTokens, usage.CacheWriteTokens), nil
}

// ProjectMonthlyCost works out the expected monthly run cost of a spec from its trigger schedule and its nodes.
func (service *costService) ProjectMonthlyCost(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (sharedmodels.CostProjection, error) {
	// 1. Check the spec and the intent can be projected at all.
	if err := guardProjectionInputs(spec, intent); err != nil {
		return sharedmodels.CostProjection{}, err
	}
	// 2. Count the runs in the next 720 hours.
	now := service.clock()
	runsPerMonth, zoneName, location, err := service.countRunsPerMonth(spec, intent, now)
	if err != nil {
		return sharedmodels.CostProjection{}, err
	}
	// 3. Start the assumptions list with the facts that are always true.
	pricesAsOf, pricesSource := service.oldestPriceDateAndSource(spec)
	assumptions := service.startAssumptions(spec, now, zoneName, location, runsPerMonth, pricesAsOf, pricesSource)
	// 4. Price every llm and agent node, in node order.
	perNode := map[string]float64{}
	totalUSD := 0.0
	for index, node := range spec.Nodes {
		if node.Kind != designmodels.NodeKindLLM && node.Kind != designmodels.NodeKindAgent {
			continue
		}
		nodeUSD, nodeAssumptions, err := service.priceNodeForMonth(node, index, runsPerMonth)
		if err != nil {
			return sharedmodels.CostProjection{}, err
		}
		perNode[perNodeKey(node, index)] += nodeUSD
		totalUSD += nodeUSD
		assumptions = append(assumptions, nodeAssumptions...)
	}
	// 5. Add the closing assumptions and return the projection.
	assumptions = append(assumptions, mapNodeAssumptions(spec)...)
	assumptions = append(assumptions, "connector and API calls are not priced; api_usd_per_month is 0")
	isStale := pricesAreStale(pricesAsOf, service.priceTable.RecheckAfterDays, now)
	if isStale {
		assumptions = append(assumptions, staleAssumption(service.priceTable.RecheckAfterDays, pricesSource))
	}
	return sharedmodels.CostProjection{
		RunsPerMonth:     runsPerMonth,
		LLMUSDPerMonth:   totalUSD,
		APIUSDPerMonth:   0,
		TotalUSDPerMonth: totalUSD,
		PerNode:          perNode,
		Assumptions:      assumptions,
		PricesAsOf:       pricesAsOf,
		PricesStale:      isStale,
	}, nil
}

// findPrice returns the list price of a model from the shared lookup, or from the embedded table without one.
func (service *costService) findPrice(model string) (types.ModelListPrice, bool) {
	if service.modelPrices != nil {
		return service.modelPrices.FindModelPrice(model)
	}
	modelPrice, found := findModelPrice(service.priceTable, model)
	if !found {
		return types.ModelListPrice{}, false
	}
	price := claudeListPrice(modelPrice)
	price.PricesAsOf = service.priceTable.PricesAsOf
	return price, true
}

// decodePriceTable reads the JSON strictly: no unknown field and nothing after the value.
func decodePriceTable(pricingJSON []byte) (sharedmodels.PriceTable, error) {
	var priceTable sharedmodels.PriceTable
	decoder := json.NewDecoder(bytes.NewReader(pricingJSON))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&priceTable); err != nil {
		return sharedmodels.PriceTable{}, sharederrors.NewErrPricingTableInvalid("cannot decode: "+err.Error(), err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return sharedmodels.PriceTable{}, sharederrors.NewErrPricingTableInvalid("cannot decode: there is more than one JSON value", nil)
	}
	return priceTable, nil
}

// findModelPrice looks for a model by exact id first, then by exact alias.
func findModelPrice(priceTable sharedmodels.PriceTable, model string) (sharedmodels.ModelPrice, bool) {
	for _, modelPrice := range priceTable.Models {
		if modelPrice.Model == model {
			return modelPrice, true
		}
	}
	targetModel, isAlias := priceTable.Aliases[model]
	if !isAlias {
		return sharedmodels.ModelPrice{}, false
	}
	for _, modelPrice := range priceTable.Models {
		if modelPrice.Model == targetModel {
			return modelPrice, true
		}
	}
	return sharedmodels.ModelPrice{}, false
}

// knownPriceNames lists every model id and alias, sorted.
func knownPriceNames(priceTable sharedmodels.PriceTable) []string {
	names := []string{}
	for _, modelPrice := range priceTable.Models {
		names = append(names, modelPrice.Model)
	}
	for aliasName := range priceTable.Aliases {
		names = append(names, aliasName)
	}
	sort.Strings(names)
	return names
}

// priceTokens returns the USD cost of the four token classes at the model's prices.
func priceTokens(price types.ModelListPrice, input, output, cacheRead, cacheWrite int) float64 {
	totalUSD := float64(input)*price.InputPerMillionUSD +
		float64(output)*price.OutputPerMillionUSD +
		float64(cacheRead)*price.CacheReadPerMillionUSD +
		float64(cacheWrite)*price.CacheWritePerMillionUSD
	return totalUSD / costTokensPerPricedUnit
}

// pricesAreStale reports whether now is later than the date of the prices plus the re-check period.
func pricesAreStale(pricesAsOf string, recheckAfterDays int, now time.Time) bool {
	pricesDate, err := time.Parse(costPriceDateLayout, pricesAsOf)
	if err != nil {
		return true // a date that cannot be read is never trusted
	}
	return now.UTC().After(pricesDate.AddDate(0, 0, recheckAfterDays))
}

// staleAssumption is the assumption text that tells the user to re-check old prices.
func staleAssumption(recheckAfterDays int, pricesSource string) string {
	return fmt.Sprintf("prices are older than %d days; re-check them at %s", recheckAfterDays, pricesSource)
}

// oldestPriceDateAndSource returns the date and the source of the oldest list that prices a node of the spec. Without
// a priced node it is the built-in table.
func (service *costService) oldestPriceDateAndSource(spec *designmodels.WorkflowSpec) (string, string) {
	oldestDate, oldestSource := "", ""
	for _, node := range spec.Nodes {
		if node.Kind != designmodels.NodeKindLLM && node.Kind != designmodels.NodeKindAgent {
			continue
		}
		model := node.Model
		if strings.TrimSpace(model) == "" {
			model = service.priceTable.DefaultModel
		}
		modelPrice, found := service.findPrice(model)
		if !found {
			continue
		}
		if modelPrice.PricesAsOf == "" {
			modelPrice.PricesAsOf = service.priceTable.PricesAsOf // a lookup that names no date: the built-in table
		}
		if oldestDate == "" || modelPrice.PricesAsOf < oldestDate { // dates like 2026-11-03 sort as text
			oldestDate, oldestSource = modelPrice.PricesAsOf, priceListSource(modelPrice, service.priceTable)
		}
	}
	if oldestDate == "" {
		return service.priceTable.PricesAsOf, service.priceTable.Source
	}
	return oldestDate, oldestSource
}

// priceListSource says where the list of a price can be read: OpenRouter's, or the page of the built-in table.
func priceListSource(modelPrice types.ModelListPrice, priceTable sharedmodels.PriceTable) string {
	if modelPrice.Source == types.CostSourceOpenRouterListPrice {
		return openRouterModelsURL
	}
	return priceTable.Source
}

// countRunsPerMonth counts the schedule's fire times from now to now + 720 hours.
// It returns the count, the name of the zone and the loaded zone, so nobody loads it twice.
func (service *costService) countRunsPerMonth(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, now time.Time) (int, string, *time.Location, error) {
	expression, err := scheduleExpression(spec.Trigger)
	if err != nil {
		return 0, "", nil, err
	}
	schedule, err := cron.Parse(expression)
	if err != nil {
		return 0, "", nil, sharederrors.NewErrCostNotProjectable("the trigger schedule cannot be read", err)
	}
	zoneName := spec.Trigger.Timezone
	if strings.TrimSpace(zoneName) == "" {
		zoneName = intent.OwnerTimezone
	}
	location, err := cron.LoadZone(zoneName)
	if err != nil {
		return 0, "", nil, sharederrors.NewErrCostNotProjectable("the time zone cannot be used", err)
	}
	// CountFireTimes counts (from, until]. Both ends move back one nanosecond, so the window is
	// [now, now + 720 hours): a run exactly at now counts and one exactly at the end does not.
	windowStart := now.Add(-time.Nanosecond)
	windowEnd := now.Add(projectionWindow - time.Nanosecond)
	return cron.CountFireTimes(schedule, location, windowStart, windowEnd), zoneName, location, nil
}

// scheduleExpression returns the trigger's cron text, else its every text.
func scheduleExpression(trigger designmodels.SpecTrigger) (string, error) {
	if strings.TrimSpace(trigger.Cron) != "" {
		return trigger.Cron, nil
	}
	if strings.TrimSpace(trigger.Every) != "" {
		return trigger.Every, nil
	}
	reason := fmt.Sprintf("the %q trigger has neither cron nor every", trigger.Type)
	return "", sharederrors.NewErrCostNotProjectable(reason, nil)
}

// openRouterModelsURL is where the OpenRouter price list is read.
const openRouterModelsURL = "https://openrouter.ai/api/v1/models"

// startAssumptions writes assumptions 1 to 4: the window, the prices and the token estimates used.
func (service *costService) startAssumptions(spec *designmodels.WorkflowSpec, now time.Time, zoneName string, location *time.Location, runsPerMonth int, pricesAsOf string, pricesSource string) []string {
	assumptions := []string{
		fmt.Sprintf("runs counted over the 720 hours from %s in %s: %d runs", now.In(location).Format(time.RFC3339), zoneName, runsPerMonth),
		fmt.Sprintf("prices are list prices as of %s from %s", pricesAsOf, pricesSource),
	}
	estimates := service.priceTable.Estimates
	if costHasNodeOfKind(spec, designmodels.NodeKindLLM) {
		assumptions = append(assumptions, fmt.Sprintf("each llm call is estimated at %d input and %d output tokens", estimates.LLMCall.InputTokens, estimates.LLMCall.OutputTokens))
	}
	if costHasNodeOfKind(spec, designmodels.NodeKindAgent) {
		assumptions = append(assumptions, fmt.Sprintf("each agent step is estimated at %d input and %d output tokens", estimates.AgentStep.InputTokens, estimates.AgentStep.OutputTokens))
	}
	return assumptions
}

// costHasNodeOfKind reports whether the spec has a node of exactly this kind.
func costHasNodeOfKind(spec *designmodels.WorkflowSpec, kind string) bool {
	for _, node := range spec.Nodes {
		if node.Kind == kind {
			return true
		}
	}
	return false
}

// mapNodeAssumptions writes one assumption per map node, in node order.
func mapNodeAssumptions(spec *designmodels.WorkflowSpec) []string {
	assumptions := []string{}
	for index, node := range spec.Nodes {
		if node.Kind != designmodels.NodeKindMap {
			continue
		}
		name := lintrules.DisplayName(perNodeKey(node, index))
		assumptions = append(assumptions, fmt.Sprintf("map node %s: the nodes it repeats are counted once per run; real cost grows with the number of items", name))
	}
	return assumptions
}

// priceNodeForMonth returns what one llm or agent node costs in a month, and the assumptions it needed.
func (service *costService) priceNodeForMonth(node designmodels.SpecNode, index int, runsPerMonth int) (float64, []string, error) {
	nodeKey := perNodeKey(node, index)
	nodeName := lintrules.DisplayName(nodeKey)
	assumptions := []string{}

	model := node.Model
	if strings.TrimSpace(model) == "" {
		model = service.priceTable.DefaultModel
		assumptions = append(assumptions, fmt.Sprintf("node %s has no model; priced as %s", nodeName, model))
	}
	modelPrice, found := service.findPrice(model)
	if !found {
		return 0, nil, sharederrors.NewErrUnknownModelPrice(model, nodeKey, knownPriceNames(service.priceTable))
	}
	if modelPrice.Source == types.CostSourceOpenRouterListPrice {
		assumptions = append(assumptions, fmt.Sprintf("node %s: %s is priced from the OpenRouter price list", nodeName, model))
	}

	if node.Kind == designmodels.NodeKindLLM {
		estimate := service.priceTable.Estimates.LLMCall
		costPerRun := priceTokens(modelPrice, estimate.InputTokens, estimate.OutputTokens, 0, 0)
		return float64(runsPerMonth) * costPerRun, assumptions, nil
	}

	steps := node.StepCap
	if steps <= 0 {
		steps = service.priceTable.Estimates.DefaultAgentSteps
		assumptions = append(assumptions, fmt.Sprintf("agent node %s has no step_cap; counted as %d steps", nodeName, steps))
	}
	estimate := service.priceTable.Estimates.AgentStep
	costPerStep := priceTokens(modelPrice, estimate.InputTokens, estimate.OutputTokens, 0, 0)
	return float64(runsPerMonth) * float64(steps) * costPerStep, assumptions, nil
}

// perNodeKey is the node's id, or "nodes[i]" when the id is blank.
func perNodeKey(node designmodels.SpecNode, index int) string {
	if strings.TrimSpace(node.ID) == "" {
		return fmt.Sprintf("nodes[%d]", index)
	}
	return node.ID
}
