package build_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"testing"

	n8n "harness_cli/compile-target/n8n"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/testutil"
)

// n8nTestUUIDPattern is the shape of every node id and webhook id.
var n8nTestUUIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// n8nTestExpectedID computes the id R14 describes for a hash input.
func n8nTestExpectedID(input string) string {
	sum := sha256.Sum256([]byte(input))
	text := hex.EncodeToString(sum[:])
	return text[0:8] + "-" + text[8:12] + "-" + text[12:16] + "-" + text[16:20] + "-" + text[20:32]
}

// n8nTestWithTrigger returns the small spec with its top-level trigger replaced.
func n8nTestWithTrigger(trigger designmodels.SpecTrigger, nodes []designmodels.SpecNode) *designmodels.WorkflowSpec {
	spec := n8nTestSpec(nodes, nil)
	spec.Trigger = trigger
	return spec
}

// T04 (R07, R08): the trigger node follows the top-level trigger; the time zone comes from the spec, then the intent.
func TestN8nTriggerFollowsTheTopLevelTrigger(t *testing.T) {
	catalog := n8nTestCatalog(t)
	t.Run("cron", func(t *testing.T) {
		output := n8nTestCompile(t, n8nTestWithTrigger(designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9,13 * * 1-5"}, nil), nil)

		node := n8nTestNode(t, output.Workflow, "Trigger")
		expectedParameters := n8nTestJSONObject(t, `{"rule": {"interval": [{"field": "cronExpression", "expression": "0 9,13 * * 1-5"}]}}`)
		if node.Type != catalog.Nodes["schedule_trigger"].Type || node.TypeVersion != catalog.Nodes["schedule_trigger"].TypeVersion {
			t.Errorf("expected the catalog schedule trigger, got %s %v", node.Type, node.TypeVersion)
		}
		if !reflect.DeepEqual(node.Parameters, expectedParameters) {
			t.Errorf("expected parameters %v, got %v", expectedParameters, node.Parameters)
		}
		if n8nTestReportNode(t, output.Report, "Trigger").Status != buildmodels.N8nNodeStatusMapped {
			t.Error("expected the cron trigger to be mapped")
		}
	})
	t.Run("webhook", func(t *testing.T) {
		output := n8nTestCompile(t, n8nTestWithTrigger(designmodels.SpecTrigger{Type: designmodels.SpecTriggerWebhook}, nil), nil)

		node := n8nTestNode(t, output.Workflow, "Trigger")
		expectedParameters := n8nTestJSONObject(t, `{"path": "n8n-small", "httpMethod": "POST", "responseMode": "onReceived"}`)
		if node.Type != catalog.Nodes["webhook"].Type || !reflect.DeepEqual(node.Parameters, expectedParameters) {
			t.Errorf("unexpected webhook node %+v", node)
		}
		if node.WebhookID != n8nTestExpectedID("forge-n8n-webhook:n8n-small") {
			t.Errorf("expected the hash-based webhook id, got %q", node.WebhookID)
		}
		notes := n8nTestReportNode(t, output.Report, "Trigger").Notes
		if !reflect.DeepEqual(notes, []string{"n8n serves this path only while the workflow is active"}) {
			t.Errorf("unexpected webhook notes %q", notes)
		}
	})
	t.Run("manual", func(t *testing.T) {
		output := n8nTestCompile(t, n8nTestWithTrigger(designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual}, nil), nil)

		node := n8nTestNode(t, output.Workflow, "Trigger")
		if node.Type != catalog.Nodes["manual_trigger"].Type || len(node.Parameters) != 0 || node.Parameters == nil {
			t.Errorf("unexpected manual trigger %+v", node)
		}
	})
}

// T04 (E04): a kind-trigger node becomes the n8n trigger node under its own name, with its edges kept and the
// remaining roots connected without a duplicate.
func TestN8nTriggerKindNodeIsTheTriggerNode(t *testing.T) {
	spec := n8nTestSpec([]designmodels.SpecNode{
		{ID: "start", Kind: designmodels.NodeKindTrigger}, n8nTestAction("a", "mcp:x/p"), n8nTestAction("b", "mcp:x/p"),
	}, [][2]string{{"start", "a"}})

	output := n8nTestCompile(t, spec, nil)

	if !reflect.DeepEqual(n8nTestNodeNames(output.Workflow), []string{"start", "a", "b"}) {
		t.Errorf("expected nodes start, a, b, got %v", n8nTestNodeNames(output.Workflow))
	}
	expectedTargets := []buildmodels.N8nConnection{{Node: "a", Type: "main", Index: 0}, {Node: "b", Type: "main", Index: 0}}
	if got := output.Workflow.Connections["start"]["main"]; len(got) != 1 || !reflect.DeepEqual(got[0], expectedTargets) {
		t.Errorf("expected start to connect to a then b once, got %v", got)
	}
	if output.Report.Nodes[0].N8nName != "start" {
		t.Errorf("expected the trigger entry first, got %+v", output.Report.Nodes)
	}
}

// T04 (E05, E06, E32): the time zone is the spec's, else the intent's; absent gives {} settings and a note; a blank
// zone counts as absent; a zone name is not checked.
func TestN8nTimeZoneComesFromSpecThenIntent(t *testing.T) {
	zoneNote := "no time zone in the spec or intent; n8n will use its instance time zone"
	testCases := []struct {
		name             string
		specZone         string
		intent           *intakemodels.IntentContract
		expectedZone     string
		expectNoZoneNote bool
	}{
		{name: "spec zone wins", specZone: "Europe/London", intent: testutil.NewJobSearchIntent(), expectedZone: "Europe/London", expectNoZoneNote: true},
		{name: "E05 intent zone", intent: &intakemodels.IntentContract{OwnerTimezone: "America/New_York"}, expectedZone: "America/New_York", expectNoZoneNote: true},
		{name: "E06 nil intent", intent: nil},
		{name: "E06 blank intent zone", intent: &intakemodels.IntentContract{OwnerTimezone: "  "}, specZone: " "},
		{name: "unknown zone is written as is", specZone: "Mars/Phobos", expectedZone: "Mars/Phobos", expectNoZoneNote: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := n8nTestSpec(nil, nil)
			spec.Trigger.Timezone = testCase.specZone

			output := n8nTestCompile(t, spec, testCase.intent)

			if output.Workflow.Settings.Timezone != testCase.expectedZone {
				t.Errorf("expected time zone %q, got %q", testCase.expectedZone, output.Workflow.Settings.Timezone)
			}
			hasNote := false
			for _, note := range output.Report.Notes {
				hasNote = hasNote || note == zoneNote
			}
			if hasNote == testCase.expectNoZoneNote {
				t.Errorf("zone note present=%v, notes %q", hasNote, output.Report.Notes)
			}
			if !strings.Contains(output.WorkflowText, `"settings": {`) {
				t.Error("expected a settings object in workflow.json")
			}
		})
	}
}

