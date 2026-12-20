package blocks

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
)

// n8nWriter maps one block node to its native n8n node (and optional chat-model sub-node).
type n8nWriter struct{}

// Runtime returns "n8n".
func (n8nWriter) Runtime() string { return definitions.BlockRuntimeN8n }

// The n8n node types and versions the block writer emits; they match internal/assets/n8n/node_types.json.
const (
	n8nTypeScheduleTrigger    = "n8n-nodes-base.scheduleTrigger"
	n8nTypeWebhook            = "n8n-nodes-base.webhook"
	n8nTypeRssFeedRead        = "n8n-nodes-base.rssFeedRead"
	n8nTypeHTTPRequest        = "n8n-nodes-base.httpRequest"
	n8nTypeFilter             = "n8n-nodes-base.filter"
	n8nTypeIf                 = "n8n-nodes-base.if"
	n8nTypeLimit              = "n8n-nodes-base.limit"
	n8nTypeAggregate          = "n8n-nodes-base.aggregate"
	n8nTypeSet                = "n8n-nodes-base.set"
	n8nTypeRemoveDuplicates   = "n8n-nodes-base.removeDuplicates"
	n8nTypeGmail              = "n8n-nodes-base.gmail"
	n8nTypeDataTable          = "n8n-nodes-base.dataTable"
	n8nTypeCode               = "n8n-nodes-base.code"
	n8nTypeChainLLM           = "@n8n/n8n-nodes-langchain.chainLlm"
	n8nTypeOpenRouterChat     = "@n8n/n8n-nodes-langchain.lmChatOpenRouter"
	n8nGmailCredentialType    = "gmailOAuth2"
	n8nOpenRouterCredential   = "openRouterApi"
	n8nDefaultOpenRouterModel = "openrouter/auto"
	n8nDataTableID            = "forge_failures_log"
	n8nDataTableColumnMessage = "message"
	n8nDataTableColumnLevel   = "level"
	n8nDataTableDefaultLevel  = "error"
	n8nNoteNewOnlyDifference  = "n8n removeDuplicates marks items seen when it runs, before the email send; if the send fails, retry the send and write the titles and links to the failure log; the Node/Python versions mark items seen only after the send succeeds"
	n8nNoteApprovalDifference = "n8n approval is an email (gmail sendAndWait): approving every email means two emails each run (the approval email and the final email); Forge can send directly instead only if the user agrees"
	n8nNoteSafeReadingPrefix  = "safe reading: n8n cannot enforce http/https-only, private or DNS-resolved local address blocking, response size, time limit or XML DOCTYPE refusal; put the host behind an egress proxy or verify those rules before enabling this node"
	n8nNoteGmailSetup         = "connect Gmail in n8n"
	n8nNoteDataTableSetup     = "create the data table forge_failures_log with columns message and level in n8n"
	n8nNoteOpenRouterSetup    = "connect OpenRouter in n8n with the openRouterApi credential"
	n8nNoteCodePython         = "the n8n code node runs JavaScript; port the Python source"
	n8nNoteCodeEmptyContext   = "in n8n the code gets input and inputs, but its context is empty (no clock, model or node id)"
	n8nDefaultApprovalMessage = "Please approve this step."
	n8nParamConditions        = "conditions"
	n8nParamOperation         = "operation"
	n8nConditionTypeString    = "string"
	n8nParamType              = "type"
	n8nParamOnError           = "continueErrorOutput"
)

// Exported notes of the n8n writer, used by the compile report and tests.
const (
	N8nApprovalDifferenceNote = n8nNoteApprovalDifference
	N8nNewOnlyDifferenceNote  = n8nNoteNewOnlyDifference
	N8nSafeReadingNote        = n8nNoteSafeReadingPrefix
	N8nDataTableSetupNote     = n8nNoteDataTableSetup
	N8nGmailSetupNote         = n8nNoteGmailSetup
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
	case "http.read_each", "text.format", "file.write":
		return buildN8nEachTextFileBlockNode(step, definition, settings)
	}
	return N8nNodeOutput{}, builderrors.NewErrBlockNotForFramework(step.Node.Block, step.Framework, nil)
}

