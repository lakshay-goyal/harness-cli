package definitions

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// The exact reasons of S34 §4.8, plus two for spec parts §4.8 does not cover (node id, timeout duration).
const (
	unsupportedUsesReason            = "uses must look like mcp:<connector>/<operation>"
	unsupportedBindingFormReason     = "input binding must look like <node>.out or <node>.out.<field>"
	unsupportedBindingOrderReason    = "input binding names node %q, which does not run before this node"
	unsupportedKeyReason             = "idempotency key must be sha256(<part>, …) with parts run_id, <node>.out or <node>.out.<field>"
	unsupportedMissingKeyReason      = "a node that writes needs an idempotency key"
	unsupportedRetryMaxReason        = "retry max must be 10 or less"
	unsupportedRetryOnReason         = "retry on %q is not 429, 5xx, timeout or 500-599"
	unsupportedUnknownEdgeNodeReason = "edge names unknown node %q"
	unsupportedCycleReason           = "the edges form a cycle through %s"
	unsupportedOnFailReason          = "on_fail must be stop or route(<direct successor>)"
	unsupportedTimeZoneReason        = "a schedule or poll trigger needs tz or the intent's owner_timezone"
	unsupportedNodeIDReason          = "node id must start with a-z and use only a-z, 0-9 and _"
	unsupportedNodeIDLengthReason    = "node id must be at most %d characters, because files are named after it"
	unsupportedRepeatedNodeIDReason  = "this node id is used twice; give every node its own id"
	unsupportedTimeoutReason         = "timeout must be a positive duration such as 30s"
)

// MaxNodeIDLength is the most characters a node id may have. The longest generated file name holds two ids,
// tests/edges/<from>__<to>.test.ts, and must stay below the 255 bytes a file system allows.
const MaxNodeIDLength = 100

// Node and field names that unsupported errors use when no single node is at fault.
const (
	// UnsupportedEdgesName is the field name used when an edge problem belongs to no single node.
	UnsupportedEdgesName   = "edges"
	unsupportedTriggerName = "trigger"
	onFailField            = "on_fail"
	// UnsupportedTimeZonePath is the spec path of a missing trigger time zone.
	UnsupportedTimeZonePath = "trigger.tz"
)

// Retry mapping of S34 R19: S26's RetryPolicy limits, the fixed delays every node gets and the retry.on values.
const (
	maxNodeRetries                = 10
	retryBaseDelayMilliseconds    = 1000
	retryMaxDelayMilliseconds     = 60000
	retryMaxRetryAfterSeconds     = 300
	lowestRetryableServerStatus   = 500
	highestRetryableServerStatus  = 599
	retryOnTooManyRequests        = "429"
	retryOnAnyServerError         = "5xx"
	retryOnTimeout                = "timeout"
	retryOnExactServerErrorLength = 3
)

// defaultHumanTimeout is a human node's timeout when the spec gives none.
const defaultHumanTimeout = 24 * time.Hour

// Idempotency key grammar of S34 R18: sha256(<part>, …) where a part may be run_id.
const (
	runIDKeyPart                 = "run_id"
	idempotencyKeyFunctionPrefix = "sha256("
	idempotencyKeyFunctionSuffix = ")"
)

// Check on_fail values of S34 R21: stop or route(<direct successor>).
const (
	// OnFailStop is the on_fail text that ends the run when the check fails.
	OnFailStop        = "stop"
	onFailRoutePrefix = "route("
	onFailRouteSuffix = ")"
)

// LLM prompt files of S34 §4.6: prompts/<id>.md, with a placeholder line when the spec has no prompt text.
const (
	llmPromptFolder           = "prompts/"
	LLMPromptFileSuffix       = ".md"
	llmPromptPlaceholderStart = "Write the prompt for "
	llmPromptPlaceholderEnd   = " here."
)

// defaultRetryOn is retry.on when the spec gives none (S34 R19).
var defaultRetryOn = []string{retryOnTooManyRequests, retryOnAnyServerError, retryOnTimeout}

// Patterns of the spec text the target parses.
var (
	typeScriptUsesPattern = regexp.MustCompile(`^mcp:([a-z0-9][a-z0-9._-]*)/([A-Za-z0-9_.-]+)$`)
	// BindingPattern matches an input binding such as <node>.out, <node>.out.<field> or an optional <node>.out.<field>?.
	BindingPattern = regexp.MustCompile(`^([a-z][a-z0-9_]*)\.out(?:\.([A-Za-z_][A-Za-z0-9_]*)(\?)?)?$`)
	// NodeIDPattern matches a node id: lower-case letters, digits and underscores, starting with a letter.
	NodeIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
)

