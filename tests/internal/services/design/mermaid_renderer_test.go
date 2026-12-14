package design_test

import (
	"errors"
	"log/slog"
	"os"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	design "harness_cli/internal/services/design"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
)

// specDiagramGoldenPath is the golden Mermaid source of x_posting_valid.yaml.
const specDiagramGoldenPath = "mermaid_renderer_golden.mmd"

// specDiagramGoldenText is the golden output of spec section 4.2, written out here so the test
// does not depend on a data file that the build stage creates.
const specDiagramGoldenText = `flowchart TD
    trigger(["Trigger: schedule 0 9,13,18 * * 1-5, tz Europe/London"])
    n1["next_post: action, read"]
    n2[["draft: llm, none"]]
    n3["guard: check, none"]
    n4{{"approve: human, none, human gate"}}
    n5["publish: action, external_write"]
    n6["record: action, write"]
    trigger --> n1
    n1 --> n2
    n2 --> n3
    n3 --> n4
    n4 --> n5
    n5 --> n6
    classDef gate stroke:#9b1c1c,stroke-width:4px
    classDef externalwrite stroke:#7a4a00,stroke-width:3px,stroke-dasharray:5 3
    class n4 gate
    class n5 externalwrite
`

// specDiagramFakeSecretScanner finds every occurrence of one literal secret.
type specDiagramFakeSecretScanner struct {
	secret string
}

// FindLiteralSecrets returns one match per occurrence of the secret.
func (scanner *specDiagramFakeSecretScanner) FindLiteralSecrets(text string) []sharedmodels.SecretMatch {
	matches := []sharedmodels.SecretMatch{}
	searchStart := 0
	for {
		foundAt := strings.Index(text[searchStart:], scanner.secret)
		if foundAt < 0 {
			return matches
		}
		start := searchStart + foundAt
		end := start + len(scanner.secret)
		matches = append(matches, sharedmodels.SecretMatch{Rule: sharedmodels.SecretRuleHighEntropyString, Start: start, End: end})
		searchStart = end
	}
}

// specDiagramTestSecret is built at run time so no secret-shaped text sits in the repo.
func specDiagramTestSecret() string { return "TOP" + "SECRET-" + "VALUE-1234" }

// specDiagramNewService builds a diagram service on an empty spec store and an empty project store.
func specDiagramNewService(scanner types.SecretScanner) types.SpecDiagramService {
	forgeStore := storage.NewMemoryFileStore()
	return design.NewSpecDiagramService(
		newTestSpecService(forgeStore),
		designrepositories.NewVariantRepository(forgeStore),
		storage.NewMemoryFileStore(),
		scanner,
		slog.New(slog.NewTextHandler(&strings.Builder{}, nil)),
	)
}

// specDiagramSpec builds a manual-trigger spec from nodes and edges.
func specDiagramSpec(nodes []designmodels.SpecNode, edges [][2]string) *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "diagram-test",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes:   nodes,
		Edges:   edges,
	}
}

// specDiagramNode builds one plain node.
func specDiagramNode(id string, kind string, effects string) designmodels.SpecNode {
	return designmodels.SpecNode{ID: id, Kind: kind, Effects: effects}
}

// specDiagramDraw draws a spec and fails the test on error.
func specDiagramDraw(t *testing.T, scanner types.SecretScanner, spec *designmodels.WorkflowSpec) types.SpecDiagramResult {
	t.Helper()
	result, err := specDiagramNewService(scanner).DrawSpec(spec)
	if err != nil {
		t.Fatalf("DrawSpec returned an error: %v", err)
	}
	return result
}

// specDiagramLines returns the source lines without the final empty one.
func specDiagramLines(source string) []string {
	return strings.Split(strings.TrimSuffix(source, "\n"), "\n")
}

// specDiagramLineFor returns the first line that starts (after the indent) with the prefix.
func specDiagramLineFor(t *testing.T, source string, prefix string) string {
	t.Helper()
	for _, line := range specDiagramLines(source) {
		if strings.HasPrefix(strings.TrimSpace(line), prefix) {
			return strings.TrimSpace(line)
		}
	}
	t.Fatalf("no line starts with %q in:\n%s", prefix, source)
	return ""
}

