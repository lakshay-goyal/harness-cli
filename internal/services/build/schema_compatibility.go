package build

import (
	"fmt"
	"sort"
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
)

// schemaCompatibilityAssertionText is the assertion name of every compatibility failure.
const schemaCompatibilityAssertionText = "schema compatibility"

// EdgeBinding is one consumer input bound to a producer's output.
type EdgeBinding struct {
	Input    string   `json:"input"`    // consumer input name
	Producer string   `json:"producer"` // producer node id
	Path     []string `json:"path"`     // fields after ".out"; empty = the whole output
}

// EdgeCompatibility is the static result for one edge.
type EdgeCompatibility struct {
	From     string
	To       string
	DataEdge bool          // at least one binding of To names From
	Bindings []EdgeBinding // To's bindings that name From, in input-name order
	Status   sharedmodels.CheckStatus
	Failures []sharedmodels.CheckFailure
}

// ParseOutputBinding splits "draft.out.text" into ("draft", ["text"]); ok is false for any other shape.
func ParseOutputBinding(binding string) (producer string, path []string, ok bool) {
	// The shape check is S05's design.BindingPattern, so L0, L2 and `spec validate` never disagree.
	if !design.BindingPattern.MatchString(binding) {
		return "", nil, false
	}
	parts := strings.Split(binding, ".")
	return parts[0], parts[2:], true
}

// NodeInputBindings returns every parseable binding of a node, in input-name order.
func NodeInputBindings(node designmodels.SpecNode) []EdgeBinding {
	inputNames := []string{}
	for inputName := range node.In {
		inputNames = append(inputNames, inputName)
	}
	sort.Strings(inputNames)

	bindings := []EdgeBinding{}
	for _, inputName := range inputNames {
		producer, path, ok := ParseOutputBinding(node.In[inputName])
		if ok {
			bindings = append(bindings, EdgeBinding{Input: inputName, Producer: producer, Path: path})
		}
	}
	return bindings
}

// CheckEdgeCompatibility runs the static checks of one edge: both nodes exist, the producer declares an
// output schema, and every binding of the consumer resolves to a typed field of that schema.
func CheckEdgeCompatibility(spec *designmodels.WorkflowSpec, from string, to string) EdgeCompatibility {
	result := EdgeCompatibility{From: from, To: to}

	// 1. Both ends must be nodes of the spec, and different nodes.
	if message := schemaEdgeEndsProblem(spec, from, to); message != "" {
		return schemaFailedCompatibility(result, message)
	}

	// 2. Collect the consumer's bindings that name the producer. None means a control edge.
	consumer := schemaFindNode(spec, to)
	result.Bindings = schemaBindingsFrom(*consumer, from)
	if len(result.Bindings) == 0 {
		result.Status = sharedmodels.CheckStatusSkipped
		return result
	}
	result.DataEdge = true

	// 3. The producer must declare an output schema that exists.
	producerSchema, message := schemaProducerOutputSchema(spec, from)
	if message != "" {
		return schemaFailedCompatibility(result, message)
	}

	// 4. Resolve every binding step by step and combine the statuses.
	statuses := []sharedmodels.CheckStatus{sharedmodels.CheckStatusPass}
	for _, binding := range result.Bindings {
		bindingStatus, bindingFailures := schemaCheckBinding(spec, producerSchema, to, binding)
		statuses = append(statuses, bindingStatus)
		result.Failures = append(result.Failures, bindingFailures...)
	}
	result.Status = shared.CombineCheckStatuses(statuses)
	return result
}

// schemaFailedCompatibility marks the edge as failed with one failure for the consumer.
func schemaFailedCompatibility(result EdgeCompatibility, message string) EdgeCompatibility {
	result.Status = sharedmodels.CheckStatusFail
	result.Failures = []sharedmodels.CheckFailure{schemaCompatibilityFailure(result.To, message)}
	return result
}

// schemaCompatibilityFailure builds one failure with the shared assertion name.
func schemaCompatibilityFailure(consumerID string, message string) sharedmodels.CheckFailure {
	return sharedmodels.CheckFailure{Assertion: schemaCompatibilityAssertionText, Message: message, NodeID: consumerID}
}

// schemaFindNode returns the node with that id, or nil.
func schemaFindNode(spec *designmodels.WorkflowSpec, nodeID string) *designmodels.SpecNode {
	for index := range spec.Nodes {
		if spec.Nodes[index].ID == nodeID {
			return &spec.Nodes[index]
		}
	}
	return nil
}

