package build_test

import (
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
)

// blockStoriesSpec reads the web, works on lists with its own code, asks a person, and writes a file, a log line and an
// email. Every step is a block, and the settings read earlier steps.
func blockStoriesSpec() *designmodels.WorkflowSpec {
	spec := storyReportSpec()
	spec.ID = "block-stories"
	spec.Schemas["Feed"] = listSchema(objectSchema(map[string]designmodels.JSONSchemaSubset{"title": textSchema(), "link": textSchema()}, "title", "link"))
	spec.Schemas["Address"] = objectSchema(map[string]designmodels.JSONSchemaSubset{"feed": textSchema(), "reader": textSchema()}, "feed", "reader")
	spec.Schemas["Count"] = objectSchema(map[string]designmodels.JSONSchemaSubset{"count": {Type: "integer"}}, "count")
	spec.Schemas["Sent"] = objectSchema(map[string]designmodels.JSONSchemaSubset{"sent": {Type: "boolean"}, "to": {Type: "string", Format: "email"}}, "sent", "to")

	addStep := func(node designmodels.SpecNode, effects string) {
		node.Effects = effects
		spec.Edges = append(spec.Edges, [2]string{spec.Nodes[len(spec.Nodes)-1].ID, node.ID})
		spec.Nodes = append(spec.Nodes, node)
	}
	countCode := "async function body(inputs, context) { return { count: JSON.parse(inputs.text).length }; }"
	pageCode := "async function body(inputs, context) { return { count: JSON.parse(inputs.page.body).length }; }"
	linkCode := "async function body(inputs, context) { return { count: inputs.stories.map((story) => new URL(story.link)).length }; }"
	addStep(blockStep("address", "fields.set", designmodels.NodeKindTransform, "Address", map[string]any{"fields": map[string]any{"feed": "news", "reader": "a@example.com"}}, nil), "none")
	addStep(blockStep("feed", "feed.read", designmodels.NodeKindAction, "Feed", map[string]any{"url": "https://example.com/{{address.out.feed}}.xml"}, nil), "read")
	addStep(blockStep("count", "code.custom", designmodels.NodeKindTransform, "Count", map[string]any{"language": "typescript", "source": countCode}, map[string]string{"text": "ids.out.body"}), "none")
	addStep(blockStep("words", "code.custom", designmodels.NodeKindTransform, "Count", map[string]any{"language": "typescript", "source": pageCode}, map[string]string{"page": "ids.out"}), "none")
	addStep(blockStep("links", "code.custom", designmodels.NodeKindTransform, "Count", map[string]any{"language": "typescript", "source": linkCode}, map[string]string{"stories": "feed.out.items"}), "none")
	addStep(blockStep("lines", "text.format", designmodels.NodeKindTransform, "Report", map[string]any{"item": "- {id}"}, map[string]string{"items": "ids.out.body"}), "none")
	addStep(blockStep("ask", "approval.ask", designmodels.NodeKindHuman, "", map[string]any{"channel": "cli", "message": "Send it?"}, map[string]string{"text": "report.out.text"}), "none")
	addStep(blockStep("save", "file.write", designmodels.NodeKindAction, "", map[string]any{"path": "out/report.md"}, map[string]string{"text": "report.out.text"}), "write")
	addStep(blockStep("note", "log.write", designmodels.NodeKindAction, "", map[string]any{"message": "done:  {{count.out.count}} stories"}, nil), "write")
	addStep(blockStep("send", "email.send", designmodels.NodeKindAction, "Sent", map[string]any{"to": "{{address.out.reader}}", "subject": "News", "body": "{{report.out.text}}"}, nil), "external_write")
	return spec
}

// setAsserts gives one step of the design the checks a designer writes for it.
func setAsserts(t *testing.T, spec *designmodels.WorkflowSpec, stepID string, asserts ...string) {
	t.Helper()
	for index := range spec.Nodes {
		if spec.Nodes[index].ID == stepID {
			spec.Nodes[index].Verify = designmodels.NodeVerify{Assert: asserts}
			return
		}
	}
	t.Fatalf("the design has no step %s", stepID)
}