// T01 (R01, R02, R04, R06, R10): x_posting_valid.yaml draws exactly the golden diagram.
func TestDrawSpecMatchesTheGoldenDiagram(t *testing.T) {
	spec := loadTestdataSpec(t, "x_posting_valid.yaml")

	result := specDiagramDraw(t, nil, spec)

	if result.Source != specDiagramGoldenText {
		t.Fatalf("the source differs from the golden diagram:\n%s", result.Source)
	}
	if os.Getenv(shared.UpdateGoldenEnvironment) == "1" {
		if err := os.WriteFile(specDiagramGoldenPath, []byte(result.Source), 0o644); err != nil {
			t.Fatalf("could not write the golden file: %v", err)
		}
	}
	golden, err := os.ReadFile(specDiagramGoldenPath)
	if err != nil {
		t.Fatalf("could not read %s (create it with %s=1): %v", specDiagramGoldenPath, shared.UpdateGoldenEnvironment, err)
	}
	if string(golden) != result.Source {
		t.Fatalf("the source differs from %s", specDiagramGoldenPath)
	}
}

// T02 (R10): the same spec twice, and the reordered spec of S05, give the same bytes.
func TestDrawSpecIsByteIdenticalForTheSameSpec(t *testing.T) {
	spec := loadTestdataSpec(t, "x_posting_valid.yaml")
	reorderedSpec := loadTestdataSpec(t, "x_posting_valid_reordered.yaml")

	first := specDiagramDraw(t, nil, spec)
	second := specDiagramDraw(t, nil, spec)
	reordered := specDiagramDraw(t, nil, reorderedSpec)

	if first.Source != second.Source {
		t.Errorf("two draws of one spec differ")
	}
	if first.Source != reordered.Source {
		t.Errorf("the reordered spec draws differently:\n%s", reordered.Source)
	}
}

// T03 (R03, E02): ids end, o1 and x1 never become Mermaid identifiers.
func TestDrawSpecNeverUsesSpecTextAsAnIdentifier(t *testing.T) {
	spec := specDiagramSpec(
		[]designmodels.SpecNode{specDiagramNode("a", "action", ""), specDiagramNode("end", "action", ""), specDiagramNode("o1", "action", ""), specDiagramNode("x1", "action", "")},
		[][2]string{{"a", "end"}, {"end", "o1"}, {"o1", "x1"}},
	)

	result := specDiagramDraw(t, nil, spec)

	lines := specDiagramLines(result.Source)
	if lines[0] != "flowchart TD" {
		t.Fatalf("first line = %q", lines[0])
	}
	statementStart := regexp.MustCompile(`^    (n[0-9]+|trigger|class|classDef)[ \[({]`)
	for _, line := range lines[1:] {
		if !statementStart.MatchString(line) {
			t.Errorf("line %q does not start with n<digits>, trigger, class or classDef", line)
		}
	}
	for _, want := range []string{`n2["end: action, none"]`, `n3["o1: action, none"]`, `n4["x1: action, none"]`, "n2 --> n3"} {
		if !strings.Contains(result.Source, want) {
			t.Errorf("source is missing %q", want)
		}
	}
}

// T04 (R04, E09): the shape of each of the 11 kinds and of an unknown kind.
func TestDrawSpecUsesTheShapeOfEachKind(t *testing.T) {
	cases := []struct{ kind, opening, closing string }{
		{designmodels.NodeKindTrigger, `(["`, `"])`},
		{designmodels.NodeKindHuman, `{{"`, `"}}`},
		{designmodels.NodeKindBranch, `{"`, `"}`},
		{designmodels.NodeKindLLM, `[["`, `"]]`},
		{designmodels.NodeKindAgent, `[["`, `"]]`},
		{designmodels.NodeKindStore, `[("`, `")]`},
		{designmodels.NodeKindAction, `["`, `"]`},
		{designmodels.NodeKindTransform, `["`, `"]`},
		{designmodels.NodeKindCheck, `["`, `"]`},
		{designmodels.NodeKindMap, `["`, `"]`},
		{designmodels.NodeKindWait, `["`, `"]`},
		{"guardrail", `["`, `"]`},
	}
	for _, testCase := range cases {
		t.Run(testCase.kind, func(t *testing.T) {
			spec := specDiagramSpec([]designmodels.SpecNode{specDiagramNode("x", testCase.kind, "")}, nil)

			result := specDiagramDraw(t, nil, spec)

			label := "x: " + testCase.kind + ", none"
			if testCase.kind == designmodels.NodeKindHuman {
				label += ", human gate"
			}
			want := "n1" + testCase.opening + label + testCase.closing
			if line := specDiagramLineFor(t, result.Source, "n1"); line != want {
				t.Errorf("node line = %q, want %q", line, want)
			}
		})
	}
}

