package assets

import _ "embed"

// ReferenceAndGapsSchemaJSON is the strict output schema of the gap analysis call.
//
//go:embed schemas/reference_and_gaps.schema.json
var ReferenceAndGapsSchemaJSON []byte
