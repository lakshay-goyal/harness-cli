package design

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strconv"
	"strings"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/services/shared"
)

// The deterministic data blocks the skeleton binds by itself and the repair prompt always shows.
const (
	blockFileWrite    = "file.write"
	blockHTTPReadEach = "http.read_each"
	blockTextFormat   = "text.format"
)

// shortDesignBlock is one line of the short block list in the first design call: no schemas, no examples.
type shortDesignBlock struct {
	Block   string `json:"block"`
	Kind    string `json:"kind"`
	Effects string `json:"effects"`
	Says    string `json:"says"`
}

// shortDesignBlocks lists the blocks ready for the framework in a compact form, sorted by block name.
func shortDesignBlocks(framework string) ([]shortDesignBlock, error) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		return nil, err
	}
	blocks := []shortDesignBlock{}
	for _, definition := range catalogue.BlocksForFramework(framework) {
		blocks = append(blocks, shortDesignBlock{Block: definition.Block, Kind: definition.Kind, Effects: definition.Effects, Says: definition.Says})
	}
	sort.Slice(blocks, func(left int, right int) bool { return blocks[left].Block < blocks[right].Block })
	return blocks, nil
}

// parseDesignBlockPlan decodes the first call's strict answer.
func parseDesignBlockPlan(raw json.RawMessage) (designmodels.DesignBlockPlan, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return designmodels.DesignBlockPlan{}, designerrors.NewErrPlanInvalid([]string{"the block plan structured output is missing"})
	}
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	var plan designmodels.DesignBlockPlan
	if err := decoder.Decode(&plan); err != nil {
		return designmodels.DesignBlockPlan{}, designerrors.NewErrPlanInvalid([]string{"the block plan does not match its format: " + err.Error()})
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return designmodels.DesignBlockPlan{}, designerrors.NewErrPlanInvalid([]string{"there is data after the block plan"})
	}
	if len(plan.Blocks) == 0 {
		return designmodels.DesignBlockPlan{}, designerrors.NewErrPlanInvalid([]string{"blocks must have at least one entry"})
	}
	if len(plan.Blocks) > 50 {
		return designmodels.DesignBlockPlan{}, designerrors.NewErrPlanInvalid([]string{"blocks must have at most 50 entries"})
	}
	return plan, nil
}

// buildSpecSkeleton expands the chosen blocks into a spec skeleton with schemas and bindings from the catalogue.
func buildSpecSkeleton(run designRun, plan designmodels.DesignBlockPlan) (*designmodels.WorkflowSpec, error) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		return nil, err
	}
	spec := &designmodels.WorkflowSpec{
		Version: designmodels.CurrentWorkflowSpecVersion,
		ID:      "design-plan",
		Intent:  ".forge/intent.yaml",
		Trigger: skeletonTrigger(run.inputs.Intent),
		Schemas: map[string]designmodels.JSONSchemaSubset{},
		Nodes:   []designmodels.SpecNode{},
		Edges:   [][2]string{},
	}
	if run.inputs.Intent != nil && run.inputs.Intent.Target != nil {
		target := *run.inputs.Intent.Target
		spec.Target = &target
	}
	seenIDs := map[string]bool{}
	for _, choice := range plan.Blocks {
		if err := appendSkeletonNode(spec, catalogue, run.framework, &choice, seenIDs); err != nil {
			return nil, err
		}
	}
	applySkeletonBindings(spec)
	return spec, nil
}

// appendSkeletonNode validates one chosen block and adds its node, schema and edge to the sketch.
func appendSkeletonNode(spec *designmodels.WorkflowSpec, catalogue definitions.BlockCatalogue, framework string, choice *designmodels.DesignBlockChoice, seenIDs map[string]bool) error {
	choice.ID = strings.TrimSpace(choice.ID)
	choice.Block = strings.TrimSpace(choice.Block)
	if !NodeIDPattern.MatchString(choice.ID) || seenIDs[choice.ID] {
		return designerrors.NewErrDesignInternal("block plan", errors.New("node id "+strconv.Quote(choice.ID)+" is not a new valid id"))
	}
	definition, found := catalogue.Definition(choice.Block)
	if !found {
		return designerrors.NewErrDesignInternal("block plan", errors.New("unknown block "+strconv.Quote(choice.Block)))
	}
	if err := catalogue.SupportProblem(framework, choice.Block); err != nil {
		return designerrors.NewErrDesignInternal("block plan", err)
	}
	schemaName := SchemaTypeName(choice.ID) + "Out"
	schema, schemaErr := definitionSchema(definition)
	if schemaErr != nil {
		return designerrors.NewErrDesignInternal("block plan", schemaErr)
	}
	spec.Schemas[schemaName] = schema
	node := designmodels.SpecNode{
		ID: choice.ID, Kind: definition.Kind, Block: definition.Block,
		Effects: definition.Effects, Out: designmodels.NodeOutput{Schema: schemaName},
	}
	if len(spec.Nodes) > 0 {
		spec.Edges = append(spec.Edges, [2]string{spec.Nodes[len(spec.Nodes)-1].ID, node.ID})
	}
	spec.Nodes = append(spec.Nodes, node)
	seenIDs[choice.ID] = true
	return nil
}

