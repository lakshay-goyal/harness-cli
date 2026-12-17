package design_test

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/storage"
)

// The §4.4 messages that have no placeholder.
const (
	messageBadSpecID         = "id must be lowercase letters, digits and dashes, at most 60 characters"
	messageIntentRequired    = "intent is required (the path of intent.yaml)"
	messageBadTriggerType    = "trigger type must be one of schedule, webhook, poll, manual"
	messageScheduleNeedsOne  = "a schedule trigger needs exactly one of cron or every"
	messageBadCron           = "cron must have 5 fields (minute hour day month weekday)"
	messageBadTimezone       = "tz must be an IANA time zone such as Europe/London"
	messageBadSchemaName     = "schema and property names must be ASCII identifiers"
	messageBadSchemaType     = "type must be one of object, array, string, number, integer, boolean, null"
	messageItemsOnlyArrays   = "items is only for arrays"
	messageBadLengths        = "lengths must be 0 or more and minLength ≤ maxLength"
	messageEmptySecret       = "secret name is empty"
	messageNodeRequired      = "at least one node is required"
	messageBadNodeID         = "node id must match [a-z][a-z0-9_]*"
	messageBadKind           = "kind must be one of trigger, action, llm, agent, transform, check, branch, map, wait, human, store"
	messageBadEffects        = "effects must be one of none, read, write, external_write"
	messageActionNeedsUses   = "an action node needs uses"
	messageLLMNeedsPrompt    = "an llm node needs a prompt"
	messageLLMNeedsSchema    = "an llm node needs out.schema"
	messageAgentNeedsTools   = "an agent node needs tools"
	messageAgentNeedsStepCap = "an agent node needs step_cap of at least 1"
	messageCheckNeedsRules   = "a check node needs rules"
	messageHumanNeedsChannel = "a human node needs human.channel"
	messageBadInputName      = "input names must be ASCII identifiers"
	messageBadBinding        = "binding must look like <node>.out or <node>.out.<field>"
	messageBadReplay         = "replay must be safe or unsafe"
	messageNegativeRetryMax  = "retry max cannot be negative"
	messageBadBackoff        = "backoff must be one of exponential, fixed, none"
	messageEmptyRetryEvent   = "retry event is empty"
	messageBadRateLimit      = "rate_limit must cite a research claim like research://claims/C7"
	messageBadTimeout        = "timeout must be a duration such as 30s or 4h"
	messageBadCovers         = "covers must list success criteria like SC1"
	messageBadThresholdName  = "threshold names must be ASCII identifiers"
	messageBadThresholdValue = "threshold must be between 0 and 1"
	messageEmptyEntry        = "entry is empty"
)

// ruleTestCase is one change to the minimal valid spec and the problems it must give, in order.
type ruleTestCase struct {
	name             string
	change           func(spec *designmodels.WorkflowSpec)
	expectedProblems []designmodels.SpecValidationProblem
}

// runRuleTestCases applies each change to a fresh minimal valid spec and compares CheckSpec's problems.
func runRuleTestCases(t *testing.T, testCases []ruleTestCase) {
	t.Helper()

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := newMinimalValidSpec()
			testCase.change(spec)

			problems := newTestSpecService(storage.NewMemoryFileStore()).CheckSpec(spec)

			assertProblems(t, problems, testCase.expectedProblems)
		})
	}
}

// assertProblems compares problems, treating nil and empty as the same.
func assertProblems(t *testing.T, actualProblems []designmodels.SpecValidationProblem, expectedProblems []designmodels.SpecValidationProblem) {
	t.Helper()

	if len(actualProblems) == 0 && len(expectedProblems) == 0 {
		return
	}
	if !reflect.DeepEqual(actualProblems, expectedProblems) {
		t.Errorf("expected problems:\n%v\ngot:\n%v", expectedProblems, actualProblems)
	}
}

// assertTestdataProblems checks the problems CheckSpec gives for one test-data file.
func assertTestdataProblems(t *testing.T, fileName string, expectedProblems []designmodels.SpecValidationProblem) {
	t.Helper()

	spec := loadTestdataSpec(t, fileName)

	problems := newTestSpecService(storage.NewMemoryFileStore()).CheckSpec(spec)

	assertProblems(t, problems, expectedProblems)
}

// noProblems is the expected result of a change that breaks no rule.
var noProblems = []designmodels.SpecValidationProblem{}

// addNode returns a change that appends one node to the spec.
func addNode(node designmodels.SpecNode) func(spec *designmodels.WorkflowSpec) {
	return func(spec *designmodels.WorkflowSpec) { spec.Nodes = append(spec.Nodes, node) }
}

// T09 (R07, D07): the three valid files and the ten lint files have no S05 problems.
func TestCheckSpecAcceptsTheValidAndLintFixtures(t *testing.T) {
	fileNames := []string{
		"x_posting_valid.yaml",
		"x_posting_valid_reordered.yaml",
		"x_posting_v2_linkedin.yaml",
		"lint_l0_01_cycle.yaml",
		"lint_l0_01_unreachable.yaml",
		"lint_l0_02_binding_not_upstream.yaml",
		"lint_l0_02_unknown_field.yaml",
		"lint_l0_03_external_write_unprotected.yaml",
		"lint_l0_04_missing_human_gate.yaml",
		"lint_l0_05_literal_secret.yaml",
		"lint_l0_06_rate_limit_unknown_claim.yaml",
		"lint_l0_07_criterion_uncovered.yaml",
		"lint_l0_09_egress_undeclared.yaml",
	}
	for _, fileName := range fileNames {
		t.Run(fileName, func(t *testing.T) {
			assertTestdataProblems(t, fileName, noProblems)
		})
	}

	runRuleTestCases(t, []ruleTestCase{{"the minimal valid spec", func(spec *designmodels.WorkflowSpec) {}, noProblems}})
}

