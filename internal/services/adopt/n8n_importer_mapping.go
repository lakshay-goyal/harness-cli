package adopt

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"harness_cli/compile-target/n8n"
	"harness_cli/internal/models/adoptmodels"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
)

// The roles an n8n node type can play in the reverse mapping table (spec §4.3).
const (
	n8nRoleScheduleTrigger  = "schedule_trigger"
	n8nRoleWebhookTrigger   = "webhook_trigger"
	n8nRoleManualTrigger    = "manual_trigger"
	n8nRoleConnector        = "connector"
	n8nRoleHTTP             = "http"
	n8nRoleChain            = "chain"
	n8nRoleChatModel        = "chat_model"
	n8nRoleCode             = "code"
	n8nRoleWait             = "wait"
	n8nRoleDataTable        = "data_table"
	n8nRoleBranch           = "branch"
	n8nRolePlainTransform   = "plain_transform"
	n8nRoleFilter           = "filter"
	n8nRoleLoop             = "loop"
	n8nRoleRSS              = "rss_feed_read"
	n8nRoleLimit            = "limit"
	n8nRoleAggregate        = "aggregate"
	n8nRoleRemoveDuplicates = "remove_duplicates"
	n8nRoleUnknown          = "unknown"
)

// Fixed n8n node types of the reverse table that the catalog does not hold.
const (
	n8nTypeIf               = "n8n-nodes-base.if"
	n8nTypeSwitch           = "n8n-nodes-base.switch"
	n8nTypeSet              = "n8n-nodes-base.set"
	n8nTypeMerge            = "n8n-nodes-base.merge"
	n8nTypeNoOp             = "n8n-nodes-base.noOp"
	n8nTypeFilter           = "n8n-nodes-base.filter"
	n8nTypeSplitInBatches   = "n8n-nodes-base.splitInBatches"
	n8nTypeChatModelStart   = "@n8n/n8n-nodes-langchain.lmChat"
	n8nTypeRSSFeedRead      = "n8n-nodes-base.rssFeedRead"
	n8nTypeLimit            = "n8n-nodes-base.limit"
	n8nTypeAggregate        = "n8n-nodes-base.aggregate"
	n8nTypeRemoveDuplicates = "n8n-nodes-base.removeDuplicates"
)

// Values the importer writes when the file does not say.
const (
	n8nImportDefaultEvery     = "24h"
	n8nImportDefaultMethod    = "get"
	n8nImportDefaultMaxTries  = 3
	n8nImportLargestMaxTries  = 10
	n8nImportLargestNumber    = 100000
	n8nImportHumanChannel     = "cli"
	n8nImportUnknownName      = "unknown"
	n8nImportPlaceholderText  = "Forge: the n8n chain took its prompt from the previous node; write the prompt here."
	n8nImportPromptTypeDefine = "define"
)

// adoptReadOperations are the connector operations that only read (spec §4.3 row 4).
var adoptReadOperations = []string{"get", "get_all", "get_many", "getall", "search", "list", "read", "lookup"}

// roleOf says which row of the reverse table a node type belongs to.
func (state *n8nImportState) roleOf(nodeType string) string {
	nodes := state.catalog.Nodes
	switch nodeType {
	case nodes[n8n.N8nCatalogKeyScheduleTrigger].Type:
		return n8nRoleScheduleTrigger
	case nodes[n8n.N8nCatalogKeyWebhook].Type:
		return n8nRoleWebhookTrigger
	case nodes[n8n.N8nCatalogKeyManualTrigger].Type:
		return n8nRoleManualTrigger
	case nodes[n8n.N8nCatalogKeyHTTPRequest].Type:
		return n8nRoleHTTP
	case nodes[n8n.N8nCatalogKeyLLMChain].Type:
		return n8nRoleChain
	case nodes[n8n.N8nCatalogKeyCode].Type:
		return n8nRoleCode
	case nodes[n8n.N8nCatalogKeyWait].Type:
		return n8nRoleWait
	case nodes[n8n.N8nCatalogKeyDataTable].Type:
		return n8nRoleDataTable
	}
	return state.roleOfFixedType(nodeType)
}

// n8nFixedNodeRoles maps the fixed n8n core node types to their table roles.
var n8nFixedNodeRoles = map[string]string{
	n8nTypeIf:               n8nRoleBranch,
	n8nTypeSwitch:           n8nRoleBranch,
	n8nTypeSet:              n8nRolePlainTransform,
	n8nTypeMerge:            n8nRolePlainTransform,
	n8nTypeNoOp:             n8nRolePlainTransform,
	n8nTypeFilter:           n8nRoleFilter,
	n8nTypeSplitInBatches:   n8nRoleLoop,
	n8nTypeRSSFeedRead:      n8nRoleRSS,
	n8nTypeLimit:            n8nRoleLimit,
	n8nTypeAggregate:        n8nRoleAggregate,
	n8nTypeRemoveDuplicates: n8nRoleRemoveDuplicates,
}

