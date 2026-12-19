package design

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	// The time zone database is built into the binary, so the tz rule (W08) gives the same
	// answer on every machine, even one without system time zone files.
	_ "time/tzdata"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/shared"
)

// ---------------------------------------------------------------------------
// Path and loading guards
// ---------------------------------------------------------------------------

// The file name endings a spec path may have.
const (
	YAMLFileSuffix = ".yaml"
	YmlFileSuffix  = ".yml"
)

// guardSpecPath checks a --file value and returns the path to use ("" means spec.yaml).
// The path must stay inside the forge folder and name a .yaml or .yml file.
// No reason repeats the path, so a control character in it never reaches the terminal.
func (service *specService) guardSpecPath(path string) (string, error) {
	if path == "" {
		return designmodels.DefaultSpecPath, nil
	}
	if strings.TrimSpace(path) == "" {
		return "", sharederrors.NewErrInvalidInput("file", "the path is blank")
	}
	if HasControlCharacter(path) {
		return "", sharederrors.NewErrInvalidInput("file", "the path must not contain control characters")
	}
	if strings.HasPrefix(path, "/") || filepath.IsAbs(path) {
		return "", sharederrors.NewErrInvalidInput("file", "the path must be relative to the forge folder")
	}
	if HasParentFolderSegment(path) {
		return "", sharederrors.NewErrInvalidInput("file", "the path must not contain a .. segment")
	}
	if !strings.HasSuffix(path, YAMLFileSuffix) && !strings.HasSuffix(path, YmlFileSuffix) {
		return "", sharederrors.NewErrInvalidInput("file", "the path must end in .yaml or .yml")
	}
	return path, nil
}

// HasControlCharacter reports whether the path holds a control character (Unicode category Cc).
func HasControlCharacter(path string) bool {
	for _, character := range path {
		if unicode.IsControl(character) {
			return true
		}
	}
	return false
}

// HasParentFolderSegment reports whether one segment of the path is exactly "..".
func HasParentFolderSegment(path string) bool {
	for _, segment := range strings.Split(path, "/") {
		if segment == ".." {
			return true
		}
	}
	return false
}

// guardSpecExists makes sure there is a spec file to read at specPath.
func (service *specService) guardSpecExists(specPath string) error {
	exists, err := service.specRepository.SpecExists(specPath)
	if err != nil {
		service.logger.Error("checking for the workflow spec failed", "path", specPath, "error", err)
		return designerrors.NewErrLoadingSpec(err)
	}
	if !exists {
		return designerrors.NewErrSpecNotFound(service.specRepository.StorageLocation(specPath))
	}
	return nil
}

// loadSpec reads the spec and turns every repository failure into its typed error.
func (service *specService) loadSpec(specPath string) (*designmodels.WorkflowSpec, error) {
	spec, err := service.specRepository.FindSpec(specPath)
	if err == nil {
		return spec, nil
	}

	location := service.specRepository.StorageLocation(specPath)
	// The file can vanish between the exists check and the read.
	if errors.Is(err, fs.ErrNotExist) {
		return nil, designerrors.NewErrSpecNotFound(location)
	}
	var decodeError *designrepositories.SpecDecodeError
	if errors.As(err, &decodeError) {
		return nil, designerrors.NewErrSpecMalformed(location, err)
	}
	service.logger.Error("reading the workflow spec failed", "path", specPath, "error", err)
	return nil, designerrors.NewErrLoadingSpec(err)
}

// ---------------------------------------------------------------------------
// Validation rules (spec §4.4). Each rule returns its problems; CheckSpec joins them in order.
// "Blank" always means empty after trimming spaces.
// ---------------------------------------------------------------------------

// The limits and shapes the rules check.
const maxSpecIDLength = 60

var (
	specIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	// NodeIDPattern is the shape of a node ID. The one copy lives in definitions, so lint and build cannot differ.
	NodeIDPattern          = definitions.NodeIDPattern
	asciiIdentifierPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// BindingPattern is the shape of a binding: a node ID, then ".out", then one or more field names, with a trailing
	// "?" on the last field when a missing field gives null. It stays equal to lint's InputBindingPatternText.
	BindingPattern   = regexp.MustCompile(`^[a-z][a-z0-9_]*\.out(?:\.[A-Za-z_][A-Za-z0-9_]*)+(?:\?)?$|^[a-z][a-z0-9_]*\.out$`)
	rateLimitPattern = regexp.MustCompile(`^research://claims/C[1-9][0-9]*$`)
	coversPattern    = regexp.MustCompile(`^SC[1-9][0-9]*$`)
)

