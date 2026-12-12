package assets

import _ "embed"

// NodeBodySchemaJSON is the strict output schema of a builder run (S46). It uses only keywords strict structured
// outputs accept; Forge checks lengths and the node id in Go (ParseNodeBodyOutput).
//
//go:embed schemas/node_body.schema.json
var NodeBodySchemaJSON []byte

// PythonBodySchemaJSON is the strict output schema of a builder run that ports one verified TypeScript body to
// Python for a python, crewai or langgraph export (D1671). Forge checks lengths and the node id in Go.
//
//go:embed schemas/python_body.schema.json
var PythonBodySchemaJSON []byte
