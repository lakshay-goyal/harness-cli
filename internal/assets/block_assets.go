package assets

import "embed"

// BlockFiles holds each block's block.json, node.ts, python.py and cases.json under blocks/<block>/.
// block.json is the only file written into model prompts; the others are compiled or run only by tests, except
// code.custom/n8n_wrapper.js, which the n8n writer puts around a code.custom source (N8nCodeCustomWrapperJS).
//
//go:embed all:blocks
var BlockFiles embed.FS

// N8nCodeCustomWrapperJS wraps a code.custom source for an n8n Code node: the source replaces
// N8nCodeCustomSourceMarker. Its behaviour is tested by internal/assets/typescript/tests/n8n_code_custom_wrapper.test.ts.
//
//go:embed blocks/code.custom/n8n_wrapper.js
var N8nCodeCustomWrapperJS string

// N8nCodeCustomSourceMarker is the line in N8nCodeCustomWrapperJS that the code.custom source replaces.
const N8nCodeCustomSourceMarker = "/*__FORGE_SOURCE__*/"
