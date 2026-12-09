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
