package build_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	agentsdk "harness_cli/compile-target/agent-sdk"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// agentSDKNotAllowedReasonOf is the §4.4 reason for a tool name outside the allowed set.
func agentSDKNotAllowedReasonOf(toolName string) string {
	return `tool "` + toolName + `" is not allowed; use Edit, Glob, Grep, NotebookEdit, Read, WebFetch, WebSearch, Write or mcp:<connector>/<operation>`
}

// agentSDKMCPGrammarReason is the §4.4 reason for an mcp tool that breaks the grammar.
const agentSDKMCPGrammarReason = `mcp tool must look like mcp:<connector>/<operation> with connector [a-z0-9][a-z0-9-]* and operation [A-Za-z0-9][A-Za-z0-9_-]*, without "__"`

// agentSDKCompileForRefusal compiles a spec on the small templates and returns the store and the error.
func agentSDKCompileForRefusal(t *testing.T, spec *designmodels.WorkflowSpec) (*typeScriptTargetRecordingStore, error) {
	t.Helper()

	outputStore := newTypeScriptTargetRecordingStore()
	_, err := newAgentSDKTargetForTest(t, agentSDKSmallTemplates()).Compile(spec, agentSDKJobSearchIntent(), outputStore)
	return outputStore, err
}

// T03 (R02, E01–E04): a spec that is not one agent node plus at most one trigger node is refused; the store stays empty.
func TestAgentSDKTargetRefusesSpecsThatAreNotOneAgentNode(t *testing.T) {
	agentNode := func(identifier string) designmodels.SpecNode {
		return designmodels.SpecNode{ID: identifier, Kind: designmodels.NodeKindAgent, Effects: designmodels.NodeEffectRead, Tools: []string{"Read"}, StepCap: 3}
	}
	testCases := []struct {
		name           string
		nodes          []designmodels.SpecNode
		expectedNode   string
		expectedField  string
		expectedReason string
	}{
		{name: "no agent node", nodes: []designmodels.SpecNode{{ID: "daily", Kind: designmodels.NodeKindTrigger}, {ID: "draft", Kind: designmodels.NodeKindLLM}},
			expectedNode: "nodes", expectedField: "kind", expectedReason: "the agent-sdk target needs exactly one agent node; found 0"},
		{name: "two agent nodes", nodes: []designmodels.SpecNode{agentNode("one"), agentNode("two")},
			expectedNode: "nodes", expectedField: "kind", expectedReason: "the agent-sdk target needs exactly one agent node; found 2"},
		{name: "an llm node beside the agent", nodes: []designmodels.SpecNode{agentNode("one"), {ID: "draft", Kind: designmodels.NodeKindLLM}},
			expectedNode: "draft", expectedField: "kind", expectedReason: `the agent-sdk target compiles one agent node and at most one trigger node; node kind is "llm"; use --target typescript`},
		{name: "a transform node beside the agent", nodes: []designmodels.SpecNode{{ID: "shape", Kind: designmodels.NodeKindTransform}, agentNode("one")},
			expectedNode: "shape", expectedField: "kind", expectedReason: `the agent-sdk target compiles one agent node and at most one trigger node; node kind is "transform"; use --target typescript`},
		{name: "two trigger nodes", nodes: []designmodels.SpecNode{{ID: "first", Kind: designmodels.NodeKindTrigger}, agentNode("one"), {ID: "second", Kind: designmodels.NodeKindTrigger}},
			expectedNode: "second", expectedField: "kind", expectedReason: "the agent-sdk target allows at most one trigger node"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := newAgentSDKJobSearchSpec()
			spec.Nodes = testCase.nodes
			spec.Edges = nil

			outputStore, err := agentSDKCompileForRefusal(t, spec)

			typeScriptTargetExpectUnsupported(t, err, testCase.expectedNode, testCase.expectedField, testCase.expectedReason)
			typeScriptTargetExpectNothingWritten(t, outputStore)
		})
	}
}

