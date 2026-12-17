package adopt

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"harness_cli/compile-target/n8n"
	"harness_cli/internal/apperrors/adopterrors"
	"harness_cli/internal/models/adoptmodels"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
)

// Limits and fixed names of the n8n importer.
const (
	adoptIntentPath          = "intent.yaml"
	adoptPromptsFolder       = "prompts"
	adoptAnswerTextField     = "text" // the one field of an llm answer that was plain text
	adoptManualTriggerName   = "manual_trigger"
	maxAdoptNodeIDLength     = 64
	maxAdoptSpecIDLength     = 60
	defaultAdoptSpecID       = "adopted-workflow"
	maxAdoptDisplayRunes     = 80
	n8nImportSourceLabel     = "the file"
	n8nImportAIModelType     = "ai_languageModel"
	n8nImportContinueOnError = "continueErrorOutput"
)

// n8nImportNode is one node of an n8n export, with the export fields Forge reads on top of models.N8nNode.
type n8nImportNode struct {
	Name        string
	Type        string
	Parameters  map[string]any
	Disabled    bool
	RetryOnFail bool
	MaxTries    any
	OnError     string
}

// n8nImportExport is a decoded n8n export: its name, nodes, raw connections and time zone.
type n8nImportExport struct {
	Name        string
	Nodes       []n8nImportNode
	Connections map[string]any
	Timezone    string
}

// n8nImportConnection is one arrow of the export: from a source node output to a target node.
type n8nImportConnection struct {
	Source string
	Type   string
	Output int
	Target string
}

// n8nImportState is everything one import works on while it goes through the nodes.
type n8nImportState struct {
	catalog      buildmodels.N8nNodeTypeCatalog
	redact       func(string) string
	export       n8nImportExport
	workflow     adoptmodels.AdoptedWorkflow
	usedIDs      map[string]bool
	idByName     map[string]string // export node name → spec node id, for the nodes that were kept
	keptNodes    []n8nKeptNode
	keptByName   map[string]n8nKeptNode
	chatModels   map[string]n8nImportNode // chat model nodes by export name; they become no spec node
	modelByChain map[string]n8nImportNode // the chat model linked to each chain, by the chain's export name
	usedModels   map[string]bool
	triggerFound bool
}

// n8nKeptNode is a node that becomes a spec node, with the id it was given.
type n8nKeptNode struct {
	Node n8nImportNode
	ID   string
}

// ParseN8nNodeTypeCatalog decodes S57's embedded catalog (ErrN8nNodeTypesInvalid on failure).
func ParseN8nNodeTypeCatalog(data []byte) (buildmodels.N8nNodeTypeCatalog, error) {
	return n8n.DecodeN8nCatalog(data)
}

// ImportN8nWorkflow maps an n8n export to a spec (R06–R13). redact is RedactText bound to the scanner by the caller.
func ImportN8nWorkflow(data []byte, specID string, catalog buildmodels.N8nNodeTypeCatalog, redact func(string) string) (adoptmodels.AdoptedWorkflow, error) {
	// 1. Read the export and check its shape.
	export, err := decodeN8nExport(data)
	if err != nil {
		return adoptmodels.AdoptedWorkflow{}, err
	}
	state := newN8nImportState(catalog, redact, export, specID)

	// 2. Decide which nodes are kept, give each one an id, and find the chat model of every chain.
	state.chooseNodes()
	connections := listN8nConnections(export)
	state.attachChatModels(connections)

	// 3. Map every kept node by the reverse table.
	state.mapKeptNodes()

	// 4. Turn the main connections into edges and error routes.
	state.mapEdges(connections)

	// 5. Without a trigger, add a manual one in front of every node that has no incoming edge.
	state.addManualTriggerWhenMissing()

	return state.finish(), nil
}

// newN8nImportState prepares an empty import.
func newN8nImportState(catalog buildmodels.N8nNodeTypeCatalog, redact func(string) string, export n8nImportExport, specID string) *n8nImportState {
	spec := &designmodels.WorkflowSpec{Version: designmodels.CurrentWorkflowSpecVersion, ID: specID, Intent: adoptIntentPath}
	state := &n8nImportState{
		catalog:      catalog,
		redact:       redact,
		export:       export,
		usedIDs:      map[string]bool{},
		idByName:     map[string]string{},
		keptByName:   map[string]n8nKeptNode{},
		chatModels:   map[string]n8nImportNode{},
		modelByChain: map[string]n8nImportNode{},
		usedModels:   map[string]bool{},
	}
	state.workflow = adoptmodels.AdoptedWorkflow{Spec: spec, SourceName: state.displayName(export.Name), Timezone: export.Timezone}
	return state
}