// buildN8nSourceBlockNode maps trigger and reading blocks to their native n8n nodes.
func buildN8nSourceBlockNode(step BlockStep, definition definitions.BlockDefinition, settings map[string]any) (N8nNodeOutput, error) {
	switch step.Node.Block {
	case "trigger.schedule":
		params := map[string]any{"rule": map[string]any{"interval": []any{map[string]any{"field": "cronExpression", "expression": n8nSettingText(settings, "cron")}}}}
		return blockN8nNode(step, definition, n8nTypeScheduleTrigger, 1.2, params, nil, nil), nil
	case "trigger.webhook":
		params := map[string]any{"path": n8nSettingText(settings, "path"), "httpMethod": "POST", "responseMode": "onReceived"}
		if method := n8nSettingText(settings, "method"); method != "" {
			params["httpMethod"] = method
		}
		result := blockN8nNode(step, definition, n8nTypeWebhook, 2, params, nil, []string{"n8n serves this path only while the workflow is active"})
		result.Main.WebhookID = deterministicN8nID(step.Spec.ID+"-webhook", step.Node.ID)
		return result, nil
	case "feed.read":
		params := map[string]any{"url": n8nSettingText(settings, "url")}
		return blockN8nNode(step, definition, n8nTypeRssFeedRead, 1.2, params, nil, []string{n8nNoteSafeReadingPrefix}), nil
	case "http.read":
		method := n8nSettingText(settings, "method")
		if method == "" {
			method = "GET"
		}
		timeoutMilliseconds := 10000
		if timeoutSeconds, ok := n8nNumberSetting(step.Node.Settings, "timeout_seconds"); ok {
			timeoutMilliseconds = int(timeoutSeconds * 1000)
		}
		options := map[string]any{"timeout": timeoutMilliseconds, n8nOptionResponse: n8nFullTextResponse()}
		params := map[string]any{"method": method, "url": n8nSettingText(settings, "url"), n8nParamOptions: options}
		result := blockN8nNode(step, definition, n8nTypeHTTPRequest, 4.2, params, nil, []string{n8nNoteSafeReadingPrefix, n8nNoteHTTPReadResult})
		resultNode := newBlockN8nNode(step.Spec.ID, step.Node.ID+N8nHTTPReadResultNameSuffix, n8nTypeCode, n8nCodeVersion,
			n8nAllItemsCodeParameters(n8nHTTPReadResultCode))
		result.After = &resultNode
		return result, nil
	}
	return N8nNodeOutput{}, builderrors.NewErrBlockNotForFramework(step.Node.Block, step.Framework, nil)
}

// N8nHTTPReadResultNameSuffix names the helper node after an http.read HTTP Request node ("fetch result").
const N8nHTTPReadResultNameSuffix = " result"

// n8nNoteHTTPReadResult says why an http.read step is two n8n nodes.
const n8nNoteHTTPReadResult = "n8n returns the full response as text, and the result node after it turns that into Forge's {status, body, headers}, as on every other target"

// n8nHTTPReadResultCode turns n8n's full text response ({data, statusCode, headers}) into the http.read output
// every runtime gives: status, body as text, headers.
const n8nHTTPReadResultCode = "// Forge http.read: the full response as {status, body, headers}, like the Node and Python runtimes.\n" +
	"return $input.all().map((item) => {\n" +
	"  const response = item.json || {};\n" +
	"  const data = response.data;\n" +
	"  const body = typeof data === \"string\" ? data : (data === undefined || data === null ? \"\" : JSON.stringify(data));\n" +
	"  return { json: { status: response.statusCode, body, headers: response.headers || {} } };\n" +
	"});\n"

// n8nFullTextResponse asks the n8n HTTP Request node for the full response with the body as text, so a JSON list is
// not split into many items and an object's fields are not spread over the item.
func n8nFullTextResponse() map[string]any {
	return map[string]any{n8nOptionResponse: map[string]any{"fullResponse": true, "responseFormat": n8nText}}
}

