package design

import (
	"fmt"
	"sort"
	"strings"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/intake"
)

// How a rejected proposal is repaired: Go fixes what only has one right answer, and every other problem goes back
// to the architect with a line that says how to fix it, plus the settings of the blocks the spec uses.

// processingSlot and processingListOnly are the intake answer "list the items, no AI summary".
const (
	processingSlot     = "processing"
	processingListOnly = "list"
	llmNodeKind        = "llm"
	agentNodeKind      = "agent"
)

// effectStrength orders the effect classes from none to external_write, so an auto-fix never weakens an effect.
var effectStrength = map[string]int{designmodels.NodeEffectNone: 0, designmodels.NodeEffectRead: 1,
	designmodels.NodeEffectWrite: 2, designmodels.NodeEffectExternalWrite: 3}

// repairHintsByProblem maps a piece of a problem text to the line that tells the architect how to fix it.
var repairHintsByProblem = []struct {
	problemPart string
	hint        string
}{
	{problemPart: "is not a setting of this block", hint: "Remove that setting; use only the settings listed for the block in block_settings. If the block cannot do the step, pick the block made for it (file.write writes a local file, http.read_each fetches one URL per list item, text.format builds text from list items) or code.custom."},
	{problemPart: "may only contain a binding", hint: "A setting holds plain text or exactly one binding {{ node.out.field }}. To build text from several fields of each item, use a text.format node with {field} placeholders, not a prompt."},
	{problemPart: "binding names unknown node", hint: "{{ name }} must name a node id of this spec. For item fields such as {{title}} use text.format with single braces {title}."},
	{problemPart: "the person asked for no AI step", hint: "Replace the llm node with text.format, fields.set or code.custom; keep its id and edges."},
	{problemPart: "needs effects", hint: "A block's effects are fixed: pick the block that does what the node must do (file.write writes a local file, email.send sends, http.read reads) instead of changing the effects."},
	{problemPart: "has a verify block", hint: `Give one node that covers the criterion a verify block. verify takes only these keys: fixtures (list of test files), assert (list of checks on out, such as "out.text != ''"), eval_set, rubric, thresholds, contract_tests, mutants, k. Example patch: {"op":"set","node":"<node id>","field":"verify","value":{"assert":["out.text != ''"]}}.`},
	{problemPart: "is not a node field", hint: "A patch sets one node field (verify, settings, in, rules, covers …) to a value of that field's shape; it never invents a field."},
	{problemPart: "is not an output of the block", hint: "A block's output fields are fixed (block_settings shows each block's out): http.read_each outputs items, http.read outputs status, body and headers, text.format outputs text. Declare the node's out schema with those fields and bind the next node to one of them, for example items: fetch_items.out.items."},
	{problemPart: "is required", hint: "Fill every required setting of the block (see block_settings), or pick the block made for the step."},
	{problemPart: "settings.method: must be one of the listed values", hint: "http.read only reads, so its method is GET and it sends no body. For a step that sends or changes something at a service, use a connector: an action node with uses \"mcp:<server>/<tool>\" and effects external_write."},
}

// PersonAskedForNoAI reports whether the person asked for no AI: their own processing answer is "list", or, when
// they gave no processing answer, the goal says so in whole words ("no AI summary", "without AI" …).
func PersonAskedForNoAI(intent *intakemodels.IntentContract) bool {
	if intent == nil {
		return false
	}
	// The person's own processing answer decides; the goal's words count only when they gave none.
	processing, isRecorded := intake.FindAssumption(intent, processingSlot)
	if isRecorded && !processing.Assumed {
		return strings.EqualFold(strings.TrimSpace(processing.Value), processingListOnly)
	}
	return intake.GoalAsksForNoAI(intent.Goal)
}

// noAIPromptLine is the rule line that forbids llm blocks when the person asked for no AI, else "".
func noAIPromptLine(intent *intakemodels.IntentContract) string {
	if !PersonAskedForNoAI(intent) {
		return ""
	}
	return noAIRuleLine
}

