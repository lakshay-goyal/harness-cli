package n8n

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"harness_cli/compile-target/blocks"
	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// The files an n8n compile writes, and the names and limits its workflow uses.
const (
	N8nReportPath       = "n8n/compile-report.json"
	N8nLabelPath        = "n8n/forge_workflow.json"
	N8nWorkflowPath     = "n8n/workflow.json"
	N8nMockWorkflowPath = "n8n/workflow.mock.json"
	n8nTriggerName      = "Trigger"
	n8nModelNameSuffix  = " model"
	n8nCredentialPrefix = "forge "
	n8nSampleMaxDepth   = 8
)

// Keys of the node-type catalog entries the target looks up; the catalog check requires all of them.
const (
	N8nCatalogKeyScheduleTrigger    = "schedule_trigger"
	N8nCatalogKeyWebhook            = "webhook"
	N8nCatalogKeyManualTrigger      = "manual_trigger"
	N8nCatalogKeyHTTPRequest        = "http_request"
	N8nCatalogKeyCode               = "code"
	N8nCatalogKeyWait               = "wait"
	N8nCatalogKeyLLMChain           = "llm_chain"
	N8nCatalogKeyAnthropicChatModel = "anthropic_chat_model"
	N8nCatalogKeyDataTable          = "data_table"
)

// The HTTP methods the target writes.
const (
	n8nHTTPMethodGet  = "GET"
	n8nHTTPMethodPost = "POST"
)

// Layout of the visual editor canvas: node (depth, row) sits at (start + step * depth, start + step * row).
const (
	n8nPositionStartX   = 250
	n8nPositionStepX    = 250
	n8nPositionStartY   = 300
	n8nPositionStepY    = 300
	n8nModelNodeOffsetY = 150
	n8nBeforeNodeOffset = 150
	n8nSampleStatusCode = 200
)

// Notes the report gives for the trigger, the time zone, verification and secrets.
const (
	n8nNoteWebhookActive = "n8n serves this path only while the workflow is active"
	n8nNoteNoTimezone    = "no time zone in the spec or intent; n8n will use its instance time zone"
	n8nNoteNotVerified   = "Forge builds this n8n workflow directly; forge simulate checks its import and test copy in the pinned n8n container; Node L1-L4 verification does not run on n8n"
	n8nNoteWaitSetup     = "set how long to wait in n8n"
	n8nNoteChooseModel   = "choose a model in the model node"
	n8nNoteStoreSetup    = "choose the data table and the operation in n8n"
)

// n8nTarget turns a workflow spec into an importable n8n workflow, a mock copy and a compile report.
type n8nTarget struct {
	catalog  buildmodels.N8nNodeTypeCatalog
	hashSpec func(*designmodels.WorkflowSpec) (string, error)
}

// n8nMappedNode is one spec node after mapping: its n8n node, an optional chat-model sub-node, an optional helper
// node that runs just before the main node (it takes the step's inputs) and its report entry.
type n8nMappedNode struct {
	mainNode   buildmodels.N8nNode
	modelNode  *buildmodels.N8nNode
	beforeNode *buildmodels.N8nNode
	afterNode  *buildmodels.N8nNode
	report     buildmodels.N8nNodeReport
}

// NewTarget builds the n8n compile target from the embedded node-type catalog.
// hashSpec is S05's SpecService.SpecHash.
func NewTarget(nodeTypesJSON []byte, hashSpec func(*designmodels.WorkflowSpec) (string, error)) (types.CompileTarget, error) {
	if hashSpec == nil {
		return nil, sharederrors.NewErrInvalidInput("hashSpec", "the n8n target needs a function that hashes a spec")
	}
	catalog, err := DecodeN8nCatalog(nodeTypesJSON)
	if err != nil {
		return nil, err
	}
	return &n8nTarget{catalog: catalog, hashSpec: hashSpec}, nil
}

// Name returns "n8n".
func (target *n8nTarget) Name() string {
	return buildmodels.CompileTargetN8n
}

// CheckSpec lists every part of the spec this target cannot build, in a fixed order.
func (target *n8nTarget) CheckSpec(spec *designmodels.WorkflowSpec, _ *intakemodels.IntentContract) []designmodels.SpecValidationProblem {
	return findN8nUnsupported(spec)
}

// Compile writes n8n/compile-report.json, n8n/workflow.json, n8n/workflow.mock.json and n8n/forge_workflow.json into out.
func (target *n8nTarget) Compile(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, out types.FileStore) (buildmodels.CompileResult, error) {
	// 1. A missing spec is a bug in the caller.
	if spec == nil {
		return buildmodels.CompileResult{}, sharederrors.NewErrInvalidInput("spec", "there is no spec to compile")
	}
	// 2. Refuse what CheckSpec reports, listing every reason; nothing is written.
	if problemTexts := n8nProblemTexts(findN8nUnsupported(spec)); len(problemTexts) > 0 {
		return buildmodels.CompileResult{}, builderrors.NewErrN8nConstructsUnsupported(problemTexts)
	}
	// 3. Hash the spec: the hash goes into the report and the result.
	specHash, err := target.hashSpec(spec)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 4. From here on the product is written from a copy of the spec whose model names are real model ids.
	spec, err = definitions.SpecForProduct(spec, target.Name())
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 5. Map every spec node to its n8n node, then connect and place them.
	triggerNode := findN8nTriggerNode(spec)
	mappedNodes, err := target.mapEveryNode(spec, triggerNode)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	workflow := target.assembleWorkflow(spec, intent, triggerNode.ID, mappedNodes)
	// 6. Build the files in memory: report, import file, mock file with pinned data, and the label of the product.
	report := target.buildReport(spec, intent, specHash, mappedNodes, workflow)
	mockWorkflow := addN8nPinData(workflow, spec, mappedNodes)
	label := n8nProductLabel{SchemaVersion: currentN8nLabelVersion, Framework: target.Name(), SpecID: spec.ID, SpecHash: specHash}
	// 7. Write them.
	if err := writeN8nFiles(out, label, report, workflow, mockWorkflow, spec); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 8. Say what was written.
	return buildN8nCompileResult(spec, specHash, out.RootDirectory()), nil
}

