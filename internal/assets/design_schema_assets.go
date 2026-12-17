package assets

import _ "embed"

// VariantProposalSchemaJSON is the draft-07 output schema the architect fills in for one design variant.
// Forge still checks every proposal strictly in Go (S38 D04), so this schema only guides the agent.
//
//go:embed schemas/variant_proposal.schema.json
var VariantProposalSchemaJSON []byte

// DesignBlocksSchemaJSON is the strict JSON Schema of the first design call: chosen blocks in order, no schemas.
//
//go:embed schemas/design_blocks.schema.json
var DesignBlocksSchemaJSON []byte