// finish returns the built workflow.
func (state *n8nImportState) finish() adoptmodels.AdoptedWorkflow {
	return state.workflow
}

// decodeN8nExport reads the bytes leniently (unknown fields are ignored) and checks the R06 shape.
func decodeN8nExport(data []byte) (n8nImportExport, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	var document map[string]json.RawMessage
	if err := decoder.Decode(&document); err != nil || document == nil {
		return n8nImportExport{}, adoptInvalidSource("it is not one JSON object")
	}
	var extraValue json.RawMessage
	if err := decoder.Decode(&extraValue); !errors.Is(err, io.EOF) {
		return n8nImportExport{}, adoptInvalidSource("there is more than one JSON value in the file")
	}
	nodes, err := decodeN8nNodes(document["nodes"])
	if err != nil {
		return n8nImportExport{}, err
	}
	connections, err := decodeN8nConnectionMap(document["connections"])
	if err != nil {
		return n8nImportExport{}, err
	}
	export := n8nImportExport{Nodes: nodes, Connections: connections}
	if err := json.Unmarshal(document["name"], &export.Name); err != nil {
		export.Name = "" // a missing or non-string name counts as absent
	}
	export.Timezone = readN8nTimezone(document["settings"])
	return export, nil
}

// adoptInvalidSource builds the invalid-export error; the service puts the real path in.
func adoptInvalidSource(reason string) error {
	return adopterrors.NewErrAdoptSourceInvalid(n8nImportSourceLabel, reason)
}

// decodeN8nNodes reads the "nodes" list: it must exist, hold 1 to 200 objects.
func decodeN8nNodes(raw json.RawMessage) ([]n8nImportNode, error) {
	if len(raw) == 0 {
		return nil, adoptInvalidSource(`there is no "nodes" list`)
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, adoptInvalidSource(`"nodes" is not a list`)
	}
	if len(entries) == 0 || len(entries) > maxAdoptNodes {
		return nil, adoptInvalidSource(fmt.Sprintf(`"nodes" must hold 1 to %d nodes, it holds %d`, maxAdoptNodes, len(entries)))
	}
	nodes := []n8nImportNode{}
	for index, entry := range entries {
		var fields map[string]any
		if err := json.Unmarshal(entry, &fields); err != nil || fields == nil {
			return nil, adoptInvalidSource(fmt.Sprintf("nodes[%d] is not an object", index))
		}
		nodes = append(nodes, readN8nNode(fields))
	}
	return nodes, nil
}

// readN8nNode picks the fields Forge reads out of one node object. Wrong types count as absent.
func readN8nNode(fields map[string]any) n8nImportNode {
	node := n8nImportNode{Parameters: map[string]any{}, MaxTries: fields["maxTries"]}
	node.Name, _ = fields["name"].(string)
	node.Type, _ = fields["type"].(string)
	node.OnError, _ = fields["onError"].(string)
	node.Disabled, _ = fields["disabled"].(bool)
	node.RetryOnFail, _ = fields["retryOnFail"].(bool)
	if parameters, isObject := fields["parameters"].(map[string]any); isObject {
		node.Parameters = parameters
	}
	return node
}

// decodeN8nConnectionMap reads "connections": absent or null is fine, anything but an object is not.
func decodeN8nConnectionMap(raw json.RawMessage) (map[string]any, error) {
	if len(raw) == 0 || string(raw) == shared.ApprovalNullPayload {
		return map[string]any{}, nil
	}
	var connections map[string]any
	if err := json.Unmarshal(raw, &connections); err != nil {
		return nil, adoptInvalidSource(`"connections" is not an object`)
	}
	return connections, nil
}

// readN8nTimezone returns settings.timezone when it is a real IANA zone, else "".
func readN8nTimezone(raw json.RawMessage) string {
	var settings struct {
		Timezone string `json:"timezone"`
	}
	if err := json.Unmarshal(raw, &settings); err != nil {
		return ""
	}
	if !design.IsUsableTimezone(settings.Timezone) {
		return ""
	}
	return settings.Timezone
}

// listN8nConnections flattens the connections into arrows: source nodes in file order, then outputs, then targets.
// Sources that are not nodes of the file come last, in name order.
func listN8nConnections(export n8nImportExport) []n8nImportConnection {
	sourceNames := []string{}
	listed := map[string]bool{}
	for _, node := range export.Nodes {
		if _, hasConnections := export.Connections[node.Name]; hasConnections && !listed[node.Name] {
			sourceNames = append(sourceNames, node.Name)
			listed[node.Name] = true
		}
	}
	unknownNames := []string{}
	for name := range export.Connections {
		if !listed[name] {
			unknownNames = append(unknownNames, name)
		}
	}
	sort.Strings(unknownNames)
	sourceNames = append(sourceNames, unknownNames...)

	arrows := []n8nImportConnection{}
	for _, name := range sourceNames {
		arrows = append(arrows, listN8nSourceArrows(name, export.Connections[name])...)
	}
	return arrows
}