// findN8nTriggerNode returns the spec node of kind trigger, else a synthesized one named "Trigger".
func findN8nTriggerNode(spec *designmodels.WorkflowSpec) designmodels.SpecNode {
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindTrigger {
			return node
		}
	}
	return designmodels.SpecNode{ID: n8nTriggerName, Kind: designmodels.NodeKindTrigger}
}

// mapEveryNode maps the trigger first, then every other spec node in spec order.
func (target *n8nTarget) mapEveryNode(spec *designmodels.WorkflowSpec, triggerNode designmodels.SpecNode) ([]n8nMappedNode, error) {
	triggerMapped, err := target.mapN8nTrigger(spec, triggerNode)
	if err != nil {
		return nil, err
	}
	mappedNodes := []n8nMappedNode{triggerMapped}
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindTrigger {
			continue
		}
		mapped, err := target.mapN8nSpecNode(spec, node)
		if err != nil {
			return nil, err
		}
		mappedNodes = append(mappedNodes, mapped)
	}
	return mappedNodes, nil
}

// mapN8nTrigger maps the top-level trigger (rows 1 to 3 of the mapping table).
func (target *n8nTarget) mapN8nTrigger(spec *designmodels.WorkflowSpec, triggerNode designmodels.SpecNode) (n8nMappedNode, error) {
	if triggerNode.Block != "" {
		return target.mapN8nBlockNode(spec, triggerNode, "Trigger")
	}
	entry := target.catalog.Nodes[N8nCatalogKeyManualTrigger]
	parameters := map[string]any{}
	notes := []string{}
	webhookID := ""
	switch spec.Trigger.Type {
	case designmodels.SpecTriggerSchedule:
		entry = target.catalog.Nodes[N8nCatalogKeyScheduleTrigger]
		parameters["rule"] = map[string]any{"interval": []any{
			map[string]any{"field": "cronExpression", "expression": spec.Trigger.Cron},
		}}
	case designmodels.SpecTriggerWebhook:
		entry = target.catalog.Nodes[N8nCatalogKeyWebhook]
		parameters = map[string]any{"path": spec.ID, "httpMethod": n8nHTTPMethodPost, "responseMode": "onReceived"}
		notes = append(notes, n8nNoteWebhookActive)
		webhookID = n8nUUIDFromText("forge-n8n-webhook:" + spec.ID)
	}
	node := newN8nNode(spec.ID, triggerNode.ID, entry, parameters)
	node.WebhookID = webhookID
	reportKind := designmodels.NodeKindTrigger
	return finishN8nNode(n8nMappedNode{mainNode: node}, triggerNode, reportKind, buildmodels.N8nNodeStatusMapped, notes), nil
}

// mapN8nSpecNode maps one non-trigger spec node by its kind (rows 4 to 10 of the mapping table).
func (target *n8nTarget) mapN8nSpecNode(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) (n8nMappedNode, error) {
	if node.Block != "" {
		return target.mapN8nBlockNode(spec, node, node.ID)
	}
	switch node.Kind {
	case designmodels.NodeKindAction:
		return target.mapN8nAction(spec, node), nil
	case designmodels.NodeKindLLM:
		return target.mapN8nLLM(spec, node), nil
	case designmodels.NodeKindWait:
		return target.mapN8nWait(spec, node), nil
	case designmodels.NodeKindHuman:
		return target.mapN8nHuman(spec, node), nil
	case designmodels.NodeKindStore:
		return target.mapN8nStore(spec, node), nil
	case designmodels.NodeKindCheck, designmodels.NodeKindTransform:
		return target.mapN8nCodeStub(spec, node), nil
	}
	// S05 already rejects unknown kinds (D02), so this is only a safe fallback.
	return target.mapN8nCodeStub(spec, node), nil
}

// mapN8nAction maps an action to the connector's own n8n node, or to an HTTP Request node.
func (target *n8nTarget) mapN8nAction(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) n8nMappedNode {
	connectorName, operation, _ := splitN8nConnectorUses(node.Uses)
	connector, isKnown := target.catalog.Connectors[connectorName]
	if !isKnown {
		method := n8nHTTPMethodPost
		if node.Effects == "" || node.Effects == designmodels.NodeEffectNone || node.Effects == designmodels.NodeEffectRead {
			method = n8nHTTPMethodGet
		}
		httpNode := newN8nNode(spec.ID, node.ID, target.catalog.Nodes[N8nCatalogKeyHTTPRequest], map[string]any{"method": method, "url": ""})
		note := "set the URL and authentication for " + connectorName + "/" + operation + " in n8n"
		return finishN8nNode(n8nMappedNode{mainNode: httpNode}, node, node.Kind, buildmodels.N8nNodeStatusNeedsSetup, []string{note})
	}
	connectorEntry := buildmodels.N8nNodeType{Type: connector.Type, TypeVersion: connector.TypeVersion, CredentialType: connector.CredentialType, Docs: connector.Docs}
	connectorNode := newN8nNode(spec.ID, node.ID, connectorEntry, map[string]any{})
	connectorNode.Credentials = newN8nCredential(connector.CredentialType, connectorName)
	note := "choose the " + operation + " operation of " + connectorName + " in n8n"
	return finishN8nNode(n8nMappedNode{mainNode: connectorNode}, node, node.Kind, buildmodels.N8nNodeStatusNeedsSetup, []string{note})
}

