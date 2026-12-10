package design

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"harness_cli/internal/models"
	"harness_cli/internal/services/shared"
)

// SpecDiffService compares two workflow specs and plans what to verify again.
//
// It is pure: no repository, no logger and no clock. The same inputs always give the same output,
// and the inputs are never changed.
type SpecDiffService interface {
	// Diff lists everything that changed from oldSpec to newSpec. A nil spec counts as an empty one.
	Diff(oldSpec, newSpec *models.WorkflowSpec) models.SpecDiff
	// Impact marks the nodes of spec that a diff touches and every node downstream of them.
	Impact(diff models.SpecDiff, spec *models.WorkflowSpec) models.ImpactAnalysis
	// PlanReverify classifies every change and says which verify layers and extra checks run again.
	PlanReverify(diff models.SpecDiff, impact models.ImpactAnalysis) models.ReverifyPlan
	// NextVersion applies a semver bump ("none", "patch", "minor", "major") to a vMAJOR.MINOR.PATCH version.
	NextVersion(currentVersion string, bump string) (string, error)
}

type specDiffService struct{}

// NewSpecDiffService is the factory for SpecDiffService. It has no dependencies.
func NewSpecDiffService() SpecDiffService {
	return &specDiffService{}
}

// Texts the diff, the impact and the plan use.
const (
	addedNodeReason              = "added"
	removedNodeReasonText        = "input from removed node "
	findingPathAdded             = "added"
	findingPathRemoved           = "removed"
	findingPathEdge              = "edge"
	findingPathAutonomy          = "autonomy"
	findingPathClaim             = "claim"
	schemaFieldPathPrefix        = "schemas."
	specDiffClaimReferencePrefix = "research://claims/"
	mcpUsesPrefix                = "mcp:"
	changeArrow                  = " → "
	absentFieldText              = "(none)"
)

// SpecDiffIsEmpty reports whether nothing changed, caller-set AutonomyChange and ChangedClaims included.
func SpecDiffIsEmpty(diff models.SpecDiff) bool {
	changeCount := len(diff.AddedNodes) + len(diff.RemovedNodes) + len(diff.ChangedNodes) +
		len(diff.AddedEdges) + len(diff.RemovedEdges) + len(diff.ChangedSchemas) + len(diff.SpecChanges) +
		len(diff.PromptChanges) + len(diff.ModelChanges) + len(diff.ConnectorChanges)
	nothingInTheSpecChanged := changeCount == 0
	nothingSetByTheCaller := diff.AutonomyChange == nil && len(diff.ChangedClaims) == 0
	return nothingInTheSpecChanged && nothingSetByTheCaller
}

// ChangeClassOrder returns the eight classes, most severe first (the order of the models consts).
func ChangeClassOrder() []string {
	return []string{
		models.ChangeClassAutonomy,
		models.ChangeClassExternalEffect,
		models.ChangeClassModelSwap,
		models.ChangeClassPrompt,
		models.ChangeClassConnector,
		models.ChangeClassStaleClaim,
		models.ChangeClassLogic,
		models.ChangeClassConfigTuning,
	}
}

// ---------------------------------------------------------------------------------------------
// Diff
// ---------------------------------------------------------------------------------------------

// Diff lists added, removed and changed nodes, edges, schemas and spec fields between two specs.
// Order-only differences (node order, edge order, duplicate edges, set-like lists) are not changes.
func (service *specDiffService) Diff(oldSpec, newSpec *models.WorkflowSpec) models.SpecDiff {
	// 1. A missing spec counts as a spec with no nodes, no edges and an empty trigger.
	oldSpec = specOrEmpty(oldSpec)
	newSpec = specOrEmpty(newSpec)
	diff := emptySpecDiff()

	// 2. A node id only in the new spec was added; a node id only in the old spec was removed.
	//    A renamed node is therefore one removal and one addition.
	diff.AddedNodes = nodeSummariesMissingFrom(newSpec, oldSpec)
	diff.RemovedNodes = nodeSummariesMissingFrom(oldSpec, newSpec)

	// 3. A node in both specs is changed when any field of the contract list differs. A changed
	//    prompt, model or uses also gets its own entry, so callers need not parse field text.
	addChangedNodes(&diff, oldSpec, newSpec)

	// 4. Edges are compared as sets: order and duplicates do not count.
	diff.AddedEdges = edgesMissingFrom(newSpec.Edges, oldSpec.Edges)
	diff.RemovedEdges = edgesMissingFrom(oldSpec.Edges, newSpec.Edges)

	// 5. Spec-level fields and schemas, in contract order; schema names come from those changes.
	diff.SpecChanges = changedFields(specFieldPaths(oldSpec, newSpec), specFieldValues(oldSpec), specFieldValues(newSpec))
	diff.ChangedSchemas = schemaNamesOf(diff.SpecChanges)
	return diff
}

// fieldValue is one compared field of a node or a spec: its contract path and its JSON text ("" when absent).
type fieldValue struct {
	Path string
	Text string
}

// specOrEmpty returns spec, or an empty spec when it is nil.
func specOrEmpty(spec *models.WorkflowSpec) *models.WorkflowSpec {
	if spec == nil {
		return &models.WorkflowSpec{}
	}
	return spec
}

// emptySpecDiff returns a diff with every list empty but not nil.
func emptySpecDiff() models.SpecDiff {
	return models.SpecDiff{
		SchemaVersion:    models.CurrentSpecDiffSchemaVersion,
		AddedNodes:       []models.NodeSummary{},
		RemovedNodes:     []models.NodeSummary{},
		ChangedNodes:     []models.NodeChange{},
		AddedEdges:       [][2]string{},
		RemovedEdges:     [][2]string{},
		ChangedSchemas:   []string{},
		SpecChanges:      []models.FieldChange{},
		PromptChanges:    []models.PromptChange{},
		ModelChanges:     []models.ModelChange{},
		ConnectorChanges: []models.ConnectorChange{},
	}
}