// definitionSchema turns a block's out schema object into the spec schema subset.
func definitionSchema(definition definitions.BlockDefinition) (designmodels.JSONSchemaSubset, error) {
	data, err := json.Marshal(definition.Out)
	if err != nil {
		return designmodels.JSONSchemaSubset{}, err
	}
	var schema designmodels.JSONSchemaSubset
	if err := json.Unmarshal(data, &schema); err != nil {
		return designmodels.JSONSchemaSubset{}, err
	}
	if schema.Type == "" {
		schema.Type = "object"
	}
	return schema, nil
}

// skeletonTrigger copies the signed intent trigger into a spec trigger.
func skeletonTrigger(intent *intakemodels.IntentContract) designmodels.SpecTrigger {
	if intent == nil {
		return designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual}
	}
	triggerType := strings.TrimSpace(intent.Trigger.Type)
	switch triggerType {
	case designmodels.SpecTriggerSchedule:
		trigger := designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: intent.Trigger.Cron, Every: intent.Trigger.Every, Timezone: intent.OwnerTimezone}
		if trigger.Cron == "" && trigger.Every == "" {
			trigger.Every = "1h"
		}
		if trigger.Cron != "" && trigger.Every != "" {
			trigger.Every = ""
		}
		return trigger
	case designmodels.SpecTriggerWebhook:
		return designmodels.SpecTrigger{Type: designmodels.SpecTriggerWebhook}
	case designmodels.SpecTriggerPoll:
		trigger := designmodels.SpecTrigger{Type: designmodels.SpecTriggerPoll, Every: intent.Trigger.Every, Timezone: intent.OwnerTimezone}
		if trigger.Every == "" {
			trigger.Every = "1h"
		}
		return trigger
	default:
		return designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual}
	}
}

// applySkeletonBindings wires each block to the earlier output it reads, from the block catalogue's known inputs.
func applySkeletonBindings(spec *designmodels.WorkflowSpec) {
	for index := 1; index < len(spec.Nodes); index++ {
		node := spec.Nodes[index]
		previous := spec.Nodes[index-1]
		previousFields := schemaFieldNames(spec, previous)
		bindings := skeletonBindingsForNode(spec, index, node, previous, previousFields)
		if len(bindings) > 0 {
			spec.Nodes[index].In = bindings
		}
	}
}

// skeletonBindingsForNode picks the known input bindings of one block from the previous node's schema.
func skeletonBindingsForNode(spec *designmodels.WorkflowSpec, index int, node designmodels.SpecNode, previous designmodels.SpecNode, previousFields map[string]bool) map[string]string {
	bindings := map[string]string{}
	switch node.Block {
	case "list.filter", "list.limit", "list.new_only":
		bindPreviousListOrText(bindings, previous, previousFields)
	case "list.combine":
		bindPreviousListCombine(spec, index, bindings, previous, previousFields)
	case "fields.set", "flow.condition", "approval.ask", "code.custom":
		bindPreviousItem(bindings, previous, previousFields)
	case "text.write", "agent.task":
		bindPreviousTextFromListOrText(bindings, previous, previousFields)
	case blockTextFormat, blockHTTPReadEach, blockFileWrite:
		bindPreviousForDataBlock(bindings, node, previous, previousFields)
	}
	return bindings
}

// bindPreviousForDataBlock binds the deterministic data blocks: text.format reads the previous list, http.read_each
// reads the previous list or the JSON list body of an http.read, and file.write writes the previous text.
func bindPreviousForDataBlock(bindings map[string]string, node designmodels.SpecNode, previous designmodels.SpecNode, fields map[string]bool) {
	switch {
	case node.Block == blockFileWrite:
		if fields["text"] {
			bindings["text"] = previous.ID + ".out.text"
		}
	case node.Block == blockHTTPReadEach && !fields["items"] && previous.Block == "http.read" && fields["body"]:
		bindings["items"] = previous.ID + ".out.body"
	default:
		bindPreviousListOrText(bindings, previous, fields)
	}
}

