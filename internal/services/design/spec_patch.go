package design

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
)

// The field names an error lists when a patch uses a wrong one: of one change, and of one node.
const (
	PatchChangeFields = "op, node, field, value, from, to"
	SpecNodeFields    = "id, kind, block, settings, role, goal, backstory, uses, effects, model, prompt, in, out, rules, on_fail, human, " +
		"idempotency_key, replay, retry, rate_limit, timeout, tools, step_cap, data_egress, covers, verify"
)

// rawSpecPatch is the JSON shape of a patch before its changes are turned into plain models.
type rawSpecPatch struct {
	Changes []json.RawMessage `json:"changes"`
}

// ParseSpecPatch decodes a patch JSON object with a non-empty changes list.
func ParseSpecPatch(data []byte) (designmodels.SpecPatch, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var raw rawSpecPatch
	if err := decoder.Decode(&raw); err != nil {
		return designmodels.SpecPatch{}, designerrors.NewErrSpecPatchInvalid("the patch is not valid JSON: " + err.Error())
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return designmodels.SpecPatch{}, designerrors.NewErrSpecPatchInvalid("the patch is not valid JSON: text after the patch object")
		}
		return designmodels.SpecPatch{}, designerrors.NewErrSpecPatchInvalid("the patch is not valid JSON: " + err.Error())
	}
	if len(raw.Changes) == 0 {
		return designmodels.SpecPatch{}, designerrors.NewErrSpecPatchInvalid("changes must have at least one operation")
	}
	patch := designmodels.SpecPatch{Changes: make([]designmodels.PatchChange, 0, len(raw.Changes))}
	for _, rawChange := range raw.Changes {
		change, err := decodePatchChange(rawChange)
		if err != nil {
			return designmodels.SpecPatch{}, designerrors.NewErrSpecPatchInvalid("the patch is not valid JSON: " + err.Error() + "; a change has only these fields: " + PatchChangeFields)
		}
		patch.Changes = append(patch.Changes, change)
	}
	return patch, nil
}

// decodePatchChange decodes one change strictly, accepting node as an id string or as a node object for add_node.
func decodePatchChange(data []byte) (designmodels.PatchChange, error) {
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
		return designmodels.PatchChange{}, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return designmodels.PatchChange{}, designerrors.NewErrSpecPatchInvalid("text after the change object")
		}
		return designmodels.PatchChange{}, err
	}
	change := designmodels.PatchChange{Op: raw.Op, Field: raw.Field, Value: raw.Value, From: raw.From, To: raw.To}
	if len(raw.Node) == 0 {
		return change, nil
	}
	var text string
	if json.Unmarshal(raw.Node, &text) == nil {
		change.Node = text
		return change, nil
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
	return change, nil
}

// ApplySpecPatch applies every operation to a deep copy of spec, all or none. On an error the original spec is
// unchanged and nil is returned.
func ApplySpecPatch(spec *designmodels.WorkflowSpec, patch designmodels.SpecPatch) (*designmodels.WorkflowSpec, error) {
	if spec == nil {
		return nil, designerrors.NewErrSpecPatchInvalid("there is no spec to patch")
	}
	if len(patch.Changes) == 0 {
		return nil, designerrors.NewErrSpecPatchInvalid("changes must have at least one operation")
	}
	copied := cloneWorkflowSpec(spec)
	for index, change := range patch.Changes {
		if err := applyPatchChange(copied, change); err != nil {
			var typed *designerrors.ErrSpecPatchInvalid
			if errors.As(err, &typed) {
				return nil, designerrors.NewErrSpecPatchInvalid(fmt.Sprintf("changes[%d]: %s", index, typed.Reason))
			}
			return nil, designerrors.NewErrSpecPatchInvalid(fmt.Sprintf("changes[%d]: %v", index, err))
		}
	}
	return copied, nil
}

// applyPatchChange applies one operation to the copied spec.
func applyPatchChange(spec *designmodels.WorkflowSpec, change designmodels.PatchChange) error {
	switch change.Op {
	case designmodels.PatchOpSet:
		return applySetOrRemove(spec, change, false)
	case designmodels.PatchOpRemove:
		return applySetOrRemove(spec, change, true)
	case designmodels.PatchOpAddNode:
		return applyAddNode(spec, change)
	case designmodels.PatchOpRemoveNode:
		return applyRemoveNode(spec, change)
	case designmodels.PatchOpAddEdge:
		return applyAddEdge(spec, change)
	case designmodels.PatchOpRemoveEdge:
		return applyRemoveEdge(spec, change)
	}
	return designerrors.NewErrSpecPatchInvalid(fmt.Sprintf("unknown patch operation %q", change.Op))
}

