package verify_test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	verify "harness_cli/internal/services/verify"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// labelEvalCaseIDPattern is the shape of every labelled case id: acceptance- and 12 lowercase hex characters.
var labelEvalCaseIDPattern = regexp.MustCompile(`^acceptance-[0-9a-f]{12}$`)

// labelEvalLoadSpec loads a spec text through the real S05 spec service.
func labelEvalLoadSpec(t *testing.T, specText string) *designmodels.WorkflowSpec {
	t.Helper()

	store := storage.NewMemoryFileStore()
	labelEvalWrite(t, store, designmodels.DefaultSpecPath, specText)
	spec, err := design.NewSpecService(designrepositories.NewSpecRepository(store), testutil.DiscardLogger()).GetSpec("")
	if err != nil {
		t.Fatalf("could not load the spec: %v", err)
	}
	return spec
}

// labelEvalSpecOf builds a small spec from nodes.
func labelEvalSpecOf(nodes ...designmodels.SpecNode) *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{Version: 1, ID: "small", Nodes: nodes}
}

// labelEvalNode builds one spec node with its kind and in bindings.
func labelEvalNode(nodeID string, kind string, inBindings map[string]string) designmodels.SpecNode {
	return designmodels.SpecNode{ID: nodeID, Kind: kind, In: inBindings}
}

// labelEvalInputRecord builds one node input record.
func labelEvalInputRecord(nodeID string, inputsHash string, status string, inputsJSON string) verifymodels.NodeInputRecord {
	record := verifymodels.NodeInputRecord{SchemaVersion: 1, RunID: labelEvalFireRunID, NodeID: nodeID, InputsHash: inputsHash, InputsStatus: status}
	if inputsJSON != "" {
		record.Inputs = json.RawMessage(inputsJSON)
	}
	return record
}

// T09 (R17; E14, finder E10, E12): canonical JSON sorts keys, redacts string values at every depth (not keys),
// keeps number literals exactly, does not escape unicode or HTML, and has no trailing newline.
func TestCanonicalJSONRedactsStringValuesAndKeepsNumbers(t *testing.T) {
	secret := labelEvalSecret()
	rawInput := `{"token":"` + secret + `","count":12345678901234567890,"nested":{"b":["x","` + secret + `"],"a":"é — 😕 <b>&"},"price":2.50,"` + secret + `":"plain"}`

	canonical, err := verify.CanonicalJSON(json.RawMessage(rawInput), shared.NewSecretScanner())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expected := `{"count":12345678901234567890,"nested":{"a":"é — 😕 <b>&","b":["x","[REDACTED]"]},"price":2.50,"` + secret + `":"plain","token":"[REDACTED]"}`
	if string(canonical) != expected {
		t.Errorf("unexpected canonical JSON:\n%s\nwant:\n%s", canonical, expected)
	}
	if !json.Valid(canonical) {
		t.Error("expected valid JSON")
	}
}

// T10 (R18): the case id and held-out flag are fixed for a fixed input, ids are acceptance- + 12 hex, and over 400
// inputs about one in four is held out.
func TestAcceptanceCaseIdentityIsStableAndSplitsOneInFour(t *testing.T) {
	visibleID, visibleHeldOut := verify.AcceptanceCaseIdentity("draft", []byte(labelEvalCanonicalDraftInput(labelEvalVisibleRowID)))
	heldOutID, heldOutHeldOut := verify.AcceptanceCaseIdentity("draft", []byte(labelEvalCanonicalDraftInput(labelEvalHeldOutRowID)))
	heldOutCount := 0
	seenIDs := map[string]bool{}
	for index := 0; index < 400; index++ {
		caseID, heldOut := verify.AcceptanceCaseIdentity("draft", []byte(fmt.Sprintf(`{"row":{"row_id":"g%d"}}`, index)))
		if !labelEvalCaseIDPattern.MatchString(caseID) {
			t.Fatalf("unexpected id shape %q", caseID)
		}
		seenIDs[caseID] = true
		if heldOut {
			heldOutCount++
		}
	}

	if visibleID != "acceptance-e6cd6b650580" || visibleHeldOut {
		t.Errorf("expected acceptance-e6cd6b650580 visible, got %s held out %v", visibleID, visibleHeldOut)
	}
	if heldOutID != "acceptance-b0f55b893792" || !heldOutHeldOut {
		t.Errorf("expected acceptance-b0f55b893792 held out, got %s held out %v", heldOutID, heldOutHeldOut)
	}
	if heldOutCount < 60 || heldOutCount > 140 {
		t.Errorf("expected a held-out share between 15%% and 35%%, got %d of 400", heldOutCount)
	}
	if len(seenIDs) != 400 {
		t.Errorf("expected 400 distinct ids, got %d", len(seenIDs))
	}
}