// typeScriptNodeDefinition is the canonical JSON of one node (S34 §4.6). The field order is the JSON key order.
type typeScriptNodeDefinition struct {
	ID                  string                            `json:"id"`
	Kind                string                            `json:"kind"`
	Effects             string                            `json:"effects"`
	Connector           string                            `json:"connector,omitempty"`
	Operation           string                            `json:"operation,omitempty"`
	Inputs              map[string]typeScriptInputBinding `json:"inputs"`
	IdempotencyKey      []typeScriptKeyPart               `json:"idempotency_key,omitempty"`
	Replay              string                            `json:"replay"`
	Retry               typeScriptRetryPolicy             `json:"retry"`
	TimeoutMilliseconds int64                             `json:"timeout_ms,omitempty"`
	Model               string                            `json:"model,omitempty"`
	Role                string                            `json:"role,omitempty"`
	Goal                string                            `json:"goal,omitempty"`
	Backstory           string                            `json:"backstory,omitempty"`
	PromptFile          string                            `json:"prompt_file,omitempty"`
	OutputSchema        string                            `json:"output_schema,omitempty"`
	Human               *typeScriptHumanGate              `json:"human,omitempty"`
	Tools               []string                          `json:"tools,omitempty"`
	StepCap             int                               `json:"step_cap,omitempty"`
	OnFail              string                            `json:"on_fail,omitempty"`
	Rules               []string                          `json:"rules,omitempty"`
	Covers              []string                          `json:"covers,omitempty"`
}

// typeScriptInputBinding names an earlier node's output, or one field of it.
type typeScriptInputBinding struct {
	Node     string `json:"node"`
	Field    string `json:"field,omitempty"`
	Optional bool   `json:"optional,omitempty"`
}

// typeScriptKeyPart is one idempotency key part: {"run_id":true} or a binding.
type typeScriptKeyPart struct {
	RunID    bool   `json:"run_id,omitempty"`
	Node     string `json:"node,omitempty"`
	Field    string `json:"field,omitempty"`
	Optional bool   `json:"optional,omitempty"`
}

// typeScriptRetryPolicy is S26's RetryPolicy, in its key order.
type typeScriptRetryPolicy struct {
	RetryOn               []string `json:"retryOn"`
	MaxRetries            int      `json:"maxRetries"`
	Backoff               string   `json:"backoff"`
	RespectRetryAfter     bool     `json:"respectRetryAfter"`
	BaseDelayMilliseconds int      `json:"baseDelayMilliseconds"`
	MaxDelayMilliseconds  int      `json:"maxDelayMilliseconds"`
	MaxRetryAfterSeconds  int      `json:"maxRetryAfterSeconds"`
	Seed                  int      `json:"seed"`
}

// typeScriptHumanGate is a human node's approval settings.
type typeScriptHumanGate struct {
	Channel             string `json:"channel"`
	TimeoutMilliseconds int64  `json:"timeout_ms"`
	When                string `json:"when,omitempty"`
}

// typeScriptTrigger is the trigger workflow.ts exports.
type typeScriptTrigger struct {
	Type     string `json:"type"`
	Cron     string `json:"cron,omitempty"`
	Every    string `json:"every,omitempty"`
	TimeZone string `json:"time_zone,omitempty"`
}

// buildNodeDefinition checks one node and returns its canonical definition JSON.
func buildNodeDefinition(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, runPositions map[string]int) (string, error) {
	if node.Block != "" {
		return BuildBlockNodeDefinition(spec, node)
	}
	if err := checkNodeIDForDefinition(spec, node); err != nil {
		return "", err
	}
	definition := typeScriptNodeDefinition{
		ID:           node.ID,
		Kind:         node.Kind,
		Effects:      TextOrDefault(node.Effects, designmodels.NodeEffectNone),
		Replay:       TextOrDefault(node.Replay, designmodels.NodeReplayUnsafe),
		Model:        node.Model,
		Role:         node.Role,
		Goal:         node.Goal,
		Backstory:    node.Backstory,
		PromptFile:   promptFileFor(node),
		OutputSchema: node.Out.Schema,
		Tools:        node.Tools,
		StepCap:      node.StepCap,
		OnFail:       node.OnFail,
		Rules:        node.Rules,
		Covers:       node.Covers,
	}
	if err := fillNodeDefinition(&definition, node, runPositions); err != nil {
		return "", err
	}
	if err := validateNodeDefinition(spec, node); err != nil {
		return "", err
	}
	return shared.JSONText(definition), nil
}

