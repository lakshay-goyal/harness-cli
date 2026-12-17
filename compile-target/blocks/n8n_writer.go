package blocks

import (
	"encoding/json"
	"regexp"
	"strings"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
)

// n8nWriter maps one block node to its native n8n node (and optional chat-model sub-node).
type n8nWriter struct{}

// Runtime returns "n8n".
func (n8nWriter) Runtime() string { return definitions.BlockRuntimeN8n }

// The n8n node types and versions the block writer emits; they match internal/assets/n8n/node_types.json.
const (
	n8nTypeScheduleTrigger   = "n8n-nodes-base.scheduleTrigger"
	n8nTypeWebhook           = "n8n-nodes-base.webhook"
	n8nTypeRssFeedRead       = "n8n-nodes-base.rssFeedRead"
	n8nTypeHTTPRequest       = "n8n-nodes-base.httpRequest"
	n8nTypeFilter            = "n8n-nodes-base.filter"
	n8nTypeIf                = "n8n-nodes-base.if"
	n8nTypeLimit             = "n8n-nodes-base.limit"
	n8nTypeAggregate         = "n8n-nodes-base.aggregate"
	n8nTypeSet               = "n8n-nodes-base.set"
	n8nTypeRemoveDuplicates  = "n8n-nodes-base.removeDuplicates"
	n8nTypeGmail             = "n8n-nodes-base.gmail"
	n8nTypeDataTable         = "n8n-nodes-base.dataTable"
	n8nTypeCode              = "n8n-nodes-base.code"
	n8nTypeChainLLM          = "@n8n/n8n-nodes-langchain.chainLlm"
	n8nTypeOpenRouterChat    = "@n8n/n8n-nodes-langchain.lmChatOpenRouter"
	n8nGmailCredentialType   = "gmailOAuth2"
	n8nOpenRouterCredential  = "openRouterApi"
	n8nNoteNewOnlyDifference = "n8n removeDuplicates marks items seen when it runs, before the email send; if the send fails, retry the send and write the titles and links to the failure log"
	n8nNoteLogWriteSetup     = "choose the data table and column in n8n"
	n8nNoteApprovalWaitLimit = "approval: set options.limitWaitTime and connect Gmail"
	n8nParamConditions       = "conditions"
	n8nParamOperation        = "operation"
	n8nConditionTypeString   = "string"
	n8nParamType             = "type"
)

