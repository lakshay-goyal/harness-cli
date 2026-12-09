package assets

import _ "embed"

// NodeBodySchemaJSON is the strict output schema of a builder run (S46). It uses only keywords strict structured
// outputs accept; Forge checks lengths and the node id in Go (ParseNodeBodyOutput).
//
//go:embed schemas/node_body.schema.json
var NodeBodySchemaJSON []byte