// nodeSummariesMissingFrom summarises the nodes of spec whose id is not in otherSpec, in spec order.
func nodeSummariesMissingFrom(spec *models.WorkflowSpec, otherSpec *models.WorkflowSpec) []models.NodeSummary {
	otherNodeIDs := nodeIDSet(otherSpec.Nodes)
	summaries := []models.NodeSummary{}
	for _, node := range spec.Nodes {
		if !otherNodeIDs[node.ID] {
			summaries = append(summaries, nodeSummaryOf(node))
		}
	}
	return summaries
}

// nodeSummaryOf returns the id, kind and effects of a node, with blank effects shown as "none".
func nodeSummaryOf(node models.SpecNode) models.NodeSummary {
	return models.NodeSummary{ID: node.ID, Kind: node.Kind, Effects: effectsOrNone(node.Effects)}
}

// effectsOrNone returns effects, or "none" when it is blank.
func effectsOrNone(effects string) string {
	if effects == "" {
		return models.NodeEffectNone
	}
	return effects
}

// addChangedNodes adds every node that is in both specs and has a changed field, in new spec
// order, with its prompt, model and connector entries.
func addChangedNodes(diff *models.SpecDiff, oldSpec *models.WorkflowSpec, newSpec *models.WorkflowSpec) {
	for _, newNode := range newSpec.Nodes {
		oldNode, foundInOldSpec := FindSpecNode(oldSpec, newNode.ID)
		if !foundInOldSpec {
			continue
		}
		nodeChange := compareNodes(oldNode, newNode)
		if len(nodeChange.Fields) == 0 {
			continue
		}
		diff.ChangedNodes = append(diff.ChangedNodes, nodeChange)
		addPromptModelAndConnectorChanges(diff, oldNode, newNode)
	}
}

// FindSpecNode returns the node of spec with that id.
func FindSpecNode(spec *models.WorkflowSpec, nodeID string) (models.SpecNode, bool) {
	for _, node := range spec.Nodes {
		if node.ID == nodeID {
			return node, true
		}
	}
	return models.SpecNode{}, false
}

// compareNodes lists every changed field of one node, in contract order.
func compareNodes(oldNode models.SpecNode, newNode models.SpecNode) models.NodeChange {
	oldValues := nodeFieldValues(oldNode)
	return models.NodeChange{
		NodeID:     newNode.ID,
		OldKind:    oldNode.Kind,
		NewKind:    newNode.Kind,
		OldEffects: effectsOrNone(oldNode.Effects),
		NewEffects: effectsOrNone(newNode.Effects),
		Fields:     changedFields(fieldPathsOf(oldValues), oldValues, nodeFieldValues(newNode)),
	}
}

// fieldPathsOf returns the paths of the values, in their order.
func fieldPathsOf(values []fieldValue) []string {
	paths := []string{}
	for _, value := range values {
		paths = append(paths, value.Path)
	}
	return paths
}

// changedFields compares old and new values path by path, in the order of paths.
func changedFields(paths []string, oldValues []fieldValue, newValues []fieldValue) []models.FieldChange {
	oldTexts := fieldTextsByPath(oldValues)
	newTexts := fieldTextsByPath(newValues)
	changes := []models.FieldChange{}
	for _, path := range paths {
		if oldTexts[path] == newTexts[path] {
			continue
		}
		changes = append(changes, models.FieldChange{Path: path, Old: oldTexts[path], New: newTexts[path]})
	}
	return changes
}

// fieldTextsByPath turns a value list into a path → text lookup; a missing path reads as "" (absent).
func fieldTextsByPath(values []fieldValue) map[string]string {
	textsByPath := map[string]string{}
	for _, value := range values {
		textsByPath[value.Path] = value.Text
	}
	return textsByPath
}

// nodeFieldValues returns the compared fields of a node in contract order (spec §4.3).
// Set-like lists (tools, data_egress, covers) are sorted; rules and the lists inside retry and verify keep their order.
func nodeFieldValues(node models.SpecNode) []fieldValue {
	humanGate := models.HumanGate{}
	if node.Human != nil {
		humanGate = *node.Human
	}
	return []fieldValue{
		{Path: nodeFieldKind, Text: textFieldText(node.Kind)},
		{Path: nodeFieldUses, Text: textFieldText(node.Uses)},
		{Path: nodeFieldEffects, Text: textFieldText(effectsOrNone(node.Effects))},
		{Path: nodeFieldModel, Text: textFieldText(node.Model)},
		{Path: nodeFieldPrompt, Text: textFieldText(node.Prompt)},
		{Path: nodeFieldIn, Text: objectFieldText(node.In)},
		{Path: nodeFieldOut, Text: objectFieldText(node.Out)},
		{Path: nodeFieldRules, Text: listFieldText(node.Rules)},
		{Path: nodeFieldOnFail, Text: textFieldText(node.OnFail)},
		{Path: nodeFieldHumanWhen, Text: textFieldText(humanGate.When)},
		{Path: nodeFieldHumanChannel, Text: textFieldText(humanGate.Channel)},
		{Path: nodeFieldHumanTimeout, Text: textFieldText(humanGate.Timeout)},
		{Path: nodeFieldIdempotencyKey, Text: textFieldText(node.IdempotencyKey)},
		{Path: nodeFieldReplay, Text: textFieldText(node.Replay)},
		{Path: nodeFieldRetry, Text: objectFieldText(node.Retry)},
		{Path: nodeFieldRateLimit, Text: textFieldText(node.RateLimit)},
		{Path: nodeFieldTimeout, Text: textFieldText(node.Timeout)},
		{Path: nodeFieldStepCap, Text: numberFieldText(node.StepCap)},
		{Path: nodeFieldTools, Text: listFieldText(sortedCopy(node.Tools))},
		{Path: nodeFieldDataEgress, Text: listFieldText(sortedCopy(node.DataEgress))},
		{Path: nodeFieldCovers, Text: listFieldText(sortedCopy(node.Covers))},
		{Path: nodeFieldVerify, Text: objectFieldText(node.Verify)},
	}
}

