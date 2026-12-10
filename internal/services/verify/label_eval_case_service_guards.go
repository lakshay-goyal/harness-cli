package verify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/design"
)

// ledgerOutputIDPrefix starts the output id of a label that points at a ledger entry (S49 §4.1).
const ledgerOutputIDPrefix = "ledger:"

// guardLabelUsable returns why a label cannot become a case (R12, R13), or "" when it can.
func guardLabelUsable(label verifymodels.AcceptanceLabel) string {
	// Only a ledger entry has a node output to evaluate; a failed fire has none (D08).
	if !strings.HasPrefix(label.OutputID, ledgerOutputIDPrefix) {
		return verifymodels.LabelSkipNoOutput
	}
	if strings.TrimSpace(label.NodeID) == "" || strings.TrimSpace(label.FireRunID) == "" {
		return verifymodels.LabelSkipNoOutput
	}
	if label.Verdict != verifymodels.AcceptanceVerdictPass && label.Verdict != verifymodels.AcceptanceVerdictFail {
		return verifymodels.LabelSkipInvalidLabel
	}
	if label.Kind != verifymodels.AcceptanceSampleKindRepresentative && label.Kind != verifymodels.AcceptanceSampleKindEdge {
		return verifymodels.LabelSkipInvalidLabel
	}
	// Both run ids become folder names, so a bad one is never used to read a file.
	if requests.ValidateSimulationRunID(label.SimulationRunID) != nil || requests.ValidateSimulationRunID(label.FireRunID) != nil {
		return verifymodels.LabelSkipInvalidRunID
	}
	return ""
}

// evalSetPathForNode returns the node's visible eval set path: verify.eval_set when set, else
// evals/<node-id>/cases.jsonl (R21). A path that leaves the project or is not a .jsonl file is ErrInvalidInput.
func evalSetPathForNode(node designmodels.SpecNode) (string, error) {
	evalSetPath := node.Verify.Evals
	// Same rule as S40's guardEvalNodePaths (llm_eval_service_guards.go:105); keep the two in step until one shared guard exists (RFC).
	if evalSetPath != "" && (isEscapingProjectPath(evalSetPath) || !strings.HasSuffix(evalSetPath, evalSetFileSuffix)) {
		field := fmt.Sprintf("nodes.%s.verify.eval_set", node.ID)
		return "", sharederrors.NewErrInvalidInput(field, "must be a relative .jsonl path inside the project")
	}
	return EvalSetPath(node), nil
}

// findTargetLLMNode finds the llm node a label's case belongs to (R14). It returns the target node id, or a
// skip reason: the producer is gone, no llm node is upstream, or the nearest upstream level has several.
func findTargetLLMNode(spec *designmodels.WorkflowSpec, producerID string) (string, string) {
	producer, found := design.FindSpecNode(spec, producerID)
	if !found {
		return "", verifymodels.LabelSkipNodeNotInSpec
	}
	if producer.Kind == designmodels.NodeKindLLM {
		return producer.ID, ""
	}
	// Walk upstream one level at a time; visited ends cycles and self-bindings.
	visited := map[string]bool{producer.ID: true}
	level := []designmodels.SpecNode{producer}
	for {
		level = upstreamLevelOf(spec, level, visited)
		if len(level) == 0 {
			return "", verifymodels.LabelSkipNoLLMNode
		}
		llmNodeIDs := llmNodeIDsOf(level)
		if len(llmNodeIDs) == 1 {
			return llmNodeIDs[0], ""
		}
		if len(llmNodeIDs) > 1 {
			return "", verifymodels.LabelSkipAmbiguousLLMNode
		}
	}
}

// upstreamLevelOf returns the not yet visited spec nodes the level's "in" bindings read from, in first-seen
// order (input names sorted), and marks them visited.
func upstreamLevelOf(spec *designmodels.WorkflowSpec, level []designmodels.SpecNode, visited map[string]bool) []designmodels.SpecNode {
	nextLevel := []designmodels.SpecNode{}
	for _, node := range level {
		for _, inputName := range sortedInputNames(node) {
			upstreamNode, found := design.FindSpecNode(spec, bindingNodeID(node.In[inputName]))
			if !found || visited[upstreamNode.ID] {
				continue
			}
			visited[upstreamNode.ID] = true
			nextLevel = append(nextLevel, upstreamNode)
		}
	}
	return nextLevel
}

// sortedInputNames returns the node's "in" keys in sorted order, so the walk is the same on every run.
func sortedInputNames(node designmodels.SpecNode) []string {
	inputNames := []string{}
	for inputName := range node.In {
		inputNames = append(inputNames, inputName)
	}
	sort.Strings(inputNames)
	return inputNames
}

// bindingNodeID returns the node id of a "node.out" or "node.out.field" binding, or "" for a literal.
func bindingNodeID(binding string) string {
	nodeID, rest, found := strings.Cut(binding, ".")
	if !found {
		return ""
	}
	if rest != "out" && !strings.HasPrefix(rest, "out.") {
		return ""
	}
	return nodeID
}

// llmNodeIDsOf returns the ids of the llm nodes among nodes, in order.
func llmNodeIDsOf(nodes []designmodels.SpecNode) []string {
	llmNodeIDs := []string{}
	for _, node := range nodes {
		if node.Kind == designmodels.NodeKindLLM {
			llmNodeIDs = append(llmNodeIDs, node.ID)
		}
	}
	return llmNodeIDs
}

// pickNodeInput returns the target node's recorded input of one fire, or a skip reason (R16): no record,
// records with different inputs (a fan-out), an input that was not recorded, or one that is not a JSON object.
func pickNodeInput(records []verifymodels.NodeInputRecord, targetID string) (json.RawMessage, string) {
	targetRecords := []verifymodels.NodeInputRecord{}
	for _, record := range records {
		if record.NodeID == targetID {
			targetRecords = append(targetRecords, record)
		}
	}
	if len(targetRecords) == 0 {
		return nil, verifymodels.LabelSkipNoRecordedInput
	}
	// The same hash twice is the same input run again (a restart), so the first record is used.
	for _, record := range targetRecords {
		if record.InputsHash != targetRecords[0].InputsHash {
			return nil, verifymodels.LabelSkipAmbiguousInput
		}
	}
	firstRecord := targetRecords[0]
	if firstRecord.InputsStatus != verifymodels.NodeInputStatusRecorded {
		return nil, verifymodels.LabelSkipInputUnavailable
	}
	if !isJSONObjectText(firstRecord.Inputs) {
		return nil, verifymodels.LabelSkipInputNotObject
	}
	return firstRecord.Inputs, ""
}

// isJSONObjectText reports whether raw JSON text is an object.
func isJSONObjectText(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{'
}