// listN8nSourceArrows flattens the arrows of one source node: connection types in name order, then outputs, then targets.
func listN8nSourceArrows(sourceName string, sourceValue any) []n8nImportConnection {
	byType, isObject := sourceValue.(map[string]any)
	if !isObject {
		return nil
	}
	typeNames := []string{}
	for typeName := range byType {
		typeNames = append(typeNames, typeName)
	}
	sort.Strings(typeNames)

	arrows := []n8nImportConnection{}
	for _, typeName := range typeNames {
		outputs, _ := byType[typeName].([]any)
		for outputIndex, output := range outputs {
			arrows = append(arrows, listN8nOutputArrows(sourceName, typeName, outputIndex, output)...)
		}
	}
	return arrows
}

// listN8nOutputArrows turns the targets of one output into arrows, skipping malformed targets.
func listN8nOutputArrows(sourceName string, typeName string, outputIndex int, output any) []n8nImportConnection {
	arrows := []n8nImportConnection{}
	targets, _ := output.([]any)
	for _, targetValue := range targets {
		target, isTarget := targetValue.(map[string]any)
		targetName, _ := target["node"].(string)
		if !isTarget || targetName == "" {
			continue
		}
		arrows = append(arrows, n8nImportConnection{Source: sourceName, Type: typeName, Output: outputIndex, Target: targetName})
	}
	return arrows
}

// AdoptNodeID turns an n8n node name into a spec node id (§4.3).
func AdoptNodeID(name string, used map[string]bool) string {
	base := adoptSnakeWords(name)
	if base == "" {
		base = "node"
	}
	if base[0] >= '0' && base[0] <= '9' {
		base = "n_" + base
	}
	base = cutAdoptText(base, maxAdoptNodeIDLength)
	candidate := base
	for number := 2; used[candidate]; number++ {
		suffix := fmt.Sprintf("_%d", number)
		candidate = cutAdoptText(base, maxAdoptNodeIDLength-len(suffix)) + suffix
	}
	return candidate
}

// adoptSnakeWords lower-cases text and joins its a-z0-9 words with "_". Everything else is a separator.
func adoptSnakeWords(text string) string {
	words := []string{}
	word := strings.Builder{}
	for _, character := range strings.ToLower(text) {
		if (character >= 'a' && character <= 'z') || (character >= '0' && character <= '9') {
			word.WriteRune(character)
			continue
		}
		if word.Len() > 0 {
			words = append(words, word.String())
			word.Reset()
		}
	}
	if word.Len() > 0 {
		words = append(words, word.String())
	}
	return strings.Join(words, "_")
}

// cutAdoptText cuts ASCII text to at most maxLength characters and drops a trailing "_".
func cutAdoptText(text string, maxLength int) string {
	if len(text) <= maxLength {
		return text
	}
	return strings.TrimRight(text[:maxLength], "_")
}

// AdoptSpecID turns a workflow or file name into a spec id; "" → "adopted-workflow".
func AdoptSpecID(name string) string {
	words := strings.ReplaceAll(adoptSnakeWords(name), "_", "-")
	words = strings.TrimRight(cutAdoptText(words, maxAdoptSpecIDLength), "-")
	if words == "" {
		return defaultAdoptSpecID
	}
	return words
}

// n8nLiteral answers false for a value that starts with "=": that is an n8n expression (R26).
func n8nLiteral(value string) (string, bool) {
	if strings.HasPrefix(value, n8n.N8nExpressionPrefix) {
		return "", false
	}
	return value, true
}

// displayName hides secrets in a name from the export, puts it on one line and cuts it short.
func (state *n8nImportState) displayName(name string) string {
	oneLine := strings.Join(strings.Fields(state.redact(name)), " ")
	if utf8.RuneCountInString(oneLine) > maxAdoptDisplayRunes {
		oneLine = string([]rune(oneLine)[:maxAdoptDisplayRunes])
	}
	return oneLine
}

// addFinding records one part of the source that was not imported as written.
func (state *n8nImportState) addFinding(part string, reason string) {
	state.workflow.NotImported = append(state.workflow.NotImported, adoptmodels.AdoptFinding{Part: part, Reason: reason})
}

// addAssumption records one value Forge guessed. The slot is spec.<path>.
func (state *n8nImportState) addAssumption(path string, value string) {
	state.workflow.Assumptions = append(state.workflow.Assumptions, intakemodels.Assumption{Slot: "spec." + path, Value: value, Assumed: true})
}
