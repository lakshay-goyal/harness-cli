package build_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"reflect"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	build "harness_cli/internal/services/build"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// testGenerationGeneratorFor returns the generator of one kind from newNodeTestGenerators, or fails the test.
func testGenerationGeneratorFor(t *testing.T, kind string) types.NodeTestGenerator {
	t.Helper()

	for _, generator := range build.NewNodeTestGenerators() {
		if generator.Kind() == kind {
			return generator
		}
	}
	t.Fatalf("expected a test generator for kind %q", kind)
	return nil
}

// testGenerationPlanJSON returns json.Marshal of a plan, or fails the test.
func testGenerationPlanJSON(t *testing.T, plan types.NodeTestPlan) string {
	t.Helper()

	encoded, err := json.Marshal(plan)
	if err != nil {
		t.Fatalf("could not marshal the plan: %v", err)
	}
	return string(encoded)
}

// newTestGenerationServiceWithLogger builds the service on the embedded node test templates.
func newTestGenerationServiceWithLogger(t *testing.T, logger *slog.Logger) types.TestGenerationService {
	t.Helper()

	service, err := build.NewTestGenerationService(assets.NodeTestTemplateFiles, logger)
	if err != nil {
		t.Fatalf("could not build the test generation service: %v", err)
	}
	return service
}

// newTestGenerationServiceForTest builds the service on the embedded templates with a silent logger.
func newTestGenerationServiceForTest(t *testing.T) types.TestGenerationService {
	t.Helper()

	return newTestGenerationServiceWithLogger(t, testutil.DiscardLogger())
}

// testGenerationXPostingSpec loads the S05 x_posting test data (six nodes, guard mutants, next_post verify block).
func testGenerationXPostingSpec(t *testing.T) *designmodels.WorkflowSpec {
	t.Helper()

	fileStore := testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", designmodels.DefaultSpecPath)
	spec, err := designrepositories.NewSpecRepository(fileStore).FindSpec(designmodels.DefaultSpecPath)
	if err != nil {
		t.Fatalf("could not load x_posting_valid.yaml: %v", err)
	}
	return spec
}

// testGenerationSupportPaths lists the §4.3 support files in byte order.
func testGenerationSupportPaths() []string {
	return []string{
		"tests/nodes/support/action_block_tests.ts",
		"tests/nodes/support/action_tests.ts",
		"tests/nodes/support/check_tests.ts",
		"tests/nodes/support/control_tests.ts",
		"tests/nodes/support/human_tests.ts",
		"tests/nodes/support/node_test_kit.ts",
		"tests/nodes/support/transform_tests.ts",
		"tests/nodes/support/trigger_tests.ts",
		"tests/nodes/support/value_rules.json",
	}
}

// testGenerationRecordingStore records every path written, in order, and passes every call on.
type testGenerationRecordingStore struct {
	types.FileStore
	writtenPaths []string
}

// WriteFile records the path and writes the file.
func (store *testGenerationRecordingStore) WriteFile(relativePath string, data []byte) error {
	store.writtenPaths = append(store.writtenPaths, relativePath)
	return store.FileStore.WriteFile(relativePath, data)
}

// newTestGenerationRecordingStore returns a recording store on an empty memory store.
func newTestGenerationRecordingStore() *testGenerationRecordingStore {
	return &testGenerationRecordingStore{FileStore: storage.NewMemoryFileStore()}
}

// testGenerationFailOnPathFileStore fails WriteFile on failWritePath and FileExists on failExistsPath with ErrDiskFull.
type testGenerationFailOnPathFileStore struct {
	types.FileStore
	failWritePath  string
	failExistsPath string
}

// WriteFile fails on the chosen path.
func (store *testGenerationFailOnPathFileStore) WriteFile(relativePath string, data []byte) error {
	if relativePath == store.failWritePath {
		return testutil.ErrDiskFull
	}
	return store.FileStore.WriteFile(relativePath, data)
}

// FileExists fails on the chosen path.
func (store *testGenerationFailOnPathFileStore) FileExists(relativePath string) (bool, error) {
	if relativePath == store.failExistsPath {
		return false, testutil.ErrDiskFull
	}
	return store.FileStore.FileExists(relativePath)
}

// testGenerationCountingFailingStore fails write number failOnWrite (1-based) with ErrDiskFull and remembers its path.
type testGenerationCountingFailingStore struct {
	types.FileStore
	failOnWrite  int
	writeCount   int
	failedPath   string
	writtenPaths []string
}

// WriteFile counts the write and fails the chosen one.
func (store *testGenerationCountingFailingStore) WriteFile(relativePath string, data []byte) error {
	store.writeCount++
	if store.writeCount == store.failOnWrite {
		store.failedPath = relativePath
		return testutil.ErrDiskFull
	}
	store.writtenPaths = append(store.writtenPaths, relativePath)
	return store.FileStore.WriteFile(relativePath, data)
}

// testGenerationReadFile reads one output or fails the test.
func testGenerationReadFile(t *testing.T, fileStore types.FileStore, path string) string {
	t.Helper()

	data, err := fileStore.ReadFile(path)
	if err != nil {
		t.Fatalf("expected output %q, got %v", path, err)
	}
	return string(data)
}

// testGenerationPlanFromTestFile reads the plan JSON out of a generated test file: the text between the describe
// call's "(" and the argument list ending, for example ", nodeModule, schemas);".
func testGenerationPlanFromTestFile(t *testing.T, content string, describeCall string, argumentEnding string) types.NodeTestPlan {
	t.Helper()

	_, afterCall, found := strings.Cut(content, describeCall+"(")
	if !found {
		t.Fatalf("expected a %s( call in\n%s", describeCall, content)
	}
	planText, _, found := strings.Cut(afterCall, argumentEnding)
	if !found {
		t.Fatalf("expected the call to end with %q in\n%s", argumentEnding, content)
	}
	var plan types.NodeTestPlan
	if err := json.Unmarshal([]byte(planText), &plan); err != nil {
		t.Fatalf("expected the plan to be JSON, got %q: %v", planText, err)
	}
	return plan
}

