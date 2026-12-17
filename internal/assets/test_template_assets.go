package assets

import "embed"

// NodeTestTemplateDirectory is the root of the node test templates inside NodeTestTemplateFiles.
// It holds kinds/<kind>/ (one test template per node kind), workflow_trigger/ and support/ (verbatim helpers).
const NodeTestTemplateDirectory = "typescript/tests/nodes"

// NodeTestTemplateFiles holds the templates and support modules of the generated L1 node tests (spec S39).
// The all: prefix keeps workflow_trigger/tests/nodes/_trigger.test.ts.tmpl, whose name starts with an underscore.
//
//go:embed all:typescript/tests/nodes
var NodeTestTemplateFiles embed.FS

// ValueRulesAssetPath is the one shared JSON file of date, date-time, uri and email value rules.
const ValueRulesAssetPath = "typescript/tests/nodes/support/tests/nodes/support/value_rules.json"

// ValueRulesJSON is the shared value_rules.json the TypeScript and Python test helpers both read.
//
//go:embed typescript/tests/nodes/support/tests/nodes/support/value_rules.json
var ValueRulesJSON []byte