// T05 (R09, R10, R11, E07, E08, E09, E11, E12): connector actions use the catalog node, others HTTP Request.
func TestN8nActionUsesConnectorNodeOrHTTPRequest(t *testing.T) {
	catalog := n8nTestCatalog(t)
	sheetOne := n8nTestAction("sheet_one", "mcp:google_sheets/read_rows")
	sheetTwo := n8nTestAction("sheet_two", "mcp:google_sheets/update_row")
	// sheetTwo comes first in the spec, so only sorting can put sheet_one first in used_by.
	spec := n8nTestSpec([]designmodels.SpecNode{
		{ID: "post", Kind: designmodels.NodeKindAction, Uses: "mcp:x/create_post", Effects: designmodels.NodeEffectExternalWrite},
		{ID: "hub", Kind: designmodels.NodeKindAction, Uses: "mcp:hubspot/create_contact", Effects: designmodels.NodeEffectExternalWrite},
		{ID: "look", Kind: designmodels.NodeKindAction, Uses: "mcp:hubspot/get_contact", Effects: designmodels.NodeEffectRead},
		{ID: "plain", Kind: designmodels.NodeKindAction, Uses: "mcp:hubspot/ping", Effects: ""},
		{ID: "writer", Kind: designmodels.NodeKindAction, Uses: "mcp:hubspot/save", Effects: designmodels.NodeEffectWrite},
		{ID: "odd", Kind: designmodels.NodeKindAction, Uses: "mcp:hubspot/odd", Effects: "surprise"},
		{ID: "upper", Kind: designmodels.NodeKindAction, Uses: "mcp:Gmail/send", Effects: designmodels.NodeEffectRead},
		sheetTwo, sheetOne,
	}, nil)

	output := n8nTestCompile(t, spec, nil)

	post := n8nTestNode(t, output.Workflow, "post")
	twitter := catalog.Connectors["x"]
	if post.Type != twitter.Type || post.TypeVersion != twitter.TypeVersion || len(post.Parameters) != 0 || post.Parameters == nil {
		t.Errorf("expected the x connector node with {} parameters, got %+v", post)
	}
	reference := post.Credentials[twitter.CredentialType]
	if reference.ID != nil || reference.Name != "forge x" {
		t.Errorf("expected credential forge x with a nil id, got %+v", post.Credentials)
	}
	if !strings.Contains(output.WorkflowText, `"id": null`) {
		t.Error("expected the credential id to be written as null")
	}
	if got := n8nTestReportNode(t, output.Report, "post"); got.Status != buildmodels.N8nNodeStatusNeedsSetup ||
		!reflect.DeepEqual(got.Notes, []string{"choose the create_post operation of x in n8n"}) {
		t.Errorf("unexpected report entry %+v", got)
	}
	expectedMethods := map[string]string{"hub": "POST", "look": "GET", "plain": "GET", "writer": "POST", "odd": "POST", "upper": "GET"}
	for name, method := range expectedMethods {
		node := n8nTestNode(t, output.Workflow, name)
		expectedParameters := map[string]any{"method": method, "url": ""}
		if node.Type != catalog.Nodes["http_request"].Type || !reflect.DeepEqual(node.Parameters, expectedParameters) || len(node.Credentials) != 0 {
			t.Errorf("%s: expected an HTTP Request %s node without credentials, got %+v", name, method, node)
		}
	}
	hubNotes := n8nTestReportNode(t, output.Report, "hub").Notes
	if !reflect.DeepEqual(hubNotes, []string{"set the URL and authentication for hubspot/create_contact in n8n"}) {
		t.Errorf("unexpected hub notes %q", hubNotes)
	}
	expectedNeed := buildmodels.N8nCredentialNeed{Name: "forge google_sheets", Type: catalog.Connectors["google_sheets"].CredentialType, UsedBy: []string{"sheet_one", "sheet_two"}}
	foundNeed := 0
	for _, need := range output.Report.Credentials {
		if need.Name == expectedNeed.Name {
			foundNeed++
			if !reflect.DeepEqual(need, expectedNeed) {
				t.Errorf("expected %+v, got %+v", expectedNeed, need)
			}
		}
	}
	if foundNeed != 1 {
		t.Errorf("expected one forge google_sheets credential need, got %d", foundNeed)
	}
}

