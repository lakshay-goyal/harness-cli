package assets

import _ "embed"

// FrameworkVersionsJSON is the one list of the framework versions Forge builds for, with the Python or Node range each
// one needs (feature 012, ADR 0010). mcp stays below 2, because CrewAI refuses it and the exported runtime reads the
// result names of mcp 1.
//
//go:embed frameworks/versions.json
var FrameworkVersionsJSON []byte
