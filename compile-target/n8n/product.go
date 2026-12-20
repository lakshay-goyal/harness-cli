package n8n

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
)

// N8nTestCopyOptions are the only values a test copy changes in workflow.mock.json (S02 step 7): the feed
// stand-in data, the AI answer, the approval, the send, the failure-log stand-in and, for shared block cases,
// httpRequest. A test copy removes chat-model sub-nodes, routes a source failure and a refused send to the
// failure-log stand-in, adds the documented Execute Workflow Trigger stand-in so the pinned n8n CLI can start
// the copy, and keeps every other node, connection and setting unchanged.
type N8nTestCopyOptions struct {
	SampleTitle    string // one sample news item the feed stand-in returns
	SampleLink     string
	FeedEmpty      bool // feed returns no items for the empty-input scenario
	SourceFails    bool // feed reports a source failure for the source-fails scenario
	AIAnswer       string
	Approval       string // approved | rejected | timed_out
	SendRefused    bool
	FailureMessage string
	// OfflineHTTP replaces httpRequest with a local Code stand-in so shared block cases run in the
	// --network none container; a normal product test copy keeps the real httpRequest.
	OfflineHTTP bool
	// SampleHTTP replaces httpRequest in a product test copy with a local Code stand-in that returns sample data:
	// a JSON list of ids for a plain read, and one sample story per item for a per-item read. The proof container
	// runs with --network none, so a real read can never succeed there.
	SampleHTTP bool
}

// Test copy defaults.
const (
	N8nTestCopyDefaultSampleTitle = "Sample news"
	N8nTestCopyDefaultSampleLink  = "https://example.com/news/1"
	N8nTestCopyApproved           = "approved"
	N8nTestCopyRejected           = "rejected"
	N8nTestCopyTimedOut           = "timed_out"
)

// FindEmptySettings lists every node parameter that is empty (an empty string, nil or an empty list) as
// `node <name> parameter <path> is empty`. A finished n8n product must have none.
func FindEmptySettings(workflow buildmodels.N8nWorkflow) []string {
	problems := []string{}
	for _, node := range workflow.Nodes {
		for _, path := range findEmptyPaths(node.Parameters, "") {
			problems = append(problems, fmt.Sprintf("node %q parameter %s is empty", node.Name, path))
		}
	}
	return problems
}

// findEmptyPaths walks one parameters tree in sorted key order and returns the paths of empty values.
func findEmptyPaths(value any, path string) []string {
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return []string{path}
		}
	case nil:
		if path != "" {
			return []string{path}
		}
	case []any:
		return findEmptyListPaths(typed, path)
	case map[string]any:
		return findEmptyMapPaths(typed, path)
	}
	return nil
}

func findEmptyListPaths(items []any, path string) []string {
	if len(items) == 0 && path != "" {
		return []string{path}
	}
	problems := []string{}
	for index, item := range items {
		problems = append(problems, findEmptyPaths(item, fmt.Sprintf("%s[%d]", path, index))...)
	}
	return problems
}

func findEmptyMapPaths(values map[string]any, path string) []string {
	problems := []string{}
	for _, key := range sortedN8nKeys(values) {
		problems = append(problems, findEmptyPaths(values[key], joinN8nPath(path, key))...)
	}
	return problems
}

