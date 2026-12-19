package assets

import _ "embed"

// FacetClaimsSchemaJSON is the JSON Schema draft-07 every research facet's structured output must match.
//
//go:embed schemas/facet_claims.schema.json
var FacetClaimsSchemaJSON []byte

// ResearchAnswerSchemaJSON is the JSON Schema draft-07 one focused research answer must match (S10 step 5).
//
//go:embed schemas/research_answer.schema.json
var ResearchAnswerSchemaJSON []byte

// ResearchQuestionsSchemaJSON is the JSON Schema draft-07 the one small open-question call must match (S04 step 2).
//
//go:embed schemas/research_questions.schema.json
var ResearchQuestionsSchemaJSON []byte
