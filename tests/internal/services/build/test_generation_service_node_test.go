package build_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// testGenerationProjectFolderName has a space in it, so the real-node tests prove paths with spaces work (E45).
const testGenerationProjectFolderName = "node tests project"

// testGenerationNoMutantsText is the R16 failure text for a check node named review without mutants.
const testGenerationNoMutantsText = "check node review declares no known-bad inputs (verify.mutants); a guard that catches nothing fails verification"

// testGenerationHumanTimeoutText is the R17 failure text for the human node approve.
const testGenerationHumanTimeoutText = "human node approve has no timeout; the timeout path must exist"

// testGenerationTapFailurePattern reads the name of every failed test from TAP output.
var testGenerationTapFailurePattern = regexp.MustCompile(`(?m)^\s*not ok \d+ - (.+?)\s*$`)

// testGenerationTapPassPattern reads the name of every passed test from TAP output.
var testGenerationTapPassPattern = regexp.MustCompile(`(?m)^\s*ok \d+ - (.+?)\s*$`)

// testGenerationRealProject is one compiled project with its node tests, on disk, ready for node --test.
type testGenerationRealProject struct {
	nodeCommand string
	folder      string
}

// testGenerationBuildRealProject skips when node ≥ 22.18 is missing; otherwise it compiles the spec with S34 into a
// temporary folder whose name has a space, and generates the node tests into the same folder.
func testGenerationBuildRealProject(t *testing.T, spec *designmodels.WorkflowSpec) testGenerationRealProject {
	t.Helper()

	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := filepath.Join(t.TempDir(), testGenerationProjectFolderName)
	if err := os.MkdirAll(projectFolder, 0o755); err != nil {
		t.Fatalf("could not create %s: %v", projectFolder, err)
	}
	projectStore := storage.NewLocalFileStore(projectFolder)
	if _, err := newRealTypeScriptTargetForTest(t).Compile(spec, testutil.NewJobSearchIntent(), projectStore); err != nil {
		t.Fatalf("expected %s to compile, got %v", spec.ID, err)
	}
	if _, err := newTestGenerationServiceForTest(t).GenerateNodeTests(spec, projectStore); err != nil {
		t.Fatalf("expected the node tests of %s to generate, got %v", spec.ID, err)
	}
	return testGenerationRealProject{nodeCommand: nodeCommand, folder: projectFolder}
}

// writeFile writes one project file (creating its folder), replacing a stub or a compiled file.
func (project testGenerationRealProject) writeFile(t *testing.T, relativePath string, content string) {
	t.Helper()

	fullPath := filepath.Join(project.folder, filepath.FromSlash(relativePath))
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		t.Fatalf("could not create the folder of %s: %v", relativePath, err)
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		t.Fatalf("could not write %s: %v", relativePath, err)
	}
}

// replaceInFile replaces one exact text in a project file, failing the test when the text is not there.
func (project testGenerationRealProject) replaceInFile(t *testing.T, relativePath string, oldText string, newText string) {
	t.Helper()

	fullPath := filepath.Join(project.folder, filepath.FromSlash(relativePath))
	content, err := os.ReadFile(fullPath)
	if err != nil {
		t.Fatalf("could not read %s: %v", relativePath, err)
	}
	if !strings.Contains(string(content), oldText) {
		t.Fatalf("expected %q in %s, got\n%s", oldText, relativePath, content)
	}
	project.writeFile(t, relativePath, strings.Replace(string(content), oldText, newText, 1))
}

// runNodeTest runs `node --test --test-reporter=tap <test file>` in the project folder and returns the combined
// output and the exit code.
func (project testGenerationRealProject) runNodeTest(t *testing.T, testFile string) (string, int) {
	t.Helper()

	standardOutput, errorOutput, exitCode := typeScriptNodeRun(t, project.nodeCommand, project.folder, "--test", "--test-reporter=tap", testFile)
	return standardOutput + "\n" + errorOutput, exitCode
}

// expectPass runs one test file and fails unless it exits 0 and every named test passed.
func (project testGenerationRealProject) expectPass(t *testing.T, testFile string, testNames ...string) string {
	t.Helper()

	output, exitCode := project.runNodeTest(t, testFile)
	if exitCode != 0 {
		t.Fatalf("expected %s to pass, got exit %d\n%s", testFile, exitCode, output)
	}
	passedTests := testGenerationTestNames(testGenerationTapPassPattern, output)
	for _, testName := range testNames {
		if !testGenerationContains(passedTests, testName) {
			t.Errorf("expected the test %q to pass in %s, passed %v\n%s", testName, testFile, passedTests, output)
		}
	}
	return output
}

