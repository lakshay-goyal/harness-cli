package assets

import _ "embed"

// IntentSlotsYAML is the base intake checklist and vague-term dictionary (decoded by services.LoadIntentSlotCatalog).
// The file is written in JSON syntax, which is valid YAML 1.2.
//
//go:embed intent_slots.yaml
var IntentSlotsYAML []byte
