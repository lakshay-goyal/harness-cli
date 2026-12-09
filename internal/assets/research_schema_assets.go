package assets

import _ "embed"

// FacetClaimsSchemaJSON is the JSON Schema draft-07 every research facet's structured output must match.
// The research facet service sends it to the agent core and re-checks every rule in Go.
//
//go:embed schemas/facet_claims.schema.json
var FacetClaimsSchemaJSON []byte
