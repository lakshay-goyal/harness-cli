package assets

import _ "embed"

// WorkflowSpecSchemaJSON is the published JSON Schema (2020-12) of spec.yaml, for editors and tools.
// The Go rules in services/design/spec_service_guards.go stay the source of truth (S05 D14).
//
//go:embed schemas/workflow-spec.schema.json
var WorkflowSpecSchemaJSON []byte