// testGenerationContains reports whether a list holds a value.
func testGenerationContains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// testGenerationExpectInvalidInput fails the test unless err is ErrInvalidInput for that field with exit 2.
func testGenerationExpectInvalidInput(t *testing.T, err error, field string) {
	t.Helper()

	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
	if invalidInput.Field != field || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected field %q and exit 2, got %q and %d", field, invalidInput.Field, sharederrors.ExitCodeFor(err))
	}
}

// T12 (R01, E01): a nil spec is ErrInvalidInput "spec" and a nil store is ErrInvalidInput "out", both exit 2, and
// nothing is written.
func TestGenerateNodeTestsRejectsNilSpecOrStore(t *testing.T) {
	service := newTestGenerationServiceForTest(t)
	recordingStore := newTestGenerationRecordingStore()

	nilSpecPaths, nilSpecError := service.GenerateNodeTests(nil, recordingStore)
	nilStorePaths, nilStoreError := service.GenerateNodeTests(testGenerationXPostingSpec(t), nil)

	testGenerationExpectInvalidInput(t, nilSpecError, "spec")
	testGenerationExpectInvalidInput(t, nilStoreError, "out")
	if nilSpecPaths != nil || nilStorePaths != nil {
		t.Errorf("expected no paths on error, got %v and %v", nilSpecPaths, nilStorePaths)
	}
	if len(recordingStore.writtenPaths) != 0 {
		t.Errorf("expected nothing written, got %v", recordingStore.writtenPaths)
	}
}

// T13 (R02, R03, R06, R07, R08): x_posting gets one test file per action, check and human node, none for the llm
// node, the workflow-trigger test, the support files and the guard mutant stubs; the list is sorted, every path
// exists, and the action file is the §4.3 template around valid plan JSON.
func TestGenerateNodeTestsWritesOneFilePerSupportedNodeAndReturnsSortedPaths(t *testing.T) {
	service := newTestGenerationServiceForTest(t)
	outputStore := storage.NewMemoryFileStore()

	paths, err := service.GenerateNodeTests(testGenerationXPostingSpec(t), outputStore)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectedPaths := []string{
		"tests/fixtures/guard/cases/good_example.json",
		"tests/fixtures/guard/mutants/banned_term.json",
		"tests/fixtures/guard/mutants/dead_link.json",
		"tests/fixtures/guard/mutants/duplicate_post.json",
		"tests/nodes/_trigger.test.ts",
		"tests/nodes/approve.test.ts",
		"tests/nodes/guard.test.ts",
		"tests/nodes/next_post.test.ts",
		"tests/nodes/publish.test.ts",
		"tests/nodes/record.test.ts",
	}
	expectedPaths = append(expectedPaths, testGenerationSupportPaths()...)
	if !reflect.DeepEqual(paths, expectedPaths) {
		t.Fatalf("expected paths\n%v\ngot\n%v", strings.Join(expectedPaths, "\n"), strings.Join(paths, "\n"))
	}
	for _, path := range paths {
		testGenerationReadFile(t, outputStore, path)
	}
	actionFile := testGenerationReadFile(t, outputStore, "tests/nodes/next_post.test.ts")
	expectedHeader := "// generated by forge (S39) from verify blocks; do not edit\n" +
		"import { describeActionNode } from \"./support/action_tests.ts\";\n" +
		"import * as nodeModule from \"../../src/nodes/next_post/node.ts\";\n" +
		"import { schemas } from \"../../src/schemas.ts\";\n" +
		"describeActionNode("
	if !strings.HasPrefix(actionFile, expectedHeader) || !strings.HasSuffix(actionFile, ", nodeModule, schemas);\n") {
		t.Errorf("expected the §4.3 action template, got\n%s", actionFile)
	}
	plan := testGenerationPlanFromTestFile(t, actionFile, "describeActionNode", ", nodeModule, schemas);")
	if plan.NodeID != "next_post" || len(plan.Fixtures) != 1 || plan.Fixtures[0].Problem != testGenerationFixtureProblem("tests/fixtures/calendar.csv") {
		t.Errorf("expected the calendar.csv recording to carry the §4.4 problem, got %+v", plan.Fixtures)
	}
	testGenerationExpectAsserts(t, plan.Asserts, []types.PlanAssert{
		{Text: "out.status == 'queued'"},
		{Text: "out.scheduled_for <= now()", Problem: testGenerationAssertProblem},
	})
	guardFile := testGenerationReadFile(t, outputStore, "tests/nodes/guard.test.ts")
	if !strings.Contains(guardFile, "describeCheckNode(") || !strings.Contains(guardFile, `"../../src/nodes/guard/node.ts"`) {
		t.Errorf("expected the check template for guard, got\n%s", guardFile)
	}
}