// T06 (R09, R11, R12, E13, E14, E29): an llm node is a chain plus a chat-model sub-node on one shared credential.
func TestN8nLLMNodeGetsChainAndModelSubNode(t *testing.T) {
	catalog := n8nTestCatalog(t)
	spec := n8nTestSpec([]designmodels.SpecNode{
		{ID: "draft", Kind: designmodels.NodeKindLLM, Model: "claude-sonnet-5-5", Prompt: "prompts/draft.md@3"},
		{ID: "plain", Kind: designmodels.NodeKindLLM},
	}, [][2]string{{"draft", "plain"}})

	output := n8nTestCompile(t, spec, nil)

	chain := n8nTestNode(t, output.Workflow, "draft")
	expectedChainParameters := map[string]any{"promptType": "define", "text": "Use the Forge prompt prompts/draft.md@3 here."}
	if chain.Type != catalog.Nodes["llm_chain"].Type || !reflect.DeepEqual(chain.Parameters, expectedChainParameters) {
		t.Errorf("unexpected chain node %+v", chain)
	}
	model := n8nTestNode(t, output.Workflow, "draft model")
	if model.Type != catalog.Nodes["anthropic_chat_model"].Type || !reflect.DeepEqual(model.Parameters, map[string]any{"model": "claude-sonnet-5-5"}) {
		t.Errorf("unexpected model node %+v", model)
	}
	if reference := model.Credentials["anthropicApi"]; reference.ID != nil || reference.Name != "forge anthropic" {
		t.Errorf("expected credential forge anthropic, got %+v", model.Credentials)
	}
	expectedConnection := buildmodels.N8nConnection{Node: "draft", Type: buildmodels.N8nConnectionLanguageModel, Index: 0}
	if got := output.Workflow.Connections["draft model"][buildmodels.N8nConnectionLanguageModel]; len(got) != 1 || !reflect.DeepEqual(got[0], []buildmodels.N8nConnection{expectedConnection}) {
		t.Errorf("expected the model to connect to the chain, got %v", got)
	}
	entry := n8nTestReportNode(t, output.Report, "draft")
	if entry.Status != buildmodels.N8nNodeStatusNeedsSetup || !reflect.DeepEqual(entry.Notes, []string{"paste the prompt text of prompts/draft.md@3 into the node"}) {
		t.Errorf("unexpected report entry %+v", entry)
	}
	plainModel := n8nTestNode(t, output.Workflow, "plain model")
	if len(plainModel.Parameters) != 0 || plainModel.Parameters == nil {
		t.Errorf("E13: expected {} model parameters, got %v", plainModel.Parameters)
	}
	plainNotes := strings.Join(n8nTestReportNode(t, output.Report, "plain").Notes, "|")
	if !strings.Contains(plainNotes, "choose a model in the model node") {
		t.Errorf("E13: expected the choose-a-model note, got %q", plainNotes)
	}
	if n8nTestNode(t, output.Workflow, "plain").Parameters["text"] == nil {
		t.Error("E29: a chain without a prompt still gets a text parameter")
	}
	expectedNeed := buildmodels.N8nCredentialNeed{Name: "forge anthropic", Type: "anthropicApi", UsedBy: []string{"draft model", "plain model"}}
	if !reflect.DeepEqual(output.Report.Credentials, []buildmodels.N8nCredentialNeed{expectedNeed}) {
		t.Errorf("E14: expected one shared anthropic need %+v, got %+v", expectedNeed, output.Report.Credentials)
	}
}

