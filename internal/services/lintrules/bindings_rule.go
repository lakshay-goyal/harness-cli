package lintrules

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// BindingsRuleID is the id of the rule that checks every node input binding.
const BindingsRuleID = "L0-02"

// bindingsRuleTitle is the short name of L0-02.
const bindingsRuleTitle = "inputs-bound-and-types-match"

// InputBindingPatternText is the shape of a binding: "<node>.out" or "<node>.out.<field>…".
// It is the same pattern as S05's rule W21 (BindingPattern in internal/services/design/spec_service_guards.go),
// copied because lintrules cannot import services. A test in package design (spec_lint_service_test.go) checks the two stay equal.
const InputBindingPatternText = `^[a-z][a-z0-9_]*\.out(?:\.[A-Za-z_][A-Za-z0-9_]*)+(?:\?)?$|^[a-z][a-z0-9_]*\.out$`

// inputBindingPattern is InputBindingPatternText, compiled once.
var inputBindingPattern = regexp.MustCompile(InputBindingPatternText)

// Schema types the field walk treats specially.
const (
	schemaTypeObject = "object"
	schemaTypeArray  = "array"
)

// bindingsRule is L0-02: every node input is bound to the output of an upstream node,
// and the bound field exists, has a type, and is required by the producer's schema (PRD §10.1).
type bindingsRule struct{}

// NewBindingsRule builds the L0-02 rule.
func NewBindingsRule() types.Rule {
	return bindingsRule{}
}

// ID returns "L0-02".
func (rule bindingsRule) ID() string { return BindingsRuleID }

// Title returns "inputs-bound-and-types-match".
func (rule bindingsRule) Title() string { return bindingsRuleTitle }

// Check looks at every input of every node, in node order and then input-name order,
// and gives each binding at most one finding: its first problem, or a warning.
func (rule bindingsRule) Check(input types.LintInput) []designmodels.LintFinding {
	spec := input.Spec
	if spec == nil {
		return nil
	}
	graph := buildSpecGraph(spec)

	var findings []designmodels.LintFinding
	for index, node := range spec.Nodes {
		if !graph.isFirstNodeWithID(index, node.ID) {
			continue
		}
		for _, inputName := range sortedBindingInputNames(node.In) {
			severity, message := checkBinding(spec, graph, node.ID, inputName, node.In[inputName])
			if message == "" {
				continue
			}
			// The input name is spec text too, so it is shown through DisplayName in the path as well (R19).
			path := fmt.Sprintf("%s.in.%s", nodePath(index), DisplayName(inputName))
			findings = append(findings, newLintFinding(BindingsRuleID, severity, node.ID, path, message))
		}
	}
	return findings
}

// sortedBindingInputNames returns the input names in byte order, so findings never depend on map order.
func sortedBindingInputNames(inputs map[string]string) []string {
	inputNames := make([]string, 0, len(inputs))
	for inputName := range inputs {
		inputNames = append(inputNames, inputName)
	}
	sort.Strings(inputNames)
	return inputNames
}

// checkBinding returns the severity and message of the binding's first problem, or "" and "" when it is fine.
// The checks run in order: bound, shape, known producer, not itself, upstream, schema, then the field walk.
func checkBinding(spec *designmodels.WorkflowSpec, graph specGraph, consumerID string, inputName string, binding string) (string, string) {
	opening := fmt.Sprintf("input %s of %s", DisplayName(inputName), DisplayName(consumerID))
	if isBlank(binding) {
		return designmodels.LintSeverityError, opening + " is not bound"
	}
	if !inputBindingPattern.MatchString(binding) {
		return designmodels.LintSeverityError, fmt.Sprintf("%s binds %s, which is not <node>.out or <node>.out.<field>", opening, DisplayName(binding))
	}

	optionalBinding := strings.HasSuffix(binding, "?")
	plainBinding := strings.TrimSuffix(binding, "?")
	bindingParts := strings.Split(plainBinding, ".")
	producerID := bindingParts[0]
	shownProducer := DisplayName(producerID)
	if !graph.isKnownNode(producerID) {
		return designmodels.LintSeverityError, fmt.Sprintf("%s binds unknown node %s", opening, shownProducer)
	}
	if producerID == consumerID {
		return designmodels.LintSeverityError, opening + " binds its own output"
	}
	if !graph.reachableFrom(producerID)[consumerID] {
		return designmodels.LintSeverityError, fmt.Sprintf("%s binds %s, but %s is not upstream of %s (no edge path)",
			opening, shownProducer, shownProducer, DisplayName(consumerID))
	}

	producer := spec.Nodes[graph.nodeIndex[producerID]]
	fieldNames := bindingParts[2:]
	return checkBoundSchema(spec, producer, consumerID, opening, binding, fieldNames, optionalBinding)
}

// checkBoundSchema checks that the producer's output schema exists and that the bound fields exist, are typed
// and are required. It gives an error for the first problem, or a warning when some field is optional.
func checkBoundSchema(spec *designmodels.WorkflowSpec, producer designmodels.SpecNode, consumerID string, opening string, binding string, fieldNames []string, optionalBinding bool) (string, string) {
	shownProducer := DisplayName(producer.ID)
	schemaName := producer.Out.Schema
	if isBlank(schemaName) {
		return designmodels.LintSeverityError, fmt.Sprintf("%s binds %s, which declares no output schema", opening, shownProducer)
	}
	schema, found := spec.Schemas[schemaName]
	if !found {
		return designmodels.LintSeverityError, fmt.Sprintf("%s binds %s, whose schema %s is not in schemas", opening, shownProducer, DisplayName(schemaName))
	}

	shownBinding := DisplayName(binding)
	fieldProblem, everyFieldRequired := walkSchemaFields(schemaName, schema, fieldNames, shownBinding)
	if fieldProblem != "" {
		return designmodels.LintSeverityError, fmt.Sprintf("%s binds %s: %s", opening, shownBinding, fieldProblem)
	}
	if !everyFieldRequired && !optionalBinding {
		severity := designmodels.LintSeverityError
		if spec.Target == nil {
			severity = designmodels.LintSeverityWarning
		}
		return severity, fmt.Sprintf("%s binds %s, which %s does not require and has no default; %s may receive no value; mark the binding optional with a trailing ? (for example %s?) or add a default",
			opening, shownBinding, DisplayName(schemaName), DisplayName(consumerID), shownBinding)
	}
	return "", ""
}

// walkSchemaFields follows the field names down from the schema. It returns the first problem ("" when none)
// and whether every field on the way is in its parent's required list.
func walkSchemaFields(schemaName string, schema designmodels.JSONSchemaSubset, fieldNames []string, shownBinding string) (string, bool) {
	current := schema
	everyFieldRequired := true
	for _, fieldName := range fieldNames {
		shownField := DisplayName(fieldName)
		if current.Type == schemaTypeArray {
			return fmt.Sprintf("cannot select %s inside an array", shownField), false
		}
		if current.Type != schemaTypeObject {
			return fmt.Sprintf("cannot select %s inside a non-object", shownField), false
		}
		child, found := current.Properties[fieldName]
		if !found {
			return fmt.Sprintf("%s has no field %s", DisplayName(schemaName), shownField), false
		}
		if !containsText(current.Required, fieldName) {
			everyFieldRequired = false
		}
		current = child
	}
	if isBlank(current.Type) {
		return fmt.Sprintf("%s has no declared type", shownBinding), false
	}
	return "", everyFieldRequired
}