// specFieldValues returns the compared spec-level fields in contract order, then one
// "schemas.<Name>" value per schema in name order (schema required lists sorted, at any depth).
func specFieldValues(spec *models.WorkflowSpec) []fieldValue {
	values := []fieldValue{
		{Path: specFieldVersion, Text: numberFieldText(spec.Version)},
		{Path: specFieldID, Text: textFieldText(spec.ID)},
		{Path: specFieldIntent, Text: textFieldText(spec.Intent)},
		{Path: specFieldTriggerType, Text: textFieldText(spec.Trigger.Type)},
		{Path: specFieldTriggerCron, Text: textFieldText(spec.Trigger.Cron)},
		{Path: specFieldTriggerEvery, Text: textFieldText(spec.Trigger.Every)},
		{Path: specFieldTriggerTimezone, Text: textFieldText(spec.Trigger.Timezone)},
		{Path: specFieldSecrets, Text: listFieldText(sortedCopy(spec.Secrets))},
		{Path: specFieldOnError, Text: objectFieldText(spec.OnError)},
	}
	for _, schemaName := range shared.SortedSchemaNames(spec.Schemas) {
		normalizedSchema := schemaWithSortedRequired(spec.Schemas[schemaName])
		values = append(values, fieldValue{Path: schemaFieldPathPrefix + schemaName, Text: shared.JSONText(normalizedSchema)})
	}
	return values
}

// specFieldPaths is the fixed spec paths followed by "schemas.<Name>" for every schema of either spec, by name.
func specFieldPaths(oldSpec *models.WorkflowSpec, newSpec *models.WorkflowSpec) []string {
	paths := fieldPathsOf(specFieldValues(&models.WorkflowSpec{}))
	schemasOfBothSpecs := map[string]models.JSONSchemaSubset{}
	for schemaName, schema := range oldSpec.Schemas {
		schemasOfBothSpecs[schemaName] = schema
	}
	for schemaName, schema := range newSpec.Schemas {
		schemasOfBothSpecs[schemaName] = schema
	}
	for _, schemaName := range shared.SortedSchemaNames(schemasOfBothSpecs) {
		paths = append(paths, schemaFieldPathPrefix+schemaName)
	}
	return paths
}

// textFieldText is the JSON text of a text field, or "" when it is blank.
func textFieldText(text string) string {
	if text == "" {
		return ""
	}
	return shared.JSONText(text)
}

// numberFieldText is a whole number as text, or "" when it is zero (zero means "not set" in spec.yaml).
func numberFieldText(number int) string {
	if number == 0 {
		return ""
	}
	return strconv.Itoa(number)
}

// listFieldText is the JSON text of a list, or "" when it is empty.
func listFieldText(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return shared.JSONText(values)
}

// objectFieldText is the JSON text of a block or map (keys sorted by encoding/json), or "" when it is
// missing or empty, so an empty block and no block are the same.
func objectFieldText(value any) string {
	text := specDiffEncodedText(value)
	if text == "{}" || text == shared.ApprovalNullPayload {
		return ""
	}
	return text
}

