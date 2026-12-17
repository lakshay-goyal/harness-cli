package build

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"harness_cli/internal/models/designmodels"
)

// NodeSpecHash hashes only the part of the design a node body and its tests depend on: the node itself and the
// output schema it uses (plus the trigger for a trigger node). After a repair of one step, the other steps keep
// the same hash and their code is reused.
func NodeSpecHash(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) string {
	payload := struct {
		Node    designmodels.SpecNode          `json:"node"`
		Schema  *designmodels.JSONSchemaSubset `json:"schema,omitempty"`
		Trigger *designmodels.SpecTrigger      `json:"trigger,omitempty"`
	}{Node: node}
	if spec != nil {
		if schema, found := spec.Schemas[node.Out.Schema]; found && node.Out.Schema != "" {
			payload.Schema = &schema
		}
		if node.Kind == designmodels.NodeKindTrigger || node.Block == "trigger.schedule" || node.Block == "trigger.webhook" {
			trigger := spec.Trigger
			payload.Trigger = &trigger
		}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		data = []byte(node.ID)
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}
