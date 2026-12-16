package adopt_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	adopt "harness_cli/internal/services/adopt"

	"harness_cli/internal/apperrors/adopterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/adoptmodels"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
)

// adoptTestSecretPattern is the fake secret shape of every adopt test.
var adoptTestSecretPattern = regexp.MustCompile(`sk-test-[A-Za-z0-9]+`)

// adoptTestRedact is the redact function the importer tests pass in: it hides sk-test- tokens.
func adoptTestRedact(text string) string {
	return adoptTestSecretPattern.ReplaceAllString(text, sharedmodels.SecretRedactionMarker)
}

// adoptTestCatalog decodes the embedded n8n catalog through the new parser.
func adoptTestCatalog(t *testing.T) buildmodels.N8nNodeTypeCatalog {
	t.Helper()

	catalog, err := adopt.ParseN8nNodeTypeCatalog(assets.N8nNodeTypesJSON)
	if err != nil {
		t.Fatalf("the embedded catalog must parse, got %v", err)
	}
	return catalog
}

// adoptTestFixture reads one file of testdata/adopt.
func adoptTestFixture(t *testing.T, fileName string) []byte {
	t.Helper()

	data, err := os.ReadFile("testdata/adopt/" + fileName)
	if err != nil {
		t.Fatalf("could not read the fixture %s: %v", fileName, err)
	}
	return data
}

// adoptTestNode builds one n8n node as a JSON object.
func adoptTestNode(name string, nodeType string, parameters map[string]any) map[string]any {
	if parameters == nil {
		parameters = map[string]any{}
	}
	return map[string]any{"name": name, "type": nodeType, "typeVersion": 1, "position": []int{0, 0}, "parameters": parameters}
}

// adoptTestMain builds the connections entry of one source node: output 0 holds the targets.
func adoptTestMain(targets ...string) map[string]any {
	connections := []map[string]any{}
	for _, target := range targets {
		connections = append(connections, map[string]any{"node": target, "type": "main", "index": 0})
	}
	return map[string]any{"main": []any{connections}}
}

// adoptTestExport builds the bytes of an n8n export.
func adoptTestExport(t *testing.T, nodes []map[string]any, connections map[string]any) []byte {
	t.Helper()

	return adoptTestExportWithSettings(t, nodes, connections, map[string]any{})
}

// adoptTestExportWithSettings builds the bytes of an n8n export with settings.
func adoptTestExportWithSettings(t *testing.T, nodes []map[string]any, connections map[string]any, settings map[string]any) []byte {
	t.Helper()

	if connections == nil {
		connections = map[string]any{}
	}
	document := map[string]any{"name": "Test flow", "nodes": nodes, "connections": connections, "settings": settings}
	data, err := json.Marshal(document)
	if err != nil {
		t.Fatalf("could not build the export: %v", err)
	}
	return data
}

// adoptTestImport imports bytes and fails the test on an error.
func adoptTestImport(t *testing.T, data []byte) adoptmodels.AdoptedWorkflow {
	t.Helper()

	workflow, err := adopt.ImportN8nWorkflow(data, "test-flow", adoptTestCatalog(t), adoptTestRedact)
	if err != nil {
		t.Fatalf("expected the export to import, got %v", err)
	}
	return workflow
}

// adoptTestImportError imports bytes and returns the error (the test fails when there is none).
func adoptTestImportError(t *testing.T, data []byte) error {
	t.Helper()

	_, err := adopt.ImportN8nWorkflow(data, "test-flow", adoptTestCatalog(t), adoptTestRedact)
	if err == nil {
		t.Fatalf("expected the import to fail")
	}
	return err
}

// adoptTestFindNode returns the spec node with an id.
func adoptTestFindNode(t *testing.T, workflow adoptmodels.AdoptedWorkflow, nodeID string) designmodels.SpecNode {
	t.Helper()

	for _, node := range workflow.Spec.Nodes {
		if node.ID == nodeID {
			return node
		}
	}
	t.Fatalf("expected a node %q, the spec has %v", nodeID, adoptTestNodeIDs(workflow))
	return designmodels.SpecNode{}
}

// adoptTestNodeIDs lists the node ids of a workflow in order.
func adoptTestNodeIDs(workflow adoptmodels.AdoptedWorkflow) []string {
	nodeIDs := []string{}
	for _, node := range workflow.Spec.Nodes {
		nodeIDs = append(nodeIDs, node.ID)
	}
	return nodeIDs
}

// adoptTestHasAssumption says whether an assumed entry with the slot exists; a blank value matches any value.
func adoptTestHasAssumption(assumptions []intakemodels.Assumption, slot string, value string) bool {
	for _, assumption := range assumptions {
		if assumption.Slot == slot && assumption.Assumed && (value == "" || assumption.Value == value) {
			return true
		}
	}
	return false
}

// adoptTestFindingsText joins every finding's part and reason into one searchable text.
func adoptTestFindingsText(findings []adoptmodels.AdoptFinding) string {
	lines := []string{}
	for _, finding := range findings {
		lines = append(lines, finding.Part+" "+finding.Reason)
	}
	return strings.Join(lines, "\n")
}

// adoptTestSpecText is everything a workflow would write to disk, as one JSON text.
func adoptTestSpecText(t *testing.T, workflow adoptmodels.AdoptedWorkflow) string {
	t.Helper()

	data, err := json.Marshal(map[string]any{"spec": workflow.Spec, "prompts": workflow.Prompts, "assumptions": workflow.Assumptions})
	if err != nil {
		t.Fatalf("could not marshal the workflow: %v", err)
	}
	return string(data)
}

// adoptTestEveryOutputText is the spec, prompts, assumptions and findings as one text.
func adoptTestEveryOutputText(t *testing.T, workflow adoptmodels.AdoptedWorkflow) string {
	t.Helper()

	return adoptTestSpecText(t, workflow) + "\n" + adoptTestFindingsText(workflow.NotImported)
}

// adoptTestSourceInvalid asserts the error is ErrAdoptSourceInvalid with a reason and exit code 2.
func adoptTestSourceInvalid(t *testing.T, err error) {
	t.Helper()

	var invalidError *adopterrors.ErrAdoptSourceInvalid
	if !errors.As(err, &invalidError) {
		t.Fatalf("expected ErrAdoptSourceInvalid, got %T: %v", err, err)
	}
	if strings.TrimSpace(invalidError.Reason) == "" {
		t.Errorf("expected a reason, got a blank one")
	}
	if invalidError.ExitCode() != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code 2, got %d", invalidError.ExitCode())
	}
}