// T14 (R02, E02, E03, E33): only support files for llm/agent-only or empty specs; _trigger.test.ts only for a
// schedule or poll trigger without a trigger node; a node named "trigger" still gets its own file.
func TestGenerateNodeTestsWritesWorkflowTriggerTestOnlyWithoutTriggerNode(t *testing.T) {
	llmNode := designmodels.SpecNode{ID: "write_text", Kind: designmodels.NodeKindLLM, Model: "tier:fast", Prompt: "x"}
	agentNode := designmodels.SpecNode{ID: "research", Kind: designmodels.NodeKindAgent, Tools: []string{"web_search"}, StepCap: 5}
	triggerNode := designmodels.SpecNode{ID: "start", Kind: designmodels.NodeKindTrigger}
	transformNamedTrigger := designmodels.SpecNode{ID: "trigger", Kind: designmodels.NodeKindTransform}
	schedule := designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * 1-5", Timezone: "Europe/London"}
	poll := designmodels.SpecTrigger{Type: designmodels.SpecTriggerPoll, Every: "15m", Timezone: "UTC"}
	testCases := []struct {
		name            string
		trigger         designmodels.SpecTrigger
		nodes           []designmodels.SpecNode
		expectedPresent []string
		expectedAbsent  []string
		onlySupport     bool
	}{
		{name: "llm and agent only, webhook", trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerWebhook}, nodes: []designmodels.SpecNode{llmNode, agentNode}, onlySupport: true},
		{name: "no nodes, webhook", trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerWebhook}, nodes: []designmodels.SpecNode{}, onlySupport: true},
		{name: "schedule without trigger node", trigger: schedule, nodes: []designmodels.SpecNode{transformNamedTrigger},
			expectedPresent: []string{"tests/nodes/_trigger.test.ts", "tests/nodes/trigger.test.ts"}},
		{name: "schedule with trigger node", trigger: schedule, nodes: []designmodels.SpecNode{triggerNode},
			expectedPresent: []string{"tests/nodes/start.test.ts"}, expectedAbsent: []string{"tests/nodes/_trigger.test.ts"}},
		{name: "poll without trigger node", trigger: poll, nodes: []designmodels.SpecNode{llmNode},
			expectedPresent: []string{"tests/nodes/_trigger.test.ts"}, expectedAbsent: []string{"tests/nodes/write_text.test.ts"}},
		{name: "poll with trigger node", trigger: poll, nodes: []designmodels.SpecNode{triggerNode},
			expectedPresent: []string{"tests/nodes/start.test.ts"}, expectedAbsent: []string{"tests/nodes/_trigger.test.ts"}},
		{name: "manual without trigger node", trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual}, nodes: []designmodels.SpecNode{}, onlySupport: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := typeScriptTargetSpecWithNodes(testCase.nodes, nil)
			spec.Trigger = testCase.trigger
			outputStore := storage.NewMemoryFileStore()

			paths, err := newTestGenerationServiceForTest(t).GenerateNodeTests(spec, outputStore)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if testCase.onlySupport && !reflect.DeepEqual(paths, testGenerationSupportPaths()) {
				t.Errorf("expected only the support files, got %v", paths)
			}
			for _, expectedPath := range testCase.expectedPresent {
				if !testGenerationContains(paths, expectedPath) {
					t.Errorf("expected %s, got %v", expectedPath, paths)
				}
			}
			for _, absentPath := range testCase.expectedAbsent {
				if testGenerationContains(paths, absentPath) {
					t.Errorf("expected no %s, got %v", absentPath, paths)
				}
			}
		})
	}
}

// testGenerationAllKindsWithoutTriggerZone returns the all-kinds spec whose schedule trigger has no tz, so S34
// compiles it in the intent's owner_timezone.
func testGenerationAllKindsWithoutTriggerZone() *designmodels.WorkflowSpec {
	spec := testGenerationAllKindsSpec()
	spec.Trigger.Timezone = ""
	return spec
}

// testGenerationTriggerPlanOf reads the plan of the all-kinds trigger node out of tests/nodes/start.test.ts.
func testGenerationTriggerPlanOf(t *testing.T, outputStore types.FileStore) *types.PlanTrigger {
	t.Helper()

	content := testGenerationReadFile(t, outputStore, "tests/nodes/start.test.ts")
	plan := testGenerationPlanFromTestFile(t, content, "describeTriggerNode", ", nodeModule, workflow.trigger);")
	if plan.Trigger == nil {
		t.Fatalf("expected a trigger plan in\n%s", content)
	}
	return plan.Trigger
}

// A schedule trigger without tz is tested in the zone S34 compiled into src/workflow.ts (the intent's
// owner_timezone); without a compiled workflow the blank zone stays the plan's problem (R18).
func TestGenerateNodeTestsUsesTheCompiledZoneForATriggerWithoutTz(t *testing.T) {
	t.Run("compiled with the owner zone", func(t *testing.T) {
		spec := testGenerationAllKindsWithoutTriggerZone()
		outputStore := storage.NewMemoryFileStore()
		if _, err := newRealTypeScriptTargetForTest(t).Compile(spec, testutil.NewJobSearchIntent(), outputStore); err != nil {
			t.Fatalf("expected the spec to compile, got %v", err)
		}

		_, err := newTestGenerationServiceForTest(t).GenerateNodeTests(spec, outputStore)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		triggerPlan := testGenerationTriggerPlanOf(t, outputStore)
		if triggerPlan.TimeZone != "Europe/Berlin" || triggerPlan.Problem != "" || len(triggerPlan.Windows) == 0 {
			t.Errorf("expected Europe/Berlin windows and no problem, got zone %q, problem %q, %d windows", triggerPlan.TimeZone, triggerPlan.Problem, len(triggerPlan.Windows))
		}
		if spec.Trigger.Timezone != "" {
			t.Errorf("expected the caller's spec unchanged, got tz %q", spec.Trigger.Timezone)
		}
	})
	t.Run("no compiled workflow", func(t *testing.T) {
		outputStore := storage.NewMemoryFileStore()

		_, err := newTestGenerationServiceForTest(t).GenerateNodeTests(testGenerationAllKindsWithoutTriggerZone(), outputStore)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if triggerPlan := testGenerationTriggerPlanOf(t, outputStore); triggerPlan.Problem != build.BlankTriggerZoneText {
			t.Errorf("expected the blank zone problem, got %q", triggerPlan.Problem)
		}
	})
	t.Run("trigger line is not JSON", func(t *testing.T) {
		outputStore := storage.NewMemoryFileStore()
		if err := outputStore.WriteFile(build.CompiledWorkflowPath, []byte("export const trigger: WorkflowTrigger = {broken};\n")); err != nil {
			t.Fatalf("could not write %s: %v", build.CompiledWorkflowPath, err)
		}

		paths, err := newTestGenerationServiceForTest(t).GenerateNodeTests(testGenerationAllKindsWithoutTriggerZone(), outputStore)

		var writingError *builderrors.ErrWritingCompiledProject
		if !errors.As(err, &writingError) || writingError.Path != build.CompiledWorkflowPath || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Fatalf("expected ErrWritingCompiledProject naming %s with exit 1, got %v", build.CompiledWorkflowPath, err)
		}
		if paths != nil {
			t.Errorf("expected no paths on error, got %v", paths)
		}
	})
	t.Run("src/workflow.ts cannot be read", func(t *testing.T) {
		paths, err := newTestGenerationServiceForTest(t).GenerateNodeTests(testGenerationAllKindsWithoutTriggerZone(), testutil.FailingFileStore{})

		testGenerationExpectWritingError(t, err, build.CompiledWorkflowPath)
		if paths != nil {
			t.Errorf("expected no paths on error, got %v", paths)
		}
	})
}