// T07 (R16, R17, E10, E26): the Code stub throws, holds the rules as a JSON array and keeps hostile text inert.
func TestN8nCodeStubEmbedsRulesAsJSONAndThrows(t *testing.T) {
	hostileRules := []string{"a \"quote\"\n*/ </script>", "café   ✓", "plain"}
	spec := n8nTestSpec([]designmodels.SpecNode{
		{ID: "guard", Kind: designmodels.NodeKindCheck, Rules: hostileRules, OnFail: "route(approve)"},
		{ID: "shape", Kind: designmodels.NodeKindTransform},
		{ID: "empty", Kind: designmodels.NodeKindCheck},
	}, nil)

	output := n8nTestCompile(t, spec, nil)

	rulesJSON, err := json.Marshal(hostileRules)
	if err != nil {
		t.Fatalf("could not encode the rules: %v", err)
	}
	expectedStub := "// Forge: write the check logic of node \"guard\" here (see spec.yaml).\n" +
		"const forgeRules = " + string(rulesJSON) + ";\n" +
		"throw new Error(\"Forge: node guard is not implemented in n8n yet\");"
	guard := n8nTestNode(t, output.Workflow, "guard")
	if guard.Parameters["jsCode"] != expectedStub {
		t.Errorf("expected stub:\n%s\ngot:\n%v", expectedStub, guard.Parameters["jsCode"])
	}
	if strings.Contains(output.WorkflowText, "</script>") {
		t.Error("expected no raw </script> in workflow.json")
	}
	guardEntry := n8nTestReportNode(t, output.Report, "guard")
	expectedNotes := []string{"write the check logic in the Code node; it throws until you do", "on failure the spec says: route(approve)"}
	if guardEntry.Status != buildmodels.N8nNodeStatusNeedsSetup || !reflect.DeepEqual(guardEntry.Notes, expectedNotes) {
		t.Errorf("unexpected guard entry %+v", guardEntry)
	}
	shapeCode := n8nTestNode(t, output.Workflow, "shape").Parameters["jsCode"].(string)
	if !strings.Contains(shapeCode, `write the transform logic of node "shape" here`) || !strings.Contains(shapeCode, "const forgeRules = [];") {
		t.Errorf("unexpected transform stub:\n%s", shapeCode)
	}
	if !strings.Contains(n8nTestNode(t, output.Workflow, "empty").Parameters["jsCode"].(string), "const forgeRules = [];") {
		t.Error("E26: expected [] for a check without rules")
	}
}

