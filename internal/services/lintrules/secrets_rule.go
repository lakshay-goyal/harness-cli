package lintrules

import (
	"fmt"
	"sort"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
)

// LiteralSecretsRuleID is the id of the rule that checks the spec holds no literal secret.
const LiteralSecretsRuleID = "L0-05"

// literalSecretsRuleTitle is the short name of L0-05.
const literalSecretsRuleTitle = "no-literal-secrets"

// LiteralSecretFinder finds literal secrets in text. services.SecretScanner (S13) satisfies it.
// It is declared here because lintrules cannot import services, which imports lintrules (D07).
type LiteralSecretFinder interface {
	FindLiteralSecrets(text string) []sharedmodels.SecretMatch
}

// literalSecretsRule is L0-05: the spec lists secrets by environment name only and holds no literal
// secret in any text field (PRD §10.1, §14).
type literalSecretsRule struct {
	finder LiteralSecretFinder
}

// NewLiteralSecretsRule returns rule L0-05. A nil finder makes every check report one error.
func NewLiteralSecretsRule(finder LiteralSecretFinder) Rule {
	return literalSecretsRule{finder: finder}
}

// ID returns "L0-05".
func (rule literalSecretsRule) ID() string { return LiteralSecretsRuleID }

// Title returns "no-literal-secrets".
func (rule literalSecretsRule) Title() string { return literalSecretsRuleTitle }

// specText is one piece of spec text to scan, with its path and, under nodes[i], the node's id.
type specText struct {
	Path   string
	NodeID string
	Text   string
}

// Check reports every secrets entry that is not an environment name, then every text field that holds a
// literal secret. Messages hold only the path and the scanner's rule id, never the found text (D08).
func (rule literalSecretsRule) Check(input LintInput) []designmodels.LintFinding {
	// 1. Without a scanner nothing can be checked, so the rule fails closed (R08).
	if rule.finder == nil {
		message := "cannot check for literal secrets: no secret scanner is configured"
		return []designmodels.LintFinding{newLiteralSecretsError("", "spec", message)}
	}
	spec := input.Spec
	if spec == nil {
		return nil
	}

	// 2. Every secrets entry must be an environment variable name (R09).
	findings := checkSecretNames(spec.Secrets)
	// 3. No text field may hold a literal secret: one finding per path, naming the first match's rule (R10).
	for _, text := range collectSpecTexts(spec) {
		matches := rule.finder.FindLiteralSecrets(text.Text)
		if len(matches) == 0 {
			continue
		}
		message := fmt.Sprintf("%s holds a literal secret (rule %s); replace it with a secret reference such as $NAME", text.Path, DisplayName(matches[0].Rule))
		findings = append(findings, newLiteralSecretsError(rule.secretFreeNodeID(text.NodeID), text.Path, message))
	}
	return findings
}

// secretFreeNodeID returns the node id to put in a finding, or "" when the id itself holds a literal
// secret, so that no finding of that node repeats the secret in its node id field.
func (rule literalSecretsRule) secretFreeNodeID(nodeID string) string {
	if nodeID == "" || len(rule.finder.FindLiteralSecrets(nodeID)) > 0 {
		return ""
	}
	return nodeID
}

// newLiteralSecretsError builds one L0-05 error finding.
func newLiteralSecretsError(nodeID string, path string, message string) designmodels.LintFinding {
	return newLintFinding(LiteralSecretsRuleID, designmodels.LintSeverityError, nodeID, path, message)
}

// checkSecretNames reports every secrets entry that is not an environment variable name.
// The message names only the path, because the entry itself may be the secret (R11).
func checkSecretNames(secretNames []string) []designmodels.LintFinding {
	var findings []designmodels.LintFinding
	for index, secretName := range secretNames {
		if isEnvironmentName(secretName) {
			continue
		}
		path := fmt.Sprintf("secrets[%d]", index)
		message := path + " is not an environment variable name; keep the secret outside the spec and list only its name"
		findings = append(findings, newLiteralSecretsError("", path, message))
	}
	return findings
}

// collectSpecTexts returns every non-empty text field of the spec, in the §4.4 order.
// A secrets entry that is not an environment name is left out: the name check already reported it (D09).
func collectSpecTexts(spec *designmodels.WorkflowSpec) []specText {
	var texts []specText
	texts = appendSpecText(texts, "", "id", spec.ID)
	texts = appendSpecText(texts, "", "intent", spec.Intent)
	texts = appendSpecText(texts, "", "trigger.cron", spec.Trigger.Cron)
	texts = appendSpecText(texts, "", "trigger.every", spec.Trigger.Every)
	texts = appendSpecText(texts, "", "trigger.tz", spec.Trigger.Timezone)
	for index, secretName := range spec.Secrets {
		if isEnvironmentName(secretName) {
			texts = appendSpecText(texts, "", fmt.Sprintf("secrets[%d]", index), secretName)
		}
	}
	if spec.OnError != nil {
		texts = appendSpecText(texts, "", "on_error.notify", spec.OnError.Notify)
	}
	for _, schemaName := range sortedSchemaNames(spec.Schemas) {
		texts = append(texts, collectSchemaTexts("schemas."+DisplayName(schemaName), spec.Schemas[schemaName])...)
	}
	for index, node := range spec.Nodes {
		texts = append(texts, collectNodeTexts(index, node)...)
	}
	return texts
}