// T11 (R14; E07, E08, E09, finder E29, E30): the target is the producer when it is an llm node, else the first
// upstream level through in bindings that holds an llm node; ties are ambiguous, and cycles, literals and
// self-bindings end the walk.
func TestFindTargetLLMNodeWalksInBindingsUpstream(t *testing.T) {
	xPostingSpec := labelEvalLoadSpec(t, labelEvalXPostingSpec(t))
	testCases := []struct {
		name           string
		spec           *designmodels.WorkflowSpec
		producerID     string
		expectedTarget string
		expectedReason string
	}{
		{name: "an llm producer is its own target", spec: xPostingSpec, producerID: "draft", expectedTarget: "draft"},
		{name: "publish finds draft (E07)", spec: xPostingSpec, producerID: "publish", expectedTarget: "draft"},
		{name: "guard finds draft", spec: xPostingSpec, producerID: "guard", expectedTarget: "draft"},
		{name: "record finds draft two levels up", spec: xPostingSpec, producerID: "record", expectedTarget: "draft"},
		{name: "next_post has nothing upstream (E09)", spec: xPostingSpec, producerID: "next_post", expectedReason: verifymodels.LabelSkipNoLLMNode},
		{name: "a producer not in the spec", spec: xPostingSpec, producerID: "post_v1", expectedReason: verifymodels.LabelSkipNodeNotInSpec},
		{
			name: "two llm nodes on one level are ambiguous (E08)",
			spec: labelEvalSpecOf(labelEvalNode("a", designmodels.NodeKindLLM, nil), labelEvalNode("b", designmodels.NodeKindLLM, nil),
				labelEvalNode("merge", designmodels.NodeKindAction, map[string]string{"x": "a.out", "y": "b.out.text"})),
			producerID:     "merge",
			expectedReason: verifymodels.LabelSkipAmbiguousLLMNode,
		},
		{
			name: "only a trigger and a transform upstream (E09)",
			spec: labelEvalSpecOf(labelEvalNode("source", designmodels.NodeKindTrigger, nil),
				labelEvalNode("shape", designmodels.NodeKindTransform, map[string]string{"raw": "source.out"}),
				labelEvalNode("send", designmodels.NodeKindAction, map[string]string{"body": "shape.out.text"})),
			producerID:     "send",
			expectedReason: verifymodels.LabelSkipNoLLMNode,
		},
		{
			name: "the nearest level with an llm node wins",
			spec: labelEvalSpecOf(labelEvalNode("far", designmodels.NodeKindLLM, nil),
				labelEvalNode("mid", designmodels.NodeKindTransform, map[string]string{"a": "far.out"}),
				labelEvalNode("near", designmodels.NodeKindLLM, nil),
				labelEvalNode("top", designmodels.NodeKindAction, map[string]string{"a": "mid.out", "b": "near.out.text"})),
			producerID:     "top",
			expectedTarget: "near",
		},
		{
			name: "an agent producer is not an llm target (finder E30)",
			spec: labelEvalSpecOf(labelEvalNode("helper", designmodels.NodeKindAgent, nil),
				labelEvalNode("send", designmodels.NodeKindAction, map[string]string{"body": "helper.out"})),
			producerID:     "send",
			expectedReason: verifymodels.LabelSkipNoLLMNode,
		},
		{
			name: "a cycle ends",
			spec: labelEvalSpecOf(labelEvalNode("p", designmodels.NodeKindAction, map[string]string{"x": "q.out"}),
				labelEvalNode("q", designmodels.NodeKindTransform, map[string]string{"y": "p.out"})),
			producerID:     "p",
			expectedReason: verifymodels.LabelSkipNoLLMNode,
		},
		{
			name:           "a literal binding is not a node (finder E29)",
			spec:           labelEvalSpecOf(labelEvalNode("n", designmodels.NodeKindAction, map[string]string{"x": "hello"})),
			producerID:     "n",
			expectedReason: verifymodels.LabelSkipNoLLMNode,
		},
		{
			name:           "a self-binding ends (finder E29)",
			spec:           labelEvalSpecOf(labelEvalNode("s", designmodels.NodeKindAction, map[string]string{"x": "s.out"})),
			producerID:     "s",
			expectedReason: verifymodels.LabelSkipNoLLMNode,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			target, reason := verify.FindTargetLLMNode(testCase.spec, testCase.producerID)

			if target != testCase.expectedTarget || reason != testCase.expectedReason {
				t.Errorf("expected (%q, %q), got (%q, %q)", testCase.expectedTarget, testCase.expectedReason, target, reason)
			}
		})
	}
}

