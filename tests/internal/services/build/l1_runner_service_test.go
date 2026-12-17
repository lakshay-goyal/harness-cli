package build_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	build "harness_cli/internal/services/build"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/logger"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// l1ThreeNodeSpecYAML is a spec with three nodes in the order draft, publish, notify.
const l1ThreeNodeSpecYAML = `version: 1
id: demo
intent: demo
trigger: {type: manual}
nodes:
  - {id: draft, kind: llm}
  - {id: publish, kind: action}
  - {id: notify, kind: transform}
`

// l1NoNodesSpecYAML is a spec without nodes.
const l1NoNodesSpecYAML = `version: 1
id: demo
intent: demo
trigger: {type: manual}
nodes: []
`

// l1Report returns a JUnit report: failing true gives one failing case, false one passing case.
func l1Report(failing bool) string {
	if failing {
		return `<testsuites><testcase name="a"><failure type="testCodeFailure" message="boom"/></testcase></testsuites>`
	}
	return l1PassingReport
}

// l1Fixture is everything one L1 service test needs.
type l1Fixture struct {
	service     types.L1RunnerService
	fakeRunner  *fakeL1NodeRunner
	projectFile *storage.MemoryFileStore
	logOutput   *bytes.Buffer
}

// newL1Fixture builds the service on a spec text; every id in filesWithReports gets a test file and that report.
func newL1Fixture(t *testing.T, specText string, filesWithReports map[string]string, workerLimit int) l1Fixture {
	t.Helper()

	specStore := storage.NewMemoryFileStore()
	if err := specStore.WriteFile("spec.yaml", []byte(specText)); err != nil {
		t.Fatalf("could not write the spec: %v", err)
	}
	return newL1FixtureOnSpecStore(t, specStore, filesWithReports, workerLimit)
}

// newL1FixtureOnSpecStore is newL1Fixture for a spec store the test prepared.
func newL1FixtureOnSpecStore(t *testing.T, specStore types.FileStore, filesWithReports map[string]string, workerLimit int) l1Fixture {
	t.Helper()

	var logOutput bytes.Buffer
	testLogger := logger.NewWithWriter(&logOutput, "debug")
	specService := design.NewSpecService(designrepositories.NewSpecRepository(specStore), testutil.DiscardLogger())
	projectFile := storage.NewMemoryFileStore()
	fakeRunner := &fakeL1NodeRunner{version: "v22.18.0", recordRuns: workerLimit == 1, resultsByPath: map[string]types.NodeRunResult{}}
	for nodeID, report := range filesWithReports {
		path := build.NodeTestFilePath(nodeID)
		if err := projectFile.WriteFile(path, []byte("// test")); err != nil {
			t.Fatalf("could not write %s: %v", path, err)
		}
		exitCode := 0
		if strings.Contains(report, "<failure") {
			exitCode = 1
		}
		fakeRunner.resultsByPath[path] = types.NodeRunResult{ExitCode: exitCode, Stdout: []byte(report)}
	}
	testFileRunner := build.NewNodeTestFileRunner(fakeRunner, projectFile, types.NodeTestFileRunnerSettings{})
	service := build.NewL1RunnerService(specService, testFileRunner, types.L1RunnerSettings{WorkerLimit: workerLimit}, testLogger)
	return l1Fixture{service: service, fakeRunner: fakeRunner, projectFile: projectFile, logOutput: &logOutput}
}

// l1AllPassing is a report map where all three nodes of the three-node spec pass.
func l1AllPassing() map[string]string {
	return map[string]string{"draft": l1Report(false), "publish": l1Report(false), "notify": l1Report(false)}
}

// l1NodeIDs returns the id of every node result.
func l1NodeIDs(layer verifymodels.LayerResult) []string {
	nodeIDs := []string{}
	for _, nodeResult := range layer.Nodes {
		nodeIDs = append(nodeIDs, nodeResult.ID)
	}
	return nodeIDs
}

// l1RunPaths returns the test file of every Run call.
func l1RunPaths(fakeRunner *fakeL1NodeRunner) []string {
	paths := []string{}
	for _, request := range fakeRunner.runRequests {
		paths = append(paths, request.Arguments[len(request.Arguments)-1])
	}
	return paths
}