// checkNodeIDForDefinition checks the node id's shape and, for a new spec, its length.
func checkNodeIDForDefinition(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) error {
	if err := checkNodeIDShape(node); err != nil {
		return err
	}
	if err := checkNodeIDLength(node); err != nil && !IsOlderSpec(spec) {
		return err
	}
	return nil
}

// fillNodeDefinition fills connector, bindings, retry and timeout fields from the node.
func fillNodeDefinition(definition *typeScriptNodeDefinition, node designmodels.SpecNode, runPositions map[string]int) error {
	if err := fillConnector(definition, node); err != nil {
		return err
	}
	if err := fillInputsAndKey(definition, node, runPositions); err != nil {
		return err
	}
	return fillRetryAndTimeouts(definition, node)
}

// validateNodeDefinition checks on_fail and the per-kind node rules.
func validateNodeDefinition(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) error {
	if err := CheckOnFailForm(node); err != nil && !IsOlderSpec(spec) {
		return err
	}
	return checkNodeKindRules(spec, node)
}

// checkNodeIDShape refuses an id that cannot be a folder name and a code name.
func checkNodeIDShape(node designmodels.SpecNode) error {
	if !NodeIDPattern.MatchString(node.ID) {
		return builderrors.NewErrCompileSpecUnsupported(node.ID, "id", unsupportedNodeIDReason)
	}
	return nil
}

// checkNodeIDLength refuses an id that is too long for a file name. It is new in slice 8, so callers make it a warning
// for a spec without a target.
func checkNodeIDLength(node designmodels.SpecNode) error {
	if len(node.ID) > MaxNodeIDLength {
		return builderrors.NewErrCompileSpecUnsupported(node.ID, "id", fmt.Sprintf(unsupportedNodeIDLengthReason, MaxNodeIDLength))
	}
	return nil
}

// fillConnector sets connector and operation from uses.
func fillConnector(definition *typeScriptNodeDefinition, node designmodels.SpecNode) error {
	if strings.TrimSpace(node.Uses) == "" {
		return nil
	}
	connector, operation, err := parseUses(node)
	if err != nil {
		return err
	}
	definition.Connector = connector
	definition.Operation = operation
	return nil
}

// fillInputsAndKey maps the input bindings and the idempotency key.
func fillInputsAndKey(definition *typeScriptNodeDefinition, node designmodels.SpecNode, runPositions map[string]int) error {
	definition.Inputs = map[string]typeScriptInputBinding{}
	for _, inputName := range SortedInputNames(node) {
		binding, err := parseInputBinding(node, node.In[inputName], runPositions)
		if err != nil {
			return err
		}
		definition.Inputs[inputName] = binding
	}
	keyParts, err := parseIdempotencyKey(node, runPositions)
	if err != nil {
		return err
	}
	definition.IdempotencyKey = keyParts
	return nil
}

// fillRetryAndTimeouts maps the retry policy, the node timeout and the human gate.
func fillRetryAndTimeouts(definition *typeScriptNodeDefinition, node designmodels.SpecNode) error {
	retryPolicy, err := mapRetryPolicy(node)
	if err != nil {
		return err
	}
	definition.Retry = retryPolicy
	timeoutMilliseconds, err := durationMilliseconds(node.ID, "timeout", node.Timeout, 0)
	if err != nil {
		return err
	}
	definition.TimeoutMilliseconds = timeoutMilliseconds
	if node.Human == nil {
		return nil
	}
	humanTimeout, err := durationMilliseconds(node.ID, "human.timeout", node.Human.Timeout, defaultHumanTimeout)
	if err != nil {
		return err
	}
	definition.Human = &typeScriptHumanGate{Channel: node.Human.Channel, TimeoutMilliseconds: humanTimeout, When: node.Human.When}
	return nil
}

