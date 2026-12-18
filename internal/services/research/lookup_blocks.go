package research

import (
	"encoding/json"
	"sort"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/researchmodels"
)

// LookupBlocksFromCatalogue turns the embedded tested blocks into Go facts for lookup place 1. Defaults holds
// only real schema defaults, never block example settings; a block without schema defaults has none (S04 step 2).
func LookupBlocksFromCatalogue() []researchmodels.LookupBlock {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		return nil
	}
	blocks := []researchmodels.LookupBlock{}
	for _, name := range catalogue.Names() {
		definition, found := catalogue.Definition(name)
		if !found {
			continue
		}
		blocks = append(blocks, lookupBlockFromDefinition(name, definition))
	}
	return blocks
}

// lookupBlockFromDefinition builds one lookup block fact from a block definition.
func lookupBlockFromDefinition(name string, definition definitions.BlockDefinition) researchmodels.LookupBlock {
	settings, defaultsJSON := lookupBlockSettings(definition)
	return researchmodels.LookupBlock{Name: name, Says: definition.Says,
		Settings: settings, Defaults: defaultsJSON}
}

// lookupBlockSettings lists the block's setting names and encodes its real schema defaults.
func lookupBlockSettings(definition definitions.BlockDefinition) ([]string, string) {
	properties, ok := definition.Settings["properties"].(map[string]any)
	if !ok {
		return []string{}, ""
	}
	settings := []string{}
	defaults := map[string]any{}
	for key, rawProperty := range properties {
		settings = append(settings, key)
		property, isMap := rawProperty.(map[string]any)
		if !isMap {
			continue
		}
		if defaultValue, hasDefault := property["default"]; hasDefault && defaultValue != nil {
			defaults[key] = defaultValue
		}
	}
	sort.Strings(settings)
	defaultsJSON := ""
	if len(defaults) > 0 {
		if data, marshalErr := json.Marshal(defaults); marshalErr == nil {
			defaultsJSON = string(data)
		}
	}
	return settings, defaultsJSON
}