// T15 (R05, R06, E05, E11): an existing fixture stub, with real inputs or even corrupt, is kept byte for byte, never
// written, and still listed; a missing one is written.
func TestGenerateNodeTestsKeepsExistingFixtureStubs(t *testing.T) {
	realInputs := "{\"schema_version\":1,\"node_id\":\"guard\",\"name\":\"dead_link\",\"inputs\":{\"draft\":{\"text\":\"x\"}}}\n"
	corruptContent := "{not json"
	recordingStore := newTestGenerationRecordingStore()
	if err := recordingStore.FileStore.WriteFile("tests/fixtures/guard/mutants/dead_link.json", []byte(realInputs)); err != nil {
		t.Fatalf("could not prepare the stub: %v", err)
	}
	if err := recordingStore.FileStore.WriteFile("tests/fixtures/guard/mutants/banned_term.json", []byte(corruptContent)); err != nil {
		t.Fatalf("could not prepare the stub: %v", err)
	}

	paths, err := newTestGenerationServiceForTest(t).GenerateNodeTests(testGenerationXPostingSpec(t), recordingStore)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if content := testGenerationReadFile(t, recordingStore, "tests/fixtures/guard/mutants/dead_link.json"); content != realInputs {
		t.Errorf("expected the filled stub kept, got %q", content)
	}
	if content := testGenerationReadFile(t, recordingStore, "tests/fixtures/guard/mutants/banned_term.json"); content != corruptContent {
		t.Errorf("expected the corrupt stub kept, got %q", content)
	}
	duplicateContent := testGenerationReadFile(t, recordingStore, "tests/fixtures/guard/mutants/duplicate_post.json")
	duplicate := testGenerationDecodeFixture(t, duplicateContent)
	if duplicate["name"] != "duplicate_post" || duplicate["origin"] != "generated" {
		t.Errorf("expected the missing duplicate_post written as a generated fixture, got %q", duplicateContent)
	}
	for _, keptPath := range []string{"tests/fixtures/guard/mutants/dead_link.json", "tests/fixtures/guard/mutants/banned_term.json"} {
		if testGenerationContains(recordingStore.writtenPaths, keptPath) {
			t.Errorf("expected %s never written", keptPath)
		}
		if !testGenerationContains(paths, keptPath) {
			t.Errorf("expected the kept %s in the returned paths %v", keptPath, paths)
		}
	}
}

// testGenerationKinds lists the eight kinds that have a template folder, for the in-memory templates.
func testGenerationKinds() []string {
	return []string{"action", "transform", "check", "human", "trigger", "store", "wait", "map"}
}

// testGenerationTestTemplates returns a small node test template tree inside assets.NodeTestTemplateDirectory.
func testGenerationTestTemplates() fstest.MapFS {
	root := assets.NodeTestTemplateDirectory + "/"
	templateFiles := fstest.MapFS{
		root + "workflow_trigger/tests/nodes/_trigger.test.ts.tmpl": {Data: []byte("trigger(<% .PlanJSON %>);\n")},
		root + "support/tests/nodes/support/node_test_kit.ts":       {Data: []byte("export const kit = 1;\n")},
	}
	for _, kind := range testGenerationKinds() {
		templateFiles[root+"kinds/"+kind+"/tests/nodes/NODE_ID.test.ts.tmpl"] = &fstest.MapFile{Data: []byte("// <% .NodeID %>\nrun(<% .PlanJSON %>);\n")}
	}
	return templateFiles
}

// testGenerationTestTemplatesWith returns the small template tree plus one file (or one replaced file).
func testGenerationTestTemplatesWith(path string, content string) fstest.MapFS {
	templateFiles := testGenerationTestTemplates()
	templateFiles[assets.NodeTestTemplateDirectory+"/"+path] = &fstest.MapFile{Data: []byte(content)}
	return templateFiles
}

// testGenerationTestTemplatesWithout returns the small template tree without every file under one folder.
func testGenerationTestTemplatesWithout(folder string) fstest.MapFS {
	templateFiles := testGenerationTestTemplates()
	for templatePath := range templateFiles {
		if strings.HasPrefix(templatePath, assets.NodeTestTemplateDirectory+"/"+folder) {
			delete(templateFiles, templatePath)
		}
	}
	return templateFiles
}