func sortedN8nKeys(values map[string]any) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func joinN8nPath(path string, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// FindNeedsSetup returns the node ids whose compile report entry still says needs_setup. A finished product has none.
func FindNeedsSetup(report buildmodels.N8nCompileReport) []string {
	ids := []string{}
	for _, node := range report.Nodes {
		if node.Status == buildmodels.N8nNodeStatusNeedsSetup {
			ids = append(ids, node.NodeID)
		}
	}
	return ids
}

// FindPlaceholders lists nodes whose parameters still hold Forge placeholder text (for example an unwritten prompt).
func FindPlaceholders(workflow buildmodels.N8nWorkflow) []string {
	problems := []string{}
	for _, node := range workflow.Nodes {
		for _, path := range findPlaceholderPaths(node.Parameters, "") {
			problems = append(problems, fmt.Sprintf("node %q parameter %s holds a placeholder", node.Name, path))
		}
	}
	return problems
}

// findPlaceholderPaths walks one parameters tree for placeholder text.
func findPlaceholderPaths(value any, path string) []string {
	switch typed := value.(type) {
	case string:
		if definitions.IsPlaceholderText(typed) {
			return []string{path}
		}
	case map[string]any:
		return findPlaceholderMapPaths(typed, path)
	case []any:
		return findPlaceholderListPaths(typed, path)
	}
	return nil
}

func findPlaceholderMapPaths(values map[string]any, path string) []string {
	problems := []string{}
	for _, key := range sortedN8nKeys(values) {
		problems = append(problems, findPlaceholderPaths(values[key], joinN8nPath(path, key))...)
	}
	return problems
}

func findPlaceholderListPaths(items []any, path string) []string {
	if len(items) == 0 && path != "" {
		return []string{path}
	}
	problems := []string{}
	for index, item := range items {
		problems = append(problems, findPlaceholderPaths(item, fmt.Sprintf("%s[%d]", path, index))...)
	}
	return problems
}

// BuildTestCopy starts from workflow.mock.json and replaces the feed, the AI answer, the approval, the send, the
// file write and the dataTable failure log with local stand-ins; when OfflineHTTP is set it also replaces httpRequest with a local
// Code stand-in for shared block cases. It removes chat-model sub-nodes, routes a source failure or a refused
// send to the failure-log stand-in and adds the documented Execute Workflow Trigger stand-in; every other node,
// connection and setting is kept.
func BuildTestCopy(mock buildmodels.N8nWorkflow, options N8nTestCopyOptions) (buildmodels.N8nWorkflow, error) {
	options = testCopyOptionsWithDefaults(options)
	copyWorkflow, err := copyN8nWorkflow(mock)
	if err != nil {
		return buildmodels.N8nWorkflow{}, err
	}
	removed, feedNames, sendNames, failureLogName := applyTestCopyNodes(&copyWorkflow, options)
	removeTestCopyModelNodes(copyWorkflow.Connections, removed)
	routeTestCopyFailures(copyWorkflow.Connections, failureLogName, options, feedNames, sendNames)
	copyWorkflow = addN8nTestCopyTrigger(copyWorkflow)
	return copyWorkflow, nil
}

func testCopyOptionsWithDefaults(options N8nTestCopyOptions) N8nTestCopyOptions {
	if options.SampleTitle == "" {
		options.SampleTitle = N8nTestCopyDefaultSampleTitle
	}
	if options.SampleLink == "" {
		options.SampleLink = N8nTestCopyDefaultSampleLink
	}
	if options.Approval == "" {
		options.Approval = N8nTestCopyApproved
	}
	if options.AIAnswer == "" {
		options.AIAnswer = "Test answer"
	}
	if options.FailureMessage == "" {
		options.FailureMessage = "test failure"
	}
	return options
}

func copyN8nWorkflow(mock buildmodels.N8nWorkflow) (buildmodels.N8nWorkflow, error) {
	encoded, err := json.Marshal(mock)
	if err != nil {
		return buildmodels.N8nWorkflow{}, builderrors.NewErrN8nImportFailed("the mock workflow cannot be copied: " + err.Error())
	}
	var copyWorkflow buildmodels.N8nWorkflow
	if err := json.Unmarshal(encoded, &copyWorkflow); err != nil {
		return buildmodels.N8nWorkflow{}, builderrors.NewErrN8nImportFailed("the mock workflow cannot be copied: " + err.Error())
	}
	return copyWorkflow, nil
}

func applyTestCopyNodes(workflow *buildmodels.N8nWorkflow, options N8nTestCopyOptions) (removed map[string]bool, feedNames []string, sendNames []string, failureLogName string) {
	failureLogName = findN8nFailureLogNodeName(*workflow)
	removed = map[string]bool{}
	kept := make([]buildmodels.N8nNode, 0, len(workflow.Nodes))
	for _, node := range workflow.Nodes {
		if isN8nChatModelNode(node.Type) {
			removed[node.Name] = true
			continue
		}
		replaced, feedName, sendName := replaceTestCopyNode(node, options, failureLogName)
		if feedName != "" {
			feedNames = append(feedNames, feedName)
		}
		if sendName != "" {
			sendNames = append(sendNames, sendName)
		}
		kept = append(kept, replaced)
	}
	workflow.Nodes = kept
	return removed, feedNames, sendNames, failureLogName
}

func replaceTestCopyNode(node buildmodels.N8nNode, options N8nTestCopyOptions, failureLogName string) (buildmodels.N8nNode, string, string) {
	switch node.Type {
	case n8nTypeRssFeedRead:
		return replaceRssFeedTestCopyNode(node, options, failureLogName), node.Name, ""
	case n8nTypeHTTPRequest:
		replaced := replaceHTTPTestCopyNode(node, options)
		if options.SampleHTTP && options.SourceFails && failureLogName != "" {
			// Like the feed stand-in: the failed source routes to the failure-log stand-in.
			replaced.OnError = "continueErrorOutput"
			return replaced, node.Name, ""
		}
		return replaced, "", ""
	case "@n8n/n8n-nodes-langchain.chainLlm":
		return n8nReplacedByCode(node, "return [{json: {text: "+jsonStringLiteral(options.AIAnswer)+"}}];"), "", ""
	case n8nTypeGmail:
		return replaceGmailTestCopyNode(node, options)
	case n8nTypeDataTable:
		return n8nReplacedByCode(node, n8nFailureLogTestCode(options.SourceFails)), "", ""
	case n8nTypeReadWriteFile:
		return n8nReplacedByCode(node, n8nFileWriteTestCode(parameterText(node.Parameters, "fileName"))), "", ""
	}
	return node, "", ""
}

func replaceRssFeedTestCopyNode(node buildmodels.N8nNode, options N8nTestCopyOptions, failureLogName string) buildmodels.N8nNode {
	replaced := n8nReplacedByCode(node, n8nFeedTestCode(options))
	if options.SourceFails && failureLogName != "" {
		replaced.OnError = "continueErrorOutput"
	}
	return replaced
}

func replaceGmailTestCopyNode(node buildmodels.N8nNode, options N8nTestCopyOptions) (buildmodels.N8nNode, string, string) {
	switch parameterText(node.Parameters, "operation") {
	case "sendAndWait":
		return n8nReplacedByCode(node, n8nApprovalTestCode(options.Approval)), "", ""
	case "send":
		return n8nReplacedByCode(node, n8nSendTestCode(options.SendRefused, options.FailureMessage)), "", node.Name
	}
	return node, "", ""
}

func removeTestCopyModelNodes(connections map[string]buildmodels.N8nNodeConnections, removed map[string]bool) {
	for name := range removed {
		delete(connections, name)
	}
	for sourceName, connection := range connections {
		modelOutputs, hasModel := connection[buildmodels.N8nConnectionLanguageModel]
		if !hasModel {
			continue
		}
		keptOutputs := keptTestCopyModelOutputs(modelOutputs, removed)
		if len(keptOutputs) == 0 {
			delete(connection, buildmodels.N8nConnectionLanguageModel)
		} else {
			connection[buildmodels.N8nConnectionLanguageModel] = keptOutputs
		}
		connections[sourceName] = connection
	}
}

func keptTestCopyModelOutputs(outputs [][]buildmodels.N8nConnection, removed map[string]bool) [][]buildmodels.N8nConnection {
	keptOutputs := [][]buildmodels.N8nConnection{}
	for _, output := range outputs {
		targets := []buildmodels.N8nConnection{}
		for _, target := range output {
			if !removed[target.Node] {
				targets = append(targets, target)
			}
		}
		keptOutputs = append(keptOutputs, targets)
	}
	return keptOutputs
}

func routeTestCopyFailures(connections map[string]buildmodels.N8nNodeConnections, failureLogName string, options N8nTestCopyOptions, feedNames []string, sendNames []string) {
	if failureLogName == "" {
		return
	}
	if options.SourceFails {
		for _, feedName := range feedNames {
			ensureN8nMainOutputs(connections, feedName, 2)
			addN8nMainConnection(connections, feedName, failureLogName, 1)
		}
	}
	if options.SendRefused {
		for _, sendName := range sendNames {
			addN8nMainConnection(connections, sendName, failureLogName, 0)
		}
	}
}

// Test-copy values for the Execute Workflow Trigger stand-in. n8n 2.50.14 `execute --id` only starts an Execute
// Workflow Trigger or a manual trigger, so the test copy adds this stand-in and connects it to the same next node
// as the product trigger. The delivered workflow.json and workflow.mock.json keep their real schedule, webhook or
// manual trigger unchanged.
const (
	n8nTypeExecuteWorkflowTrigger = "n8n-nodes-base.executeWorkflowTrigger"
	n8nTestTriggerName            = "Forge Test Copy Trigger"
	n8nTestTriggerID              = "forge-test-copy-trigger"
	n8nTestTriggerInputName       = "sample"
)

// addN8nTestCopyTrigger adds the Execute Workflow Trigger stand-in when the workflow has no Execute Workflow
// Trigger yet. It copies the first product trigger's main connections so the CLI run starts the same steps.
func addN8nTestCopyTrigger(workflow buildmodels.N8nWorkflow) buildmodels.N8nWorkflow {
	for _, node := range workflow.Nodes {
		if node.Type == n8nTypeExecuteWorkflowTrigger {
			return workflow
		}
	}
	triggerName := n8nTestTriggerName
	for nodeNameExists(workflow.Nodes, triggerName) {
		triggerName += " (test copy)"
	}
	trigger := buildmodels.N8nNode{
		ID: n8nTestTriggerID, Name: triggerName, Type: n8nTypeExecuteWorkflowTrigger, TypeVersion: 1.1,
		Position: [2]int{50, 300},
		Parameters: map[string]any{
			"workflowInputs": map[string]any{
				"values": []any{map[string]any{"name": n8nTestTriggerInputName, "type": "string"}},
			},
		},
	}
	workflow.Nodes = append(workflow.Nodes, trigger)
	for _, node := range workflow.Nodes {
		if node.Name == triggerName || !isN8nTestCopyTriggerSource(node.Type) {
			continue
		}
		connection, hasConnection := workflow.Connections[node.Name]
		if !hasConnection {
			continue
		}
		if workflow.Connections == nil {
			workflow.Connections = map[string]buildmodels.N8nNodeConnections{}
		}
		workflow.Connections[triggerName] = cloneN8nNodeConnections(connection)
		break
	}
	return workflow
}

// nodeNameExists reports whether a node with that name is already in the workflow.
func nodeNameExists(nodes []buildmodels.N8nNode, name string) bool {
	for _, node := range nodes {
		if node.Name == name {
			return true
		}
	}
	return false
}

// isN8nTestCopyTriggerSource reports whether a node type is a product trigger whose outgoing connections the
// test-copy Execute Workflow Trigger should copy.
func isN8nTestCopyTriggerSource(nodeType string) bool {
	return strings.Contains(nodeType, "Trigger") || strings.HasSuffix(nodeType, ".webhook")
}

// cloneN8nNodeConnections copies connections so the test trigger's routing stays independent of the product trigger.
func cloneN8nNodeConnections(connection buildmodels.N8nNodeConnections) buildmodels.N8nNodeConnections {
	cloned := buildmodels.N8nNodeConnections{}
	for kind, outputs := range connection {
		clonedOutputs := make([][]buildmodels.N8nConnection, len(outputs))
		for index, targets := range outputs {
			clonedOutputs[index] = append([]buildmodels.N8nConnection{}, targets...)
		}
		cloned[kind] = clonedOutputs
	}
	return cloned
}

// findN8nFailureLogNodeName returns the name of the first failure-log (dataTable) node of a workflow, or "".
func findN8nFailureLogNodeName(workflow buildmodels.N8nWorkflow) string {
	for _, node := range workflow.Nodes {
		if node.Type == n8nTypeDataTable {
			return node.Name
		}
	}
	return ""
}

// n8nFailureLogTestCode returns the Code node body standing in for the dataTable failure log, because the
// temporary test container has no data table set up. In the source-fails scenario this node runs only on the
// feed error route and marks the source failure for the proof sheet.
func n8nFailureLogTestCode(sourceFails bool) string {
	if sourceFails {
		return "return [{json: {logged: true, forge_failure_log: true, forge_source_failed: true}}];"
	}
	return "return [{json: {logged: true, forge_failure_log: true}}];"
}

// n8nTypeRssFeedRead is the RSS node type, repeated here so product.go stays readable on its own.
const (
	n8nTypeRssFeedRead = "n8n-nodes-base.rssFeedRead"
	n8nTypeHTTPRequest = "n8n-nodes-base.httpRequest"
	n8nTypeGmail       = "n8n-nodes-base.gmail"
	n8nTypeDataTable   = "n8n-nodes-base.dataTable"
	// n8nTypeReadWriteFile is the file.write node; a test copy never runs it.
	n8nTypeReadWriteFile = "n8n-nodes-base.readWriteFile"
)

// isN8nChatModelNode reports whether the node is a language-model sub-node replaced by the local stand-in.
func isN8nChatModelNode(nodeType string) bool {
	return strings.HasPrefix(nodeType, "@n8n/n8n-nodes-langchain.lmChat")
}

// n8nReplacedByCode turns one node into a Code node that returns the stand-in output, keeping its identity.
func n8nReplacedByCode(node buildmodels.N8nNode, jsCode string) buildmodels.N8nNode {
	node.Type = "n8n-nodes-base.code"
	node.TypeVersion = 2
	node.Parameters = map[string]any{"jsCode": jsCode}
	return withoutCredentials(node)
}

// withoutCredentials removes credentials from a test copy node.
func withoutCredentials(node buildmodels.N8nNode) buildmodels.N8nNode {
	node.Credentials = nil
	return node
}

// n8nFeedTestCode returns the Code node body that stands in for the RSS feed with the real rssFeedRead item
// shape: one item per feed entry (title and link at the top level, no items field), no items for an empty feed,
// or an error for a source failure so the node's error output routes to the failure log.
func n8nFeedTestCode(options N8nTestCopyOptions) string {
	if options.SourceFails {
		return `throw new Error("forge_source_failed: the news source failed");`
	}
	if options.FeedEmpty {
		return "return [];"
	}
	return "return [{json: {title: " + jsonStringLiteral(options.SampleTitle) + ", link: " + jsonStringLiteral(options.SampleLink) + "}}];"
}

// n8nHTTPTestCode returns the Code node body that stands in for httpRequest in an offline shared-case test copy
// so the --network none container never attempts a real network read.
func n8nHTTPTestCode() string {
	return `return [{json: {statusCode: 200, statusMessage: "OK", headers: {"content-type": "text/plain"}, data: "offline http stand-in", forge_offline_http: true}}];`
}

// replaceHTTPTestCopyNode replaces an httpRequest with the shared-case stand-in, the product sample stand-in, or
// keeps it when neither option is set.
func replaceHTTPTestCopyNode(node buildmodels.N8nNode, options N8nTestCopyOptions) buildmodels.N8nNode {
	switch {
	case options.OfflineHTTP:
		return n8nReplacedByCode(node, n8nHTTPTestCode())
	case options.SampleHTTP:
		return n8nReplacedByCode(node, n8nSampleHTTPTestCode(isPerItemHTTPRequest(node), options))
	}
	return node
}

// isPerItemHTTPRequest reports whether the request's URL is an expression of the item it reads (http.read_each).
func isPerItemHTTPRequest(node buildmodels.N8nNode) bool {
	url := parameterText(node.Parameters, "url")
	return strings.HasPrefix(url, "=") && strings.Contains(url, "$json")
}

// n8nSampleHTTPTestCode returns the Code node body of the product sample stand-in. A source failure throws, an
// empty input returns no ids; otherwise a plain read returns a JSON list of five ids in n8n's full text response
// shape (the http.read result node turns it into {status, body, headers}) and a per-item read returns each item
// with a sample title, link and score.
func n8nSampleHTTPTestCode(perItem bool, options N8nTestCopyOptions) string {
	if options.SourceFails {
		return `throw new Error("forge_source_failed: the web source failed");`
	}
	if perItem {
		return "return $input.all().map((item, index) => ({json: Object.assign({}, item.json, {title: " +
			jsonStringLiteral(options.SampleTitle) + " + ' ' + (index + 1), url: " + jsonStringLiteral(options.SampleLink) + ", score: 100})}));"
	}
	body := "[1,2,3,4,5]"
	if options.FeedEmpty {
		body = "[]"
	}
	return `return [{json: {statusCode: 200, statusMessage: "OK", headers: {"content-type": "application/json"}, data: ` + jsonStringLiteral(body) + `}}];`
}

// n8nFileWriteTestCode returns the Code node body that stands in for file.write: it says the file was sandboxed and
// writes nothing, so a test copy never touches the real path.
func n8nFileWriteTestCode(fileName string) string {
	return "return [{json: {path: " + jsonStringLiteral(fileName) + ", bytes_written: 0, sandboxed: true}}];"
}

// n8nApprovalTestCode returns the Code node body that stands in for the Gmail approval email.
func n8nApprovalTestCode(approval string) string {
	approved := "true"
	if approval != N8nTestCopyApproved {
		approved = "false"
	}
	return "return [{json: {approved: " + approved + ", forge_approval: " + jsonStringLiteral(approval) + "}}];"
}

// n8nSendTestCode returns the Code node body that stands in for the Gmail send.
func n8nSendTestCode(refused bool, failureMessage string) string {
	blocked := "const approval = $input.first().json; if (approval.forge_approval === \"rejected\" || approval.forge_approval === \"timed_out\") { return [{json: {sent: false, approval_blocked: true}}]; } "
	if refused {
		return blocked + "return [{json: {sent: false, forge_send: true, forge_send_refused: true, message: " + jsonStringLiteral(failureMessage) + "}}];"
	}
	return blocked + "return [{json: {sent: true, forge_send: true, forge_send_refused: false}}];"
}

// parameterText returns a string parameter, or "".
func parameterText(parameters map[string]any, key string) string {
	text, _ := parameters[key].(string)
	return text
}

// jsonStringLiteral encodes text as a JSON string literal.
func jsonStringLiteral(text string) string {
	encoded, err := json.Marshal(text)
	if err != nil {
		return `""`
	}
	return string(encoded)
}
