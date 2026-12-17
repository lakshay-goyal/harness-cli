package assets

import "embed"

// BlockFiles holds each block's block.json, node.ts, python.py and cases.json under blocks/<block>/.
// block.json is the only file written into model prompts; the others are compiled or run only by tests.
//
//go:embed all:blocks
var BlockFiles embed.FS