// T08 (R18, R09, E11, E12, E14, E27, E28): wait durations, human gates and the store node.
func TestN8nWaitAndHumanNodes(t *testing.T) {
	catalog := n8nTestCatalog(t)
	waitCases := []struct {
		timeout        string
		expectedAmount float64
		expectedUnit   string
	}{
		{"90m", 90, "minutes"}, {"2h", 2, "hours"}, {"36h", 36, "hours"}, {"45s", 45, "seconds"}, {"1h30m", 90, "minutes"},
		{"48h", 2, "days"}, {"1.5h", 90, "minutes"}, {"24h", 1, "days"},
	}
	for _, testCase := range waitCases {
		t.Run("wait "+testCase.timeout, func(t *testing.T) {
			output := n8nTestCompile(t, n8nTestSpec([]designmodels.SpecNode{{ID: "pause", Kind: designmodels.NodeKindWait, Timeout: testCase.timeout}}, nil), nil)

			node := n8nTestNode(t, output.Workflow, "pause")
			expectedParameters := map[string]any{"amount": testCase.expectedAmount, "unit": testCase.expectedUnit}
			if node.Type != catalog.Nodes["wait"].Type || !reflect.DeepEqual(node.Parameters, expectedParameters) {
				t.Errorf("expected %v, got %v", expectedParameters, node.Parameters)
			}
			if n8nTestReportNode(t, output.Report, "pause").Status != buildmodels.N8nNodeStatusMapped {
				t.Error("expected status mapped")
			}
		})
	}
	for _, timeout := range []string{"", "0s", "-5m", "500ms", "abc", "30d"} {
		t.Run("wait needs setup "+timeout, func(t *testing.T) {
			output := n8nTestCompile(t, n8nTestSpec([]designmodels.SpecNode{{ID: "pause", Kind: designmodels.NodeKindWait, Timeout: timeout}}, nil), nil)

			entry := n8nTestReportNode(t, output.Report, "pause")
			if len(n8nTestNode(t, output.Workflow, "pause").Parameters) != 0 || entry.Status != buildmodels.N8nNodeStatusNeedsSetup ||
				!reflect.DeepEqual(entry.Notes, []string{"set how long to wait in n8n"}) {
				t.Errorf("expected {} parameters, needs_setup and the wait note, got %+v", entry)
			}
		})
	}
	t.Run("human with channel and timeout", func(t *testing.T) {
		human := &designmodels.HumanGate{Channel: "slack", Timeout: "4h"}
		output := n8nTestCompile(t, n8nTestSpec([]designmodels.SpecNode{{ID: "approve", Kind: designmodels.NodeKindHuman, Human: human}}, nil), nil)

		node := n8nTestNode(t, output.Workflow, "approve")
		entry := n8nTestReportNode(t, output.Report, "approve")
		if node.Type != catalog.Nodes["wait"].Type || !reflect.DeepEqual(node.Parameters, map[string]any{"resume": "webhook"}) {
			t.Errorf("unexpected human node %+v", node)
		}
		if entry.Status != buildmodels.N8nNodeStatusNeedsSetup || !reflect.DeepEqual(entry.Notes, []string{"approval: send the resume URL to slack; the spec allows 4h"}) {
			t.Errorf("unexpected human entry %+v", entry)
		}
	})
	t.Run("human without a human block", func(t *testing.T) {
		output := n8nTestCompile(t, n8nTestSpec([]designmodels.SpecNode{{ID: "approve", Kind: designmodels.NodeKindHuman}}, nil), nil)

		notes := n8nTestReportNode(t, output.Report, "approve").Notes
		if !reflect.DeepEqual(notes, []string{"approval: send the resume URL to the approver; the spec allows no limit"}) {
			t.Errorf("unexpected notes %q", notes)
		}
	})
	t.Run("store", func(t *testing.T) {
		output := n8nTestCompile(t, n8nTestSpec([]designmodels.SpecNode{{ID: "remember", Kind: designmodels.NodeKindStore}}, nil), nil)

		node := n8nTestNode(t, output.Workflow, "remember")
		entry := n8nTestReportNode(t, output.Report, "remember")
		if node.Type != catalog.Nodes["data_table"].Type || len(node.Parameters) != 0 || node.Parameters == nil {
			t.Errorf("unexpected store node %+v", node)
		}
		if entry.Status != buildmodels.N8nNodeStatusNeedsSetup || !reflect.DeepEqual(entry.Notes, []string{"choose the data table and the operation in n8n"}) {
			t.Errorf("unexpected store entry %+v", entry)
		}
	})
}