// mapN8nLLM maps an llm node to a chain node plus an Anthropic chat-model sub-node.
func (target *n8nTarget) mapN8nLLM(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) n8nMappedNode {
	chainParameters := map[string]any{"promptType": "define", "text": "Use the Forge prompt " + node.Prompt + " here."}
	chainNode := newN8nNode(spec.ID, node.ID, target.catalog.Nodes[N8nCatalogKeyLLMChain], chainParameters)
	notes := []string{"paste the prompt text of " + node.Prompt + " into the node"}
	modelParameters := map[string]any{}
	if node.Model != "" {
		modelParameters["model"] = node.Model
	} else {
		notes = append(notes, n8nNoteChooseModel)
	}
	modelEntry := target.catalog.Nodes[N8nCatalogKeyAnthropicChatModel]
	modelNode := newN8nNode(spec.ID, node.ID+n8nModelNameSuffix, modelEntry, modelParameters)
	modelNode.Credentials = newN8nCredential(modelEntry.CredentialType, "anthropic")
	mapped := n8nMappedNode{mainNode: chainNode, modelNode: &modelNode}
	return finishN8nNode(mapped, node, node.Kind, buildmodels.N8nNodeStatusNeedsSetup, notes)
}

// mapN8nCodeStub maps a check or transform node to a Code node that throws until the user writes the logic.
func (target *n8nTarget) mapN8nCodeStub(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) n8nMappedNode {
	rules := node.Rules
	if rules == nil {
		rules = []string{}
	}
	stub := "// Forge: write the " + node.Kind + " logic of node \"" + node.ID + "\" here (see spec.yaml).\n" +
		"const forgeRules = " + shared.JSONText(rules) + ";\n" +
		"throw new Error(\"Forge: node " + node.ID + " is not implemented in n8n yet\");"
	codeNode := newN8nNode(spec.ID, node.ID, target.catalog.Nodes[N8nCatalogKeyCode], map[string]any{"jsCode": stub})
	notes := []string{"write the " + node.Kind + " logic in the Code node; it throws until you do"}
	if node.Kind == designmodels.NodeKindCheck && node.OnFail != "" {
		notes = append(notes, "on failure the spec says: "+node.OnFail)
	}
	return finishN8nNode(n8nMappedNode{mainNode: codeNode}, node, node.Kind, buildmodels.N8nNodeStatusNeedsSetup, notes)
}

// mapN8nWait maps a wait node to a Wait node with the largest unit that divides the timeout exactly.
func (target *n8nTarget) mapN8nWait(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) n8nMappedNode {
	amount, unit, isKnown := splitN8nWaitDuration(node.Timeout)
	if !isKnown {
		waitNode := newN8nNode(spec.ID, node.ID, target.catalog.Nodes[N8nCatalogKeyWait], map[string]any{})
		return finishN8nNode(n8nMappedNode{mainNode: waitNode}, node, node.Kind, buildmodels.N8nNodeStatusNeedsSetup, []string{n8nNoteWaitSetup})
	}
	waitNode := newN8nNode(spec.ID, node.ID, target.catalog.Nodes[N8nCatalogKeyWait], map[string]any{"amount": amount, "unit": unit})
	return finishN8nNode(n8nMappedNode{mainNode: waitNode}, node, node.Kind, buildmodels.N8nNodeStatusMapped, nil)
}

// splitN8nWaitDuration turns a Go duration into whole days, hours, minutes or seconds; false when it cannot.
func splitN8nWaitDuration(timeout string) (int, string, bool) {
	duration, err := time.ParseDuration(strings.TrimSpace(timeout))
	if err != nil || duration <= 0 || duration%time.Second != 0 {
		return 0, "", false
	}
	units := []struct {
		name string
		size time.Duration
	}{{"days", 24 * time.Hour}, {shared.TimeUnitHours, time.Hour}, {shared.TimeUnitMinutes, time.Minute}, {"seconds", time.Second}}
	for _, unit := range units {
		if duration%unit.size == 0 {
			return int(duration / unit.size), unit.name, true
		}
	}
	return 0, "", false
}

// mapN8nHuman maps a human node to a Wait node that resumes by webhook.
func (target *n8nTarget) mapN8nHuman(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) n8nMappedNode {
	channel, timeout := "the approver", "no limit"
	if node.Human != nil && strings.TrimSpace(node.Human.Channel) != "" {
		channel = node.Human.Channel
	}
	if node.Human != nil && strings.TrimSpace(node.Human.Timeout) != "" {
		timeout = node.Human.Timeout
	}
	waitNode := newN8nNode(spec.ID, node.ID, target.catalog.Nodes[N8nCatalogKeyWait], map[string]any{"resume": "webhook"})
	note := "approval: send the resume URL to " + channel + "; the spec allows " + timeout
	return finishN8nNode(n8nMappedNode{mainNode: waitNode}, node, node.Kind, buildmodels.N8nNodeStatusNeedsSetup, []string{note})
}

// mapN8nStore maps a store node to a Data Table node.
func (target *n8nTarget) mapN8nStore(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) n8nMappedNode {
	tableNode := newN8nNode(spec.ID, node.ID, target.catalog.Nodes[N8nCatalogKeyDataTable], map[string]any{})
	return finishN8nNode(n8nMappedNode{mainNode: tableNode}, node, node.Kind, buildmodels.N8nNodeStatusNeedsSetup, []string{n8nNoteStoreSetup})
}

