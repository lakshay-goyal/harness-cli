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
	problems := findNodeHeaderProblems(workflow.Nodes)
	nodeNames := n8nNodeNames(workflow.Nodes)
	for _, node := range workflow.Nodes {
		problems = append(problems, findNodeSettingProblems(node)...)
		problems = append(problems, findNodeExpressionProblems(node, nodeNames)...)
	}
	return append(problems, findConnectionTargetProblems(workflow.Connections, nodeNames)...)
}

func findNodeHeaderProblems(nodes []buildmodels.N8nNode) []string {
	problems := []string{}
	seen := map[string]bool{}
	for _, node := range nodes {
		if strings.TrimSpace(node.Name) == "" {
			problems = append(problems, "an n8n node has no name")
			continue
		}
		if seen[node.Name] {
			problems = append(problems, fmt.Sprintf("node %q appears more than once", node.Name))
		}
		seen[node.Name] = true
		if strings.TrimSpace(node.Type) == "" {
			problems = append(problems, fmt.Sprintf("node %q has no type", node.Name))
		}
		if node.Parameters == nil {
			problems = append(problems, fmt.Sprintf("node %q has no parameters", node.Name))
		}
	}
	return problems
}

func n8nNodeNames(nodes []buildmodels.N8nNode) map[string]bool {
	names := map[string]bool{}
	for _, node := range nodes {
		if strings.TrimSpace(node.Name) != "" {
			names[node.Name] = true
		}
	}
	return names
}

func findNodeExpressionProblems(node buildmodels.N8nNode, nodeNames map[string]bool) []string {
	problems := []string{}
	for _, parameter := range solutionStrings(node.Parameters, "") {
		for _, match := range n8nExpressionNodeReference.FindAllStringSubmatch(parameter.value, -1) {
			if !nodeNames[match[1]] {
				problems = append(problems, fmt.Sprintf("node %q parameter %s binds unknown node %q", node.Name, parameter.path, match[1]))
			}
		}
	}
	return problems
}

func findConnectionTargetProblems(connections map[string]buildmodels.N8nNodeConnections, nodeNames map[string]bool) []string {
	sources := make([]string, 0, len(connections))
	for source := range connections {
		sources = append(sources, source)
	}
	sort.Strings(sources)
	problems := []string{}
	for _, source := range sources {
		for connectionType, outputs := range connections[source] {
			for _, output := range outputs {
				problems = append(problems, connectionOutputProblems(source, connectionType, output, nodeNames)...)
			}
		}
	}
	return problems
}

