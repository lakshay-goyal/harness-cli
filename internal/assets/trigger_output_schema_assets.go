package assets

import _ "embed"

// TriggerOutputSchemaJSON is the published JSON Schema of the five fields every trigger gives.
//
//go:embed schemas/trigger_output.schema.json
var TriggerOutputSchemaJSON []byte

// SpecPatchSchemaJSON is the draft-07 output schema for a small design repair patch.
//
//go:embed schemas/spec_patch.schema.json
var SpecPatchSchemaJSON []byte