// checkNodeKindRules runs the rules of check nodes (on_fail) and llm nodes (an object output schema).
func checkNodeKindRules(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) error {
	if node.Kind == designmodels.NodeKindCheck {
		return checkOnFail(spec, node)
	}
	if node.Kind == designmodels.NodeKindLLM && node.Out.Schema != "" {
		return checkLLMOutputSchema(spec, node)
	}
	return nil
}

// SplitUses splits "mcp:<connector>/<operation>" into its two parts; ok is false for any other text.
func SplitUses(uses string) (connector string, operation string, ok bool) {
	match := typeScriptUsesPattern.FindStringSubmatch(uses)
	if match == nil {
		return "", "", false
	}
	return match[1], match[2], true
}

// parseUses splits "mcp:<connector>/<operation>" into its two parts.
func parseUses(node designmodels.SpecNode) (string, string, error) {
	connector, operation, ok := SplitUses(node.Uses)
	if !ok {
		return "", "", builderrors.NewErrCompileSpecUnsupported(node.ID, "uses", unsupportedUsesReason)
	}
	return connector, operation, nil
}

// parseInputBinding turns "<node>.out" or "<node>.out.<field>" into a binding to a node that runs earlier.
func parseInputBinding(node designmodels.SpecNode, bindingText string, runPositions map[string]int) (typeScriptInputBinding, error) {
	match := BindingPattern.FindStringSubmatch(strings.TrimSpace(bindingText))
	if match == nil {
		return typeScriptInputBinding{}, builderrors.NewErrCompileSpecUnsupported(node.ID, "in", unsupportedBindingFormReason)
	}
	if !runsBefore(match[1], node.ID, runPositions) {
		return typeScriptInputBinding{}, builderrors.NewErrCompileSpecUnsupported(node.ID, "in", fmt.Sprintf(unsupportedBindingOrderReason, match[1]))
	}
	return typeScriptInputBinding{Node: match[1], Field: match[2], Optional: match[3] == "?"}, nil
}

// runsBefore reports whether the earlier node exists and comes before the later node in the run order.
// Nil positions mean the edges are broken and there is no run order: the edge problem is reported on its own, so
// nothing more is refused here.
func runsBefore(earlierNodeID string, laterNodeID string, runPositions map[string]int) bool {
	if runPositions == nil {
		return true
	}
	earlierPosition, earlierExists := runPositions[earlierNodeID]
	return earlierExists && earlierPosition < runPositions[laterNodeID]
}

// parseIdempotencyKey parses "sha256(<part>, …)" or a single part into key parts. A node that writes needs a key.
func parseIdempotencyKey(node designmodels.SpecNode, runPositions map[string]int) ([]typeScriptKeyPart, error) {
	keyText := strings.TrimSpace(node.IdempotencyKey)
	if keyText == "" {
		if node.Effects == designmodels.NodeEffectWrite || node.Effects == designmodels.NodeEffectExternalWrite {
			return nil, builderrors.NewErrCompileSpecUnsupported(node.ID, "idempotency_key", unsupportedMissingKeyReason)
		}
		return nil, nil
	}
	partTexts := []string{keyText}
	if strings.HasPrefix(keyText, idempotencyKeyFunctionPrefix) && strings.HasSuffix(keyText, idempotencyKeyFunctionSuffix) {
		inner := strings.TrimSuffix(strings.TrimPrefix(keyText, idempotencyKeyFunctionPrefix), idempotencyKeyFunctionSuffix)
		partTexts = strings.Split(inner, ",")
	}
	keyParts := []typeScriptKeyPart{}
	for _, partText := range partTexts {
		keyPart, isValid := parseKeyPart(strings.TrimSpace(partText), node.ID, runPositions)
		if !isValid {
			return nil, builderrors.NewErrCompileSpecUnsupported(node.ID, "idempotency_key", unsupportedKeyReason)
		}
		keyParts = append(keyParts, keyPart)
	}
	return keyParts, nil
}

// parseKeyPart parses run_id, <node>.out or <node>.out.<field> naming an earlier node.
func parseKeyPart(partText string, nodeID string, runPositions map[string]int) (typeScriptKeyPart, bool) {
	if partText == runIDKeyPart {
		return typeScriptKeyPart{RunID: true}, true
	}
	match := BindingPattern.FindStringSubmatch(partText)
	if len(match) == 0 || !runsBefore(match[1], nodeID, runPositions) {
		return typeScriptKeyPart{}, false
	}
	return typeScriptKeyPart{Node: match[1], Field: match[2], Optional: match[3] == "?"}, true
}