// expectFailure runs one test file and fails unless it exits non-zero, every named test failed, and the output
// holds every text.
func (project testGenerationRealProject) expectFailure(t *testing.T, testFile string, failedNames []string, texts ...string) string {
	t.Helper()

	output, exitCode := project.runNodeTest(t, testFile)
	if exitCode == 0 {
		t.Fatalf("expected %s to fail, it passed\n%s", testFile, output)
	}
	failedTests := testGenerationTestNames(testGenerationTapFailurePattern, output)
	for _, failedName := range failedNames {
		if !testGenerationContains(failedTests, failedName) {
			t.Errorf("expected the test %q to fail in %s, failed %v\n%s", failedName, testFile, failedTests, output)
		}
	}
	for _, text := range texts {
		if !strings.Contains(output, text) {
			t.Errorf("expected %q in the output of %s\n%s", text, testFile, output)
		}
	}
	return output
}

// testGenerationTestNames lists the test names one TAP pattern finds (a "# SKIP" or "# TODO" suffix removed).
func testGenerationTestNames(pattern *regexp.Regexp, output string) []string {
	names := []string{}
	for _, match := range pattern.FindAllStringSubmatch(output, -1) {
		name, _, _ := strings.Cut(match[1], " # ")
		names = append(names, name)
	}
	return names
}

// testGenerationPureShapeBody is a correct transform: it copies the items and counts them.
const testGenerationPureShapeBody = `import type { NodeContext } from "../../forge/node_context.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  const items = Array.isArray(inputs.items) ? [...inputs.items] : [];
  return { items, count: items.length };
}
`

// testGenerationSortingShapeBody sorts its input array in place (E28): impure.
const testGenerationSortingShapeBody = `import type { NodeContext } from "../../forge/node_context.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  const items = Array.isArray(inputs.items) ? (inputs.items as string[]) : [];
  items.sort();
  items.reverse();
  return { items, count: items.length };
}
`

// testGenerationRandomShapeBody uses Math.random (E29): not deterministic.
const testGenerationRandomShapeBody = `import type { NodeContext } from "../../forge/node_context.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  const items = Array.isArray(inputs.items) ? [...inputs.items] : [];
  return { items, count: Math.floor(Math.random() * 1000000) };
}
`

// testGenerationRealGuardBody passes only when shape.items is a non-empty array.
const testGenerationRealGuardBody = `import type { NodeContext } from "../../forge/node_context.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  const shape = inputs.shape as { items?: unknown } | null | undefined;
  const passed = shape !== null && shape !== undefined && Array.isArray(shape.items) && shape.items.length > 0;
  return { passed, failures: passed ? [] : ["items must not be empty"] };
}
`

// testGenerationGuardBodyThatPassesEverything catches nothing (E12).
const testGenerationGuardBodyThatPassesEverything = `import type { NodeContext } from "../../forge/node_context.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  return { passed: true, failures: [] };
}
`

// testGenerationGuardBodyThatRejectsEverything rejects even known-good input (E13).
const testGenerationGuardBodyThatRejectsEverything = `import type { NodeContext } from "../../forge/node_context.ts";

export async function body(inputs: Record<string, unknown>, context: NodeContext): Promise<unknown> {
  return { passed: false, failures: ["always rejected"] };
}
`

// fillFixturesAndBodies writes the fetch recording, the shape case, the review case and mutants, and correct
// shape and review bodies, so every generated test of the all-kinds spec can pass.
func (project testGenerationRealProject) fillFixturesAndBodies(t *testing.T) {
	t.Helper()

	project.writeFile(t, "tests/fixtures/fetch/recorded/rows_ok.json",
		`{"schema_version":1,"connector":"sheets","calls":[{"operation":"read_rows","result":{"items":["a","b"]},"repeat":true}]}`+"\n")
	project.writeFile(t, "tests/fixtures/shape/cases/two_rows.json",
		`{"schema_version":1,"node_id":"shape","name":"two_rows","inputs":{"items":["b","a"]},"expected":{"items":["b","a"],"count":2}}`+"\n")
	project.writeFile(t, "tests/fixtures/review/cases/good_one.json",
		`{"schema_version":1,"node_id":"review","name":"good_one","inputs":{"shape":{"items":["a"],"count":1}},"expected":null}`+"\n")
	project.writeFile(t, "tests/fixtures/review/mutants/empty_items.json",
		`{"schema_version":1,"node_id":"review","name":"empty_items","inputs":{"shape":{"items":[],"count":0}}}`+"\n")
	project.writeFile(t, "tests/fixtures/review/mutants/missing_items.json",
		`{"schema_version":1,"node_id":"review","name":"missing_items","inputs":{"shape":{"count":0}}}`+"\n")
	project.writeFile(t, "src/nodes/shape/body.ts", testGenerationPureShapeBody)
	project.writeFile(t, "src/nodes/review/body.ts", testGenerationRealGuardBody)
}

