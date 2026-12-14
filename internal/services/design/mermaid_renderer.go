package design

import (
	"fmt"
	"strings"
	"unicode"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

const (
	maxDiagramLabelLength   = 60
	diagramCutMarker        = "..."
	diagramLineIndent       = "    "
	diagramHumanGateWords   = ", human gate"
	diagramNoEffectsWord    = "none"
	diagramGateClassName    = "gate"
	diagramWriteClassName   = "externalwrite"
	diagramAllowedPunctuate = "_-.,:/@+*="
)

// Fixed Mermaid class definitions, drawn only when a node uses the class.
const (
	diagramGateClassDefinition  = "classDef gate stroke:#9b1c1c,stroke-width:4px"
	diagramWriteClassDefinition = "classDef externalwrite stroke:#7a4a00,stroke-width:3px,stroke-dasharray:5 3"
)

// drawFlowchart draws a whole spec as Mermaid source plus the lists of nodes and connections.
func drawFlowchart(spec *designmodels.WorkflowSpec, scanner types.SecretScanner) (types.SpecDiagramResult, error) {
	if err := checkSpecIsDrawable(spec, scanner); err != nil {
		return types.SpecDiagramResult{}, err
	}
	lines := []string{"flowchart TD"}
	lines = append(lines, diagramLineIndent+triggerNodeLine(spec.Trigger, scanner))

	result := types.SpecDiagramResult{SpecID: cleanLabelText(spec.ID, scanner)}
	nodeClasses := map[string][]string{}
	for index, node := range spec.Nodes {
		lines = append(lines, diagramLineIndent+nodeLine(index, node, scanner))
		result.Nodes = append(result.Nodes, nodeSummary(node, scanner))
		className := nodeClassName(node)
		if className != "" {
			nodeClasses[className] = append(nodeClasses[className], nodeName(index))
		}
	}
	edgeLines, connections := edgeLinesAndConnections(spec, scanner)
	for _, edgeLine := range edgeLines {
		lines = append(lines, diagramLineIndent+edgeLine)
	}
	result.Connections = connections
	for _, classLine := range classLines(nodeClasses) {
		lines = append(lines, diagramLineIndent+classLine)
	}
	result.Source = strings.Join(lines, "\n") + "\n"
	return result, nil
}

// checkSpecIsDrawable names the first problem that stops a spec from being drawn.
func checkSpecIsDrawable(spec *designmodels.WorkflowSpec, scanner types.SecretScanner) error {
	if spec == nil {
		return designerrors.NewErrDiagramSpecInvalid("the spec is missing")
	}
	if len(spec.Nodes) == 0 {
		return designerrors.NewErrDiagramSpecInvalid("the spec has no nodes")
	}
	knownIDs := map[string]bool{}
	for _, node := range spec.Nodes {
		if knownIDs[node.ID] {
			return designerrors.NewErrDiagramSpecInvalid(fmt.Sprintf("node id %q is used twice", cleanLabelText(node.ID, scanner)))
		}
		knownIDs[node.ID] = true
	}
	for edgeIndex, edge := range spec.Edges {
		for _, endID := range edge {
			if !knownIDs[endID] {
				return designerrors.NewErrDiagramSpecInvalid(fmt.Sprintf("edge %d goes to or from %q, which is not a node", edgeIndex+1, cleanLabelText(endID, scanner)))
			}
		}
	}
	return nil
}

// nodeName is the Mermaid identifier of the node at the index: n1, n2, ... Spec text is never used.
func nodeName(index int) string {
	return fmt.Sprintf("n%d", index+1)
}

// triggerLabel describes what starts the workflow, as plain text.
func triggerLabel(trigger designmodels.SpecTrigger) string {
	label := "Trigger: " + trigger.Type
	if trigger.Cron != "" {
		label += " " + trigger.Cron
	}
	if trigger.Every != "" {
		label += " every " + trigger.Every
	}
	if trigger.Timezone != "" {
		label += ", tz " + trigger.Timezone
	}
	return label
}

// triggerNodeLine draws the synthetic first node.
func triggerNodeLine(trigger designmodels.SpecTrigger, scanner types.SecretScanner) string {
	label := escapeLabel(cutText(cleanText(triggerLabel(trigger), scanner)))
	return `trigger(["` + label + `"])`
}

// nodeLine draws one spec node with the shape of its kind.
func nodeLine(index int, node designmodels.SpecNode, scanner types.SecretScanner) string {
	label := escapeLabel(nodeLabel(node, scanner))
	name := nodeName(index)
	switch node.Kind {
	case designmodels.NodeKindHuman:
		return name + `{{"` + label + `"}}`
	case designmodels.NodeKindBranch:
		return name + `{"` + label + `"}`
	case designmodels.NodeKindLLM, designmodels.NodeKindAgent:
		return name + `[["` + label + `"]]`
	case designmodels.NodeKindStore:
		return name + `[("` + label + `")]`
	case designmodels.NodeKindTrigger:
		return name + `(["` + label + `"])`
	}
	return name + `["` + label + `"]`
}

// nodeLabel is "<id>: <kind>, <effects>" plus ", human gate" for a gate, cleaned and cut but not escaped.
func nodeLabel(node designmodels.SpecNode, scanner types.SecretScanner) string {
	label := cleanText(node.ID, scanner) + ": " + cleanText(node.Kind, scanner) + ", " + cleanText(effectsWord(node), scanner)
	if nodeIsHumanGate(node) {
		label += diagramHumanGateWords
	}
	return cutText(cleanText(label, scanner))
}

// effectsWord is the node effects, or "none" when the spec leaves it empty.
func effectsWord(node designmodels.SpecNode) string {
	if node.Effects == "" {
		return diagramNoEffectsWord
	}
	return node.Effects
}

// nodeIsHumanGate is true for kind human and for any node with a human block.
func nodeIsHumanGate(node designmodels.SpecNode) bool {
	return node.Kind == designmodels.NodeKindHuman || node.Human != nil
}

// nodeClassName is the Mermaid class of a node: gate wins over external write; "" means no class.
func nodeClassName(node designmodels.SpecNode) string {
	if nodeIsHumanGate(node) {
		return diagramGateClassName
	}
	if node.Effects == designmodels.NodeEffectExternalWrite {
		return diagramWriteClassName
	}
	return ""
}

// nodeSummary is the review-table row of a node: cleaned and cut, without Mermaid entities.
func nodeSummary(node designmodels.SpecNode, scanner types.SecretScanner) types.SpecDiagramNode {
	return types.SpecDiagramNode{
		SpecID:    cleanLabelText(node.ID, scanner),
		Kind:      cleanLabelText(node.Kind, scanner),
		Effects:   cleanLabelText(effectsWord(node), scanner),
		HumanGate: nodeIsHumanGate(node),
	}
}

// edgeLinesAndConnections draws the trigger edges first (nodes without an incoming edge), then the spec edges.
func edgeLinesAndConnections(spec *designmodels.WorkflowSpec, scanner types.SecretScanner) ([]string, []types.SpecDiagramConnection) {
	hasIncomingEdge := map[string]bool{}
	nameOfID := map[string]string{}
	for index, node := range spec.Nodes {
		nameOfID[node.ID] = nodeName(index)
	}
	for _, edge := range spec.Edges {
		hasIncomingEdge[edge[1]] = true
	}
	edgeLines := []string{}
	connections := []types.SpecDiagramConnection{}
	for _, node := range spec.Nodes {
		if hasIncomingEdge[node.ID] {
			continue
		}
		edgeLines = append(edgeLines, "trigger --> "+nameOfID[node.ID])
		connections = append(connections, types.SpecDiagramConnection{From: triggerConnectionName, To: cleanLabelText(node.ID, scanner)})
	}
	for _, edge := range spec.Edges {
		edgeLines = append(edgeLines, nameOfID[edge[0]]+" --> "+nameOfID[edge[1]])
		connections = append(connections, types.SpecDiagramConnection{From: cleanLabelText(edge[0], scanner), To: cleanLabelText(edge[1], scanner)})
	}
	return edgeLines, connections
}

// classLines lists the class definitions and members, only for classes that have members.
func classLines(nodeClasses map[string][]string) []string {
	lines := []string{}
	if len(nodeClasses[diagramGateClassName]) > 0 {
		lines = append(lines, diagramGateClassDefinition)
	}
	if len(nodeClasses[diagramWriteClassName]) > 0 {
		lines = append(lines, diagramWriteClassDefinition)
	}
	for _, className := range []string{diagramGateClassName, diagramWriteClassName} {
		if len(nodeClasses[className]) > 0 {
			lines = append(lines, "class "+strings.Join(nodeClasses[className], ",")+" "+className)
		}
	}
	return lines
}

// cleanText redacts secrets, then replaces control and format characters (bidi too) with a space,
// collapses runs of spaces and trims the ends.
func cleanText(text string, scanner types.SecretScanner) string {
	redactedText := shared.RedactText(text, scanner)
	var cleaned strings.Builder
	lastWasSpace := false
	for _, character := range redactedText {
		if unicode.IsControl(character) || unicode.Is(unicode.Cf, character) {
			character = ' '
		}
		if character == ' ' && lastWasSpace {
			continue
		}
		lastWasSpace = character == ' '
		cleaned.WriteRune(character)
	}
	return strings.TrimSpace(cleaned.String())
}

// cutText keeps the first 60 characters (never half a UTF-8 character) and adds "..." when it cut.
func cutText(text string) string {
	characters := []rune(text)
	if len(characters) <= maxDiagramLabelLength {
		return text
	}
	return string(characters[:maxDiagramLabelLength]) + diagramCutMarker
}

// cleanLabelText is redact, clean and cut in one step, without Mermaid entities.
func cleanLabelText(text string, scanner types.SecretScanner) string {
	return cutText(cleanText(text, scanner))
}

// escapeLabel writes every character outside a small allowlist as a Mermaid entity "#<decimal>;".
func escapeLabel(text string) string {
	var escaped strings.Builder
	for _, character := range text {
		if unicode.IsLetter(character) || unicode.IsDigit(character) || character == ' ' || strings.ContainsRune(diagramAllowedPunctuate, character) {
			escaped.WriteRune(character)
			continue
		}
		fmt.Fprintf(&escaped, "#%d;", character)
	}
	return escaped.String()
}