// T12 (R16; E11, E12, finder E13): the target's records give one input, or a skip reason.
func TestPickNodeInputSkipsMissingAmbiguousAndUnavailableInputs(t *testing.T) {
	firstHash := strings.Repeat("a", 64)
	secondHash := strings.Repeat("b", 64)
	recorded := verifymodels.NodeInputStatusRecorded
	testCases := []struct {
		name           string
		records        []verifymodels.NodeInputRecord
		expectedInput  string
		expectedReason string
	}{
		{name: "one record", records: []verifymodels.NodeInputRecord{labelEvalInputRecord("publish", secondHash, recorded, `{"text":"t"}`), labelEvalInputRecord("draft", firstHash, recorded, `{"a":1}`)}, expectedInput: `{"a":1}`},
		{name: "no record of the target (E10)", records: []verifymodels.NodeInputRecord{labelEvalInputRecord("publish", firstHash, recorded, `{"text":"t"}`)}, expectedReason: verifymodels.LabelSkipNoRecordedInput},
		{name: "two hashes (E11 fan-out)", records: []verifymodels.NodeInputRecord{labelEvalInputRecord("draft", firstHash, recorded, `{"a":1}`), labelEvalInputRecord("draft", secondHash, recorded, `{"a":2}`)}, expectedReason: verifymodels.LabelSkipAmbiguousInput},
		{name: "the same hash twice uses the first (E11 restart)", records: []verifymodels.NodeInputRecord{labelEvalInputRecord("draft", firstHash, recorded, `{"a":1}`), labelEvalInputRecord("draft", firstHash, recorded, `{"a":2}`)}, expectedInput: `{"a":1}`},
		{name: "truncated (E12)", records: []verifymodels.NodeInputRecord{labelEvalInputRecord("draft", firstHash, verifymodels.NodeInputStatusTruncated, "")}, expectedReason: verifymodels.LabelSkipInputUnavailable},
		{name: "unserializable (E12)", records: []verifymodels.NodeInputRecord{labelEvalInputRecord("draft", firstHash, verifymodels.NodeInputStatusUnserializable, "")}, expectedReason: verifymodels.LabelSkipInputUnavailable},
		{name: "an array input", records: []verifymodels.NodeInputRecord{labelEvalInputRecord("draft", firstHash, recorded, `[1,2]`)}, expectedReason: verifymodels.LabelSkipInputNotObject},
		{name: "a null input (finder E13)", records: []verifymodels.NodeInputRecord{labelEvalInputRecord("draft", firstHash, recorded, `null`)}, expectedReason: verifymodels.LabelSkipInputNotObject},
		{name: "a string input (finder E13)", records: []verifymodels.NodeInputRecord{labelEvalInputRecord("draft", firstHash, recorded, `"text"`)}, expectedReason: verifymodels.LabelSkipInputNotObject},
		{name: "recorded without inputs (finder E13)", records: []verifymodels.NodeInputRecord{labelEvalInputRecord("draft", firstHash, recorded, "")}, expectedReason: verifymodels.LabelSkipInputNotObject},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			input, reason := verify.PickNodeInput(testCase.records, "draft")

			if string(input) != testCase.expectedInput || reason != testCase.expectedReason {
				t.Errorf("expected (%q, %q), got (%q, %q)", testCase.expectedInput, testCase.expectedReason, input, reason)
			}
		})
	}
}