// T10 (R09, W01–W08, E08, E13, E25, E26): header and trigger problems.
func TestCheckSpecReportsHeaderAndTriggerProblems(t *testing.T) {
	assertTestdataProblems(t, "broken_version.yaml", []designmodels.SpecValidationProblem{
		problem("version", "unsupported spec version 2 (this Forge reads version 1)"),
	})

	sixtyCharacterID := strings.Repeat("a", 60)
	runRuleTestCases(t, []ruleTestCase{
		{"version missing", func(spec *designmodels.WorkflowSpec) { spec.Version = 0 },
			[]designmodels.SpecValidationProblem{problem("version", "unsupported spec version 0 (this Forge reads version 1)")}},
		{"id blank", func(spec *designmodels.WorkflowSpec) { spec.ID = "" }, []designmodels.SpecValidationProblem{problem("id", messageBadSpecID)}},
		{"id uppercase", func(spec *designmodels.WorkflowSpec) { spec.ID = "Demo" }, []designmodels.SpecValidationProblem{problem("id", messageBadSpecID)}},
		{"id starts with a dash", func(spec *designmodels.WorkflowSpec) { spec.ID = "-demo" }, []designmodels.SpecValidationProblem{problem("id", messageBadSpecID)}},
		{"id of 60 characters", func(spec *designmodels.WorkflowSpec) { spec.ID = sixtyCharacterID }, noProblems},
		{"id of 61 characters", func(spec *designmodels.WorkflowSpec) { spec.ID = sixtyCharacterID + "a" }, []designmodels.SpecValidationProblem{problem("id", messageBadSpecID)}},
		{"intent blank", func(spec *designmodels.WorkflowSpec) { spec.Intent = "" }, []designmodels.SpecValidationProblem{problem("intent", messageIntentRequired)}},
		{"header all wrong in order", func(spec *designmodels.WorkflowSpec) { spec.Version = 3; spec.ID = "X"; spec.Intent = "" },
			[]designmodels.SpecValidationProblem{
				problem("version", "unsupported spec version 3 (this Forge reads version 1)"),
				problem("id", messageBadSpecID),
				problem("intent", messageIntentRequired),
			}},
		{"trigger type blank", func(spec *designmodels.WorkflowSpec) { spec.Trigger.Type = "" }, []designmodels.SpecValidationProblem{problem("trigger.type", messageBadTriggerType)}},
		{"trigger type unknown", func(spec *designmodels.WorkflowSpec) { spec.Trigger.Type = "cronjob" }, []designmodels.SpecValidationProblem{problem("trigger.type", messageBadTriggerType)}},
		{"schedule with cron", setTrigger(designmodels.SpecTrigger{Type: "schedule", Cron: "0 9 * * 1-5"}), noProblems},
		{"schedule with every", setTrigger(designmodels.SpecTrigger{Type: "schedule", Every: "1h"}), noProblems},
		{"schedule with neither", setTrigger(designmodels.SpecTrigger{Type: "schedule"}), []designmodels.SpecValidationProblem{problem("trigger", messageScheduleNeedsOne)}},
		{"schedule with both", setTrigger(designmodels.SpecTrigger{Type: "schedule", Cron: "0 9 * * *", Every: "1h"}), []designmodels.SpecValidationProblem{problem("trigger", messageScheduleNeedsOne)}},
		{"poll with every", setTrigger(designmodels.SpecTrigger{Type: "poll", Every: "15m"}), noProblems},
		{"poll without every", setTrigger(designmodels.SpecTrigger{Type: "poll"}), []designmodels.SpecValidationProblem{problem("trigger", "a poll trigger needs every")}},
		{"webhook with cron", setTrigger(designmodels.SpecTrigger{Type: "webhook", Cron: "0 9 * * *"}), []designmodels.SpecValidationProblem{problem("trigger", "a webhook trigger takes no cron or every")}},
		{"manual with every", setTrigger(designmodels.SpecTrigger{Type: "manual", Every: "1h"}), []designmodels.SpecValidationProblem{problem("trigger", "a manual trigger takes no cron or every")}},
		{"cron with 4 fields", setTrigger(designmodels.SpecTrigger{Type: "schedule", Cron: "0 9 * *"}), []designmodels.SpecValidationProblem{problem("trigger.cron", messageBadCron)}},
		{"cron with 6 fields", setTrigger(designmodels.SpecTrigger{Type: "schedule", Cron: "0 0 9 * * 1"}), []designmodels.SpecValidationProblem{problem("trigger.cron", messageBadCron)}},
		{"cron shorthand", setTrigger(designmodels.SpecTrigger{Type: "schedule", Cron: "@daily"}), []designmodels.SpecValidationProblem{problem("trigger.cron", messageBadCron)}},
		{"cron with extra spaces", setTrigger(designmodels.SpecTrigger{Type: "schedule", Cron: "0  9 * *  *"}), noProblems},
		{"tz UTC", setTrigger(designmodels.SpecTrigger{Type: "schedule", Cron: "0 9 * * *", Timezone: "UTC"}), noProblems},
		{"tz Europe/London", setTrigger(designmodels.SpecTrigger{Type: "schedule", Cron: "0 9 * * *", Timezone: "Europe/London"}), noProblems},
		{"tz Local", setTrigger(designmodels.SpecTrigger{Type: "schedule", Cron: "0 9 * * *", Timezone: "Local"}), []designmodels.SpecValidationProblem{problem("trigger.tz", messageBadTimezone)}},
		{"tz template", setTrigger(designmodels.SpecTrigger{Type: "schedule", Cron: "0 9 * * *", Timezone: "${user.timezone}"}), []designmodels.SpecValidationProblem{problem("trigger.tz", messageBadTimezone)}},
		{"tz unknown", setTrigger(designmodels.SpecTrigger{Type: "schedule", Cron: "0 9 * * *", Timezone: "Mars/Olympus"}), []designmodels.SpecValidationProblem{problem("trigger.tz", messageBadTimezone)}},
		{"tz path", setTrigger(designmodels.SpecTrigger{Type: "schedule", Cron: "0 9 * * *", Timezone: "../etc/passwd"}), []designmodels.SpecValidationProblem{problem("trigger.tz", messageBadTimezone)}},
	})
}