// T05 (R05, E10, E14): gates and external writes get a class and words in the label.
func TestDrawSpecMarksHumanGatesAndExternalWrites(t *testing.T) {
	gatedAction := specDiagramNode("gated", "action", designmodels.NodeEffectExternalWrite)
	gatedAction.Human = &designmodels.HumanGate{Channel: "email"}
	spec := specDiagramSpec(
		[]designmodels.SpecNode{specDiagramNode("person", "human", ""), gatedAction, specDiagramNode("post", "action", designmodels.NodeEffectExternalWrite), specDiagramNode("plain", "action", "read")},
		nil,
	)

	result := specDiagramDraw(t, nil, spec)

	for _, want := range []string{
		`n1{{"person: human, none, human gate"}}`,
		`n2["gated: action, external_write, human gate"]`,
		`n3["post: action, external_write"]`,
		"classDef gate stroke:#9b1c1c,stroke-width:4px",
		"classDef externalwrite stroke:#7a4a00,stroke-width:3px,stroke-dasharray:5 3",
		"class n1,n2 gate",
		"class n3 externalwrite",
	} {
		if !strings.Contains(result.Source, want) {
			t.Errorf("source is missing %q:\n%s", want, result.Source)
		}
	}

	quietSpec := specDiagramSpec([]designmodels.SpecNode{specDiagramNode("plain", "action", "read")}, nil)
	quietResult := specDiagramDraw(t, nil, quietSpec)
	if strings.Contains(quietResult.Source, "classDef") || strings.Contains(quietResult.Source, "class ") {
		t.Errorf("a spec without gates or external writes must have no class lines:\n%s", quietResult.Source)
	}
}

// T06 (R02, E11, E12, E13): the trigger links to nodes without incoming edges, in spec order.
func TestDrawSpecLinksTheTriggerToNodesWithoutIncomingEdges(t *testing.T) {
	twoStarts := specDiagramSpec(
		[]designmodels.SpecNode{specDiagramNode("a", "action", ""), specDiagramNode("b", "action", ""), specDiagramNode("c", "action", "")},
		[][2]string{{"a", "c"}, {"b", "c"}},
	)
	cycle := specDiagramSpec(
		[]designmodels.SpecNode{specDiagramNode("a", "action", ""), specDiagramNode("b", "action", "")},
		[][2]string{{"a", "b"}, {"b", "a"}, {"b", "b"}},
	)

	twoStartsResult := specDiagramDraw(t, nil, twoStarts)
	cycleResult := specDiagramDraw(t, nil, cycle)

	firstTrigger := strings.Index(twoStartsResult.Source, "    trigger --> n1\n")
	secondTrigger := strings.Index(twoStartsResult.Source, "    trigger --> n2\n")
	if firstTrigger < 0 || secondTrigger < firstTrigger || strings.Contains(twoStartsResult.Source, "trigger --> n3") {
		t.Errorf("want trigger edges to n1 then n2 only:\n%s", twoStartsResult.Source)
	}
	if strings.Contains(cycleResult.Source, "trigger -->") {
		t.Errorf("every node has an incoming edge, so no trigger edge is expected:\n%s", cycleResult.Source)
	}
	for _, want := range []string{"    n1 --> n2\n", "    n2 --> n1\n", "    n2 --> n2\n", `n1["a: action, none"]`} {
		if !strings.Contains(cycleResult.Source, want) {
			t.Errorf("cycle source is missing %q", want)
		}
	}
}