// T16 (R01, R08): every node runs in spec order with identity filled.
func TestRunNodeTestsRunsEveryNodeInSpecOrder(t *testing.T) {
	reports := l1AllPassing()
	reports["publish"] = l1Report(true)
	fixture := newL1Fixture(t, l1ThreeNodeSpecYAML, reports, 1)

	for _, nodeIDs := range [][]string{nil, {}} {
		layer, err := fixture.service.RunNodeTests(context.Background(), nodeIDs)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !reflect.DeepEqual(l1NodeIDs(layer), []string{"draft", "publish", "notify"}) {
			t.Fatalf("ids = %v", l1NodeIDs(layer))
		}
		kinds := []string{layer.Nodes[0].Kind, layer.Nodes[1].Kind, layer.Nodes[2].Kind}
		if !reflect.DeepEqual(kinds, []string{"llm", "action", "transform"}) {
			t.Errorf("kinds = %v", kinds)
		}
		failures := layer.Nodes[1].Failures
		if len(failures) != 1 || failures[0].NodeID != "publish" {
			t.Errorf("failures = %+v", failures)
		}
	}
}

// T17 (R02, E01, E02): ids are trimmed, deduplicated, and results come back in spec order.
func TestRunNodeTestsRunsOnlyTheChosenNodesOnce(t *testing.T) {
	fixture := newL1Fixture(t, l1ThreeNodeSpecYAML, l1AllPassing(), 1)

	layer, err := fixture.service.RunNodeTests(context.Background(), []string{"publish", " draft ", "draft"})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !reflect.DeepEqual(l1NodeIDs(layer), []string{"draft", "publish"}) {
		t.Errorf("ids = %v", l1NodeIDs(layer))
	}
	gotPaths := l1RunPaths(fixture.fakeRunner)
	wantPaths := []string{build.NodeTestFilePath("draft"), build.NodeTestFilePath("publish")}
	if !reflect.DeepEqual(gotPaths, wantPaths) {
		t.Errorf("Run paths = %v, want %v", gotPaths, wantPaths)
	}
}

// T18 (R03, R04, E03, E04): blank and unknown ids are exit-2 errors and nothing runs.
func TestRunNodeTestsRejectsBlankAndUnknownNodeIDs(t *testing.T) {
	longID := strings.Repeat("é", 300)
	testRows := []struct {
		name       string
		nodeIDs    []string
		wantReason string
	}{
		{"blank", []string{"draft", "  "}, "node id is blank"},
		{"empty string", []string{""}, "node id is blank"},
		{"no-break space", []string{"draft", " "}, "node id is blank"},
		{"unknown", []string{"nope"}, `unknown node "nope"`},
		{"first unknown in given order", []string{"draft", "zzz", "aaa"}, `unknown node "zzz"`},
		{"long unicode id", []string{longID}, `unknown node "` + longID + `"`},
	}
	for _, testRow := range testRows {
		t.Run(testRow.name, func(t *testing.T) {
			fixture := newL1Fixture(t, l1ThreeNodeSpecYAML, l1AllPassing(), 1)

			layer, err := fixture.service.RunNodeTests(context.Background(), testRow.nodeIDs)

			var invalidInput *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInput) {
				t.Errorf("err = %v, want ErrInvalidInput", err)
				return
			}
			if invalidInput.Field != "node" || invalidInput.Reason != testRow.wantReason || invalidInput.ExitCode() != 2 {
				t.Errorf("error = %+v", invalidInput)
			}
			if !reflect.DeepEqual(layer, verifymodels.LayerResult{}) {
				t.Errorf("layer = %+v", layer)
			}
			if fixture.fakeRunner.versionCalls != 0 || len(fixture.fakeRunner.runRequests) != 0 {
				t.Errorf("node was used")
			}
		})
	}
}

// T19 (R05, E05, E07): spec load errors come back unchanged.
func TestRunNodeTestsReturnsTheSpecErrorUnchanged(t *testing.T) {
	missing := newL1FixtureOnSpecStore(t, storage.NewMemoryFileStore(), nil, 1)
	_, err := missing.service.RunNodeTests(context.Background(), nil)
	var notFound *designerrors.ErrSpecNotFound
	if !errors.As(err, &notFound) || notFound.ExitCode() != 3 {
		t.Errorf("missing spec: err = %v", err)
	}

	broken := newL1Fixture(t, "version: [1\n nodes: {", nil, 1)
	_, err = broken.service.RunNodeTests(context.Background(), nil)
	var malformed *designerrors.ErrSpecMalformed
	if !errors.As(err, &malformed) {
		t.Errorf("malformed spec: err = %v", err)
	}
	if broken.fakeRunner.versionCalls != 0 || len(broken.fakeRunner.runRequests) != 0 {
		t.Errorf("node was used")
	}
}