// buildN8nConditionBlockNode maps filter and condition blocks to their native n8n nodes.
func buildN8nConditionBlockNode(step BlockStep, definition definitions.BlockDefinition, settings map[string]any) (N8nNodeOutput, error) {
	condition, err := n8nCondition(step.Node.Block, settings)
	if err != nil {
		return N8nNodeOutput{}, err
	}
	params := map[string]any{n8nParamConditions: map[string]any{n8nParamConditions: []any{condition}}}
	if step.Node.Block == "flow.condition" {
		return blockN8nNode(step, definition, n8nTypeIf, 2.2, params, nil, nil), nil
	}
	return blockN8nNode(step, definition, n8nTypeFilter, 2.2, params, nil, nil), nil
}

// buildN8nListBlockNode maps list and field blocks to their native n8n nodes.
func buildN8nListBlockNode(step BlockStep, definition definitions.BlockDefinition, settings map[string]any) (N8nNodeOutput, error) {
	switch step.Node.Block {
	case "list.limit":
		keep := "firstItems"
		if fromEnd, ok := settings["from_end"].(bool); ok && fromEnd {
			keep = "lastItems"
		}
		params := map[string]any{"maxItems": settings["max"], "keep": keep}
		return blockN8nNode(step, definition, n8nTypeLimit, 1, params, nil, nil), nil
	case "list.combine":
		return blockN8nNode(step, definition, n8nTypeAggregate, 1, map[string]any{"aggregate": "aggregateAllItemData"}, nil, nil), nil
	case "fields.set":
		fields, _ := settings["fields"].(map[string]any)
		if len(fields) == 0 {
			return N8nNodeOutput{}, builderrors.NewErrBlockSettingsInvalid("fields.set", "fields", "n8n needs at least one field to set")
		}
		return blockN8nNode(step, definition, n8nTypeSet, 3.4, n8nSetParameters(fields), nil, nil), nil
	case "list.new_only":
		key, err := n8nFieldName(step.Node.Block, settings, "key")
		if err != nil {
			return N8nNodeOutput{}, err
		}
		params := map[string]any{n8nParamOperation: "removeItemsSeenInPreviousExecutions", "logic": "removeItemsWithAlreadySeenKeyValues", "dedupeValue": "={{ $json[" + n8nJSONString(key) + "] }}"}
		return blockN8nNode(step, definition, n8nTypeRemoveDuplicates, 2, params, nil, []string{n8nNoteNewOnlyDifference}), nil
	}
	return N8nNodeOutput{}, builderrors.NewErrBlockNotForFramework(step.Node.Block, step.Framework, nil)
}

// buildN8nActionBlockNode maps sending, waiting, logging and code blocks to their native n8n nodes.
func buildN8nActionBlockNode(step BlockStep, definition definitions.BlockDefinition, settings map[string]any) (N8nNodeOutput, error) {
	switch step.Node.Block {
	case "email.send":
		return buildN8nEmailSendNode(step, definition, settings), nil
	case "approval.ask":
		return buildN8nApprovalAskNode(step, definition, settings)
	case "log.write":
		return buildN8nLogWriteNode(step, definition, settings), nil
	case "text.write":
		return buildN8nTextWriteNode(step, definition, settings), nil
	case "code.custom":
		return buildN8nCodeCustomNode(step, definition), nil
	}
	return N8nNodeOutput{}, builderrors.NewErrBlockNotForFramework(step.Node.Block, step.Framework, nil)
}

func buildN8nEmailSendNode(step BlockStep, definition definitions.BlockDefinition, settings map[string]any) N8nNodeOutput {
	params := map[string]any{n8nParamOperation: "send", "sendTo": n8nSettingText(settings, "to"), "subject": n8nSettingText(settings, "subject"), "emailType": n8nText, "message": n8nSettingText(settings, "body")}
	credentials := map[string]string{n8nGmailCredentialType: "forge gmail"}
	return blockN8nNode(step, definition, n8nTypeGmail, 2.2, params, credentials, []string{n8nNoteGmailSetup})
}