// T07 (R02, E15, E16): the trigger label for schedule, every, manual and hostile cron text.
func TestDrawSpecDescribesTheTrigger(t *testing.T) {
	nodes := []designmodels.SpecNode{specDiagramNode("a", "action", "")}
	cases := []struct {
		name    string
		trigger designmodels.SpecTrigger
		want    string
	}{
		{"schedule with tz", designmodels.SpecTrigger{Type: "schedule", Cron: "0 9 * * 1", Timezone: "Europe/London"}, `trigger(["Trigger: schedule 0 9 * * 1, tz Europe/London"])`},
		{"every", designmodels.SpecTrigger{Type: "poll", Every: "15m"}, `trigger(["Trigger: poll every 15m"])`},
		{"manual", designmodels.SpecTrigger{Type: "manual"}, `trigger(["Trigger: manual"])`},
		{"hostile cron", designmodels.SpecTrigger{Type: "schedule", Cron: `"<b>`}, `trigger(["Trigger: schedule #34;#60;b#62;"])`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := specDiagramSpec(nodes, nil)
			spec.Trigger = testCase.trigger

			result := specDiagramDraw(t, nil, spec)

			if line := specDiagramLineFor(t, result.Source, "trigger("); line != testCase.want {
				t.Errorf("trigger line = %q, want %q", line, testCase.want)
			}
		})
	}
}

// T08 (R07, E01, E03, E04): hostile ids never close the quotes or start HTML, a comment or a link.
func TestDrawSpecEscapesHostileLabels(t *testing.T) {
	cases := []struct{ name, id, wantLabelPart string }{
		{"quote and bracket", `"];alert(1)//`, `#34;#93;#59;alert#40;1#41;//`},
		{"script tag", `<script>alert(1)</script>`, `#60;script#62;alert#40;1#41;#60;/script#62;`},
		{"comment marker", `a%%b`, `a#37;#37;b`},
		{"link look-alike", `-->`, `--#62;`},
		{"dash line", `---`, `---`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := specDiagramSpec([]designmodels.SpecNode{specDiagramNode(testCase.id, "action", "")}, nil)

			result := specDiagramDraw(t, nil, spec)

			nodeLine := specDiagramLineFor(t, result.Source, "n1")
			if !strings.Contains(nodeLine, testCase.wantLabelPart) {
				t.Errorf("node line %q does not hold %q", nodeLine, testCase.wantLabelPart)
			}
			if strings.Count(nodeLine, `"`) != 2 {
				t.Errorf("node line %q must hold exactly two quotes", nodeLine)
			}
			label := nodeLine[strings.Index(nodeLine, `"`)+1 : strings.LastIndex(nodeLine, `"`)]
			// A Mermaid entity such as #59; is allowed: it ends in ";" by design. Only raw punctuation fails.
			label = regexp.MustCompile(`#[0-9]+;`).ReplaceAllString(label, "")
			for _, forbidden := range []string{"<", ">", "%", "[", "]", "{", "}", "(", ")", ";", "-->"} {
				if strings.Contains(label, forbidden) {
					t.Errorf("label %q holds a raw %q", label, forbidden)
				}
			}
		})
	}
}

// T09 (R07, E05, E06, E07): control and bidi characters become one space; long labels are cut; letters stay.
func TestDrawSpecCleansControlCharactersAndCutsLongLabels(t *testing.T) {
	spec := specDiagramSpec([]designmodels.SpecNode{
		specDiagramNode("a\u202eb\nc", "action", ""),
		specDiagramNode(strings.Repeat("k", 100), "action", ""),
		specDiagramNode("café", "action", ""),
	}, nil)

	result := specDiagramDraw(t, nil, spec)

	if line := specDiagramLineFor(t, result.Source, "n1"); line != `n1["a b c: action, none"]` {
		t.Errorf("control characters: %q", line)
	}
	wantCut := `n2["` + strings.Repeat("k", 60) + `..."]`
	if line := specDiagramLineFor(t, result.Source, "n2"); line != wantCut {
		t.Errorf("long id: %q, want %q", line, wantCut)
	}
	if line := specDiagramLineFor(t, result.Source, "n3"); line != `n3["café: action, none"]` {
		t.Errorf("unicode id: %q", line)
	}
}