// T03 (R07, E09, E10): node names become unique snake case ids.
func TestAdoptNodeIDMakesUniqueSnakeIDs(t *testing.T) {
	longName := strings.Repeat("a", 80)
	tests := []struct {
		name string
		want string
	}{
		{"Send reply", "send_reply"},
		{"2nd step 🚀", "n_2nd_step"},
		{"", "node"},
		{"   ", "node"},
		{"  Fetch -- the DATA!  ", "fetch_the_data"},
		{longName, strings.Repeat("a", 64)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := adopt.AdoptNodeID(test.name, map[string]bool{})
			if got != test.want {
				t.Errorf("AdoptNodeID(%q) = %q, want %q", test.name, got, test.want)
			}
		})
	}

	used := map[string]bool{}
	first := adopt.AdoptNodeID("Send reply", used)
	used[first] = true
	second := adopt.AdoptNodeID("send-reply", used)
	used[second] = true
	third := adopt.AdoptNodeID("SEND REPLY", used)
	if first != "send_reply" || second != "send_reply_2" || third != "send_reply_3" {
		t.Errorf("expected send_reply, send_reply_2, send_reply_3, got %q, %q, %q", first, second, third)
	}
}

// T38 (E23, new row): two long names that collide after the cut stay unique and at most 64 characters.
func TestAdoptNodeIDKeepsCollidingLongNamesUniqueAndShort(t *testing.T) {
	used := map[string]bool{}
	longName := strings.Repeat("b", 80)

	first := adopt.AdoptNodeID(longName, used)
	used[first] = true
	second := adopt.AdoptNodeID(longName, used)
	used[second] = true

	if first == second {
		t.Fatalf("expected two different ids, got %q twice", first)
	}
	if len(first) > 64 || len(second) > 64 {
		t.Errorf("expected ids of at most 64 characters, got %d and %d", len(first), len(second))
	}
	if !regexp.MustCompile(`^[a-z][a-z0-9_]*$`).MatchString(second) {
		t.Errorf("expected a valid spec node id, got %q", second)
	}
}

// T28 (E04, E05, new row): a workflow or file name becomes a valid spec id.
func TestAdoptSpecIDMakesValidIDs(t *testing.T) {
	validID := regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	exactTests := []struct {
		name string
		want string
	}{
		{"Lead reply", "lead-reply"},
		{"my flow", "my-flow"},
		{"", "adopted-workflow"},
		{"   ", "adopted-workflow"},
		{"🚀🚀", "adopted-workflow"},
		{"2nd step", "2nd-step"},
	}
	for _, test := range exactTests {
		if got := adopt.AdoptSpecID(test.name); got != test.want {
			t.Errorf("AdoptSpecID(%q) = %q, want %q", test.name, got, test.want)
		}
	}

	shapeTests := []string{"Café Bot", "名前 のみ", strings.Repeat("long name ", 20), "---", "-Leading dash"}
	for _, name := range shapeTests {
		got := adopt.AdoptSpecID(name)
		if !validID.MatchString(got) || len(got) > 60 {
			t.Errorf("AdoptSpecID(%q) = %q, want a valid id of at most 60 characters", name, got)
		}
	}
}

