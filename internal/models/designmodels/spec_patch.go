package designmodels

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