// mapN8nBlockNode maps one block node through the n8n block writer.
func (target *n8nTarget) mapN8nBlockNode(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, reportNodeID string) (n8nMappedNode, error) {
	writer, err := blocks.NewWriter("n8n")
	if err != nil {
		return n8nMappedNode{}, err
	}
	output := blocks.NewProductOutput("n8n")
	step := blocks.BlockStep{Spec: spec, Node: node, Framework: "n8n"}
	if err := writer.Write(step, output); err != nil {
		return n8nMappedNode{}, err
	}
	if len(output.N8nNodes) == 0 {
		return n8nMappedNode{}, builderrors.NewErrN8nConstructsUnsupported([]string{"node " + node.ID + " has no n8n mapping"})
	}
	produced := output.N8nNodes[0]
	produced.Main.Name = reportNodeName(reportNodeID, node.ID, produced.Main.Name)
	produced.Report.NodeID = reportNodeID
	if produced.Report.N8nName == node.ID {
		produced.Report.N8nName = produced.Main.Name
	}
	applyN8nFailureSettings(&produced.Main, node)
	mapped := n8nMappedNode{mainNode: produced.Main, report: produced.Report}
	if produced.Model != nil {
		model := *produced.Model
		mapped.modelNode = &model
	}
	if produced.Before != nil {
		before := *produced.Before
		mapped.beforeNode = &before
	}
	if produced.After != nil {
		after := *produced.After
		mapped.afterNode = &after
	}
	return mapped, nil
}

// reportNodeName keeps the synthesized Trigger name for the trigger report.
func reportNodeName(reportNodeID string, nodeID string, producedName string) string {
	if reportNodeID == "Trigger" && nodeID != "Trigger" {
		return nodeID
	}
	return producedName
}

// newN8nNode builds an n8n node with a stable id; the position is set later.
func newN8nNode(specID string, name string, entry buildmodels.N8nNodeType, parameters map[string]any) buildmodels.N8nNode {
	return buildmodels.N8nNode{
		ID:          n8nNodeID(specID, name),
		Name:        name,
		Type:        entry.Type,
		TypeVersion: entry.TypeVersion,
		Parameters:  parameters,
	}
}

// newN8nCredential references a credential by name only; the user creates it in n8n.
func newN8nCredential(credentialType string, connectorName string) map[string]buildmodels.N8nCredentialReference {
	return map[string]buildmodels.N8nCredentialReference{
		credentialType: {ID: nil, Name: n8nCredentialPrefix + connectorName},
	}
}

// finishN8nNode adds the guarantee notes, writes the notes onto the n8n node and fills the report entry.
func finishN8nNode(mapped n8nMappedNode, specNode designmodels.SpecNode, kind string, status string, notes []string) n8nMappedNode {
	allNotes := append([]string{}, notes...)
	allNotes = append(allNotes, findN8nGuaranteeNotes(specNode)...)
	applyN8nFailureSettings(&mapped.mainNode, specNode)
	mapped.mainNode.Notes = strings.Join(allNotes, "\n")
	mapped.report = buildmodels.N8nNodeReport{
		NodeID:  specNode.ID,
		Kind:    kind,
		N8nName: mapped.mainNode.Name,
		N8nType: mapped.mainNode.Type,
		Status:  status,
		Notes:   allNotes,
	}
	return mapped
}

// applyN8nFailureSettings writes the n8n node settings that carry a failure route and retry policy: a route uses
// the node's error output (onError: continueErrorOutput), and a retry policy sets retryOnFail and maxTries.
func applyN8nFailureSettings(node *buildmodels.N8nNode, specNode designmodels.SpecNode) {
	if _, isRoute := definitions.OnFailRouteTarget(strings.TrimSpace(specNode.OnFail)); isRoute {
		node.OnError = "continueErrorOutput"
	}
	if specNode.Retry != nil {
		node.RetryOnFail = true
		node.MaxTries = specNode.Retry.Max
		if node.MaxTries < 1 {
			node.MaxTries = 1
		}
	}
}

// findN8nGuaranteeNotes lists the Forge guarantees n8n does not keep for one node (spec section 4.7).
func findN8nGuaranteeNotes(node designmodels.SpecNode) []string {
	notes := []string{}
	if strings.TrimSpace(node.IdempotencyKey) != "" {
		notes = append(notes, "idempotency key not enforced: n8n does not de-duplicate, so a retried execution can repeat this write")
	}
	if node.Retry != nil {
		notes = append(notes, "retry policy carried over: retryOnFail and maxTries are set on the node")
	}
	if strings.TrimSpace(node.RateLimit) != "" {
		notes = append(notes, "rate limit "+node.RateLimit+" not enforced by n8n")
	}
	if len(node.DataEgress) > 0 {
		notes = append(notes, "data egress list not enforced by n8n: "+strings.Join(node.DataEgress, ", "))
	}
	return notes
}

// n8nNodeID derives a stable UUID-shaped id from the spec id and the node name.
func n8nNodeID(specID string, nodeName string) string {
	return n8nUUIDFromText("forge-n8n:" + specID + ":" + nodeName)
}

// n8nUUIDFromText hashes text with SHA-256 and formats the first 32 hex characters as 8-4-4-4-12.
func n8nUUIDFromText(text string) string {
	sum := sha256.Sum256([]byte(text))
	hexText := hex.EncodeToString(sum[:])
	return hexText[0:8] + "-" + hexText[8:12] + "-" + hexText[12:16] + "-" + hexText[16:20] + "-" + hexText[20:32]
}