// expectEveryStepTestPasses runs every generated step test of a compiled TypeScript product.
func expectEveryStepTestPasses(t *testing.T, spec *designmodels.WorkflowSpec) {
	t.Helper()
	project := testGenerationBuildRealProject(t, spec)
	testFiles, err := filepath.Glob(filepath.Join(project.folder, "tests", "nodes", "*.test.ts"))
	if err != nil || len(testFiles) < 5 {
		t.Fatalf("expected the step tests of the product, got %v (%v)", testFiles, err)
	}
	for _, testFile := range testFiles {
		name := filepath.Base(testFile)
		t.Run(name, func(t *testing.T) { project.expectPass(t, "tests/nodes/"+name) })
	}
}

// 013 row 155: the generated tests of block steps pass on a good product, so forge verify can pass it.
func TestGeneratedStepTestsPassForEveryBlockStep(t *testing.T) {
	spec := blockStoriesSpec()
	setAsserts(t, spec, "ids", "out.status == 200", "out.body != ''")
	setAsserts(t, spec, "save", "out.sandboxed == true")
	setAsserts(t, spec, "send", "out.sent == true")

	expectEveryStepTestPasses(t, spec)
}

// The step tests of every template Forge gives out as a TypeScript product pass.
func TestGeneratedStepTestsPassForEveryTemplate(t *testing.T) {
	catalogue, err := definitions.DefaultTemplateCatalogue()
	if err != nil {
		t.Fatalf("could not load the templates: %v", err)
	}
	testedTemplates := 0
	for _, name := range catalogue.Names() {
		template, _ := catalogue.Template(name)
		if _, supported := template.Expected[intakemodels.FrameworkTypeScript]; !supported {
			continue
		}
		testedTemplates++
		t.Run(name, func(t *testing.T) { expectEveryStepTestPasses(t, template.Spec) })
	}
	if testedTemplates == 0 {
		t.Fatal("expected at least one template with a TypeScript product")
	}
}

// Each mistake put into the runtime of the blocks makes the generated test of its step fail.
func TestGeneratedStepTestsCatchABrokenBlock(t *testing.T) {
	project := testGenerationBuildRealProject(t, blockStoriesSpec())
	const blocksFile = "src/runtime/blocks.ts"
	mistakes := []struct {
		name, oldText, newText, testFile, failedTest string
	}{
		{"a failed read gives an empty answer", "      response = await fetchOneHop(currentURL, headers, timeoutSeconds, maxBytes, context, nodeId);\n    } catch (error) {",
			"      response = await fetchOneHop(currentURL, headers, timeoutSeconds, maxBytes, context, nodeId);\n    } catch (error) {\n      return { status: 200, headers: {}, body: \"[]\" };",
			"ids", "error path: the address cannot be read"},
		{"a feed is read from another address", "const response = await safeFetch(urlText, settings, context, nodeId, {});\n  const items", "const response = await safeFetch(\"https://example.org/\", settings, context, nodeId, {});\n  const items",
			"feed", "contract: reads its address"},
		{"a feed loses its entries", "return { items: items.slice(0, Math.max(0, Math.floor(maxItems))) };", "return { items: [] };",
			"feed", "contract: reads its address"},
		{"a list of reads loses its answers", "return { items: answers };", "return { items: [] };",
			"stories", "contract: reads its address"},
		{"a page loses its text", "return safeFetch(urlText, settings, context, nodeId, headers);", "return { ...(await safeFetch(urlText, settings, context, nodeId, headers)), body: \"\" };",
			"ids", "contract: reads its address"},
		{"a file loses its text", "writeTextFile(targetPath, inputs.text, ", "writeTextFile(targetPath, \"\", ",
			"save", "contract: writes its text to the sandbox file"},
		{"a log line loses its message", "log.write ${level} ${message}", "log.write ${level}",
			"note", "contract: adds one line to the log"},
		{"an email loses its body", "context.writeEmail({ to, subject, body })", "context.writeEmail({ to, subject })",
			"send", "contract: send request and response"},
		{"an email is never sent", "const result: any = await context.writeEmail({ to, subject, body });", "const result: any = {};",
			"send", "idempotency: two runs, one effect"},
		{"an approval is not told", "return { approved: true, decided_by: result.decidedBy };", "return { approved: true };",
			"ask", "human: payload, reject, timeout, approve"},
	}
	for _, mistake := range mistakes {
		t.Run(mistake.name, func(t *testing.T) {
			project.replaceInFile(t, blocksFile, mistake.oldText, mistake.newText)
			defer project.replaceInFile(t, blocksFile, mistake.newText, mistake.oldText)

			project.expectFailure(t, "tests/nodes/"+mistake.testFile+".test.ts", []string{mistake.failedTest})
		})
	}
}