// testGenerationFilledRealProject builds the all-kinds project (or a changed copy of it) with every fixture filled.
func testGenerationFilledRealProject(t *testing.T, spec *designmodels.WorkflowSpec) testGenerationRealProject {
	t.Helper()

	project := testGenerationBuildRealProject(t, spec)
	project.fillFixturesAndBodies(t)
	return project
}

// testGenerationErrorPathNames lists the seven §4.3 error-path test names.
func testGenerationErrorPathNames() []string {
	return []string{"error path: 401", "error path: 403", "error path: 404", "error path: 429", "error path: 503", "error path: timeout", "error path: malformed"}
}

// T23 (R09, R10, R11, R12, R13, E15, E17): the generated action tests pass on the real compiled wrapper for a read
// (retry on 5xx only) and an unsafe external write: contract, every error path, and both idempotency tests.
func TestGeneratedActionTestsPassOnTheCompiledWrapperWithRealNode(t *testing.T) {
	project := testGenerationFilledRealProject(t, testGenerationAllKindsSpec())

	readTestNames := append([]string{"contract: read_rows request and response"}, testGenerationErrorPathNames()...)
	project.expectPass(t, "tests/nodes/fetch.test.ts", readTestNames...)
	writeTestNames := append([]string{"contract: create_post request and response", "idempotency: two runs, one effect", "idempotency: fault after effect"}, testGenerationErrorPathNames()...)
	project.expectPass(t, "tests/nodes/publish.test.ts", writeTestNames...)
}

// testGenerationAllKindsWithActionRetry returns the all-kinds spec with these retry policies on the fetch read and the
// publish external write, and this replay mode on publish.
func testGenerationAllKindsWithActionRetry(fetchRetry *designmodels.RetryPolicy, publishRetry *designmodels.RetryPolicy, publishReplay string) *designmodels.WorkflowSpec {
	spec := testGenerationAllKindsSpec()
	for index := range spec.Nodes {
		if spec.Nodes[index].ID == "fetch" {
			spec.Nodes[index].Retry = fetchRetry
		}
		if spec.Nodes[index].ID == "publish" {
			spec.Nodes[index].Retry = publishRetry
			spec.Nodes[index].Replay = publishReplay
		}
	}
	return spec
}

// T23b (R11, R13, E16, E18): retry.max 0 on a read and on an unsafe write (S34 fills in retry.on 429, 5xx, timeout)
// makes every error path reject after one call, and a replay: safe write retried on every failure passes its error
// paths and replays a fault after the effect under the same idempotency key.
func TestGeneratedActionTestsFollowRetryMaxZeroAndSafeReplayWithRealNode(t *testing.T) {
	t.Run("retry.max 0 on a read and an unsafe write", func(t *testing.T) {
		noRetry := &designmodels.RetryPolicy{Max: 0}
		project := testGenerationFilledRealProject(t, testGenerationAllKindsWithActionRetry(noRetry, noRetry, designmodels.NodeReplayUnsafe))

		readTestNames := append([]string{"contract: read_rows request and response"}, testGenerationErrorPathNames()...)
		project.expectPass(t, "tests/nodes/fetch.test.ts", readTestNames...)
		writeTestNames := append([]string{"contract: create_post request and response", "idempotency: two runs, one effect", "idempotency: fault after effect"}, testGenerationErrorPathNames()...)
		project.expectPass(t, "tests/nodes/publish.test.ts", writeTestNames...)
	})
	t.Run("replay: safe write retried on every failure", func(t *testing.T) {
		fetchRetry := &designmodels.RetryPolicy{On: []string{"5xx"}, Max: 2, Backoff: designmodels.RetryBackoffExponential}
		safeRetry := &designmodels.RetryPolicy{On: []string{"429", "5xx", "timeout"}, Max: 3, Backoff: designmodels.RetryBackoffExponential, RespectRetryAfter: true}
		project := testGenerationFilledRealProject(t, testGenerationAllKindsWithActionRetry(fetchRetry, safeRetry, designmodels.NodeReplaySafe))

		writeTestNames := append([]string{"contract: create_post request and response", "idempotency: two runs, one effect", "idempotency: fault after effect"}, testGenerationErrorPathNames()...)
		project.expectPass(t, "tests/nodes/publish.test.ts", writeTestNames...)
	})
}