// n8nFieldNamePattern allows only a simple or dotted identifier in field and key expressions.
var n8nFieldNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*$`)

// Write maps one block node into n8n node output.
func (n8nWriter) Write(step BlockStep, output *ProductOutput) error {
	definition, _, err := guardStep(step, definitions.BlockRuntimeN8n)
	if err != nil {
		return err
	}
	settings := definitions.ConvertSettingsForN8n(step.Node.Settings)
	mapped, err := buildN8nBlockNode(step, definition, settings)
	if err != nil {
		return err
	}
	output.N8nNodes = append(output.N8nNodes, mapped)
	return nil
}

// buildN8nBlockNode maps one block by name.
func buildN8nBlockNode(step BlockStep, definition definitions.BlockDefinition, settings map[string]any) (N8nNodeOutput, error) {
	switch step.Node.Block {
	case "trigger.schedule", "trigger.webhook", "feed.read", "http.read":
		return buildN8nSourceBlockNode(step, definition, settings)
	case "list.filter", "flow.condition":
		return buildN8nConditionBlockNode(step, definition, settings)
	case "list.limit", "list.combine", "fields.set", "list.new_only":
		return buildN8nListBlockNode(step, definition, settings)
	case "email.send", "approval.ask", "log.write", "text.write", "code.custom":
		return buildN8nActionBlockNode(step, definition, settings)
	}
	return N8nNodeOutput{}, builderrors.NewErrBlockNotForFramework(step.Node.Block, step.Framework, nil)
}

// buildN8nSourceBlockNode maps trigger and reading blocks to their native n8n nodes.
func buildN8nSourceBlockNode(step BlockStep, definition definitions.BlockDefinition, settings map[string]any) (N8nNodeOutput, error) {
	switch step.Node.Block {
	case "trigger.schedule":
		params := map[string]any{"rule": map[string]any{"interval": []any{map[string]any{"field": "cronExpression", "expression": n8nSettingText(settings, "cron")}}}}
		return blockN8nNode(step, definition, n8nTypeScheduleTrigger, 1.2, params, nil, buildmodels.N8nNodeStatusMapped, nil), nil
	case "trigger.webhook":
		params := map[string]any{"path": n8nSettingText(settings, "path"), "httpMethod": "POST", "responseMode": "onReceived"}
		if method := n8nSettingText(settings, "method"); method != "" {
			params["httpMethod"] = method
		}
		result := blockN8nNode(step, definition, n8nTypeWebhook, 2, params, nil, buildmodels.N8nNodeStatusMapped, []string{"n8n serves this path only while the workflow is active"})
		result.Main.WebhookID = deterministicN8nID(step.Spec.ID+"-webhook", step.Node.ID)
		return result, nil
	case "feed.read":
		params := map[string]any{"url": n8nSettingText(settings, "url")}
		note := builderrors.NewErrN8nSafeReadingUnsupported("feed.read").Error()
		return blockN8nNode(step, definition, n8nTypeRssFeedRead, 1.2, params, nil, buildmodels.N8nNodeStatusNeedsSetup, []string{note}), nil
	case "http.read":
		method := n8nSettingText(settings, "method")
		if method == "" {
			method = "GET"
		}
		timeoutMilliseconds := 10000
		if timeoutSeconds, ok := n8nNumberSetting(step.Node.Settings, "timeout_seconds"); ok {
			timeoutMilliseconds = int(timeoutSeconds * 1000)
		}
		params := map[string]any{"method": method, "url": n8nSettingText(settings, "url"), "options": map[string]any{"timeout": timeoutMilliseconds}}
		note := builderrors.NewErrN8nSafeReadingUnsupported("http.read").Error()
		return blockN8nNode(step, definition, n8nTypeHTTPRequest, 4.2, params, nil, buildmodels.N8nNodeStatusNeedsSetup, []string{note}), nil
	}
	return N8nNodeOutput{}, builderrors.NewErrBlockNotForFramework(step.Node.Block, step.Framework, nil)
}

// buildN8nConditionBlockNode maps filter and condition blocks to their native n8n nodes.
func buildN8nConditionBlockNode(step BlockStep, definition definitions.BlockDefinition, settings map[string]any) (N8nNodeOutput, error) {
	condition, err := n8nCondition(step.Node.Block, settings)
	if err != nil {
		return N8nNodeOutput{}, err
	}
	params := map[string]any{n8nParamConditions: map[string]any{n8nParamConditions: []any{condition}}}
	if step.Node.Block == "flow.condition" {
		return blockN8nNode(step, definition, n8nTypeIf, 2.2, params, nil, buildmodels.N8nNodeStatusMapped, nil), nil
	}
	return blockN8nNode(step, definition, n8nTypeFilter, 2.2, params, nil, buildmodels.N8nNodeStatusMapped, nil), nil
}

// buildN8nListBlockNode maps list and field blocks to their native n8n nodes.
func buildN8nListBlockNode(step BlockStep, definition definitions.BlockDefinition, settings map[string]any) (N8nNodeOutput, error) {
	switch step.Node.Block {
	case "list.limit":
		params := map[string]any{"maxItems": step.Node.Settings["max"]}
		if fromEnd, ok := step.Node.Settings["from_end"].(bool); ok && fromEnd {
			params["keep"] = "lastItems"
		}
		return blockN8nNode(step, definition, n8nTypeLimit, 1, params, nil, buildmodels.N8nNodeStatusMapped, nil), nil
	case "list.combine":
		return blockN8nNode(step, definition, n8nTypeAggregate, 1, map[string]any{"aggregate": "aggregateAllItemData"}, nil, buildmodels.N8nNodeStatusMapped, nil), nil
	case "fields.set":
		return blockN8nNode(step, definition, n8nTypeSet, 3.4, map[string]any{"fields": settings["fields"]}, nil, buildmodels.N8nNodeStatusMapped, nil), nil
	case "list.new_only":
		key, err := n8nFieldName(step.Node.Block, settings, "key")
		if err != nil {
			return N8nNodeOutput{}, err
		}
		params := map[string]any{n8nParamOperation: "removeItemsSeenInPreviousExecutions", "logic": "removeItemsWithAlreadySeenKeyValues", "dedupeValue": "={{ $json[" + n8nJSONString(key) + "] }}"}
		return blockN8nNode(step, definition, n8nTypeRemoveDuplicates, 2, params, nil, buildmodels.N8nNodeStatusNeedsSetup, []string{n8nNoteNewOnlyDifference}), nil
	}
	return N8nNodeOutput{}, builderrors.NewErrBlockNotForFramework(step.Node.Block, step.Framework, nil)
}

// buildN8nActionBlockNode maps sending, waiting, logging and code blocks to their native n8n nodes.
func buildN8nActionBlockNode(step BlockStep, definition definitions.BlockDefinition, settings map[string]any) (N8nNodeOutput, error) {
	switch step.Node.Block {
	case "email.send":
		params := map[string]any{n8nParamOperation: "send", "sendTo": n8nSettingText(settings, "to"), "subject": n8nSettingText(settings, "subject"), "emailType": "text", "message": n8nSettingText(settings, "body")}
		return blockN8nNode(step, definition, n8nTypeGmail, 2.1, params, map[string]string{n8nGmailCredentialType: "forge gmail"}, buildmodels.N8nNodeStatusNeedsSetup, []string{"connect Gmail in n8n"}), nil
	case "approval.ask":
		params := map[string]any{n8nParamOperation: "sendAndWait", "sendTo": n8nSettingText(settings, "channel"), "subject": "Approval needed", "message": n8nSettingText(settings, "message"), "responseType": "approval"}
		return blockN8nNode(step, definition, n8nTypeGmail, 2.1, params, map[string]string{n8nGmailCredentialType: "forge gmail"}, buildmodels.N8nNodeStatusNeedsSetup, []string{n8nNoteApprovalWaitLimit}), nil
	case "log.write":
		return blockN8nNode(step, definition, n8nTypeDataTable, 1, map[string]any{"message": n8nSettingText(settings, "message")}, nil, buildmodels.N8nNodeStatusNeedsSetup, []string{n8nNoteLogWriteSetup}), nil
	case "text.write":
		chainParams := map[string]any{"promptType": "define", "text": n8nSettingText(settings, "prompt")}
		modelParams := map[string]any{}
		notes := []string{}
		status := buildmodels.N8nNodeStatusMapped
		if model := n8nSettingText(settings, "model"); model != "" {
			modelParams["model"] = model
		} else {
			status = buildmodels.N8nNodeStatusNeedsSetup
			notes = append(notes, "choose a model in the model node")
		}
		result := blockN8nNode(step, definition, n8nTypeChainLLM, 1.4, chainParams, nil, status, notes)
		modelNode := newBlockN8nNode(step.Spec.ID, step.Node.ID+" model", n8nTypeOpenRouterChat, 1, modelParams)
		modelNode.Credentials = n8nCredentialMap(n8nOpenRouterCredential, "forge openrouter")
		result.Model = &modelNode
		return result, nil
	case "code.custom":
		source, _ := step.Node.Settings["source"].(string)
		notes := []string{}
		if language, _ := step.Node.Settings["language"].(string); language == "python" {
			notes = append(notes, "the n8n code node runs JavaScript; port the Python source")
		}
		return blockN8nNode(step, definition, n8nTypeCode, 2, map[string]any{"jsCode": source}, nil, buildmodels.N8nNodeStatusNeedsSetup, notes), nil
	}
	return N8nNodeOutput{}, builderrors.NewErrBlockNotForFramework(step.Node.Block, step.Framework, nil)
}

// blockN8nNode builds the main node and report entry for a block.
func blockN8nNode(step BlockStep, definition definitions.BlockDefinition, nodeType string, version float64,
	parameters map[string]any, credentials map[string]string, status string, notes []string) N8nNodeOutput {
	mainNode := newBlockN8nNode(step.Spec.ID, step.Node.ID, nodeType, version, parameters)
	if len(credentials) > 0 {
		for credentialType, name := range credentials {
			if mainNode.Credentials == nil {
				mainNode.Credentials = map[string]buildmodels.N8nCredentialReference{}
			}
			mainNode.Credentials[credentialType] = buildmodels.N8nCredentialReference{ID: nil, Name: name}
		}
	}
	allNotes := append([]string{}, notes...)
	mainNode.Notes = strings.Join(allNotes, "\n")
	return N8nNodeOutput{
		Main: mainNode,
		Report: buildmodels.N8nNodeReport{
			NodeID: step.Node.ID, Kind: definition.Kind, N8nName: mainNode.Name, N8nType: mainNode.Type, Status: status, Notes: allNotes,
		},
	}
}

// newBlockN8nNode builds a node with a stable id and parameters that are never nil.
func newBlockN8nNode(specID string, name string, nodeType string, version float64, parameters map[string]any) buildmodels.N8nNode {
	if parameters == nil {
		parameters = map[string]any{}
	}
	return buildmodels.N8nNode{
		ID: deterministicN8nID(specID, name), Name: name, Type: nodeType, TypeVersion: version, Parameters: parameters,
	}
}

// n8nCredentialMap builds a credential reference map.
func n8nCredentialMap(credentialType string, name string) map[string]buildmodels.N8nCredentialReference {
	return map[string]buildmodels.N8nCredentialReference{credentialType: {ID: nil, Name: name}}
}

// n8nSettingText returns a string setting (possibly an n8n expression) or "".
func n8nSettingText(settings map[string]any, key string) string {
	value, _ := settings[key].(string)
	return value
}

func n8nNumberSetting(settings map[string]any, key string) (float64, bool) {
	switch value := settings[key].(type) {
	case float64:
		return value, true
	case int:
		return float64(value), true
	case int64:
		return float64(value), true
	}
	return 0, false
}

// n8nFieldName returns a literal field or key name that is safe inside an n8n expression.
func n8nFieldName(blockName string, settings map[string]any, key string) (string, error) {
	value, _ := settings[key].(string)
	if !n8nFieldNamePattern.MatchString(value) {
		return "", builderrors.NewErrBlockSettingsInvalid(blockName, key, "must be a plain field name (letters, digits, underscores and dots) for n8n")
	}
	return value, nil
}

// n8nJSONString encodes one string as a JSON string literal for an n8n expression.
func n8nJSONString(text string) string {
	encoded, err := json.Marshal(text)
	if err != nil {
		return `""`
	}
	return string(encoded)
}

// n8nCondition builds one n8n condition from filter/if settings, refusing mixed operators.
func n8nCondition(blockName string, settings map[string]any) (map[string]any, error) {
	field, err := n8nFieldName(blockName, settings, "field")
	if err != nil {
		return nil, err
	}
	operators := []string{}
	for _, name := range []string{"equals", "not_equals", "contains", "exists"} {
		if _, present := settings[name]; present {
			operators = append(operators, name)
		}
	}
	if len(operators) != 1 {
		return nil, builderrors.NewErrBlockSettingsInvalid(blockName, "field", "n8n supports exactly one of equals, not_equals, contains or exists per condition")
	}
	condition := map[string]any{
		"leftValue": "={{ $json[" + n8nJSONString(field) + "] }}",
	}
	switch operators[0] {
	case "equals":
		condition["operator"] = map[string]any{n8nParamType: n8nConditionTypeString, n8nParamOperation: "equals"}
		condition["rightValue"] = settings["equals"]
	case "not_equals":
		condition["operator"] = map[string]any{n8nParamType: n8nConditionTypeString, n8nParamOperation: "notEquals"}
		condition["rightValue"] = settings["not_equals"]
	case "contains":
		condition["operator"] = map[string]any{n8nParamType: n8nConditionTypeString, n8nParamOperation: "contains"}
		condition["rightValue"] = settings["contains"]
	case "exists":
		exists, _ := settings["exists"].(bool)
		operation := "exists"
		if !exists {
			operation = "notExists"
		}
		condition["operator"] = map[string]any{n8nParamType: n8nConditionTypeString, n8nParamOperation: operation, "singleValue": true}
	}
	return condition, nil
}
