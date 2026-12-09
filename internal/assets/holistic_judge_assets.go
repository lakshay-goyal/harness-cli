package assets

import _ "embed"

// HolisticJudgeRubric is the rubric the L4 holistic judge applies. Builders never see it (PRD §10.5).
//
//go:embed rubrics/holistic.md
var HolisticJudgeRubric string

// HolisticVerdictSchemaJSON is the strict JSON Schema of the holistic judge's answer.
//
//go:embed schemas/holistic_verdict.schema.json
var HolisticVerdictSchemaJSON []byte