// T04 (R03, E05): only the edge [trigger, agent] is accepted; every other edge is refused with field edges.
func TestAgentSDKTargetAcceptsOnlyTheTriggerToAgentEdge(t *testing.T) {
	testCases := []struct {
		name           string
		changeSpec     func(spec *designmodels.WorkflowSpec)
		expectedReason string
	}{
		{name: "reversed edge", changeSpec: func(spec *designmodels.WorkflowSpec) { spec.Edges = [][2]string{{"find_jobs", "daily"}} },
			expectedReason: "the only edge allowed is [daily, find_jobs]"},
		{name: "an edge to a missing node", changeSpec: func(spec *designmodels.WorkflowSpec) { spec.Edges = [][2]string{{"daily", "ghost"}} },
			expectedReason: "the only edge allowed is [daily, find_jobs]"},
		{name: "the edge twice", changeSpec: func(spec *designmodels.WorkflowSpec) {
			spec.Edges = [][2]string{{"daily", "find_jobs"}, {"daily", "find_jobs"}}
		},
			expectedReason: "the only edge allowed is [daily, find_jobs]"},
		{name: "an edge with no trigger node", changeSpec: func(spec *designmodels.WorkflowSpec) {
			spec.Nodes = spec.Nodes[1:]
			spec.Nodes[0].In = nil
			spec.Edges = [][2]string{{"find_jobs", "find_jobs"}}
		}, expectedReason: "the agent-sdk target allows no edges"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := newAgentSDKJobSearchSpec()
			testCase.changeSpec(spec)

			outputStore, err := agentSDKCompileForRefusal(t, spec)

			typeScriptTargetExpectUnsupported(t, err, "edges", "edges", testCase.expectedReason)
			typeScriptTargetExpectNothingWritten(t, outputStore)
		})
	}
	t.Run("the one allowed edge and an agent alone with no edges", func(t *testing.T) {
		aloneSpec := newAgentSDKJobSearchSpec()
		aloneSpec.Nodes = aloneSpec.Nodes[1:]
		aloneSpec.Nodes[0].In = nil
		aloneSpec.Edges = nil

		for _, spec := range []*designmodels.WorkflowSpec{newAgentSDKJobSearchSpec(), aloneSpec} {
			if _, err := agentSDKCompileForRefusal(t, spec); err != nil {
				t.Errorf("expected the spec to compile, got %v", err)
			}
		}
	})
}

// T05 (R04, E06): each of the seven fields the target cannot compile is refused by name.
func TestAgentSDKTargetRefusesFieldsItCannotCompile(t *testing.T) {
	testCases := []struct {
		field      string
		changeNode func(node *designmodels.SpecNode)
	}{
		{field: "uses", changeNode: func(node *designmodels.SpecNode) { node.Uses = "mcp:x/y" }},
		{field: "retry", changeNode: func(node *designmodels.SpecNode) { node.Retry = &designmodels.RetryPolicy{On: []string{"429"}, Max: 2} }},
		{field: "idempotency_key", changeNode: func(node *designmodels.SpecNode) { node.IdempotencyKey = "sha256(run_id)" }},
		{field: "replay", changeNode: func(node *designmodels.SpecNode) { node.Replay = designmodels.NodeReplayUnsafe }},
		{field: "human", changeNode: func(node *designmodels.SpecNode) {
			node.Human = &designmodels.HumanGate{Channel: "email", Timeout: "1h"}
		}},
		{field: "rules", changeNode: func(node *designmodels.SpecNode) { node.Rules = []string{"non_empty"} }},
		{field: "on_fail", changeNode: func(node *designmodels.SpecNode) { node.OnFail = "stop" }},
	}
	for _, testCase := range testCases {
		t.Run(testCase.field, func(t *testing.T) {
			spec := newAgentSDKJobSearchSpec()
			testCase.changeNode(&spec.Nodes[1])

			outputStore, err := agentSDKCompileForRefusal(t, spec)

			typeScriptTargetExpectUnsupported(t, err, "find_jobs", testCase.field, "field "+testCase.field+" cannot be compiled by the agent-sdk target")
			typeScriptTargetExpectNothingWritten(t, outputStore)
		})
	}
}

