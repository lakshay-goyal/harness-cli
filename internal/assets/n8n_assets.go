package assets

import _ "embed"

// N8nNodeTypesJSON is the embedded catalog of n8n node types, versions and credential types Forge emits
// (see docs/features/002-forge-v1/specs/S57-n8n-target.md §4.3). To correct a value, edit the JSON and
// regenerate the goldens with -update.
//
//go:embed n8n/node_types.json
var N8nNodeTypesJSON []byte
