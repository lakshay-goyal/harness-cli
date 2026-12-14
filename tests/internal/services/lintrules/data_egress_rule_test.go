package lintrules_test

import (
	"reflect"
	"strings"
	"testing"

	lintrules "harness_cli/internal/services/lintrules"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/testutil"
)

// dataEgressRepeatCount is how many times T19 runs each rule on the same input.
const dataEgressRepeatCount = 20

// dataEgressControlNodeID is a node id with an escape byte, which every message must show quoted.
const dataEgressControlNodeID = "a\x1bb"

// dataEgressTestCase is one node alone in a spec and the exact L0-09 findings it must give.
type dataEgressTestCase struct {
	name     string
	node     designmodels.SpecNode
	expected []designmodels.LintFinding
}

// dataEgressError builds one expected L0-09 error.
func dataEgressError(nodeID string, path string, message string) designmodels.LintFinding {
	return policyFinding(lintrules.DataEgressRuleID, designmodels.LintSeverityError, nodeID, path, message)
}

// dataEgressMissing is the expected error for node at nodes[0] that sends data off the machine for reason.
func dataEgressMissing(nodeID string, reason string) designmodels.LintFinding {
	message := nodeID + " sends data off the machine (" + reason + ") but declares no data_egress"
	return dataEgressError(nodeID, "nodes[0].data_egress", message)
}

// dataEgressRunCases checks each node alone in a spec with a freshly built L0-09 rule.
func dataEgressRunCases(t *testing.T, testCases []dataEgressTestCase) {
	t.Helper()

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rule := lintrules.NewDataEgressRule()
			input := lintrules.LintInput{Spec: policyInlineSpec([]designmodels.SpecNode{testCase.node}, nil)}

			findings := policyCheckWithoutPanic(t, rule, input)

			policyAssertFindings(t, testCase.expected, findings)
		})
	}
}

// dataEgressNode builds a node with an id, a kind, a connector and an effect, and no data_egress.
func dataEgressNode(nodeID string, kind string, uses string, effects string) designmodels.SpecNode {
	return designmodels.SpecNode{ID: nodeID, Kind: kind, Uses: uses, Effects: effects}
}

// dataEgressLLMNodeWithEntry returns an llm node "draft" whose only data_egress entry is entry.
func dataEgressLLMNodeWithEntry(entry string) designmodels.SpecNode {
	return designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, DataEgress: []string{entry}}
}

// dataEgressBadEntry is the expected error for entry at nodes[0].data_egress[0] of draft.
func dataEgressBadEntry(entry string) designmodels.LintFinding {
	message := "data_egress entry " + lintrules.DisplayName(entry) + " of draft is not a host name such as api.x.com"
	return dataEgressError("draft", "nodes[0].data_egress[0]", message)
}

// dataEgressHostName joins labels of the given lengths with dots, each label made of one repeated letter.
func dataEgressHostName(labelLengths []int) string {
	letters := "abcdefgh"
	labels := []string{}
	for index, length := range labelLengths {
		labels = append(labels, strings.Repeat(string(letters[index]), length))
	}
	return strings.Join(labels, ".")
}

// dataEgressQuotingInput is an input on which all six rules report something about a node whose id has an escape byte.
func dataEgressQuotingInput() lintrules.LintInput {
	intent := testutil.NewXPostingIntent()
	intent.Autonomy = intakemodels.AutonomyDraftOnly
	node := designmodels.SpecNode{
		ID:        dataEgressControlNodeID,
		Kind:      designmodels.NodeKindAction,
		Uses:      "mcp:x/create_post",
		Effects:   designmodels.NodeEffectExternalWrite,
		Prompt:    "use " + secretsMarker,
		RateLimit: "not-a-claim",
		Covers:    []string{"S\x1bC"},
	}
	return lintrules.LintInput{
		Spec:   policyInlineSpec([]designmodels.SpecNode{node}, nil),
		Intent: intent,
		Claims: testutil.NewXPostingClaims(),
		Now:    testutil.FixedTime,
	}
}

