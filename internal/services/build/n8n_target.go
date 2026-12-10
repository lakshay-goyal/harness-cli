package build

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
)

// The three files an n8n compile writes, and the names and limits its workflow uses.
const (
	n8nReportPath       = "n8n/compile-report.json"
	n8nWorkflowPath     = "n8n/workflow.json"
	n8nMockWorkflowPath = "n8n/workflow.mock.json"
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
)

// Notes the report gives for the trigger, the time zone, verification and secrets.
const (
	n8nNoteWebhookActive = "n8n serves this path only while the workflow is active"
	n8nNoteNoTimezone    = "no time zone in the spec or intent; n8n will use its instance time zone"
	n8nNoteNotVerified   = "Forge verification (L1-L4) covers the TypeScript target only; this n8n workflow is not verified by Forge"
	n8nNoteWaitSetup     = "set how long to wait in n8n"
	n8nNoteChooseModel   = "choose a model in the model node"
	n8nNoteStoreSetup    = "choose the data table and the operation in n8n"
)

// n8nTarget turns a workflow spec into an importable n8n workflow, a mock copy and a compile report.
type n8nTarget struct {
	catalog  models.N8nNodeTypeCatalog
	hashSpec func(*models.WorkflowSpec) (string, error)
}

// n8nMappedNode is one spec node after mapping: its n8n node, an optional chat-model sub-node and its report entry.
type n8nMappedNode struct {
	mainNode  models.N8nNode
	modelNode *models.N8nNode
	report    models.N8nNodeReport
}

// NewN8nTarget builds the n8n compile target from the embedded node-type catalog.
// hashSpec is S05's SpecService.SpecHash.
func NewN8nTarget(nodeTypesJSON []byte, hashSpec func(*models.WorkflowSpec) (string, error)) (CompileTarget, error) {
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
	return models.CompileTargetN8n
}

// Compile writes n8n/compile-report.json, n8n/workflow.json and n8n/workflow.mock.json into out.
func (target *n8nTarget) Compile(spec *models.WorkflowSpec, intent *models.IntentContract, out storage.FileStore) (models.CompileResult, error) {
	// 1. A missing spec is a bug in the caller.
	if spec == nil {
		return models.CompileResult{}, sharederrors.NewErrInvalidInput("spec", "there is no spec to compile")
	}
	// 2. Refuse constructs n8n cannot express, listing every reason; nothing is written.
	if problems := findN8nUnsupported(spec); len(problems) > 0 {
		return models.CompileResult{}, builderrors.NewErrN8nConstructsUnsupported(problems)
	}
	// 3. Hash the spec: the hash goes into the report and the result.
	specHash, err := target.hashSpec(spec)
	if err != nil {
		return models.CompileResult{}, err
	}
	// 4. Map every spec node to its n8n node, then connect and place them.
	triggerNode := findN8nTriggerNode(spec)
	mappedNodes := target.mapEveryNode(spec, triggerNode)
	workflow := target.assembleWorkflow(spec, intent, triggerNode.ID, mappedNodes)
	// 5. Build the three files in memory: report, import file, mock file with pinned data.
	report := target.buildReport(spec, intent, specHash, mappedNodes, workflow)
	mockWorkflow := addN8nPinData(workflow, spec, mappedNodes)
	// 6. Write them in byte order of path.
	if err := writeN8nFiles(out, report, workflow, mockWorkflow); err != nil {
		return models.CompileResult{}, err
	}
	// 7. Say what was written.
	return buildN8nCompileResult(spec, specHash, out.RootDirectory()), nil
}

// findN8nTriggerNode returns the spec node of kind trigger, else a synthesized one named "Trigger".
func findN8nTriggerNode(spec *models.WorkflowSpec) models.SpecNode {
	for _, node := range spec.Nodes {
		if node.Kind == models.NodeKindTrigger {
			return node
		}
	}
	return models.SpecNode{ID: n8nTriggerName, Kind: models.NodeKindTrigger}
}