// mapRetryPolicy maps a node's retry block to S26's RetryPolicy (S34 R19).
func mapRetryPolicy(node designmodels.SpecNode) (typeScriptRetryPolicy, error) {
	retryPolicy := typeScriptRetryPolicy{
		RetryOn:               defaultRetryOn,
		Backoff:               designmodels.RetryBackoffExponential,
		BaseDelayMilliseconds: retryBaseDelayMilliseconds,
		MaxDelayMilliseconds:  retryMaxDelayMilliseconds,
		MaxRetryAfterSeconds:  retryMaxRetryAfterSeconds,
	}
	if node.Retry == nil {
		return retryPolicy, nil
	}
	if err := checkRetryMax(node); err != nil {
		return typeScriptRetryPolicy{}, err
	}
	for _, retryOn := range node.Retry.On {
		if err := checkRetryOn(node, retryOn); err != nil {
			return typeScriptRetryPolicy{}, err
		}
	}
	if len(node.Retry.On) > 0 {
		retryPolicy.RetryOn = node.Retry.On
	}
	retryPolicy.MaxRetries = node.Retry.Max
	retryPolicy.Backoff = TextOrDefault(node.Retry.Backoff, designmodels.RetryBackoffExponential)
	retryPolicy.RespectRetryAfter = node.Retry.RespectRetryAfter
	return retryPolicy, nil
}

// checkRetryMax refuses more retries than the runtime allows.
func checkRetryMax(node designmodels.SpecNode) error {
	if node.Retry.Max > maxNodeRetries {
		return builderrors.NewErrCompileSpecUnsupported(node.ID, "retry", unsupportedRetryMaxReason)
	}
	return nil
}

// checkRetryOn refuses a retry.on entry the runtime cannot recognise.
func checkRetryOn(node designmodels.SpecNode, retryOn string) error {
	if !isRetryableCondition(retryOn) {
		return builderrors.NewErrCompileSpecUnsupported(node.ID, "retry", fmt.Sprintf(unsupportedRetryOnReason, retryOn))
	}
	return nil
}

// isRetryableCondition reports whether a retry.on entry is 429, 5xx, timeout or a status from 500 to 599.
func isRetryableCondition(retryOn string) bool {
	if retryOn == retryOnTooManyRequests || retryOn == retryOnAnyServerError || retryOn == retryOnTimeout {
		return true
	}
	if len(retryOn) != retryOnExactServerErrorLength {
		return false
	}
	status, err := strconv.Atoi(retryOn)
	return err == nil && status >= lowestRetryableServerStatus && status <= highestRetryableServerStatus
}

// durationMilliseconds parses a Go duration such as 30s into milliseconds; blank gives the default.
func durationMilliseconds(nodeID string, field string, durationText string, defaultDuration time.Duration) (int64, error) {
	if strings.TrimSpace(durationText) == "" {
		return defaultDuration.Milliseconds(), nil
	}
	duration, err := time.ParseDuration(durationText)
	if err != nil || duration <= 0 {
		return 0, builderrors.NewErrCompileSpecUnsupported(nodeID, field, unsupportedTimeoutReason)
	}
	return duration.Milliseconds(), nil
}

// OrderNodes sorts the nodes over the edges with Kahn's method; ties go to the node that comes first in the spec.
func OrderNodes(spec *designmodels.WorkflowSpec) ([]designmodels.SpecNode, error) {
	if err := FirstRefusal(findUnknownEdgeNodes(spec)); err != nil {
		return nil, err
	}
	incomingEdgeCount := map[string]int{}
	for _, edge := range spec.Edges {
		incomingEdgeCount[edge[1]]++
	}
	placed := map[string]bool{}
	orderedNodes := []designmodels.SpecNode{}
	for len(orderedNodes) < len(spec.Nodes) {
		nextIndex := firstReadyNodeIndex(spec.Nodes, placed, incomingEdgeCount)
		if nextIndex < 0 {
			return nil, builderrors.NewErrCompileSpecUnsupported(UnsupportedEdgesName, UnsupportedEdgesName, fmt.Sprintf(unsupportedCycleReason, unplacedNodeList(spec.Nodes, placed)))
		}
		nextNode := spec.Nodes[nextIndex]
		placed[nextNode.ID] = true
		orderedNodes = append(orderedNodes, nextNode)
		for _, edge := range spec.Edges {
			if edge[0] == nextNode.ID {
				incomingEdgeCount[edge[1]]--
			}
		}
	}
	return orderedNodes, nil
}