// dataEgressBusyInput is the x-posting input with several problems, unsorted claims and a filled test index,
// so a rule that sorted or edited its input would show it. Each call builds a new, equal input.
func dataEgressBusyInput(t *testing.T) lintrules.LintInput {
	t.Helper()

	input := policyTestInput(t, "lint_l0_05_literal_secret.yaml")
	input.Spec.Nodes[1].DataEgress = nil
	input.Spec.Nodes[0].Covers = []string{"SC9", "SC1"}
	input.Spec.Nodes[4].IdempotencyKey = "uuid()"
	input.Spec.Edges = append(input.Spec.Edges, [2]string{"guard", "publish"})
	laterClaim := testutil.NewTestClaim("C9", researchmodels.ClaimFacetLegal, researchmodels.ClaimLevelMust)
	input.Claims = append([]researchmodels.Claim{laterClaim}, input.Claims...)
	input.Claims[1].AppliesTo = []string{"record", "draft"}
	input.TestIndex = map[string][]string{"SC2": {"t2", "t1"}, "SC1": {"t1"}}
	return input
}

// T17 (R18, E35, E36; finder EC40): nodes that send data off the machine must declare data_egress.
func TestDataEgressRuleRequiresEgressOnNodesThatLeaveTheMachine(t *testing.T) {
	rule := lintrules.NewDataEgressRule()

	seededFindings := rule.Check(policyTestInput(t, "lint_l0_09_egress_undeclared.yaml"))
	validFindings := rule.Check(policyTestInput(t, "x_posting_valid.yaml"))

	if rule.ID() != "L0-09" || lintrules.DataEgressRuleID != "L0-09" {
		t.Errorf("expected rule id L0-09, got %q (constant %q)", rule.ID(), lintrules.DataEgressRuleID)
	}
	if rule.Title() != "data-egress-declared" {
		t.Errorf("expected title data-egress-declared, got %q", rule.Title())
	}
	policyAssertFindings(t, []designmodels.LintFinding{
		dataEgressError("publish", "nodes[4].data_egress", "publish sends data off the machine (it makes an external write) but declares no data_egress"),
	}, seededFindings)
	policyAssertFindings(t, nil, validFindings)

	dataEgressRunCases(t, []dataEgressTestCase{
		{name: "llm node", node: dataEgressNode("draft", designmodels.NodeKindLLM, "", ""), expected: []designmodels.LintFinding{dataEgressMissing("draft", "it is an llm node")}},
		{name: "agent node", node: dataEgressNode("research", designmodels.NodeKindAgent, "", ""), expected: []designmodels.LintFinding{dataEgressMissing("research", "it is an agent node")}},
		{name: "action with a connector", node: dataEgressNode("read_rows", designmodels.NodeKindAction, "mcp:google-sheets/read_rows", designmodels.NodeEffectRead), expected: []designmodels.LintFinding{dataEgressMissing("read_rows", "it calls a connector")}},
		{name: "check node with an external write", node: dataEgressNode("guard", designmodels.NodeKindCheck, "", designmodels.NodeEffectExternalWrite), expected: []designmodels.LintFinding{dataEgressMissing("guard", "it makes an external write")}},
		{name: "llm node with an external write names the llm reason", node: dataEgressNode("draft", designmodels.NodeKindLLM, "", designmodels.NodeEffectExternalWrite), expected: []designmodels.LintFinding{dataEgressMissing("draft", "it is an llm node")}},
		{name: "agent node with an external write names the agent reason", node: dataEgressNode("research", designmodels.NodeKindAgent, "", designmodels.NodeEffectExternalWrite), expected: []designmodels.LintFinding{dataEgressMissing("research", "it is an agent node")}},
		{name: "connector with an external write names the write", node: dataEgressNode("publish", designmodels.NodeKindAction, "mcp:x/create_post", designmodels.NodeEffectExternalWrite), expected: []designmodels.LintFinding{dataEgressMissing("publish", "it makes an external write")}},
		{name: "human node", node: dataEgressNode("approve", designmodels.NodeKindHuman, "", ""), expected: nil},
		{name: "transform node", node: dataEgressNode("shape", designmodels.NodeKindTransform, "", ""), expected: nil},
		{name: "action whose uses is only spaces", node: dataEgressNode("local", designmodels.NodeKindAction, "   ", designmodels.NodeEffectWrite), expected: nil},
		{name: "action without uses", node: dataEgressNode("local", designmodels.NodeKindAction, "", designmodels.NodeEffectWrite), expected: nil},
	})
}