// mapEveryNode maps the trigger first, then every other spec node in spec order.
func (target *n8nTarget) mapEveryNode(spec *models.WorkflowSpec, triggerNode models.SpecNode) []n8nMappedNode {
	mappedNodes := []n8nMappedNode{target.mapN8nTrigger(spec, triggerNode)}
	for _, node := range spec.Nodes {
		if node.Kind == models.NodeKindTrigger {
			continue
		}
		mappedNodes = append(mappedNodes, target.mapN8nSpecNode(spec, node))
	}
	return mappedNodes
}

// mapN8nTrigger maps the top-level trigger (rows 1 to 3 of the mapping table).
func (target *n8nTarget) mapN8nTrigger(spec *models.WorkflowSpec, triggerNode models.SpecNode) n8nMappedNode {
	entry := target.catalog.Nodes[N8nCatalogKeyManualTrigger]
	parameters := map[string]any{}
	notes := []string{}
	webhookID := ""
	switch spec.Trigger.Type {
	case models.SpecTriggerSchedule:
		entry = target.catalog.Nodes[N8nCatalogKeyScheduleTrigger]
		parameters["rule"] = map[string]any{"interval": []any{
			map[string]any{"field": "cronExpression", "expression": spec.Trigger.Cron},
		}}
	case models.SpecTriggerWebhook:
		entry = target.catalog.Nodes[N8nCatalogKeyWebhook]
		parameters = map[string]any{"path": spec.ID, "httpMethod": n8nHTTPMethodPost, "responseMode": "onReceived"}
		notes = append(notes, n8nNoteWebhookActive)
		webhookID = n8nUUIDFromText("forge-n8n-webhook:" + spec.ID)
	}
	node := newN8nNode(spec.ID, triggerNode.ID, entry, parameters)
	node.WebhookID = webhookID
	reportKind := models.NodeKindTrigger
	return finishN8nNode(n8nMappedNode{mainNode: node}, triggerNode, reportKind, models.N8nNodeStatusMapped, notes)
}

// mapN8nSpecNode maps one non-trigger spec node by its kind (rows 4 to 10 of the mapping table).
func (target *n8nTarget) mapN8nSpecNode(spec *models.WorkflowSpec, node models.SpecNode) n8nMappedNode {
	switch node.Kind {
	case models.NodeKindAction:
		return target.mapN8nAction(spec, node)
	case models.NodeKindLLM:
		return target.mapN8nLLM(spec, node)
	case models.NodeKindWait:
		return target.mapN8nWait(spec, node)
	case models.NodeKindHuman:
		return target.mapN8nHuman(spec, node)
	case models.NodeKindStore:
		return target.mapN8nStore(spec, node)
	case models.NodeKindCheck, models.NodeKindTransform:
		return target.mapN8nCodeStub(spec, node)
	}
	// S05 already rejects unknown kinds (D02), so this is only a safe fallback.
	return target.mapN8nCodeStub(spec, node)
}

// mapN8nAction maps an action to the connector's own n8n node, or to an HTTP Request node.
func (target *n8nTarget) mapN8nAction(spec *models.WorkflowSpec, node models.SpecNode) n8nMappedNode {
	connectorName, operation, _ := splitN8nConnectorUses(node.Uses)
	connector, isKnown := target.catalog.Connectors[connectorName]
	if !isKnown {
		method := n8nHTTPMethodPost
		if node.Effects == "" || node.Effects == models.NodeEffectNone || node.Effects == models.NodeEffectRead {
			method = n8nHTTPMethodGet
		}
		httpNode := newN8nNode(spec.ID, node.ID, target.catalog.Nodes[N8nCatalogKeyHTTPRequest], map[string]any{"method": method, "url": ""})
		note := "set the URL and authentication for " + connectorName + "/" + operation + " in n8n"
		return finishN8nNode(n8nMappedNode{mainNode: httpNode}, node, node.Kind, models.N8nNodeStatusNeedsSetup, []string{note})
	}
	connectorEntry := models.N8nNodeType(connector)
	connectorNode := newN8nNode(spec.ID, node.ID, connectorEntry, map[string]any{})
	connectorNode.Credentials = newN8nCredential(connector.CredentialType, connectorName)
	note := "choose the " + operation + " operation of " + connectorName + " in n8n"
	return finishN8nNode(n8nMappedNode{mainNode: connectorNode}, node, node.Kind, models.N8nNodeStatusNeedsSetup, []string{note})
}