// T24 (R11, E20): a wrapper whose callMapped swallows every connector error and returns {} makes "error path: 401"
// fail, because the outcome table expects a rejection.
func TestGeneratedActionTestsCatchAWrapperThatSwallowsErrorsWithRealNode(t *testing.T) {
	project := testGenerationFilledRealProject(t, testGenerationAllKindsSpec())

	project.replaceInFile(t, "src/forge/connector_errors.ts", "    throw toRuntimeError(error);", "    return {};")

	project.expectFailure(t, "tests/nodes/fetch.test.ts", []string{"error path: 401", "error path: 403", "error path: 404"})
}

// An action definition without a connector and operation (S34 always sets them) fails closed instead of passing.
func TestGeneratedActionTestsFailForADefinitionWithoutConnectorWithRealNode(t *testing.T) {
	project := testGenerationFilledRealProject(t, testGenerationAllKindsSpec())

	project.replaceInFile(t, "src/nodes/fetch/node.ts", `"connector":"sheets","operation":"read_rows",`, "")

	project.expectFailure(t, "tests/nodes/fetch.test.ts", []string{"action node fetch has no connector or operation"})
}

// T25 (R14, R15, E28, E29): a pure transform passes its case and property tests; a body that sorts its input in place
// or uses Math.random fails the property test with the seed in the message.
func TestGeneratedTransformTestsPassAndCatchImpureBodiesWithRealNode(t *testing.T) {
	propertyTestName := "property: deterministic, pure, schema-valid"
	t.Run("pure body passes", func(t *testing.T) {
		project := testGenerationFilledRealProject(t, testGenerationAllKindsSpec())

		project.expectPass(t, "tests/nodes/shape.test.ts", "case: two_rows", propertyTestName)
	})
	impureBodies := []struct {
		name string
		body string
	}{
		{name: "body sorts its input in place", body: testGenerationSortingShapeBody},
		{name: "body uses Math.random", body: testGenerationRandomShapeBody},
	}
	for _, impureBody := range impureBodies {
		t.Run(impureBody.name, func(t *testing.T) {
			project := testGenerationFilledRealProject(t, testGenerationAllKindsSpec())
			project.writeFile(t, "src/nodes/shape/body.ts", impureBody.body)

			project.expectFailure(t, "tests/nodes/shape.test.ts", []string{propertyTestName}, "seed", "run")
		})
	}
}

// testGenerationAllKindsWithoutReviewMutants returns the all-kinds spec whose check node declares no mutants (E10).
func testGenerationAllKindsWithoutReviewMutants() *designmodels.WorkflowSpec {
	spec := testGenerationAllKindsSpec()
	for index := range spec.Nodes {
		if spec.Nodes[index].ID == "review" {
			spec.Nodes[index].Verify.Mutants = nil
		}
	}
	return spec
}

