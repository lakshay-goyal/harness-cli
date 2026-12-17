package n8n

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"harness_cli/internal/models/buildmodels"
)

// n8nExpressionNodeReference finds $('node name') references inside an n8n expression string.
var n8nExpressionNodeReference = regexp.MustCompile(`\$\(\s*['"]([^'"]+)['"]\s*\)`)

// FindSettingProblems validates the emitted node settings, required block settings and expression bindings of an
// n8n workflow. A finished product must have none.
func FindSettingProblems(workflow buildmodels.N8nWorkflow) []string {
	problems := []string{}
	nodeNames := map[string]bool{}
	for _, node := range workflow.Nodes {
		if strings.TrimSpace(node.Name) == "" {
			problems = append(problems, "an n8n node has no name")
			continue
		}
		if nodeNames[node.Name] {
			problems = append(problems, fmt.Sprintf("node %q appears more than once", node.Name))
		}
		nodeNames[node.Name] = true
		if strings.TrimSpace(node.Type) == "" {
			problems = append(problems, fmt.Sprintf("node %q has no type", node.Name))
		}
		if node.Parameters == nil {
			problems = append(problems, fmt.Sprintf("node %q has no parameters", node.Name))
		}
	}
	for _, node := range workflow.Nodes {
		problems = append(problems, findNodeSettingProblems(node)...)
		for _, parameter := range solutionStrings(node.Parameters, "") {
			for _, match := range n8nExpressionNodeReference.FindAllStringSubmatch(parameter.value, -1) {
				if !nodeNames[match[1]] {
					problems = append(problems, fmt.Sprintf("node %q parameter %s binds unknown node %q", node.Name, parameter.path, match[1]))
				}
			}
		}
	}
	sources := make([]string, 0, len(workflow.Connections))
	for source := range workflow.Connections {
		sources = append(sources, source)
	}
	sort.Strings(sources)
	for _, source := range sources {
		connection := workflow.Connections[source]
		for connectionType, outputs := range connection {
			for _, output := range outputs {
				for _, target := range output {
					if !nodeNames[target.Node] {
						problems = append(problems, fmt.Sprintf("node %q connection %s points to unknown node %q", source, connectionType, target.Node))
					}
				}
			}
		}
	}
	return problems
}

// settingString is one string parameter and the parameter path it sits at.
type settingString struct {
	path  string
	value string
}

// solutionStrings walks a parameters tree and returns every string leaf in a fixed order.
func solutionStrings(value any, path string) []settingString {
	switch typed := value.(type) {
	case string:
		return []settingString{{path: path, value: typed}}
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		stringsFound := []settingString{}
		for _, key := range keys {
			childPath := key
			if path != "" {
				childPath = path + "." + key
			}
			stringsFound = append(stringsFound, solutionStrings(typed[key], childPath)...)
		}
		return stringsFound
	case []any:
		stringsFound := []settingString{}
		for index, item := range typed {
			stringsFound = append(stringsFound, solutionStrings(item, fmt.Sprintf("%s[%d]", path, index))...)
		}
		return stringsFound
	}
	return nil
}

// findNodeSettingProblems validates one n8n node against the settings Forge's block writer emits for its type.
func findNodeSettingProblems(node buildmodels.N8nNode) []string {
	switch node.Type {
	case "n8n-nodes-base.scheduleTrigger":
		return findScheduleTriggerProblems(node)
	case "n8n-nodes-base.webhook":
		return findRequiredTextProblems(node, "path", "httpMethod")
	case "n8n-nodes-base.rssFeedRead":
		return findURLParameterProblems(node, "url")
	case "n8n-nodes-base.httpRequest":
		problems := findRequiredTextProblems(node, "method", "url")
		return append(problems, findURLParameterProblems(node, "url")...)
	case "n8n-nodes-base.filter", "n8n-nodes-base.if":
		return findConditionProblems(node)
	case "n8n-nodes-base.limit":
		return findLimitProblems(node)
	case "n8n-nodes-base.aggregate":
		if text, _ := node.Parameters["aggregate"].(string); text != "aggregateAllItemData" {
			return []string{fmt.Sprintf("node %q parameter aggregate must be aggregateAllItemData", node.Name)}
		}
	case "n8n-nodes-base.set":
		return findSetProblems(node)
	case "n8n-nodes-base.removeDuplicates":
		problems := findRequiredTextProblems(node, "operation", "logic", "dedupeValue")
		if operation, _ := node.Parameters["operation"].(string); operation != "" && operation != "removeItemsSeenInPreviousExecutions" {
			problems = append(problems, fmt.Sprintf("node %q parameter operation must be removeItemsSeenInPreviousExecutions", node.Name))
		}
		if logic, _ := node.Parameters["logic"].(string); logic != "" && logic != "removeItemsWithAlreadySeenKeyValues" {
			problems = append(problems, fmt.Sprintf("node %q parameter logic must be removeItemsWithAlreadySeenKeyValues", node.Name))
		}
		return problems
	case "n8n-nodes-base.gmail":
		return findGmailProblems(node)
	case "n8n-nodes-base.dataTable":
		problems := findRequiredTextProblems(node, "resource", "operation", "dataTableId")
		columns, isMap := node.Parameters["columns"].(map[string]any)
		if !isMap || len(columns) == 0 {
			problems = append(problems, fmt.Sprintf("node %q parameter columns is required", node.Name))
		}
		return problems
	case "@n8n/n8n-nodes-langchain.chainLlm":
		problems := findRequiredTextProblems(node, "text")
		if promptType, _ := node.Parameters["promptType"].(string); promptType != "define" {
			problems = append(problems, fmt.Sprintf("node %q parameter promptType must be define", node.Name))
		}
		return problems
	case "@n8n/n8n-nodes-langchain.lmChatOpenRouter":
		return findRequiredTextProblems(node, "model")
	case "n8n-nodes-base.code":
		return findRequiredTextProblems(node, "jsCode")
	case "n8n-nodes-base.wait":
		return findWaitProblems(node)
	}
	return nil
}