// specDiffEncodedText is the JSON text of value. JSON cannot hold a NaN or infinite number (a verify
// threshold may be one in a spec that skipped validation), so then the value is printed with fmt
// instead: a block that cannot be encoded must never read as absent and hide a change (D01).
// fmt prints map keys sorted, so the text stays the same for the same value.
func specDiffEncodedText(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

// sortedCopy returns a sorted copy of values; the input list is never changed.
func sortedCopy(values []string) []string {
	copied := append([]string{}, values...)
	sort.Strings(copied)
	return copied
}

// schemaWithSortedRequired returns a copy of schema whose required lists are sorted at every depth.
func schemaWithSortedRequired(schema models.JSONSchemaSubset) models.JSONSchemaSubset {
	normalized := schema
	normalized.Required = sortedCopy(schema.Required)
	if schema.Properties != nil {
		normalized.Properties = map[string]models.JSONSchemaSubset{}
		for propertyName, property := range schema.Properties {
			normalized.Properties[propertyName] = schemaWithSortedRequired(property)
		}
	}
	if schema.Items != nil {
		normalizedItems := schemaWithSortedRequired(*schema.Items)
		normalized.Items = &normalizedItems
	}
	return normalized
}

// addPromptModelAndConnectorChanges adds the prompt, model and connector entries for one changed node.
func addPromptModelAndConnectorChanges(diff *models.SpecDiff, oldNode models.SpecNode, newNode models.SpecNode) {
	if oldNode.Prompt != newNode.Prompt {
		oldPath, oldVersion := promptPathAndVersion(oldNode.Prompt)
		newPath, newVersion := promptPathAndVersion(newNode.Prompt)
		diff.PromptChanges = append(diff.PromptChanges, models.PromptChange{
			NodeID: newNode.ID, OldPath: oldPath, NewPath: newPath, OldVersion: oldVersion, NewVersion: newVersion,
		})
	}
	if oldNode.Model != newNode.Model {
		diff.ModelChanges = append(diff.ModelChanges, models.ModelChange{NodeID: newNode.ID, Old: oldNode.Model, New: newNode.Model})
	}
	if oldNode.Uses != newNode.Uses {
		diff.ConnectorChanges = append(diff.ConnectorChanges, models.ConnectorChange{
			NodeID: newNode.ID, OldUses: oldNode.Uses, NewUses: newNode.Uses,
			OldConnector: connectorName(oldNode.Uses), NewConnector: connectorName(newNode.Uses),
		})
	}
}

// promptPathAndVersion splits "path@N" into path and N. Without an "@", or when the text after the
// last "@" is not a whole number that fits an int, the version is 0 and the whole prompt is the path.
func promptPathAndVersion(prompt string) (string, int) {
	atIndex := strings.LastIndex(prompt, "@")
	if atIndex < 0 {
		return prompt, 0
	}
	versionText := prompt[atIndex+1:]
	if !IsDigitsOnly(versionText) {
		return prompt, 0
	}
	version, err := strconv.Atoi(versionText)
	if err != nil {
		// Only possible when the number is too large for an int: treat it as "no version".
		return prompt, 0
	}
	return prompt[:atIndex], version
}

// IsDigitsOnly reports whether text is one or more ASCII digits (no sign).
func IsDigitsOnly(text string) bool {
	if text == "" {
		return false
	}
	for _, character := range text {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

// connectorName is the text between "mcp:" and the first "/" of a uses value, else the whole value.
func connectorName(uses string) string {
	if !strings.HasPrefix(uses, mcpUsesPrefix) {
		return uses
	}
	afterPrefix := strings.TrimPrefix(uses, mcpUsesPrefix)
	slashIndex := strings.Index(afterPrefix, "/")
	if slashIndex <= 0 {
		return uses
	}
	return afterPrefix[:slashIndex]
}

// edgesMissingFrom returns the edges not in otherEdges, in the order of edges, each edge once.
func edgesMissingFrom(edges [][2]string, otherEdges [][2]string) [][2]string {
	otherEdgeKeys := map[string]bool{}
	for _, otherEdge := range otherEdges {
		otherEdgeKeys[edgeKey(otherEdge)] = true
	}
	seenEdgeKeys := map[string]bool{}
	missingEdges := [][2]string{}
	for _, edge := range edges {
		key := edgeKey(edge)
		if otherEdgeKeys[key] || seenEdgeKeys[key] {
			continue
		}
		seenEdgeKeys[key] = true
		missingEdges = append(missingEdges, edge)
	}
	return missingEdges
}

// uniqueEdges returns the edges in their order with duplicates dropped.
func uniqueEdges(edges [][2]string) [][2]string {
	return edgesMissingFrom(edges, nil)
}

// edgeKey names one edge for set lookups. Node ids cannot contain spaces, so the key is unique.
func edgeKey(edge [2]string) string {
	return edge[0] + changeArrow + edge[1]
}

// schemaNamesOf returns the schema names of the "schemas.<Name>" changes, in their (sorted) order.
func schemaNamesOf(specChanges []models.FieldChange) []string {
	schemaNames := []string{}
	for _, change := range specChanges {
		if strings.HasPrefix(change.Path, schemaFieldPathPrefix) {
			schemaNames = append(schemaNames, strings.TrimPrefix(change.Path, schemaFieldPathPrefix))
		}
	}
	return schemaNames
}

// ---------------------------------------------------------------------------------------------
// Impact
// ---------------------------------------------------------------------------------------------

// Impact marks the changed nodes of spec (with their reasons) and every node downstream of them.
// It over-selects rather than under-selects (D01).
func (service *specDiffService) Impact(diff models.SpecDiff, spec *models.WorkflowSpec) models.ImpactAnalysis {
	// 1. A missing spec counts as an empty one.
	spec = specOrEmpty(spec)
	specNodeIDs := nodeIDSet(spec.Nodes)
	reasonsByNode := map[string][]string{}

	// 2. A node is changed when one of its fields changed or it was added.
	addFieldAndAddedReasons(reasonsByNode, specNodeIDs, diff)

	// 3. A node that had an edge from a removed node is changed: it lost an input.
	addRemovedNodeReasons(reasonsByNode, specNodeIDs, diff)

	// 4. The to node of a rewired edge (both ends neither added nor removed) is changed.
	addRewiredEdgeReasons(reasonsByNode, specNodeIDs, diff)

	// 5. A node whose output schema changed, or whose rate limit cites a changed claim, is changed.
	addSchemaReasons(reasonsByNode, spec, diff.ChangedSchemas)
	addClaimReasons(reasonsByNode, spec, diff.ChangedClaims)

	// 6. Walk forward along edges and input bindings from every changed node.
	changedNodeIDs := changedNodeIDsInSpecOrder(spec, reasonsByNode)
	reachableNodeIDs := reachableNodes(changedNodeIDs, successorsByNode(spec))

	// 7. Put every list in spec order.
	return impactInSpecOrder(spec, reasonsByNode, reachableNodeIDs, diff.RemovedNodes)
}

// addChangeReason records one reason for a node of the spec, once. Nodes not in the spec are ignored.
func addChangeReason(reasonsByNode map[string][]string, specNodeIDs map[string]bool, nodeID string, reason string) {
	if !specNodeIDs[nodeID] {
		return
	}
	for _, existingReason := range reasonsByNode[nodeID] {
		if existingReason == reason {
			return
		}
	}
	reasonsByNode[nodeID] = append(reasonsByNode[nodeID], reason)
}

// addFieldAndAddedReasons gives each changed node its field paths as reasons, and each added node "added".
func addFieldAndAddedReasons(reasonsByNode map[string][]string, specNodeIDs map[string]bool, diff models.SpecDiff) {
	for _, nodeChange := range diff.ChangedNodes {
		for _, field := range nodeChange.Fields {
			addChangeReason(reasonsByNode, specNodeIDs, nodeChange.NodeID, field.Path)
		}
	}
	for _, addedNode := range diff.AddedNodes {
		addChangeReason(reasonsByNode, specNodeIDs, addedNode.ID, addedNodeReason)
	}
}

// addRemovedNodeReasons marks the to node of every removed edge that started at a removed node.
func addRemovedNodeReasons(reasonsByNode map[string][]string, specNodeIDs map[string]bool, diff models.SpecDiff) {
	removedNodeIDs := nodeSummaryIDSet(diff.RemovedNodes)
	for _, removedEdge := range diff.RemovedEdges {
		if removedNodeIDs[removedEdge[0]] {
			addChangeReason(reasonsByNode, specNodeIDs, removedEdge[1], removedNodeReasonText+removedEdge[0])
		}
	}
}

// addRewiredEdgeReasons marks the to node of each added or removed edge whose ends are both neither
// added nor removed nodes (D05); added nodes and successors of removed nodes have their own rules.
func addRewiredEdgeReasons(reasonsByNode map[string][]string, specNodeIDs map[string]bool, diff models.SpecDiff) {
	addedOrRemovedNodeIDs := nodeSummaryIDSet(append(append([]models.NodeSummary{}, diff.AddedNodes...), diff.RemovedNodes...))
	for _, addedEdge := range diff.AddedEdges {
		if !addedOrRemovedNodeIDs[addedEdge[0]] && !addedOrRemovedNodeIDs[addedEdge[1]] {
			addChangeReason(reasonsByNode, specNodeIDs, addedEdge[1], "edge added from "+addedEdge[0])
		}
	}
	for _, removedEdge := range diff.RemovedEdges {
		if !addedOrRemovedNodeIDs[removedEdge[0]] && !addedOrRemovedNodeIDs[removedEdge[1]] {
			addChangeReason(reasonsByNode, specNodeIDs, removedEdge[1], "edge removed from "+removedEdge[0])
		}
	}
}

// nodeSummaryIDSet returns the ids of the summaries as a set.
func nodeSummaryIDSet(summaries []models.NodeSummary) map[string]bool {
	nodeIDs := map[string]bool{}
	for _, summary := range summaries {
		nodeIDs[summary.ID] = true
	}
	return nodeIDs
}

// addSchemaReasons marks every node whose out.schema names a changed schema. A blank name matches nothing.
func addSchemaReasons(reasonsByNode map[string][]string, spec *models.WorkflowSpec, changedSchemas []string) {
	changedSchemaNames := map[string]bool{}
	for _, schemaName := range changedSchemas {
		if schemaName != "" {
			changedSchemaNames[schemaName] = true
		}
	}
	specNodeIDs := nodeIDSet(spec.Nodes)
	for _, node := range spec.Nodes {
		if changedSchemaNames[node.Out.Schema] {
			addChangeReason(reasonsByNode, specNodeIDs, node.ID, "schema "+node.Out.Schema)
		}
	}
}

// addClaimReasons marks every node whose rate_limit is research://claims/<id> for a changed claim id.
func addClaimReasons(reasonsByNode map[string][]string, spec *models.WorkflowSpec, changedClaims []string) {
	changedClaimIDs := map[string]bool{}
	for _, claimID := range changedClaims {
		changedClaimIDs[claimID] = true
	}
	specNodeIDs := nodeIDSet(spec.Nodes)
	for _, node := range spec.Nodes {
		claimID, isClaimReference := claimIDFromRateLimit(node.RateLimit)
		if isClaimReference && changedClaimIDs[claimID] {
			addChangeReason(reasonsByNode, specNodeIDs, node.ID, "claim "+claimID)
		}
	}
}

// changedNodeIDsInSpecOrder returns the ids of the nodes that have a reason, in spec order.
func changedNodeIDsInSpecOrder(spec *models.WorkflowSpec, reasonsByNode map[string][]string) []string {
	changedNodeIDs := []string{}
	for _, node := range spec.Nodes {
		if len(reasonsByNode[node.ID]) > 0 {
			changedNodeIDs = append(changedNodeIDs, node.ID)
		}
	}
	return changedNodeIDs
}

// successorsByNode maps each node to the nodes that come after it: the to end of its edges, and every
// node with an input bound to "<node>.out…". Edges to unknown nodes are left out.
func successorsByNode(spec *models.WorkflowSpec) map[string][]string {
	specNodeIDs := nodeIDSet(spec.Nodes)
	successors := map[string][]string{}
	for _, edge := range spec.Edges {
		if specNodeIDs[edge[1]] {
			successors[edge[0]] = append(successors[edge[0]], edge[1])
		}
	}
	for _, node := range spec.Nodes {
		for _, inputName := range sortedKeysOfStrings(node.In) {
			sourceNodeID, isNodeOutput := bindingSourceNode(node.In[inputName])
			if isNodeOutput {
				successors[sourceNodeID] = append(successors[sourceNodeID], node.ID)
			}
		}
	}
	return successors
}

// bindingSourceNode returns "<node>" for a binding "<node>.out" or "<node>.out.<field>".
func bindingSourceNode(binding string) (string, bool) {
	dotIndex := strings.Index(binding, ".")
	if dotIndex <= 0 {
		return "", false
	}
	afterNode := binding[dotIndex+1:]
	if afterNode != "out" && !strings.HasPrefix(afterNode, "out.") {
		return "", false
	}
	return binding[:dotIndex], true
}

// reachableNodes returns every node reachable in one or more steps from the start nodes.
// The visited set makes the walk end on cycles.
func reachableNodes(startNodeIDs []string, successors map[string][]string) map[string]bool {
	visited := map[string]bool{}
	nodesToVisit := append([]string{}, startNodeIDs...)
	for len(nodesToVisit) > 0 {
		currentNodeID := nodesToVisit[0]
		nodesToVisit = nodesToVisit[1:]
		for _, successorID := range successors[currentNodeID] {
			if visited[successorID] {
				continue
			}
			visited[successorID] = true
			nodesToVisit = append(nodesToVisit, successorID)
		}
	}
	return visited
}

// impactInSpecOrder builds the impact lists: changed, downstream (reachable but not changed) and
// impacted nodes in spec order, impacted edges in spec edge order, and a summary of every node.
func impactInSpecOrder(spec *models.WorkflowSpec, reasonsByNode map[string][]string, reachableNodeIDs map[string]bool, removedNodes []models.NodeSummary) models.ImpactAnalysis {
	impact := models.ImpactAnalysis{
		ChangedNodes:    []models.ChangedNode{},
		DownstreamNodes: []string{},
		ImpactedNodes:   []string{},
		ImpactedEdges:   [][2]string{},
		RemovedNodes:    append([]models.NodeSummary{}, removedNodes...),
		SpecNodes:       []models.NodeSummary{},
		SpecEdges:       uniqueEdges(spec.Edges),
	}
	impactedNodeIDs := map[string]bool{}
	for _, node := range spec.Nodes {
		impact.SpecNodes = append(impact.SpecNodes, nodeSummaryOf(node))
		reasons := reasonsByNode[node.ID]
		isChanged := len(reasons) > 0
		isDownstream := !isChanged && reachableNodeIDs[node.ID]
		if !isChanged && !isDownstream {
			continue
		}
		if isChanged {
			impact.ChangedNodes = append(impact.ChangedNodes, models.ChangedNode{NodeID: node.ID, Reasons: reasons})
		}
		if isDownstream {
			impact.DownstreamNodes = append(impact.DownstreamNodes, node.ID)
		}
		impact.ImpactedNodes = append(impact.ImpactedNodes, node.ID)
		impactedNodeIDs[node.ID] = true
	}
	for _, edge := range impact.SpecEdges {
		if impactedNodeIDs[edge[0]] || impactedNodeIDs[edge[1]] {
			impact.ImpactedEdges = append(impact.ImpactedEdges, edge)
		}
	}
	return impact
}

// ---------------------------------------------------------------------------------------------
// PlanReverify
// ---------------------------------------------------------------------------------------------

// PlanReverify classifies every change (spec §4.3, §4.4) and plans what runs again: L0, L3 and L4
// in full, L1 and L2 scoped to the impact, extra checks, claims to re-research, the bump and the
// re-accept rule.
func (service *specDiffService) PlanReverify(diff models.SpecDiff, impact models.ImpactAnalysis) models.ReverifyPlan {
	// 1. Nothing changed: nothing runs again, no bump, nobody accepts again.
	if SpecDiffIsEmpty(diff) {
		return noChangeReverifyPlan()
	}

	// 2. One finding per change, ordered by class, then node, then path.
	findings := changeFindings(diff, impact.SpecNodes)
	classes := distinctClasses(findings)

	// 3. The strongest class decides the version bump and the re-accept rule.
	plan := models.ReverifyPlan{
		SchemaVersion: models.CurrentSpecDiffSchemaVersion,
		Findings:      findings,
		Classes:       classes,
		Bump:          strongestBump(classes),
		Reaccept:      strongestReaccept(classes),
	}

	// 4. L0, L3 and L4 always run in full; L1 and L2 are scoped, or full for a major change.
	plan.Layers = layerPlans(classes, impact)

	// 5. Regression tests, shadow run and canary always; other checks once each, when a class asks.
	plan.ExtraChecks = extraChecks(findings)

	// 6. Every claim the caller named, and every claim a changed rate_limit cites, is researched again.
	plan.ClaimsToRecheck = claimsToRecheck(diff)
	return plan
}

// noChangeReverifyPlan is the plan for an empty diff: every layer skipped and every list empty.
func noChangeReverifyPlan() models.ReverifyPlan {
	layers := []models.LayerPlan{}
	for _, layerName := range reverifyLayerNames() {
		layers = append(layers, newLayerPlan(layerName, models.LayerScopeSkip, []string{}, [][2]string{}))
	}
	return models.ReverifyPlan{
		SchemaVersion:   models.CurrentSpecDiffSchemaVersion,
		NoChanges:       true,
		Findings:        []models.ChangeFinding{},
		Classes:         []string{},
		Bump:            models.VersionBumpNone,
		Reaccept:        models.ReacceptNever,
		Layers:          layers,
		ExtraChecks:     []string{},
		ClaimsToRecheck: []string{},
	}
}

// reverifyLayerNames are the five verify layers a plan covers, in order.
func reverifyLayerNames() []string {
	return []string{models.LayerL0, models.LayerL1, models.LayerL2, models.LayerL3, models.LayerL4}
}

// newLayerPlan builds one layer plan; nodeIDs and edges must not be nil.
func newLayerPlan(layerName string, scope string, nodeIDs []string, edges [][2]string) models.LayerPlan {
	return models.LayerPlan{Layer: layerName, Scope: scope, NodeIDs: nodeIDs, Edges: edges}
}

// changeFindings turns every change of the diff into one classified finding, then orders them.
func changeFindings(diff models.SpecDiff, specNodes []models.NodeSummary) []models.ChangeFinding {
	findings := []models.ChangeFinding{}
	findings = append(findings, nodeFieldFindings(diff.ChangedNodes)...)
	findings = append(findings, addedAndRemovedNodeFindings(diff)...)
	findings = append(findings, specFieldFindings(diff.SpecChanges)...)
	findings = append(findings, edgeFindings(diff)...)
	findings = append(findings, callerSetFindings(diff)...)
	return orderedFindings(findings, specNodes)
}

// nodeFieldFindings gives one finding per changed node field, in node order then contract path order.
func nodeFieldFindings(changedNodes []models.NodeChange) []models.ChangeFinding {
	findings := []models.ChangeFinding{}
	for _, nodeChange := range changedNodes {
		for _, field := range nodeChange.Fields {
			findings = append(findings, models.ChangeFinding{
				Class:  classifyNodeField(field.Path, nodeChange),
				NodeID: nodeChange.NodeID,
				Path:   field.Path,
				Detail: fieldChangeDetail(field),
			})
		}
	}
	return findings
}

// addedAndRemovedNodeFindings gives one finding per added node and one per removed node.
func addedAndRemovedNodeFindings(diff models.SpecDiff) []models.ChangeFinding {
	findings := []models.ChangeFinding{}
	for _, addedNode := range diff.AddedNodes {
		findings = append(findings, models.ChangeFinding{
			Class: classifyAddedNode(addedNode), NodeID: addedNode.ID, Path: findingPathAdded, Detail: nodeSummaryDetail(addedNode),
		})
	}
	for _, removedNode := range diff.RemovedNodes {
		findings = append(findings, models.ChangeFinding{
			Class: classifyRemovedNode(removedNode), NodeID: removedNode.ID, Path: findingPathRemoved, Detail: nodeSummaryDetail(removedNode),
		})
	}
	return findings
}

// specFieldFindings gives one finding per changed spec-level field or schema.
func specFieldFindings(specChanges []models.FieldChange) []models.ChangeFinding {
	findings := []models.ChangeFinding{}
	for _, field := range specChanges {
		findings = append(findings, models.ChangeFinding{
			Class: classifySpecField(field.Path), Path: field.Path, Detail: fieldChangeDetail(field),
		})
	}
	return findings
}

// edgeFindings gives one logic_change finding per added or removed edge, with detail "from → to".
func edgeFindings(diff models.SpecDiff) []models.ChangeFinding {
	findings := []models.ChangeFinding{}
	for _, edge := range append(append([][2]string{}, diff.AddedEdges...), diff.RemovedEdges...) {
		findings = append(findings, models.ChangeFinding{
			Class: models.ChangeClassLogic, Path: findingPathEdge, Detail: edge[0] + changeArrow + edge[1],
		})
	}
	return findings
}

// callerSetFindings gives the autonomy_change finding and one stale_claim finding per distinct claim id.
func callerSetFindings(diff models.SpecDiff) []models.ChangeFinding {
	findings := []models.ChangeFinding{}
	if diff.AutonomyChange != nil {
		findings = append(findings, models.ChangeFinding{
			Class:  models.ChangeClassAutonomy,
			Path:   findingPathAutonomy,
			Detail: diff.AutonomyChange.Old + changeArrow + diff.AutonomyChange.New,
		})
	}
	for _, claimID := range sortedUniqueTexts(diff.ChangedClaims) {
		findings = append(findings, models.ChangeFinding{Class: models.ChangeClassStaleClaim, Path: findingPathClaim, Detail: claimID})
	}
	return findings
}

// orderedFindings returns the findings by class (most severe first), then by node in spec order.
// Inside one node the findings keep their contract path order. Findings of nodes not in the spec
// (removed nodes) and spec-level findings come after the spec's nodes, in the order they were made.
func orderedFindings(findings []models.ChangeFinding, specNodes []models.NodeSummary) []models.ChangeFinding {
	specNodeIDs := nodeSummaryIDSet(specNodes)
	ordered := []models.ChangeFinding{}
	for _, className := range ChangeClassOrder() {
		for _, specNode := range specNodes {
			ordered = append(ordered, findingsOf(findings, className, specNode.ID)...)
		}
		for _, finding := range findings {
			if finding.Class == className && !specNodeIDs[finding.NodeID] {
				ordered = append(ordered, finding)
			}
		}
	}
	return ordered
}

// findingsOf returns the findings of one class and one node, in their order.
func findingsOf(findings []models.ChangeFinding, className string, nodeID string) []models.ChangeFinding {
	matching := []models.ChangeFinding{}
	for _, finding := range findings {
		if finding.Class == className && finding.NodeID == nodeID {
			matching = append(matching, finding)
		}
	}
	return matching
}

// distinctClasses returns the classes the findings use, most severe first.
func distinctClasses(findings []models.ChangeFinding) []string {
	usedClasses := map[string]bool{}
	for _, finding := range findings {
		usedClasses[finding.Class] = true
	}
	classes := []string{}
	for _, className := range ChangeClassOrder() {
		if usedClasses[className] {
			classes = append(classes, className)
		}
	}
	return classes
}

// fieldChangeDetail is "old → new" with plain values; an absent value reads "(none)".
func fieldChangeDetail(field models.FieldChange) string {
	return readableFieldText(field.Old) + changeArrow + readableFieldText(field.New)
}

// readableFieldText turns field JSON text into plain text: a JSON string loses its quotes, anything
// else is kept as it is, and an absent value reads "(none)".
func readableFieldText(text string) string {
	if text == "" {
		return absentFieldText
	}
	return unquotedFieldText(text)
}

// unquotedFieldText returns the plain string inside JSON string text, or the text itself when it is not a JSON string.
func unquotedFieldText(text string) string {
	var plainText string
	if err := json.Unmarshal([]byte(text), &plainText); err != nil {
		// Not a JSON string (an object, a list or a number): show it as it is.
		return text
	}
	return plainText
}

// nodeSummaryDetail describes an added or removed node, e.g. "kind action, effects external_write".
func nodeSummaryDetail(summary models.NodeSummary) string {
	return "kind " + summary.Kind + ", effects " + summary.Effects
}

// layerPlans returns the five layers. A class that runs every layer (autonomy change, new external
// effect) makes all five full; otherwise L0, L3, L4 are full and L1, L2 are scoped or skipped.
func layerPlans(classes []string, impact models.ImpactAnalysis) []models.LayerPlan {
	if anyClassRunsEveryLayer(classes) {
		return []models.LayerPlan{
			newLayerPlan(models.LayerL0, models.LayerScopeFull, []string{}, [][2]string{}),
			newLayerPlan(models.LayerL1, models.LayerScopeFull, nodeSummaryIDs(impact.SpecNodes), [][2]string{}),
			newLayerPlan(models.LayerL2, models.LayerScopeFull, []string{}, append([][2]string{}, impact.SpecEdges...)),
			newLayerPlan(models.LayerL3, models.LayerScopeFull, []string{}, [][2]string{}),
			newLayerPlan(models.LayerL4, models.LayerScopeFull, []string{}, [][2]string{}),
		}
	}
	layerOneNodeIDs := layerOneNodes(classes, impact)
	layerOneScope := scopedOrSkipped(len(layerOneNodeIDs))
	layerTwoEdges := append([][2]string{}, impact.ImpactedEdges...)
	layerTwoScope := scopedOrSkipped(len(layerTwoEdges))
	return []models.LayerPlan{
		newLayerPlan(models.LayerL0, models.LayerScopeFull, []string{}, [][2]string{}),
		newLayerPlan(models.LayerL1, layerOneScope, layerOneNodeIDs, [][2]string{}),
		newLayerPlan(models.LayerL2, layerTwoScope, []string{}, layerTwoEdges),
		newLayerPlan(models.LayerL3, models.LayerScopeFull, []string{}, [][2]string{}),
		newLayerPlan(models.LayerL4, models.LayerScopeFull, []string{}, [][2]string{}),
	}
}

// scopedOrSkipped is "scoped" when the layer has something to run, else "skip".
func scopedOrSkipped(itemCount int) string {
	if itemCount == 0 {
		return models.LayerScopeSkip
	}
	return models.LayerScopeScoped
}

// nodeSummaryIDs returns the ids of the summaries, in their order.
func nodeSummaryIDs(summaries []models.NodeSummary) []string {
	nodeIDs := []string{}
	for _, summary := range summaries {
		nodeIDs = append(nodeIDs, summary.ID)
	}
	return nodeIDs
}

// layerOneNodes returns the impacted nodes, plus every llm and agent node when a class asks for it
// (model swap), in spec order and each node once.
func layerOneNodes(classes []string, impact models.ImpactAnalysis) []string {
	selectedNodeIDs := map[string]bool{}
	for _, nodeID := range impact.ImpactedNodes {
		selectedNodeIDs[nodeID] = true
	}
	addModelNodes := anyClassAddsModelNodes(classes)
	nodeIDs := []string{}
	for _, specNode := range impact.SpecNodes {
		isModelNode := specNode.Kind == models.NodeKindLLM || specNode.Kind == models.NodeKindAgent
		if selectedNodeIDs[specNode.ID] || (addModelNodes && isModelNode) {
			nodeIDs = append(nodeIDs, specNode.ID)
		}
	}
	return nodeIDs
}

// extraChecks returns the extra checks the findings need, each once, in the order of the models consts.
func extraChecks(findings []models.ChangeFinding) []string {
	neededChecks := map[string]bool{
		models.ExtraCheckRegressionTests: true,
		models.ExtraCheckShadowRun:       true,
		models.ExtraCheckCanary:          true,
	}
	for _, finding := range findings {
		if isTriggerTimingPath(finding.Path) {
			neededChecks[models.ExtraCheckTriggerFakeClockTests] = true
		}
		classCheck := extraCheckOfClass(finding.Class)
		if classCheck != "" {
			neededChecks[classCheck] = true
		}
	}
	checks := []string{}
	for _, check := range extraCheckOrder() {
		if neededChecks[check] {
			checks = append(checks, check)
		}
	}
	return checks
}

// extraCheckOrder is every extra check in plan order (the order of the models consts).
func extraCheckOrder() []string {
	return []string{
		models.ExtraCheckRegressionTests,
		models.ExtraCheckShadowRun,
		models.ExtraCheckCanary,
		models.ExtraCheckTriggerFakeClockTests,
		models.ExtraCheckCompareWithPrevious,
		models.ExtraCheckLiveReadProbe,
		models.ExtraCheckReResearchClaims,
	}
}

// claimsToRecheck returns the caller's claim ids and the ids cited by the old and new value of every
// changed rate_limit, sorted and each once.
func claimsToRecheck(diff models.SpecDiff) []string {
	claimIDs := append([]string{}, diff.ChangedClaims...)
	for _, nodeChange := range diff.ChangedNodes {
		for _, field := range nodeChange.Fields {
			if field.Path != nodeFieldRateLimit {
				continue
			}
			claimIDs = appendClaimID(claimIDs, unquotedFieldText(field.Old))
			claimIDs = appendClaimID(claimIDs, unquotedFieldText(field.New))
		}
	}
	return sortedUniqueTexts(claimIDs)
}

// appendClaimID adds the claim id a rate_limit cites, when it cites one.
func appendClaimID(claimIDs []string, rateLimit string) []string {
	claimID, isClaimReference := claimIDFromRateLimit(rateLimit)
	if !isClaimReference {
		return claimIDs
	}
	return append(claimIDs, claimID)
}

// sortedUniqueTexts returns the texts sorted, each once; the input is never changed.
func sortedUniqueTexts(texts []string) []string {
	uniqueTexts := []string{}
	for _, text := range sortedCopy(texts) {
		if len(uniqueTexts) > 0 && uniqueTexts[len(uniqueTexts)-1] == text {
			continue
		}
		uniqueTexts = append(uniqueTexts, text)
	}
	return uniqueTexts
}

// ---------------------------------------------------------------------------------------------
// NextVersion
// ---------------------------------------------------------------------------------------------

// NextVersion returns the version after a semver bump: major → v(M+1).0.0, minor → vM.(m+1).0,
// patch → vM.m.(p+1), none → the same version.
func (service *specDiffService) NextVersion(currentVersion string, bump string) (string, error) {
	// 1. Read the three numbers of the version; a malformed version is refused before the bump.
	versionParts, err := ParseVersionParts(currentVersion)
	if err != nil {
		return "", err
	}

	// 2. Only the four known bumps are accepted.
	if err := guardKnownBump(bump); err != nil {
		return "", err
	}

	// 3. Apply the bump; every smaller part goes back to zero.
	nextParts := bumpedVersionParts(versionParts, bump)

	// 4. A part past the limit could not be read back as a version, so it is refused.
	if err := guardVersionPartsWithinLimit(nextParts); err != nil {
		return "", err
	}
	return formatVersionParts(nextParts), nil
}

// bumpedVersionParts applies one bump to the version parts by semver rules.
func bumpedVersionParts(versionParts SemanticVersionParts, bump string) SemanticVersionParts {
	switch bump {
	case models.VersionBumpMajor:
		return SemanticVersionParts{Major: versionParts.Major + 1}
	case models.VersionBumpMinor:
		return SemanticVersionParts{Major: versionParts.Major, Minor: versionParts.Minor + 1}
	case models.VersionBumpPatch:
		return SemanticVersionParts{Major: versionParts.Major, Minor: versionParts.Minor, Patch: versionParts.Patch + 1}
	default:
		return versionParts
	}
}

// formatVersionParts writes the parts back as "vMAJOR.MINOR.PATCH".
func formatVersionParts(versionParts SemanticVersionParts) string {
	return versionPrefix + strconv.Itoa(versionParts.Major) + "." + strconv.Itoa(versionParts.Minor) + "." + strconv.Itoa(versionParts.Patch)
}
