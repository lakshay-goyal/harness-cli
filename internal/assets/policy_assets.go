package assets

import _ "embed"

// UsePolicyRulesJSON is the use-policy rule file: refusal categories with their phrase rules and
// permitted alternatives, and the regulated domains (spec S24 §4.3).
//
//go:embed policy/use_policy.json
var UsePolicyRulesJSON []byte

// UsePolicyVerdictSchemaJSON is the strict JSON Schema the use-policy classifier must answer with (spec S24 §4.5).
//
//go:embed policy/use_policy_verdict.schema.json
var UsePolicyVerdictSchemaJSON []byte
