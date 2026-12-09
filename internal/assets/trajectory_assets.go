package assets

import _ "embed"

// SubgoalAttributionRubricMarkdown is the fixed rubric the judge uses to map each agent step to a subgoal (spec S41 §4.3).
//
//go:embed rubrics/subgoal_attribution.md
var SubgoalAttributionRubricMarkdown []byte

// TrajectoryVerdictSchemaJSON is the strict JSON Schema of the subgoal attribution verdict (spec S41 §4.3).
//
//go:embed schemas/trajectory_verdict.schema.json
var TrajectoryVerdictSchemaJSON []byte
