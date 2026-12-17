package assets

import _ "embed"

// IntakeQuestionsSchemaJSON is the draft-07 JSON Schema of the interviewer's question proposal (spec S29 §4.9).
//
//go:embed schemas/intake_questions.schema.json
var IntakeQuestionsSchemaJSON []byte

// CriterionRewriteSchemaJSON is the draft-07 JSON Schema of drafted or rewritten success criteria (spec S29 §4.9).
//
//go:embed schemas/criterion_rewrite.schema.json
var CriterionRewriteSchemaJSON []byte

// CriterionQuotesSchemaJSON is the draft-07 JSON Schema of the first criteria call, which lists what the user asked
// for with exact quotes.
//
//go:embed schemas/criterion_quotes.schema.json
var CriterionQuotesSchemaJSON []byte