// specCronFieldCount is how many space-separated fields a cron line has (minute hour day month weekday).
const specCronFieldCount = 5

// The known values of the closed lists in the spec.
var (
	knownTriggerTypes = []string{designmodels.SpecTriggerSchedule, designmodels.SpecTriggerWebhook, designmodels.SpecTriggerPoll, designmodels.SpecTriggerManual}
	KnownNodeKinds    = []string{
		designmodels.NodeKindTrigger, designmodels.NodeKindAction, designmodels.NodeKindLLM, designmodels.NodeKindAgent,
		designmodels.NodeKindTransform, designmodels.NodeKindCheck, designmodels.NodeKindBranch, designmodels.NodeKindMap,
		designmodels.NodeKindWait, designmodels.NodeKindHuman, designmodels.NodeKindStore,
	}
	knownNodeEffects   = []string{designmodels.NodeEffectNone, designmodels.NodeEffectRead, designmodels.NodeEffectWrite, designmodels.NodeEffectExternalWrite}
	knownReplayValues  = []string{designmodels.NodeReplaySafe, designmodels.NodeReplayUnsafe}
	knownBackoffs      = []string{designmodels.RetryBackoffExponential, designmodels.RetryBackoffFixed, designmodels.RetryBackoffNone}
	knownSchemaTypes   = []string{"object", shared.SchemaTypeArray, "string", "number", "integer", "boolean", "null"}
	knownHumanPolicies = []string{designmodels.HumanGatePolicyEveryRun, designmodels.HumanGatePolicyFirstRuns}
)

// The rule messages that have no placeholder.
const (
	ruleMessageBadSpecID         = "id must be lowercase letters, digits and dashes, at most 60 characters"
	ruleMessageIntentRequired    = "intent is required (the path of intent.yaml)"
	ruleMessageBadTriggerType    = "trigger type must be one of schedule, webhook, poll, manual"
	ruleMessageScheduleNeedsOne  = "a schedule trigger needs exactly one of cron or every"
	ruleMessagePollNeedsEvery    = "a poll trigger needs every"
	ruleMessageBadCron           = "cron must have 5 fields (minute hour day month weekday)"
	ruleMessageBadTimezone       = "tz must be an IANA time zone such as Europe/London"
	ruleMessageBadSchemaName     = "schema and property names must be ASCII identifiers"
	ruleMessageBadSchemaType     = "type must be one of object, array, string, number, integer, boolean, null"
	ruleMessageItemsOnlyArrays   = "items is only for arrays"
	ruleMessageBadLengths        = "lengths must be 0 or more and minLength ≤ maxLength"
	ruleMessageEmptySecret       = "secret name is empty"
	ruleMessageNodeRequired      = "at least one node is required"
	ruleMessageBadNodeID         = "node id must match [a-z][a-z0-9_]*"
	ruleMessageBadKind           = "kind must be one of trigger, action, llm, agent, transform, check, branch, map, wait, human, store"
	ruleMessageBadEffects        = "effects must be one of none, read, write, external_write"
	ruleMessageActionNeedsUses   = "an action node needs uses"
	ruleMessageLLMNeedsPrompt    = "an llm node needs a prompt"
	ruleMessageLLMNeedsSchema    = "an llm node needs out.schema"
	ruleMessageAgentNeedsTools   = "an agent node needs tools"
	ruleMessageAgentNeedsStepCap = "an agent node needs step_cap of at least 1"
	ruleMessageCheckNeedsRules   = "a check node needs rules"
	ruleMessageHumanNeedsChannel = "a human node needs human.channel"
	ruleMessageBadInputName      = "input names must be ASCII identifiers"
	ruleMessageBadBinding        = "binding must look like <node>.out or <node>.out.<field>"
	ruleMessageBadReplay         = "replay must be safe or unsafe"
	ruleMessageNegativeRetryMax  = "retry max cannot be negative"
	ruleMessageBadBackoff        = "backoff must be one of exponential, fixed, none"
	ruleMessageEmptyRetryEvent   = "retry event is empty"
	ruleMessageBadRateLimit      = "rate_limit must cite a research claim like research://claims/C7"
	ruleMessageBadTimeout        = "timeout must be a duration such as 30s or 4h"
	ruleMessageBadCovers         = "covers must list success criteria like SC1"
	ruleMessageBadThresholdName  = "threshold names must be ASCII identifiers"
	ruleMessageBadThresholdValue = "threshold must be between 0 and 1"
	ruleMessageEmptyEntry        = "entry is empty"
	ruleMessageNegativeStepCap   = "step_cap cannot be negative"
	ruleMessageNegativeVerifyK   = "verify.k cannot be negative"
)

