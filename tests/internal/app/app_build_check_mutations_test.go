package app_test

import (
	"fmt"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// buildCheckAgentSpecText is a small design with one agent, the only shape the agent-sdk target builds.
const buildCheckAgentSpecText = `version: 1
id: agent-min
intent: .forge/intent.yaml
trigger: {type: schedule, cron: "0 9 * * 1", tz: Europe/London}
schemas:
  Report: {type: object, required: [text], properties: {text: {type: string}}}
nodes:
  - {id: start, kind: trigger, out: {schema: Report}}
  - {id: worker, kind: agent, effects: read, tools: [Read], step_cap: 5, prompt: "do it", model: "tier:fast", in: {begin: start.out}, out: {schema: Report}}
edges: [[start, worker]]
`

// buildCheckMutation is one small change to a design.
type buildCheckMutation struct {
	name   string
	change func(spec *designmodels.WorkflowSpec)
}

// buildCheckMutations lists about 100 changes: wrong values and odd but allowed ones.
func buildCheckMutations() []buildCheckMutation {
	mutations := buildCheckRootMutations()
	mutations = append(mutations, buildCheckGraphMutations()...)
	return append(mutations, buildCheckNodeMutations()...)
}

// buildCheckRootMutations change the parts of a design outside its nodes.
func buildCheckRootMutations() []buildCheckMutation {
	mutations := []buildCheckMutation{
		{"nothing", func(spec *designmodels.WorkflowSpec) {}},
		{"version 2", func(spec *designmodels.WorkflowSpec) { spec.Version = 2 }},
		{"no intent", func(spec *designmodels.WorkflowSpec) { spec.Intent = "" }},
		{"blank secret", func(spec *designmodels.WorkflowSpec) { spec.Secrets = append(spec.Secrets, " ") }},
		{"no schemas", func(spec *designmodels.WorkflowSpec) { spec.Schemas = nil }},
		{"trigger without a zone", func(spec *designmodels.WorkflowSpec) { spec.Trigger.Timezone = "" }},
		{"cron and every", func(spec *designmodels.WorkflowSpec) { spec.Trigger.Every = "5m" }},
	}
	for _, specID := range []string{"UPPER", "", strings.Repeat("a", 61)} {
		mutations = append(mutations, buildCheckMutation{"spec id " + specID, func(spec *designmodels.WorkflowSpec) { spec.ID = specID }})
	}
	for _, trigger := range []designmodels.SpecTrigger{{Type: "email"}, {Type: "manual"}, {Type: "poll", Every: "5m"}, {Type: "schedule", Every: "5m"}, {Type: "schedule", Cron: "= 9 * * *"}} {
		mutations = append(mutations, buildCheckMutation{fmt.Sprintf("trigger %+v", trigger), func(spec *designmodels.WorkflowSpec) { spec.Trigger = trigger }})
	}
	for _, schemaName := range []string{"digest", "news_item", "Digest-x", "Record", "Object", "1Digest", ""} {
		mutations = append(mutations, buildCheckMutation{"schema name " + schemaName, func(spec *designmodels.WorkflowSpec) {
			spec.Schemas[schemaName] = designmodels.JSONSchemaSubset{Type: "object"}
		}})
	}
	for _, schemaType := range []string{"string", "array", "date"} {
		mutations = append(mutations, buildCheckMutation{"schema type " + schemaType, func(spec *designmodels.WorkflowSpec) {
			for schemaName := range spec.Schemas {
				spec.Schemas[schemaName] = designmodels.JSONSchemaSubset{Type: schemaType}
			}
		}})
	}
	return mutations
}

// buildCheckGraphMutations change the node ids and the edges.
func buildCheckGraphMutations() []buildCheckMutation {
	mutations := []buildCheckMutation{
		{"no nodes", func(spec *designmodels.WorkflowSpec) { spec.Nodes, spec.Edges = nil, nil }},
		{"no edges", func(spec *designmodels.WorkflowSpec) { spec.Edges = nil }},
		{"one id twice", func(spec *designmodels.WorkflowSpec) { spec.Nodes[1].ID = spec.Nodes[0].ID }},
		{"a node twice", func(spec *designmodels.WorkflowSpec) { spec.Nodes = append(spec.Nodes, spec.Nodes[0]) }},
		{"cycle", func(spec *designmodels.WorkflowSpec) {
			spec.Edges = append(spec.Edges, [2]string{spec.Nodes[len(spec.Nodes)-1].ID, spec.Nodes[0].ID})
		}},
		{"edge to nobody", func(spec *designmodels.WorkflowSpec) {
			spec.Edges = append(spec.Edges, [2]string{spec.Nodes[0].ID, "nobody"})
		}},
	}
	for _, nodeID := range []string{"Upper", "has-dash", "", "../x", strings.Repeat("a", 100), strings.Repeat("a", 101)} {
		mutations = append(mutations, buildCheckMutation{"node id " + nodeID, func(spec *designmodels.WorkflowSpec) {
			lastNode := &spec.Nodes[len(spec.Nodes)-1]
			for edgeIndex := range spec.Edges {
				if spec.Edges[edgeIndex][1] == lastNode.ID {
					spec.Edges[edgeIndex][1] = nodeID
				}
			}
			lastNode.ID = nodeID
		}})
	}
	for _, binding := range []string{"nobody.out", "FIRST.out", "FIRST.out.x.y", "LAST.out", "constant"} {
		mutations = append(mutations, buildCheckMutation{"binding " + binding, func(spec *designmodels.WorkflowSpec) {
			nodeIDs := strings.NewReplacer("FIRST", spec.Nodes[0].ID, "LAST", spec.Nodes[len(spec.Nodes)-1].ID)
			spec.Nodes[1].In = map[string]string{"value": nodeIDs.Replace(binding)}
		}})
	}
	return mutations
}

// buildCheckNodeMutations change one field of every node.
func buildCheckNodeMutations() []buildCheckMutation {
	mutations := []buildCheckMutation{}
	everyNode := func(name string, change func(node *designmodels.SpecNode)) {
		mutations = append(mutations, buildCheckMutation{name, func(spec *designmodels.WorkflowSpec) {
			for nodeIndex := range spec.Nodes {
				change(&spec.Nodes[nodeIndex])
			}
		}})
	}
	for _, kind := range []string{"email", "trigger", "branch", "map", "wait", "store", "check", "agent"} {
		everyNode("kind "+kind, func(node *designmodels.SpecNode) { node.Kind = kind })
	}
	for _, onFail := range []string{"stop", "tell the owner", "route(nobody)", " route(nobody)", "route()", "Stop"} {
		everyNode("on_fail "+onFail, func(node *designmodels.SpecNode) { node.OnFail = onFail })
	}
	for _, uses := range []string{"", "http://x", "mcp:x", "mcp:a_b/c", "mcp:ok/do"} {
		everyNode("uses "+uses, func(node *designmodels.SpecNode) { node.Uses = uses })
	}
	for _, retry := range []designmodels.RetryPolicy{{Max: -1}, {Max: 11}, {Max: 2, On: []string{"429", "network"}}, {On: []string{""}}, {Backoff: "linear"}} {
		everyNode(fmt.Sprintf("retry %+v", retry), func(node *designmodels.SpecNode) { node.Retry = &retry })
	}
	for _, timeout := range []string{"30s", "0s", "banana"} {
		everyNode("timeout "+timeout, func(node *designmodels.SpecNode) { node.Timeout = timeout })
		everyNode("human timeout "+timeout, func(node *designmodels.SpecNode) {
			node.Human = &designmodels.HumanGate{Channel: "email", Timeout: timeout}
		})
	}
	for _, key := range []string{"", "run_id", "sha256()", "constant"} {
		everyNode("key "+key, func(node *designmodels.SpecNode) { node.IdempotencyKey = key })
	}
	for _, effects := range []string{"", "read", "external_write", "delete"} {
		everyNode("effects "+effects, func(node *designmodels.SpecNode) { node.Effects = effects })
	}
	everyNode("no prompt", func(node *designmodels.SpecNode) { node.Prompt = "" })
	everyNode("no output schema", func(node *designmodels.SpecNode) { node.Out.Schema = "" })
	everyNode("unknown output schema", func(node *designmodels.SpecNode) { node.Out.Schema = "Nothing" })
	everyNode("model with =", func(node *designmodels.SpecNode) { node.Model = "=x" })
	everyNode("no rules", func(node *designmodels.SpecNode) { node.Rules = nil })
	everyNode("odd tools", func(node *designmodels.SpecNode) { node.Tools = []string{"nope", "Read", "Read", ""} })
	everyNode("negative step cap", func(node *designmodels.SpecNode) { node.StepCap = -1 })
	everyNode("bad covers", func(node *designmodels.SpecNode) { node.Covers = []string{"one"} })
	everyNode("bad replay", func(node *designmodels.SpecNode) { node.Replay = "sometimes" })
	everyNode("negative k", func(node *designmodels.SpecNode) { node.Verify.K = -1 })
	everyNode("bad threshold", func(node *designmodels.SpecNode) { node.Verify.Thresholds = map[string]float64{"a b": 7} })
	return mutations
}

// 012 slice 8, round 2: the claim of rule L0-17, on a few hundred changed designs and all six frameworks: lint reports
// something exactly when the build refuses the design. A refusal nobody reported would say "Forge bug".
func TestLintAndBuildAgreeOnChangedDesigns(t *testing.T) {
	caseCounts := map[bool]int{} // by "the build accepts the design"
	// A design with a target gets the refusals new in slice 8 as errors, an older one without a target as warnings.
	for _, isOlderSpec := range []bool{false, true} {
		for _, framework := range intakemodels.FrameworkOptions() {
			baseText := testutil.SpecTestdata(t, "x_posting_valid.yaml")
			if framework == intakemodels.FrameworkAgentSDK {
				baseText = []byte(buildCheckAgentSpecText)
			}
			forgeFileStore := storage.NewMemoryFileStore()
			intent := buildCheckSaveIntent(t, forgeFileStore, framework)
			application := buildCheckApp(t, forgeFileStore)
			for _, mutation := range buildCheckMutations() {
				spec := buildCheckSpec(t, baseText)
				mutation.change(spec)
				if !isOlderSpec {
					spec.Target = &sharedmodels.ProductTarget{Framework: framework}
				}
				buildCheckSaveSpec(t, forgeFileStore, spec)

				findings := buildCheckFindings(t, application.SpecLintService)

				// The build checks the spec rules, then compiles TypeScript, then exports to the chosen framework.
				specProblems := application.SpecService.CheckSpec(spec)
				refusals := []string{}
				for _, target := range []string{intakemodels.FrameworkTypeScript, framework} {
					if err := application.CompileService.CheckTargetCanCompile(target, spec, intent); err != nil {
						refusals = append(refusals, err.Error())
					}
				}
				buildAccepts := len(specProblems) == 0 && len(refusals) == 0
				caseCounts[buildAccepts]++
				errorCount, warningCount := countBuildCheckFindings(findings)
				name := fmt.Sprintf("%s, older=%v, %s", framework, isOlderSpec, mutation.name)
				if (errorCount == 0) != buildAccepts {
					t.Errorf("%s: lint found %+v, but the build says %+v and %q", name, findings, specProblems, refusals)
				}
				if !isOlderSpec && warningCount > 0 {
					// 012 slice 14a (D117): n8n and agent-sdk do not wire route(x) yet, so their new specs may get
					// exactly that one warning naming the step. Every other warning on a spec with a target is a bug.
					for _, finding := range findings {
						if finding.Severity == designmodels.LintSeverityWarning && !isD117UnwiredRouteWarning(framework, finding) {
							t.Errorf("%s: a design with a target must get errors only, except the D117 unwired-route warning for n8n/agent-sdk, got %+v", name, findings)
							break
						}
					}
				}
				if strings.Contains(strings.Join(refusals, "\n"), "Forge bug") {
					t.Errorf("%s: the check missed a refusal: %q", name, refusals)
				}
			}
		}
	}
	if caseCounts[true] < 100 || caseCounts[false] < 600 {
		t.Errorf("expected many accepted and many refused designs, got %v", caseCounts)
	}
	t.Logf("%d designs accepted and %d refused by lint and build alike", caseCounts[true], caseCounts[false])
}

// isD117UnwiredRouteWarning reports whether a finding is the exact D117 warning (slice 14a) for a framework whose
// engine does not wire route(x) yet: only n8n and agent-sdk, only at an on_fail path, and only that warning text.
func isD117UnwiredRouteWarning(framework string, finding designmodels.LintFinding) bool {
	if finding.RuleID != "L0-17" || finding.Severity != designmodels.LintSeverityWarning || !strings.HasSuffix(finding.Path, ".on_fail") {
		return false
	}
	if framework == intakemodels.FrameworkN8n {
		return strings.Contains(finding.Message, "on_fail route is not wired in n8n yet")
	}
	if framework == intakemodels.FrameworkAgentSDK {
		return strings.Contains(finding.Message, "on_fail route is not wired in agent-sdk yet")
	}
	return false
}

// countBuildCheckFindings counts the errors and the warnings among the findings.
func countBuildCheckFindings(findings []designmodels.LintFinding) (errorCount int, warningCount int) {
	for _, finding := range findings {
		if finding.Severity == designmodels.LintSeverityWarning {
			warningCount++
			continue
		}
		errorCount++
	}
	return errorCount, warningCount
}