// setTrigger returns a change that replaces the trigger.
func setTrigger(trigger designmodels.SpecTrigger) func(spec *designmodels.WorkflowSpec) {
	return func(spec *designmodels.WorkflowSpec) { spec.Trigger = trigger }
}

// T11 (R14, W09–W11, E13, E21, E31): schema problems, with schema names visited in sorted order.
func TestCheckSpecReportsSchemaProblems(t *testing.T) {
	negativeLength := -1
	fiveCharacters := 5
	threeCharacters := 3
	zeroLength := 0
	runRuleTestCases(t, []ruleTestCase{
		{"name with a space", setSchemas(map[string]designmodels.JSONSchemaSubset{"Post Row": {Type: "object"}}),
			[]designmodels.SpecValidationProblem{problem("schemas.Post Row", messageBadSchemaName)}},
		{"name with unicode", setSchemas(map[string]designmodels.JSONSchemaSubset{"PostRöw": {Type: "object"}}),
			[]designmodels.SpecValidationProblem{problem("schemas.PostRöw", messageBadSchemaName)}},
		{"property name with a dash", setSchemas(map[string]designmodels.JSONSchemaSubset{"A": {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{"bad-name": {Type: "string"}}}}),
			[]designmodels.SpecValidationProblem{problem("schemas.A.properties.bad-name", messageBadSchemaName)}},
		{"unknown type", setSchemas(map[string]designmodels.JSONSchemaSubset{"A": {Type: "text"}}),
			[]designmodels.SpecValidationProblem{problem("schemas.A.type", messageBadSchemaType)}},
		{"unknown nested type", setSchemas(map[string]designmodels.JSONSchemaSubset{"A": {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{"status": {Type: "text"}}}}),
			[]designmodels.SpecValidationProblem{problem("schemas.A.properties.status.type", messageBadSchemaType)}},
		{"names in sorted order", setSchemas(map[string]designmodels.JSONSchemaSubset{"B": {Type: "text"}, "A": {Type: "text"}}),
			[]designmodels.SpecValidationProblem{problem("schemas.A.type", messageBadSchemaType), problem("schemas.B.type", messageBadSchemaType)}},
		{"required not in properties", setSchemas(map[string]designmodels.JSONSchemaSubset{"A": {Type: "object", Required: []string{"x", "missing"}, Properties: map[string]designmodels.JSONSchemaSubset{"x": {Type: "string"}}}}),
			[]designmodels.SpecValidationProblem{problem("schemas.A.required[1]", `required field "missing" is not in properties`)}},
		{"items on a string", setSchemas(map[string]designmodels.JSONSchemaSubset{"A": {Type: "string", Items: &designmodels.JSONSchemaSubset{Type: "string"}}}),
			[]designmodels.SpecValidationProblem{problem("schemas.A.items", messageItemsOnlyArrays)}},
		{"items on nested items", setSchemas(map[string]designmodels.JSONSchemaSubset{"A": {Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "string", Items: &designmodels.JSONSchemaSubset{Type: "string"}}}}),
			[]designmodels.SpecValidationProblem{problem("schemas.A.items.items", messageItemsOnlyArrays)}},
		{"array of arrays", setSchemas(map[string]designmodels.JSONSchemaSubset{"A": {Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "string"}}}}), noProblems},
		{"negative minLength", setSchemas(map[string]designmodels.JSONSchemaSubset{"A": {Type: "string", MinLength: &negativeLength}}),
			[]designmodels.SpecValidationProblem{problem("schemas.A.minLength", messageBadLengths)}},
		{"minLength above maxLength", setSchemas(map[string]designmodels.JSONSchemaSubset{"A": {Type: "string", MinLength: &fiveCharacters, MaxLength: &threeCharacters}}),
			[]designmodels.SpecValidationProblem{problem("schemas.A.minLength", messageBadLengths)}},
		{"zero lengths", setSchemas(map[string]designmodels.JSONSchemaSubset{"A": {Type: "string", MinLength: &zeroLength, MaxLength: &zeroLength}}), noProblems},
		{"shapes S05 does not check", setSchemas(map[string]designmodels.JSONSchemaSubset{
			"A": {Type: "string", Enum: []string{}, Properties: map[string]designmodels.JSONSchemaSubset{"x": {Type: "string"}}},
			"B": {Type: "object", Required: []string{"x", "x"}, Properties: map[string]designmodels.JSONSchemaSubset{"x": {Type: "integer", MinLength: &threeCharacters}}},
		}), noProblems},
	})
}