// specProblem builds one validation problem.
func specProblem(path string, message string) designmodels.SpecValidationProblem {
	return designmodels.SpecValidationProblem{Path: path, Message: message}
}

// isBlankSpecText reports whether text is empty after trimming spaces.
func isBlankSpecText(text string) bool {
	return strings.TrimSpace(text) == ""
}

// sortedKeysOfStrings returns the keys of a string map in byte order, so problems come out stable.
func sortedKeysOfStrings(values map[string]string) []string {
	keys := []string{}
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// sortedKeysOfNumbers returns the keys of a number map in byte order.
func sortedKeysOfNumbers(values map[string]float64) []string {
	keys := []string{}
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// sortedKeysOfSchemas returns the keys of a schema map in byte order.
func sortedKeysOfSchemas(values map[string]designmodels.JSONSchemaSubset) []string {
	keys := []string{}
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// --- Header and trigger (W01–W08) ---

// checkSpecHeader checks version (W01), id (W02) and intent (W03).
func checkSpecHeader(spec *designmodels.WorkflowSpec) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	if spec.Version != designmodels.CurrentWorkflowSpecVersion {
		message := fmt.Sprintf("unsupported spec version %d (this Forge reads version %d)", spec.Version, designmodels.CurrentWorkflowSpecVersion)
		problems = append(problems, specProblem("version", message))
	}
	if !specIDPattern.MatchString(spec.ID) || len(spec.ID) > maxSpecIDLength {
		problems = append(problems, specProblem("id", ruleMessageBadSpecID))
	}
	if isBlankSpecText(spec.Intent) {
		problems = append(problems, specProblem("intent", ruleMessageIntentRequired))
	}
	return problems
}

// checkSpecTrigger checks the trigger type (W04), its cron/every combination (W05, W06),
// the cron shape (W07) and the time zone (W08).
func checkSpecTrigger(trigger designmodels.SpecTrigger) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	if !shared.IsOneOf(trigger.Type, knownTriggerTypes) {
		problems = append(problems, specProblem("trigger.type", ruleMessageBadTriggerType))
	}
	if message := triggerCombinationProblem(trigger); message != "" {
		problems = append(problems, specProblem("trigger", message))
	}
	if !isBlankSpecText(trigger.Cron) && len(strings.Fields(trigger.Cron)) != specCronFieldCount {
		problems = append(problems, specProblem("trigger.cron", ruleMessageBadCron))
	}
	if !isBlankSpecText(trigger.Timezone) && !IsUsableTimezone(trigger.Timezone) {
		problems = append(problems, specProblem("trigger.tz", ruleMessageBadTimezone))
	}
	return problems
}

// triggerCombinationProblem returns the W05/W06 message for a trigger, or "" when cron and every fit its type.
func triggerCombinationProblem(trigger designmodels.SpecTrigger) string {
	hasCron := !isBlankSpecText(trigger.Cron)
	hasEvery := !isBlankSpecText(trigger.Every)
	switch trigger.Type {
	case designmodels.SpecTriggerSchedule:
		if hasCron == hasEvery {
			return ruleMessageScheduleNeedsOne
		}
	case designmodels.SpecTriggerPoll:
		if !hasEvery || hasCron {
			return ruleMessagePollNeedsEvery
		}
	case designmodels.SpecTriggerWebhook, designmodels.SpecTriggerManual:
		if hasCron || hasEvery {
			return fmt.Sprintf("a %s trigger takes no cron or every", trigger.Type)
		}
	}
	return ""
}

// IsUsableTimezone reports whether tz is a real IANA zone name (not "Local", not a ${template}).
func IsUsableTimezone(timezone string) bool {
	if timezone == "Local" || strings.Contains(timezone, "${") {
		return false
	}
	_, err := time.LoadLocation(timezone)
	return err == nil
}

// --- Schemas (W09–W11) ---

// checkSpecSchemas checks every schema by sorted name: the name (W09), then its body.
func checkSpecSchemas(schemas map[string]designmodels.JSONSchemaSubset) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	for _, schemaName := range sortedKeysOfSchemas(schemas) {
		schemaPath := "schemas." + schemaName
		if !asciiIdentifierPattern.MatchString(schemaName) {
			problems = append(problems, specProblem(schemaPath, ruleMessageBadSchemaName))
		}
		problems = append(problems, checkSchemaBody(schemaPath, schemas[schemaName])...)
	}
	return problems
}