// A check of the design that the block does not meet fails, and a recorded fixture that no test can replay is named.
func TestGeneratedStepTestOfABlockChecksItsAsserts(t *testing.T) {
	spec := blockStoriesSpec()
	setAsserts(t, spec, "ids", "out.status == 404")
	setAsserts(t, spec, "send", "out.sent == false")
	spec.Nodes[2].Verify = designmodels.NodeVerify{Fixtures: []string{"good_example"}}
	project := testGenerationBuildRealProject(t, spec)

	project.expectFailure(t, "tests/nodes/ids.test.ts", []string{"contract: reads its address"}, "out.status == 404")
	project.expectFailure(t, "tests/nodes/send.test.ts", []string{"contract: send request and response"}, "out.sent == false")
	project.expectFailure(t, "tests/nodes/stories.test.ts", []string{"recordings: need a connector"}, "remove verify.fixtures of step stories")
}

// The design's own code may refuse a random text. The test then says that no output was checked, and code that breaks on
// a list or a number, or gives another answer each time still fails.
func TestGeneratedStepTestSaysWhenCustomCodeRefusedEveryRandomText(t *testing.T) {
	project := testGenerationBuildRealProject(t, blockStoriesSpec())
	output := project.expectPass(t, "tests/nodes/count.test.ts", "property: deterministic, pure, schema-valid")
	if !strings.Contains(output, "# SKIP no random text gave an output that could be checked") {
		t.Errorf("expected the test to say that no output was checked, got\n%s", output)
	}

	badCodes := map[string]struct{ code, input string }{
		"stops at a list":        {"async function body(inputs, context) { return { count: inputs.text.missing.length }; }", "stories.out.items"},
		"stops at an empty list": {"async function body(inputs, context) { return { count: inputs.text[0].title.length }; }", "stories.out.items"},
		"stops at a number":      {"async function body(inputs, context) { return { count: inputs.text.missing.length }; }", "ids.out.status"},
		"misspells a name":       {"async function body(inputs, context) { return { count: JSON.parse(inptus.text).length }; }", "ids.out.body"},
		"stops differently":      {"async function body(inputs, context) { throw new Error(String(Math.random())); }", "ids.out.body"},
		"gives another shape":    {"async function body(inputs, context) { return { count: inputs.text }; }", "ids.out.body"},
		"gives another answer":   {"async function body(inputs, context) { return { count: Math.floor(Math.random() * 1000000) }; }", "ids.out.body"},
		"changes its list input": {"async function body(inputs, context) { inputs.text.push(1); return { count: 1 }; }", "stories.out.items"},
	}
	for name, bad := range badCodes {
		t.Run(name, func(t *testing.T) {
			spec := blockStoriesSpec()
			for index := range spec.Nodes {
				if spec.Nodes[index].ID == "count" {
					spec.Nodes[index].Settings["source"] = bad.code
					spec.Nodes[index].In["text"] = bad.input
				}
			}
			testGenerationBuildRealProject(t, spec).expectFailure(t, "tests/nodes/count.test.ts", []string{"property: deterministic, pure, schema-valid"})
		})
	}
}

// Code that gets only texts that are JSON, such as "1", still runs, so a misspelled name fails its test.
func TestGeneratedStepTestRunsCodeWhoseEveryTextIsJSON(t *testing.T) {
	spec := blockStoriesSpec()
	spec.Schemas["Address"].Properties["feed"] = designmodels.JSONSchemaSubset{Type: "string", Enum: []string{"1", "2"}}
	for index := range spec.Nodes {
		if spec.Nodes[index].ID == "count" {
			spec.Nodes[index].Settings["source"] = "async function body(inputs, context) { return { count: Number(inptus.text) }; }"
			spec.Nodes[index].In["text"] = "address.out.feed"
		}
	}

	testGenerationBuildRealProject(t, spec).expectFailure(t, "tests/nodes/count.test.ts", []string{"property: deterministic, pure, schema-valid"}, "inptus is not defined")
}