// T10 (R07, R14, E08): a secret in an id, an edge end or a kind reaches neither the source nor the lists.
func TestDrawSpecRedactsSecretsInLabels(t *testing.T) {
	secret := specDiagramTestSecret()
	scanner := &specDiagramFakeSecretScanner{secret: secret}
	spec := specDiagramSpec(
		[]designmodels.SpecNode{specDiagramNode("start", "action", ""), specDiagramNode("id-"+secret, "kind-"+secret, "")},
		[][2]string{{"start", "id-" + secret}},
	)

	result := specDiagramDraw(t, scanner, spec)

	everything := result.Source
	for _, node := range result.Nodes {
		everything += node.SpecID + node.Kind + node.Effects
	}
	for _, connection := range result.Connections {
		everything += connection.From + connection.To
	}
	if strings.Contains(everything, secret) {
		t.Fatalf("the secret reached the result")
	}
	if !strings.Contains(result.Source, "#91;REDACTED#93;") {
		t.Errorf("the source must show the redaction marker as entities:\n%s", result.Source)
	}
	if !strings.Contains(result.Nodes[1].SpecID, sharedmodels.SecretRedactionMarker) {
		t.Errorf("the nodes list must show the plain marker, got %q", result.Nodes[1].SpecID)
	}
}

// T10 (R07): with a nil scanner the default scanner still redacts a well-known token shape.
func TestDrawSpecWithNilScannerUsesTheDefaultScanner(t *testing.T) {
	token := "ghp_" + strings.Repeat("A1b2C3d4E5", 4)
	spec := specDiagramSpec([]designmodels.SpecNode{specDiagramNode(token, "action", "")}, nil)

	result := specDiagramDraw(t, nil, spec)

	if strings.Contains(result.Source, token) || !strings.Contains(result.Source, "REDACTED") {
		t.Errorf("the default scanner did not redact the token:\n%s", result.Source)
	}
}

// T11 (R08): no click, init, comment, HTML, subgraph or style line in any output.
func TestDrawSpecEmitsNoClickInitCommentHtmlOrStyleLines(t *testing.T) {
	hostile := specDiagramSpec([]designmodels.SpecNode{
		specDiagramNode(`"];alert(1)//`, "action", ""),
		specDiagramNode("click a href", "action", ""),
		specDiagramNode("%%{init: {}}%%", "action", ""),
		specDiagramNode("<script>x</script>", "human", ""),
	}, [][2]string{{`"];alert(1)//`, "click a href"}})
	outputs := []string{
		specDiagramDraw(t, nil, loadTestdataSpec(t, "x_posting_valid.yaml")).Source,
		specDiagramDraw(t, nil, hostile).Source,
	}

	for _, source := range outputs {
		for _, line := range specDiagramLines(source) {
			trimmed := strings.TrimSpace(line)
			for _, forbidden := range []string{"click", "init", "%%", "<", "subgraph", "style", "linkStyle"} {
				if strings.HasPrefix(trimmed, forbidden) {
					t.Errorf("line %q starts with %q", line, forbidden)
				}
			}
			if strings.Contains(line, "<") || strings.Contains(line, "%%") {
				t.Errorf("line %q holds raw HTML or a comment marker", line)
			}
		}
	}
}

// T12 (R09, E17): specs that cannot be drawn return ErrDiagramSpecInvalid with exit 2 and draw nothing.
func TestDrawSpecRejectsSpecsThatCannotBeDrawn(t *testing.T) {
	cases := []struct {
		name        string
		spec        *designmodels.WorkflowSpec
		wantProblem string
	}{
		{"nil spec", nil, "the spec is missing"},
		{"no nodes", specDiagramSpec(nil, nil), "the spec has no nodes"},
		{"duplicate id", specDiagramSpec([]designmodels.SpecNode{specDiagramNode("a", "action", ""), specDiagramNode("a", "action", "")}, nil), `node id "a" is used twice`},
		{"edge to ghost", specDiagramSpec([]designmodels.SpecNode{specDiagramNode("a", "action", "")}, [][2]string{{"a", "ghost"}}), `"ghost", which is not a node`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			result, err := specDiagramNewService(nil).DrawSpec(testCase.spec)

			var invalidSpec *designerrors.ErrDiagramSpecInvalid
			if !errors.As(err, &invalidSpec) {
				t.Fatalf("want ErrDiagramSpecInvalid, got %v", err)
			}
			if !strings.Contains(invalidSpec.Problem, testCase.wantProblem) {
				t.Errorf("problem = %q, want it to hold %q", invalidSpec.Problem, testCase.wantProblem)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput || result.Source != "" {
				t.Errorf("exit = %d, source = %q", sharederrors.ExitCodeFor(err), result.Source)
			}
		})
	}
}