// testGenerationExpectRenderingError fails the test unless err is ErrRenderingTemplate (exit 1) naming the template.
func testGenerationExpectRenderingError(t *testing.T, err error, templatePath string) {
	t.Helper()

	var renderingError *builderrors.ErrRenderingTemplate
	if !errors.As(err, &renderingError) {
		t.Fatalf("expected ErrRenderingTemplate, got %v", err)
	}
	if templatePath != "" && !strings.Contains(renderingError.TemplatePath+" "+err.Error(), templatePath) {
		t.Errorf("expected the error to name %s, got %v", templatePath, err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit 1, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T16 (R04, R24, E08, E09, E16): a template that does not parse, or a missing kind, workflow trigger or support
// folder, stops NewTestGenerationService; a template that
// fails when executed, or two outputs on one path, stop GenerateNodeTests with ErrRenderingTemplate and nothing
// written. The small templates themselves work.
func TestGenerateNodeTestsFailsOnTemplateErrorsAndWritesNothing(t *testing.T) {
	checkTemplate := "kinds/check/tests/nodes/NODE_ID.test.ts.tmpl"
	_, parseError := build.NewTestGenerationService(testGenerationTestTemplatesWith(checkTemplate, "run(<% .PlanJSON"), testutil.DiscardLogger())
	testGenerationExpectRenderingError(t, parseError, checkTemplate)

	missingFolderCases := []struct {
		name          string
		templateFiles fstest.MapFS
		namedFolder   string
	}{
		{name: "kind template missing", templateFiles: testGenerationTestTemplatesWithout("kinds/check/"), namedFolder: "kinds/check"},
		{name: "workflow trigger template missing", templateFiles: testGenerationTestTemplatesWithout("workflow_trigger/"), namedFolder: "workflow_trigger"},
		{name: "support modules missing", templateFiles: testGenerationTestTemplatesWithout("support/"), namedFolder: "support"},
		{name: "wrong file system wired", templateFiles: fstest.MapFS{"typescript/project/src/main.ts": {Data: []byte("main();\n")}}, namedFolder: "kinds/action"},
	}
	for _, missingFolderCase := range missingFolderCases {
		t.Run(missingFolderCase.name, func(t *testing.T) {
			service, err := build.NewTestGenerationService(missingFolderCase.templateFiles, testutil.DiscardLogger())

			testGenerationExpectRenderingError(t, err, assets.NodeTestTemplateDirectory+"/"+missingFolderCase.namedFolder)
			if service != nil {
				t.Errorf("expected no service, got %v", service)
			}
		})
	}

	testCases := []struct {
		name          string
		templateFiles fstest.MapFS
		namedPath     string
	}{
		{name: "template fails when executed", templateFiles: testGenerationTestTemplatesWith(checkTemplate, "run(<% .Missing %>);\n"), namedPath: checkTemplate},
		{name: "two outputs share a path", templateFiles: testGenerationTestTemplatesWith("kinds/human/tests/nodes/support/node_test_kit.ts", "export const clash = 1;\n")},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service, err := build.NewTestGenerationService(testCase.templateFiles, testutil.DiscardLogger())
			if err != nil {
				t.Fatalf("expected the templates to parse, got %v", err)
			}
			recordingStore := newTestGenerationRecordingStore()

			paths, generateError := service.GenerateNodeTests(testGenerationXPostingSpec(t), recordingStore)

			testGenerationExpectRenderingError(t, generateError, testCase.namedPath)
			if paths != nil || len(recordingStore.writtenPaths) != 0 {
				t.Errorf("expected nothing written, got %v and %v", paths, recordingStore.writtenPaths)
			}
		})
	}

	t.Run("small templates work", func(t *testing.T) {
		service, err := build.NewTestGenerationService(testGenerationTestTemplates(), testutil.DiscardLogger())
		if err != nil {
			t.Fatalf("expected the templates to parse, got %v", err)
		}
		outputStore := storage.NewMemoryFileStore()

		_, generateError := service.GenerateNodeTests(testGenerationXPostingSpec(t), outputStore)

		if generateError != nil {
			t.Fatalf("expected no error, got %v", generateError)
		}
		if content := testGenerationReadFile(t, outputStore, "tests/nodes/guard.test.ts"); !strings.HasPrefix(content, "// guard\nrun({\"schema_version\":1,\"node_id\":\"guard\"") {
			t.Errorf("expected the rendered small template, got %q", content)
		}
	})
}

// testGenerationExpectWritingError fails the test unless err is ErrWritingCompiledProject (exit 1) naming path,
// with the disk error kept.
func testGenerationExpectWritingError(t *testing.T, err error, path string) {
	t.Helper()

	var writingError *builderrors.ErrWritingCompiledProject
	if !errors.As(err, &writingError) {
		t.Fatalf("expected ErrWritingCompiledProject, got %v", err)
	}
	if writingError.Path != path || !strings.Contains(err.Error(), path) {
		t.Errorf("expected the path %q named, got %q (%v)", path, writingError.Path, err)
	}
	if !errors.Is(err, testutil.ErrDiskFull) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected the disk error kept and exit 1, got %v (exit %d)", err, sharederrors.ExitCodeFor(err))
	}
}