// roleOfFixedType handles the node types the catalog does not list: connectors, core nodes and chat models.
func (state *n8nImportState) roleOfFixedType(nodeType string) string {
	if _, isConnector := state.findConnectorKey(nodeType); isConnector {
		return n8nRoleConnector
	}
	if strings.HasPrefix(nodeType, n8nTypeChatModelStart) {
		return n8nRoleChatModel
	}
	if role, found := n8nFixedNodeRoles[nodeType]; found {
		return role
	}
	return n8nRoleUnknown
}

// findConnectorKey returns the catalog connector key (gmail, slack …) of an n8n node type.
func (state *n8nImportState) findConnectorKey(nodeType string) (string, bool) {
	for _, key := range n8n.SortedN8nConnectorKeys(state.catalog.Connectors) {
		if state.catalog.Connectors[key].Type == nodeType {
			return key, true
		}
	}
	return "", false
}

// chooseNodes decides which nodes become spec nodes and gives each one an id (R07, R08).
func (state *n8nImportState) chooseNodes() {
	for _, node := range state.export.Nodes {
		role := state.roleOf(node.Type)
		switch {
		case node.Disabled:
			state.addFinding(state.nodePart(node, false), "is disabled and was skipped")
		case role == n8nRoleChatModel:
			state.addChatModel(node)
		case state.isTriggerRole(role) && state.triggerFound:
			reason := fmt.Sprintf("only one trigger is supported; %q was skipped", state.displayName(node.Name))
			state.addFinding(state.nodePart(node, false), reason)
		default:
			state.keepNode(node, role)
		}
	}
}

// isTriggerRole says whether a role is one of the three trigger roles.
func (state *n8nImportState) isTriggerRole(role string) bool {
	return role == n8nRoleScheduleTrigger || role == n8nRoleWebhookTrigger || role == n8nRoleManualTrigger
}

// keepNode gives a node its id and remembers it.
func (state *n8nImportState) keepNode(node n8nImportNode, role string) {
	nodeID := AdoptNodeID(state.displayName(node.Name), state.usedIDs)
	state.usedIDs[nodeID] = true
	kept := n8nKeptNode{Node: node, ID: nodeID}
	state.keptNodes = append(state.keptNodes, kept)
	if _, nameTaken := state.keptByName[node.Name]; !nameTaken {
		state.keptByName[node.Name] = kept
		state.idByName[node.Name] = nodeID
	}
	if state.isTriggerRole(role) {
		state.triggerFound = true
	}
}

// addChatModel remembers a chat model node; the first node of a name wins.
func (state *n8nImportState) addChatModel(node n8nImportNode) {
	if _, nameTaken := state.chatModels[node.Name]; !nameTaken {
		state.chatModels[node.Name] = node
	}
}

// nodePart is the finding text that names a node: `node "Name"`, or `node "Name" (type)` when withType is true.
func (state *n8nImportState) nodePart(node n8nImportNode, withType bool) string {
	if withType {
		return fmt.Sprintf(`node %q (%s)`, state.displayName(node.Name), state.displayName(node.Type))
	}
	return fmt.Sprintf(`node %q`, state.displayName(node.Name))
}

// attachChatModels links each chat model node to the chain it feeds (R13): the first linked model wins.
func (state *n8nImportState) attachChatModels(arrows []n8nImportConnection) {
	for _, arrow := range arrows {
		model, isModel := state.chatModels[arrow.Source]
		chain, isChain := state.keptByName[arrow.Target]
		if arrow.Type != n8nImportAIModelType || !isModel || !isChain || state.roleOf(chain.Node.Type) != n8nRoleChain {
			continue
		}
		if _, alreadyLinked := state.modelByChain[arrow.Target]; !alreadyLinked {
			state.modelByChain[arrow.Target] = model
		}
		state.usedModels[arrow.Source] = true
	}
	for _, node := range state.export.Nodes {
		if _, isModel := state.chatModels[node.Name]; isModel && !state.usedModels[node.Name] {
			state.addFinding(state.nodePart(node, true), "is a chat model that is not linked to a chain and was not imported")
			state.usedModels[node.Name] = true
		}
	}
}