// An action that only reads or touches local files (uses mcp:filesystem/<operation>, effects none or read) keeps its data on the
// machine, so it needs no data_egress. A local file write and an external write still count as leaving it.
func TestDataEgressRuleTreatsLocalFilesystemReadsAsLocal(t *testing.T) {
	dataEgressRunCases(t, []dataEgressTestCase{
		{name: "filesystem read", node: dataEgressNode("read_resume", designmodels.NodeKindAction, "mcp:filesystem/read_file", designmodels.NodeEffectRead), expected: nil},
		{name: "filesystem with no effect", node: dataEgressNode("check_file", designmodels.NodeKindAction, "mcp:filesystem/stat", designmodels.NodeEffectNone), expected: nil},
		{name: "filesystem write", node: dataEgressNode("save_copy", designmodels.NodeKindAction, "mcp:filesystem/write_file", designmodels.NodeEffectWrite), expected: []designmodels.LintFinding{dataEgressMissing("save_copy", "it calls a connector")}},
		{name: "filesystem external write", node: dataEgressNode("upload", designmodels.NodeKindAction, "mcp:filesystem/write_file", designmodels.NodeEffectExternalWrite), expected: []designmodels.LintFinding{dataEgressMissing("upload", "it makes an external write")}},
		{name: "a connector named like filesystem", node: dataEgressNode("sync", designmodels.NodeKindAction, "mcp:filesystem-cloud/read_file", designmodels.NodeEffectRead), expected: []designmodels.LintFinding{dataEgressMissing("sync", "it calls a connector")}},
		{name: "another connector with read", node: dataEgressNode("read_mail", designmodels.NodeKindAction, "mcp:gmail/list_messages", designmodels.NodeEffectRead), expected: []designmodels.LintFinding{dataEgressMissing("read_mail", "it calls a connector")}},
	})
}

// T18 (R19, E37; finder EC39): every data_egress entry must be a lower-case host name of at most 253 bytes.
func TestDataEgressRuleRejectsEntriesThatAreNotHostNames(t *testing.T) {
	longestLabelHost := dataEgressHostName([]int{63, 3})
	tooLongLabelHost := dataEgressHostName([]int{64, 3})
	longestHost := dataEgressHostName([]int{63, 63, 63, 61})
	tooLongHost := dataEgressHostName([]int{63, 63, 63, 62})
	if len(longestHost) != 253 || len(tooLongHost) != 254 {
		t.Fatalf("test setup: expected host lengths 253 and 254, got %d and %d", len(longestHost), len(tooLongHost))
	}
	testCases := []dataEgressTestCase{
		{name: "simple host", node: dataEgressLLMNodeWithEntry("api.x.com"), expected: nil},
		{name: "host with digits and a hyphen", node: dataEgressLLMNodeWithEntry("api-2.example0.com"), expected: nil},
		{name: "63-byte label", node: dataEgressLLMNodeWithEntry(longestLabelHost), expected: nil},
		{name: "253-byte host", node: dataEgressLLMNodeWithEntry(longestHost), expected: nil},
	}
	badEntries := []struct {
		name  string
		entry string
	}{
		{name: "upper case", entry: "API.X.COM"},
		{name: "port", entry: "api.x.com:443"},
		{name: "scheme", entry: "https://api.x.com"},
		{name: "path", entry: "api.x.com/v2"},
		{name: "single label", entry: "localhost"},
		{name: "label starts with a hyphen", entry: "-a.com"},
		{name: "label ends with a hyphen", entry: "a-.com"},
		{name: "wildcard", entry: "*.x.com"},
		{name: "empty label", entry: "a..b"},
		{name: "trailing dot", entry: "api.x.com."},
		{name: "leading dot", entry: ".x.com"},
		{name: "64-byte label", entry: tooLongLabelHost},
		{name: "254-byte host", entry: tooLongHost},
		{name: "empty entry", entry: ""},
		{name: "space inside", entry: "api x.com"},
		{name: "non-ASCII letter", entry: "ä.com"},
	}
	for _, badEntry := range badEntries {
		testCases = append(testCases, dataEgressTestCase{
			name:     badEntry.name,
			node:     dataEgressLLMNodeWithEntry(badEntry.entry),
			expected: []designmodels.LintFinding{dataEgressBadEntry(badEntry.entry)},
		})
	}

	dataEgressRunCases(t, testCases)
}