// findUnknownEdgeNodes lists every edge end that names no node.
func findUnknownEdgeNodes(spec *designmodels.WorkflowSpec) []types.UnsupportedSpecPart {
	knownNodes := map[string]bool{}
	for _, node := range spec.Nodes {
		knownNodes[node.ID] = true
	}
	parts := []types.UnsupportedSpecPart{}
	for edgeIndex, edge := range spec.Edges {
		for endIndex, edgeEnd := range edge {
			if knownNodes[edgeEnd] {
				continue
			}
			refusal := builderrors.NewErrCompileSpecUnsupported(UnsupportedEdgesName, UnsupportedEdgesName, fmt.Sprintf(unsupportedUnknownEdgeNodeReason, edgeEnd))
			parts = AppendRefusal(parts, fmt.Sprintf("%s[%d][%d]", UnsupportedEdgesName, edgeIndex, endIndex), refusal)
		}
	}
	return parts
}

// findRepeatedNodeIDs lists every node whose id an earlier node already has: such a design has no run order.
func findRepeatedNodeIDs(spec *designmodels.WorkflowSpec) []types.UnsupportedSpecPart {
	parts := []types.UnsupportedSpecPart{}
	repeatedIndexes := RepeatedNodeIndexes(spec.Nodes)
	for nodeIndex, node := range spec.Nodes {
		if repeatedIndexes[nodeIndex] {
			refusal := builderrors.NewErrCompileSpecUnsupported(node.ID, "id", unsupportedRepeatedNodeIDReason)
			parts = AppendRefusal(parts, NodePath(nodeIndex)+".id", refusal)
		}
	}
	return parts
}

// RepeatedNodeIndexes returns the index of every node whose id an earlier node already has. It is the one copy of this
// rule: the targets and the design rules both call it.
func RepeatedNodeIndexes(nodes []designmodels.SpecNode) map[int]bool {
	repeatedIndexes := map[int]bool{}
	seenNodeIDs := map[string]bool{}
	for nodeIndex, node := range nodes {
		if seenNodeIDs[node.ID] {
			repeatedIndexes[nodeIndex] = true
		}
		seenNodeIDs[node.ID] = true
	}
	return repeatedIndexes
}

// firstReadyNodeIndex returns the index of the first unplaced node with no incoming edge left, or -1.
func firstReadyNodeIndex(nodes []designmodels.SpecNode, placed map[string]bool, incomingEdgeCount map[string]int) int {
	for index, node := range nodes {
		if !placed[node.ID] && incomingEdgeCount[node.ID] == 0 {
			return index
		}
	}
	return -1
}

// unplacedNodeList returns the ids of the nodes that are not placed, in spec order, comma-separated.
func unplacedNodeList(nodes []designmodels.SpecNode, placed map[string]bool) string {
	unplaced := []string{}
	for _, node := range nodes {
		if !placed[node.ID] {
			unplaced = append(unplaced, node.ID)
		}
	}
	return strings.Join(unplaced, ", ")
}

// CheckOnFailForm refuses an on_fail text that is not blank, stop or route(<id>). No generated project can act on free
// text, so without this check the instruction would be dropped and nobody would know.
func CheckOnFailForm(node designmodels.SpecNode) error {
	if HasKnownOnFailForm(node.OnFail) {
		return nil
	}
	return builderrors.NewErrCompileSpecUnsupported(node.ID, onFailField, unsupportedOnFailReason)
}

// HasKnownOnFailForm reports whether an on_fail text is blank, stop or route(<id>) after trimming. It is the one copy of
// this rule: the targets and the design rules both call it.
func HasKnownOnFailForm(onFail string) bool {
	trimmedText := strings.TrimSpace(onFail)
	_, isRoute := OnFailRouteTarget(trimmedText)
	return trimmedText == "" || trimmedText == OnFailStop || isRoute
}

// checkOnFail accepts a blank on_fail, stop, or route(<id>) where <id> is a direct successor of the check.
func checkOnFail(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) error {
	onFail := strings.TrimSpace(node.OnFail)
	if onFail == "" || onFail == OnFailStop {
		return nil
	}
	if routeTarget, isRoute := OnFailRouteTarget(onFail); isRoute && isDirectSuccessor(spec, node.ID, routeTarget) {
		return nil
	}
	return builderrors.NewErrCompileSpecUnsupported(node.ID, onFailField, unsupportedOnFailReason)
}

