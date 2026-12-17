package assets

import _ "embed"

// QuoteSupportRubric is the fixed rubric the judge uses to decide whether a found quote supports its claim
// (spec S31 §4.7). It is sent to the judge byte for byte.
//
//go:embed rubrics/quote_support.md
var QuoteSupportRubric string

// QuoteSupportBatchRubric is the fixed rubric of a batch judge call for up to 10 facts (slice 13).
//
//go:embed rubrics/quote_support_batch.md
var QuoteSupportBatchRubric string

// QuoteSupportVerdictSchemaJSON is the strict JSON Schema of the quote-support verdict (spec S31 §4.7, Q09).
const QuoteSupportVerdictSchemaJSON = `{"type":"object","additionalProperties":false,"required":["verdict","reason"],` +
	`"properties":{"verdict":{"type":"string","enum":["supports","does_not_support","unclear"]},` +
	`"reason":{"type":"string","maxLength":500}}}`

// QuoteSupportBatchVerdictSchemaJSON is the strict JSON Schema of a batch verdict (slice 13).
const QuoteSupportBatchVerdictSchemaJSON = `{"type":"object","additionalProperties":false,"required":["verdicts"],` +
	`"properties":{"verdicts":{"type":"array","maxItems":10,"items":{"type":"object","additionalProperties":false,` +
	`"required":["id","verdict","reason"],"properties":{"id":{"type":"string","minLength":1,"maxLength":200},` +
	`"verdict":{"type":"string","enum":["supports","does_not_support","unclear"]},` +
	`"reason":{"type":"string","maxLength":500}}}}}}`