// checkSchemaBody checks one schema and, through itself, every nested property and items schema:
// the type (W10), property names (W09), required names, items and lengths (W11).
func checkSchemaBody(schemaPath string, schema designmodels.JSONSchemaSubset) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	if !shared.IsOneOf(schema.Type, knownSchemaTypes) {
		problems = append(problems, specProblem(schemaPath+".type", ruleMessageBadSchemaType))
	}
	for _, propertyName := range sortedKeysOfSchemas(schema.Properties) {
		propertyPath := schemaPath + ".properties." + propertyName
		if !asciiIdentifierPattern.MatchString(propertyName) {
			problems = append(problems, specProblem(propertyPath, ruleMessageBadSchemaName))
		}
		problems = append(problems, checkSchemaBody(propertyPath, schema.Properties[propertyName])...)
	}
	for index, requiredName := range schema.Required {
		if _, isProperty := schema.Properties[requiredName]; !isProperty {
			message := fmt.Sprintf("required field %q is not in properties", requiredName)
			problems = append(problems, specProblem(fmt.Sprintf("%s.required[%d]", schemaPath, index), message))
		}
	}
	if schema.Items != nil {
		if schema.Type != "array" {
			problems = append(problems, specProblem(schemaPath+".items", ruleMessageItemsOnlyArrays))
		}
		problems = append(problems, checkSchemaBody(schemaPath+".items", *schema.Items)...)
	}
	return append(problems, checkSchemaLengths(schemaPath, schema)...)
}

// checkSchemaLengths checks that minLength and maxLength are 0 or more and that minLength ≤ maxLength (W11).
func checkSchemaLengths(schemaPath string, schema designmodels.JSONSchemaSubset) []designmodels.SpecValidationProblem {
	if schema.MinLength != nil && *schema.MinLength < 0 {
		return []designmodels.SpecValidationProblem{specProblem(schemaPath+".minLength", ruleMessageBadLengths)}
	}
	if schema.MaxLength != nil && *schema.MaxLength < 0 {
		return []designmodels.SpecValidationProblem{specProblem(schemaPath+".maxLength", ruleMessageBadLengths)}
	}
	if schema.MinLength != nil && schema.MaxLength != nil && *schema.MinLength > *schema.MaxLength {
		return []designmodels.SpecValidationProblem{specProblem(schemaPath+".minLength", ruleMessageBadLengths)}
	}
	return nil
}

// --- Secrets (W12) ---

// checkSpecSecrets reports every blank secret name (W12).
func checkSpecSecrets(secrets []string) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	for index, secretName := range secrets {
		if isBlankSpecText(secretName) {
			problems = append(problems, specProblem(fmt.Sprintf("secrets[%d]", index), ruleMessageEmptySecret))
		}
	}
	return problems
}

// --- Nodes (W13–W32) ---

// checkSpecNodes checks that there is a node (W13), then every node in file order.
func checkSpecNodes(spec *designmodels.WorkflowSpec) []designmodels.SpecValidationProblem {
	if len(spec.Nodes) == 0 {
		return []designmodels.SpecValidationProblem{specProblem("nodes", ruleMessageNodeRequired)}
	}

	knownNodeIDs := nodeIDSet(spec.Nodes)
	repeatedNodeIndexes := definitions.RepeatedNodeIndexes(spec.Nodes)
	problems := []designmodels.SpecValidationProblem{}
	for index, node := range spec.Nodes {
		nodePath := fmt.Sprintf("nodes[%d]", index)
		problems = append(problems, checkNodeID(nodePath, node.ID, repeatedNodeIndexes[index], definitions.IsOlderSpec(spec))...)
		problems = append(problems, checkNodeKindFields(nodePath, node)...)
		problems = append(problems, checkNodeBlock(nodePath, node, knownNodeIDs)...)
		problems = append(problems, checkNodeBlockFramework(nodePath, node, spec)...)
		problems = append(problems, checkNodeBindings(nodePath, node.In, knownNodeIDs)...)
		problems = append(problems, checkNodeOutputSchema(nodePath, node.Out, spec.Schemas)...)
		problems = append(problems, checkNodeReliability(nodePath, node, knownNodeIDs)...)
		problems = append(problems, checkNodeCounts(nodePath, node)...)
		problems = append(problems, checkNodeThresholds(nodePath, node.Verify.Thresholds)...)
		problems = append(problems, checkNodeListEntries(nodePath, node)...)
	}
	return problems
}