// T19 (R21, R01, E38, E39; finder EC41, EC42): every message quotes spec text, and no rule changes its input or
// gives different findings on a second run.
func TestPolicyRulesQuoteSpecTextAndNeverChangeTheirInput(t *testing.T) {
	quotedNodeID := lintrules.DisplayName(dataEgressControlNodeID)
	finder := substringSecretFinder{marker: secretsMarker}

	for _, rule := range policyAllRules(finder) {
		t.Run(rule.ID()+" quotes", func(t *testing.T) {
			findings := policyCheckWithoutPanic(t, rule, dataEgressQuotingInput())

			if len(findings) == 0 {
				t.Fatalf("expected findings about the node %s", quotedNodeID)
			}
			mentionsTheNode := false
			for _, finding := range findings {
				if strings.Contains(finding.Message, "\x1b") {
					t.Errorf("message holds a raw escape byte: %q", finding.Message)
				}
				if strings.Contains(finding.Message, quotedNodeID) {
					mentionsTheNode = true
				}
			}
			if rule.ID() != lintrules.LiteralSecretsRuleID && !mentionsTheNode {
				t.Errorf("expected a message naming %s, got %+v", quotedNodeID, findings)
			}
		})
	}

	for _, rule := range policyAllRules(finder) {
		t.Run(rule.ID()+" is pure", func(t *testing.T) {
			input := dataEgressBusyInput(t)
			untouchedInput := dataEgressBusyInput(t)

			firstFindings := rule.Check(input)
			for run := 1; run < dataEgressRepeatCount; run++ {
				findings := rule.Check(input)
				if !reflect.DeepEqual(findings, firstFindings) {
					t.Fatalf("run %d gave\n%+v\nbut the first run gave\n%+v", run, findings, firstFindings)
				}
			}

			if !reflect.DeepEqual(input, untouchedInput) {
				t.Errorf("rule %s changed its input", rule.ID())
			}
		})
	}
}

// T26 (R01; finder EC09): a nil spec, an empty spec and nil lists never make a rule panic, and every finding
// carries the rule's own id.
func TestPolicyRulesNeverPanicOnNilOrEmptySpecs(t *testing.T) {
	specWithNilLists := &designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{{ID: "publish", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite, RateLimit: "research://claims/C7"}}}
	testCases := []struct {
		name  string
		input lintrules.LintInput
	}{
		{name: "nil spec without intent", input: lintrules.LintInput{}},
		{name: "nil spec with intent", input: lintrules.LintInput{Intent: testutil.NewXPostingIntent(), Now: testutil.FixedTime}},
		{name: "nil spec with a draft-only intent", input: lintrules.LintInput{Intent: &intakemodels.IntentContract{Autonomy: intakemodels.AutonomyDraftOnly}}},
		{name: "empty spec", input: lintrules.LintInput{Spec: &designmodels.WorkflowSpec{}, Intent: testutil.NewXPostingIntent()}},
		{name: "empty node list", input: lintrules.LintInput{Spec: policyInlineSpec([]designmodels.SpecNode{}, nil), Intent: testutil.NewXPostingIntent()}},
		{name: "node with nil lists and maps", input: lintrules.LintInput{Spec: specWithNilLists, Intent: &intakemodels.IntentContract{Autonomy: intakemodels.AutonomyApproveEach}}},
	}

	for _, testCase := range testCases {
		for _, rule := range policyAllRules(substringSecretFinder{marker: secretsMarker}) {
			t.Run(testCase.name+" "+rule.ID(), func(t *testing.T) {
				findings := policyCheckWithoutPanic(t, rule, testCase.input)

				for _, finding := range findings {
					if finding.RuleID != rule.ID() {
						t.Errorf("expected rule id %s on every finding, got %+v", rule.ID(), finding)
					}
				}
			})
		}
	}
}
