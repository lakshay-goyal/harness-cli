package assets

import _ "embed"

// LLMNodeRubricMarkdown is the fixed rubric the judge uses for every llm node eval sample (spec S40 §4.6).
// A node's own verify.rubric text is appended after it.
//
//go:embed rubrics/llm_node.md
var LLMNodeRubricMarkdown []byte

// EvalVerdictSchemaJSON is the strict JSON Schema of the judge's verdict on one llm node sample (spec S40 §4.6).
//
//go:embed schemas/eval_verdict.schema.json
var EvalVerdictSchemaJSON []byte

// EvalRunnerTemplate is src/eval_runner.ts of a generated project, which runs one node on one eval case
// (spec S40 §4.4). It holds no template tags, so the TypeScript target copies it unchanged.
//
//go:embed typescript/project/src/eval_runner.ts.tmpl
var EvalRunnerTemplate []byte