// T06 (R05, E07–E10, E12): built-in and mcp tool names map to SDK names; bad names are refused.
func TestMapAgentToolsMapsBuiltinAndMCPToolNames(t *testing.T) {
	t.Run("mixed tools keep spec order and sort the connectors", func(t *testing.T) {
		node := designmodels.SpecNode{ID: "find_jobs", Kind: designmodels.NodeKindAgent, Effects: designmodels.NodeEffectRead,
			Tools: []string{"WebSearch", "mcp:job-feed/list_postings", "Read", "mcp:crm/get-1", "mcp:job-feed/other"}}

		toolSet, err := agentsdk.MapAgentTools(node)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		expected := types.AgentToolSet{
			BuiltinTools:  []string{"WebSearch", "Read"},
			AllowedTools:  []string{"WebSearch", "mcp__job-feed__list_postings", "Read", "mcp__crm__get-1", "mcp__job-feed__other"},
			SpecTools:     node.Tools,
			MCPConnectors: []string{"crm", "job-feed"},
		}
		if !reflect.DeepEqual(toolSet, expected) {
			t.Errorf("expected %+v, got %+v", expected, toolSet)
		}
	})
	t.Run("only mcp tools leave the built-in list empty", func(t *testing.T) {
		node := designmodels.SpecNode{ID: "find_jobs", Kind: designmodels.NodeKindAgent, Effects: designmodels.NodeEffectRead, Tools: []string{"mcp:job-feed/list_postings"}}

		toolSet, err := agentsdk.MapAgentTools(node)

		if err != nil || toolSet.BuiltinTools == nil || len(toolSet.BuiltinTools) != 0 {
			t.Errorf("expected an empty non-nil BuiltinTools, got %#v and %v", toolSet.BuiltinTools, err)
		}
	})
	refusals := []struct {
		tools  []string
		reason string
	}{
		{tools: []string{"Bash"}, reason: agentSDKNotAllowedReasonOf("Bash")},
		{tools: []string{"Agent"}, reason: agentSDKNotAllowedReasonOf("Agent")},
		{tools: []string{"read"}, reason: agentSDKNotAllowedReasonOf("read")},
		{tools: []string{"mcp:job.feed/list"}, reason: agentSDKMCPGrammarReason},
		{tools: []string{"mcp:job__feed/list"}, reason: agentSDKMCPGrammarReason},
		{tools: []string{"mcp:jobs/list__all"}, reason: agentSDKMCPGrammarReason},
		{tools: []string{"mcp:jobs"}, reason: agentSDKMCPGrammarReason},
		{tools: []string{"mcp:/list"}, reason: agentSDKMCPGrammarReason},
		{tools: []string{"Read", "Read"}, reason: `tool "Read" is listed twice`},
	}
	for _, refusal := range refusals {
		t.Run(refusal.tools[0], func(t *testing.T) {
			node := designmodels.SpecNode{ID: "find_jobs", Kind: designmodels.NodeKindAgent, Effects: designmodels.NodeEffectRead, Tools: refusal.tools}

			_, err := agentsdk.MapAgentTools(node)

			typeScriptTargetExpectUnsupported(t, err, "find_jobs", "tools", refusal.reason)
		})
	}
}

// T07 (R06, E11): Write, Edit and NotebookEdit need effects write or external_write.
func TestAgentSDKTargetRequiresWriteEffectsForFileChangingTools(t *testing.T) {
	for _, toolName := range []string{"Write", "Edit", "NotebookEdit"} {
		for _, effects := range []string{designmodels.NodeEffectNone, designmodels.NodeEffectRead, "", designmodels.NodeEffectWrite, designmodels.NodeEffectExternalWrite} {
			t.Run(toolName+" with effects "+effects, func(t *testing.T) {
				node := designmodels.SpecNode{ID: "find_jobs", Kind: designmodels.NodeKindAgent, Effects: effects, Tools: []string{"Read", toolName}}

				_, err := agentsdk.MapAgentTools(node)

				if effects == designmodels.NodeEffectWrite || effects == designmodels.NodeEffectExternalWrite {
					if err != nil {
						t.Errorf("expected %s to be accepted with effects %s, got %v", toolName, effects, err)
					}
					return
				}
				typeScriptTargetExpectUnsupported(t, err, "find_jobs", "effects", `tool "`+toolName+`" changes files, so effects must be write or external_write`)
			})
		}
	}
}