// T20 (R06): node missing makes every node error_infra without any run.
func TestRunNodeTestsMarksEveryNodeErrorInfraWhenNodeIsMissing(t *testing.T) {
	fixture := newL1Fixture(t, l1ThreeNodeSpecYAML, l1AllPassing(), 1)
	fixture.fakeRunner.versionError = errors.New("executable file not found")

	layer, err := fixture.service.RunNodeTests(context.Background(), nil)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if layer.Status != sharedmodels.CheckStatusErrorInfra || len(layer.Nodes) != 3 || len(fixture.fakeRunner.runRequests) != 0 {
		t.Fatalf("layer = %+v, runs = %d", layer, len(fixture.fakeRunner.runRequests))
	}
	wantFailure := sharedmodels.CheckFailure{Assertion: "node is available", Message: "node is not available: executable file not found"}
	for _, nodeResult := range layer.Nodes {
		wantWithID := wantFailure
		wantWithID.NodeID = nodeResult.ID
		if nodeResult.Status != sharedmodels.CheckStatusErrorInfra || !reflect.DeepEqual(nodeResult.Failures, []sharedmodels.CheckFailure{wantWithID}) {
			t.Errorf("node %q = %+v", nodeResult.ID, nodeResult)
		}
	}
}

// T21 (R07, R09): node statuses combine into the layer status; notes name the version and the file count.
func TestRunNodeTestsCombinesNodeStatusesIntoTheLayer(t *testing.T) {
	crashReport := `<testsuites><testcase name="notify.test.ts"><failure type="testCodeFailure" message="x"/></testcase></testsuites>`
	testRows := []struct {
		name       string
		reports    map[string]string
		wantStatus sharedmodels.CheckStatus
	}{
		{"all pass", l1AllPassing(), sharedmodels.CheckStatusPass},
		{"pass fail infra", map[string]string{"draft": l1Report(false), "publish": l1Report(true), "notify": crashReport}, sharedmodels.CheckStatusFail},
		{"pass and infra", map[string]string{"draft": l1Report(false), "publish": l1Report(false), "notify": crashReport}, sharedmodels.CheckStatusErrorInfra},
		{"pass and unknown", map[string]string{"draft": l1Report(false), "publish": l1Report(false)}, sharedmodels.CheckStatusUnknown},
	}
	for _, testRow := range testRows {
		t.Run(testRow.name, func(t *testing.T) {
			fixture := newL1Fixture(t, l1ThreeNodeSpecYAML, testRow.reports, 1)

			layer, err := fixture.service.RunNodeTests(context.Background(), nil)

			if err != nil || layer.Status != testRow.wantStatus {
				t.Errorf("status = %q, err = %v, want %q", layer.Status, err, testRow.wantStatus)
			}
			wantNotes := []string{"node v22.18.0", "ran 3 node test files"}
			if !reflect.DeepEqual(layer.Notes, wantNotes) {
				t.Errorf("notes = %v, want %v", layer.Notes, wantNotes)
			}
		})
	}
}

// T22 (R09, E06): a spec without nodes is unknown and node is never asked.
func TestRunNodeTestsOnASpecWithoutNodesReturnsUnknown(t *testing.T) {
	fixture := newL1Fixture(t, l1NoNodesSpecYAML, nil, 1)

	layer, err := fixture.service.RunNodeTests(context.Background(), nil)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if layer.Status != sharedmodels.CheckStatusUnknown || !reflect.DeepEqual(layer.Notes, []string{"spec has no nodes"}) {
		t.Errorf("layer = %+v", layer)
	}
	if fixture.fakeRunner.versionCalls != 0 {
		t.Errorf("CheckVersion called")
	}
	if !strings.Contains(fixture.logOutput.String(), "l1 tests finished") {
		t.Errorf("no finish record in %q", fixture.logOutput.String())
	}
}

// l1EightNodeSpecYAML returns a spec with nodes n0 to n7.
func l1EightNodeSpecYAML() string {
	specText := "version: 1\nid: demo\nintent: demo\ntrigger: {type: manual}\nnodes:\n"
	for number := 0; number < 8; number++ {
		specText += fmt.Sprintf("  - {id: n%d, kind: action}\n", number)
	}
	return specText
}

// T23 (R07, E28): eight nodes run with limit 4 and with limit 0; every result is present.
func TestRunNodeTestsRunsNodesInParallelWithTheWorkerLimit(t *testing.T) {
	for _, workerLimit := range []int{4, 0, -3} {
		reports := map[string]string{}
		for number := 0; number < 8; number++ {
			reports[fmt.Sprintf("n%d", number)] = l1Report(number == 5)
		}
		fixture := newL1Fixture(t, l1EightNodeSpecYAML(), reports, workerLimit)

		layer, err := fixture.service.RunNodeTests(context.Background(), nil)

		if err != nil || len(layer.Nodes) != 8 || layer.Status != sharedmodels.CheckStatusFail {
			t.Fatalf("limit %d: layer = %+v, err = %v", workerLimit, layer, err)
		}
		for number, nodeResult := range layer.Nodes {
			wantStatus := sharedmodels.CheckStatusPass
			if number == 5 {
				wantStatus = sharedmodels.CheckStatusFail
			}
			if nodeResult.ID != fmt.Sprintf("n%d", number) || nodeResult.Status != wantStatus {
				t.Errorf("limit %d: node %d = %+v", workerLimit, number, nodeResult)
			}
		}
	}
}