// mapN8nLLM maps an llm node to a chain node plus an Anthropic chat-model sub-node.
func (target *n8nTarget) mapN8nLLM(spec *models.WorkflowSpec, node models.SpecNode) n8nMappedNode {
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
	return finishN8nNode(mapped, node, node.Kind, models.N8nNodeStatusNeedsSetup, notes)
}

// mapN8nCodeStub maps a check or transform node to a Code node that throws until the user writes the logic.
func (target *n8nTarget) mapN8nCodeStub(spec *models.WorkflowSpec, node models.SpecNode) n8nMappedNode {
	rules := node.Rules
	if rules == nil {
		rules = []string{}
	}
	stub := "// Forge: write the " + node.Kind + " logic of node \"" + node.ID + "\" here (see spec.yaml).\n" +
		"const forgeRules = " + shared.JSONText(rules) + ";\n" +
		"throw new Error(\"Forge: node " + node.ID + " is not implemented in n8n yet\");"
	codeNode := newN8nNode(spec.ID, node.ID, target.catalog.Nodes[N8nCatalogKeyCode], map[string]any{"jsCode": stub})
	notes := []string{"write the " + node.Kind + " logic in the Code node; it throws until you do"}
	if node.Kind == models.NodeKindCheck && node.OnFail != "" {
		notes = append(notes, "on failure the spec says: "+node.OnFail)
	}
	return finishN8nNode(n8nMappedNode{mainNode: codeNode}, node, node.Kind, models.N8nNodeStatusNeedsSetup, notes)
}