// assembleWorkflow puts the mapped nodes, connections, positions and settings into one workflow.
func (target *n8nTarget) assembleWorkflow(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, triggerName string, mappedNodes []n8nMappedNode) buildmodels.N8nWorkflow {
	rootNames := findN8nRoots(spec)
	positions := assignN8nPositions(spec, triggerName, rootNames)
	nodes := placeN8nNodes(mappedNodes, positions)
	connections := buildN8nConnections(spec, triggerName, rootNames)
	routeN8nInputsThroughBeforeNodes(connections, mappedNodes)
	routeN8nOutputsThroughAfterNodes(connections, mappedNodes)
	for _, mapped := range mappedNodes {
		if mapped.modelNode == nil {
			continue
		}
		link := buildmodels.N8nConnection{Node: mapped.mainNode.Name, Type: buildmodels.N8nConnectionLanguageModel, Index: 0}
		connections[mapped.modelNode.Name] = buildmodels.N8nNodeConnections{
			buildmodels.N8nConnectionLanguageModel: {{link}},
		}
	}
	return buildmodels.N8nWorkflow{
		Name:        spec.ID,
		Nodes:       nodes,
		Connections: connections,
		Settings:    buildmodels.N8nSettings{Timezone: findN8nTimezone(spec, intent)},
	}
}

// placeN8nNodes lists every n8n node with its canvas position: a helper node sits just before and above its main
// node, a chat-model sub-node just below it.
func placeN8nNodes(mappedNodes []n8nMappedNode, positions map[string][2]int) []buildmodels.N8nNode {
	nodes := []buildmodels.N8nNode{}
	for _, mapped := range mappedNodes {
		mainNode := mapped.mainNode
		mainNode.Position = positions[mainNode.Name]
		if mapped.beforeNode != nil {
			beforeNode := *mapped.beforeNode
			beforeNode.Position = [2]int{mainNode.Position[0] - n8nBeforeNodeOffset, mainNode.Position[1] - n8nBeforeNodeOffset}
			nodes = append(nodes, beforeNode)
		}
		nodes = append(nodes, mainNode)
		if mapped.afterNode != nil {
			afterNode := *mapped.afterNode
			afterNode.Position = [2]int{mainNode.Position[0] + n8nBeforeNodeOffset, mainNode.Position[1] - n8nBeforeNodeOffset}
			nodes = append(nodes, afterNode)
		}
		if mapped.modelNode != nil {
			modelNode := *mapped.modelNode
			modelNode.Position = [2]int{mainNode.Position[0], mainNode.Position[1] + n8nModelNodeOffsetY}
			nodes = append(nodes, modelNode)
		}
	}
	return nodes
}

// routeN8nInputsThroughBeforeNodes sends every main connection that reached a main node to its helper node instead,
// then connects the helper node to the main node. The main node keeps its own outputs and failure route.
func routeN8nInputsThroughBeforeNodes(connections map[string]buildmodels.N8nNodeConnections, mappedNodes []n8nMappedNode) {
	for _, mapped := range mappedNodes {
		if mapped.beforeNode == nil {
			continue
		}
		for _, nodeConnections := range connections {
			retargetN8nMainOutputs(nodeConnections[buildmodels.N8nConnectionMain], mapped.mainNode.Name, mapped.beforeNode.Name)
		}
		addN8nMainConnection(connections, mapped.beforeNode.Name, mapped.mainNode.Name, 0)
	}
}

// routeN8nOutputsThroughAfterNodes moves the normal output (index 0) of a main node to its helper node after it and
// connects the main node to that helper. The main node keeps its other outputs, such as the failure route.
func routeN8nOutputsThroughAfterNodes(connections map[string]buildmodels.N8nNodeConnections, mappedNodes []n8nMappedNode) {
	for _, mapped := range mappedNodes {
		if mapped.afterNode == nil {
			continue
		}
		mainConnections := connections[mapped.mainNode.Name]
		if mainConnections == nil {
			mainConnections = buildmodels.N8nNodeConnections{}
			connections[mapped.mainNode.Name] = mainConnections
		}
		outputs := mainConnections[buildmodels.N8nConnectionMain]
		if len(outputs) == 0 {
			outputs = [][]buildmodels.N8nConnection{{}}
		}
		connections[mapped.afterNode.Name] = buildmodels.N8nNodeConnections{buildmodels.N8nConnectionMain: {outputs[0]}}
		outputs[0] = []buildmodels.N8nConnection{{Node: mapped.afterNode.Name, Type: buildmodels.N8nConnectionMain, Index: 0}}
		mainConnections[buildmodels.N8nConnectionMain] = outputs
	}
}

// retargetN8nMainOutputs points every connection to oldTarget at newTarget.
func retargetN8nMainOutputs(outputs [][]buildmodels.N8nConnection, oldTarget string, newTarget string) {
	for _, output := range outputs {
		for index := range output {
			if output[index].Node == oldTarget {
				output[index].Node = newTarget
			}
		}
	}
}

// findN8nTimezone returns the spec's time zone, else the intent's, else "".
func findN8nTimezone(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) string {
	if zone := strings.TrimSpace(spec.Trigger.Timezone); zone != "" {
		return zone
	}
	if intent == nil {
		return ""
	}
	return strings.TrimSpace(intent.OwnerTimezone)
}

// findN8nRoots returns the non-trigger spec nodes that no edge points to, in spec order.
func findN8nRoots(spec *designmodels.WorkflowSpec) []string {
	hasIncomingEdge := map[string]bool{}
	for _, edge := range spec.Edges {
		hasIncomingEdge[edge[1]] = true
	}
	roots := []string{}
	for _, node := range spec.Nodes {
		if node.Kind != designmodels.NodeKindTrigger && !hasIncomingEdge[node.ID] {
			roots = append(roots, node.ID)
		}
	}
	return roots
}