// T17 (R23, E06, E07, E13): a WriteFile failure on the first, third or last file, or a FileExists failure for a
// stub, is ErrWritingCompiledProject (exit 1) naming that path.
func TestGenerateNodeTestsMapsStoreFailuresToWritingCompiledProject(t *testing.T) {
	cleanPaths, err := newTestGenerationServiceForTest(t).GenerateNodeTests(testGenerationXPostingSpec(t), storage.NewMemoryFileStore())
	if err != nil {
		t.Fatalf("expected a clean run, got %v", err)
	}
	for _, failOnWrite := range []int{1, 3, len(cleanPaths)} {
		t.Run("write fails", func(t *testing.T) {
			failingStore := &testGenerationCountingFailingStore{FileStore: storage.NewMemoryFileStore(), failOnWrite: failOnWrite}

			paths, generateError := newTestGenerationServiceForTest(t).GenerateNodeTests(testGenerationXPostingSpec(t), failingStore)

			if failingStore.failedPath == "" {
				t.Fatalf("expected write %d to be attempted, got %d writes", failOnWrite, failingStore.writeCount)
			}
			testGenerationExpectWritingError(t, generateError, failingStore.failedPath)
			if paths != nil {
				t.Errorf("expected no paths on error, got %v", paths)
			}
		})
	}

	t.Run("FileExists fails for a stub", func(t *testing.T) {
		stubPath := "tests/fixtures/guard/mutants/dead_link.json"
		failingStore := &testGenerationFailOnPathFileStore{FileStore: storage.NewMemoryFileStore(), failExistsPath: stubPath}

		_, generateError := newTestGenerationServiceForTest(t).GenerateNodeTests(testGenerationXPostingSpec(t), failingStore)

		testGenerationExpectWritingError(t, generateError, stubPath)
	})

	t.Run("WriteFile fails for a stub", func(t *testing.T) {
		stubPath := "tests/fixtures/guard/mutants/duplicate_post.json"
		failingStore := &testGenerationFailOnPathFileStore{FileStore: storage.NewMemoryFileStore(), failWritePath: stubPath}

		_, generateError := newTestGenerationServiceForTest(t).GenerateNodeTests(testGenerationXPostingSpec(t), failingStore)

		testGenerationExpectWritingError(t, generateError, stubPath)
	})
}

// testGenerationReadAll reads every listed path of a store into a map.
func testGenerationReadAll(t *testing.T, fileStore types.FileStore, paths []string) map[string]string {
	t.Helper()

	contents := map[string]string{}
	for _, path := range paths {
		contents[path] = testGenerationReadFile(t, fileStore, path)
	}
	return contents
}

// T18 (R22, E20, E22, E33, E34): two runs on fresh stores, and a second run on the same store, give the same paths
// and bytes; text with </script>, quotes, <% %>, U+2028 and unicode only reaches a test file escaped inside JSON.
func TestGenerateNodeTestsIsDeterministic(t *testing.T) {
	spec := testGenerationXPostingSpec(t)
	spec.Nodes[0].Verify.Assert = append(spec.Nodes[0].Verify.Assert, "out.text == '</script> \"quoted\" <% .Raw %> \u2028 é'")
	spec.Nodes[2].Verify.Fixtures = []string{`</script>"x"`}
	service := newTestGenerationServiceForTest(t)
	firstStore := storage.NewMemoryFileStore()
	secondStore := storage.NewMemoryFileStore()

	firstPaths, firstError := service.GenerateNodeTests(spec, firstStore)
	secondPaths, secondError := service.GenerateNodeTests(spec, secondStore)
	againPaths, againError := service.GenerateNodeTests(spec, firstStore)

	if firstError != nil || secondError != nil || againError != nil {
		t.Fatalf("expected no errors, got %v, %v and %v", firstError, secondError, againError)
	}
	if !reflect.DeepEqual(firstPaths, secondPaths) || !reflect.DeepEqual(firstPaths, againPaths) {
		t.Fatalf("expected the same paths, got %v, %v and %v", firstPaths, secondPaths, againPaths)
	}
	firstContents := testGenerationReadAll(t, firstStore, firstPaths)
	if secondContents := testGenerationReadAll(t, secondStore, secondPaths); !reflect.DeepEqual(firstContents, secondContents) {
		t.Error("expected byte-identical files from two fresh runs")
	}
	for path, content := range firstContents {
		if !strings.HasSuffix(path, ".test.ts") {
			continue
		}
		for _, rawText := range []string{"</script>", "<% .Raw", "\u2028", "<%", "%>"} {
			if strings.Contains(content, rawText) {
				t.Errorf("%s holds the raw text %q; it must be escaped inside JSON", path, rawText)
			}
		}
		if strings.Contains(content, `"asserts":null`) || strings.Contains(content, `"fixtures":null`) || strings.Contains(content, `"mutants":null`) {
			t.Errorf("%s has a null list, expected []", path)
		}
	}
	if !strings.Contains(firstContents["tests/nodes/next_post.test.ts"], `\u003c/script\u003e`) {
		t.Error("expected </script> escaped as \\u003c/script\\u003e in next_post.test.ts")
	}
}

// testGenerationLogRecords decodes every JSON log line in the buffer.
func testGenerationLogRecords(t *testing.T, logBuffer *bytes.Buffer) []map[string]any {
	t.Helper()

	records := []map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(logBuffer.String()), "\n") {
		if line == "" {
			continue
		}
		record := map[string]any{}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("expected a JSON log line, got %q: %v", line, err)
		}
		records = append(records, record)
	}
	return records
}