// collectSchemaTexts returns the description, the enum values, the properties (names sorted, walked
// recursively) and the items of one schema, in that order.
func collectSchemaTexts(prefix string, schema designmodels.JSONSchemaSubset) []specText {
	var texts []specText
	texts = appendSpecText(texts, "", prefix+".description", schema.Description)
	texts = appendSpecTextList(texts, "", prefix+".enum", schema.Enum)
	for _, propertyName := range sortedSchemaNames(schema.Properties) {
		propertyPrefix := prefix + ".properties." + DisplayName(propertyName)
		texts = append(texts, collectSchemaTexts(propertyPrefix, schema.Properties[propertyName])...)
	}
	if schema.Items != nil {
		texts = append(texts, collectSchemaTexts(prefix+".items", *schema.Items)...)
	}
	return texts
}

// collectNodeTexts returns every text field of one node, in the §4.4 order.
func collectNodeTexts(index int, node designmodels.SpecNode) []specText {
	prefix := nodePath(index)
	nodeID := node.ID

	texts := appendSpecText(nil, nodeID, prefix+".id", node.ID)
	texts = appendSpecText(texts, nodeID, prefix+".uses", node.Uses)
	texts = appendSpecText(texts, nodeID, prefix+".model", node.Model)
	texts = appendSpecText(texts, nodeID, prefix+".prompt", node.Prompt)
	for _, inputName := range sortedBindingInputNames(node.In) {
		texts = appendSpecText(texts, nodeID, prefix+".in."+DisplayName(inputName), node.In[inputName])
	}
	texts = appendSpecTextList(texts, nodeID, prefix+".rules", node.Rules)
	texts = appendSpecText(texts, nodeID, prefix+".on_fail", node.OnFail)
	if node.Human != nil {
		texts = appendSpecText(texts, nodeID, prefix+".human.when", node.Human.When)
		texts = appendSpecText(texts, nodeID, prefix+".human.channel", node.Human.Channel)
		texts = appendSpecText(texts, nodeID, prefix+".human.timeout", node.Human.Timeout)
	}
	texts = appendSpecText(texts, nodeID, prefix+".idempotency_key", node.IdempotencyKey)
	texts = appendSpecText(texts, nodeID, prefix+".rate_limit", node.RateLimit)
	texts = appendSpecText(texts, nodeID, prefix+".timeout", node.Timeout)
	texts = appendSpecTextList(texts, nodeID, prefix+".tools", node.Tools)
	texts = appendSpecTextList(texts, nodeID, prefix+".data_egress", node.DataEgress)
	texts = appendSpecTextList(texts, nodeID, prefix+".covers", node.Covers)
	return append(texts, collectVerifyTexts(nodeID, prefix+".verify", node.Verify)...)
}

// collectVerifyTexts returns every text field of a node's verify block, in the §4.4 order.
func collectVerifyTexts(nodeID string, prefix string, verify designmodels.NodeVerify) []specText {
	var texts []specText
	texts = appendSpecTextList(texts, nodeID, prefix+".fixtures", verify.Fixtures)
	texts = appendSpecTextList(texts, nodeID, prefix+".assert", verify.Assert)
	texts = appendSpecText(texts, nodeID, prefix+".eval_set", verify.Evals)
	texts = appendSpecText(texts, nodeID, prefix+".rubric", verify.Rubric)
	texts = appendSpecTextList(texts, nodeID, prefix+".contract_tests", verify.ContractTests)
	texts = appendSpecTextList(texts, nodeID, prefix+".mutants", verify.Mutants)
	return texts
}

// appendSpecText adds one text field, unless it is empty.
func appendSpecText(texts []specText, nodeID string, path string, text string) []specText {
	if text == "" {
		return texts
	}
	return append(texts, specText{Path: path, NodeID: nodeID, Text: text})
}

// appendSpecTextList adds each non-empty item of a list, with its index in the path ("rules[1]").
func appendSpecTextList(texts []specText, nodeID string, path string, items []string) []specText {
	for index, item := range items {
		texts = appendSpecText(texts, nodeID, fmt.Sprintf("%s[%d]", path, index), item)
	}
	return texts
}

// sortedSchemaNames returns the names of a schema map in byte order, so findings never depend on map order.
func sortedSchemaNames(schemas map[string]designmodels.JSONSchemaSubset) []string {
	names := make([]string, 0, len(schemas))
	for name := range schemas {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// isEnvironmentName reports whether name matches [A-Za-z_][A-Za-z0-9_]*, the S13 rule for secret names.
func isEnvironmentName(name string) bool {
	if name == "" {
		return false
	}
	for position, character := range name {
		if !isEnvironmentNameCharacter(character, position) {
			return false
		}
	}
	return true
}

// isEnvironmentNameCharacter reports whether a character may stand at this position: a digit may not come first.
func isEnvironmentNameCharacter(character rune, position int) bool {
	isLetter := (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z')
	isDigit := character >= '0' && character <= '9'
	return isLetter || character == '_' || (isDigit && position > 0)
}