// mapN8nWait maps a wait node to a Wait node with the largest unit that divides the timeout exactly.
func (target *n8nTarget) mapN8nWait(spec *models.WorkflowSpec, node models.SpecNode) n8nMappedNode {
	amount, unit, isKnown := splitN8nWaitDuration(node.Timeout)
	if !isKnown {
		waitNode := newN8nNode(spec.ID, node.ID, target.catalog.Nodes[N8nCatalogKeyWait], map[string]any{})
		return finishN8nNode(n8nMappedNode{mainNode: waitNode}, node, node.Kind, models.N8nNodeStatusNeedsSetup, []string{n8nNoteWaitSetup})
	}
	waitNode := newN8nNode(spec.ID, node.ID, target.catalog.Nodes[N8nCatalogKeyWait], map[string]any{"amount": amount, "unit": unit})
	return finishN8nNode(n8nMappedNode{mainNode: waitNode}, node, node.Kind, models.N8nNodeStatusMapped, nil)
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
func (target *n8nTarget) mapN8nHuman(spec *models.WorkflowSpec, node models.SpecNode) n8nMappedNode {
	channel, timeout := "the approver", "no limit"
	if node.Human != nil && strings.TrimSpace(node.Human.Channel) != "" {
		channel = node.Human.Channel
	}
	if node.Human != nil && strings.TrimSpace(node.Human.Timeout) != "" {
		timeout = node.Human.Timeout
	}
	waitNode := newN8nNode(spec.ID, node.ID, target.catalog.Nodes[N8nCatalogKeyWait], map[string]any{"resume": "webhook"})
	note := "approval: send the resume URL to " + channel + "; the spec allows " + timeout
	return finishN8nNode(n8nMappedNode{mainNode: waitNode}, node, node.Kind, models.N8nNodeStatusNeedsSetup, []string{note})
}

// mapN8nStore maps a store node to a Data Table node.
func (target *n8nTarget) mapN8nStore(spec *models.WorkflowSpec, node models.SpecNode) n8nMappedNode {
	tableNode := newN8nNode(spec.ID, node.ID, target.catalog.Nodes[N8nCatalogKeyDataTable], map[string]any{})
	return finishN8nNode(n8nMappedNode{mainNode: tableNode}, node, node.Kind, models.N8nNodeStatusNeedsSetup, []string{n8nNoteStoreSetup})
}

// newN8nNode builds an n8n node with a stable id; the position is set later.
func newN8nNode(specID string, name string, entry models.N8nNodeType, parameters map[string]any) models.N8nNode {
	return models.N8nNode{
		ID:          n8nNodeID(specID, name),
		Name:        name,
		Type:        entry.Type,
		TypeVersion: entry.TypeVersion,
		Parameters:  parameters,
	}
}

// newN8nCredential references a credential by name only; the user creates it in n8n.
func newN8nCredential(credentialType string, connectorName string) map[string]models.N8nCredentialReference {
	return map[string]models.N8nCredentialReference{
		credentialType: {ID: nil, Name: n8nCredentialPrefix + connectorName},
	}
}

// finishN8nNode adds the guarantee notes, writes the notes onto the n8n node and fills the report entry.
func finishN8nNode(mapped n8nMappedNode, specNode models.SpecNode, kind string, status string, notes []string) n8nMappedNode {
	allNotes := append([]string{}, notes...)
	allNotes = append(allNotes, findN8nGuaranteeNotes(specNode)...)
	mapped.mainNode.Notes = strings.Join(allNotes, "\n")
	mapped.report = models.N8nNodeReport{
		NodeID:  specNode.ID,
		Kind:    kind,
		N8nName: mapped.mainNode.Name,
		N8nType: mapped.mainNode.Type,
		Status:  status,
		Notes:   allNotes,
	}
	return mapped
}

// findN8nGuaranteeNotes lists the Forge guarantees n8n does not keep for one node (spec section 4.7).
func findN8nGuaranteeNotes(node models.SpecNode) []string {
	notes := []string{}
	if strings.TrimSpace(node.IdempotencyKey) != "" {
		notes = append(notes, "idempotency key not enforced: n8n does not de-duplicate, so a retried execution can repeat this write")
	}
	if node.Retry != nil {
		notes = append(notes, "retry policy not carried over: set Retry On Fail in the node settings")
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
func (target *n8nTarget) assembleWorkflow(spec *models.WorkflowSpec, intent *models.IntentContract, triggerName string, mappedNodes []n8nMappedNode) models.N8nWorkflow {
	rootNames := findN8nRoots(spec)
	positions := assignN8nPositions(spec, triggerName, rootNames)
	nodes := []models.N8nNode{}
	for _, mapped := range mappedNodes {
		mainNode := mapped.mainNode
		mainNode.Position = positions[mainNode.Name]
		nodes = append(nodes, mainNode)
		if mapped.modelNode != nil {
			modelNode := *mapped.modelNode
			modelNode.Position = [2]int{mainNode.Position[0], mainNode.Position[1] + n8nModelNodeOffsetY}
			nodes = append(nodes, modelNode)
		}
	}
	return models.N8nWorkflow{
		Name:        spec.ID,
		Nodes:       nodes,
		Connections: buildN8nConnections(spec, triggerName, rootNames),
		Settings:    models.N8nSettings{Timezone: findN8nTimezone(spec, intent)},
	}
}

// findN8nTimezone returns the spec's time zone, else the intent's, else "".
func findN8nTimezone(spec *models.WorkflowSpec, intent *models.IntentContract) string {
	if zone := strings.TrimSpace(spec.Trigger.Timezone); zone != "" {
		return zone
	}
	if intent == nil {
		return ""
	}
	return strings.TrimSpace(intent.OwnerTimezone)
}

// findN8nRoots returns the non-trigger spec nodes that no edge points to, in spec order.
func findN8nRoots(spec *models.WorkflowSpec) []string {
	hasIncomingEdge := map[string]bool{}
	for _, edge := range spec.Edges {
		hasIncomingEdge[edge[1]] = true
	}
	roots := []string{}
	for _, node := range spec.Nodes {
		if node.Kind != models.NodeKindTrigger && !hasIncomingEdge[node.ID] {
			roots = append(roots, node.ID)
		}
	}
	return roots
}

// buildN8nConnections keys connections by source node name: spec edges, the trigger to every root,
// and each chat-model sub-node to its llm node.
func buildN8nConnections(spec *models.WorkflowSpec, triggerName string, rootNames []string) map[string]models.N8nNodeConnections {
	connections := map[string]models.N8nNodeConnections{}
	for _, edge := range spec.Edges {
		addN8nMainConnection(connections, edge[0], edge[1])
	}
	for _, rootName := range rootNames {
		addN8nMainConnection(connections, triggerName, rootName)
	}
	for _, node := range spec.Nodes {
		if node.Kind != models.NodeKindLLM {
			continue
		}
		link := models.N8nConnection{Node: node.ID, Type: models.N8nConnectionLanguageModel, Index: 0}
		connections[node.ID+n8nModelNameSuffix] = models.N8nNodeConnections{
			models.N8nConnectionLanguageModel: {{link}},
		}
	}
	return connections
}

// addN8nMainConnection adds "from to" to output 0 of from, unless it is already there.
func addN8nMainConnection(connections map[string]models.N8nNodeConnections, from string, to string) {
	if connections[from] == nil {
		connections[from] = models.N8nNodeConnections{models.N8nConnectionMain: {{}}}
	}
	targets := connections[from][models.N8nConnectionMain][0]
	for _, existing := range targets {
		if existing.Node == to {
			return
		}
	}
	connections[from][models.N8nConnectionMain][0] = append(targets, models.N8nConnection{Node: to, Type: models.N8nConnectionMain, Index: 0})
}

// assignN8nPositions places each node at [250 + 250*depth, 300 + 300*row]; depth is the longest path from the trigger.
func assignN8nPositions(spec *models.WorkflowSpec, triggerName string, rootNames []string) map[string][2]int {
	depthByName := findN8nDepths(spec, triggerName, rootNames)
	orderedNames := []string{triggerName}
	for _, node := range spec.Nodes {
		if node.Kind != models.NodeKindTrigger {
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
func findN8nDepths(spec *models.WorkflowSpec, triggerName string, rootNames []string) map[string]int {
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
func (target *n8nTarget) buildReport(spec *models.WorkflowSpec, intent *models.IntentContract, specHash string, mappedNodes []n8nMappedNode, workflow models.N8nWorkflow) models.N8nCompileReport {
	nodeReports := []models.N8nNodeReport{}
	for _, mapped := range mappedNodes {
		nodeReports = append(nodeReports, mapped.report)
	}
	return models.N8nCompileReport{
		SchemaVersion: models.CurrentN8nCompileReportVersion,
		Target:        models.CompileTargetN8n,
		Workflow:      spec.ID,
		SpecHash:      specHash,
		Nodes:         nodeReports,
		Credentials:   findN8nCredentialNeeds(workflow),
		Notes:         buildN8nSpecNotes(spec, intent),
	}
}

// findN8nCredentialNeeds lists each credential once, sorted by name, with the sorted nodes that use it.
func findN8nCredentialNeeds(workflow models.N8nWorkflow) []models.N8nCredentialNeed {
	needsByName := map[string]*models.N8nCredentialNeed{}
	for _, node := range workflow.Nodes {
		for credentialType, reference := range node.Credentials {
			need, exists := needsByName[reference.Name]
			if !exists {
				need = &models.N8nCredentialNeed{Name: reference.Name, Type: credentialType, UsedBy: []string{}}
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
	needs := []models.N8nCredentialNeed{}
	for _, name := range names {
		sort.Strings(needsByName[name].UsedBy)
		needs = append(needs, *needsByName[name])
	}
	return needs
}

// buildN8nSpecNotes lists the spec-level notes: verification, one per secret name, then the time zone.
func buildN8nSpecNotes(spec *models.WorkflowSpec, intent *models.IntentContract) []string {
	notes := []string{n8nNoteNotVerified}
	alreadyNoted := map[string]bool{}
	for _, secretName := range spec.Secrets {
		if alreadyNoted[secretName] {
			continue
		}
		alreadyNoted[secretName] = true
		notes = append(notes, "secret "+secretName+": create an n8n credential for it; Forge writes no secret values")
	}
	if findN8nTimezone(spec, intent) == "" {
		notes = append(notes, n8nNoteNoTimezone)
	}
	return notes
}

// addN8nPinData copies the workflow and pins one sample item on every step except triggers and chat-model sub-nodes.
func addN8nPinData(workflow models.N8nWorkflow, spec *models.WorkflowSpec, mappedNodes []n8nMappedNode) models.N8nWorkflow {
	mockWorkflow := workflow
	mockWorkflow.PinData = map[string][]models.N8nItem{}
	for _, mapped := range mappedNodes[1:] {
		specNode := findN8nSpecNode(spec, mapped.report.NodeID)
		sample := sampleFromSchema(spec.Schemas, specNode.Out.Schema)
		mockWorkflow.PinData[mapped.mainNode.Name] = []models.N8nItem{{JSON: sample}}
	}
	return mockWorkflow
}

// findN8nSpecNode returns the spec node with that id.
func findN8nSpecNode(spec *models.WorkflowSpec, nodeID string) models.SpecNode {
	for _, node := range spec.Nodes {
		if node.ID == nodeID {
			return node
		}
	}
	return models.SpecNode{}
}

// sampleFromSchema builds the pinned item for an output schema; no schema or an unknown name gives {}.
func sampleFromSchema(schemas map[string]models.JSONSchemaSubset, schemaName string) map[string]any {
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
func sampleOfSchema(schema models.JSONSchemaSubset, depth int) any {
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
func sampleOfString(schema models.JSONSchemaSubset) string {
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

// writeN8nFiles encodes the three files and writes them in byte order of path; a failed write names its path.
func writeN8nFiles(out storage.FileStore, report models.N8nCompileReport, workflow models.N8nWorkflow, mockWorkflow models.N8nWorkflow) error {
	files := []struct {
		path  string
		value any
	}{{n8nReportPath, report}, {n8nWorkflowPath, workflow}, {n8nMockWorkflowPath, mockWorkflow}}
	for _, file := range files {
		content, err := json.MarshalIndent(file.value, "", "  ")
		if err != nil {
			return builderrors.NewErrWritingCompiledProject(file.path, err)
		}
		if err := out.WriteFile(file.path, append(content, '\n')); err != nil {
			return builderrors.NewErrWritingCompiledProject(file.path, err)
		}
	}
	return nil
}

// buildN8nCompileResult says what the compile wrote.
func buildN8nCompileResult(spec *models.WorkflowSpec, specHash string, outDirectory string) models.CompileResult {
	return models.CompileResult{
		Target:         models.CompileTargetN8n,
		OutDirectory:   outDirectory,
		Files:          []string{n8nReportPath, n8nWorkflowPath, n8nMockWorkflowPath},
		TemplatedFiles: 3,
		LLMFiles:       0,
		LLMOwnedFiles:  []string{},
		KeptFiles:      []string{},
		SpecHash:       specHash,
		SpecID:         spec.ID,
		NodeCount:      len(spec.Nodes),
		Checked:        false,
	}
}
