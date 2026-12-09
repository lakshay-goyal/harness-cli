package assets

import _ "embed"

// QuoteSupportRubric is the fixed rubric the judge uses to decide whether a found quote supports its claim
// (spec S31 §4.7). It is sent to the judge byte for byte.
//
//go:embed rubrics/quote_support.md
var QuoteSupportRubric string

// QuoteSupportVerdictSchemaJSON is the strict JSON Schema of the quote-support verdict (spec S31 §4.7, Q09).
const QuoteSupportVerdictSchemaJSON = `{"type":"object","additionalProperties":false,"required":["verdict","reason"],` +
	`"properties":{"verdict":{"type":"string","enum":["supports","does_not_support","unclear"]},` +
	`"reason":{"type":"string","maxLength":500}}}`