// T19 (R06, D14, E48): the run logs "node tests generated" with the number of nodes that got a test file, the number
// of returned paths and the number of kept stubs, and logs no plan text, assert text or fixture names.
func TestGenerateNodeTestsLogsCountsOnly(t *testing.T) {
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuffer, nil))
	outputStore := storage.NewMemoryFileStore()
	keptStub := "{\"schema_version\":1,\"node_id\":\"guard\",\"name\":\"dead_link\",\"inputs\":{}}\n"
	if err := outputStore.WriteFile("tests/fixtures/guard/mutants/dead_link.json", []byte(keptStub)); err != nil {
		t.Fatalf("could not prepare the stub: %v", err)
	}

	paths, err := newTestGenerationServiceWithLogger(t, logger).GenerateNodeTests(testGenerationXPostingSpec(t), outputStore)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	var generatedRecord map[string]any
	for _, record := range testGenerationLogRecords(t, &logBuffer) {
		if record["msg"] == "node tests generated" {
			generatedRecord = record
		}
	}
	if generatedRecord == nil {
		t.Fatalf("expected a \"node tests generated\" log line, got %s", logBuffer.String())
	}
	expectedCounts := map[string]float64{"nodes": 5, "files": float64(len(paths)), "kept": 1}
	for key, expectedCount := range expectedCounts {
		if generatedRecord[key] != expectedCount {
			t.Errorf("expected %s=%v, got %v", key, expectedCount, generatedRecord[key])
		}
	}
	if !strings.Contains(logBuffer.String(), `"kept_paths":["tests/fixtures/guard/mutants/dead_link.json"]`) {
		t.Errorf("expected the kept path in the log, got %s", logBuffer.String())
	}
	for _, privateText := range []string{"queued", "duplicate_post", "calendar", "schema_version", "out.status", "PostRow"} {
		if strings.Contains(logBuffer.String(), privateText) {
			t.Errorf("expected no %q in the log, got %s", privateText, logBuffer.String())
		}
	}
}

// T42 (R23, D14, E48): a write failure is logged at error level with the path and the error code only; the error
// text is not logged.
func TestGenerateNodeTestsLogsFailuresWithPathAndCodeOnly(t *testing.T) {
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logBuffer, nil))
	failingStore := &testGenerationCountingFailingStore{FileStore: storage.NewMemoryFileStore(), failOnWrite: 3}

	_, err := newTestGenerationServiceWithLogger(t, logger).GenerateNodeTests(testGenerationXPostingSpec(t), failingStore)

	if err == nil {
		t.Fatal("expected an error")
	}
	var errorRecord map[string]any
	for _, record := range testGenerationLogRecords(t, &logBuffer) {
		if record["level"] == "ERROR" {
			errorRecord = record
		}
	}
	if errorRecord == nil {
		t.Fatalf("expected an error log line, got %s", logBuffer.String())
	}
	if errorRecord["path"] != failingStore.failedPath || errorRecord["error_code"] != "compile_write_failed" {
		t.Errorf("expected path %q and error_code compile_write_failed, got %v", failingStore.failedPath, errorRecord)
	}
	if strings.Contains(logBuffer.String(), testutil.ErrDiskFull.Error()) {
		t.Errorf("expected no error text in the log, got %s", logBuffer.String())
	}
}

// T31 (R25, D15): NodeKindsWithTestFiles returns the eight kinds in the §4.1 order, equals the set of generator
// kinds (each once), has no llm, agent or branch, and a change to the returned slice does not reach the next call.
func TestNodeKindsWithTestFilesMatchesTheGenerators(t *testing.T) {
	expectedKinds := []string{"action", "transform", "check", "human", "trigger", "store", "wait", "map"}

	kinds := build.NodeKindsWithTestFiles()
	kinds[0] = designmodels.NodeKindLLM
	kindsAgain := build.NodeKindsWithTestFiles()

	if !reflect.DeepEqual(kindsAgain, expectedKinds) {
		t.Errorf("expected %v on every call, got %v", expectedKinds, kindsAgain)
	}
	generatorKinds := []string{}
	for _, generator := range build.NewNodeTestGenerators() {
		generatorKinds = append(generatorKinds, generator.Kind())
	}
	sort.Strings(generatorKinds)
	sortedExpected := append([]string{}, expectedKinds...)
	sort.Strings(sortedExpected)
	if !reflect.DeepEqual(generatorKinds, sortedExpected) {
		t.Errorf("expected one generator per kind %v, got %v", sortedExpected, generatorKinds)
	}
	for _, kindWithoutFile := range []string{designmodels.NodeKindLLM, designmodels.NodeKindAgent, designmodels.NodeKindBranch} {
		if testGenerationContains(kindsAgain, kindWithoutFile) {
			t.Errorf("expected no %s in %v", kindWithoutFile, kindsAgain)
		}
	}
}

// T32 (R02, E03): a node whose kind is unknown or blank has no generator, so it gets no file and no error.
func TestGenerateNodeTestsSkipsNodesWithoutAGenerator(t *testing.T) {
	spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{
		{ID: "mystery", Kind: "teleport"},
		{ID: "blank", Kind: ""},
		testGenerationGuardNode(nil, []string{"dead_link"}),
	}, nil)
	spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerWebhook}

	paths, err := newTestGenerationServiceForTest(t).GenerateNodeTests(spec, storage.NewMemoryFileStore())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if testGenerationContains(paths, "tests/nodes/mystery.test.ts") || testGenerationContains(paths, "tests/nodes/blank.test.ts") {
		t.Errorf("expected no file for unknown or blank kinds, got %v", paths)
	}
	if !testGenerationContains(paths, "tests/nodes/guard.test.ts") {
		t.Errorf("expected the check node file, got %v", paths)
	}
}