func buildN8nApprovalAskNode(step BlockStep, definition definitions.BlockDefinition, settings map[string]any) (N8nNodeOutput, error) {
	recipient, ok := n8nApprovalRecipient(n8nSettingText(settings, "channel"))
	if !ok {
		return N8nNodeOutput{}, builderrors.NewErrBlockSettingsInvalid(step.Node.Block, "channel", "n8n sends the approval email through Gmail; use an email address such as email:owner@example.com, not "+n8nJSONString(n8nSettingText(settings, "channel")))
	}
	message, err := n8nApprovalMessage(settings)
	if err != nil {
		return N8nNodeOutput{}, err
	}
	params := map[string]any{n8nParamOperation: "sendAndWait", "sendTo": recipient, "subject": "Approval needed", "message": message, "responseType": "approval", n8nParamOptions: map[string]any{"limitWaitTime": true}}
	credentials := map[string]string{n8nGmailCredentialType: "forge gmail"}
	return blockN8nNode(step, definition, n8nTypeGmail, 2.2, params, credentials, []string{n8nNoteGmailSetup, n8nNoteApprovalDifference}), nil
}

func n8nApprovalMessage(settings map[string]any) (string, error) {
	message := n8nSettingText(settings, "message")
	if _, hasMessage := settings["message"]; !hasMessage {
		return n8nDefaultApprovalMessage, nil
	}
	if strings.TrimSpace(message) == "" {
		return "", builderrors.NewErrBlockSettingsInvalid("approval.ask", "message", "n8n needs a message for the approval email")
	}
	return message, nil
}

func buildN8nLogWriteNode(step BlockStep, definition definitions.BlockDefinition, settings map[string]any) N8nNodeOutput {
	level := n8nSettingText(settings, "level")
	if level == "" {
		level = n8nDataTableDefaultLevel
	}
	params := map[string]any{
		"resource": "row", n8nParamOperation: "create", "dataTableId": n8nDataTableID,
		"columns": map[string]any{"mappingMode": "defineBelow", "value": map[string]any{
			n8nDataTableColumnMessage: n8nSettingText(settings, "message"), n8nDataTableColumnLevel: level,
		}},
	}
	return blockN8nNode(step, definition, n8nTypeDataTable, 1, params, nil, []string{n8nNoteDataTableSetup})
}

func buildN8nTextWriteNode(step BlockStep, definition definitions.BlockDefinition, settings map[string]any) N8nNodeOutput {
	promptText := n8nSettingText(settings, "prompt")
	if system := n8nSettingText(settings, "system"); system != "" {
		promptText = system + "\n\n" + promptText
	}
	chainParams := map[string]any{"promptType": "define", "text": promptText}
	model := n8nSettingText(settings, "model")
	if model == "" {
		model = step.Node.Model
	}
	if model == "" {
		model = n8nDefaultOpenRouterModel
	}
	modelParams := map[string]any{"model": model}
	result := blockN8nNode(step, definition, n8nTypeChainLLM, 1.4, chainParams, nil, []string{n8nNoteOpenRouterSetup})
	modelNode := newBlockN8nNode(step.Spec.ID, step.Node.ID+" model", n8nTypeOpenRouterChat, 1, modelParams)
	modelNode.Credentials = n8nCredentialMap(n8nOpenRouterCredential, "forge openrouter")
	result.Model = &modelNode
	return result
}

func buildN8nCodeCustomNode(step BlockStep, definition definitions.BlockDefinition) N8nNodeOutput {
	source, _ := step.Node.Settings["source"].(string)
	notes := []string{n8nNoteCodeEmptyContext}
	if language, _ := step.Node.Settings["language"].(string); language == "python" {
		notes = append(notes, n8nNoteCodePython)
	}
	return blockN8nNode(step, definition, n8nTypeCode, 2, map[string]any{"jsCode": N8nCodeCustomSource(source)}, nil, notes)
}