// T24 (R10, E21, E22): a done context gives an empty layer and the context error.
func TestRunNodeTestsReturnsTheContextErrorWhenCancelled(t *testing.T) {
	cancelledContext, cancel := context.WithCancel(context.Background())
	cancel()
	fixture := newL1Fixture(t, l1ThreeNodeSpecYAML, l1AllPassing(), 1)
	layer, err := fixture.service.RunNodeTests(cancelledContext, nil)
	if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(layer, verifymodels.LayerResult{}) {
		t.Errorf("before: layer = %+v, err = %v", layer, err)
	}
	if len(fixture.fakeRunner.runRequests) != 0 {
		t.Errorf("Run called %d times", len(fixture.fakeRunner.runRequests))
	}

	midContext, midCancel := context.WithCancel(context.Background())
	midFixture := newL1Fixture(t, l1ThreeNodeSpecYAML, l1AllPassing(), 1)
	midFixture.fakeRunner.onRun = midCancel
	layer, err = midFixture.service.RunNodeTests(midContext, nil)
	if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(layer, verifymodels.LayerResult{}) {
		t.Errorf("during: layer = %+v, err = %v", layer, err)
	}
}

// T25 (R23, R22): the log holds ids and statuses, never test output.
func TestRunNodeTestsLogsStatusesButNotTestOutput(t *testing.T) {
	secretMessage := "SECRET-ASSERTION-TEXT"
	crashReport := `<testsuites><testcase name="notify.test.ts"><failure type="testCodeFailure" message="` + secretMessage + `"/></testcase></testsuites>`
	reports := map[string]string{
		"draft":   `<testsuites><testcase name="a"><failure type="testCodeFailure" message="` + secretMessage + `"/></testcase></testsuites>`,
		"publish": l1Report(false),
		"notify":  crashReport,
	}
	fixture := newL1Fixture(t, l1ThreeNodeSpecYAML, reports, 1)

	if _, err := fixture.service.RunNodeTests(context.Background(), nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	logText := fixture.logOutput.String()
	if !strings.Contains(logText, "l1 tests finished") {
		t.Errorf("no finish record in %q", logText)
	}
	if strings.Count(logText, "level=WARN") != 1 || !strings.Contains(logText, "notify") {
		t.Errorf("want one warn naming notify, log = %q", logText)
	}
	if strings.Contains(logText, secretMessage) {
		t.Errorf("test output leaked into the log: %q", logText)
	}
}

// T27 (R03, R04, E05): when blank and unknown ids are mixed, the blank error wins.
func TestRunNodeTestsReportsABlankIDBeforeAnUnknownOne(t *testing.T) {
	fixture := newL1Fixture(t, l1ThreeNodeSpecYAML, l1AllPassing(), 1)

	_, err := fixture.service.RunNodeTests(context.Background(), []string{"nope", " "})

	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) || invalidInput.Reason != "node id is blank" {
		t.Errorf("err = %v", err)
	}
}

// T28 (R04, E09): chosen ids on a spec without nodes are unknown nodes, not "no nodes".
func TestRunNodeTestsRejectsChosenIDsWhenTheSpecHasNoNodes(t *testing.T) {
	fixture := newL1Fixture(t, l1NoNodesSpecYAML, nil, 1)

	_, err := fixture.service.RunNodeTests(context.Background(), []string{"draft"})

	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) || invalidInput.Reason != `unknown node "draft"` {
		t.Errorf("err = %v", err)
	}
}

// T29 (R12, E11): when no test file exists at all, every node and the layer are unknown.
func TestRunNodeTestsWithNoTestFilesAtAllIsUnknown(t *testing.T) {
	fixture := newL1Fixture(t, l1ThreeNodeSpecYAML, nil, 1)

	layer, err := fixture.service.RunNodeTests(context.Background(), nil)

	if err != nil || layer.Status != sharedmodels.CheckStatusUnknown || len(layer.Nodes) != 3 {
		t.Fatalf("layer = %+v, err = %v", layer, err)
	}
	for _, nodeResult := range layer.Nodes {
		wantMessage := "no test file at " + build.NodeTestFilePath(nodeResult.ID)
		if nodeResult.Status != sharedmodels.CheckStatusUnknown || !reflect.DeepEqual(l1FailureMessages(nodeResult), []string{wantMessage}) {
			t.Errorf("node = %+v", nodeResult)
		}
	}
	if len(fixture.fakeRunner.runRequests) != 0 {
		t.Errorf("node was started")
	}
}