// T08 (R07, E13): max_turns is step_cap + 1.
func TestAgentDefinitionSetsMaxTurnsToStepCapPlusOne(t *testing.T) {
	testCases := []struct {
		name             string
		spec             *designmodels.WorkflowSpec
		expectedStepCap  int
		expectedMaxTurns int
	}{
		{name: "twelve steps", spec: newAgentSDKJobSearchSpec(), expectedStepCap: 12, expectedMaxTurns: 13},
		{name: "one step", spec: newAgentSDKMinimalSpec(), expectedStepCap: 1, expectedMaxTurns: 2},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			definition, err := agentsdk.BuildAgentDefinition(testCase.spec, agentSDKJobSearchIntent(), typeScriptTargetTestHash)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if definition.StepCap != testCase.expectedStepCap || definition.MaxTurns != testCase.expectedMaxTurns {
				t.Errorf("expected %d and %d, got %d and %d", testCase.expectedStepCap, testCase.expectedMaxTurns, definition.StepCap, definition.MaxTurns)
			}
		})
	}
}

// agentSDKJSONOf marshals a value and decodes it again, so tests compare plain JSON values.
func agentSDKJSONOf(t *testing.T, value any) any {
	t.Helper()

	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("could not encode: %v", err)
	}
	var decoded any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("could not decode: %v", err)
	}
	return decoded
}

// T09 (R08, E14): the output schema is strict JSON Schema, or the spec is refused, or the key is absent.
func TestAgentOutputSchemaIsStrictJSONSchemaOrRefused(t *testing.T) {
	t.Run("nested objects and array items are strict", func(t *testing.T) {
		spec := newAgentSDKJobSearchSpec()

		schema, err := agentsdk.AgentOutputSchema(spec, spec.Nodes[1])

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		decoded := agentSDKJSONOf(t, schema).(map[string]any)
		if decoded["type"] != "object" || !isJSONFalse(decoded["additionalProperties"]) {
			t.Errorf("expected a strict object, got %v", decoded)
		}
		jobs := decoded["properties"].(map[string]any)["jobs"].(map[string]any)
		item := jobs["items"].(map[string]any)
		if !isJSONFalse(item["additionalProperties"]) {
			t.Errorf("expected array item objects to be strict, got %v", item)
		}
	})
	t.Run("a blank schema name gives no schema", func(t *testing.T) {
		spec := newAgentSDKMinimalSpec()

		schema, err := agentsdk.AgentOutputSchema(spec, spec.Nodes[0])

		if err != nil || schema != nil {
			t.Errorf("expected no schema and no error, got %v and %v", schema, err)
		}
	})
	t.Run("a missing schema is refused", func(t *testing.T) {
		spec := newAgentSDKJobSearchSpec()
		spec.Schemas = nil

		_, err := agentsdk.AgentOutputSchema(spec, spec.Nodes[1])

		typeScriptTargetExpectUnsupported(t, err, "find_jobs", "out.schema", `agent output schema "JobShortlist" must exist and be an object`)
	})
	t.Run("an array schema is refused", func(t *testing.T) {
		spec := newAgentSDKJobSearchSpec()
		spec.Schemas["JobShortlist"] = designmodels.JSONSchemaSubset{Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "string"}}

		_, err := agentsdk.AgentOutputSchema(spec, spec.Nodes[1])

		typeScriptTargetExpectUnsupported(t, err, "find_jobs", "out.schema", `agent output schema "JobShortlist" must exist and be an object`)
	})
}