// setSchemas returns a change that replaces the schemas.
func setSchemas(schemas map[string]designmodels.JSONSchemaSubset) func(spec *designmodels.WorkflowSpec) {
	return func(spec *designmodels.WorkflowSpec) { spec.Schemas = schemas }
}

// T12 (R10, W13–W16, E07, E09, E13, E15, E17): node id, kind and effects problems.
func TestCheckSpecReportsNodeIdKindAndEffectProblems(t *testing.T) {
	assertTestdataProblems(t, "broken_duplicate_node_id.yaml", []designmodels.SpecValidationProblem{problem("nodes[6].id", `node id "draft" is used twice`)})
	assertTestdataProblems(t, "broken_unknown_kind.yaml", []designmodels.SpecValidationProblem{problem("nodes[2].kind", messageBadKind)})
	assertTestdataProblems(t, "broken_unknown_effect.yaml", []designmodels.SpecValidationProblem{problem("nodes[0].effects", messageBadEffects)})

	runRuleTestCases(t, []ruleTestCase{
		{"no nodes", func(spec *designmodels.WorkflowSpec) { spec.Nodes = nil; spec.Edges = nil },
			[]designmodels.SpecValidationProblem{problem("nodes", messageNodeRequired)}},
		{"id uppercase", addNode(designmodels.SpecNode{ID: "Fetch", Kind: "transform"}), []designmodels.SpecValidationProblem{problem("nodes[2].id", messageBadNodeID)}},
		{"id with unicode", addNode(designmodels.SpecNode{ID: "fétch", Kind: "transform"}), []designmodels.SpecValidationProblem{problem("nodes[2].id", messageBadNodeID)}},
		{"id starts with a digit", addNode(designmodels.SpecNode{ID: "9fetch", Kind: "transform"}), []designmodels.SpecValidationProblem{problem("nodes[2].id", messageBadNodeID)}},
		{"id starts with an underscore", addNode(designmodels.SpecNode{ID: "_fetch", Kind: "transform"}), []designmodels.SpecValidationProblem{problem("nodes[2].id", messageBadNodeID)}},
		{"id used three times", func(spec *designmodels.WorkflowSpec) {
			spec.Nodes = append(spec.Nodes, designmodels.SpecNode{ID: "store", Kind: "transform"}, designmodels.SpecNode{ID: "store", Kind: "transform"})
		}, []designmodels.SpecValidationProblem{
			problem("nodes[2].id", `node id "store" is used twice`),
			problem("nodes[3].id", `node id "store" is used twice`),
		}},
		{"unknown kind skips the kind rules", addNode(designmodels.SpecNode{ID: "guard", Kind: "guardrail", Effects: "delete"}),
			[]designmodels.SpecValidationProblem{problem("nodes[2].kind", messageBadKind)}},
		{"unknown kind still checks bindings", addNode(designmodels.SpecNode{ID: "guard", Kind: "guardrail", In: map[string]string{"row": "ghost.out"}}),
			[]designmodels.SpecValidationProblem{problem("nodes[2].kind", messageBadKind), problem("nodes[2].in.row", `binding names unknown node "ghost"`)}},
		{"unknown effects", func(spec *designmodels.WorkflowSpec) { spec.Nodes[0].Effects = "delete" },
			[]designmodels.SpecValidationProblem{problem("nodes[0].effects", messageBadEffects)}},
		{"effects none on a transform", func(spec *designmodels.WorkflowSpec) { spec.Nodes[1].Effects = "none" }, noProblems},
		{"empty node", addNode(designmodels.SpecNode{}), []designmodels.SpecValidationProblem{
			problem("nodes[2].id", messageBadNodeID),
			problem("nodes[2].kind", messageBadKind),
		}},
	})

	// E07: yaml.v3 drops a null list entry while decoding, so `nodes: [~]` loads as no nodes at all (decision D??).
	nullNodeSpec := loadSpecFromYAML(t, "version: 1\nid: demo\nintent: .forge/intent.yaml\ntrigger: { type: manual }\nnodes: [~]\n")

	nullNodeProblems := newTestSpecService(storage.NewMemoryFileStore()).CheckSpec(nullNodeSpec)

	assertProblems(t, nullNodeProblems, []designmodels.SpecValidationProblem{problem("nodes", messageNodeRequired)})
}

