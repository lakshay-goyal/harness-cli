package lintrules_test

import (
	"sort"
	"strings"
	"testing"

	lintrules "harness_cli/internal/services/lintrules"
	"harness_cli/internal/types"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// secretsMarker is the fake secret text the substring finder looks for in these tests.
const secretsMarker = "FAKESECRET"

// secretsLongTextRepeat is how many two-byte runes the long-text case puts before the marker.
const secretsLongTextRepeat = 400000

// secretsRecordingFinder remembers every text it was asked to scan and never finds anything.
type secretsRecordingFinder struct {
	scannedTexts []string
}

// FindLiteralSecrets records the text and reports no match.
func (finder *secretsRecordingFinder) FindLiteralSecrets(text string) []sharedmodels.SecretMatch {
	finder.scannedTexts = append(finder.scannedTexts, text)
	return nil
}

// secretsFound is the expected L0-05 error for a literal secret found at path by the fake finder.
func secretsFound(nodeID string, path string) designmodels.LintFinding {
	message := path + " holds a literal secret (rule fake_rule); replace it with a secret reference such as $NAME"
	return policyFinding(lintrules.LiteralSecretsRuleID, designmodels.LintSeverityError, nodeID, path, message)
}

// secretsBadName is the expected L0-05 error for a secrets entry that is not an environment variable name.
func secretsBadName(index string) designmodels.LintFinding {
	path := "secrets[" + index + "]"
	message := path + " is not an environment variable name; keep the secret outside the spec and list only its name"
	return policyFinding(lintrules.LiteralSecretsRuleID, designmodels.LintSeverityError, "", path, message)
}

// secretsSortedByPath returns a copy of the findings sorted by path, for checks that do not pin the order.
func secretsSortedByPath(findings []designmodels.LintFinding) []designmodels.LintFinding {
	sortedFindings := append([]designmodels.LintFinding{}, findings...)
	sort.SliceStable(sortedFindings, func(first, second int) bool {
		return sortedFindings[first].Path < sortedFindings[second].Path
	})
	return sortedFindings
}

// secretsAssertNoMessageHolds fails the test when any message contains the text.
func secretsAssertNoMessageHolds(t *testing.T, findings []designmodels.LintFinding, text string) {
	t.Helper()

	for _, finding := range findings {
		if text != "" && strings.Contains(finding.Message, text) {
			t.Errorf("message must not contain %q: %+v", text, finding)
		}
	}
}

// secretsMarked returns text with the marker in it.
func secretsMarked(prefix string) string {
	return prefix + " " + secretsMarker
}

// secretsMarkedList returns a two-item list whose second item holds the marker.
func secretsMarkedList() []string {
	return []string{"clean", secretsMarker}
}

// T08 (R08, E14): without a finder the rule reports one error at spec and nothing else.
func TestLiteralSecretsRuleFailsClosedWithoutAFinder(t *testing.T) {
	rule := lintrules.NewLiteralSecretsRule(nil)

	findings := policyCheckWithoutPanic(t, rule, policyTestInput(t, "lint_l0_05_literal_secret.yaml"))

	if rule.ID() != "L0-05" || lintrules.LiteralSecretsRuleID != "L0-05" {
		t.Errorf("expected rule id L0-05, got %q (constant %q)", rule.ID(), lintrules.LiteralSecretsRuleID)
	}
	if rule.Title() != "no-literal-secrets" {
		t.Errorf("expected title no-literal-secrets, got %q", rule.Title())
	}
	policyAssertFindings(t, []designmodels.LintFinding{
		policyFinding(lintrules.LiteralSecretsRuleID, designmodels.LintSeverityError, "", "spec", "cannot check for literal secrets: no secret scanner is configured"),
	}, findings)
}

// T09 (R09, R11, E15; finder EC20): an entry that is not an env name is one error, is never scanned and is never printed.
func TestLiteralSecretsRuleRejectsSecretsEntriesThatAreNotNames(t *testing.T) {
	seededFindings := lintrules.NewLiteralSecretsRule(substringSecretFinder{marker: "sk-ant-"}).Check(policyTestInput(t, "lint_l0_05_literal_secret.yaml"))

	policyAssertFindings(t, []designmodels.LintFinding{secretsBadName("2")}, seededFindings)
	secretsAssertNoMessageHolds(t, seededFindings, "sk-ant")

	badNames := []struct {
		name  string
		entry string
	}{
		{name: "empty", entry: ""},
		{name: "hyphen", entry: "MY-KEY"},
		{name: "leading digit", entry: "1TOKEN"},
		{name: "non-ASCII letter", entry: "TOKÉN"},
		{name: "space", entry: "MY KEY"},
		{name: "key-looking text", entry: "sk-ant-FAKE-0000-NOT-A-REAL-KEY-0000"},
	}
	for _, testCase := range badNames {
		t.Run(testCase.name, func(t *testing.T) {
			finder := &secretsRecordingFinder{}
			spec := policyInlineSpec([]designmodels.SpecNode{{ID: "work", Kind: designmodels.NodeKindAction}}, nil)
			spec.Secrets = []string{testCase.entry}

			findings := policyCheckWithoutPanic(t, lintrules.NewLiteralSecretsRule(finder), types.LintInput{Spec: spec})

			policyAssertFindings(t, []designmodels.LintFinding{secretsBadName("0")}, findings)
			secretsAssertNoMessageHolds(t, findings, testCase.entry)
			for _, scannedText := range finder.scannedTexts {
				if scannedText == testCase.entry && testCase.entry != "" {
					t.Errorf("expected the bad entry %q not to be scanned", testCase.entry)
				}
			}
		})
	}
}

// T10 (R10, R11, E16, E17, E18): every text field is scanned, each path is reported once, and no message holds the secret.
// A node whose id holds a secret gets a blank node id on every one of its findings, so the id is never printed.
func TestLiteralSecretsRuleScansEveryTextFieldOncePerPath(t *testing.T) {
	input := policyTestInput(t, "x_posting_valid.yaml")
	spec := input.Spec
	spec.Nodes[1].Prompt = "use " + secretsMarker + " and also " + secretsMarker
	spec.Nodes[3].Human.Channel = secretsMarker
	spec.Nodes[4].In["token"] = secretsMarker
	spec.Nodes[5].ID = secretsMarker + "_record"
	spec.Nodes[5].Timeout = secretsMarker
	textProperty := spec.Schemas["PostRow"].Properties["text"]
	textProperty.Description = secretsMarker
	spec.Schemas["PostRow"].Properties["text"] = textProperty

	findings := policyCheckWithoutPanic(t, lintrules.NewLiteralSecretsRule(substringSecretFinder{marker: secretsMarker}), input)

	policyAssertFindings(t, []designmodels.LintFinding{
		secretsFound("", "schemas.PostRow.properties.text.description"),
		secretsFound("draft", "nodes[1].prompt"),
		secretsFound("approve", "nodes[3].human.channel"),
		secretsFound("publish", "nodes[4].in.token"),
		secretsFound("", "nodes[5].id"),
		secretsFound("", "nodes[5].timeout"),
	}, findings)
	secretsAssertNoMessageHolds(t, findings, secretsMarker)
	for _, finding := range findings {
		if strings.Contains(finding.NodeID, secretsMarker) {
			t.Errorf("node id must not hold the secret: %+v", finding)
		}
	}
}

// T29 (R09, R10, D09; finder EC21): a valid name that looks like a key is scanned; a bad name is not, so no path has two findings.
func TestLiteralSecretsRuleScansValidSecretNamesButNeverBadOnes(t *testing.T) {
	spec := policyInlineSpec([]designmodels.SpecNode{{ID: "work", Kind: designmodels.NodeKindAction}}, nil)
	spec.Secrets = []string{"sk_ant_abc", "sk-ant-bad"}

	findings := policyCheckWithoutPanic(t, lintrules.NewLiteralSecretsRule(substringSecretFinder{marker: "ant"}), types.LintInput{Spec: spec})

	policyAssertFindings(t, []designmodels.LintFinding{
		secretsFound("", "secrets[0]"),
		secretsBadName("1"),
	}, secretsSortedByPath(findings))
	secretsAssertNoMessageHolds(t, findings, "sk_ant_abc")
	secretsAssertNoMessageHolds(t, findings, "sk-ant-bad")
}

// T30 (R10; finder EC23): every §4.4 path, in §4.4 order, with map names sorted and nested schemas walked.
func TestLiteralSecretsRuleReportsEveryPathInTheDocumentedOrder(t *testing.T) {
	innerSchema := designmodels.JSONSchemaSubset{Type: "string", Description: secretsMarker}
	itemSchema := designmodels.JSONSchemaSubset{Type: "string", Description: secretsMarker}
	spec := &designmodels.WorkflowSpec{
		Version: designmodels.CurrentWorkflowSpecVersion,
		ID:      secretsMarked("spec"),
		Intent:  secretsMarked("intent"),
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: secretsMarker, Every: secretsMarker, Timezone: secretsMarker},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Zeta": {Type: "string", Description: secretsMarker},
			"Alpha": {
				Type:        "object",
				Description: secretsMarker,
				Properties: map[string]designmodels.JSONSchemaSubset{
					"outer": {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{"inner": innerSchema}},
					"b":     {Type: "string", Enum: secretsMarkedList()},
				},
				Items: &itemSchema,
			},
		},
		Secrets: []string{"CLEAN_NAME", secretsMarker + "_NAME"},
		OnError: &designmodels.SpecErrorPolicy{Notify: secretsMarker},
		Nodes: []designmodels.SpecNode{
			{
				ID:             "worker",
				Kind:           designmodels.NodeKindAgent,
				Uses:           secretsMarked("uses"),
				Model:          secretsMarked("model"),
				Prompt:         secretsMarked("prompt"),
				In:             map[string]string{"zulu": secretsMarker, "alpha": secretsMarker, "clean": "read.out"},
				Rules:          secretsMarkedList(),
				OnFail:         secretsMarked("on_fail"),
				Human:          &designmodels.HumanGate{When: secretsMarker, Channel: secretsMarker, Timeout: secretsMarker},
				IdempotencyKey: secretsMarker,
				RateLimit:      secretsMarker,
				Timeout:        secretsMarker,
				Tools:          secretsMarkedList(),
				DataEgress:     secretsMarkedList(),
				Covers:         secretsMarkedList(),
				Verify: designmodels.NodeVerify{
					Fixtures:      secretsMarkedList(),
					Assert:        secretsMarkedList(),
					Evals:         secretsMarker,
					Rubric:        secretsMarker,
					ContractTests: secretsMarkedList(),
					Mutants:       secretsMarkedList(),
				},
			},
			{ID: "clean_node", Kind: designmodels.NodeKindTransform},
		},
	}
	expectedPaths := []string{
		"id", "intent", "trigger.cron", "trigger.every", "trigger.tz", "secrets[1]", "on_error.notify",
		"schemas.Alpha.description",
		"schemas.Alpha.properties.b.enum[1]",
		"schemas.Alpha.properties.outer.properties.inner.description",
		"schemas.Alpha.items.description",
		"schemas.Zeta.description",
		"nodes[0].uses", "nodes[0].model", "nodes[0].prompt", "nodes[0].in.alpha", "nodes[0].in.zulu", "nodes[0].rules[1]",
		"nodes[0].on_fail", "nodes[0].human.when", "nodes[0].human.channel", "nodes[0].human.timeout",
		"nodes[0].idempotency_key", "nodes[0].rate_limit", "nodes[0].timeout", "nodes[0].tools[1]",
		"nodes[0].data_egress[1]", "nodes[0].covers[1]", "nodes[0].verify.fixtures[1]", "nodes[0].verify.assert[1]",
		"nodes[0].verify.eval_set", "nodes[0].verify.rubric", "nodes[0].verify.contract_tests[1]", "nodes[0].verify.mutants[1]",
	}
	var expected []designmodels.LintFinding
	for _, path := range expectedPaths {
		nodeID := ""
		if strings.HasPrefix(path, "nodes[0]") {
			nodeID = "worker"
		}
		expected = append(expected, secretsFound(nodeID, path))
	}

	findings := policyCheckWithoutPanic(t, lintrules.NewLiteralSecretsRule(substringSecretFinder{marker: secretsMarker}), types.LintInput{Spec: spec})

	policyAssertFindings(t, expected, findings)
}