// schemaEdgeEndsProblem returns the problem with the two ends of an edge, or "" when they are fine.
func schemaEdgeEndsProblem(spec *designmodels.WorkflowSpec, from string, to string) string {
	for _, nodeID := range []string{from, to} {
		// Ids end up in a test file path, so an unsafe id is a failure before any file is written.
		if err := guardEdgeNodeIDIsSafe(nodeID); err != nil {
			return fmt.Sprintf("edge names node %q: %s", nodeID, err.Error())
		}
		if schemaFindNode(spec, nodeID) == nil {
			return fmt.Sprintf("edge names unknown node %q", nodeID)
		}
	}
	if from == to {
		return fmt.Sprintf("edge connects %q to itself", from)
	}
	return ""
}

// schemaBindingsFrom keeps the bindings of the consumer that name the producer.
func schemaBindingsFrom(consumer designmodels.SpecNode, producerID string) []EdgeBinding {
	bindings := []EdgeBinding{}
	for _, binding := range NodeInputBindings(consumer) {
		if binding.Producer == producerID {
			bindings = append(bindings, binding)
		}
	}
	return bindings
}

// schemaProducerOutputSchema returns the output schema of the producer, or a problem text.
func schemaProducerOutputSchema(spec *designmodels.WorkflowSpec, producerID string) (designmodels.JSONSchemaSubset, string) {
	producer := schemaFindNode(spec, producerID)
	if producer.Out.Schema == "" {
		return designmodels.JSONSchemaSubset{}, producerID + " declares no output schema"
	}
	schema, found := spec.Schemas[producer.Out.Schema]
	if !found {
		return designmodels.JSONSchemaSubset{}, fmt.Sprintf("schema %q of %s is not declared", producer.Out.Schema, producerID)
	}
	return schema, ""
}

// schemaCheckBinding resolves one binding. It returns fail with the first problem, or pass/warn with a warning
// for every optional field on the path.
func schemaCheckBinding(spec *designmodels.WorkflowSpec, producerSchema designmodels.JSONSchemaSubset, consumerID string, binding EdgeBinding) (sharedmodels.CheckStatus, []sharedmodels.CheckFailure) {
	producer := schemaFindNode(spec, binding.Producer)
	bindingText := strings.Join(append([]string{binding.Producer, "out"}, binding.Path...), ".")
	prefix := fmt.Sprintf("%s.%s binds %s: ", consumerID, binding.Input, bindingText)

	currentSchema := producerSchema
	warnings := []sharedmodels.CheckFailure{}
	for _, fieldName := range binding.Path {
		fieldSchema, fieldIsRequired, problem := schemaStepIntoField(currentSchema, producer.Out.Schema, fieldName)
		if problem != "" {
			return sharedmodels.CheckStatusFail, []sharedmodels.CheckFailure{schemaCompatibilityFailure(consumerID, prefix+problem)}
		}
		if !fieldIsRequired {
			optionalText := fmt.Sprintf("field %q is optional, so %s may receive no value", fieldName, consumerID)
			warnings = append(warnings, schemaCompatibilityFailure(consumerID, prefix+optionalText))
		}
		currentSchema = fieldSchema
	}
	if currentSchema.Type == "" {
		return sharedmodels.CheckStatusFail, []sharedmodels.CheckFailure{schemaCompatibilityFailure(consumerID, prefix+"the bound value has no type")}
	}
	if len(warnings) > 0 {
		return sharedmodels.CheckStatusWarn, warnings
	}
	return sharedmodels.CheckStatusPass, nil
}

// schemaStepIntoField moves one field deeper. It returns the field's schema, whether the parent requires it,
// and a problem text when the step is impossible.
func schemaStepIntoField(parentSchema designmodels.JSONSchemaSubset, rootSchemaName string, fieldName string) (designmodels.JSONSchemaSubset, bool, string) {
	if parentSchema.Type == "" {
		return designmodels.JSONSchemaSubset{}, false, "the bound value has no type"
	}
	if parentSchema.Type != shared.SchemaTypeObject {
		return designmodels.JSONSchemaSubset{}, false, fmt.Sprintf("%q is inside a value of type %s, not an object", fieldName, parentSchema.Type)
	}
	fieldSchema, found := parentSchema.Properties[fieldName]
	if !found {
		return designmodels.JSONSchemaSubset{}, false, fmt.Sprintf("field %q is not in schema %q", fieldName, rootSchemaName)
	}
	for _, requiredName := range parentSchema.Required {
		if requiredName == fieldName {
			return fieldSchema, true, ""
		}
	}
	return fieldSchema, false, ""
}