// mapKeptNodes maps every kept node to a spec node by the reverse table.
func (state *n8nImportState) mapKeptNodes() {
	for _, kept := range state.keptNodes {
		specNode := state.mapNodeByRole(kept, state.roleOf(kept.Node.Type))
		state.addRetryPolicy(kept, &specNode)
		state.workflow.Spec.Nodes = append(state.workflow.Spec.Nodes, specNode)
	}
}

// mapNodeByRole builds the spec node of one table row.
func (state *n8nImportState) mapNodeByRole(kept n8nKeptNode, role string) designmodels.SpecNode {
	switch role {
	case n8nRoleScheduleTrigger:
		return state.mapScheduleTrigger(kept)
	case n8nRoleWebhookTrigger:
		return state.mapSimpleTrigger(kept, designmodels.SpecTriggerWebhook)
	case n8nRoleManualTrigger:
		return state.mapSimpleTrigger(kept, designmodels.SpecTriggerManual)
	case n8nRoleConnector:
		return state.mapConnectorNode(kept)
	case n8nRoleHTTP:
		return state.mapHTTPNode(kept)
	case n8nRoleChain:
		return state.mapChainNode(kept)
	}
	return state.mapNodeByLocalRole(kept, role)
}

// n8nLocalNodeKinds maps local roles to a plain spec node kind without extra mapping logic.
var n8nLocalNodeKinds = map[string]string{
	n8nRoleBranch:         designmodels.NodeKindBranch,
	n8nRoleLoop:           designmodels.NodeKindMap,
	n8nRolePlainTransform: designmodels.NodeKindTransform,
}

// mapNodeByLocalRole builds the spec node of the table rows that need no call to a service or connector.
func (state *n8nImportState) mapNodeByLocalRole(kept n8nKeptNode, role string) designmodels.SpecNode {
	if kind, found := n8nLocalNodeKinds[role]; found {
		return designmodels.SpecNode{ID: kept.ID, Kind: kind}
	}
	switch role {
	case n8nRoleCode:
		return state.mapTransformNode(kept, "the code body is not imported")
	case n8nRoleFilter:
		return state.mapTransformNode(kept, "")
	case n8nRoleWait:
		return state.mapWaitNode(kept)
	case n8nRoleDataTable:
		return state.mapDataTableNode(kept)
	case n8nRoleRSS:
		return state.mapRSSNode(kept)
	case n8nRoleLimit:
		return state.mapLimitNode(kept)
	case n8nRoleAggregate:
		return state.mapAggregateNode(kept)
	case n8nRoleRemoveDuplicates:
		return state.mapRemoveDuplicatesNode(kept)
	}
	return state.mapUnknownNode(kept)
}

// readTextParameter returns a string parameter of a node, redacted. A missing parameter gives "".
// An n8n expression is untrusted data (R26): it gives "" and a finding.
func (state *n8nImportState) readTextParameter(node n8nImportNode, key string) string {
	return state.readTextFromMap(node, node.Parameters, key)
}

// readTextFromMap is readTextParameter for a map that sits inside the node's parameters.
func (state *n8nImportState) readTextFromMap(node n8nImportNode, values map[string]any, key string) string {
	text, isText := values[key].(string)
	if !isText {
		return ""
	}
	literal, isLiteral := n8nLiteral(text)
	if !isLiteral {
		state.addExpressionFinding(node, key)
		return ""
	}
	return state.redact(strings.TrimSpace(literal))
}

// addExpressionFinding says a parameter was an n8n expression and was not imported (R26).
func (state *n8nImportState) addExpressionFinding(node n8nImportNode, key string) {
	part := fmt.Sprintf(`%s of node %q`, key, state.displayName(node.Name))
	state.addFinding(part, "is an n8n expression and was not imported")
}

// readWholeNumber returns a number that is a whole number from 1 up to a sane limit.
func readWholeNumber(value any) (int, bool) {
	number, isNumber := value.(float64)
	if !isNumber || number != float64(int(number)) || number < 1 || number > n8nImportLargestNumber {
		return 0, false
	}
	return int(number), true
}

// asN8nMap returns the value as a JSON object, or an empty map when it is not one.
func asN8nMap(value any) map[string]any {
	object, isObject := value.(map[string]any)
	if !isObject {
		return map[string]any{}
	}
	return object
}

// adoptSnakeCase writes camelCase and spaced text in snake case: "getAll" becomes "get_all".
func adoptSnakeCase(text string) string {
	spaced := strings.Builder{}
	var previous rune
	for _, character := range text {
		isUpper := character >= 'A' && character <= 'Z'
		previousIsLowerOrDigit := (previous >= 'a' && previous <= 'z') || (previous >= '0' && previous <= '9')
		if isUpper && previousIsLowerOrDigit {
			spaced.WriteRune(' ')
		}
		spaced.WriteRune(character)
		previous = character
	}
	return adoptSnakeWords(spaced.String())
}