// findRequiredTextProblems requires each named parameter to be a non-blank string.
func findRequiredTextProblems(node buildmodels.N8nNode, keys ...string) []string {
	problems := []string{}
	for _, key := range keys {
		text, isText := node.Parameters[key].(string)
		if !isText || strings.TrimSpace(text) == "" {
			problems = append(problems, fmt.Sprintf("node %q parameter %s is required", node.Name, key))
		}
	}
	return problems
}

// findURLParameterProblems checks a literal url parameter is a public http/https URL; expressions pass here.
func findURLParameterProblems(node buildmodels.N8nNode, key string) []string {
	text, isText := node.Parameters[key].(string)
	if !isText || strings.TrimSpace(text) == "" {
		return []string{fmt.Sprintf("node %q parameter %s is required", node.Name, key)}
	}
	if strings.HasPrefix(strings.TrimSpace(text), "=") {
		return nil
	}
	parsed, err := url.Parse(text)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
		return []string{fmt.Sprintf("node %q parameter %s must be a public http or https URL", node.Name, key)}
	}
	return nil
}

func findScheduleTriggerProblems(node buildmodels.N8nNode) []string {
	rule, isMap := node.Parameters["rule"].(map[string]any)
	if !isMap {
		return []string{fmt.Sprintf("node %q parameter rule is required", node.Name)}
	}
	intervals, isList := rule["interval"].([]any)
	if !isList || len(intervals) == 0 {
		return []string{fmt.Sprintf("node %q parameter rule.interval is required", node.Name)}
	}
	first, isMap := intervals[0].(map[string]any)
	if !isMap {
		return []string{fmt.Sprintf("node %q parameter rule.interval[0] must be an object", node.Name)}
	}
	if field, _ := first["field"].(string); field != "cronExpression" {
		return []string{fmt.Sprintf("node %q parameter rule.interval[0].field must be cronExpression", node.Name)}
	}
	expression, isText := first["expression"].(string)
	if !isText || strings.TrimSpace(expression) == "" || strings.HasPrefix(strings.TrimSpace(expression), "=") {
		return []string{fmt.Sprintf("node %q parameter rule.interval[0].expression must be a cron expression", node.Name)}
	}
	return nil
}

func findConditionProblems(node buildmodels.N8nNode) []string {
	root, isMap := node.Parameters["conditions"].(map[string]any)
	if !isMap {
		return []string{fmt.Sprintf("node %q parameter conditions is required", node.Name)}
	}
	conditions, isList := root["conditions"].([]any)
	if !isList || len(conditions) == 0 {
		return []string{fmt.Sprintf("node %q parameter conditions.conditions is required", node.Name)}
	}
	problems := []string{}
	for index, entry := range conditions {
		condition, isMap := entry.(map[string]any)
		if !isMap {
			problems = append(problems, fmt.Sprintf("node %q parameter conditions.conditions[%d] must be an object", node.Name, index))
			continue
		}
		leftValue, isText := condition["leftValue"].(string)
		if !isText || strings.TrimSpace(leftValue) == "" {
			problems = append(problems, fmt.Sprintf("node %q parameter conditions.conditions[%d].leftValue is required", node.Name, index))
		}
		if strings.Contains(leftValue, `$json["items"]`) {
			problems = append(problems, fmt.Sprintf("node %q parameter conditions.conditions[%d].leftValue reads per-item items, not the n8n item stream", node.Name, index))
		}
		operator, isMap := condition["operator"].(map[string]any)
		if !isMap {
			problems = append(problems, fmt.Sprintf("node %q parameter conditions.conditions[%d].operator is required", node.Name, index))
			continue
		}
		operation, _ := operator["operation"].(string)
		if !isKnownConditionOperation(operation) {
			problems = append(problems, fmt.Sprintf("node %q parameter conditions.conditions[%d].operator.operation is invalid", node.Name, index))
			continue
		}
		singleValue, _ := operator["singleValue"].(bool)
		if !singleValue && operation != "exists" && operation != "notExists" {
			if _, hasRight := condition["rightValue"]; !hasRight {
				problems = append(problems, fmt.Sprintf("node %q parameter conditions.conditions[%d].rightValue is required", node.Name, index))
			}
		}
	}
	return problems
}