// buildN8nConnections keys connections by source node name: spec edges, failure routes on the error output,
// the trigger to every root, and each chat-model sub-node to its llm node. A flow.condition block (n8n if node)
// has two main outputs: true at index 0 and false at index 1. A node with a failure route has one more output for
// its error output (index 1, or 2 for an if node).
func buildN8nConnections(spec *designmodels.WorkflowSpec, triggerName string, rootNames []string) map[string]buildmodels.N8nNodeConnections {
	connections := map[string]buildmodels.N8nNodeConnections{}
	nodeByID := n8nNodesByID(spec.Nodes)
	addN8nConditionOutputs(connections, spec.Nodes)
	addN8nEdgeConnections(connections, spec.Edges, nodeByID)
	for _, rootName := range rootNames {
		addN8nMainConnection(connections, triggerName, rootName, 0)
	}
	addN8nFailureRoutes(connections, spec.Nodes)
	addN8nModelConnections(connections, spec.Nodes)
	return connections
}

func n8nNodesByID(nodes []designmodels.SpecNode) map[string]designmodels.SpecNode {
	nodeByID := map[string]designmodels.SpecNode{}
	for _, node := range nodes {
		nodeByID[node.ID] = node
	}
	return nodeByID
}

func addN8nConditionOutputs(connections map[string]buildmodels.N8nNodeConnections, nodes []designmodels.SpecNode) {
	for _, node := range nodes {
		if n8nIsConditionBlock(node) {
			ensureN8nMainOutputs(connections, node.ID, 2)
		}
	}
}

func addN8nEdgeConnections(connections map[string]buildmodels.N8nNodeConnections, edges [][2]string, nodeByID map[string]designmodels.SpecNode) {
	for _, edge := range edges {
		outputIndex := 0
		if fromNode, found := nodeByID[edge[0]]; found && n8nIsConditionBlock(fromNode) {
			outputIndex = n8nConditionOutputIndex(fromNode, edge[1])
		}
		addN8nMainConnection(connections, edge[0], edge[1], outputIndex)
	}
}

func addN8nFailureRoutes(connections map[string]buildmodels.N8nNodeConnections, nodes []designmodels.SpecNode) {
	for _, node := range nodes {
		routeTarget, isRoute := definitions.OnFailRouteTarget(strings.TrimSpace(node.OnFail))
		if !isRoute {
			continue
		}
		mainOutputs := 1
		if n8nIsConditionBlock(node) {
			mainOutputs = 2
		}
		ensureN8nMainOutputs(connections, node.ID, mainOutputs+1)
		addN8nMainConnection(connections, node.ID, routeTarget, mainOutputs)
	}
}

func addN8nModelConnections(connections map[string]buildmodels.N8nNodeConnections, nodes []designmodels.SpecNode) {
	for _, node := range nodes {
		if node.Kind != designmodels.NodeKindLLM {
			continue
		}
		link := buildmodels.N8nConnection{Node: node.ID, Type: buildmodels.N8nConnectionLanguageModel, Index: 0}
		connections[node.ID+n8nModelNameSuffix] = buildmodels.N8nNodeConnections{
			buildmodels.N8nConnectionLanguageModel: {{link}},
		}
	}
}

// n8nIsConditionBlock reports whether the spec node is a block that becomes an n8n if node with two outputs.
func n8nIsConditionBlock(node designmodels.SpecNode) bool {
	return node.Block == "flow.condition"
}

// n8nConditionOutputIndex returns 0 for the true branch and 1 for the false branch of an if block.
func n8nConditionOutputIndex(node designmodels.SpecNode, target string) int {
	falseNode, _ := node.Settings["false_node"].(string)
	if falseNode != "" && target == falseNode {
		return 1
	}
	return 0
}

// ensureN8nMainOutputs makes sure the main connection list of from holds count output slots.
func ensureN8nMainOutputs(connections map[string]buildmodels.N8nNodeConnections, from string, count int) {
	if connections[from] == nil {
		connections[from] = buildmodels.N8nNodeConnections{}
	}
	outputs := connections[from][buildmodels.N8nConnectionMain]
	for len(outputs) < count {
		outputs = append(outputs, []buildmodels.N8nConnection{})
	}
	connections[from][buildmodels.N8nConnectionMain] = outputs
}

// addN8nMainConnection adds "from to" to the chosen main output of from, unless it is already there.
func addN8nMainConnection(connections map[string]buildmodels.N8nNodeConnections, from string, to string, outputIndex int) {
	ensureN8nMainOutputs(connections, from, outputIndex+1)
	outputs := connections[from][buildmodels.N8nConnectionMain]
	for _, existing := range outputs[outputIndex] {
		if existing.Node == to {
			return
		}
	}
	outputs[outputIndex] = append(outputs[outputIndex], buildmodels.N8nConnection{Node: to, Type: buildmodels.N8nConnectionMain, Index: 0})
	connections[from][buildmodels.N8nConnectionMain] = outputs
}

// assignN8nPositions places each node at [250 + 250*depth, 300 + 300*row]; depth is the longest path from the trigger.
func assignN8nPositions(spec *designmodels.WorkflowSpec, triggerName string, rootNames []string) map[string][2]int {
	depthByName := findN8nDepths(spec, triggerName, rootNames)
	orderedNames := []string{triggerName}
	for _, node := range spec.Nodes {
		if node.Kind != designmodels.NodeKindTrigger {
			orderedNames = append(orderedNames, node.ID)
		}
	}
	rowCountByDepth := map[int]int{}
	positions := map[string][2]int{}
	for _, name := range orderedNames {
		depth := depthByName[name]
		row := rowCountByDepth[depth]
		rowCountByDepth[depth] = row + 1
		positions[name] = [2]int{n8nPositionStartX + n8nPositionStepX*depth, n8nPositionStartY + n8nPositionStepY*row}
	}
	return positions
}