// --- Triggers (rows 1–3) ---

// mapSimpleTrigger maps a webhook or manual trigger node.
func (state *n8nImportState) mapSimpleTrigger(kept n8nKeptNode, triggerType string) designmodels.SpecNode {
	state.workflow.Spec.Trigger = designmodels.SpecTrigger{Type: triggerType}
	return designmodels.SpecNode{ID: kept.ID, Kind: designmodels.NodeKindTrigger}
}

// mapScheduleTrigger maps a schedule trigger to cron or every (R09).
func (state *n8nImportState) mapScheduleTrigger(kept n8nKeptNode) designmodels.SpecNode {
	trigger := designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule}
	interval := state.firstScheduleInterval(kept.Node)
	field := state.readTextFromMap(kept.Node, interval, "field")
	switch field {
	case "cronExpression":
		trigger.Cron = adoptCronFromN8n(state.readTextFromMap(kept.Node, interval, "expression"))
	case shared.TimeUnitMinutes, shared.TimeUnitHours, "days":
		trigger.Every = adoptEveryFromN8n(field, interval[field+"Interval"])
	}
	if trigger.Cron == "" && trigger.Every == "" {
		trigger.Every = n8nImportDefaultEvery
		state.addAssumption("trigger.every", n8nImportDefaultEvery)
		state.addFinding(state.nodePart(kept.Node, true), "the schedule rule is not supported; every 24h was assumed ("+state.describeScheduleField(field)+")")
	}
	state.workflow.Spec.Trigger = trigger
	return designmodels.SpecNode{ID: kept.ID, Kind: designmodels.NodeKindTrigger}
}

// describeScheduleField names the rule field in a finding, or says there was none.
func (state *n8nImportState) describeScheduleField(field string) string {
	if field == "" {
		return "no usable field"
	}
	return "field " + field
}

// firstScheduleInterval returns the first entry of rule.interval, or an empty map.
func (state *n8nImportState) firstScheduleInterval(node n8nImportNode) map[string]any {
	rule := asN8nMap(node.Parameters["rule"])
	intervals, _ := rule["interval"].([]any)
	if len(intervals) == 0 {
		return map[string]any{}
	}
	return asN8nMap(intervals[0])
}

// adoptCronFromN8n turns an n8n cron expression into a 5-field cron: a 6-field one whose first field is 0 loses it.
func adoptCronFromN8n(expression string) string {
	fields := strings.Fields(expression)
	if len(fields) == 6 && fields[0] == "0" {
		fields = fields[1:]
	}
	return strings.Join(fields, " ")
}

// adoptEveryFromN8n turns an interval field and its number into an every value like 15m, 2h or 48h. "" when unusable.
func adoptEveryFromN8n(field string, value any) string {
	number, isWhole := readWholeNumber(value)
	if !isWhole {
		return ""
	}
	switch field {
	case shared.TimeUnitMinutes:
		return fmt.Sprintf("%dm", number)
	case shared.TimeUnitHours:
		return fmt.Sprintf("%dh", number)
	}
	return fmt.Sprintf("%dh", number*24)
}

// --- Actions (rows 4, 5, 15) ---

// mapConnectorNode maps a gmail, google sheets, slack or X node (row 4).
func (state *n8nImportState) mapConnectorNode(kept n8nKeptNode) designmodels.SpecNode {
	connectorKey, _ := state.findConnectorKey(kept.Node.Type)
	operation := adoptSnakeCase(state.readTextParameter(kept.Node, "operation"))
	specNode := designmodels.SpecNode{ID: kept.ID, Kind: designmodels.NodeKindAction}
	if operation == "" {
		operation = n8nImportUnknownName
		state.addAssumption("nodes."+kept.ID+".uses", "mcp:"+connectorKey+"/"+operation)
	}
	specNode.Uses = "mcp:" + connectorKey + "/" + operation
	state.setEffectsFromRead(&specNode, isAdoptReadOperation(operation))
	return specNode
}

// isAdoptReadOperation says whether a snake case operation only reads.
func isAdoptReadOperation(operation string) bool {
	for _, readOperation := range adoptReadOperations {
		if operation == readOperation {
			return true
		}
	}
	return false
}