// bindPreviousListOrText binds items from the previous node's items list, else its text.
func bindPreviousListOrText(bindings map[string]string, previous designmodels.SpecNode, fields map[string]bool) {
	if fields["items"] {
		bindings["items"] = previous.ID + ".out.items"
		return
	}
	if fields["text"] {
		bindings["items"] = previous.ID + ".out.text"
	}
}

// bindPreviousTextFromListOrText binds text or items from the previous node's matching field.
func bindPreviousTextFromListOrText(bindings map[string]string, previous designmodels.SpecNode, fields map[string]bool) {
	if fields["items"] {
		bindings["items"] = previous.ID + ".out.items"
		return
	}
	if fields["text"] {
		bindings["text"] = previous.ID + ".out.text"
	}
}

// bindPreviousItem binds item from the previous node's items, text or full output.
func bindPreviousItem(bindings map[string]string, previous designmodels.SpecNode, fields map[string]bool) {
	switch {
	case fields["items"]:
		bindings["items"] = previous.ID + ".out.items"
	case fields["text"]:
		bindings["item"] = previous.ID + ".out.text"
	case len(fields) > 0:
		bindings["item"] = previous.ID + ".out"
	}
}

// bindPreviousListCombine binds first and second from the two previous nodes' items lists.
func bindPreviousListCombine(spec *designmodels.WorkflowSpec, index int, bindings map[string]string, previous designmodels.SpecNode, previousFields map[string]bool) {
	if index < 2 {
		return
	}
	twoBack := spec.Nodes[index-2]
	if schemaFieldNames(spec, twoBack)["items"] && previousFields["items"] {
		bindings["first"] = twoBack.ID + ".out.items"
		bindings["second"] = previous.ID + ".out.items"
	}
}

// schemaFieldNames returns the property names of the schema a node outputs.
func schemaFieldNames(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) map[string]bool {
	names := map[string]bool{}
	schema, found := spec.Schemas[node.Out.Schema]
	if !found {
		return names
	}
	for name := range schema.Properties {
		names[name] = true
	}
	return names
}

// claimsForNodes keeps the research claims whose AppliesTo is empty (general) or names a chosen node.
func claimsForNodes(claims []researchmodels.Claim, nodeIDs map[string]bool) []researchmodels.Claim {
	filtered := []researchmodels.Claim{}
	for _, claim := range claims {
		if len(claim.AppliesTo) == 0 {
			filtered = append(filtered, claim)
			continue
		}
		for _, nodeID := range claim.AppliesTo {
			if nodeIDs[nodeID] {
				filtered = append(filtered, claim)
				break
			}
		}
	}
	return filtered
}

// claimsByImportance returns a copy of the claims with the most important ones first. Claims of the same importance keep
// their order.
func claimsByImportance(claims []researchmodels.Claim) []researchmodels.Claim {
	sorted := append([]researchmodels.Claim{}, claims...)
	sort.SliceStable(sorted, func(left int, right int) bool { return claimImportance(sorted[left]) > claimImportance(sorted[right]) })
	return sorted
}

// claimImportance is higher for a claim the design needs more. A rejected claim is needed least, whatever its level is.
func claimImportance(claim researchmodels.Claim) int {
	if claim.Status == researchmodels.ClaimStatusRejected {
		return 0
	}
	switch claim.Level {
	case researchmodels.ClaimLevelMust:
		return 4
	case researchmodels.ClaimLevelShould:
		return 3
	case researchmodels.ClaimLevelCould:
		return 2
	}
	return 1
}

// adoptedGaps keeps only the gaps the user adopted; unadopted gaps are not sent to fill settings.
func adoptedGaps(gaps *researchmodels.GapList) []researchmodels.Gap {
	if gaps == nil {
		return []researchmodels.Gap{}
	}
	adopted := []researchmodels.Gap{}
	for _, gap := range gaps.Gaps {
		if gap.Decision == researchmodels.GapDecisionAdopted {
			adopted = append(adopted, gap)
		}
	}
	return adopted
}

// skeletonNodeIDs returns the chosen node ids as a set.
func skeletonNodeIDs(skeleton *designmodels.WorkflowSpec) map[string]bool {
	ids := map[string]bool{}
	if skeleton == nil {
		return ids
	}
	for _, node := range skeleton.Nodes {
		ids[node.ID] = true
	}
	return ids
}

