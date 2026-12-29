package shared

import (
	"sort"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
)

// shortModelNameStart starts every short model name, such as "tier:fast". No model id starts with it.
const shortModelNameStart = "tier:"

// ModelIDOf returns the id of the model a name in a spec stands for. A short name is looked up in the "aliases" of
// model_prices.json, the one table that also gives its price. Every other name is a model id and comes back unchanged.
// A short name that is not in the table is an error: no model has that id, so a product must never hold it.
func ModelIDOf(modelName string) (string, error) {
	if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(modelName)), shortModelNameStart) {
		return modelName, nil
	}
	priceTable, err := decodePriceTable(assets.ModelPricesJSON)
	if err != nil {
		return "", err
	}
	modelID, isKnown := priceTable.Aliases[modelName]
	if !isKnown {
		return "", sharederrors.NewErrUnknownShortModelName(modelName, sortedNamesOf(priceTable.Aliases))
	}
	return modelID, nil
}

// modelSettingName is the block setting that names the model of a step.
const modelSettingName = "model"

// ModelOfStep returns the model name a step asks for, or "" when it names none and its runtime uses its default model.
// The settings of a block win over the step, because the block runtimes read the settings.
func ModelOfStep(node designmodels.SpecNode) string {
	settingsModel, _ := node.Settings[modelSettingName].(string)
	if node.Block != "" && strings.TrimSpace(settingsModel) != "" {
		return settingsModel
	}
	return node.Model
}

// ModelIDOfStep returns the id of the model a step really runs, for texts a person reads. A short name that Forge does not
// know comes back as it is written: the spec check refuses it, so it never runs.
func ModelIDOfStep(node designmodels.SpecNode) string {
	modelName := ModelOfStep(node)
	modelID, err := ModelIDOf(modelName)
	if err != nil {
		return modelName
	}
	return modelID
}

// sortedNamesOf returns the short names of the table in byte order.
func sortedNamesOf(aliases map[string]string) []string {
	names := make([]string, 0, len(aliases))
	for name := range aliases {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