// T26 (R16, E10, E11, E12, E13, E36): a real guard with filled fixtures catches 2/2 mutants and passes its known-good
// case; a null, array or text mutant input fails naming the file; no mutants, a guard that passes everything, and a
// guard that rejects everything each fail with their text.
func TestGeneratedCheckTestsRequireEveryMutantCaughtWithRealNode(t *testing.T) {
	emptyItemsPath := "tests/fixtures/review/mutants/empty_items.json"
	missingItemsPath := "tests/fixtures/review/mutants/missing_items.json"
	t.Run("real guard catches every mutant", func(t *testing.T) {
		project := testGenerationFilledRealProject(t, testGenerationAllKindsSpec())

		output := project.expectPass(t, "tests/nodes/review.test.ts", "mutant: empty_items is caught", "mutant: missing_items is caught", "known good: good_one passes")

		if !strings.Contains(output, "caught 2/2") {
			t.Errorf("expected the diagnostic caught 2/2\n%s", output)
		}
	})
	badInputs := []struct {
		name   string
		inputs string
	}{
		{name: "stub inputs null", inputs: "null"},
		{name: "inputs an array", inputs: "[]"},
		{name: "inputs a text", inputs: `"x"`},
	}
	for _, badInput := range badInputs {
		t.Run(badInput.name, func(t *testing.T) {
			project := testGenerationFilledRealProject(t, testGenerationAllKindsSpec())
			project.writeFile(t, emptyItemsPath, `{"schema_version":1,"node_id":"review","name":"empty_items","inputs":`+badInput.inputs+"}\n")

			project.expectFailure(t, "tests/nodes/review.test.ts", []string{"mutant: empty_items is caught"}, emptyItemsPath)
		})
	}
	t.Run("no mutants declared gets a Go bad example", func(t *testing.T) {
		project := testGenerationFilledRealProject(t, testGenerationAllKindsWithoutReviewMutants())

		project.expectPass(t, "tests/nodes/review.test.ts", "mutant: empty_list is caught")
	})
	t.Run("guard passes everything", func(t *testing.T) {
		project := testGenerationFilledRealProject(t, testGenerationAllKindsSpec())
		project.writeFile(t, "src/nodes/review/body.ts", testGenerationGuardBodyThatPassesEverything)

		project.expectFailure(t, "tests/nodes/review.test.ts", []string{"mutant: empty_items is caught", "mutant: missing_items is caught"}, "caught 0/2")
	})
	t.Run("guard rejects everything", func(t *testing.T) {
		project := testGenerationFilledRealProject(t, testGenerationAllKindsSpec())
		project.writeFile(t, "src/nodes/review/body.ts", testGenerationGuardBodyThatRejectsEverything)

		project.expectFailure(t, "tests/nodes/review.test.ts", []string{"known good: good_one passes"})
	})
	t.Run("missing mutant file", func(t *testing.T) {
		project := testGenerationFilledRealProject(t, testGenerationAllKindsSpec())
		if err := os.Remove(filepath.Join(project.folder, filepath.FromSlash(missingItemsPath))); err != nil {
			t.Fatalf("could not remove %s: %v", missingItemsPath, err)
		}

		project.expectFailure(t, "tests/nodes/review.test.ts", []string{"mutant: missing_items is caught"}, missingItemsPath)
	})
}

// T27 (R17, E14, E35): the human test passes on the compiled gate (payload, reject, timeout, approve); a definition
// whose timeout_ms is 0 or negative fails with the R17 text.
func TestGeneratedHumanTestsExerciseRejectAndTimeoutWithRealNode(t *testing.T) {
	t.Run("gate with a timeout", func(t *testing.T) {
		project := testGenerationFilledRealProject(t, testGenerationAllKindsSpec())

		project.expectPass(t, "tests/nodes/approve.test.ts", "human: payload, reject, timeout, approve")
	})
	for _, badTimeout := range []string{"0", "-1"} {
		t.Run("timeout_ms "+badTimeout, func(t *testing.T) {
			project := testGenerationFilledRealProject(t, testGenerationAllKindsSpec())
			project.replaceInFile(t, "src/nodes/approve/node.ts", `"timeout_ms":3600000`, `"timeout_ms":`+badTimeout)

			project.expectFailure(t, "tests/nodes/approve.test.ts", nil, testGenerationHumanTimeoutText)
		})
	}
}

// testGenerationAllKindsWithoutTriggerNode returns the all-kinds spec in UTC without its trigger node, so the
// workflow trigger gets tests/nodes/_trigger.test.ts.
func testGenerationAllKindsWithoutTriggerNode() *designmodels.WorkflowSpec {
	spec := testGenerationAllKindsSpec()
	spec.Trigger.Timezone = "UTC"
	spec.Nodes = spec.Nodes[1:]
	spec.Nodes[0].In = nil
	spec.Edges = spec.Edges[1:]
	return spec
}