// buildTemplateBaseDesign turns a strong template match into the design skeleton and plan (S05-001, S04 step 1).
func buildTemplateBaseDesign(run designRun, template *researchmodels.TemplateMatch) (*designmodels.WorkflowSpec, designmodels.DesignPlan, error) {
	data, err := json.Marshal(template.BaseDesign)
	if err != nil {
		return nil, designmodels.DesignPlan{}, designerrors.NewErrDesignInternal("template base design", err)
	}
	var spec designmodels.WorkflowSpec
	if err := json.Unmarshal(data, &spec); err != nil {
		return nil, designmodels.DesignPlan{}, designerrors.NewErrDesignInternal("template base design", err)
	}
	initializeTemplateSpec(&spec, run)
	if spec.Schemas == nil {
		spec.Schemas = map[string]designmodels.JSONSchemaSubset{}
	}
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		return nil, designmodels.DesignPlan{}, designerrors.NewErrDesignInternal("template base design", err)
	}
	if err := fillTemplateSpecNodes(&spec, catalogue); err != nil {
		return nil, designmodels.DesignPlan{}, err
	}
	applyTemplateBindings(&spec)
	requirements := shared.RequestRequirementsForIntent(run.inputs.Intent)
	serves := []string{}
	for _, requirement := range requirements {
		serves = append(serves, requirement.ID)
	}
	plan := designmodels.DesignPlan{
		Plan: []designmodels.DesignPlanStep{{Step: template.TemplateID, Serves: serves,
			Because: "starts from the matched template"}},
		Conflicts: []designmodels.DesignPlanConflict{}, Missing: []string{},
	}
	return &spec, plan, nil
}

// initializeTemplateSpec sets the fixed spec identity, trigger and target of a template base design.
func initializeTemplateSpec(spec *designmodels.WorkflowSpec, run designRun) {
	spec.Version = designmodels.CurrentWorkflowSpecVersion
	spec.ID = "design-plan"
	spec.Intent = ".forge/intent.yaml"
	spec.Trigger = skeletonTrigger(run.inputs.Intent)
	if run.inputs.Intent != nil && run.inputs.Intent.Target != nil {
		target := *run.inputs.Intent.Target
		spec.Target = &target
	}
}

// fillTemplateSpecNodes fills each template node's kind, effects, output schema and schema definition.
func fillTemplateSpecNodes(spec *designmodels.WorkflowSpec, catalogue definitions.BlockCatalogue) error {
	for index := range spec.Nodes {
		if err := fillTemplateSpecNode(&spec.Nodes[index], spec.Schemas, catalogue); err != nil {
			return err
		}
	}
	return nil
}

// fillTemplateSpecNode fills one template node from its block definition.
func fillTemplateSpecNode(node *designmodels.SpecNode, schemas map[string]designmodels.JSONSchemaSubset, catalogue definitions.BlockCatalogue) error {
	definition, found := catalogue.Definition(node.Block)
	if !found {
		return designerrors.NewErrDesignInternal("template base design", errors.New("unknown block "+strconv.Quote(node.Block)))
	}
	if node.Kind == "" {
		node.Kind = definition.Kind
	}
	if node.Effects == "" {
		node.Effects = definition.Effects
	}
	schemaName := SchemaTypeName(node.ID) + "Out"
	if node.Out.Schema == "" {
		node.Out.Schema = schemaName
	}
	if _, found := schemas[node.Out.Schema]; !found {
		schema, schemaErr := definitionSchema(definition)
		if schemaErr != nil {
			return designerrors.NewErrDesignInternal("template base design", schemaErr)
		}
		schemas[node.Out.Schema] = schema
	}
	return nil
}

// applyTemplateBindings fills missing bindings from the block catalogue and keeps the template's own bindings.
func applyTemplateBindings(spec *designmodels.WorkflowSpec) {
	for index := 1; index < len(spec.Nodes); index++ {
		node := &spec.Nodes[index]
		if len(node.In) > 0 {
			continue
		}
		previous := spec.Nodes[index-1]
		previousFields := schemaFieldNames(spec, previous)
		bindings := map[string]string{}
		switch node.Block {
		case "list.filter", "list.limit", "list.new_only":
			bindPreviousListOrText(bindings, previous, previousFields)
		case "text.write", "agent.task":
			bindPreviousTextFromListOrText(bindings, previous, previousFields)
		case blockTextFormat, blockHTTPReadEach, blockFileWrite:
			bindPreviousForDataBlock(bindings, *node, previous, previousFields)
		}
		if len(bindings) > 0 {
			node.In = bindings
		}
	}
}