// T10 (R09, E15): only <trigger>.out and <trigger>.out.fired_at bind.
func TestMapAgentInputsAcceptsOnlyTriggerBindings(t *testing.T) {
	const expectedReason = "an agent input must bind the trigger node as daily.out or daily.out.fired_at"
	accepted := []struct {
		binding  string
		expected types.AgentInputBinding
	}{
		{binding: "daily.out.fired_at", expected: types.AgentInputBinding{Node: "daily", Field: "fired_at"}},
		{binding: "daily.out", expected: types.AgentInputBinding{Node: "daily"}},
	}
	for _, testCase := range accepted {
		t.Run(testCase.binding, func(t *testing.T) {
			node := designmodels.SpecNode{ID: "find_jobs", Kind: designmodels.NodeKindAgent, In: map[string]string{"when": testCase.binding}}

			bindings, err := agentsdk.MapAgentInputs(node, "daily")

			if err != nil || !reflect.DeepEqual(bindings, map[string]types.AgentInputBinding{"when": testCase.expected}) {
				t.Errorf("expected %+v, got %+v and %v", testCase.expected, bindings, err)
			}
		})
	}
	for _, binding := range []string{"daily.out.other", "other.out", "daily", "daily.out.fired_at.x", ""} {
		t.Run("refuses "+binding, func(t *testing.T) {
			node := designmodels.SpecNode{ID: "find_jobs", Kind: designmodels.NodeKindAgent, In: map[string]string{"when": binding}}

			_, err := agentsdk.MapAgentInputs(node, "daily")

			typeScriptTargetExpectUnsupported(t, err, "find_jobs", "in", expectedReason)
		})
	}
}

// T49 (R09, E12): several bindings come out sorted by input name in the JSON; no bindings give an empty, non-nil map.
func TestAgentDefinitionInputsAreSortedAndNeverNil(t *testing.T) {
	spec := newAgentSDKJobSearchSpec()
	spec.Nodes[1].In = map[string]string{"zeta": "daily.out", "alpha": "daily.out.fired_at", "mid": "daily.out"}
	definition, err := agentsdk.BuildAgentDefinition(spec, agentSDKJobSearchIntent(), typeScriptTargetTestHash)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	encoded := requireMarshalJSON(t, definition)
	emptySpec := newAgentSDKMinimalSpec()
	emptyDefinition, emptyError := agentsdk.BuildAgentDefinition(emptySpec, agentSDKJobSearchIntent(), typeScriptTargetTestHash)

	expectedInputs := `"inputs":{"alpha":{"node":"daily","field":"fired_at"},"mid":{"node":"daily"},"zeta":{"node":"daily"}}`
	if !strings.Contains(string(encoded), expectedInputs) {
		t.Errorf("expected %s in %s", expectedInputs, encoded)
	}
	if emptyError != nil || emptyDefinition.Inputs == nil || len(emptyDefinition.Inputs) != 0 {
		t.Errorf("expected empty non-nil inputs, got %#v and %v", emptyDefinition.Inputs, emptyError)
	}
}

// T11 (R10, E16): timeout becomes whole milliseconds, blank stays absent, bad values are refused.
func TestAgentTimeoutBecomesMillisecondsOrIsRefused(t *testing.T) {
	accepted := []struct {
		timeout  string
		expected int64
	}{
		{timeout: "10m", expected: 600000},
		{timeout: "1s", expected: 1000},
		{timeout: "", expected: 0},
		{timeout: "500us", expected: 1}, // D-new: a positive duration below one millisecond rounds up, so a timeout never turns into none
	}
	for _, testCase := range accepted {
		t.Run("accepts "+testCase.timeout, func(t *testing.T) {
			milliseconds, err := agentsdk.AgentTimeoutMilliseconds(designmodels.SpecNode{ID: "find_jobs", Timeout: testCase.timeout})

			if err != nil || milliseconds != testCase.expected {
				t.Errorf("expected %d, got %d and %v", testCase.expected, milliseconds, err)
			}
		})
	}
	for _, timeout := range []string{"-5s", "soon", "0s", "0", "10"} {
		t.Run("refuses "+timeout, func(t *testing.T) {
			_, err := agentsdk.AgentTimeoutMilliseconds(designmodels.SpecNode{ID: "find_jobs", Timeout: timeout})

			typeScriptTargetExpectUnsupported(t, err, "find_jobs", "timeout", "timeout must be a positive Go duration")
		})
	}
	t.Run("a blank timeout leaves timeout_ms out of the JSON", func(t *testing.T) {
		definition, err := agentsdk.BuildAgentDefinition(newAgentSDKMinimalSpec(), agentSDKJobSearchIntent(), typeScriptTargetTestHash)
		encoded := requireMarshalJSON(t, definition)

		if err != nil || strings.Contains(string(encoded), "timeout_ms") {
			t.Errorf("expected no timeout_ms, got %s and %v", encoded, err)
		}
	})
}

