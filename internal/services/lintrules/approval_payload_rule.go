package lintrules

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// ApprovalPayloadRuleID is the id of the rule that checks an approval shows what a write sends.
const ApprovalPayloadRuleID = "L0-12"

// approvalPayloadRuleTitle is the short name of L0-12.
const approvalPayloadRuleTitle = "approval-payload"

// showsReferencePattern is the shape of one human.shows entry: "<node>.out" or "<node>.out.<field>…".
var showsReferencePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*\.out(?:\.[A-Za-z_][A-Za-z0-9_]*)*$`)

// approvalPayloadRule is L0-12: every approval shows something, and every write after it sends only what is shown.
type approvalPayloadRule struct{}

// NewApprovalPayloadRule builds the L0-12 rule.
func NewApprovalPayloadRule() types.Rule {
	return approvalPayloadRule{}
}

// ID returns "L0-12".
func (rule approvalPayloadRule) ID() string { return ApprovalPayloadRuleID }

// Title returns "approval-payload".
func (rule approvalPayloadRule) Title() string { return approvalPayloadRuleTitle }

// Check reports approvals with no shows and writes sending values the approval does not show.
func (rule approvalPayloadRule) Check(input types.LintInput) []designmodels.LintFinding {
	spec := input.Spec
	if spec == nil {
		return nil
	}
	graph := buildSpecGraph(spec)
	var findings []designmodels.LintFinding
	for index, node := range spec.Nodes {
		if !graph.isFirstNodeWithID(index, node.ID) || node.Human == nil {
			continue
		}
		findings = append(findings, checkApprovalNode(spec, graph, index, node)...)
	}
	return findings
}

// checkApprovalNode checks one approval node's shows and the writes that follow it.
func checkApprovalNode(spec *designmodels.WorkflowSpec, graph specGraph, index int, node designmodels.SpecNode) []designmodels.LintFinding {
	shows := nonBlankShows(node.Human.Shows)
	if len(shows) == 0 {
		message := fmt.Sprintf("approval %s shows nothing the person can read; add human.shows naming what the person sees, for example compose.out.email", DisplayName(node.ID))
		return []designmodels.LintFinding{newS05Finding(ApprovalPayloadRuleID, spec, node.ID, nodePath(index)+".human.shows", message)}
	}
	findings := checkShowsEntries(spec, graph, index, node.ID, node.Human.Shows)
	findings = append(findings, checkShownWrites(spec, graph, node, shows)...)
	return findings
}

// checkShownWrites reports every value sent by a following write that the approval does not show.
func checkShownWrites(spec *designmodels.WorkflowSpec, graph specGraph, node designmodels.SpecNode, shows []string) []designmodels.LintFinding {
	findings := []designmodels.LintFinding{}
	for _, writeIndex := range nextWritesAfter(spec, graph, node.ID) {
		writeNode := spec.Nodes[writeIndex]
		for _, sent := range sentReferences(writeNode, writeIndex) {
			if referenceShown(sent.reference, shows) {
				continue
			}
			message := fmt.Sprintf("write %s sends %s, which approval %s does not show; add %s to human.shows", DisplayName(writeNode.ID), DisplayName(sent.reference), DisplayName(node.ID), sent.reference)
			findings = append(findings, newS05Finding(ApprovalPayloadRuleID, spec, writeNode.ID, sent.path, message))
		}
	}
	return findings
}

// nonBlankShows returns the trimmed non-blank shows entries.
func nonBlankShows(shows []string) []string {
	kept := []string{}
	for _, show := range shows {
		if !isBlank(show) {
			kept = append(kept, strings.TrimSpace(show))
		}
	}
	return kept
}

// checkShowsEntries validates that every human.shows entry names a real field of an upstream node's output schema.
func checkShowsEntries(spec *designmodels.WorkflowSpec, graph specGraph, humanIndex int, humanID string, rawShows []string) []designmodels.LintFinding {
	findings := []designmodels.LintFinding{}
	for showIndex, rawShow := range rawShows {
		if isBlank(rawShow) {
			continue
		}
		show := strings.TrimSpace(rawShow)
		problem := showEntryProblem(spec, graph, humanID, show)
		if problem == "" {
			continue
		}
		path := fmt.Sprintf("%s.human.shows[%d]", nodePath(humanIndex), showIndex)
		message := fmt.Sprintf("approval %s human.shows entry %s %s; replace it in human.shows with a field of an upstream node's output, for example draft.out.text", DisplayName(humanID), DisplayName(show), problem)
		findings = append(findings, newS05Finding(ApprovalPayloadRuleID, spec, humanID, path, message))
	}
	return findings
}

// showEntryProblem returns why a human.shows entry is not a real upstream schema field, or "" when it is.
func showEntryProblem(spec *designmodels.WorkflowSpec, graph specGraph, humanID string, show string) string {
	if !showsReferencePattern.MatchString(show) {
		return "is not a <node>.out or <node>.out.<field> reference"
	}
	parts := strings.Split(show, ".")
	producerID := parts[0]
	if !graph.isKnownNode(producerID) {
		return "names unknown node " + DisplayName(producerID)
	}
	if producerID == humanID || !graph.reachableFrom(producerID)[humanID] {
		return "names " + DisplayName(producerID) + ", which is not upstream of the approval"
	}
	producer := spec.Nodes[graph.nodeIndex[producerID]]
	schemaName := producer.Out.Schema
	if isBlank(schemaName) {
		return "names " + DisplayName(producerID) + ", which declares no output schema"
	}
	schema, found := spec.Schemas[schemaName]
	if !found {
		return "names " + DisplayName(producerID) + ", whose schema " + DisplayName(schemaName) + " is not in schemas"
	}
	fieldNames := parts[2:]
	if len(fieldNames) == 0 {
		return ""
	}
	if fieldProblem, _ := walkSchemaFields(schemaName, schema, fieldNames, DisplayName(show)); fieldProblem != "" {
		return "is invalid: " + fieldProblem
	}
	return ""
}

// nextWritesAfter returns the indexes of external writes reachable after a human step without passing another
// human step, ignoring the failure-route edge.
func nextWritesAfter(spec *designmodels.WorkflowSpec, graph specGraph, humanID string) []int {
	visited := map[string]bool{}
	queue := normalSuccessorsOf(spec, graph, humanID)
	var writeIndexes []int
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if visited[current] || current == humanID {
			continue
		}
		visited[current] = true
		index, known := graph.nodeIndex[current]
		if !known {
			continue
		}
		node := spec.Nodes[index]
		if node.Kind == designmodels.NodeKindHuman {
			continue
		}
		if node.Effects == designmodels.NodeEffectExternalWrite {
			writeIndexes = append(writeIndexes, index)
		}
		queue = append(queue, normalSuccessorsOf(spec, graph, current)...)
	}
	sort.Ints(writeIndexes)
	return writeIndexes
}

// normalSuccessorsOf returns the successors a step reaches on success, without its failure route.
func normalSuccessorsOf(spec *designmodels.WorkflowSpec, graph specGraph, nodeID string) []string {
	routeTarget, hasRoute := nodeRouteTarget(spec, graph, nodeID)
	successors := graph.successors[nodeID]
	if !hasRoute {
		return successors
	}
	others := []string{}
	for _, successor := range successors {
		if successor != routeTarget {
			others = append(others, successor)
		}
	}
	if len(others) == 0 {
		return successors
	}
	return others
}

// nodeRouteTarget returns the node a step routes to on failure.
func nodeRouteTarget(spec *designmodels.WorkflowSpec, graph specGraph, nodeID string) (string, bool) {
	index, known := graph.nodeIndex[nodeID]
	if !known {
		return "", false
	}
	target, isRoute := definitions.OnFailRouteText(spec.Nodes[index].OnFail)
	if !isRoute || isBlank(target) {
		return "", false
	}
	return target, true
}

// sentReference is one value reference a write sends, with its spec path.
type sentReference struct {
	reference string
	path      string
}

// sentReferences collects the input and settings binding references a write sends.
func sentReferences(node designmodels.SpecNode, nodeIndex int) []sentReference {
	references := []sentReference{}
	seen := map[string]bool{}
	add := func(reference string, path string) {
		reference = strings.TrimSuffix(strings.TrimSpace(reference), "?")
		if isBlank(reference) || seen[reference] {
			return
		}
		seen[reference] = true
		references = append(references, sentReference{reference: reference, path: nodePath(nodeIndex) + "." + path})
	}
	for _, inputName := range sortedBindingInputNames(node.In) {
		add(node.In[inputName], "in."+inputName)
	}
	addSettingReferences(node.Settings, "settings", add)
	sort.Slice(references, func(left, right int) bool {
		if references[left].path != references[right].path {
			return references[left].path < references[right].path
		}
		return references[left].reference < references[right].reference
	})
	return references
}

// addSettingReferences walks settings in key order and adds every binding reference it holds.
func addSettingReferences(settings map[string]any, prefix string, add func(string, string)) {
	keys := make([]string, 0, len(settings))
	for key := range settings {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		addSettingValueReferences(settings[key], path, add)
	}
}

// addSettingValueReferences adds the binding references in one setting value.
func addSettingValueReferences(value any, path string, add func(string, string)) {
	switch typed := value.(type) {
	case string:
		for _, binding := range definitions.BindingTexts(typed) {
			add(binding, path)
		}
	case map[string]any:
		addSettingReferences(typed, path, add)
	case []any:
		for index, item := range typed {
			addSettingValueReferences(item, fmt.Sprintf("%s[%d]", path, index), add)
		}
	}
}

// referenceShown reports whether a show entry covers a sent reference.
func referenceShown(reference string, shows []string) bool {
	for _, show := range shows {
		if reference == show || strings.HasPrefix(reference, show+".") {
			return true
		}
	}
	return false
}