// T13 (R11, W16–W19): one problem per field a kind needs and lacks.
func TestCheckSpecReportsMissingFieldsPerKind(t *testing.T) {
	assertTestdataProblems(t, "broken_missing_kind_fields.yaml", []designmodels.SpecValidationProblem{
		problem("nodes[1].prompt", messageLLMNeedsPrompt),
		problem("nodes[4].uses", messageActionNeedsUses),
	})

	runRuleTestCases(t, []ruleTestCase{
		{"action without uses and effects", addNode(designmodels.SpecNode{ID: "send", Kind: "action"}), []designmodels.SpecValidationProblem{
			problem("nodes[2].effects", "an action node needs effects"),
			problem("nodes[2].uses", messageActionNeedsUses),
		}},
		{"llm without prompt and out.schema", addNode(designmodels.SpecNode{ID: "draft", Kind: "llm"}), []designmodels.SpecValidationProblem{
			problem("nodes[2].prompt", messageLLMNeedsPrompt),
			problem("nodes[2].out.schema", messageLLMNeedsSchema),
		}},
		{"agent without tools, step_cap and effects", addNode(designmodels.SpecNode{ID: "helper", Kind: "agent"}), []designmodels.SpecValidationProblem{
			problem("nodes[2].effects", "an agent node needs effects"),
			problem("nodes[2].tools", messageAgentNeedsTools),
			problem("nodes[2].step_cap", messageAgentNeedsStepCap),
		}},
		{"complete agent", addNode(designmodels.SpecNode{ID: "helper", Kind: "agent", Tools: []string{"web.search"}, StepCap: 1, Effects: "read"}), noProblems},
		{"check without rules", addNode(designmodels.SpecNode{ID: "guard", Kind: "check"}), []designmodels.SpecValidationProblem{problem("nodes[2].rules", messageCheckNeedsRules)}},
		{"human without a gate", addNode(designmodels.SpecNode{ID: "approve", Kind: "human"}), []designmodels.SpecValidationProblem{problem("nodes[2].human.channel", messageHumanNeedsChannel)}},
		{"human without a channel", addNode(designmodels.SpecNode{ID: "approve", Kind: "human", Human: &designmodels.HumanGate{When: "always"}}),
			[]designmodels.SpecValidationProblem{problem("nodes[2].human.channel", messageHumanNeedsChannel)}},
		{"kinds with no required fields", func(spec *designmodels.WorkflowSpec) {
			for _, kind := range []string{"trigger", "transform", "branch", "map", "wait", "store"} {
				spec.Nodes = append(spec.Nodes, designmodels.SpecNode{ID: "node_" + kind, Kind: kind})
			}
		}, noProblems},
	})
}

// T14 (R12, W20–W23, E12, E30): binding and output problems, input keys in sorted order.
func TestCheckSpecReportsBindingAndOutputProblems(t *testing.T) {
	assertTestdataProblems(t, "broken_bindings.yaml", []designmodels.SpecValidationProblem{
		problem("nodes[1].in.row", `binding names unknown node "ghost"`),
		problem("nodes[4].in.text", messageBadBinding),
	})

	runRuleTestCases(t, []ruleTestCase{
		{"non-ASCII input name", setStoreInput("tëxt", "fetch.out"), []designmodels.SpecValidationProblem{problem("nodes[1].in.tëxt", messageBadInputName)}},
		{"empty input name", setStoreInput("", "fetch.out"), []designmodels.SpecValidationProblem{problem("nodes[1].in.", messageBadInputName)}},
		{"binding without out", setStoreInput("row", "fetch.text"), []designmodels.SpecValidationProblem{problem("nodes[1].in.row", messageBadBinding)}},
		{"binding with a trailing dot", setStoreInput("row", "fetch.out."), []designmodels.SpecValidationProblem{problem("nodes[1].in.row", messageBadBinding)}},
		{"binding with an empty field", setStoreInput("row", "fetch.out..a"), []designmodels.SpecValidationProblem{problem("nodes[1].in.row", messageBadBinding)}},
		{"binding to a field path", setStoreInput("row", "fetch.out.row.text_2"), noProblems},
		{"binding to an unknown node", setStoreInput("row", "ghost.out.text"), []designmodels.SpecValidationProblem{problem("nodes[1].in.row", `binding names unknown node "ghost"`)}},
		{"binding to its own node", setStoreInput("row", "store.out"), noProblems},
		{"input keys in sorted order", func(spec *designmodels.WorkflowSpec) {
			spec.Nodes[1].In = map[string]string{"zeta": "ghost_z.out", "alpha": "ghost_a.out"}
		}, []designmodels.SpecValidationProblem{
			problem("nodes[1].in.alpha", `binding names unknown node "ghost_a"`),
			problem("nodes[1].in.zeta", `binding names unknown node "ghost_z"`),
		}},
		{"unicode prompt and when text", func(spec *designmodels.WorkflowSpec) {
			spec.Schemas = map[string]designmodels.JSONSchemaSubset{"Draft": {Type: "object"}}
			spec.Nodes = append(spec.Nodes,
				designmodels.SpecNode{ID: "draft", Kind: "llm", Prompt: "prompts/brouillon-été.md", Out: designmodels.NodeOutput{Schema: "Draft"}},
				designmodels.SpecNode{ID: "approve", Kind: "human", Human: &designmodels.HumanGate{When: "équipe ≥ 2", Channel: "email"}})
		}, noProblems},
		{"out.schema not defined", func(spec *designmodels.WorkflowSpec) { spec.Nodes[1].Out.Schema = "Missing" },
			[]designmodels.SpecValidationProblem{problem("nodes[1].out.schema", `schema "Missing" is not defined in schemas`)}},
	})
}