// T12 (R11, E17, E18): the time zone comes from the spec trigger, else the intent; none is refused for schedule and poll.
func TestAgentTriggerTakesTheTimeZoneFromSpecOrIntent(t *testing.T) {
	scheduleSpec := func(timeZone string) *designmodels.WorkflowSpec {
		spec := newAgentSDKJobSearchSpec()
		spec.Trigger.Timezone = timeZone
		return spec
	}
	t.Run("the spec time zone wins", func(t *testing.T) {
		trigger, err := agentsdk.AgentTrigger(scheduleSpec("America/New_York"), agentSDKJobSearchIntent())

		if err != nil || trigger.TimeZone != "America/New_York" || trigger.Type != "schedule" || trigger.Cron != "0 7 * * 1-5" {
			t.Errorf("expected the spec zone, got %+v and %v", trigger, err)
		}
	})
	t.Run("the intent owner time zone fills a gap", func(t *testing.T) {
		trigger, err := agentsdk.AgentTrigger(scheduleSpec(""), agentSDKJobSearchIntent())

		if err != nil || trigger.TimeZone != "Europe/London" {
			t.Errorf("expected Europe/London, got %+v and %v", trigger, err)
		}
	})
	t.Run("a poll trigger keeps every and takes the intent zone", func(t *testing.T) {
		spec := scheduleSpec("")
		spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerPoll, Every: "15m"}

		trigger, err := agentsdk.AgentTrigger(spec, agentSDKJobSearchIntent())

		if err != nil || trigger.Every != "15m" || trigger.TimeZone != "Europe/London" {
			t.Errorf("expected every 15m in Europe/London, got %+v and %v", trigger, err)
		}
	})
	t.Run("a schedule with no zone anywhere is refused", func(t *testing.T) {
		intent := agentSDKJobSearchIntent()
		intent.OwnerTimezone = ""

		_, err := agentsdk.AgentTrigger(scheduleSpec(""), intent)

		typeScriptTargetExpectUnsupported(t, err, "trigger", "tz", "a schedule or poll trigger needs tz or the intent's owner_timezone")
	})
	for _, triggerType := range []string{designmodels.SpecTriggerManual, designmodels.SpecTriggerWebhook} {
		t.Run(triggerType+" needs no zone", func(t *testing.T) {
			spec := scheduleSpec("")
			spec.Trigger = designmodels.SpecTrigger{Type: triggerType}
			intent := agentSDKJobSearchIntent()
			intent.OwnerTimezone = ""

			trigger, err := agentsdk.AgentTrigger(spec, intent)

			if err != nil || trigger.TimeZone != "" || trigger.Type != triggerType {
				t.Errorf("expected no zone, got %+v and %v", trigger, err)
			}
		})
	}
}

// T51 (R11, E14): a nil intent never panics; the spec zone is used, or the spec is refused.
func TestAgentTriggerWorksWithoutAnIntent(t *testing.T) {
	withZone, withZoneError := agentsdk.AgentTrigger(newAgentSDKJobSearchSpec(), nil)
	spec := newAgentSDKJobSearchSpec()
	spec.Trigger.Timezone = ""

	_, withoutZoneError := agentsdk.AgentTrigger(spec, nil)

	if withZoneError != nil || withZone.TimeZone != "Europe/London" {
		t.Errorf("expected the spec zone, got %+v and %v", withZone, withZoneError)
	}
	typeScriptTargetExpectUnsupported(t, withoutZoneError, "trigger", "tz", "a schedule or poll trigger needs tz or the intent's owner_timezone")
}