// T13 (R19; E26, E35): a labelled case gets its category, source, expectation and label block; long reasons are
// cut to 500 runes in the expectation only; secrets are redacted again.
func TestBuildLabelledCaseSetsCategorySourceExpectationAndLabel(t *testing.T) {
	visibleInput := labelEvalCanonicalDraftInput(labelEvalVisibleRowID)

	t.Run("a rejected representative output", func(t *testing.T) {
		label := labelEvalLabel("S05", labelEvalFireRunID)

		evalCase := verify.BuildLabelledCase(label, "draft", []byte(visibleInput), shared.NewSecretScanner())

		expectedID, _ := labelEvalExpectedIdentity("draft", visibleInput)
		if evalCase.SchemaVersion != 1 || evalCase.ID != expectedID || evalCase.NodeID != "draft" || evalCase.HeldOut {
			t.Errorf("unexpected identity fields %+v", evalCase)
		}
		if evalCase.Category != verifymodels.EvalCategoryGolden || evalCase.Source != verifymodels.EvalSourceUserExample || string(evalCase.Input) != visibleInput {
			t.Errorf("unexpected category, source or input %+v", evalCase)
		}
		if evalCase.Expectation != "User rejected this output: "+labelEvalRejectReason+"\nOutput shown: "+labelEvalShownOutput {
			t.Errorf("unexpected expectation %q", evalCase.Expectation)
		}
		expectedLabel := verifymodels.EvalCaseLabel{SimulationRunID: labelEvalSimulationRunID, Session: 1, SampleID: "S05", OutputID: "ledger:9",
			FireRunID: labelEvalFireRunID, ProducerNodeID: "publish", Verdict: "fail", Reason: labelEvalRejectReason, LabeledAt: testutil.FixedTime}
		if evalCase.Label == nil || fmt.Sprint(*evalCase.Label) != fmt.Sprint(expectedLabel) {
			t.Errorf("expected label %+v, got %+v", expectedLabel, evalCase.Label)
		}
	})

	t.Run("an accepted edge output without an output text", func(t *testing.T) {
		label := labelEvalLabel("S11", labelEvalFireRunID)
		label.Kind = verifymodels.AcceptanceSampleKindEdge
		label.Verdict = verifymodels.AcceptanceVerdictPass
		label.Accepted = true
		label.Reason = "looks right"
		label.Output = ""

		evalCase := verify.BuildLabelledCase(label, "draft", []byte(visibleInput), shared.NewSecretScanner())

		if evalCase.Category != verifymodels.EvalCategoryBoundary || evalCase.Expectation != "User accepted this output: looks right" {
			t.Errorf("unexpected category %q or expectation %q", evalCase.Category, evalCase.Expectation)
		}
	})

	t.Run("a held-out input", func(t *testing.T) {
		evalCase := verify.BuildLabelledCase(labelEvalLabel("S05", labelEvalFireRunID), "draft", []byte(labelEvalCanonicalDraftInput(labelEvalHeldOutRowID)), shared.NewSecretScanner())

		if !evalCase.HeldOut || evalCase.ID != "acceptance-b0f55b893792" {
			t.Errorf("expected acceptance-b0f55b893792 held out, got %s held out %v", evalCase.ID, evalCase.HeldOut)
		}
	})

	t.Run("a 700-rune unicode reason (E26)", func(t *testing.T) {
		longReason := []rune(strings.Repeat("trop formel — 😕 ", 60))[:700]
		label := labelEvalLabel("S05", labelEvalFireRunID)
		label.Reason = string(longReason)
		label.Output = ""

		evalCase := verify.BuildLabelledCase(label, "draft", []byte(visibleInput), shared.NewSecretScanner())

		if evalCase.Expectation != "User rejected this output: "+string(longReason[:500])+" … (truncated)" {
			t.Errorf("expected the reason cut to 500 runes, got %d runes", utf8.RuneCountInString(evalCase.Expectation))
		}
		if evalCase.Label == nil || evalCase.Label.Reason != string(longReason) {
			t.Error("expected label.reason kept whole")
		}
		encoded, err := json.Marshal(evalCase)
		if err != nil {
			t.Fatalf("could not encode the case: %v", err)
		}
		if strings.Contains(string(encoded), `\u`) || !strings.Contains(string(encoded), "trop formel — 😕") {
			t.Error("expected the unicode kept as is, without \\u escapes")
		}
	})

	t.Run("a secret the earlier scan missed is redacted again (E35)", func(t *testing.T) {
		label := labelEvalLabel("S05", labelEvalFireRunID)
		label.Reason = "uses key " + labelEvalSecret()
		label.Output = `{"text":"` + labelEvalSecret() + `"}`

		evalCase := verify.BuildLabelledCase(label, "draft", []byte(visibleInput), shared.NewSecretScanner())

		if evalCase.Label == nil {
			t.Fatal("expected a label block")
		}
		if strings.Contains(evalCase.Expectation, labelEvalSecret()) || strings.Contains(evalCase.Label.Reason, labelEvalSecret()) {
			t.Errorf("secret left in the case: %q / %q", evalCase.Expectation, evalCase.Label.Reason)
		}
		if evalCase.Label.Reason != "uses key "+shared.RedactionMarker || !strings.Contains(evalCase.Expectation, shared.RedactionMarker) {
			t.Errorf("expected the redaction marker, got %q / %q", evalCase.Expectation, evalCase.Label.Reason)
		}
	})
}