// findN8nDepths returns the longest path length from the trigger to every node. The trigger is 0, roots are 1.
// The cycle guard already ran, so the passes always settle before the pass limit.
func findN8nDepths(spec *designmodels.WorkflowSpec, triggerName string, rootNames []string) map[string]int {
	depthByName := map[string]int{triggerName: 0}
	for _, rootName := range rootNames {
		depthByName[rootName] = 1
	}
	for pass := 0; pass <= len(spec.Nodes); pass++ {
		hasChanged := false
		for _, edge := range spec.Edges {
			fromDepth, isKnown := depthByName[edge[0]]
			if !isKnown || edge[1] == triggerName || depthByName[edge[1]] > fromDepth {
				continue
			}
			depthByName[edge[1]] = fromDepth + 1
			hasChanged = true
		}
		if !hasChanged {
			break
		}
	}
	return depthByName
}

// buildReport says, node by node, what mapped cleanly, which credentials to create and what n8n does not keep.
func (target *n8nTarget) buildReport(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, specHash string, mappedNodes []n8nMappedNode, workflow buildmodels.N8nWorkflow) buildmodels.N8nCompileReport {
	nodeReports := []buildmodels.N8nNodeReport{}
	for _, mapped := range mappedNodes {
		nodeReports = append(nodeReports, mapped.report)
	}
	return buildmodels.N8nCompileReport{
		SchemaVersion: buildmodels.CurrentN8nCompileReportVersion,
		Target:        buildmodels.CompileTargetN8n,
		Workflow:      spec.ID,
		SpecHash:      specHash,
		Nodes:         nodeReports,
		Credentials:   findN8nCredentialNeeds(workflow),
		Notes:         buildN8nSpecNotes(spec, intent),
	}
}

// findN8nCredentialNeeds lists each credential once, sorted by name, with the sorted nodes that use it.
func findN8nCredentialNeeds(workflow buildmodels.N8nWorkflow) []buildmodels.N8nCredentialNeed {
	needsByName := map[string]*buildmodels.N8nCredentialNeed{}
	for _, node := range workflow.Nodes {
		for credentialType, reference := range node.Credentials {
			need, exists := needsByName[reference.Name]
			if !exists {
				need = &buildmodels.N8nCredentialNeed{Name: reference.Name, Type: credentialType, UsedBy: []string{}}
				needsByName[reference.Name] = need
			}
			need.UsedBy = append(need.UsedBy, node.Name)
		}
	}
	names := []string{}
	for name := range needsByName {
		names = append(names, name)
	}
	sort.Strings(names)
	needs := []buildmodels.N8nCredentialNeed{}
	for _, name := range names {
		sort.Strings(needsByName[name].UsedBy)
		needs = append(needs, *needsByName[name])
	}
	return needs
}