// setEffectsFromRead sets effects read, or external_write (assumed) when the node is not clearly a read (R10).
func (state *n8nImportState) setEffectsFromRead(specNode *designmodels.SpecNode, isRead bool) {
	if isRead {
		specNode.Effects = designmodels.NodeEffectRead
		return
	}
	specNode.Effects = designmodels.NodeEffectExternalWrite
	state.addAssumption("nodes."+specNode.ID+".effects", designmodels.NodeEffectExternalWrite)
}

// mapHTTPNode maps an HTTP request node (row 5).
func (state *n8nImportState) mapHTTPNode(kept n8nKeptNode) designmodels.SpecNode {
	method := adoptSnakeCase(state.readTextParameter(kept.Node, "method"))
	specNode := designmodels.SpecNode{ID: kept.ID, Kind: designmodels.NodeKindAction}
	if method == "" {
		method = n8nImportDefaultMethod
		state.addAssumption("nodes."+kept.ID+".uses", "mcp:http/"+method)
	}
	specNode.Uses = "mcp:http/" + method
	// A method that is an n8n expression is not clearly a read, so it fails closed (R10, E42).
	rawMethod, _ := kept.Node.Parameters["method"].(string)
	_, methodIsLiteral := n8nLiteral(rawMethod)
	state.setEffectsFromRead(&specNode, methodIsLiteral && (method == "get" || method == "head"))
	specNode.DataEgress = state.readHostOfURL(kept.Node)
	return specNode
}

// readHostOfURL returns the host of a literal url parameter as data_egress, never a password, port or path.
func (state *n8nImportState) readHostOfURL(node n8nImportNode) []string {
	urlText := state.readTextParameter(node, "url")
	if urlText == "" {
		return nil
	}
	parsed, err := url.Parse(urlText)
	if err != nil || parsed.Hostname() == "" {
		state.addFinding(state.nodePart(node, true), "the URL is not a plain address with a host")
		return nil
	}
	return []string{parsed.Hostname()}
}

// mapUnknownNode maps a node type Forge does not know to a dangerous action (row 15).
func (state *n8nImportState) mapUnknownNode(kept n8nKeptNode) designmodels.SpecNode {
	typeName := kept.Node.Type
	lastPart := typeName[strings.LastIndex(typeName, ".")+1:]
	name := adoptSnakeCase(state.redact(lastPart))
	if name == "" {
		name = n8nImportUnknownName
	}
	specNode := designmodels.SpecNode{ID: kept.ID, Kind: designmodels.NodeKindAction, Uses: "mcp:n8n/" + name}
	state.addAssumption("nodes."+kept.ID+".uses", specNode.Uses)
	state.setEffectsFromRead(&specNode, false)
	state.addFinding(state.nodePart(kept.Node, true), "node type "+state.displayName(typeName)+" is not known to Forge")
	return specNode
}

// mapRSSNode maps an rssFeedRead node to the feed.read block when its url is a plain address.
func (state *n8nImportState) mapRSSNode(kept n8nKeptNode) designmodels.SpecNode {
	urlText := state.readTextParameter(kept.Node, "url")
	specNode := designmodels.SpecNode{ID: kept.ID, Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead}
	if urlText != "" {
		specNode.Block = "feed.read"
		specNode.Settings = map[string]any{"url": urlText}
	}
	return specNode
}

// mapLimitNode maps a limit node to the list.limit block when maxItems is a whole number.
func (state *n8nImportState) mapLimitNode(kept n8nKeptNode) designmodels.SpecNode {
	specNode := designmodels.SpecNode{ID: kept.ID, Kind: designmodels.NodeKindTransform}
	maxItems, isWhole := readWholeNumber(kept.Node.Parameters["maxItems"])
	if !isWhole {
		return specNode
	}
	settings := map[string]any{"max": maxItems}
	if keep, _ := kept.Node.Parameters["keep"].(string); keep == "lastItems" {
		settings["from_end"] = true
	}
	specNode.Block = "list.limit"
	specNode.Settings = settings
	return specNode
}

// mapAggregateNode maps an aggregateAllItemData node to the list.combine block.
func (state *n8nImportState) mapAggregateNode(kept n8nKeptNode) designmodels.SpecNode {
	specNode := designmodels.SpecNode{ID: kept.ID, Kind: designmodels.NodeKindTransform}
	if state.readTextParameter(kept.Node, "aggregate") != "aggregateAllItemData" {
		return specNode
	}
	specNode.Block = "list.combine"
	specNode.Settings = map[string]any{"unique": false}
	return specNode
}