// applySetOrRemove sets or removes one dot-separated field path of a node.
func applySetOrRemove(spec *designmodels.WorkflowSpec, change designmodels.PatchChange, remove bool) error {
	nodeIndex := findSpecNodeIndex(spec, change.Node)
	if nodeIndex < 0 {
		return designerrors.NewErrSpecPatchInvalid(fmt.Sprintf("node %q does not exist", change.Node))
	}
	if strings.TrimSpace(change.Field) == "" {
		return designerrors.NewErrSpecPatchInvalid("field is required")
	}
	fieldPath := strings.Split(change.Field, ".")
	if remove {
		return removeNodeField(spec, nodeIndex, fieldPath)
	}
	if change.Value == nil {
		return designerrors.NewErrSpecPatchInvalid("value is required for set")
	}
	return setNodeField(spec, nodeIndex, fieldPath, change.Value)
}

// nodeAsMap encodes a node into its JSON field map.
func nodeAsMap(node designmodels.SpecNode) (map[string]any, error) {
	data, err := json.Marshal(node)
	if err != nil {
		return nil, designerrors.NewErrSpecPatchInvalid("node cannot be encoded: " + err.Error())
	}
	fields := map[string]any{}
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, designerrors.NewErrSpecPatchInvalid("node cannot be decoded: " + err.Error())
	}
	return fields, nil
}

