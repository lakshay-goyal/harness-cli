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
		settings := []string{}
		defaults := map[string]any{}
		if properties, ok := definition.Settings["properties"].(map[string]any); ok {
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
		}
		defaultsJSON := ""
		if len(defaults) > 0 {
			if data, marshalErr := json.Marshal(defaults); marshalErr == nil {
				defaultsJSON = string(data)
			}
		}
		blocks = append(blocks, researchmodels.LookupBlock{Name: name, Says: definition.Says,
			Settings: settings, Defaults: defaultsJSON})
	}
	return blocks
}