// mapRemoveDuplicatesNode maps a removeDuplicates node to the list.new_only block with the dedupe key.
func (state *n8nImportState) mapRemoveDuplicatesNode(kept n8nKeptNode) designmodels.SpecNode {
	specNode := designmodels.SpecNode{ID: kept.ID, Kind: designmodels.NodeKindTransform}
	rawValue, _ := kept.Node.Parameters["dedupeValue"].(string)
	key := parseDedupeKey(rawValue)
	if key == "" {
		return specNode
	}
	specNode.Block = "list.new_only"
	specNode.Settings = map[string]any{"key": key}
	return specNode
}

// parseDedupeKey reads the key out of an n8n expression like ={{ $json["link"] }}.
func parseDedupeKey(value string) string {
	start := strings.Index(value, "$json[")
	if start < 0 {
		return ""
	}
	rest := value[start+len("$json["):]
	end := strings.Index(rest, "]")
	if end < 0 {
		return ""
	}
	var key string
	if err := json.Unmarshal([]byte(strings.TrimSpace(rest[:end])), &key); err == nil {
		return key
	}
	return strings.Trim(strings.TrimSpace(rest[:end]), `"'`)
}

// --- Transform, wait, store (rows 8, 9, 10, 11, 13) ---

// mapTransformNode maps a code or filter node to a transform marked assumed. A blank finding text adds no finding.
func (state *n8nImportState) mapTransformNode(kept n8nKeptNode, findingReason string) designmodels.SpecNode {
	state.addAssumption("nodes."+kept.ID+".kind", designmodels.NodeKindTransform)
	if findingReason != "" {
		state.addFinding(state.nodePart(kept.Node, true), findingReason)
	}
	return designmodels.SpecNode{ID: kept.ID, Kind: designmodels.NodeKindTransform}
}

// mapDataTableNode maps a data table node to a store that writes (row 11).
func (state *n8nImportState) mapDataTableNode(kept n8nKeptNode) designmodels.SpecNode {
	state.addAssumption("nodes."+kept.ID+".effects", designmodels.NodeEffectWrite)
	return designmodels.SpecNode{ID: kept.ID, Kind: designmodels.NodeKindStore, Effects: designmodels.NodeEffectWrite}
}

// mapWaitNode maps a wait node to a human gate or a timed wait (rows 9 and 10).
func (state *n8nImportState) mapWaitNode(kept n8nKeptNode) designmodels.SpecNode {
	if state.readTextParameter(kept.Node, "resume") == "webhook" {
		state.addAssumption("nodes."+kept.ID+".human.channel", n8nImportHumanChannel)
		return designmodels.SpecNode{ID: kept.ID, Kind: designmodels.NodeKindHuman, Human: &designmodels.HumanGate{Channel: n8nImportHumanChannel}}
	}
	specNode := designmodels.SpecNode{ID: kept.ID, Kind: designmodels.NodeKindWait, Timeout: state.readWaitTimeout(kept.Node)}
	if specNode.Timeout == "" {
		state.addFinding(state.nodePart(kept.Node, true), "set how long to wait")
	}
	return specNode
}

// readWaitTimeout turns amount and unit into a duration like 30s, 5m, 3h or 48h. "" when they are not usable.
func (state *n8nImportState) readWaitTimeout(node n8nImportNode) string {
	if text, isText := node.Parameters["amount"].(string); isText {
		if _, isLiteral := n8nLiteral(text); !isLiteral {
			state.addExpressionFinding(node, "amount")
		}
	}
	amount, isWhole := readWholeNumber(node.Parameters["amount"])
	if !isWhole {
		return ""
	}
	switch state.readTextParameter(node, "unit") {
	case "seconds":
		return fmt.Sprintf("%ds", amount)
	case shared.TimeUnitMinutes:
		return fmt.Sprintf("%dm", amount)
	case shared.TimeUnitHours:
		return fmt.Sprintf("%dh", amount)
	case "days":
		return fmt.Sprintf("%dh", amount*24)
	}
	return ""
}

// --- Retry (R12) ---

// addRetryPolicy turns retryOnFail into a fixed-backoff retry, marked assumed.
func (state *n8nImportState) addRetryPolicy(kept n8nKeptNode, specNode *designmodels.SpecNode) {
	if !kept.Node.RetryOnFail {
		return
	}
	maxTries, isWhole := readWholeNumber(kept.Node.MaxTries)
	if !isWhole || maxTries > n8nImportLargestMaxTries {
		maxTries = n8nImportDefaultMaxTries
	}
	specNode.Retry = &designmodels.RetryPolicy{On: []string{"429", "5xx", "timeout"}, Max: maxTries, Backoff: designmodels.RetryBackoffFixed}
	state.addAssumption("nodes."+kept.ID+".retry", fmt.Sprintf("on 429, 5xx, timeout; max %d; backoff fixed", maxTries))
}

