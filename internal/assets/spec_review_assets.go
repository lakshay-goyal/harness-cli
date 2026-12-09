package assets

import _ "embed"

// SpecReviewRubric is the fixed rubric the spec reviewer receives (spec S32 section 4.4).
//
//go:embed rubrics/spec_review.md
var SpecReviewRubric string

// SpecReviewSchemaJSON is the strict JSON Schema the spec reviewer must answer with.
//
//go:embed schemas/spec_review.schema.json
var SpecReviewSchemaJSON []byte