// nodeIDSet returns every node id of the spec, for the rules that look up a node by name.
func nodeIDSet(nodes []designmodels.SpecNode) map[string]bool {
	nodeIDs := map[string]bool{}
	for _, node := range nodes {
		nodeIDs[node.ID] = true
	}
	return nodeIDs
}

// checkNodeID checks the id shape, its length (files are named after it) and that no earlier node used it (W14).
func checkNodeID(nodePath string, nodeID string, isRepeated bool, isOlderSpec bool) []designmodels.SpecValidationProblem {
	if !NodeIDPattern.MatchString(nodeID) {
		return []designmodels.SpecValidationProblem{specProblem(nodePath+".id", ruleMessageBadNodeID)}
	}
	// The length limit is new in slice 8: for a spec without a target the build check only warns.
	if len(nodeID) > definitions.MaxNodeIDLength && !isOlderSpec {
		message := fmt.Sprintf("node id must be at most %d characters", definitions.MaxNodeIDLength)
		return []designmodels.SpecValidationProblem{specProblem(nodePath+".id", message)}
	}
	if isRepeated {
		message := fmt.Sprintf("node id %q is used twice", nodeID)
		return []designmodels.SpecValidationProblem{specProblem(nodePath+".id", message)}
	}
	return nil
}

// checkNodeKindFields checks the kind (W15). For a known kind it then checks effects (W16) and
// the fields that kind needs (W17–W19). An unknown kind skips W16–W19.
func checkNodeKindFields(nodePath string, node designmodels.SpecNode) []designmodels.SpecValidationProblem {
	if !shared.IsOneOf(node.Kind, KnownNodeKinds) {
		return []designmodels.SpecValidationProblem{specProblem(nodePath+".kind", ruleMessageBadKind)}
	}
	problems := checkNodeEffects(nodePath, node)
	if node.Block != "" {
		return problems
	}
	return append(problems, checkNodeRequiredFields(nodePath, node)...)
}

// checkNodeBlockFramework checks a block setting that depends on the signed target framework.
func checkNodeBlockFramework(nodePath string, node designmodels.SpecNode, spec *designmodels.WorkflowSpec) []designmodels.SpecValidationProblem {
	if node.Block != "code.custom" || spec.Target == nil || isBlankSpecText(spec.Target.Framework) {
		return nil
	}
	if err := definitions.CodeCustomLanguageProblem(spec.Target.Framework, node.Settings); err != nil {
		return []designmodels.SpecValidationProblem{specProblem(nodePath+".settings.language", err.Error())}
	}
	return nil
}

// checkNodeBlock checks a node's block name, its block kind/effects and every setting against block.json.
func checkNodeBlock(nodePath string, node designmodels.SpecNode, knownNodeIDs map[string]bool) []designmodels.SpecValidationProblem {
	if node.Block == "" {
		if len(node.Settings) > 0 {
			return []designmodels.SpecValidationProblem{specProblem(nodePath+".settings", "settings need a block")}
		}
		return nil
	}
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		return []designmodels.SpecValidationProblem{specProblem(nodePath+".block", err.Error())}
	}
	block, found := catalogue.Definition(node.Block)
	if !found {
		return []designmodels.SpecValidationProblem{specProblem(nodePath+".block", fmt.Sprintf("unknown block %q", node.Block))}
	}
	problems := checkNodeBlockKindProblems(nodePath, node, block)
	return append(problems, checkNodeBlockSettingsProblems(nodePath, node, catalogue, knownNodeIDs)...)
}

// checkNodeBlockKindProblems checks that the node's kind and effects match its block.
func checkNodeBlockKindProblems(nodePath string, node designmodels.SpecNode, block definitions.BlockDefinition) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	if node.Kind != block.Kind {
		problems = append(problems, specProblem(nodePath+".kind", fmt.Sprintf("block %s needs kind %s", node.Block, block.Kind)))
	}
	if node.Effects != "" && node.Effects != block.Effects {
		problems = append(problems, specProblem(nodePath+".effects", fmt.Sprintf("block %s needs effects %s", node.Block, block.Effects)))
	}
	return problems
}

// checkNodeBlockSettingsProblems checks schema and binding problems of the node's settings.
func checkNodeBlockSettingsProblems(nodePath string, node designmodels.SpecNode, catalogue definitions.BlockCatalogue, knownNodeIDs map[string]bool) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	for _, settingProblem := range catalogue.ValidateSettings(node.Block, node.Settings) {
		settingPath := nodePath + ".settings"
		if settingProblem.Setting != "" {
			settingPath += "." + settingProblem.Setting
		}
		problems = append(problems, specProblem(settingPath, settingProblem.Reason))
	}
	for _, bindingProblem := range catalogue.CheckBlockNodeBindings(node.Settings, knownNodeIDs) {
		settingPath := nodePath + ".settings"
		if bindingProblem.Setting != "" {
			settingPath += "." + bindingProblem.Setting
		}
		problems = append(problems, specProblem(settingPath, bindingProblem.Reason))
	}
	return problems
}