// --- LLM chain (rows 6 and 7, R13) ---

// mapChainNode maps a chain node: prompt file, output schema and the linked Anthropic model.
func (state *n8nImportState) mapChainNode(kept n8nKeptNode) designmodels.SpecNode {
	promptPath := adoptPromptsFolder + "/" + kept.ID + ".md"
	schemaName := design.SchemaTypeName(kept.ID + "_output")
	specNode := designmodels.SpecNode{
		ID: kept.ID, Kind: designmodels.NodeKindLLM, Prompt: promptPath, Out: designmodels.NodeOutput{Schema: schemaName},
		Model: state.readLinkedModelName(kept),
	}
	state.workflow.Prompts = append(state.workflow.Prompts, adoptmodels.AdoptPrompt{NodeID: kept.ID, Path: promptPath, Text: state.readChainPromptText(kept, promptPath)})
	if state.workflow.Spec.Schemas == nil {
		state.workflow.Spec.Schemas = map[string]designmodels.JSONSchemaSubset{}
	}
	state.workflow.Spec.Schemas[schemaName] = objectWithText(designmodels.JSONSchemaSubset{Type: shared.SchemaTypeString})
	state.addAssumption("nodes."+kept.ID+".out.schema", schemaName)
	return specNode
}

// objectWithText puts a text schema into an object with the one required field "text", because the build accepts only
// an object as the answer of an llm node. An n8n chain answers in the same shape.
func objectWithText(textSchema designmodels.JSONSchemaSubset) designmodels.JSONSchemaSubset {
	return designmodels.JSONSchemaSubset{
		Type:       shared.SchemaTypeObject,
		Required:   []string{adoptAnswerTextField},
		Properties: map[string]designmodels.JSONSchemaSubset{adoptAnswerTextField: textSchema},
	}
}

// readChainPromptText returns the prompt to write: the node's text when promptType is define, else the placeholder.
func (state *n8nImportState) readChainPromptText(kept n8nKeptNode, promptPath string) string {
	if state.readTextParameter(kept.Node, "promptType") == n8nImportPromptTypeDefine {
		if text := state.readTextParameter(kept.Node, "text"); text != "" {
			return text
		}
	}
	state.addAssumption("nodes."+kept.ID+".prompt", promptPath)
	state.addFinding(state.nodePart(kept.Node, true), "took its prompt from the previous node; write the prompt in "+promptPath)
	return n8nImportPlaceholderText
}

// readLinkedModelName returns the model of the Anthropic chat model linked to a chain. Other providers leave it blank.
func (state *n8nImportState) readLinkedModelName(kept n8nKeptNode) string {
	modelNode, isLinked := state.modelByChain[kept.Node.Name]
	if !isLinked {
		state.addFinding(state.nodePart(kept.Node, true), "has no chat model linked; the model was left blank")
		return ""
	}
	if modelNode.Type != state.catalog.Nodes[n8n.N8nCatalogKeyAnthropicChatModel].Type {
		state.addFinding(state.nodePart(modelNode, true), "is not an Anthropic chat model; the model of the chain was left blank")
		return ""
	}
	if modelObject, isObject := modelNode.Parameters["model"].(map[string]any); isObject {
		return state.readTextFromMap(modelNode, modelObject, "value")
	}
	return state.readTextParameter(modelNode, "model")
}

// --- Edges (R08, R11) ---

// mapEdges turns main connections into edges, the error output into on_fail, and reports what it drops (R11).
func (state *n8nImportState) mapEdges(arrows []n8nImportConnection) {
	outputCounts := countN8nMainOutputs(arrows)
	for _, arrow := range arrows {
		switch arrow.Type {
		case buildmodels.N8nConnectionMain:
			state.mapMainArrow(arrow, outputCounts[arrow.Source])
		case n8nImportAIModelType:
			state.checkModelArrow(arrow)
		default:
			state.dropArrow(arrow, fmt.Sprintf("the connection type %s is not imported", state.displayName(arrow.Type)))
		}
	}
}

// countN8nMainOutputs counts the main outputs of each source node (the highest output index plus one).
func countN8nMainOutputs(arrows []n8nImportConnection) map[string]int {
	counts := map[string]int{}
	for _, arrow := range arrows {
		if arrow.Type == buildmodels.N8nConnectionMain && arrow.Output+1 > counts[arrow.Source] {
			counts[arrow.Source] = arrow.Output + 1
		}
	}
	return counts
}