// T42 (§4.5; finder E08): the 500-rune cut is exact at the boundary and counts an emoji as one rune.
func TestBuildLabelledCaseCutsReasonAndOutputAtExactly500Runes(t *testing.T) {
	visibleInput := []byte(labelEvalCanonicalDraftInput(labelEvalVisibleRowID))
	testCases := []struct {
		name                string
		reason              string
		output              string
		expectedExpectation string
	}{
		{name: "500 runes are kept whole", reason: strings.Repeat("é", 500), expectedExpectation: "User rejected this output: " + strings.Repeat("é", 500)},
		{name: "501 runes are cut to 500", reason: strings.Repeat("é", 501), expectedExpectation: "User rejected this output: " + strings.Repeat("é", 500) + " … (truncated)"},
		{name: "emoji count as one rune each", reason: strings.Repeat("😕", 501), expectedExpectation: "User rejected this output: " + strings.Repeat("😕", 500) + " … (truncated)"},
		{name: "the output is cut on its own", reason: "no", output: strings.Repeat("o", 501), expectedExpectation: "User rejected this output: no\nOutput shown: " + strings.Repeat("o", 500) + " … (truncated)"},
		{name: "a 500-rune output is kept whole", reason: "no", output: strings.Repeat("o", 500), expectedExpectation: "User rejected this output: no\nOutput shown: " + strings.Repeat("o", 500)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			label := labelEvalLabel("S05", labelEvalFireRunID)
			label.Reason = testCase.reason
			label.Output = testCase.output

			evalCase := verify.BuildLabelledCase(label, "draft", visibleInput, shared.NewSecretScanner())

			if evalCase.Expectation != testCase.expectedExpectation {
				t.Errorf("unexpected expectation of %d runes", utf8.RuneCountInString(evalCase.Expectation))
			}
			if !utf8.ValidString(evalCase.Expectation) {
				t.Error("expected valid UTF-8")
			}
		})
	}
}

// T45 (R21; E16, finder E37): the eval set path is verify.eval_set or evals/<id>/cases.jsonl; an absolute path, a
// ".." element or a name not ending in .jsonl is ErrInvalidInput (exit 2).
func TestEvalSetPathForNodeAcceptsAndRefusesPathForms(t *testing.T) {
	acceptedCases := []struct {
		name         string
		evalSet      string
		expectedPath string
	}{
		{name: "unset uses the default", evalSet: "", expectedPath: labelEvalDefaultVisiblePath},
		{name: "the spec's path", evalSet: labelEvalVisiblePath, expectedPath: labelEvalVisiblePath},
		{name: "two dots inside a name", evalSet: "tests/a..b.jsonl", expectedPath: "tests/a..b.jsonl"},
		{name: "a path with spaces", evalSet: "my evals/draft cases.jsonl", expectedPath: "my evals/draft cases.jsonl"},
	}
	for _, acceptedCase := range acceptedCases {
		t.Run(acceptedCase.name, func(t *testing.T) {
			node := labelEvalNode("draft", designmodels.NodeKindLLM, nil)
			node.Verify.Evals = acceptedCase.evalSet

			path, err := verify.EvalSetPathForNode(node)

			if err != nil || path != acceptedCase.expectedPath {
				t.Errorf("expected %q, got %q and %v", acceptedCase.expectedPath, path, err)
			}
		})
	}

	for _, refusedPath := range []string{"../x.jsonl", "tests/../../x.jsonl", "/abs/x.jsonl", "tests/x.JSONL", "tests/x.json"} {
		t.Run("refuses "+refusedPath, func(t *testing.T) {
			node := labelEvalNode("draft", designmodels.NodeKindLLM, nil)
			node.Verify.Evals = refusedPath

			_, err := verify.EvalSetPathForNode(node)

			var invalidError *sharederrors.ErrInvalidInput
			labelEvalRequireAs(t, err, &invalidError)
			if invalidError.Field != "nodes.draft.verify.eval_set" {
				t.Errorf("expected field nodes.draft.verify.eval_set, got %q", invalidError.Field)
			}
			requireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
		})
	}
}
