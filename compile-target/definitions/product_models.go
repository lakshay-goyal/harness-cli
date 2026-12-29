package definitions

import (
	"maps"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// The two places a step can name its model: the step itself, and the settings of its block.
const (
	modelField         = "model"
	settingsModelField = "settings.model"
)

// SpecForProduct returns the spec that a product is written from. It is a copy in which every model name is the id of a
// real model: a short name such as "tier:fast" means nothing outside Forge. The given spec keeps its short names, so
// spec.yaml and its hash stay the same.
func SpecForProduct(spec *designmodels.WorkflowSpec, framework string) (*designmodels.WorkflowSpec, error) {
	catalogue, err := DefaultBlockCatalogue()
	if err != nil {
		return nil, err
	}
	productSpec := *spec
	productSpec.Nodes = make([]designmodels.SpecNode, 0, len(spec.Nodes))
	for _, node := range spec.Nodes {
		productNode, err := NodeWithModelIDs(node)
		if err != nil {
			return nil, err
		}
		if blockTakesModel(catalogue, node.Block) {
			productNode.Settings = settingsForProduct(node, productNode, framework)
		}
		productSpec.Nodes = append(productSpec.Nodes, productNode)
	}
	return &productSpec, nil
}

// NodeWithModelIDs returns a copy of a step in which each short model name is replaced by its model id.
func NodeWithModelIDs(node designmodels.SpecNode) (designmodels.SpecNode, error) {
	modelID, err := shared.ModelIDOf(node.Model)
	if err != nil {
		return designmodels.SpecNode{}, builderrors.NewErrCompileSpecUnsupported(node.ID, modelField, err.Error())
	}
	node.Model = modelID

	settingsModel, hasSettingsModel := node.Settings[modelField].(string)
	if !hasSettingsModel {
		return node, nil
	}
	settingsModelID, err := shared.ModelIDOf(settingsModel)
	if err != nil {
		return designmodels.SpecNode{}, builderrors.NewErrCompileSpecUnsupported(node.ID, settingsModelField, err.Error())
	}
	node.Settings = settingsWithModel(node.Settings, settingsModelID)
	return node, nil
}

// settingsForProduct returns the block settings of a product step. The block runtimes read the model from the settings
// only, so a model that only the step names is copied there.
func settingsForProduct(node designmodels.SpecNode, productNode designmodels.SpecNode, framework string) map[string]any {
	modelName, modelID := shared.ModelOfStep(node), shared.ModelOfStep(productNode)
	if modelID == "" {
		return productNode.Settings
	}
	// n8n calls OpenRouter itself, so it needs OpenRouter's form of the id. The other runtimes make that form in the call.
	wasShortName := modelID != modelName
	if framework == intakemodels.FrameworkN8n && wasShortName {
		modelID = openrouteradapters.ToOpenRouterModel(modelID)
	}
	return settingsWithModel(productNode.Settings, modelID)
}

// settingsWithModel returns a copy of block settings that names this model.
func settingsWithModel(settings map[string]any, modelID string) map[string]any {
	copiedSettings := map[string]any{}
	maps.Copy(copiedSettings, settings)
	copiedSettings[modelField] = modelID
	return copiedSettings
}

// blockTakesModel reports whether the settings of a block can name a model.
func blockTakesModel(catalogue BlockCatalogue, blockName string) bool {
	definition, _ := catalogue.Definition(blockName)
	properties, _ := definition.Settings["properties"].(map[string]any)
	_, takesModel := properties[modelField]
	return takesModel
}

// UnknownModelNameParts lists every short model name of one step that Forge does not know. No model has that id, so a
// product with it could never run.
func UnknownModelNameParts(node designmodels.SpecNode, nodePath string) []types.UnsupportedSpecPart {
	parts := AppendRefusal(nil, nodePath+"."+modelField, checkModelName(node, modelField, node.Model))
	settingsModel, _ := node.Settings[modelField].(string)
	return AppendRefusal(parts, nodePath+"."+settingsModelField, checkModelName(node, settingsModelField, settingsModel))
}

// checkModelName refuses a short model name Forge does not know.
func checkModelName(node designmodels.SpecNode, field string, modelName string) error {
	if _, err := shared.ModelIDOf(modelName); err != nil {
		return builderrors.NewErrCompileSpecUnsupported(node.ID, field, err.Error())
	}
	return nil
}