func connectionOutputProblems(source string, connectionType string, output []buildmodels.N8nConnection, nodeNames map[string]bool) []string {
	problems := []string{}
	for _, target := range output {
		if !nodeNames[target.Node] {
			problems = append(problems, fmt.Sprintf("node %q connection %s points to unknown node %q", source, connectionType, target.Node))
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

// n8nNodeSettingValidators maps each emitted n8n node type to its settings validator.
var n8nNodeSettingValidators = map[string]func(buildmodels.N8nNode) []string{
	"n8n-nodes-base.scheduleTrigger":            findScheduleTriggerProblems,
	"n8n-nodes-base.webhook":                    findWebhookProblems,
	"n8n-nodes-base.rssFeedRead":                findRSSFeedProblems,
	"n8n-nodes-base.httpRequest":                findHTTPRequestProblems,
	"n8n-nodes-base.filter":                     findConditionProblems,
	"n8n-nodes-base.if":                         findConditionProblems,
	"n8n-nodes-base.limit":                      findLimitProblems,
	"n8n-nodes-base.aggregate":                  findAggregateProblems,
	"n8n-nodes-base.set":                        findSetProblems,
	"n8n-nodes-base.removeDuplicates":           findRemoveDuplicatesProblems,
	"n8n-nodes-base.gmail":                      findGmailProblems,
	"n8n-nodes-base.dataTable":                  findDataTableProblems,
	"@n8n/n8n-nodes-langchain.chainLlm":         findChainLLMProblems,
	"@n8n/n8n-nodes-langchain.lmChatOpenRouter": findOpenRouterModelProblems,
	"n8n-nodes-base.code":                       findCodeProblems,
	"n8n-nodes-base.wait":                       findWaitProblems,
	"n8n-nodes-base.convertToFile":              findConvertToFileProblems,
	"n8n-nodes-base.readWriteFile":              findReadWriteFileProblems,
}

// findNodeSettingProblems validates one n8n node against the settings Forge's block writer emits for its type.
func findNodeSettingProblems(node buildmodels.N8nNode) []string {
	validator, found := n8nNodeSettingValidators[node.Type]
	if !found {
		return nil
	}
	return validator(node)
}

func findWebhookProblems(node buildmodels.N8nNode) []string {
	return findRequiredTextProblems(node, "path", "httpMethod")
}

func findRSSFeedProblems(node buildmodels.N8nNode) []string {
	return findURLParameterProblems(node, "url")
}

func findHTTPRequestProblems(node buildmodels.N8nNode) []string {
	problems := findRequiredTextProblems(node, "method", "url")
	return append(problems, findURLParameterProblems(node, "url")...)
}

func findAggregateProblems(node buildmodels.N8nNode) []string {
	if text, _ := node.Parameters["aggregate"].(string); text != "aggregateAllItemData" {
		return []string{fmt.Sprintf("node %q parameter aggregate must be aggregateAllItemData", node.Name)}
	}
	return nil
}

func findRemoveDuplicatesProblems(node buildmodels.N8nNode) []string {
	problems := findRequiredTextProblems(node, "operation", "logic", "dedupeValue")
	if operation, _ := node.Parameters["operation"].(string); operation != "" && operation != "removeItemsSeenInPreviousExecutions" {
		problems = append(problems, fmt.Sprintf("node %q parameter operation must be removeItemsSeenInPreviousExecutions", node.Name))
	}
	if logic, _ := node.Parameters["logic"].(string); logic != "" && logic != "removeItemsWithAlreadySeenKeyValues" {
		problems = append(problems, fmt.Sprintf("node %q parameter logic must be removeItemsWithAlreadySeenKeyValues", node.Name))
	}
	return problems
}

func findDataTableProblems(node buildmodels.N8nNode) []string {
	problems := findRequiredTextProblems(node, "resource", "operation", "dataTableId")
	columns, isMap := node.Parameters["columns"].(map[string]any)
	if !isMap || len(columns) == 0 {
		problems = append(problems, fmt.Sprintf("node %q parameter columns is required", node.Name))
	}
	return problems
}

func findChainLLMProblems(node buildmodels.N8nNode) []string {
	problems := findRequiredTextProblems(node, "text")
	if promptType, _ := node.Parameters["promptType"].(string); promptType != "define" {
		problems = append(problems, fmt.Sprintf("node %q parameter promptType must be define", node.Name))
	}
	return problems
}

func findOpenRouterModelProblems(node buildmodels.N8nNode) []string {
	return findRequiredTextProblems(node, "model")
}

func findCodeProblems(node buildmodels.N8nNode) []string {
	return findRequiredTextProblems(node, "jsCode")
}

func findConvertToFileProblems(node buildmodels.N8nNode) []string {
	return findRequiredTextProblems(node, "operation", "sourceProperty", "binaryPropertyName")
}

func findReadWriteFileProblems(node buildmodels.N8nNode) []string {
	return findRequiredTextProblems(node, "operation", "fileName", "dataPropertyName")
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
		problems = append(problems, findOneConditionProblems(node.Name, index, entry)...)
	}
	return problems
}

func findOneConditionProblems(nodeName string, index int, entry any) []string {
	condition, isMap := entry.(map[string]any)
	if !isMap {
		return []string{fmt.Sprintf("node %q parameter conditions.conditions[%d] must be an object", nodeName, index)}
	}
	problems := findConditionValueProblems(nodeName, index, condition)
	operator, isMap := condition["operator"].(map[string]any)
	if !isMap {
		return append(problems, fmt.Sprintf("node %q parameter conditions.conditions[%d].operator is required", nodeName, index))
	}
	operation, _ := operator["operation"].(string)
	if !isKnownConditionOperation(operation) {
		return append(problems, fmt.Sprintf("node %q parameter conditions.conditions[%d].operator.operation is invalid", nodeName, index))
	}
	return append(problems, findConditionRightValueProblems(nodeName, index, condition, operator, operation)...)
}

func findConditionValueProblems(nodeName string, index int, condition map[string]any) []string {
	leftValue, isText := condition["leftValue"].(string)
	problems := []string{}
	if !isText || strings.TrimSpace(leftValue) == "" {
		problems = append(problems, fmt.Sprintf("node %q parameter conditions.conditions[%d].leftValue is required", nodeName, index))
	}
	if strings.Contains(leftValue, `$json["items"]`) {
		problems = append(problems, fmt.Sprintf("node %q parameter conditions.conditions[%d].leftValue reads per-item items, not the n8n item stream", nodeName, index))
	}
	return problems
}

func findConditionRightValueProblems(nodeName string, index int, condition map[string]any, operator map[string]any, operation string) []string {
	singleValue, _ := operator["singleValue"].(bool)
	if singleValue || operation == "exists" || operation == "notExists" {
		return nil
	}
	if _, hasRight := condition["rightValue"]; !hasRight {
		return []string{fmt.Sprintf("node %q parameter conditions.conditions[%d].rightValue is required", nodeName, index)}
	}
	return nil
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
		problems = append(problems, findSetAssignmentProblems(node.Name, index, entry)...)
	}
	return problems
}

func findSetAssignmentProblems(nodeName string, index int, entry any) []string {
	assignment, isMap := entry.(map[string]any)
	if !isMap {
		return []string{fmt.Sprintf("node %q parameter assignments.assignments[%d] must be an object", nodeName, index)}
	}
	problems := []string{}
	if name, _ := assignment["name"].(string); strings.TrimSpace(name) == "" {
		problems = append(problems, fmt.Sprintf("node %q parameter assignments.assignments[%d].name is required", nodeName, index))
	}
	valueType, _ := assignment["type"].(string)
	if valueType != "string" && valueType != "number" && valueType != "boolean" {
		problems = append(problems, fmt.Sprintf("node %q parameter assignments.assignments[%d].type is invalid", nodeName, index))
	}
	if _, hasValue := assignment["value"]; !hasValue {
		problems = append(problems, fmt.Sprintf("node %q parameter assignments.assignments[%d].value is required", nodeName, index))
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