// T31 (R10, R21; finder EC25): very long and non-ASCII text is scanned without trouble, and non-ASCII ids are quoted.
func TestPolicyRulesHandleLongAndUnicodeText(t *testing.T) {
	longPrompt := strings.Repeat("é", secretsLongTextRepeat) + secretsMarker
	longSpec := policyInlineSpec([]designmodels.SpecNode{{ID: "draft", Kind: designmodels.NodeKindLLM, Prompt: longPrompt, DataEgress: []string{"api.anthropic.com"}}}, nil)
	unicodeNode := policyProtectedWrite("nœud")
	unicodeNode.Replay = ""

	secretFindings := policyCheckWithoutPanic(t, lintrules.NewLiteralSecretsRule(substringSecretFinder{marker: secretsMarker}), types.LintInput{Spec: longSpec})
	writeFindings := policyCheckWithoutPanic(t, lintrules.NewExternalWriteRule(), types.LintInput{Spec: policyInlineSpec([]designmodels.SpecNode{unicodeNode}, nil), Now: testutil.FixedTime})

	policyAssertFindings(t, []designmodels.LintFinding{secretsFound("draft", "nodes[0].prompt")}, secretFindings)
	policyAssertFindings(t, []designmodels.LintFinding{
		policyFinding(lintrules.ExternalWriteRuleID, designmodels.LintSeverityError, "nœud", "nodes[0].replay", `external write "nœud" does not declare replay (safe or unsafe)`),
	}, writeFindings)
}