// checkNodeEffects checks that effects is a known value, and that action and agent nodes set it (W16).
func checkNodeEffects(nodePath string, node designmodels.SpecNode) []designmodels.SpecValidationProblem {
	effectsPath := nodePath + ".effects"
	needsEffects := (node.Kind == designmodels.NodeKindAction || node.Kind == designmodels.NodeKindAgent) && node.Block == ""
	if isBlankSpecText(node.Effects) && needsEffects {
		return []designmodels.SpecValidationProblem{specProblem(effectsPath, fmt.Sprintf("an %s node needs effects", node.Kind))}
	}
	if !isBlankSpecText(node.Effects) && !shared.IsOneOf(node.Effects, knownNodeEffects) {
		return []designmodels.SpecValidationProblem{specProblem(effectsPath, ruleMessageBadEffects)}
	}
	return nil
}

// checkNodeRequiredFields reports one problem per field the node's kind needs and lacks (W17–W19).
func checkNodeRequiredFields(nodePath string, node designmodels.SpecNode) []designmodels.SpecValidationProblem {
	switch node.Kind {
	case designmodels.NodeKindAction:
		return checkActionRequiredFields(nodePath, node)
	case designmodels.NodeKindLLM:
		return checkLLMRequiredFields(nodePath, node)
	case designmodels.NodeKindAgent:
		return checkAgentRequiredFields(nodePath, node)
	case designmodels.NodeKindCheck:
		return checkCheckRequiredFields(nodePath, node)
	case designmodels.NodeKindHuman:
		return checkHumanRequiredFields(nodePath, node)
	}
	return []designmodels.SpecValidationProblem{}
}

// checkActionRequiredFields reports an action node without a uses block.
func checkActionRequiredFields(nodePath string, node designmodels.SpecNode) []designmodels.SpecValidationProblem {
	if isBlankSpecText(node.Uses) {
		return []designmodels.SpecValidationProblem{specProblem(nodePath+".uses", ruleMessageActionNeedsUses)}
	}
	return nil
}

// checkCheckRequiredFields reports a check node without rules.
func checkCheckRequiredFields(nodePath string, node designmodels.SpecNode) []designmodels.SpecValidationProblem {
	if len(node.Rules) == 0 {
		return []designmodels.SpecValidationProblem{specProblem(nodePath+".rules", ruleMessageCheckNeedsRules)}
	}
	return nil
}

// checkHumanRequiredFields reports a missing channel and invalid gate policy or shows.
func checkHumanRequiredFields(nodePath string, node designmodels.SpecNode) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	if node.Human == nil || isBlankSpecText(node.Human.Channel) {
		problems = append(problems, specProblem(nodePath+".human.channel", ruleMessageHumanNeedsChannel))
	}
	if node.Human != nil {
		problems = append(problems, checkHumanGatePolicyAndShows(nodePath, node.Human)...)
	}
	return problems
}

// checkHumanGatePolicyAndShows checks that a human gate policy is known and shows has no blank entry.
func checkHumanGatePolicyAndShows(nodePath string, human *designmodels.HumanGate) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	if human.Policy != "" && !shared.IsOneOf(human.Policy, knownHumanPolicies) {
		problems = append(problems, specProblem(nodePath+".human.policy", "policy must be every_run or first_runs"))
	}
	problems = append(problems, checkListEntries(nodePath+".human.shows", human.Shows)...)
	return problems
}

// checkLLMRequiredFields reports a missing prompt or output schema of an llm node.
func checkLLMRequiredFields(nodePath string, node designmodels.SpecNode) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	if isBlankSpecText(node.Prompt) {
		problems = append(problems, specProblem(nodePath+".prompt", ruleMessageLLMNeedsPrompt))
	}
	if isBlankSpecText(node.Out.Schema) {
		problems = append(problems, specProblem(nodePath+".out.schema", ruleMessageLLMNeedsSchema))
	}
	return problems
}