// T13 (R14): the nodes and connections lists, with the (trigger) connection and the gate flag.
func TestDrawSpecListsNodesAndConnectionsForReview(t *testing.T) {
	spec := specDiagramSpec(
		[]designmodels.SpecNode{specDiagramNode("first", "action", ""), specDiagramNode("ask", "human", designmodels.NodeEffectRead)},
		[][2]string{{"first", "ask"}},
	)

	result := specDiagramDraw(t, nil, spec)

	wantNodes := []types.SpecDiagramNode{
		{SpecID: "first", Kind: "action", Effects: "none", HumanGate: false},
		{SpecID: "ask", Kind: "human", Effects: "read", HumanGate: true},
	}
	if len(result.Nodes) != 2 || result.Nodes[0] != wantNodes[0] || result.Nodes[1] != wantNodes[1] {
		t.Errorf("nodes = %+v, want %+v", result.Nodes, wantNodes)
	}
	wantConnections := []types.SpecDiagramConnection{{From: "(trigger)", To: "first"}, {From: "first", To: "ask"}}
	if len(result.Connections) != 2 || result.Connections[0] != wantConnections[0] || result.Connections[1] != wantConnections[1] {
		t.Errorf("connections = %+v, want %+v", result.Connections, wantConnections)
	}
	if result.SpecID != "diagram-test" || result.SpecPath != "" || result.SpecHash != "" {
		t.Errorf("DrawSpec must fill the id only: %+v", result)
	}
}

// T42 (R07, E37, E38): a label of 60 characters is kept, 61 is cut, a cut never breaks UTF-8, a blank id still draws.
func TestDrawSpecCutsLabelsAtTheRuneBoundary(t *testing.T) {
	// The label is "<id>: action, none" (14 extra characters), so ids are sized to make the label 60 or 61 runes.
	exactID := strings.Repeat("e", 60-len(": action, none"))
	longerID := exactID + "e"
	multiByteID := strings.Repeat("é", 70)
	spec := specDiagramSpec([]designmodels.SpecNode{
		specDiagramNode(exactID, "action", ""),
		specDiagramNode(longerID, "action", ""),
		specDiagramNode(multiByteID, "action", ""),
		specDiagramNode("\u202e\n\t", "action", ""),
	}, nil)

	result := specDiagramDraw(t, nil, spec)

	if line := specDiagramLineFor(t, result.Source, "n1"); strings.Contains(line, "...") {
		t.Errorf("a 60 character label must not be cut: %q", line)
	}
	if line := specDiagramLineFor(t, result.Source, "n2"); !strings.Contains(line, `..."]`) {
		t.Errorf("a 61 character label must be cut: %q", line)
	}
	if !utf8.ValidString(result.Source) {
		t.Errorf("the source is not valid UTF-8")
	}
	blankLine := specDiagramLineFor(t, result.Source, "n4")
	if strings.Count(blankLine, `"`) != 2 || !strings.Contains(blankLine, "action") {
		t.Errorf("a blank id must still draw a well-formed node line: %q", blankLine)
	}
}

// T43 (R07, E39): a secret that sits across the cut point is redacted before the cut, so no part of it leaks.
func TestDrawSpecRedactsBeforeCuttingLongLabels(t *testing.T) {
	secret := specDiagramTestSecret()
	scanner := &specDiagramFakeSecretScanner{secret: secret}
	spec := specDiagramSpec([]designmodels.SpecNode{specDiagramNode(strings.Repeat("a", 52)+secret, "action", "")}, nil)

	result := specDiagramDraw(t, scanner, spec)

	if strings.Contains(result.Source, secret[:6]) {
		t.Errorf("part of the secret leaked through the cut:\n%s", result.Source)
	}
}