// nodeFromMap decodes a JSON field map back into a node strictly, so unknown fields are refused.
func nodeFromMap(fields map[string]any) (designmodels.SpecNode, error) {
	data, err := json.Marshal(fields)
	if err != nil {
		return designmodels.SpecNode{}, designerrors.NewErrSpecPatchInvalid("node cannot be encoded: " + err.Error())
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var node designmodels.SpecNode
	if err := decoder.Decode(&node); err != nil {
		return designmodels.SpecNode{}, designerrors.NewErrSpecPatchInvalid("field is not a node field: " + err.Error() + "; a node has these fields: " + SpecNodeFields)
	}
	return node, nil
}

// setNodeField sets a nested node field from a map.
func setNodeField(spec *designmodels.WorkflowSpec, nodeIndex int, fieldPath []string, value any) error {
	fields, err := nodeAsMap(spec.Nodes[nodeIndex])
	if err != nil {
		return err
	}
	current := fields
	for _, segment := range fieldPath[:len(fieldPath)-1] {
		child, found := current[segment]
		if !found {
			next := map[string]any{}
			current[segment] = next
			current = next
			continue
		}
		childMap, isMap := child.(map[string]any)
		if !isMap {
			return designerrors.NewErrSpecPatchInvalid(fmt.Sprintf("%s is not an object field", segment))
		}
		current = childMap
	}
	current[fieldPath[len(fieldPath)-1]] = value
	node, err := nodeFromMap(fields)
	if err != nil {
		return err
	}
	spec.Nodes[nodeIndex] = node
	return nil
}

// removeNodeField removes a nested node field from a map.
func removeNodeField(spec *designmodels.WorkflowSpec, nodeIndex int, fieldPath []string) error {
	fields, err := nodeAsMap(spec.Nodes[nodeIndex])
	if err != nil {
		return err
	}
	current := fields
	for _, segment := range fieldPath[:len(fieldPath)-1] {
		child, found := current[segment]
		if !found {
			return designerrors.NewErrSpecPatchInvalid(fmt.Sprintf("field %s does not exist", strings.Join(fieldPath, ".")))
		}
		childMap, isMap := child.(map[string]any)
		if !isMap {
			return designerrors.NewErrSpecPatchInvalid(fmt.Sprintf("field %s is not an object", strings.Join(fieldPath, ".")))
		}
		current = childMap
	}
	if _, found := current[fieldPath[len(fieldPath)-1]]; !found {
		return designerrors.NewErrSpecPatchInvalid(fmt.Sprintf("field %s does not exist", strings.Join(fieldPath, ".")))
	}
	delete(current, fieldPath[len(fieldPath)-1])
	node, err := nodeFromMap(fields)
	if err != nil {
		return err
	}
	spec.Nodes[nodeIndex] = node
	return nil
}

// applyAddNode adds one node object from value or node.
func applyAddNode(spec *designmodels.WorkflowSpec, change designmodels.PatchChange) error {
	if change.Value == nil {
		return designerrors.NewErrSpecPatchInvalid("add_node needs a node object in value or node")
	}
	nodeData, err := json.Marshal(change.Value)
	if err != nil {
		return designerrors.NewErrSpecPatchInvalid("node value cannot be encoded: " + err.Error())
	}
	decoder := json.NewDecoder(bytes.NewReader(nodeData))
	decoder.DisallowUnknownFields()
	var node designmodels.SpecNode
	if err := decoder.Decode(&node); err != nil {
		return designerrors.NewErrSpecPatchInvalid("add_node is not a node object: " + err.Error() + "; a node has these fields: " + SpecNodeFields)
	}
	if strings.TrimSpace(node.ID) == "" {
		return designerrors.NewErrSpecPatchInvalid("add_node needs a node id")
	}
	if findSpecNodeIndex(spec, node.ID) >= 0 {
		return designerrors.NewErrSpecPatchInvalid(fmt.Sprintf("node %q already exists", node.ID))
	}
	spec.Nodes = append(spec.Nodes, node)
	return nil
}

// applyRemoveNode removes a node and every edge that touches it.
func applyRemoveNode(spec *designmodels.WorkflowSpec, change designmodels.PatchChange) error {
	nodeIndex := findSpecNodeIndex(spec, change.Node)
	if nodeIndex < 0 {
		return designerrors.NewErrSpecPatchInvalid(fmt.Sprintf("node %q does not exist", change.Node))
	}
	removedID := spec.Nodes[nodeIndex].ID
	spec.Nodes = append(spec.Nodes[:nodeIndex], spec.Nodes[nodeIndex+1:]...)
	keptEdges := [][2]string{}
	for _, edge := range spec.Edges {
		if edge[0] == removedID || edge[1] == removedID {
			continue
		}
		keptEdges = append(keptEdges, edge)
	}
	spec.Edges = keptEdges
	return nil
}

// applyAddEdge adds an edge from one node to another.
func applyAddEdge(spec *designmodels.WorkflowSpec, change designmodels.PatchChange) error {
	if strings.TrimSpace(change.From) == "" || strings.TrimSpace(change.To) == "" {
		return designerrors.NewErrSpecPatchInvalid("add_edge needs from and to")
	}
	if findSpecNodeIndex(spec, change.From) < 0 {
		return designerrors.NewErrSpecPatchInvalid(fmt.Sprintf("add_edge names unknown node %q", change.From))
	}
	if findSpecNodeIndex(spec, change.To) < 0 {
		return designerrors.NewErrSpecPatchInvalid(fmt.Sprintf("add_edge names unknown node %q", change.To))
	}
	for _, edge := range spec.Edges {
		if edge[0] == change.From && edge[1] == change.To {
			return designerrors.NewErrSpecPatchInvalid(fmt.Sprintf("edge %s -> %s already exists", change.From, change.To))
		}
	}
	spec.Edges = append(spec.Edges, [2]string{change.From, change.To})
	return nil
}

// applyRemoveEdge removes the first matching edge.
func applyRemoveEdge(spec *designmodels.WorkflowSpec, change designmodels.PatchChange) error {
	if strings.TrimSpace(change.From) == "" || strings.TrimSpace(change.To) == "" {
		return designerrors.NewErrSpecPatchInvalid("remove_edge needs from and to")
	}
	for index, edge := range spec.Edges {
		if edge[0] == change.From && edge[1] == change.To {
			spec.Edges = append(spec.Edges[:index], spec.Edges[index+1:]...)
			return nil
		}
	}
	return designerrors.NewErrSpecPatchInvalid(fmt.Sprintf("edge %s -> %s does not exist", change.From, change.To))
}

// findSpecNodeIndex returns the first node index with this id, or -1.
func findSpecNodeIndex(spec *designmodels.WorkflowSpec, nodeID string) int {
	for index, node := range spec.Nodes {
		if node.ID == nodeID {
			return index
		}
	}
	return -1
}

// cloneWorkflowSpec returns a deep copy of the spec, so a patch never changes its input.
func cloneWorkflowSpec(spec *designmodels.WorkflowSpec) *designmodels.WorkflowSpec {
	if spec == nil {
		return nil
	}
	copied := *spec
	if spec.Target != nil {
		target := *spec.Target
		copied.Target = &target
	}
	if spec.Schemas != nil {
		copied.Schemas = make(map[string]designmodels.JSONSchemaSubset, len(spec.Schemas))
		for name, schema := range spec.Schemas {
			copied.Schemas[name] = cloneSchema(schema)
		}
	}
	if spec.Secrets != nil {
		copied.Secrets = append([]string{}, spec.Secrets...)
	}
	if spec.Edges != nil {
		copied.Edges = append([][2]string{}, spec.Edges...)
	}
	copied.Nodes = make([]designmodels.SpecNode, len(spec.Nodes))
	for index, node := range spec.Nodes {
		copied.Nodes[index] = cloneNode(node)
	}
	if spec.OnError != nil {
		policy := *spec.OnError
		copied.OnError = &policy
	}
	return &copied
}

// cloneNode deep copies the maps and slices of one node.
func cloneNode(node designmodels.SpecNode) designmodels.SpecNode {
	copied := node
	if node.Settings != nil {
		copied.Settings = cloneAnyMap(node.Settings)
	}
	copied.In = cloneStringMap(node.In)
	copied.Rules = cloneStringSlice(node.Rules)
	copied.Human = cloneHumanGate(node.Human)
	copied.Retry = cloneRetryPolicy(node.Retry)
	copied.Tools = cloneStringSlice(node.Tools)
	copied.DataEgress = cloneStringSlice(node.DataEgress)
	copied.Covers = cloneStringSlice(node.Covers)
	copied.Verify = cloneVerify(node.Verify)
	return copied
}

// cloneStringMap copies a string map, keeping nil as nil.
func cloneStringMap(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	copied := make(map[string]string, len(values))
	for key, value := range values {
		copied[key] = value
	}
	return copied
}

// cloneStringSlice copies a string slice, keeping nil as nil.
func cloneStringSlice(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string{}, values...)
}