// OnFailRouteTarget returns the node id of an on_fail text route(<id>); false means the text is not a route.
func OnFailRouteTarget(onFail string) (string, bool) {
	routeTarget, hasRouteShape := OnFailRouteText(onFail)
	return routeTarget, hasRouteShape && strings.TrimSpace(routeTarget) != ""
}

// OnFailRouteText returns what stands between the brackets of an on_fail text route(<...>), after trimming the text.
// It is true for route() too, so a caller can tell "a route with no target" from "not a route".
func OnFailRouteText(onFail string) (string, bool) {
	trimmedText := strings.TrimSpace(onFail)
	if !strings.HasPrefix(trimmedText, onFailRoutePrefix) || !strings.HasSuffix(trimmedText, onFailRouteSuffix) {
		return "", false
	}
	return strings.TrimSuffix(strings.TrimPrefix(trimmedText, onFailRoutePrefix), onFailRouteSuffix), true
}

// isDirectSuccessor reports whether an edge goes from one node straight to the other.
func isDirectSuccessor(spec *designmodels.WorkflowSpec, fromNodeID string, toNodeID string) bool {
	for _, edge := range spec.Edges {
		if edge[0] == fromNodeID && edge[1] == toNodeID {
			return true
		}
	}
	return false
}

// buildTriggerJSON returns the trigger as JSON. A schedule or poll trigger needs a time zone: trigger.tz,
// else the intent's owner_timezone.
func buildTriggerJSON(trigger designmodels.SpecTrigger, intent *intakemodels.IntentContract) (string, error) {
	timeZone, err := TriggerTimeZone(trigger, intent)
	if err != nil {
		return "", err
	}
	return shared.JSONText(typeScriptTrigger{Type: trigger.Type, Cron: trigger.Cron, Every: trigger.Every, TimeZone: timeZone}), nil
}

// TriggerTimeZone picks the time zone of a trigger (S34 R22).
func TriggerTimeZone(trigger designmodels.SpecTrigger, intent *intakemodels.IntentContract) (string, error) {
	specTimeZone := strings.TrimSpace(trigger.Timezone)
	if specTimeZone != "" {
		return specTimeZone, nil
	}
	if trigger.Type != designmodels.SpecTriggerSchedule && trigger.Type != designmodels.SpecTriggerPoll {
		return "", nil
	}
	if intent != nil && strings.TrimSpace(intent.OwnerTimezone) != "" {
		return strings.TrimSpace(intent.OwnerTimezone), nil
	}
	return "", builderrors.NewErrCompileSpecUnsupported(unsupportedTriggerName, "tz", unsupportedTimeZoneReason)
}

// PromptFilePath returns prompts/<id>.md for a node.
func PromptFilePath(nodeID string) string {
	return llmPromptFolder + nodeID + LLMPromptFileSuffix
}

// promptFileFor returns prompts/<id>.md for an llm node, and "" for every other kind.
func promptFileFor(node designmodels.SpecNode) string {
	if node.Kind != designmodels.NodeKindLLM {
		return ""
	}
	return PromptFilePath(node.ID)
}

// PromptStubText is the text of an llm node's prompt stub: the spec's prompt, unless it is blank or names a .md file.
func PromptStubText(node designmodels.SpecNode) string {
	prompt := strings.TrimSpace(node.Prompt)
	if prompt == "" || strings.HasSuffix(prompt, LLMPromptFileSuffix) {
		return llmPromptPlaceholderStart + node.ID + llmPromptPlaceholderEnd
	}
	return node.Prompt
}

// NodeKindHasBody reports whether nodes of a kind have a body.ts the LLM writes.
func NodeKindHasBody(kind string) bool {
	switch kind {
	case designmodels.NodeKindLLM, designmodels.NodeKindAgent, designmodels.NodeKindTransform, designmodels.NodeKindCheck, designmodels.NodeKindBranch:
		return true
	}
	return false
}

// TextOrDefault returns the text, or the default when the text is blank.
func TextOrDefault(text string, defaultText string) string {
	if strings.TrimSpace(text) == "" {
		return defaultText
	}
	return text
}