// T04 (R06, E08): files that are not usable n8n exports give ErrAdoptSourceInvalid.
func TestImportN8nWorkflowRejectsInvalidExports(t *testing.T) {
	manyNodes := []string{}
	for index := 0; index < 201; index++ {
		manyNodes = append(manyNodes, fmt.Sprintf(`{"name":"n%d","type":"n8n-nodes-base.noOp","parameters":{}}`, index))
	}
	oneNode := `{"name":"a","type":"n8n-nodes-base.noOp","parameters":{}}`
	tests := []struct {
		name string
		text string
	}{
		{"json array", `[]`},
		{"not json", `this is not json`},
		{"empty file", ``},
		{"byte order mark", "\xef\xbb\xbf" + `{"nodes":[` + oneNode + `]}`},
		{"two objects", `{"nodes":[` + oneNode + `]} {"nodes":[]}`},
		{"no nodes key", `{"name":"x"}`},
		{"nodes is an object", `{"nodes":{}}`},
		{"zero nodes", `{"nodes":[]}`},
		{"201 nodes", `{"nodes":[` + strings.Join(manyNodes, ",") + `]}`},
		{"connections is an array", `{"nodes":[` + oneNode + `],"connections":[]}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := adoptTestImportError(t, []byte(test.text))

			adoptTestSourceInvalid(t, err)
		})
	}
}

// T40 (E25, new row): the 200-node limit counts the nodes of the file, so 200 nodes without a trigger still import.
func TestImportN8nWorkflowAcceptsExactly200Nodes(t *testing.T) {
	nodes := []map[string]any{}
	for index := 0; index < 200; index++ {
		nodes = append(nodes, adoptTestNode(fmt.Sprintf("Step %d", index), "n8n-nodes-base.noOp", nil))
	}

	workflow := adoptTestImport(t, adoptTestExport(t, nodes, nil))

	if len(workflow.Spec.Nodes) != 201 {
		t.Errorf("expected 200 nodes plus the added manual trigger, got %d", len(workflow.Spec.Nodes))
	}
}

// T37 (E22, new row): a node without a name or type, or a nodes entry that is no object, never panics.
func TestImportN8nWorkflowSurvivesBrokenNodeEntries(t *testing.T) {
	texts := []string{
		`{"nodes":[{"type":"n8n-nodes-base.noOp","parameters":{}}]}`,
		`{"nodes":[{"name":"No type","parameters":{}}]}`,
		`{"nodes":[{"name":"","type":"","parameters":null}]}`,
		`{"nodes":["just text"]}`,
		`{"nodes":[null]}`,
		`{"nodes":[{"name":"Good","type":"n8n-nodes-base.noOp","parameters":"not an object"}]}`,
	}
	for _, text := range texts {
		workflow, err := adopt.ImportN8nWorkflow([]byte(text), "test-flow", adoptTestCatalog(t), adoptTestRedact)
		if err != nil {
			adoptTestSourceInvalid(t, err)
			continue
		}
		for _, node := range workflow.Spec.Nodes {
			if strings.TrimSpace(node.ID) == "" {
				t.Errorf("%s: expected every node to have an id", text)
			}
		}
	}
}

// T05 (R07, R10, R13): the lead reply fixture maps to the golden spec, prompt and assumptions.
func TestImportN8nWorkflowMapsLeadReplyFixture(t *testing.T) {
	workflow := adoptTestImport(t, adoptTestFixture(t, "lead_reply.n8n.json"))

	if workflow.SourceName != "Lead reply" || workflow.Timezone != "Europe/Berlin" {
		t.Errorf("expected source name and time zone from the file, got %q and %q", workflow.SourceName, workflow.Timezone)
	}
	if workflow.Spec.ID != "test-flow" {
		t.Errorf("expected the given spec id, got %q", workflow.Spec.ID)
	}
	if workflow.Spec.Trigger.Type != designmodels.SpecTriggerSchedule || workflow.Spec.Trigger.Cron != "0 9 * * 1-5" {
		t.Errorf("expected schedule with cron 0 9 * * 1-5, got %+v", workflow.Spec.Trigger)
	}
	wantIDs := []string{"every_morning", "fetch_emails", "draft_reply", "format", "send_reply"}
	if !reflect.DeepEqual(adoptTestNodeIDs(workflow), wantIDs) {
		t.Fatalf("expected node ids %v, got %v", wantIDs, adoptTestNodeIDs(workflow))
	}
	wantEdges := [][2]string{
		{"every_morning", "fetch_emails"}, {"fetch_emails", "draft_reply"}, {"draft_reply", "format"}, {"format", "send_reply"},
	}
	if !reflect.DeepEqual(workflow.Spec.Edges, wantEdges) {
		t.Errorf("expected edges %v, got %v", wantEdges, workflow.Spec.Edges)
	}

	fetchNode := adoptTestFindNode(t, workflow, "fetch_emails")
	if fetchNode.Kind != designmodels.NodeKindAction || fetchNode.Uses != "mcp:gmail/get_all" || fetchNode.Effects != designmodels.NodeEffectRead {
		t.Errorf("unexpected fetch_emails node %+v", fetchNode)
	}
	sendNode := adoptTestFindNode(t, workflow, "send_reply")
	if sendNode.Uses != "mcp:gmail/send" || sendNode.Effects != designmodels.NodeEffectExternalWrite {
		t.Errorf("unexpected send_reply node %+v", sendNode)
	}
	draftNode := adoptTestFindNode(t, workflow, "draft_reply")
	if draftNode.Kind != designmodels.NodeKindLLM || draftNode.Model != "claude-sonnet-4-5" ||
		draftNode.Prompt != "prompts/draft_reply.md" || draftNode.Out.Schema != "DraftReplyOutput" {
		t.Errorf("unexpected draft_reply node %+v", draftNode)
	}
	wantSchemas := map[string]designmodels.JSONSchemaSubset{"DraftReplyOutput": {
		Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{"text": {Type: "string"}},
	}}
	if !reflect.DeepEqual(workflow.Spec.Schemas, wantSchemas) {
		t.Errorf("expected an object schema the build accepts, got %+v", workflow.Spec.Schemas)
	}
	if adoptTestFindNode(t, workflow, "format").Kind != designmodels.NodeKindTransform {
		t.Errorf("expected the code node to become a transform")
	}

	wantPrompts := []adoptmodels.AdoptPrompt{{NodeID: "draft_reply", Path: "prompts/draft_reply.md", Text: "Reply politely to the email."}}
	if !reflect.DeepEqual(workflow.Prompts, wantPrompts) {
		t.Errorf("expected prompts %+v, got %+v", wantPrompts, workflow.Prompts)
	}
	for _, slot := range []string{"spec.nodes.send_reply.effects", "spec.nodes.draft_reply.out.schema", "spec.nodes.format.kind"} {
		if !adoptTestHasAssumption(workflow.Assumptions, slot, "") {
			t.Errorf("expected an assumed slot %s, got %+v", slot, workflow.Assumptions)
		}
	}
	if !adoptTestHasAssumption(workflow.Assumptions, "spec.nodes.send_reply.effects", "external_write") {
		t.Errorf("expected the assumed value external_write for send_reply")
	}
	if adoptTestHasAssumption(workflow.Assumptions, "spec.nodes.fetch_emails.effects", "") {
		t.Errorf("a read operation must not be assumed")
	}
	findingsText := adoptTestFindingsText(workflow.NotImported)
	if !strings.Contains(findingsText, `node "Format" (n8n-nodes-base.code)`) || !strings.Contains(findingsText, "the code body is not imported") {
		t.Errorf("expected the code finding, got %q", findingsText)
	}
}

// adoptNodeTableCase is one row of the reverse mapping table test (T06).
type adoptNodeTableCase struct {
	name        string
	nodeType    string
	parameters  map[string]any
	wantKind    string
	wantUses    string
	wantEffects string
	wantTimeout string
	wantChannel string
	wantEgress  []string
	wantSlots   []string // after "spec.nodes.subject."
	wantNoSlots []string
	wantFinding string
}

// T06 (R07, R10): one case per row of the §4.3 table, plus E17, E18, E19, E20, E26, E27, E28.
func TestImportN8nWorkflowMapsEachNodeTypeByTable(t *testing.T) {
	tests := []adoptNodeTableCase{
		{name: "gmail read", nodeType: "n8n-nodes-base.gmail", parameters: map[string]any{"operation": "getAll"},
			wantKind: "action", wantUses: "mcp:gmail/get_all", wantEffects: "read", wantNoSlots: []string{"effects", "uses"}},
		{name: "gmail without operation", nodeType: "n8n-nodes-base.gmail", parameters: nil,
			wantKind: "action", wantUses: "mcp:gmail/unknown", wantEffects: "external_write", wantSlots: []string{"uses", "effects"}},
		{name: "gmail send", nodeType: "n8n-nodes-base.gmail", parameters: map[string]any{"operation": "send"},
			wantKind: "action", wantUses: "mcp:gmail/send", wantEffects: "external_write", wantSlots: []string{"effects"}, wantNoSlots: []string{"uses"}},
		{name: "sheets lookup", nodeType: "n8n-nodes-base.googleSheets", parameters: map[string]any{"operation": "lookup"},
			wantKind: "action", wantUses: "mcp:google_sheets/lookup", wantEffects: "read"},
		{name: "slack post", nodeType: "n8n-nodes-base.slack", parameters: map[string]any{"operation": "post"},
			wantKind: "action", wantUses: "mcp:slack/post", wantEffects: "external_write", wantSlots: []string{"effects"}},
		{name: "twitter create", nodeType: "n8n-nodes-base.twitter", parameters: map[string]any{"operation": "create"},
			wantKind: "action", wantUses: "mcp:x/create", wantEffects: "external_write"},
		{name: "http post", nodeType: "n8n-nodes-base.httpRequest", parameters: map[string]any{"method": "POST", "url": "https://api.example.com/v1"},
			wantKind: "action", wantUses: "mcp:http/post", wantEffects: "external_write", wantEgress: []string{"api.example.com"}, wantSlots: []string{"effects"}, wantNoSlots: []string{"uses"}},
		{name: "http get", nodeType: "n8n-nodes-base.httpRequest", parameters: map[string]any{"method": "GET", "url": "https://api.example.com/v1"},
			wantKind: "action", wantUses: "mcp:http/get", wantEffects: "read", wantEgress: []string{"api.example.com"}, wantNoSlots: []string{"effects", "uses"}},
		{name: "http head", nodeType: "n8n-nodes-base.httpRequest", parameters: map[string]any{"method": "HEAD", "url": "https://api.example.com"},
			wantKind: "action", wantUses: "mcp:http/head", wantEffects: "read", wantEgress: []string{"api.example.com"}},
		{name: "http default method", nodeType: "n8n-nodes-base.httpRequest", parameters: map[string]any{"url": "https://api.example.com/v1"},
			wantKind: "action", wantUses: "mcp:http/get", wantEffects: "read", wantEgress: []string{"api.example.com"}, wantSlots: []string{"uses"}, wantNoSlots: []string{"effects"}},
		{name: "http url is an expression", nodeType: "n8n-nodes-base.httpRequest", parameters: map[string]any{"method": "GET", "url": "={{$json.url}}"},
			wantKind: "action", wantUses: "mcp:http/get", wantEffects: "read", wantEgress: nil, wantFinding: "expression"},
		{name: "code", nodeType: "n8n-nodes-base.code", parameters: map[string]any{"jsCode": "return items;"},
			wantKind: "transform", wantSlots: []string{"kind"}, wantFinding: "the code body is not imported"},
		{name: "wait for webhook", nodeType: "n8n-nodes-base.wait", parameters: map[string]any{"resume": "webhook"},
			wantKind: "human", wantChannel: "cli", wantSlots: []string{"human.channel"}},
		{name: "wait two days", nodeType: "n8n-nodes-base.wait", parameters: map[string]any{"amount": 2, "unit": "days"},
			wantKind: "wait", wantTimeout: "48h"},
		{name: "wait 30 seconds", nodeType: "n8n-nodes-base.wait", parameters: map[string]any{"amount": 30, "unit": "seconds"},
			wantKind: "wait", wantTimeout: "30s"},
		{name: "wait 5 minutes", nodeType: "n8n-nodes-base.wait", parameters: map[string]any{"amount": 5, "unit": "minutes"},
			wantKind: "wait", wantTimeout: "5m"},
		{name: "wait 3 hours", nodeType: "n8n-nodes-base.wait", parameters: map[string]any{"amount": 3, "unit": "hours"},
			wantKind: "wait", wantTimeout: "3h"},
		{name: "wait without amount", nodeType: "n8n-nodes-base.wait", parameters: nil,
			wantKind: "wait", wantTimeout: "", wantFinding: "set how long to wait"},
		{name: "data table", nodeType: "n8n-nodes-base.dataTable", parameters: nil,
			wantKind: "store", wantEffects: "write", wantSlots: []string{"effects"}},
		{name: "if", nodeType: "n8n-nodes-base.if", wantKind: "branch"},
		{name: "switch", nodeType: "n8n-nodes-base.switch", wantKind: "branch"},
		{name: "set", nodeType: "n8n-nodes-base.set", wantKind: "transform", wantNoSlots: []string{"kind"}},
		{name: "merge", nodeType: "n8n-nodes-base.merge", wantKind: "transform", wantNoSlots: []string{"kind"}},
		{name: "no op", nodeType: "n8n-nodes-base.noOp", wantKind: "transform", wantNoSlots: []string{"kind"}},
		{name: "filter", nodeType: "n8n-nodes-base.filter", wantKind: "transform", wantSlots: []string{"kind"}},
		{name: "split in batches", nodeType: "n8n-nodes-base.splitInBatches", wantKind: "map"},
		{name: "unknown type", nodeType: "n8n-nodes-base.airtable", parameters: nil,
			wantKind: "action", wantUses: "mcp:n8n/airtable", wantEffects: "external_write", wantSlots: []string{"uses", "effects"},
			wantFinding: "node type n8n-nodes-base.airtable is not known to Forge"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := adoptTestExport(t, []map[string]any{adoptTestNode("Subject", test.nodeType, test.parameters)}, nil)

			workflow := adoptTestImport(t, data)

			node := adoptTestFindNode(t, workflow, "subject")
			adoptTestCheckTableCase(t, workflow, node, test)
		})
	}
}

// adoptTestCheckTableCase compares one imported node with its table row.
func adoptTestCheckTableCase(t *testing.T, workflow adoptmodels.AdoptedWorkflow, node designmodels.SpecNode, test adoptNodeTableCase) {
	t.Helper()

	if node.Kind != test.wantKind || node.Uses != test.wantUses || node.Effects != test.wantEffects || node.Timeout != test.wantTimeout {
		t.Errorf("got kind=%q uses=%q effects=%q timeout=%q, want kind=%q uses=%q effects=%q timeout=%q",
			node.Kind, node.Uses, node.Effects, node.Timeout, test.wantKind, test.wantUses, test.wantEffects, test.wantTimeout)
	}
	if test.wantChannel != "" && (node.Human == nil || node.Human.Channel != test.wantChannel) {
		t.Errorf("expected human channel %q, got %+v", test.wantChannel, node.Human)
	}
	if !reflect.DeepEqual(node.DataEgress, test.wantEgress) {
		t.Errorf("expected data_egress %v, got %v", test.wantEgress, node.DataEgress)
	}
	for _, suffix := range test.wantSlots {
		if !adoptTestHasAssumption(workflow.Assumptions, "spec.nodes.subject."+suffix, "") {
			t.Errorf("expected assumed slot spec.nodes.subject.%s, got %+v", suffix, workflow.Assumptions)
		}
	}
	for _, suffix := range test.wantNoSlots {
		if adoptTestHasAssumption(workflow.Assumptions, "spec.nodes.subject."+suffix, "") {
			t.Errorf("did not expect an assumed slot spec.nodes.subject.%s", suffix)
		}
	}
	if test.wantFinding != "" && !strings.Contains(adoptTestFindingsText(workflow.NotImported), test.wantFinding) {
		t.Errorf("expected a finding with %q, got %q", test.wantFinding, adoptTestFindingsText(workflow.NotImported))
	}
}

// T06 (R08): each trigger type of the table sets the spec trigger type.
func TestImportN8nWorkflowMapsTriggerTypes(t *testing.T) {
	tests := []struct {
		nodeType string
		want     string
	}{
		{"n8n-nodes-base.scheduleTrigger", designmodels.SpecTriggerSchedule},
		{"n8n-nodes-base.webhook", designmodels.SpecTriggerWebhook},
		{"n8n-nodes-base.manualTrigger", designmodels.SpecTriggerManual},
	}
	for _, test := range tests {
		workflow := adoptTestImport(t, adoptTestExport(t, []map[string]any{adoptTestNode("Subject", test.nodeType, nil)}, nil))

		if workflow.Spec.Trigger.Type != test.want {
			t.Errorf("%s: expected trigger %q, got %q", test.nodeType, test.want, workflow.Spec.Trigger.Type)
		}
		if adoptTestFindNode(t, workflow, "subject").Kind != designmodels.NodeKindTrigger {
			t.Errorf("%s: expected the node to be a trigger", test.nodeType)
		}
	}
}

// T06 (R10): the x posting fixture maps its connector and HTTP nodes.
func TestImportN8nWorkflowMapsXPostingFixture(t *testing.T) {
	workflow := adoptTestImport(t, adoptTestFixture(t, "x_posting.n8n.json"))

	if workflow.Spec.Trigger.Type != designmodels.SpecTriggerWebhook {
		t.Errorf("expected a webhook trigger, got %q", workflow.Spec.Trigger.Type)
	}
	if node := adoptTestFindNode(t, workflow, "post_to_x"); node.Uses != "mcp:x/create" || node.Effects != designmodels.NodeEffectExternalWrite {
		t.Errorf("unexpected post_to_x node %+v", node)
	}
	if node := adoptTestFindNode(t, workflow, "check_link"); node.Effects != designmodels.NodeEffectRead || !reflect.DeepEqual(node.DataEgress, []string{"example.com"}) {
		t.Errorf("unexpected check_link node %+v", node)
	}
}

// T07 (R08, E12): the first trigger is used and later ones are skipped with a finding.
func TestImportN8nWorkflowChoosesOneTrigger(t *testing.T) {
	data := adoptTestExport(t, []map[string]any{
		adoptTestNode("Daily", "n8n-nodes-base.scheduleTrigger", map[string]any{"rule": map[string]any{"interval": []any{map[string]any{"field": "hours", "hoursInterval": 2}}}}),
		adoptTestNode("Second", "n8n-nodes-base.webhook", nil),
		adoptTestNode("Do work", "n8n-nodes-base.noOp", nil),
	}, map[string]any{"Daily": adoptTestMain("Do work"), "Second": adoptTestMain("Do work")})

	workflow := adoptTestImport(t, data)

	if workflow.Spec.Trigger.Type != designmodels.SpecTriggerSchedule || workflow.Spec.Trigger.Every != "2h" {
		t.Errorf("expected the first trigger (every 2h), got %+v", workflow.Spec.Trigger)
	}
	for _, nodeID := range adoptTestNodeIDs(workflow) {
		if nodeID == "second" {
			t.Errorf("the second trigger must be skipped, got nodes %v", adoptTestNodeIDs(workflow))
		}
	}
	findingsText := adoptTestFindingsText(workflow.NotImported)
	if !strings.Contains(findingsText, "only one trigger is supported") || !strings.Contains(findingsText, `"Second"`) {
		t.Errorf("expected the only-one-trigger finding, got %q", findingsText)
	}
}

// T07 (R08, E13): without a trigger a manual trigger is added and linked to every node without an incoming edge.
func TestImportN8nWorkflowAddsManualTriggerWhenThereIsNone(t *testing.T) {
	workflow := adoptTestImport(t, adoptTestFixture(t, "no_trigger.n8n.json"))

	if workflow.Spec.Trigger.Type != designmodels.SpecTriggerManual {
		t.Errorf("expected a manual trigger, got %q", workflow.Spec.Trigger.Type)
	}
	if node := adoptTestFindNode(t, workflow, "manual_trigger"); node.Kind != designmodels.NodeKindTrigger {
		t.Errorf("expected manual_trigger to be a trigger node, got %+v", node)
	}
	if !adoptTestHasAssumption(workflow.Assumptions, "spec.trigger.type", "manual") {
		t.Errorf("expected assumption spec.trigger.type = manual, got %+v", workflow.Assumptions)
	}
	edgeSet := map[[2]string]bool{}
	for _, edge := range workflow.Spec.Edges {
		edgeSet[edge] = true
	}
	for _, edge := range [][2]string{{"manual_trigger", "load_rows"}, {"manual_trigger", "lonely"}, {"load_rows", "tidy"}} {
		if !edgeSet[edge] {
			t.Errorf("expected edge %v, got %v", edge, workflow.Spec.Edges)
		}
	}
	if edgeSet[[2]string{"manual_trigger", "tidy"}] {
		t.Errorf("a node with an incoming edge must not be linked to the trigger")
	}
}

// An error route target has no trigger edge, so it does not run on every run (R08 with E13 and E24).
func TestImportN8nWorkflowDoesNotLinkTheTriggerToAnErrorRouteTarget(t *testing.T) {
	riskyNode := adoptTestNode("Fetch", "n8n-nodes-base.httpRequest", map[string]any{"method": "GET", "url": "https://example.com"})
	riskyNode["onError"] = "continueErrorOutput"
	nodes := []map[string]any{riskyNode, adoptTestNode("Done", "n8n-nodes-base.noOp", nil), adoptTestNode("Notify failure", "n8n-nodes-base.noOp", nil)}
	connections := map[string]any{
		"Fetch": map[string]any{"main": []any{
			[]map[string]any{{"node": "Done", "type": "main", "index": 0}},
			[]map[string]any{{"node": "Notify failure", "type": "main", "index": 0}},
		}},
	}

	workflow := adoptTestImport(t, adoptTestExport(t, nodes, connections))

	for _, edge := range workflow.Spec.Edges {
		if edge[1] == "notify_failure" {
			t.Errorf("the error route target must have no incoming edge, got %v", workflow.Spec.Edges)
		}
	}
}

// T39 (E24, new row): a node already named manual_trigger never collides with the added trigger.
func TestImportN8nWorkflowKeepsIDsUniqueWhenAddingManualTrigger(t *testing.T) {
	data := adoptTestExport(t, []map[string]any{adoptTestNode("manual_trigger", "n8n-nodes-base.noOp", nil)}, nil)

	workflow := adoptTestImport(t, data)

	seen := map[string]bool{}
	for _, nodeID := range adoptTestNodeIDs(workflow) {
		if seen[nodeID] {
			t.Fatalf("node id %q is used twice in %v", nodeID, adoptTestNodeIDs(workflow))
		}
		seen[nodeID] = true
	}
	if workflow.Spec.Trigger.Type != designmodels.SpecTriggerManual || len(workflow.Spec.Nodes) != 2 {
		t.Errorf("expected a trigger plus the node, got %v", adoptTestNodeIDs(workflow))
	}
}

// adoptScheduleNode builds a schedule trigger with one interval entry.
func adoptScheduleNode(interval map[string]any) map[string]any {
	return adoptTestNode("Timer", "n8n-nodes-base.scheduleTrigger", map[string]any{"rule": map[string]any{"interval": []any{interval}}})
}

// T08 (R09, E14, E15, E16, E42): schedule rules become cron or every.
func TestImportN8nWorkflowConvertsScheduleRules(t *testing.T) {
	tests := []struct {
		name          string
		interval      map[string]any
		wantCron      string
		wantEvery     string
		wantAssumed   bool
		wantFinding   string
		wantNotInSpec string
	}{
		{name: "six field cron loses the zero", interval: map[string]any{"field": "cronExpression", "expression": "0 0 9 * * 1-5"}, wantCron: "0 9 * * 1-5"},
		{name: "five field cron stays", interval: map[string]any{"field": "cronExpression", "expression": "30 8 * * 1"}, wantCron: "30 8 * * 1"},
		{name: "minutes", interval: map[string]any{"field": "minutes", "minutesInterval": 15}, wantEvery: "15m"},
		{name: "hours", interval: map[string]any{"field": "hours", "hoursInterval": 2}, wantEvery: "2h"},
		{name: "days", interval: map[string]any{"field": "days", "daysInterval": 2}, wantEvery: "48h"},
		{name: "weeks fall back", interval: map[string]any{"field": "weeks", "weeksInterval": 1}, wantEvery: "24h", wantAssumed: true, wantFinding: "weeks"},
		{name: "cron expression from n8n", interval: map[string]any{"field": "cronExpression", "expression": "={{$json.cron}}"},
			wantEvery: "24h", wantAssumed: true, wantFinding: "n8n expression", wantNotInSpec: "$json.cron"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			workflow := adoptTestImport(t, adoptTestExport(t, []map[string]any{adoptScheduleNode(test.interval)}, nil))

			if workflow.Spec.Trigger.Cron != test.wantCron || workflow.Spec.Trigger.Every != test.wantEvery {
				t.Errorf("expected cron %q every %q, got %+v", test.wantCron, test.wantEvery, workflow.Spec.Trigger)
			}
			if got := adoptTestHasAssumption(workflow.Assumptions, "spec.trigger.every", "24h"); got != test.wantAssumed {
				t.Errorf("expected assumed=%v for spec.trigger.every, got %+v", test.wantAssumed, workflow.Assumptions)
			}
			if test.wantFinding != "" && !strings.Contains(adoptTestFindingsText(workflow.NotImported), test.wantFinding) {
				t.Errorf("expected a finding with %q, got %q", test.wantFinding, adoptTestFindingsText(workflow.NotImported))
			}
			if test.wantNotInSpec != "" && strings.Contains(adoptTestSpecText(t, workflow), test.wantNotInSpec) {
				t.Errorf("the expression text must never reach the spec")
			}
		})
	}
}

// T43 (E29, new row): odd schedule values fall back to every 24h (assumed) and never panic.
func TestImportN8nWorkflowSurvivesOddScheduleValues(t *testing.T) {
	tests := []map[string]any{
		{},
		{"field": ""},
		{"field": "hours", "hoursInterval": 0},
		{"field": "hours", "hoursInterval": -3},
		{"field": "hours", "hoursInterval": "2"},
		{"field": "hours", "hoursInterval": 1.5},
		{"field": "minutes"},
	}
	for index, interval := range tests {
		workflow := adoptTestImport(t, adoptTestExport(t, []map[string]any{adoptScheduleNode(interval)}, nil))

		if workflow.Spec.Trigger.Every != "24h" || !adoptTestHasAssumption(workflow.Assumptions, "spec.trigger.every", "24h") {
			t.Errorf("case %d (%v): expected every 24h assumed, got %+v and %+v", index, interval, workflow.Spec.Trigger, workflow.Assumptions)
		}
	}

	emptyRule := adoptTestNode("Timer", "n8n-nodes-base.scheduleTrigger", map[string]any{"rule": map[string]any{"interval": []any{}}})
	workflow := adoptTestImport(t, adoptTestExport(t, []map[string]any{emptyRule}, nil))
	if workflow.Spec.Trigger.Every != "24h" {
		t.Errorf("expected every 24h for an empty interval list, got %+v", workflow.Spec.Trigger)
	}
}

// T09 (R11, E11, E23, E24): connections become edges in order; dropped ones leave findings.
func TestImportN8nWorkflowMapsConnections(t *testing.T) {
	disabledNode := adoptTestNode("Off", "n8n-nodes-base.noOp", nil)
	disabledNode["disabled"] = true
	riskyNode := adoptTestNode("Risky", "n8n-nodes-base.httpRequest", map[string]any{"method": "GET", "url": "https://example.com"})
	riskyNode["onError"] = "continueErrorOutput"
	nodes := []map[string]any{
		adoptTestNode("Start", "n8n-nodes-base.manualTrigger", nil),
		adoptTestNode("Alpha", "n8n-nodes-base.noOp", nil),
		adoptTestNode("Beta", "n8n-nodes-base.noOp", nil),
		adoptTestNode("Gamma", "n8n-nodes-base.noOp", nil),
		disabledNode,
		riskyNode,
		adoptTestNode("Done", "n8n-nodes-base.noOp", nil),
		adoptTestNode("Notify", "n8n-nodes-base.noOp", nil),
	}
	betaConnections := adoptTestMain("Off")
	betaConnections["ai_tool"] = []any{[]map[string]any{{"node": "Alpha", "type": "ai_tool", "index": 0}}}
	connections := map[string]any{
		"Start": adoptTestMain("Alpha"),
		"Alpha": adoptTestMain("Beta", "Gamma", "Ghost"),
		"Beta":  betaConnections,
		"Off":   adoptTestMain("Gamma"),
		"Gamma": adoptTestMain("Risky"),
		"Risky": map[string]any{"main": []any{
			[]map[string]any{{"node": "Done", "type": "main", "index": 0}},
			[]map[string]any{{"node": "Notify", "type": "main", "index": 0}},
		}},
	}

	workflow := adoptTestImport(t, adoptTestExport(t, nodes, connections))

	wantEdges := [][2]string{{"start", "alpha"}, {"alpha", "beta"}, {"alpha", "gamma"}, {"gamma", "risky"}, {"risky", "done"}}
	if !reflect.DeepEqual(workflow.Spec.Edges, wantEdges) {
		t.Errorf("expected edges %v, got %v", wantEdges, workflow.Spec.Edges)
	}
	if got := adoptTestFindNode(t, workflow, "risky").OnFail; got != "route(notify)" {
		t.Errorf("expected on_fail route(notify), got %q", got)
	}
	for _, nodeID := range adoptTestNodeIDs(workflow) {
		if nodeID == "off" {
			t.Errorf("the disabled node must be skipped")
		}
	}
	findingsText := adoptTestFindingsText(workflow.NotImported)
	for _, want := range []string{`"Off"`, "disabled and was skipped", "Ghost", "ai_tool"} {
		if !strings.Contains(findingsText, want) {
			t.Errorf("expected a finding with %q, got %q", want, findingsText)
		}
	}
	if strings.Count(findingsText, "Off") < 3 {
		t.Errorf("expected the disabled node and its two dropped connections in the findings, got %q", findingsText)
	}
}

// T41 (E26, new row): empty or null output lists in connections never panic and add no edge.
func TestImportN8nWorkflowToleratesOddConnections(t *testing.T) {
	nodes := []map[string]any{
		adoptTestNode("Start", "n8n-nodes-base.manualTrigger", nil),
		adoptTestNode("Alpha", "n8n-nodes-base.noOp", nil),
	}
	connections := map[string]any{
		"Start": map[string]any{"main": nil},
		"Alpha": map[string]any{"main": []any{nil, []any{}}},
	}

	workflow := adoptTestImport(t, adoptTestExport(t, nodes, connections))

	if len(workflow.Spec.Edges) != 0 {
		t.Errorf("expected no edges, got %v", workflow.Spec.Edges)
	}
}

// T10 (R12, E25): retryOnFail becomes a fixed-backoff retry, marked assumed.
func TestImportN8nWorkflowMapsRetryOnFail(t *testing.T) {
	flaky := adoptTestNode("Flaky", "n8n-nodes-base.httpRequest", map[string]any{"method": "GET", "url": "https://example.com"})
	flaky["retryOnFail"] = true
	steady := adoptTestNode("Steady", "n8n-nodes-base.httpRequest", map[string]any{"method": "GET", "url": "https://example.com"})

	workflow := adoptTestImport(t, adoptTestExport(t, []map[string]any{flaky, steady}, nil))

	wantRetry := &designmodels.RetryPolicy{On: []string{"429", "5xx", "timeout"}, Max: 3, Backoff: designmodels.RetryBackoffFixed}
	if got := adoptTestFindNode(t, workflow, "flaky").Retry; !reflect.DeepEqual(got, wantRetry) {
		t.Errorf("expected retry %+v, got %+v", wantRetry, got)
	}
	if adoptTestFindNode(t, workflow, "steady").Retry != nil {
		t.Errorf("a node without retryOnFail must have no retry")
	}
	if !adoptTestHasAssumption(workflow.Assumptions, "spec.nodes.flaky.retry", "") {
		t.Errorf("expected an assumed retry slot, got %+v", workflow.Assumptions)
	}
}

// T42 (E28, new row): maxTries is used only when it is a positive whole number; otherwise 3.
func TestImportN8nWorkflowChecksMaxTries(t *testing.T) {
	tests := []struct {
		name     string
		maxTries any
		want     int
	}{
		{"five", 5, 5},
		{"zero", 0, 3},
		{"negative", -2, 3},
		{"string", "5", 3},
		{"float", 2.5, 3},
		{"huge", 1000000, 3},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			node := adoptTestNode("Flaky", "n8n-nodes-base.httpRequest", map[string]any{"method": "GET", "url": "https://example.com"})
			node["retryOnFail"] = true
			node["maxTries"] = test.maxTries

			workflow := adoptTestImport(t, adoptTestExport(t, []map[string]any{node}, nil))

			retry := adoptTestFindNode(t, workflow, "flaky").Retry
			if retry == nil || retry.Max != test.want {
				t.Errorf("expected retry max %d, got %+v", test.want, retry)
			}
		})
	}
}

// T44 (E30, new row): a wait with an odd amount or unit gets a finding and no timeout.
func TestImportN8nWorkflowChecksWaitAmounts(t *testing.T) {
	tests := []map[string]any{
		{"amount": "soon", "unit": "hours"},
		{"amount": -4, "unit": "hours"},
		{"amount": 1.5, "unit": "hours"},
		{"amount": 2, "unit": "fortnights"},
		{"amount": 0, "unit": "minutes"},
	}
	for index, parameters := range tests {
		workflow := adoptTestImport(t, adoptTestExport(t, []map[string]any{adoptTestNode("Subject", "n8n-nodes-base.wait", parameters)}, nil))

		node := adoptTestFindNode(t, workflow, "subject")
		if node.Timeout != "" {
			t.Errorf("case %d (%v): expected no timeout, got %q", index, parameters, node.Timeout)
		}
		if !strings.Contains(adoptTestFindingsText(workflow.NotImported), "set how long to wait") {
			t.Errorf("case %d (%v): expected the set-how-long finding, got %q", index, parameters, adoptTestFindingsText(workflow.NotImported))
		}
	}
}

// T11 (R13, E21, E22, E40): prompts are redacted, models are attached, missing prompts get a placeholder.
func TestImportN8nWorkflowRedactsPromptsAndAttachesModel(t *testing.T) {
	const placeholder = "Forge: the n8n chain took its prompt from the previous node; write the prompt here."
	chain := func(parameters map[string]any) []map[string]any {
		return []map[string]any{
			adoptTestNode("Chain", "@n8n/n8n-nodes-langchain.chainLlm", parameters),
			adoptTestNode("Model", "@n8n/n8n-nodes-langchain.lmChatAnthropic", map[string]any{"model": map[string]any{"__rl": true, "value": "claude-haiku-4-5", "mode": "list"}}),
		}
	}
	connections := map[string]any{"Model": map[string]any{"ai_languageModel": []any{[]map[string]any{{"node": "Chain", "type": "ai_languageModel", "index": 0}}}}}

	t.Run("secret is redacted and an object model is read", func(t *testing.T) {
		workflow := adoptTestImport(t, adoptTestExport(t, chain(map[string]any{"promptType": "define", "text": "Use key sk-test-123 to answer."}), connections))

		if len(workflow.Prompts) != 1 || strings.Contains(workflow.Prompts[0].Text, "sk-test-123") || !strings.Contains(workflow.Prompts[0].Text, sharedmodels.SecretRedactionMarker) {
			t.Errorf("expected one redacted prompt, got %+v", workflow.Prompts)
		}
		if got := adoptTestFindNode(t, workflow, "chain").Model; got != "claude-haiku-4-5" {
			t.Errorf("expected model claude-haiku-4-5, got %q", got)
		}
		if strings.Contains(adoptTestEveryOutputText(t, workflow), "sk-test-123") {
			t.Errorf("the secret must not appear anywhere")
		}
	})
	t.Run("no promptType gives the placeholder", func(t *testing.T) {
		workflow := adoptTestImport(t, adoptTestExport(t, chain(map[string]any{"text": "ignored text"}), connections))

		if len(workflow.Prompts) != 1 || workflow.Prompts[0].Text != placeholder || workflow.Prompts[0].Path != "prompts/chain.md" {
			t.Errorf("expected the placeholder prompt, got %+v", workflow.Prompts)
		}
		if !adoptTestHasAssumption(workflow.Assumptions, "spec.nodes.chain.prompt", "") || adoptTestFindingsText(workflow.NotImported) == "" {
			t.Errorf("expected an assumption and a finding, got %+v and %+v", workflow.Assumptions, workflow.NotImported)
		}
	})
	t.Run("define with a blank text gives the placeholder", func(t *testing.T) {
		workflow := adoptTestImport(t, adoptTestExport(t, chain(map[string]any{"promptType": "define", "text": "   "}), connections))

		if len(workflow.Prompts) != 1 || workflow.Prompts[0].Text != placeholder {
			t.Errorf("expected the placeholder prompt, got %+v", workflow.Prompts)
		}
	})
	t.Run("another provider leaves the model blank", func(t *testing.T) {
		nodes := []map[string]any{
			adoptTestNode("Chain", "@n8n/n8n-nodes-langchain.chainLlm", map[string]any{"promptType": "define", "text": "Hello"}),
			adoptTestNode("Model", "@n8n/n8n-nodes-langchain.lmChatOpenAi", map[string]any{"model": "gpt-4o"}),
		}

		workflow := adoptTestImport(t, adoptTestExport(t, nodes, connections))

		if got := adoptTestFindNode(t, workflow, "chain").Model; got != "" {
			t.Errorf("expected a blank model, got %q", got)
		}
		if !strings.Contains(adoptTestFindingsText(workflow.NotImported), "Model") {
			t.Errorf("expected a finding about the model node, got %q", adoptTestFindingsText(workflow.NotImported))
		}
	})
}

// T11a (R26, E33, E41, E42): a parameter that starts with = is never copied; each has a finding.
func TestImportN8nWorkflowNeverCopiesExpressions(t *testing.T) {
	const expression = "={{$json.secretvalue}}"
	modelLink := map[string]any{"Model": map[string]any{"ai_languageModel": []any{[]map[string]any{{"node": "Subject", "type": "ai_languageModel", "index": 0}}}}}
	tests := []struct {
		name        string
		nodes       []map[string]any
		connections map[string]any
	}{
		{"model", []map[string]any{
			adoptTestNode("Subject", "@n8n/n8n-nodes-langchain.chainLlm", map[string]any{"promptType": "define", "text": "Hello"}),
			adoptTestNode("Model", "@n8n/n8n-nodes-langchain.lmChatAnthropic", map[string]any{"model": expression})}, modelLink},
		{"cron", []map[string]any{adoptScheduleNode(map[string]any{"field": "cronExpression", "expression": expression})}, nil},
		{"method", []map[string]any{adoptTestNode("Subject", "n8n-nodes-base.httpRequest", map[string]any{"method": expression, "url": "https://example.com"})}, nil},
		{"url", []map[string]any{adoptTestNode("Subject", "n8n-nodes-base.httpRequest", map[string]any{"method": "GET", "url": expression})}, nil},
		{"wait amount", []map[string]any{adoptTestNode("Subject", "n8n-nodes-base.wait", map[string]any{"amount": expression, "unit": "hours"})}, nil},
		{"connector operation", []map[string]any{adoptTestNode("Subject", "n8n-nodes-base.gmail", map[string]any{"operation": expression})}, nil},
		{"prompt text", []map[string]any{adoptTestNode("Subject", "@n8n/n8n-nodes-langchain.chainLlm", map[string]any{"promptType": "define", "text": expression})}, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			workflow := adoptTestImport(t, adoptTestExport(t, test.nodes, test.connections))

			if strings.Contains(adoptTestSpecText(t, workflow), "secretvalue") {
				t.Errorf("the expression reached the spec: %s", adoptTestSpecText(t, workflow))
			}
			if !strings.Contains(adoptTestFindingsText(workflow.NotImported), "is an n8n expression and was not imported") {
				t.Errorf("expected the expression finding, got %q", adoptTestFindingsText(workflow.NotImported))
			}
		})
	}

	t.Run("method defaults to get and is assumed", func(t *testing.T) {
		data := adoptTestExport(t, []map[string]any{adoptTestNode("Subject", "n8n-nodes-base.httpRequest", map[string]any{"method": expression, "url": "https://example.com"})}, nil)

		workflow := adoptTestImport(t, data)

		if node := adoptTestFindNode(t, workflow, "subject"); node.Uses != "mcp:http/get" {
			t.Errorf("expected mcp:http/get, got %q", node.Uses)
		}
		if !adoptTestHasAssumption(workflow.Assumptions, "spec.nodes.subject.uses", "") {
			t.Errorf("expected the uses slot to be assumed, got %+v", workflow.Assumptions)
		}
		if node := adoptTestFindNode(t, workflow, "subject"); node.Effects != "external_write" {
			t.Errorf("a method that is an expression must fail closed to external_write, got %q", node.Effects)
		}
		if !adoptTestHasAssumption(workflow.Assumptions, "spec.nodes.subject.effects", "external_write") {
			t.Errorf("expected the effects slot to be assumed, got %+v", workflow.Assumptions)
		}
	})
}

// T45 (E31, new row): data_egress holds the host only, never credentials or a port.
func TestImportN8nWorkflowKeepsOnlyTheHostInDataEgress(t *testing.T) {
	data := adoptTestExport(t, []map[string]any{
		adoptTestNode("Subject", "n8n-nodes-base.httpRequest", map[string]any{"method": "POST", "url": "https://user:hunter2@api.example.com:8443/v1?token=abc"}),
	}, nil)

	workflow := adoptTestImport(t, data)

	if got := adoptTestFindNode(t, workflow, "subject").DataEgress; !reflect.DeepEqual(got, []string{"api.example.com"}) {
		t.Errorf("expected [api.example.com], got %v", got)
	}
	if strings.Contains(adoptTestEveryOutputText(t, workflow), "hunter2") {
		t.Errorf("the password must not reach any output")
	}
}

// T46 (E32, new row): a secret in a node name never reaches ids, findings or assumptions.
func TestImportN8nWorkflowRedactsSecretsInNodeNames(t *testing.T) {
	data := adoptTestExport(t, []map[string]any{
		adoptTestNode("Call sk-test-abc123", "n8n-nodes-base.airtable", nil),
		adoptTestNode("Code sk-test-def456", "n8n-nodes-base.code", nil),
	}, nil)

	workflow := adoptTestImport(t, data)

	text := adoptTestEveryOutputText(t, workflow)
	for _, forbidden := range []string{"sk-test-abc123", "sk_test_abc123", "sk-test-def456", "sk_test_def456", "abc123", "def456"} {
		if strings.Contains(text, forbidden) {
			t.Errorf("%q must not appear in the output: %s", forbidden, text)
		}
	}
}