// mapMainArrow adds one edge, or an error route, or drops the arrow with a finding.
func (state *n8nImportState) mapMainArrow(arrow n8nImportConnection, outputCount int) {
	source, sourceKept := state.keptByName[arrow.Source]
	target, targetKept := state.keptByName[arrow.Target]
	if !sourceKept {
		state.dropArrow(arrow, "the source node is unknown, disabled or skipped")
		return
	}
	if !targetKept {
		state.dropArrow(arrow, "the target node is unknown, disabled or skipped")
		return
	}
	isBranch := state.roleOf(source.Node.Type) == n8nRoleBranch
	isErrorOutput := source.Node.OnError == n8nImportContinueOnError && isBranchErrorOutputOutput(source.Node.OnError, isBranch, outputCount, arrow.Output)
	if isErrorOutput {
		state.routeErrorOutput(source.ID, target.ID, arrow)
		return
	}
	state.workflow.Spec.Edges = append(state.workflow.Spec.Edges, [2]string{source.ID, target.ID})
}

// isBranchErrorOutputOutput reports whether a main arrow is the node's error output. A non-branch node with
// onError continueErrorOutput has its normal output first and the error output last (outputCount >= 2). An if node
// (branch) has two normal outputs (true at 0, false at 1), so its error output is the fixed index 2.
func isBranchErrorOutputOutput(onError string, isBranch bool, outputCount int, output int) bool {
	if onError != n8nImportContinueOnError {
		return false
	}
	if isBranch {
		return outputCount >= 3 && output == 2
	}
	return outputCount >= 2 && output == outputCount-1
}

// routeErrorOutput sets on_fail to route(<target>) on the source node. Only the first target of the output is used.
func (state *n8nImportState) routeErrorOutput(sourceID string, targetID string, arrow n8nImportConnection) {
	for index := range state.workflow.Spec.Nodes {
		node := &state.workflow.Spec.Nodes[index]
		if node.ID != sourceID {
			continue
		}
		if node.OnFail != "" {
			state.dropArrow(arrow, "only one error route is supported")
			return
		}
		node.OnFail = "route(" + targetID + ")"
	}
}

// checkModelArrow reports an ai_languageModel arrow that did not attach a model to a chain.
func (state *n8nImportState) checkModelArrow(arrow n8nImportConnection) {
	model, isModel := state.chatModels[arrow.Source]
	chainModel, isLinked := state.modelByChain[arrow.Target]
	if isModel && isLinked && chainModel.Name == model.Name {
		return
	}
	state.dropArrow(arrow, "only one chat model per chain is imported, and it must feed a chain")
}

// dropArrow records a connection that was not imported.
func (state *n8nImportState) dropArrow(arrow n8nImportConnection, reason string) {
	part := fmt.Sprintf(`connection %q → %q`, state.displayName(arrow.Source), state.displayName(arrow.Target))
	state.addFinding(part, reason)
}

// addManualTriggerWhenMissing adds trigger node manual_trigger when the file has none (R08).
func (state *n8nImportState) addManualTriggerWhenMissing() {
	if state.triggerFound {
		return
	}
	triggerID := AdoptNodeID(adoptManualTriggerName, state.usedIDs)
	state.usedIDs[triggerID] = true
	state.workflow.Spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual}
	state.workflow.Assumptions = append([]intakemodels.Assumption{{Slot: "spec.trigger.type", Value: designmodels.SpecTriggerManual, Assumed: true}}, state.workflow.Assumptions...)

	hasIncomingEdge := map[string]bool{}
	for _, edge := range state.workflow.Spec.Edges {
		hasIncomingEdge[edge[1]] = true
	}
	// A node reached only by an error route is not a root: it must not run on every run.
	for _, node := range state.workflow.Spec.Nodes {
		if strings.HasPrefix(node.OnFail, "route(") {
			hasIncomingEdge[strings.TrimSuffix(strings.TrimPrefix(node.OnFail, "route("), ")")] = true
		}
	}
	rootEdges := [][2]string{}
	for _, node := range state.workflow.Spec.Nodes {
		if !hasIncomingEdge[node.ID] {
			rootEdges = append(rootEdges, [2]string{triggerID, node.ID})
		}
	}
	triggerNode := designmodels.SpecNode{ID: triggerID, Kind: designmodels.NodeKindTrigger}
	state.workflow.Spec.Nodes = append([]designmodels.SpecNode{triggerNode}, state.workflow.Spec.Nodes...)
	state.workflow.Spec.Edges = append(rootEdges, state.workflow.Spec.Edges...)
}