// T09 (R16, E22, E30, E31): node notes, spec-level notes in order, and no secret name in any workflow file.
func TestN8nReportCarriesNotCarriedGuaranteesAndSecrets(t *testing.T) {
	node := n8nTestAction("publish", "mcp:x/create_post")
	node.IdempotencyKey = "sha256(row_id)"
	node.Retry = &designmodels.RetryPolicy{On: []string{"429"}, Max: 3}
	node.RateLimit = "research://claims/C7"
	node.DataEgress = []string{"api.x.com", "a&b.example"}
	quiet := n8nTestAction("quiet", "mcp:x/read")
	quiet.IdempotencyKey = "   "
	spec := n8nTestSpec([]designmodels.SpecNode{node, quiet}, nil)
	spec.Secrets = []string{"X_API_TOKEN", "GOOGLE_SHEETS_TOKEN", "X_API_TOKEN"}

	output := n8nTestCompile(t, spec, nil)

	expectedGuaranteeNotes := []string{
		"idempotency key not enforced: n8n does not de-duplicate, so a retried execution can repeat this write",
		"retry policy carried over: retryOnFail and maxTries are set on the node",
		"rate limit research://claims/C7 not enforced by n8n",
		"data egress list not enforced by n8n: api.x.com, a&b.example",
	}
	entryNotes := n8nTestReportNode(t, output.Report, "publish").Notes
	if len(entryNotes) < 5 || !reflect.DeepEqual(entryNotes[len(entryNotes)-4:], expectedGuaranteeNotes) {
		t.Errorf("expected the four guarantee notes last, got %q", entryNotes)
	}
	n8nNotes := n8nTestNode(t, output.Workflow, "publish").Notes
	if n8nNotes != strings.Join(entryNotes, "\n") {
		t.Errorf("expected the n8n notes to be the entry notes joined by newline, got %q", n8nNotes)
	}
	for _, note := range n8nTestReportNode(t, output.Report, "quiet").Notes {
		if strings.Contains(note, "idempotency") {
			t.Errorf("a blank idempotency key must add no note, got %q", note)
		}
	}
	expectedSpecNotes := []string{
		"Forge builds this n8n workflow directly; forge simulate checks its import and test copy in the pinned n8n container; Node L1-L4 verification does not run on n8n",
		"secret X_API_TOKEN: create an n8n credential for it; Forge writes no secret values",
		"secret GOOGLE_SHEETS_TOKEN: create an n8n credential for it; Forge writes no secret values",
		"no time zone in the spec or intent; n8n will use its instance time zone",
	}
	spec.Trigger.Timezone = ""
	output = n8nTestCompile(t, spec, nil)
	if !reflect.DeepEqual(output.Report.Notes, expectedSpecNotes) {
		t.Errorf("expected spec notes %q, got %q", expectedSpecNotes, output.Report.Notes)
	}
	for _, text := range []string{output.WorkflowText, n8nTestRead(t, output.Store, n8n.N8nMockWorkflowPath)} {
		if strings.Contains(text, "X_API_TOKEN") || strings.Contains(text, "GOOGLE_SHEETS_TOKEN") {
			t.Error("a secret name appears in a workflow file")
		}
	}
}

// T10 (R12, R13, E17, E35, E36): edges by name in spec order, no duplicates, longest-path depth, sub-node offset.
func TestN8nConnectionsAndPositionsFollowTheGraph(t *testing.T) {
	spec := n8nTestSpec([]designmodels.SpecNode{
		n8nTestAction("a", "mcp:x/p"), {ID: "b", Kind: designmodels.NodeKindLLM, Prompt: "p"}, n8nTestAction("c", "mcp:x/p"), n8nTestAction("d", "mcp:x/p"),
	}, [][2]string{{"a", "b"}, {"a", "c"}, {"b", "d"}, {"c", "d"}, {"a", "b"}})

	output := n8nTestCompile(t, spec, nil)

	expectedPositions := map[string][2]int{
		"Trigger": {250, 300}, "a": {500, 300}, "b": {750, 300}, "b model": {750, 450}, "c": {750, 600}, "d": {1000, 300},
	}
	for name, position := range expectedPositions {
		if got := n8nTestNode(t, output.Workflow, name).Position; got != position {
			t.Errorf("%s: expected position %v, got %v", name, position, got)
		}
	}
	if !reflect.DeepEqual(n8nTestMainTargetNames(output.Workflow, "Trigger"), []string{"a"}) ||
		!reflect.DeepEqual(n8nTestMainTargetNames(output.Workflow, "a"), []string{"b", "c"}) ||
		!reflect.DeepEqual(n8nTestMainTargetNames(output.Workflow, "b"), []string{"d"}) ||
		!reflect.DeepEqual(n8nTestMainTargetNames(output.Workflow, "c"), []string{"d"}) {
		t.Errorf("unexpected connections %+v", output.Workflow.Connections)
	}
	if _, hasOutputs := output.Workflow.Connections["d"]; hasOutputs {
		t.Error("expected no connection entry for a node without outputs")
	}
}

// n8nTestMainTargetNames lists the nodes that the named node connects to on its main output.
func n8nTestMainTargetNames(workflow buildmodels.N8nWorkflow, name string) []string {
	names := []string{}
	for _, connection := range workflow.Connections[name]["main"][0] {
		names = append(names, connection.Node)
	}
	return names
}

// T10 (R13): depth is the longest path from the trigger, not the shortest.
func TestN8nDepthIsTheLongestPathFromTheTrigger(t *testing.T) {
	spec := n8nTestSpec([]designmodels.SpecNode{
		n8nTestAction("a", "mcp:x/p"), n8nTestAction("b", "mcp:x/p"), n8nTestAction("c", "mcp:x/p"),
	}, [][2]string{{"a", "b"}, {"b", "c"}, {"a", "c"}})

	output := n8nTestCompile(t, spec, nil)

	expectedPositions := map[string][2]int{"a": {500, 300}, "b": {750, 300}, "c": {1000, 300}}
	for name, position := range expectedPositions {
		if got := n8nTestNode(t, output.Workflow, name).Position; got != position {
			t.Errorf("%s: expected position %v, got %v", name, position, got)
		}
	}
}