// T30 (R06, R10, E14): CheckVersion failing because the context is done returns the context error, not error_infra.
func TestRunNodeTestsReturnsTheContextErrorWhenTheVersionCheckIsCancelled(t *testing.T) {
	versionContext, cancel := context.WithCancel(context.Background())
	fixture := newL1Fixture(t, l1ThreeNodeSpecYAML, l1AllPassing(), 1)
	fixture.fakeRunner.versionError = context.Canceled
	fixture.fakeRunner.onCheckVersion = cancel

	layer, err := fixture.service.RunNodeTests(versionContext, nil)

	if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(layer, verifymodels.LayerResult{}) {
		t.Errorf("layer = %+v, err = %v", layer, err)
	}
}

// The default settings carry the documented values (S45 wiring relies on them).
func TestDefaultL1RunnerSettingsHoldTheDocumentedValues(t *testing.T) {
	want := types.L1RunnerSettings{SpecPath: designmodels.DefaultSpecPath, WorkerLimit: 4}
	if build.DefaultL1RunnerSettings() != want {
		t.Errorf("settings = %+v", build.DefaultL1RunnerSettings())
	}
}

// workerLimit uses the default below 1 and keeps a valid limit (E28).
func TestL1WorkerLimitFallsBackToTheDefaultBelowOne(t *testing.T) {
	for limit, want := range map[int]int{0: build.DefaultL1WorkerLimit, -3: build.DefaultL1WorkerLimit, 2: 2} {
		service := &build.L1RunnerServiceImpl{Settings: types.L1RunnerSettings{WorkerLimit: limit}}
		if service.WorkerLimit() != want {
			t.Errorf("limit %d: workerLimit = %d, want %d", limit, service.WorkerLimit(), want)
		}
	}
}

// R01: a custom SpecPath is the file the nodes come from.
func TestRunNodeTestsReadsTheSpecFromACustomPath(t *testing.T) {
	specStore := storage.NewMemoryFileStore()
	if err := specStore.WriteFile("specs/other.yaml", []byte(l1ThreeNodeSpecYAML)); err != nil {
		t.Fatalf("could not write the spec: %v", err)
	}
	fixture := newL1FixtureOnSpecStore(t, specStore, l1AllPassing(), 1)
	customService := build.NewL1RunnerService(
		design.NewSpecService(designrepositories.NewSpecRepository(specStore), testutil.DiscardLogger()),
		fixture.service.(*build.L1RunnerServiceImpl).TestFileRunner,
		types.L1RunnerSettings{SpecPath: "specs/other.yaml", WorkerLimit: 1},
		testutil.DiscardLogger(),
	)

	layer, err := customService.RunNodeTests(context.Background(), nil)

	if err != nil || !reflect.DeepEqual(l1NodeIDs(layer), []string{"draft", "publish", "notify"}) {
		t.Errorf("layer = %+v, err = %v", layer, err)
	}
}

// F3 (slice 19 review): an n8n spec has no Node test files; the L1 runner never starts Node and says not checked.
func TestRunNodeTestsForN8nSkipsNodeAndSaysNotChecked(t *testing.T) {
	const specText = `version: 1
id: demo
intent: demo
target: {framework: n8n}
trigger: {type: manual}
nodes:
  - {id: publish, kind: action}
`
	fixture := newL1Fixture(t, specText, nil, 1)

	layer, err := fixture.service.RunNodeTests(context.Background(), nil)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fixture.fakeRunner.versionCalls != 0 || len(fixture.fakeRunner.runRequests) != 0 {
		t.Errorf("n8n L1 must not check Node version or run Node test files: version %d runs %d", fixture.fakeRunner.versionCalls, len(fixture.fakeRunner.runRequests))
	}
	if layer.Status == sharedmodels.CheckStatusPass {
		t.Errorf("n8n L1 must never pass when not checked: %+v", layer)
	}
	if !strings.Contains(strings.Join(layer.Notes, " | "), "not checked") || !strings.Contains(strings.Join(layer.Notes, " | "), "n8n") {
		t.Errorf("n8n L1 must say not checked with a reason, got notes %v", layer.Notes)
	}
}