// cloneHumanGate copies a human gate and its shows list.
func cloneHumanGate(human *designmodels.HumanGate) *designmodels.HumanGate {
	if human == nil {
		return nil
	}
	copied := *human
	copied.Shows = cloneStringSlice(human.Shows)
	return &copied
}

// cloneRetryPolicy copies a retry policy and its on list.
func cloneRetryPolicy(retry *designmodels.RetryPolicy) *designmodels.RetryPolicy {
	if retry == nil {
		return nil
	}
	copied := *retry
	copied.On = cloneStringSlice(retry.On)
	return &copied
}

// cloneVerify deep copies one verify block.
func cloneVerify(verify designmodels.NodeVerify) designmodels.NodeVerify {
	copied := verify
	if verify.Fixtures != nil {
		copied.Fixtures = append([]string{}, verify.Fixtures...)
	}
	if verify.Assert != nil {
		copied.Assert = append([]string{}, verify.Assert...)
	}
	if verify.Thresholds != nil {
		copied.Thresholds = make(map[string]float64, len(verify.Thresholds))
		for key, value := range verify.Thresholds {
			copied.Thresholds[key] = value
		}
	}
	if verify.ContractTests != nil {
		copied.ContractTests = append([]string{}, verify.ContractTests...)
	}
	if verify.Mutants != nil {
		copied.Mutants = append([]string{}, verify.Mutants...)
	}
	return copied
}

// cloneSchema deep copies one JSON schema subset.
func cloneSchema(schema designmodels.JSONSchemaSubset) designmodels.JSONSchemaSubset {
	copied := schema
	if schema.Properties != nil {
		copied.Properties = make(map[string]designmodels.JSONSchemaSubset, len(schema.Properties))
		for name, child := range schema.Properties {
			copied.Properties[name] = cloneSchema(child)
		}
	}
	if schema.Required != nil {
		copied.Required = append([]string{}, schema.Required...)
	}
	if schema.Items != nil {
		item := cloneSchema(*schema.Items)
		copied.Items = &item
	}
	if schema.Enum != nil {
		copied.Enum = append([]string{}, schema.Enum...)
	}
	if schema.MinLength != nil {
		value := *schema.MinLength
		copied.MinLength = &value
	}
	if schema.MaxLength != nil {
		value := *schema.MaxLength
		copied.MaxLength = &value
	}
	return copied
}

// cloneAnyMap deep copies a settings map.
func cloneAnyMap(source map[string]any) map[string]any {
	copied := make(map[string]any, len(source))
	for key, value := range source {
		copied[key] = cloneAnyValue(value)
	}
	return copied
}

// cloneAnyValue deep copies a value inside settings.
func cloneAnyValue(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		return cloneAnyMap(typed)
	case []any:
		copied := make([]any, len(typed))
		for index, item := range typed {
			copied[index] = cloneAnyValue(item)
		}
		return copied
	case []string:
		return append([]string{}, typed...)
	}
	return value
}

// ApplyPatch is an alias for ApplySpecPatch.
func ApplyPatch(spec *designmodels.WorkflowSpec, patch designmodels.SpecPatch) (*designmodels.WorkflowSpec, error) {
	return ApplySpecPatch(spec, patch)
}

// ParsePatch is an alias for ParseSpecPatch.
func ParsePatch(data []byte) (designmodels.SpecPatch, error) {
	return ParseSpecPatch(data)
}