// T10 (E17, E33): three actions with no edges are three roots; a spec with no nodes has {} connections.
func TestN8nRootsAndEmptySpecs(t *testing.T) {
	output := n8nTestCompile(t, n8nTestSpec([]designmodels.SpecNode{n8nTestAction("x1", "mcp:x/p"), n8nTestAction("x2", "mcp:x/p"), n8nTestAction("x3", "mcp:x/p")}, nil), nil)
	for index, name := range []string{"x1", "x2", "x3"} {
		if got := n8nTestNode(t, output.Workflow, name).Position; got != [2]int{500, 300 + 300*index} {
			t.Errorf("%s: unexpected position %v", name, got)
		}
		if got := output.Workflow.Connections["Trigger"]["main"][0][index].Node; got != name {
			t.Errorf("expected the trigger to connect to %s at %d, got %s", name, index, got)
		}
	}
	empty := n8nTestCompile(t, n8nTestSpec(nil, nil), nil)
	if len(empty.Workflow.Nodes) != 1 || empty.Workflow.Nodes[0].Name != "Trigger" {
		t.Errorf("expected only the Trigger node, got %v", n8nTestNodeNames(empty.Workflow))
	}
	if !strings.Contains(empty.WorkflowText, `"connections": {}`) {
		t.Errorf("expected \"connections\": {}, got:\n%s", empty.WorkflowText)
	}
	rawReport := n8nTestRead(t, empty.Store, n8n.N8nReportPath)
	for _, expected := range []string{`"credentials": []`, `"notes": [`} {
		if !strings.Contains(rawReport, expected) {
			t.Errorf("expected %s in the report, got:\n%s", expected, rawReport)
		}
	}
	if len(empty.Report.Nodes) != 1 || empty.Report.Nodes[0].NodeID != "Trigger" || empty.Report.Nodes[0].Notes == nil {
		t.Errorf("unexpected report nodes %+v", empty.Report.Nodes)
	}
}

// T11 (R14): ids are UUID-shaped SHA-256 hashes: stable, and different for different names.
func TestN8nNodeIDsAreStableUUIDShapedHashes(t *testing.T) {
	spec := n8nTestSpec([]designmodels.SpecNode{n8nTestAction("a", "mcp:x/p"), n8nTestAction("b", "mcp:x/p")}, nil)

	first := n8nTestCompile(t, spec, nil)
	second := n8nTestCompile(t, spec, nil)

	seen := map[string]bool{}
	for _, node := range first.Workflow.Nodes {
		if !n8nTestUUIDPattern.MatchString(node.ID) {
			t.Errorf("%s: id %q has the wrong shape", node.Name, node.ID)
		}
		if node.ID != n8nTestExpectedID("forge-n8n:n8n-small:"+node.Name) {
			t.Errorf("%s: id %q is not the SHA-256 form of R14", node.Name, node.ID)
		}
		if seen[node.ID] {
			t.Errorf("%s: duplicate id %q", node.Name, node.ID)
		}
		seen[node.ID] = true
		if n8nTestNode(t, second.Workflow, node.Name).ID != node.ID {
			t.Errorf("%s: id changed between compiles", node.Name)
		}
	}
}

// n8nTestRowSchema is the schema the pinned-data test attaches to node "fetch".
func n8nTestRowSchema() designmodels.JSONSchemaSubset {
	text := designmodels.JSONSchemaSubset{Type: "string"}
	return designmodels.JSONSchemaSubset{Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{
		"when": {Type: "string", Format: "date-time"}, "day": {Type: "string", Format: "date"}, "link": {Type: "string", Format: "uri"},
		"mail": {Type: "string", Format: "email"}, "other": {Type: "string", Format: "weird"}, "plain": text,
		"status": {Type: "string", Enum: []string{"queued", "posted"}}, "empty_enum": {Type: "string", Enum: []string{}, Format: "date"},
		"count": {Type: "integer"}, "price": {Type: "number"}, "flag": {Type: "boolean"}, "nothing": {Type: "null"},
		"list": {Type: "array", Items: &text}, "bare_list": {Type: "array"}, "inner": {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{"id": text}},
		"bare_object": {Type: "object"}, "mystery": {Type: "mystery"}, "untyped": {},
	}}
}