// setStoreInput returns a change that gives the store node one input.
func setStoreInput(inputName string, binding string) func(spec *designmodels.WorkflowSpec) {
	return func(spec *designmodels.WorkflowSpec) { spec.Nodes[1].In = map[string]string{inputName: binding} }
}

// T15 (R13, W24–W31, E10, E11, E18, E27, E28, E29): reliability and verify problems.
func TestCheckSpecReportsReliabilityAndVerifyProblems(t *testing.T) {
	assertTestdataProblems(t, "broken_field_values.yaml", []designmodels.SpecValidationProblem{
		problem("trigger", messageScheduleNeedsOne),
		problem("schemas.PostRow.properties.status.type", messageBadSchemaType),
		problem("nodes[1].verify.thresholds.rubric_pass", messageBadThresholdValue),
		problem("nodes[4].replay", messageBadReplay),
		problem("nodes[4].retry.backoff", messageBadBackoff),
		problem("nodes[4].rate_limit", messageBadRateLimit),
		problem("nodes[4].timeout", messageBadTimeout),
		problem("nodes[4].covers[0]", messageBadCovers),
	})

	runRuleTestCases(t, reliabilityRuleTestCases())
	runRuleTestCases(t, timeoutAndRouteRuleTestCases())
	runRuleTestCases(t, verifyRuleTestCases())
}

// changeFetch returns a change that edits the fetch node (nodes[0]).
func changeFetch(edit func(node *designmodels.SpecNode)) func(spec *designmodels.WorkflowSpec) {
	return func(spec *designmodels.WorkflowSpec) { edit(&spec.Nodes[0]) }
}