// T28 (R18, R19, E21, E22, E25): the London trigger node test and the UTC workflow trigger test agree with Go's cron
// over every window; a src/workflow.ts whose cron differs from the plan fails naming both expressions.
func TestGeneratedTriggerTestsAgreeWithGoCronWithRealNode(t *testing.T) {
	t.Run("London trigger node", func(t *testing.T) {
		project := testGenerationFilledRealProject(t, testGenerationAllKindsSpec())

		project.expectPass(t, "tests/nodes/start.test.ts", "trigger: offset change 2027-03-28T01:00:00Z", "trigger: offset change 2027-10-31T01:00:00Z",
			"trigger: month 2027-01-31", "trigger: month 2027-02-27", "trigger: year 2027-12-31")
	})
	t.Run("UTC workflow trigger", func(t *testing.T) {
		project := testGenerationFilledRealProject(t, testGenerationAllKindsWithoutTriggerNode())

		project.expectPass(t, "tests/nodes/_trigger.test.ts", "trigger: month 2027-01-31", "trigger: month 2027-02-27", "trigger: year 2027-12-31")
	})
	t.Run("trigger without tz uses the compiled owner zone", func(t *testing.T) {
		project := testGenerationFilledRealProject(t, testGenerationAllKindsWithoutTriggerZone())

		project.expectPass(t, "tests/nodes/start.test.ts", "trigger: offset change 2027-03-28T01:00:00Z", "trigger: month 2027-01-31")
	})
	t.Run("workflow.ts changed without regenerating", func(t *testing.T) {
		project := testGenerationFilledRealProject(t, testGenerationAllKindsSpec())
		project.replaceInFile(t, "src/workflow.ts", `"cron":"0 9,13,18 * * 1-5"`, `"cron":"0 10 * * 1-5"`)

		project.expectFailure(t, "tests/nodes/start.test.ts", nil, "0 9,13,18 * * 1-5", "0 10 * * 1-5")
	})
}

// T29 (R20, E30, E31, E32): the store test (restart, unique keys), the wait test (exactly 7 200 000 ms for 2h) and
// the map test (2 items pass, 1001 throw fan_out_too_large) pass on the compiled runtime.
func TestGeneratedStoreWaitAndMapTestsPassWithRealNode(t *testing.T) {
	project := testGenerationFilledRealProject(t, testGenerationAllKindsSpec())

	project.expectPass(t, "tests/nodes/remember.test.ts", "store: survives restart, keys are unique")
	project.expectPass(t, "tests/nodes/pause.test.ts", "wait: honours timeout")
	project.expectPass(t, "tests/nodes/each.test.ts", "map: fan-out is bounded")

	pauseNode, err := os.ReadFile(filepath.Join(project.folder, "src", "nodes", "pause", "node.ts"))
	if err != nil || !strings.Contains(string(pauseNode), `"timeout_ms":7200000`) {
		t.Errorf("expected the wait node to carry timeout_ms 7200000 for 2h, got %v\n%s", err, pauseNode)
	}
}

// testGenerationAllKindsWithAsserts returns the all-kinds spec with these shape asserts and, when fetchFixtures is
// false, a fetch node with an assert but no recording.
func testGenerationAllKindsWithAsserts(shapeAsserts []string, fetchFixtures bool) *designmodels.WorkflowSpec {
	spec := testGenerationAllKindsSpec()
	for index := range spec.Nodes {
		if spec.Nodes[index].ID == "shape" {
			spec.Nodes[index].Verify.Assert = shapeAsserts
		}
		if spec.Nodes[index].ID == "fetch" && !fetchFixtures {
			spec.Nodes[index].Verify.Fixtures = nil
		}
	}
	return spec
}

// T30 (R08, R14, E26, E27, E35): a true assert passes and a false one fails; an unsupported assert fails with the
// R08 text (never skipped); an assert on an action without a recording fails with "assert needs a recorded fixture".
func TestGeneratedAssertsFailClosedWithRealNode(t *testing.T) {
	t.Run("true assert passes, ledger assert is left to L3", func(t *testing.T) {
		project := testGenerationFilledRealProject(t, testGenerationAllKindsWithAsserts([]string{"out.count == 2", "ledger: at most 3 per day"}, true))

		project.expectPass(t, "tests/nodes/shape.test.ts", "case: two_rows")
	})
	t.Run("false assert fails", func(t *testing.T) {
		project := testGenerationFilledRealProject(t, testGenerationAllKindsWithAsserts([]string{"out.count == 3"}, true))

		project.expectFailure(t, "tests/nodes/shape.test.ts", []string{"case: two_rows"}, "out.count == 3")
	})
	t.Run("unsupported assert fails closed", func(t *testing.T) {
		project := testGenerationFilledRealProject(t, testGenerationAllKindsWithAsserts([]string{"out.count > 3"}, true))

		project.expectFailure(t, "tests/nodes/shape.test.ts", nil, "out.count > 3", testGenerationAssertProblem)
	})
	t.Run("assert on an action without a recording", func(t *testing.T) {
		project := testGenerationFilledRealProject(t, testGenerationAllKindsWithAsserts([]string{"out.count == 2"}, false))

		project.expectFailure(t, "tests/nodes/fetch.test.ts", nil, "assert needs a recorded fixture: out.items != null")
	})
}