// n8nTestDeepSchema returns an object whose "deep" property is an array nested ten levels.
func n8nTestDeepSchema() designmodels.JSONSchemaSubset {
	current := designmodels.JSONSchemaSubset{Type: "string"}
	for level := 0; level < 10; level++ {
		inner := current
		current = designmodels.JSONSchemaSubset{Type: "array", Items: &inner}
	}
	return designmodels.JSONSchemaSubset{Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{"deep": current}}
}

// T12 (R15, E15, E16, E37, E38): the mock file pins sample data for every step except triggers and sub-nodes.
func TestN8nMockWorkflowPinsSampleDataForEveryStep(t *testing.T) {
	fetch := n8nTestAction("fetch", "mcp:x/p")
	fetch.Out.Schema = "Row"
	counted := n8nTestAction("counted", "mcp:x/p")
	counted.Out.Schema = "Count"
	unknown := n8nTestAction("unknown", "mcp:x/p")
	unknown.Out.Schema = "Nope"
	deep := n8nTestAction("deep", "mcp:x/p")
	deep.Out.Schema = "Deep"
	spec := n8nTestSpec([]designmodels.SpecNode{
		fetch, counted, unknown, deep, n8nTestAction("noschema", "mcp:x/p"), {ID: "write", Kind: designmodels.NodeKindLLM, Prompt: "p"},
		{ID: "pause", Kind: designmodels.NodeKindWait, Timeout: "1h"}, {ID: "approve", Kind: designmodels.NodeKindHuman}, {ID: "remember", Kind: designmodels.NodeKindStore},
	}, nil)
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{
		"Row": n8nTestRowSchema(), "Count": {Type: "integer"}, "Deep": n8nTestDeepSchema(),
	}

	output := n8nTestCompile(t, spec, nil)

	if strings.Contains(output.WorkflowText, "pinData") || output.Workflow.PinData != nil {
		t.Error("workflow.json must have no pinData")
	}
	pinned := func(name string) map[string]any {
		items := output.Mock.PinData[name]
		if len(items) != 1 {
			t.Fatalf("expected one pinned item for %s, got %v", name, items)
		}
		return items[0].JSON
	}
	expectedRow := n8nTestJSONObject(t, `{"when":"2027-01-01T09:00:00Z","day":"2027-01-01","link":"https://example.com","mail":"person@example.com",
		"other":"sample text","plain":"sample text","status":"queued","empty_enum":"2027-01-01","count":1,"price":1.5,"flag":true,"nothing":null,
		"list":["sample text"],"bare_list":[],"inner":{"id":"sample text"},"bare_object":{},"mystery":null,"untyped":null}`)
	if got := pinned("fetch"); !reflect.DeepEqual(got, expectedRow) {
		t.Errorf("expected row sample:\n%v\ngot:\n%v", expectedRow, got)
	}
	if got := pinned("counted"); !reflect.DeepEqual(got, map[string]any{"value": float64(1)}) {
		t.Errorf("expected a value wrapper for a non-object schema, got %v", got)
	}
	for _, name := range []string{"unknown", "noschema", "write", "pause", "approve", "remember"} {
		if got := pinned(name); len(got) != 0 {
			t.Errorf("%s: expected {} pinned item, got %v", name, got)
		}
	}
	deepText, err := json.Marshal(pinned("deep")["deep"])
	if err != nil || string(deepText) != "[[[[[[[[null]]]]]]]]" {
		t.Errorf("E16: expected eight arrays around null, got %s (%v)", deepText, err)
	}
	for _, name := range []string{"Trigger", "write model"} {
		if _, isPinned := output.Mock.PinData[name]; isPinned {
			t.Errorf("%s must not be pinned", name)
		}
	}
	mockWithoutPins := output.Mock
	mockWithoutPins.PinData = nil
	if !reflect.DeepEqual(mockWithoutPins, output.Workflow) {
		t.Error("expected workflow.mock.json to equal workflow.json plus pinData")
	}
}

// T12 (E37): a schema that is not an object at the top becomes a value wrapper for arrays and strings too.
func TestN8nPinnedSampleWrapsTopLevelNonObjects(t *testing.T) {
	text := designmodels.JSONSchemaSubset{Type: "string", Enum: []string{"first", "second"}}
	spec := n8nTestSpec([]designmodels.SpecNode{n8nTestAction("fetch", "mcp:x/p")}, nil)
	spec.Nodes[0].Out.Schema = "Names"
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{"Names": {Type: "array", Items: &text}}

	output := n8nTestCompile(t, spec, nil)

	expected := map[string]any{"value": []any{"first"}}
	if got := output.Mock.PinData["fetch"][0].JSON; !reflect.DeepEqual(got, expected) {
		t.Errorf("expected %v, got %v", expected, got)
	}
}