// NoAIProblems lists every llm node of a spec whose person asked for no AI, as a problem for the repair.
func NoAIProblems(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []string {
	if spec == nil || !PersonAskedForNoAI(intent) {
		return nil
	}
	problems := []string{}
	for index, node := range spec.Nodes {
		if callsAModel(node) {
			problems = append(problems, fmt.Sprintf("spec: nodes[%d] (%s, block %s): the person asked for no AI step", index, node.ID, node.Block))
		}
	}
	return problems
}

// BlockOutProblems lists every block node whose declared out schema names a field its block never outputs (such as
// "body" on http.read_each, which outputs "items"): the next node would bind to a field that never comes. Blocks
// with an open output (code.custom, fields.set) are not checked.
func BlockOutProblems(spec *designmodels.WorkflowSpec) []string {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if spec == nil || err != nil {
		return nil
	}
	problems := []string{}
	for index, node := range spec.Nodes {
		block, isKnown := catalogue.Definition(node.Block)
		outputs := blockOutputNames(block)
		if !isKnown || len(outputs) == 0 {
			continue
		}
		for _, field := range declaredOutFields(spec, node) {
			if !outputs[field] {
				problems = append(problems, fmt.Sprintf("spec: nodes[%d] (%s, block %s): out field %q is not an output of the block (it outputs %s)",
					index, node.ID, node.Block, field, strings.Join(sortedNames(outputs), ", ")))
			}
		}
	}
	return problems
}

// blockOutputNames lists the output fields a block declares; empty for a block whose output is open.
func blockOutputNames(block definitions.BlockDefinition) map[string]bool {
	names := map[string]bool{}
	properties, _ := block.Out["properties"].(map[string]any)
	for name := range properties {
		names[name] = true
	}
	return names
}

// declaredOutFields lists the top-level fields of the schema a node declares as its output, in name order.
func declaredOutFields(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) []string {
	fields := []string{}
	for name := range spec.Schemas[node.Out.Schema].Properties {
		fields = append(fields, name)
	}
	sort.Strings(fields)
	return fields
}

// sortedNames returns the names of a set in name order.
func sortedNames(names map[string]bool) []string {
	sorted := []string{}
	for name := range names {
		sorted = append(sorted, name)
	}
	sort.Strings(sorted)
	return sorted
}

// callsAModel reports whether a node calls a model: an llm or agent node, or one of the model blocks.
func callsAModel(node designmodels.SpecNode) bool {
	return node.Kind == llmNodeKind || node.Kind == agentNodeKind || node.Block == "text.write" || node.Block == "agent.task"
}

// AutoFixBlockNodes fixes what a block decides on its own, on a copy of the spec, and returns the notes: a node's
// kind and effects become its block's, and an invented setting whose value says nothing (none, false, empty) is
// removed. An invented setting with a real value stays, so the architect fixes its meaning.
func AutoFixBlockNodes(spec *designmodels.WorkflowSpec) (*designmodels.WorkflowSpec, []string, error) {
	if spec == nil {
		return nil, nil, nil
	}
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		return spec, nil, err
	}
	fixed := *spec
	fixed.Nodes = append([]designmodels.SpecNode{}, spec.Nodes...)
	notes := []string{}
	for index := range fixed.Nodes {
		block, isKnown := catalogue.Definition(fixed.Nodes[index].Block)
		if !isKnown {
			continue
		}
		notes = append(notes, fixNodeToBlock(&fixed.Nodes[index], block)...)
	}
	return &fixed, notes, nil
}

// fixNodeToBlock sets the node's kind and effects to its block's and drops its empty invented settings. A node whose
// declared effects are stronger than its block's (text.write declared as a write) is left as it is: the node is
// meant to do something its block does not, so the check reports it and the architect picks the right block.
func fixNodeToBlock(node *designmodels.SpecNode, block definitions.BlockDefinition) []string {
	notes := []string{}
	if effectStrength[node.Effects] > effectStrength[block.Effects] {
		return notes
	}
	if node.Kind != block.Kind {
		notes = append(notes, fmt.Sprintf("%s: kind %q set to %q, the kind of block %s", node.ID, node.Kind, block.Kind, block.Block))
		node.Kind = block.Kind
	}
	if node.Effects != block.Effects {
		notes = append(notes, fmt.Sprintf("%s: effects %q set to %q, the effects of block %s", node.ID, node.Effects, block.Effects, block.Block))
		node.Effects = block.Effects
	}
	return append(notes, dropEmptyUnknownSettings(node, block)...)
}

// dropEmptyUnknownSettings removes each setting the block does not have whose value is empty, none or false.
func dropEmptyUnknownSettings(node *designmodels.SpecNode, block definitions.BlockDefinition) []string {
	known := blockSettingNames(block)
	notes := []string{}
	settings := map[string]any{}
	for name, value := range node.Settings {
		if !known[name] && isEmptySettingValue(value) {
			notes = append(notes, fmt.Sprintf("%s: setting %s removed (block %s has no such setting)", node.ID, name, block.Block))
			continue
		}
		settings[name] = value
	}
	if len(node.Settings) > 0 {
		node.Settings = settings
	}
	sort.Strings(notes)
	return notes
}

// blockSettingNames lists the setting names a block's settings schema declares.
func blockSettingNames(block definitions.BlockDefinition) map[string]bool {
	names := map[string]bool{}
	properties, _ := block.Settings["properties"].(map[string]any)
	for name := range properties {
		names[name] = true
	}
	return names
}

// isEmptySettingValue reports whether a setting value carries no meaning: nil, false, an empty text or "none".
func isEmptySettingValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return true
	case bool:
		return !typed
	case string:
		trimmed := strings.ToLower(strings.TrimSpace(typed))
		return trimmed == "" || trimmed == "none" || trimmed == "null"
	}
	return false
}

// RepairHints returns one line per kind of problem that says how to fix it, in a fixed order, each once.
func RepairHints(problems []string) []string {
	hints := []string{}
	for _, entry := range repairHintsByProblem {
		for _, problem := range problems {
			if strings.Contains(problem, entry.problemPart) {
				hints = append(hints, entry.hint)
				break
			}
		}
	}
	return hints
}

// blockSettingsForRepair lists the settings schema of each block the spec uses and of the blocks a hint names, so
// the architect sees what each block really takes.
func blockSettingsForRepair(spec *designmodels.WorkflowSpec) map[string]any {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		return nil
	}
	names := []string{blockFileWrite, blockHTTPReadEach, blockTextFormat, "fields.set", "code.custom"}
	if spec != nil {
		for _, node := range spec.Nodes {
			names = append(names, node.Block)
		}
	}
	settings := map[string]any{}
	for _, name := range names {
		if block, isKnown := catalogue.Definition(name); isKnown {
			settings[name] = map[string]any{"says": block.Says, "settings": block.Settings, "out": block.Out}
		}
	}
	return settings
}