// T33 (R01, E04): a node id that is not a safe S05 id (^[a-z][a-z0-9_]*$) would become a path, so the spec is
// refused with ErrInvalidInput "spec" (exit 2) and nothing is written.
func TestGenerateNodeTestsRejectsNodeIdsThatAreNotSafePaths(t *testing.T) {
	for _, unsafeIdentifier := range []string{"../escape", "a/b", "", "Upper", "x y", "café"} {
		t.Run(unsafeIdentifier, func(t *testing.T) {
			checkNode := testGenerationGuardNode(nil, []string{"dead_link"})
			checkNode.ID = unsafeIdentifier
			spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{checkNode}, nil)
			recordingStore := newTestGenerationRecordingStore()

			paths, err := newTestGenerationServiceForTest(t).GenerateNodeTests(spec, recordingStore)

			testGenerationExpectInvalidInput(t, err, "spec")
			if paths != nil || len(recordingStore.writtenPaths) != 0 {
				t.Errorf("expected nothing written, got %v and %v", paths, recordingStore.writtenPaths)
			}
		})
	}
}

// T34 (R04, E05): two nodes with one id would write one test path twice, so the run stops with
// ErrRenderingTemplate (exit 1) and writes nothing.
func TestGenerateNodeTestsRejectsTwoNodesWithOneIdAndWritesNothing(t *testing.T) {
	spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{
		testGenerationGuardNode(nil, []string{"dead_link"}),
		testGenerationGuardNode(nil, []string{"other"}),
	}, nil)
	recordingStore := newTestGenerationRecordingStore()

	paths, err := newTestGenerationServiceForTest(t).GenerateNodeTests(spec, recordingStore)

	testGenerationExpectRenderingError(t, err, "")
	if paths != nil || len(recordingStore.writtenPaths) != 0 {
		t.Errorf("expected nothing written, got %v and %v", paths, recordingStore.writtenPaths)
	}
}

// T35 (R05, R06, E08, E09, E47): a name and its equal path, a repeated mutant name, and a path shared by two nodes
// give one stub write and one entry in the returned paths, which hold no duplicates.
func TestGenerateNodeTestsWritesEachFixtureStubOnceAndListsEachPathOnce(t *testing.T) {
	firstGuard := testGenerationGuardNode([]string{"fresh_post", "tests/fixtures/guard/cases/fresh_post.json"}, []string{"dead_link", "dead_link"})
	secondGuard := testGenerationGuardNode([]string{"tests/fixtures/guard/cases/fresh_post.json"}, []string{"tests/fixtures/guard/mutants/dead_link.json"})
	secondGuard.ID = "guard_two"
	spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{firstGuard, secondGuard}, nil)
	recordingStore := newTestGenerationRecordingStore()

	paths, err := newTestGenerationServiceForTest(t).GenerateNodeTests(spec, recordingStore)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for _, stubPath := range []string{"tests/fixtures/guard/cases/fresh_post.json", "tests/fixtures/guard/mutants/dead_link.json"} {
		writeCount := 0
		for _, writtenPath := range recordingStore.writtenPaths {
			if writtenPath == stubPath {
				writeCount++
			}
		}
		if writeCount != 1 {
			t.Errorf("expected %s written once, got %d writes", stubPath, writeCount)
		}
	}
	seenPaths := map[string]bool{}
	for _, path := range paths {
		if seenPaths[path] {
			t.Errorf("expected each path once, got %s twice in %v", path, paths)
		}
		seenPaths[path] = true
	}
	if !sort.StringsAreSorted(paths) {
		t.Errorf("expected sorted paths, got %v", paths)
	}
}

// T37 (R04, R22, E14, E15): files are written in byte order of path (stubs under tests/fixtures/ first), and a run
// that failed halfway is repaired by running again: the paths and every byte equal a clean run.
func TestGenerateNodeTestsWritesInPathOrderAndRecoversOnRerun(t *testing.T) {
	service := newTestGenerationServiceForTest(t)
	recordingStore := newTestGenerationRecordingStore()
	backingStore := storage.NewMemoryFileStore()
	failingStore := &testGenerationCountingFailingStore{FileStore: backingStore, failOnWrite: 3}

	cleanPaths, cleanError := service.GenerateNodeTests(testGenerationXPostingSpec(t), recordingStore)
	_, failedError := service.GenerateNodeTests(testGenerationXPostingSpec(t), failingStore)
	repairedPaths, repairedError := service.GenerateNodeTests(testGenerationXPostingSpec(t), backingStore)

	if cleanError != nil || failedError == nil || repairedError != nil {
		t.Fatalf("expected clean, failed, repaired; got %v, %v, %v", cleanError, failedError, repairedError)
	}
	if !sort.StringsAreSorted(recordingStore.writtenPaths) || !reflect.DeepEqual(recordingStore.writtenPaths, cleanPaths) {
		t.Errorf("expected every file written once in byte order %v, got %v", cleanPaths, recordingStore.writtenPaths)
	}
	if !reflect.DeepEqual(failingStore.writtenPaths, cleanPaths[:2]) {
		t.Errorf("expected the first two files to stay after the failure, got %v", failingStore.writtenPaths)
	}
	if !reflect.DeepEqual(repairedPaths, cleanPaths) {
		t.Fatalf("expected the repaired run to list %v, got %v", cleanPaths, repairedPaths)
	}
	if !reflect.DeepEqual(testGenerationReadAll(t, backingStore, repairedPaths), testGenerationReadAll(t, recordingStore, cleanPaths)) {
		t.Error("expected the repaired files to equal a clean run byte for byte")
	}
}

// T38 (R24, E17): a nil template file system is ErrInvalidInput "templateFiles" (exit 2), not a panic.
func TestNewTestGenerationServiceRejectsNilTemplateFiles(t *testing.T) {
	var noTemplateFiles fs.FS

	service, err := build.NewTestGenerationService(noTemplateFiles, testutil.DiscardLogger())

	testGenerationExpectInvalidInput(t, err, "templateFiles")
	if service != nil {
		t.Errorf("expected no service, got %v", service)
	}
}
