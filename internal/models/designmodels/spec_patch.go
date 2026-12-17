package designmodels

import (
	"bytes"
	"encoding/json"
)

// The supported patch operations of a small design repair (S05 step 5).
const (
	PatchOpSet        = "set"
	PatchOpRemove     = "remove"
	PatchOpAddNode    = "add_node"
	PatchOpRemoveNode = "remove_node"
	PatchOpAddEdge    = "add_edge"
	PatchOpRemoveEdge = "remove_edge"
)

// SpecPatch is a small repair to a saved workflow spec: a list of operations applied all or none.
type SpecPatch struct {
	Changes []PatchChange `json:"changes"`
}

// SpecPatchChange is an alias for PatchChange.
type SpecPatchChange = PatchChange

// PatchChange is one operation of a SpecPatch. Which fields are used depends on Op:
// set uses Node, Field and Value; remove uses Node and Field; add_node uses Value (or node as an object in JSON);
// remove_node uses Node; add_edge and remove_edge use From and To.
type PatchChange struct {
	Op    string `json:"op"`
	Node  string `json:"node,omitempty"`
	Field string `json:"field,omitempty"`
	Value any    `json:"value,omitempty"`
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
}

// UnmarshalJSON accepts {"node":"draft"} and {"node":{"id":"draft",...}} for add_node.
func (change *PatchChange) UnmarshalJSON(data []byte) error {
	var raw struct {
		Op    string          `json:"op"`
		Node  json.RawMessage `json:"node"`
		Field string          `json:"field"`
		Value any             `json:"value"`
		From  string          `json:"from"`
		To    string          `json:"to"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&raw); err != nil {
		return err
	}
	change.Op = raw.Op
	change.Field = raw.Field
	change.Value = raw.Value
	change.From = raw.From
	change.To = raw.To
	change.Node = ""
	if len(raw.Node) == 0 {
		return nil
	}
	var text string
	if json.Unmarshal(raw.Node, &text) == nil {
		change.Node = text
		return nil
	}
	var object map[string]any
	if json.Unmarshal(raw.Node, &object) == nil {
		if id, hasID := object["id"].(string); hasID {
			change.Node = id
		}
		if change.Value == nil {
			change.Value = object
		}
	}
	return nil
}

// MarshalJSON writes the change with node as its id string.
func (change PatchChange) MarshalJSON() ([]byte, error) {
	fields := map[string]any{"op": change.Op}
	if change.Node != "" {
		fields["node"] = change.Node
	}
	if change.Field != "" {
		fields["field"] = change.Field
	}
	if change.Value != nil {
		fields["value"] = change.Value
	}
	if change.From != "" {
		fields["from"] = change.From
	}
	if change.To != "" {
		fields["to"] = change.To
	}
	return json.Marshal(fields)
}