// N8nCodeCustomSource wraps a code.custom source for an n8n Code node, so it gets input and inputs as in the Node
// and Python runtimes and its result becomes n8n items; a source written for n8n ($input, [{json}]) still runs.
// The wrapper is the embedded asset blocks/code.custom/n8n_wrapper.js.
func N8nCodeCustomSource(source string) string {
	return strings.Replace(assets.N8nCodeCustomWrapperJS, assets.N8nCodeCustomSourceMarker, source, 1)
}

// blockN8nNode builds the main node and report entry for a block.
func blockN8nNode(step BlockStep, definition definitions.BlockDefinition, nodeType string, version float64,
	parameters map[string]any, credentials map[string]string, notes []string) N8nNodeOutput {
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
			NodeID: step.Node.ID, Kind: definition.Kind, N8nName: mainNode.Name, N8nType: mainNode.Type, Status: buildmodels.N8nNodeStatusMapped, Notes: allNotes,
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

// n8nApprovalRecipient turns the approval channel into the email address n8n sends the approval email to.
// Only an email address (prefixed "email:" or a plain address) is safe for the Gmail node; any other channel is
// refused with ErrBlockSettingsInvalid instead of sending to a value such as "cli".
func n8nApprovalRecipient(channel string) (string, bool) {
	trimmed := strings.TrimSpace(channel)
	if strings.HasPrefix(strings.ToLower(trimmed), "email:") {
		trimmed = strings.TrimSpace(trimmed[len("email:"):])
	}
	if trimmed == "" || !strings.Contains(trimmed, "@") || strings.ContainsAny(trimmed, " \t\r\n") {
		return "", false
	}
	return trimmed, true
}

// n8nSetParameters builds the n8n Set node v3.4 manual assignment parameters in deterministic field order.
func n8nSetParameters(fields map[string]any) map[string]any {
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	assignments := make([]any, 0, len(names))
	for _, name := range names {
		value := fields[name]
		assignments = append(assignments, map[string]any{
			"id": name, "name": name, "type": n8nAssignmentType(value), "value": value,
		})
	}
	return map[string]any{
		"mode": "manual", "includeOtherFields": true,
		"assignments": map[string]any{"assignments": assignments},
	}
}

// n8nAssignmentType names the Set node value type of one setting value.
func n8nAssignmentType(value any) string {
	switch value.(type) {
	case bool:
		return "boolean"
	case int, int64, float64:
		return "number"
	}
	return "string"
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
	leftExpression := n8nConditionExpression(field)
	condition := map[string]any{
		"leftValue": "={{ " + leftExpression + " }}",
	}
	switch operators[0] {
	case "equals":
		n8nConditionSetRightValue(condition, leftExpression, settings["equals"], "equals")
	case "not_equals":
		n8nConditionSetRightValue(condition, leftExpression, settings["not_equals"], "notEquals")
	case "contains":
		n8nConditionSetRightValue(condition, leftExpression, settings["contains"], "contains")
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

// n8nConditionExpression reads the field to compare. Ordinary fields live on each n8n item ($json). The design's
// list-level "items" field is the whole n8n item stream, because rssFeedRead and removeDuplicates emit one item per
// list entry and no item has an items field.
func n8nConditionExpression(field string) string {
	if field == "items" {
		return "$input.all().map(item => item.json)"
	}
	return "$json[" + n8nJSONString(field) + "]"
}

// n8nConditionSetRightValue writes a string condition operator and its right value. A list or object value is
// compared as its JSON text (with the left value stringified too), so an empty list is "[]" rather than an empty
// n8n parameter.
func n8nConditionSetRightValue(condition map[string]any, leftExpression string, value any, operation string) {
	condition["operator"] = map[string]any{n8nParamType: n8nConditionTypeString, n8nParamOperation: operation}
	switch value.(type) {
	case []any, map[string]any:
		condition["leftValue"] = "={{ JSON.stringify(" + leftExpression + ") }}"
		encoded, err := json.Marshal(value)
		if err != nil {
			condition["rightValue"] = ""
			return
		}
		condition["rightValue"] = string(encoded)
	default:
		condition["rightValue"] = value
	}
}
