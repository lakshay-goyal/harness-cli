package lintrules

import (
	"encoding/json"
	"fmt"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// TriggerOutputRuleID is the id of the rule that checks a trigger promises only runtime trigger fields.
const TriggerOutputRuleID = "L0-15"

// triggerOutputRuleTitle is the short name of L0-15.
const triggerOutputRuleTitle = "trigger-output"

// triggerOutputRule is L0-15: a trigger node's output schema has only the five fields the runtime gives.
type triggerOutputRule struct{}

// NewTriggerOutputRule builds the L0-15 rule.
func NewTriggerOutputRule() types.Rule {
	return triggerOutputRule{}
}

// ID returns "L0-15".
func (rule triggerOutputRule) ID() string { return TriggerOutputRuleID }

// Title returns "trigger-output".
func (rule triggerOutputRule) Title() string { return triggerOutputRuleTitle }

// publishedTriggerSchema is the part of the published TriggerOutput schema this rule checks.
type publishedTriggerSchema struct {
	Properties map[string]struct {
		Type string `json:"type"`
	} `json:"properties"`
}

// Check compares every trigger node's declared output schema with the published TriggerOutput schema.
func (rule triggerOutputRule) Check(input types.LintInput) []designmodels.LintFinding {
	spec := input.Spec
	if spec == nil {
		return nil
	}
	var published publishedTriggerSchema
	if err := json.Unmarshal(assets.TriggerOutputSchemaJSON, &published); err != nil || len(published.Properties) == 0 {
		return nil
	}
	var findings []designmodels.LintFinding
	for index, node := range spec.Nodes {
		if node.Kind != designmodels.NodeKindTrigger || isBlank(node.Out.Schema) {
			continue
		}
		schema, found := spec.Schemas[node.Out.Schema]
		if !found {
			continue
		}
		findings = append(findings, checkTriggerSchema(spec, published, index, node, schema)...)
	}
	return findings
}

// checkTriggerSchema reports the schema-level problems of one trigger node.
func checkTriggerSchema(spec *designmodels.WorkflowSpec, published publishedTriggerSchema, index int, node designmodels.SpecNode, schema designmodels.JSONSchemaSubset) []designmodels.LintFinding {
	if schema.Type != "" && schema.Type != "object" {
		message := fmt.Sprintf("trigger %s promises schema %s of type %s, but the runtime gives an object with fired_at, run_id, run_date, window_start and window_end; use type object", DisplayName(node.ID), DisplayName(node.Out.Schema), schema.Type)
		return []designmodels.LintFinding{newS05Finding(TriggerOutputRuleID, spec, node.ID, nodePath(index)+".out.schema", message)}
	}
	findings := []designmodels.LintFinding{}
	for _, propertyName := range sortedSchemaNames(schema.Properties) {
		property := schema.Properties[propertyName]
		allowed, known := published.Properties[propertyName]
		if finding, hasFinding := checkTriggerProperty(spec, node, propertyName, property.Type, allowed.Type, known); hasFinding {
			findings = append(findings, finding)
		}
	}
	return findings
}

// checkTriggerProperty reports a trigger field the runtime never gives or gives with another type.
func checkTriggerProperty(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, propertyName string, propertyType string, allowedType string, known bool) (designmodels.LintFinding, bool) {
	schemaPath := "schemas." + DisplayName(node.Out.Schema) + ".properties." + DisplayName(propertyName)
	if !known {
		message := fmt.Sprintf("trigger %s promises field %s in schema %s, but the runtime gives only fired_at, run_id, run_date, window_start and window_end; remove %s from the trigger schema", DisplayName(node.ID), DisplayName(propertyName), DisplayName(node.Out.Schema), DisplayName(propertyName))
		return newS05Finding(TriggerOutputRuleID, spec, node.ID, schemaPath, message), true
	}
	if propertyType != "" && allowedType != "" && propertyType != allowedType {
		message := fmt.Sprintf("trigger %s promises field %s as %s in schema %s, but the runtime gives it as %s; use type %s", DisplayName(node.ID), DisplayName(propertyName), propertyType, DisplayName(node.Out.Schema), allowedType, allowedType)
		return newS05Finding(TriggerOutputRuleID, spec, node.ID, schemaPath+".type", message), true
	}
	return designmodels.LintFinding{}, false
}
