package assets

import _ "embed"

// IntentSchemaJSON is the published JSON Schema 2020-12 of intent.yaml, for editors and tools.
// Forge itself checks the rules in Go (services.IntentService.CheckIntent).
//
//go:embed schemas/intent.schema.json
var IntentSchemaJSON []byte