// checkAgentRequiredFields reports missing tools or a missing step cap of an agent node.
func checkAgentRequiredFields(nodePath string, node designmodels.SpecNode) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	if len(node.Tools) == 0 {
		problems = append(problems, specProblem(nodePath+".tools", ruleMessageAgentNeedsTools))
	}
	if node.StepCap < 1 {
		problems = append(problems, specProblem(nodePath+".step_cap", ruleMessageAgentNeedsStepCap))
	}
	return problems
}

// checkNodeBindings checks every input by sorted name: the name (W20), the binding shape (W21)
// and that the bound node exists (W22).
func checkNodeBindings(nodePath string, inputs map[string]string, knownNodeIDs map[string]bool) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	for _, inputName := range sortedKeysOfStrings(inputs) {
		inputPath := nodePath + ".in." + inputName
		binding := inputs[inputName]
		if !asciiIdentifierPattern.MatchString(inputName) {
			problems = append(problems, specProblem(inputPath, ruleMessageBadInputName))
		}
		if !BindingPattern.MatchString(binding) {
			problems = append(problems, specProblem(inputPath, ruleMessageBadBinding))
			continue
		}
		boundNodeID := strings.SplitN(binding, ".", 2)[0]
		if !knownNodeIDs[boundNodeID] {
			problems = append(problems, specProblem(inputPath, fmt.Sprintf("binding names unknown node %q", boundNodeID)))
		}
	}
	return problems
}

// checkNodeOutputSchema checks that out.schema names a schema of the spec (W23).
func checkNodeOutputSchema(nodePath string, output designmodels.NodeOutput, schemas map[string]designmodels.JSONSchemaSubset) []designmodels.SpecValidationProblem {
	if isBlankSpecText(output.Schema) {
		return nil
	}
	if _, isDefined := schemas[output.Schema]; isDefined {
		return nil
	}
	message := fmt.Sprintf("schema %q is not defined in schemas", output.Schema)
	return []designmodels.SpecValidationProblem{specProblem(nodePath+".out.schema", message)}
}

// checkNodeReliability checks replay (W24), retry (W25), rate_limit (W26), timeouts (W27),
// covers (W28) and an on_fail route (W29).
func checkNodeReliability(nodePath string, node designmodels.SpecNode, knownNodeIDs map[string]bool) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	if node.Replay != "" && !shared.IsOneOf(node.Replay, knownReplayValues) {
		problems = append(problems, specProblem(nodePath+".replay", ruleMessageBadReplay))
	}
	problems = append(problems, checkNodeRetry(nodePath+".retry", node.Retry)...)
	if node.RateLimit != "" && !rateLimitPattern.MatchString(node.RateLimit) {
		problems = append(problems, specProblem(nodePath+".rate_limit", ruleMessageBadRateLimit))
	}
	problems = append(problems, checkNodeTimeouts(nodePath, node)...)
	problems = append(problems, checkNodeCovers(nodePath, node.Covers)...)
	return append(problems, checkNodeOnFailRoute(nodePath, node.OnFail, knownNodeIDs)...)
}

// checkNodeTimeouts checks the node timeout and the human timeout (W27).
func checkNodeTimeouts(nodePath string, node designmodels.SpecNode) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	if node.Timeout != "" && !isPositiveDuration(node.Timeout) {
		problems = append(problems, specProblem(nodePath+".timeout", ruleMessageBadTimeout))
	}
	if node.Human != nil && node.Human.Timeout != "" && !isPositiveDuration(node.Human.Timeout) {
		problems = append(problems, specProblem(nodePath+".human.timeout", ruleMessageBadTimeout))
	}
	return problems
}

// checkNodeCovers checks that every covered criterion id has the right shape (W28).
func checkNodeCovers(nodePath string, covers []string) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	for index, criterion := range covers {
		if !coversPattern.MatchString(criterion) {
			problems = append(problems, specProblem(fmt.Sprintf("%s.covers[%d]", nodePath, index), ruleMessageBadCovers))
		}
	}
	return problems
}

// checkNodeRetry checks retry max, backoff and every retry event (W25).
func checkNodeRetry(retryPath string, retry *designmodels.RetryPolicy) []designmodels.SpecValidationProblem {
	if retry == nil {
		return nil
	}
	problems := []designmodels.SpecValidationProblem{}
	if retry.Max < 0 {
		problems = append(problems, specProblem(retryPath+".max", ruleMessageNegativeRetryMax))
	}
	if retry.Backoff != "" && !shared.IsOneOf(retry.Backoff, knownBackoffs) {
		problems = append(problems, specProblem(retryPath+".backoff", ruleMessageBadBackoff))
	}
	for index, retryEvent := range retry.On {
		if isBlankSpecText(retryEvent) {
			problems = append(problems, specProblem(fmt.Sprintf("%s.on[%d]", retryPath, index), ruleMessageEmptyRetryEvent))
		}
	}
	return problems
}