// reliabilityRuleTestCases are the W24–W26 and W28 cases.
func reliabilityRuleTestCases() []ruleTestCase {
	return []ruleTestCase{
		{"replay unknown", changeFetch(func(node *designmodels.SpecNode) { node.Replay = "maybe" }), []designmodels.SpecValidationProblem{problem("nodes[0].replay", messageBadReplay)}},
		{"replay safe", changeFetch(func(node *designmodels.SpecNode) { node.Replay = "safe" }), noProblems},
		{"retry max negative", changeFetch(func(node *designmodels.SpecNode) { node.Retry = &designmodels.RetryPolicy{Max: -1} }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].retry.max", messageNegativeRetryMax)}},
		{"retry backoff unknown", changeFetch(func(node *designmodels.SpecNode) { node.Retry = &designmodels.RetryPolicy{Backoff: "linear"} }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].retry.backoff", messageBadBackoff)}},
		{"retry event empty", changeFetch(func(node *designmodels.SpecNode) { node.Retry = &designmodels.RetryPolicy{On: []string{"429", ""}} }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].retry.on[1]", messageEmptyRetryEvent)}},
		{"rate_limit text", changeFetch(func(node *designmodels.SpecNode) { node.RateLimit = "research://claims/x-post-limits" }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].rate_limit", messageBadRateLimit)}},
		{"rate_limit C0", changeFetch(func(node *designmodels.SpecNode) { node.RateLimit = "research://claims/C0" }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].rate_limit", messageBadRateLimit)}},
		{"rate_limit C01", changeFetch(func(node *designmodels.SpecNode) { node.RateLimit = "research://claims/C01" }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].rate_limit", messageBadRateLimit)}},
		{"rate_limit C99", changeFetch(func(node *designmodels.SpecNode) { node.RateLimit = "research://claims/C99" }), noProblems},
		{"covers S1", changeFetch(func(node *designmodels.SpecNode) { node.Covers = []string{"SC1", "S1"} }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].covers[1]", messageBadCovers)}},
		{"covers SC0 and SC01", changeFetch(func(node *designmodels.SpecNode) { node.Covers = []string{"SC0", "SC01"} }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].covers[0]", messageBadCovers), problem("nodes[0].covers[1]", messageBadCovers)}},
	}
}

// timeoutAndRouteRuleTestCases are the W27 and W29 cases.
func timeoutAndRouteRuleTestCases() []ruleTestCase {
	testCases := []ruleTestCase{}
	badTimeouts := []string{"0", "0s", "-5s", "30", "soon", "9999999999h"}
	for _, badTimeout := range badTimeouts {
		timeoutValue := badTimeout
		testCases = append(testCases, ruleTestCase{"timeout " + timeoutValue,
			changeFetch(func(node *designmodels.SpecNode) { node.Timeout = timeoutValue }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].timeout", messageBadTimeout)}})
	}
	for _, goodTimeout := range []string{"30s", "1h30m", "1.5s"} {
		timeoutValue := goodTimeout
		testCases = append(testCases, ruleTestCase{"timeout " + timeoutValue,
			changeFetch(func(node *designmodels.SpecNode) { node.Timeout = timeoutValue }), noProblems})
	}
	testCases = append(testCases,
		ruleTestCase{"human timeout", addNode(designmodels.SpecNode{ID: "approve", Kind: "human", Human: &designmodels.HumanGate{Channel: "email", Timeout: "later"}}),
			[]designmodels.SpecValidationProblem{problem("nodes[2].human.timeout", messageBadTimeout)}},
		ruleTestCase{"on_fail route to unknown node", changeFetch(func(node *designmodels.SpecNode) { node.OnFail = "route(ghost)" }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].on_fail", `on_fail routes to unknown node "ghost"`)}},
		ruleTestCase{"on_fail route to nothing", changeFetch(func(node *designmodels.SpecNode) { node.OnFail = "route()" }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].on_fail", `on_fail routes to unknown node ""`)}},
		ruleTestCase{"on_fail route after a leading space", changeFetch(func(node *designmodels.SpecNode) { node.OnFail = " route(nobody)" }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].on_fail", `on_fail routes to unknown node "nobody"`)}},
		ruleTestCase{"on_fail route with spaces", changeFetch(func(node *designmodels.SpecNode) { node.OnFail = "route( store )" }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].on_fail", `on_fail routes to unknown node " store "`)}},
		ruleTestCase{"on_fail route to a node with a control character", changeFetch(func(node *designmodels.SpecNode) { node.OnFail = "route(gh\x1bost)" }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].on_fail", `on_fail routes to unknown node "gh\x1bost"`)}},
		ruleTestCase{"on_fail route to a node", changeFetch(func(node *designmodels.SpecNode) { node.OnFail = "route(store)" }), noProblems},
		ruleTestCase{"on_fail route to itself", changeFetch(func(node *designmodels.SpecNode) { node.OnFail = "route(fetch)" }), noProblems},
		ruleTestCase{"on_fail unclosed route is free text", changeFetch(func(node *designmodels.SpecNode) { node.OnFail = "route(ghost" }), noProblems},
		ruleTestCase{"on_fail uppercase route is free text", changeFetch(func(node *designmodels.SpecNode) { node.OnFail = "ROUTE(ghost)" }), noProblems},
		ruleTestCase{"on_fail free text", changeFetch(func(node *designmodels.SpecNode) { node.OnFail = "skip and notify" }), noProblems},
	)
	return testCases
}

// verifyRuleTestCases are the W30 and W31 cases, and W19 plus W30 for a negative agent step_cap.
func verifyRuleTestCases() []ruleTestCase {
	return []ruleTestCase{
		{"step_cap negative", changeFetch(func(node *designmodels.SpecNode) { node.StepCap = -1 }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].step_cap", "step_cap cannot be negative")}},
		{"agent step_cap negative", addNode(designmodels.SpecNode{ID: "helper", Kind: "agent", Tools: []string{"web.search"}, StepCap: -2, Effects: "read"}),
			[]designmodels.SpecValidationProblem{
				problem("nodes[2].step_cap", messageAgentNeedsStepCap),
				problem("nodes[2].step_cap", "step_cap cannot be negative"),
			}},
		{"verify k negative", changeFetch(func(node *designmodels.SpecNode) { node.Verify.K = -1 }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].verify.k", "verify.k cannot be negative")}},
		{"threshold name with a space", setFetchThresholds(map[string]float64{"rubric pass": 0.5}),
			[]designmodels.SpecValidationProblem{problem("nodes[0].verify.thresholds.rubric pass", messageBadThresholdName)}},
		{"threshold above 1", setFetchThresholds(map[string]float64{"rubric_pass": 1.5}),
			[]designmodels.SpecValidationProblem{problem("nodes[0].verify.thresholds.rubric_pass", messageBadThresholdValue)}},
		{"threshold below 0", setFetchThresholds(map[string]float64{"rubric_pass": -0.1}),
			[]designmodels.SpecValidationProblem{problem("nodes[0].verify.thresholds.rubric_pass", messageBadThresholdValue)}},
		{"threshold NaN", setFetchThresholds(map[string]float64{"rubric_pass": math.NaN()}),
			[]designmodels.SpecValidationProblem{problem("nodes[0].verify.thresholds.rubric_pass", messageBadThresholdValue)}},
		{"threshold infinite", setFetchThresholds(map[string]float64{"rubric_pass": math.Inf(1)}),
			[]designmodels.SpecValidationProblem{problem("nodes[0].verify.thresholds.rubric_pass", messageBadThresholdValue)}},
		{"thresholds 0 and 1", setFetchThresholds(map[string]float64{"low": 0, "high": 1}), noProblems},
		{"thresholds in sorted order", setFetchThresholds(map[string]float64{"zeta": 2, "alpha": 2}), []designmodels.SpecValidationProblem{
			problem("nodes[0].verify.thresholds.alpha", messageBadThresholdValue),
			problem("nodes[0].verify.thresholds.zeta", messageBadThresholdValue),
		}},
	}
}

// setFetchThresholds returns a change that gives the fetch node these verify thresholds.
func setFetchThresholds(thresholds map[string]float64) func(spec *designmodels.WorkflowSpec) {
	return changeFetch(func(node *designmodels.SpecNode) { node.Verify.Thresholds = thresholds })
}

// T16 (R15, W12, W13, W32, W33, E06, E16): blank list entries and edges to unknown nodes.
func TestCheckSpecReportsEdgeAndBlankListProblems(t *testing.T) {
	assertTestdataProblems(t, "broken_edge_unknown_node.yaml", []designmodels.SpecValidationProblem{
		problem("edges[5][1]", `edge names unknown node "archive"`),
	})

	runRuleTestCases(t, []ruleTestCase{
		{"blank secret", func(spec *designmodels.WorkflowSpec) { spec.Secrets = []string{"X_API_TOKEN", ""} },
			[]designmodels.SpecValidationProblem{problem("secrets[1]", messageEmptySecret)}},
		{"blank tool", addNode(designmodels.SpecNode{ID: "helper", Kind: "agent", Tools: []string{"web.search", ""}, StepCap: 3, Effects: "read"}),
			[]designmodels.SpecValidationProblem{problem("nodes[2].tools[1]", messageEmptyEntry)}},
		{"blank rule", addNode(designmodels.SpecNode{ID: "guard", Kind: "check", Rules: []string{""}}),
			[]designmodels.SpecValidationProblem{problem("nodes[2].rules[0]", messageEmptyEntry)}},
		{"blank data_egress", changeFetch(func(node *designmodels.SpecNode) { node.DataEgress = []string{"api.x.com", ""} }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].data_egress[1]", messageEmptyEntry)}},
		{"blank verify fixtures", changeFetch(func(node *designmodels.SpecNode) { node.Verify.Fixtures = []string{""} }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].verify.fixtures[0]", messageEmptyEntry)}},
		{"blank verify assert", changeFetch(func(node *designmodels.SpecNode) { node.Verify.Assert = []string{"out.ok", ""} }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].verify.assert[1]", messageEmptyEntry)}},
		{"blank verify contract_tests", changeFetch(func(node *designmodels.SpecNode) { node.Verify.ContractTests = []string{""} }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].verify.contract_tests[0]", messageEmptyEntry)}},
		{"blank verify mutants", changeFetch(func(node *designmodels.SpecNode) { node.Verify.Mutants = []string{""} }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].verify.mutants[0]", messageEmptyEntry)}},
		{"edge from an unknown node", func(spec *designmodels.WorkflowSpec) { spec.Edges = append(spec.Edges, [2]string{"ghost", "store"}) },
			[]designmodels.SpecValidationProblem{problem("edges[1][0]", `edge names unknown node "ghost"`)}},
		{"edge to a node with a control character", func(spec *designmodels.WorkflowSpec) {
			spec.Edges = append(spec.Edges, [2]string{"fetch", "gh\x1bost"})
		},
			[]designmodels.SpecValidationProblem{problem("edges[1][1]", `edge names unknown node "gh\x1bost"`)}},
		{"edge with an empty endpoint", func(spec *designmodels.WorkflowSpec) { spec.Edges = append(spec.Edges, [2]string{"fetch", ""}) },
			[]designmodels.SpecValidationProblem{problem("edges[1][1]", `edge names unknown node ""`)}},
		{"edges with no nodes", func(spec *designmodels.WorkflowSpec) { spec.Nodes = nil }, []designmodels.SpecValidationProblem{
			problem("nodes", messageNodeRequired),
			problem("edges[0][0]", `edge names unknown node "fetch"`),
			problem("edges[0][1]", `edge names unknown node "store"`),
		}},
	})
}

// T34 (W03, W12, W16–W19, W25, W32, E12): text made only of spaces counts as blank.
func TestCheckSpecTreatsWhitespaceOnlyTextAsBlank(t *testing.T) {
	runRuleTestCases(t, []ruleTestCase{
		{"intent", func(spec *designmodels.WorkflowSpec) { spec.Intent = "   " }, []designmodels.SpecValidationProblem{problem("intent", messageIntentRequired)}},
		{"secret", func(spec *designmodels.WorkflowSpec) { spec.Secrets = []string{"  "} }, []designmodels.SpecValidationProblem{problem("secrets[0]", messageEmptySecret)}},
		{"action uses", changeFetch(func(node *designmodels.SpecNode) { node.Uses = " \t " }), []designmodels.SpecValidationProblem{problem("nodes[0].uses", messageActionNeedsUses)}},
		{"action effects", changeFetch(func(node *designmodels.SpecNode) { node.Effects = "  " }), []designmodels.SpecValidationProblem{problem("nodes[0].effects", "an action node needs effects")}},
		{"llm prompt", func(spec *designmodels.WorkflowSpec) {
			spec.Schemas = map[string]designmodels.JSONSchemaSubset{"Draft": {Type: "object"}}
			spec.Nodes = append(spec.Nodes, designmodels.SpecNode{ID: "draft", Kind: "llm", Prompt: "  ", Out: designmodels.NodeOutput{Schema: "Draft"}})
		}, []designmodels.SpecValidationProblem{problem("nodes[2].prompt", messageLLMNeedsPrompt)}},
		{"human channel", addNode(designmodels.SpecNode{ID: "approve", Kind: "human", Human: &designmodels.HumanGate{Channel: "  "}}),
			[]designmodels.SpecValidationProblem{problem("nodes[2].human.channel", messageHumanNeedsChannel)}},
		{"agent tool", addNode(designmodels.SpecNode{ID: "helper", Kind: "agent", Tools: []string{"  "}, StepCap: 1, Effects: "read"}),
			[]designmodels.SpecValidationProblem{problem("nodes[2].tools[0]", messageEmptyEntry)}},
		{"check rule", addNode(designmodels.SpecNode{ID: "guard", Kind: "check", Rules: []string{"\t"}}),
			[]designmodels.SpecValidationProblem{problem("nodes[2].rules[0]", messageEmptyEntry)}},
		{"retry event", changeFetch(func(node *designmodels.SpecNode) { node.Retry = &designmodels.RetryPolicy{On: []string{" "}} }),
			[]designmodels.SpecValidationProblem{problem("nodes[0].retry.on[0]", messageEmptyRetryEvent)}},
	})
}