// buildN8nSpecNotes lists the spec-level notes: verification, one per secret name, then the time zone.
func buildN8nSpecNotes(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []string {
	notes := []string{n8nNoteNotVerified}
	alreadyNoted := map[string]bool{}
	for _, secretName := range spec.Secrets {
		if alreadyNoted[secretName] {
			continue
		}
		alreadyNoted[secretName] = true
		notes = append(notes, "secret "+secretName+": create an n8n credential for it; Forge writes no secret values")
	}
	if n8nSpecUsesBlock(spec, "approval.ask") {
		notes = append(notes, blocks.N8nApprovalDifferenceNote)
	}
	if n8nSpecUsesBlock(spec, "list.new_only") {
		notes = append(notes, blocks.N8nNewOnlyDifferenceNote)
	}
	if findN8nTimezone(spec, intent) == "" {
		notes = append(notes, n8nNoteNoTimezone)
	}
	return notes
}

// n8nSpecUsesBlock reports whether any spec node names the block.
func n8nSpecUsesBlock(spec *designmodels.WorkflowSpec, blockName string) bool {
	for _, node := range spec.Nodes {
		if node.Block == blockName {
			return true
		}
	}
	return false
}

// addN8nPinData copies the workflow and pins one sample item on every step except triggers and chat-model sub-nodes.
func addN8nPinData(workflow buildmodels.N8nWorkflow, spec *designmodels.WorkflowSpec, mappedNodes []n8nMappedNode) buildmodels.N8nWorkflow {
	mockWorkflow := workflow
	mockWorkflow.PinData = map[string][]buildmodels.N8nItem{}
	for _, mapped := range mappedNodes[1:] {
		specNode := findN8nSpecNode(spec, mapped.report.NodeID)
		sample := sampleFromSchema(spec.Schemas, specNode.Out.Schema)
		mockWorkflow.PinData[mapped.mainNode.Name] = []buildmodels.N8nItem{{JSON: sample}}
		if mapped.afterNode != nil {
			forgeSample := n8nHTTPReadSample(sample)
			mockWorkflow.PinData[mapped.mainNode.Name] = []buildmodels.N8nItem{{JSON: n8nFullTextResponseSample(forgeSample)}}
			mockWorkflow.PinData[mapped.afterNode.Name] = []buildmodels.N8nItem{{JSON: forgeSample}}
		}
	}
	return mockWorkflow
}

// n8nHTTPReadSample is the schema sample with http.read's own fields filled when the schema leaves them out:
// status 200, an empty body and no headers.
func n8nHTTPReadSample(sample map[string]any) map[string]any {
	filled := map[string]any{"status": n8nSampleStatusCode, "body": "", "headers": map[string]any{}}
	for key, value := range sample {
		filled[key] = value
	}
	return filled
}

// n8nFullTextResponseSample is the pinned item of an HTTP Request node whose helper node after it reads n8n's full
// text response: the sample's body as data, status 200 and its headers.
func n8nFullTextResponseSample(sample map[string]any) map[string]any {
	body, _ := sample["body"].(string)
	headers, isObject := sample["headers"].(map[string]any)
	if !isObject {
		headers = map[string]any{}
	}
	return map[string]any{"data": body, "statusCode": n8nSampleStatusCode, "statusMessage": "OK", "headers": headers}
}

// findN8nSpecNode returns the spec node with that id.
func findN8nSpecNode(spec *designmodels.WorkflowSpec, nodeID string) designmodels.SpecNode {
	for _, node := range spec.Nodes {
		if node.ID == nodeID {
			return node
		}
	}
	return designmodels.SpecNode{}
}

// sampleFromSchema builds the pinned item for an output schema; no schema or an unknown name gives {}.
func sampleFromSchema(schemas map[string]designmodels.JSONSchemaSubset, schemaName string) map[string]any {
	schema, exists := schemas[schemaName]
	if !exists {
		return map[string]any{}
	}
	sample := sampleOfSchema(schema, 0)
	if object, isObject := sample.(map[string]any); isObject && schema.Type == shared.SchemaTypeObject {
		return object
	}
	return map[string]any{"value": sample}
}

// sampleOfSchema builds one sample value; anything deeper than the depth limit is null.
func sampleOfSchema(schema designmodels.JSONSchemaSubset, depth int) any {
	if depth > n8nSampleMaxDepth {
		return nil
	}
	switch schema.Type {
	case "object":
		object := map[string]any{}
		for name, property := range schema.Properties {
			object[name] = sampleOfSchema(property, depth+1)
		}
		return object
	case shared.SchemaTypeArray:
		if schema.Items == nil {
			return []any{}
		}
		return []any{sampleOfSchema(*schema.Items, depth+1)}
	case shared.SchemaTypeString:
		return sampleOfString(schema)
	case "integer":
		return 1
	case shared.SchemaTypeNumber:
		return 1.5
	case "boolean":
		return true
	}
	return nil
}

// sampleOfString returns the first enum value, else a sample that fits the format.
func sampleOfString(schema designmodels.JSONSchemaSubset) string {
	if len(schema.Enum) > 0 {
		return schema.Enum[0]
	}
	switch schema.Format {
	case "date-time":
		return "2027-01-01T09:00:00Z"
	case "date":
		return "2027-01-01"
	case "uri":
		return "https://example.com"
	case "email":
		return "person@example.com"
	}
	return "sample text"
}

// currentN8nLabelVersion is the format version of n8n/forge_workflow.json.
const currentN8nLabelVersion = 1

// n8nProductLabel is n8n/forge_workflow.json: which framework and which spec the workflow was made for. It is a file of
// its own, so workflow.json stays exactly what n8n imports.
type n8nProductLabel struct {
	SchemaVersion int    `json:"schema_version"`
	Framework     string `json:"framework"`
	SpecID        string `json:"spec_id"`
	SpecHash      string `json:"spec_hash"`
}

// writeN8nFiles encodes the files and writes them one by one, the label last: a product that was only half
// written then carries no new label. A failed write names its path.
func writeN8nFiles(out types.FileStore, label n8nProductLabel, report buildmodels.N8nCompileReport,
	workflow buildmodels.N8nWorkflow, mockWorkflow buildmodels.N8nWorkflow, spec *designmodels.WorkflowSpec) error {
	files := []struct {
		path  string
		value any
	}{{N8nReportPath, report}, {N8nWorkflowPath, workflow}, {N8nMockWorkflowPath, mockWorkflow}}
	for _, file := range files {
		content, err := json.MarshalIndent(file.value, "", "  ")
		if err != nil {
			return builderrors.NewErrWritingCompiledProject(file.path, err)
		}
		if err := out.WriteFile(file.path, append(content, '\n')); err != nil {
			return builderrors.NewErrWritingCompiledProject(file.path, err)
		}
	}
	setupGuide, err := definitions.SetupGuideFor(spec, buildmodels.CompileTargetN8n)
	if err != nil {
		return err
	}
	if err := out.WriteFile(definitions.SetupGuideFile, []byte(setupGuide)); err != nil {
		return builderrors.NewErrWritingCompiledProject(definitions.SetupGuideFile, err)
	}
	labelContent, err := json.MarshalIndent(label, "", "  ")
	if err != nil {
		return builderrors.NewErrWritingCompiledProject(N8nLabelPath, err)
	}
	if err := out.WriteFile(N8nLabelPath, append(labelContent, '\n')); err != nil {
		return builderrors.NewErrWritingCompiledProject(N8nLabelPath, err)
	}
	return nil
}

// buildN8nCompileResult says what the compile wrote.
func buildN8nCompileResult(spec *designmodels.WorkflowSpec, specHash string, outDirectory string) buildmodels.CompileResult {
	return buildmodels.CompileResult{
		Target:         buildmodels.CompileTargetN8n,
		OutDirectory:   outDirectory,
		Files:          []string{definitions.SetupGuideFile, N8nReportPath, N8nLabelPath, N8nWorkflowPath, N8nMockWorkflowPath},
		TemplatedFiles: 5,
		LLMFiles:       0,
		LLMOwnedFiles:  []string{},
		KeptFiles:      []string{},
		SpecHash:       specHash,
		SpecID:         spec.ID,
		NodeCount:      len(spec.Nodes),
		Checked:        false,
	}
}