// isPositiveDuration reports whether text is a Go duration greater than zero, such as 30s or 4h.
func isPositiveDuration(text string) bool {
	duration, err := time.ParseDuration(text)
	return err == nil && duration > 0
}

// checkNodeOnFailRoute checks that on_fail: route(<x>) names an existing node (W29). The route form is read by
// definitions.OnFailRouteText, the same function the build targets use. Whether any other on_fail text is allowed
// is the build check's rule, not this one.
func checkNodeOnFailRoute(nodePath string, onFail string, knownNodeIDs map[string]bool) []designmodels.SpecValidationProblem {
	routeTarget, hasRouteShape := definitions.OnFailRouteText(onFail)
	if !hasRouteShape {
		return nil
	}
	if knownNodeIDs[routeTarget] {
		return nil
	}
	message := fmt.Sprintf("on_fail routes to unknown node %q", routeTarget)
	return []designmodels.SpecValidationProblem{specProblem(nodePath+".on_fail", message)}
}

// checkNodeCounts checks that step_cap and verify.k are not negative (W30).
func checkNodeCounts(nodePath string, node designmodels.SpecNode) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	if node.StepCap < 0 {
		problems = append(problems, specProblem(nodePath+".step_cap", ruleMessageNegativeStepCap))
	}
	if node.Verify.K < 0 {
		problems = append(problems, specProblem(nodePath+".verify.k", ruleMessageNegativeVerifyK))
	}
	return problems
}

// checkNodeThresholds checks every verify threshold by sorted name: the name, and a value from 0 to 1 (W31).
func checkNodeThresholds(nodePath string, thresholds map[string]float64) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	for _, thresholdName := range sortedKeysOfNumbers(thresholds) {
		thresholdPath := nodePath + ".verify.thresholds." + thresholdName
		if !asciiIdentifierPattern.MatchString(thresholdName) {
			problems = append(problems, specProblem(thresholdPath, ruleMessageBadThresholdName))
		}
		if !isFraction(thresholds[thresholdName]) {
			problems = append(problems, specProblem(thresholdPath, ruleMessageBadThresholdValue))
		}
	}
	return problems
}

// isFraction reports whether value is a real number from 0 to 1 (NaN is not).
func isFraction(value float64) bool {
	return !math.IsNaN(value) && value >= 0 && value <= 1
}

// checkNodeListEntries reports every blank entry of tools, rules, data_egress and the verify lists (W32).
func checkNodeListEntries(nodePath string, node designmodels.SpecNode) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	problems = append(problems, checkListEntries(nodePath+".tools", node.Tools)...)
	problems = append(problems, checkListEntries(nodePath+".rules", node.Rules)...)
	problems = append(problems, checkListEntries(nodePath+".data_egress", node.DataEgress)...)
	problems = append(problems, checkListEntries(nodePath+".verify.fixtures", node.Verify.Fixtures)...)
	problems = append(problems, checkListEntries(nodePath+".verify.assert", node.Verify.Assert)...)
	problems = append(problems, checkListEntries(nodePath+".verify.contract_tests", node.Verify.ContractTests)...)
	problems = append(problems, checkListEntries(nodePath+".verify.mutants", node.Verify.Mutants)...)
	return problems
}

// checkListEntries reports every blank entry of one list.
func checkListEntries(listPath string, entries []string) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	for index, entry := range entries {
		if isBlankSpecText(entry) {
			problems = append(problems, specProblem(fmt.Sprintf("%s[%d]", listPath, index), ruleMessageEmptyEntry))
		}
	}
	return problems
}

// --- Edges (W33) ---

// checkSpecEdges reports every edge endpoint that names a node the spec does not have (W33).
func checkSpecEdges(spec *designmodels.WorkflowSpec) []designmodels.SpecValidationProblem {
	knownNodeIDs := nodeIDSet(spec.Nodes)
	problems := []designmodels.SpecValidationProblem{}
	for edgeIndex, edge := range spec.Edges {
		for endpointIndex, endpoint := range edge {
			if knownNodeIDs[endpoint] {
				continue
			}
			endpointPath := fmt.Sprintf("edges[%d][%d]", edgeIndex, endpointIndex)
			problems = append(problems, specProblem(endpointPath, fmt.Sprintf("edge names unknown node %q", endpoint)))
		}
	}
	return problems
}