func isKnownConditionOperation(operation string) bool {
	switch operation {
	case "equals", "notEquals", "contains", "notContains", "exists", "notExists":
		return true
	}
	return false
}

func findLimitProblems(node buildmodels.N8nNode) []string {
	problems := []string{}
	maxItems, numeric := node.Parameters["maxItems"].(float64)
	if !numeric || maxItems < 1 || maxItems != float64(int(maxItems)) {
		problems = append(problems, fmt.Sprintf("node %q parameter maxItems must be a positive whole number", node.Name))
	}
	keep, _ := node.Parameters["keep"].(string)
	if keep != "firstItems" && keep != "lastItems" {
		problems = append(problems, fmt.Sprintf("node %q parameter keep must be firstItems or lastItems", node.Name))
	}
	return problems
}

func findSetProblems(node buildmodels.N8nNode) []string {
	assignmentsMap, isMap := node.Parameters["assignments"].(map[string]any)
	if !isMap {
		return []string{fmt.Sprintf("node %q parameter assignments is required", node.Name)}
	}
	assignments, isList := assignmentsMap["assignments"].([]any)
	if !isList || len(assignments) == 0 {
		return []string{fmt.Sprintf("node %q parameter assignments.assignments is required", node.Name)}
	}
	problems := []string{}
	for index, entry := range assignments {
		assignment, isMap := entry.(map[string]any)
		if !isMap {
			problems = append(problems, fmt.Sprintf("node %q parameter assignments.assignments[%d] must be an object", node.Name, index))
			continue
		}
		if name, _ := assignment["name"].(string); strings.TrimSpace(name) == "" {
			problems = append(problems, fmt.Sprintf("node %q parameter assignments.assignments[%d].name is required", node.Name, index))
		}
		valueType, _ := assignment["type"].(string)
		if valueType != "string" && valueType != "number" && valueType != "boolean" {
			problems = append(problems, fmt.Sprintf("node %q parameter assignments.assignments[%d].type is invalid", node.Name, index))
		}
		if _, hasValue := assignment["value"]; !hasValue {
			problems = append(problems, fmt.Sprintf("node %q parameter assignments.assignments[%d].value is required", node.Name, index))
		}
	}
	return problems
}

func findGmailProblems(node buildmodels.N8nNode) []string {
	operation, _ := node.Parameters["operation"].(string)
	switch operation {
	case "send":
		return findRequiredTextProblems(node, "sendTo", "subject", "emailType", "message")
	case "sendAndWait":
		problems := findRequiredTextProblems(node, "sendTo", "subject", "message")
		if responseType, _ := node.Parameters["responseType"].(string); responseType != "approval" {
			problems = append(problems, fmt.Sprintf("node %q parameter responseType must be approval", node.Name))
		}
		options, isMap := node.Parameters["options"].(map[string]any)
		if !isMap {
			problems = append(problems, fmt.Sprintf("node %q parameter options is required", node.Name))
		} else if limitWait, _ := options["limitWaitTime"].(bool); !limitWait {
			problems = append(problems, fmt.Sprintf("node %q parameter options.limitWaitTime must be true", node.Name))
		}
		return problems
	default:
		return []string{fmt.Sprintf("node %q parameter operation must be send or sendAndWait", node.Name)}
	}
}

func findWaitProblems(node buildmodels.N8nNode) []string {
	if resume, _ := node.Parameters["resume"].(string); resume == "webhook" {
		return nil
	}
	problems := []string{}
	amount, numeric := node.Parameters["amount"].(float64)
	if !numeric || amount <= 0 {
		problems = append(problems, fmt.Sprintf("node %q parameter amount must be above 0", node.Name))
	}
	unit, _ := node.Parameters["unit"].(string)
	if unit != "seconds" && unit != "minutes" && unit != "hours" && unit != "days" {
		problems = append(problems, fmt.Sprintf("node %q parameter unit is invalid", node.Name))
	}
	return problems
}
