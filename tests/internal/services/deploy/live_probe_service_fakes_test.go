package deploy_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	deploy "harness_cli/internal/services/deploy"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/buildrepositories"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Absolute folders and values of every live probe service fixture (spec S77 §4.7).
const (
	liveProbeTestForgeDirectory   = "/Users/ana/x-poster/.forge"
	liveProbeTestProjectDirectory = "/Users/ana/x-poster"
	liveProbeTestSpecHash         = "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3"
	liveProbeTestVersion          = "spec-9f2c41aa07be"
	liveProbeTestTimeout          = 45 * time.Second
	liveProbeTestEntryPath        = "src/probe.ts"
	liveProbeTestConnectorsPath   = "connectors.json"
	liveProbeTestWorkspace        = "updates/current/candidate/project"
)

// liveProbeTestRunID is the run id the fixed clock and the repeating random bytes 0a 1b 2c give.
const liveProbeTestRunID = "run-20261128T090000-0a1b2c"

// liveProbeTestSecretValue is a fake secret value: it must never reach an error, a log, a record or a DTO.
const liveProbeTestSecretValue = "sk-ant-liveprobe-FAKE-0123456789abcdef"

// liveProbeTestStderrMarker is text only an MCP server would print: it must never reach a detail, error or log.
const liveProbeTestStderrMarker = "MCPSERVERSTDERRMARKER"

// liveProbeFakeNodeRunner records every request and answers with a canned result or error. With no canned stdout it
// prints a report for the run id it was given, built from reportStatus and reportNodes.
type liveProbeFakeNodeRunner struct {
	requests     []processadapters.NodeRunRequest
	exitCode     int
	stdout       string
	stderr       string
	err          error
	reportStatus string
	reportNodes  []deploymodels.LiveProbeNodeResult
	beforeAnswer func() // runs inside Run, for example to cancel the context
}

// Run records the request and returns the canned answer.
func (runner *liveProbeFakeNodeRunner) Run(ctx context.Context, request processadapters.NodeRunRequest) (processadapters.NodeRunResult, error) {
	runner.requests = append(runner.requests, request)
	if runner.beforeAnswer != nil {
		runner.beforeAnswer()
	}
	if runner.err != nil {
		return processadapters.NodeRunResult{}, runner.err
	}
	stdout := runner.stdout
	if stdout == "" {
		reportLine, err := liveProbeReportLine(liveProbeArgumentAfter(request.Arguments, "--run-id"), runner.reportStatus, runner.reportNodes)
		if err != nil {
			return processadapters.NodeRunResult{}, err
		}
		stdout = reportLine + "\n"
	}
	return processadapters.NodeRunResult{ExitCode: runner.exitCode, Stdout: []byte(stdout), Stderr: []byte(runner.stderr)}, nil
}

// CheckVersion is never used by the probe.
func (runner *liveProbeFakeNodeRunner) CheckVersion(ctx context.Context) (string, error) {
	return "v24.0.0", nil
}

// liveProbeArgumentAfter returns the argument after flag, or "".
func liveProbeArgumentAfter(arguments []string, flag string) string {
	for index := 0; index+1 < len(arguments); index++ {
		if arguments[index] == flag {
			return arguments[index+1]
		}
	}
	return ""
}

// liveProbeReportLine is one src/probe.ts JSON report line (spec §4.6), with the shared spec hash and version.
func liveProbeReportLine(runID string, status string, nodes []deploymodels.LiveProbeNodeResult) (string, error) {
	if nodes == nil {
		nodes = []deploymodels.LiveProbeNodeResult{}
	}
	report := map[string]any{
		"schema_version": 1,
		"run_id":         runID,
		"spec_hash":      liveProbeTestSpecHash,
		"version":        liveProbeTestVersion,
		"status":         status,
		"nodes":          nodes,
	}
	data, err := json.Marshal(report)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// liveProbeOKNode is one ok read node result.
func liveProbeOKNode(nodeID string, connector string, operation string) deploymodels.LiveProbeNodeResult {
	return deploymodels.LiveProbeNodeResult{NodeID: nodeID, Connector: connector, Operation: operation, Status: deploymodels.LiveProbeNodeOK, LatencyMilliseconds: 412}
}

// liveProbeFailedNode is one read node result that did not pass.
func liveProbeFailedNode(nodeID string, status string, errorCode string, httpStatus int) deploymodels.LiveProbeNodeResult {
	return deploymodels.LiveProbeNodeResult{NodeID: nodeID, Connector: "x", Operation: "list_mentions", Status: status, ErrorCode: errorCode, HTTPStatus: httpStatus, LatencyMilliseconds: 98}
}

// liveProbeFixture is a live Forge folder and project with every live probe dependency on memory stores.
type liveProbeFixture struct {
	forgeStore   storage.FileStore
	projectStore storage.FileStore
	runner       *liveProbeFakeNodeRunner
	environment  map[string]string
	logBuffer    *bytes.Buffer
	dependencies deploy.LiveProbeDependencies
	settings     deploy.LiveProbeSettings
}

// newLiveProbeFixture seeds the x-posting spec (secrets X_API_TOKEN and GOOGLE_SHEETS_TOKEN, one read node next_post),
// src/probe.ts and connectors.json, sets both secrets, and wires a runner that reports next_post ok.
func newLiveProbeFixture(t *testing.T) *liveProbeFixture {
	t.Helper()

	fixture := &liveProbeFixture{
		forgeStore:   testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", designmodels.DefaultSpecPath),
		projectStore: storage.NewMemoryFileStore(),
		runner:       &liveProbeFakeNodeRunner{reportStatus: deploymodels.LiveProbeStatusPassed, reportNodes: []deploymodels.LiveProbeNodeResult{liveProbeOKNode("next_post", "google-sheets", "read_rows")}},
		environment:  map[string]string{"X_API_TOKEN": liveProbeTestSecretValue, "GOOGLE_SHEETS_TOKEN": "sheets-token-value"},
		logBuffer:    &bytes.Buffer{},
	}
	liveProbeWrite(t, fixture.projectStore, liveProbeTestEntryPath, "// probe entry")
	liveProbeWrite(t, fixture.projectStore, liveProbeTestConnectorsPath, `{"schema_version":1,"connectors":{}}`)
	logger := slog.New(slog.NewTextHandler(fixture.logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	fixture.dependencies = deploy.LiveProbeDependencies{
		SpecService:         design.NewSpecService(designrepositories.NewSpecRepository(fixture.forgeStore), testutil.DiscardLogger()),
		LiveProbeRepository: deployrepositories.NewLiveProbeRepository(fixture.forgeStore),
		NodeRunner:          fixture.runner,
		ProjectFileStore:    fixture.projectStore,
		ForgeFileStore:      fixture.forgeStore,
		SecretScanner:       shared.NewSecretScanner(),
		LookupEnvironment:   fixture.lookupEnvironment,
		Logger:              logger,
		CurrentTime:         testutil.FixedClock(),
		RandomSource:        &updateRepeatingRandomSource{},
	}
	fixture.settings = deploy.LiveProbeSettings{ForgeDirectory: liveProbeTestForgeDirectory, ProjectDirectory: liveProbeTestProjectDirectory, Timeout: liveProbeTestTimeout}
	return fixture
}

// useEnvFile writes envText as the project's .env and gives the probe the real secret service on baseEnvironment.
func (fixture *liveProbeFixture) useEnvFile(t *testing.T, baseEnvironment []string, envText string) {
	t.Helper()

	liveProbeWrite(t, fixture.projectStore, ".env", envText)
	fixture.dependencies.SecretEnvFileService = build.NewSecretEnvFileService(nil,
		buildrepositories.NewSecretEnvFileRepository(storage.AsSecretFileStore(fixture.projectStore)),
		build.SecretEnvFileSettings{BaseEnvironment: baseEnvironment}, testutil.DiscardLogger())
}

// lookupEnvironment reads the fixture's fake environment.
func (fixture *liveProbeFixture) lookupEnvironment(name string) (string, bool) {
	value, found := fixture.environment[name]
	return value, found
}

// service builds the live probe service or stops the test.
func (fixture *liveProbeFixture) service(t *testing.T) deploy.LiveProbeService {
	t.Helper()

	liveProbeService, err := deploy.NewLiveProbeService(fixture.dependencies, fixture.settings)
	if err != nil {
		t.Fatalf("could not build the live probe service: %v", err)
	}
	return liveProbeService
}

// probeLive runs ProbeLive with trigger manual and the given node ids.
func (fixture *liveProbeFixture) probeLive(t *testing.T, nodeIDs ...string) (*deploymodels.LiveProbeRecord, error) {
	t.Helper()

	return fixture.service(t).ProbeLive(context.Background(), requests.ProbeRequest{Trigger: deploymodels.LiveProbeTriggerManual, NodeIDs: nodeIDs})
}

// replaceSpec saves another spec as the live spec.yaml.
func (fixture *liveProbeFixture) replaceSpec(t *testing.T, spec *designmodels.WorkflowSpec) {
	t.Helper()

	if err := designrepositories.NewSpecRepository(fixture.forgeStore).SaveSpec(designmodels.DefaultSpecPath, spec); err != nil {
		t.Fatalf("could not save the spec: %v", err)
	}
}

// savedProbeFiles lists the files under probes/ in the Forge store.
func (fixture *liveProbeFixture) savedProbeFiles(t *testing.T) []string {
	t.Helper()

	files, err := fixture.forgeStore.ListFiles("probes")
	if err != nil {
		t.Fatalf("could not list probes/: %v", err)
	}
	return files
}

// liveProbeWrite writes one file or stops the test.
func liveProbeWrite(t *testing.T, fileStore storage.FileStore, filePath string, content string) {
	t.Helper()

	if err := fileStore.WriteFile(filePath, []byte(content)); err != nil {
		t.Fatalf("could not write %s: %v", filePath, err)
	}
}

// liveProbeSpecWithMentions is the x-posting spec plus a second read node, fetch_mentions, after next_post.
func liveProbeSpecWithMentions(t *testing.T) *designmodels.WorkflowSpec {
	t.Helper()

	spec := loadTestdataSpec(t, "x_posting_valid.yaml")
	spec.Nodes = append(spec.Nodes, designmodels.SpecNode{
		ID: "fetch_mentions", Kind: designmodels.NodeKindAction, Uses: "mcp:x/list_mentions", Effects: designmodels.NodeEffectRead,
		In: map[string]string{"row": "next_post.out"}, Out: designmodels.NodeOutput{Schema: "PostRow"},
	})
	spec.Edges = append(spec.Edges, [2]string{"next_post", "fetch_mentions"})
	return spec
}

// liveProbeFakeService is a LiveProbeService that records every call and answers with a canned record and error.
type liveProbeFakeService struct {
	callOrder        *[]string // nil = not recorded
	record           *deploymodels.LiveProbeRecord
	err              error
	liveRequests     []requests.ProbeRequest
	workspaceTargets []deploymodels.LiveProbeTarget
	beforeAnswer     func() // runs inside each call, for example to read the update record's status
}

// ProbeLive records the request and returns the canned answer.
func (service *liveProbeFakeService) ProbeLive(ctx context.Context, request requests.ProbeRequest) (*deploymodels.LiveProbeRecord, error) {
	service.liveRequests = append(service.liveRequests, request)
	service.recordCall("ProbeLive")
	return service.record, service.err
}

// ProbeWorkspace records the target and returns the canned answer.
func (service *liveProbeFakeService) ProbeWorkspace(ctx context.Context, target deploymodels.LiveProbeTarget) (*deploymodels.LiveProbeRecord, error) {
	service.workspaceTargets = append(service.workspaceTargets, target)
	service.recordCall("ProbeWorkspace")
	return service.record, service.err
}

// recordCall appends the call to the shared call order and runs the hook.
func (service *liveProbeFakeService) recordCall(call string) {
	if service.callOrder != nil {
		*service.callOrder = append(*service.callOrder, call)
	}
	if service.beforeAnswer != nil {
		service.beforeAnswer()
	}
}

// calls counts every probe call.
func (service *liveProbeFakeService) calls() int {
	return len(service.liveRequests) + len(service.workspaceTargets)
}

// liveProbeTestPassedRecord is a saved passed probe of next_post.
func liveProbeTestPassedRecord() *deploymodels.LiveProbeRecord {
	return &deploymodels.LiveProbeRecord{
		SchemaVersion:    deploymodels.CurrentLiveProbeSchemaVersion,
		RunID:            liveProbeTestRunID,
		Trigger:          deploymodels.LiveProbeTriggerDeploy,
		ProjectDirectory: ".",
		SpecHash:         liveProbeTestSpecHash,
		Version:          liveProbeTestVersion,
		Status:           deploymodels.LiveProbeStatusPassed,
		Nodes:            []deploymodels.LiveProbeNodeResult{liveProbeOKNode("next_post", "google-sheets", "read_rows")},
		StartedAt:        testutil.FixedTime,
		FinishedAt:       testutil.FixedTime,
	}
}

// liveProbeTestFailedRecord is a saved failed probe: fetch_mentions scope_missing.
func liveProbeTestFailedRecord() *deploymodels.LiveProbeRecord {
	record := liveProbeTestPassedRecord()
	record.Status = deploymodels.LiveProbeStatusFailed
	record.Nodes = append(record.Nodes, liveProbeFailedNode("fetch_mentions", deploymodels.LiveProbeNodeScopeMissing, "unauthorized", 403))
	return record
}

// liveProbeFakeDeployService is the inner DeployService of the probe decorator; it records every call.
type liveProbeFakeDeployService struct {
	callOrder  *[]string
	deployment *deploymodels.Deployment
	err        error
	calls      []string
	targets    []string
}

// Deploy records the target and returns the canned deployment or error.
func (inner *liveProbeFakeDeployService) Deploy(ctx context.Context, target string) (*deploymodels.Deployment, error) {
	inner.record("Deploy")
	inner.targets = append(inner.targets, target)
	return inner.deployment, inner.err
}

// Undeploy records the call.
func (inner *liveProbeFakeDeployService) Undeploy(ctx context.Context) (*deploymodels.Deployment, error) {
	inner.record("Undeploy")
	return inner.deployment, inner.err
}

// StartRun records the call.
func (inner *liveProbeFakeDeployService) StartRun(ctx context.Context, scheduled bool) (deploymodels.RunOutcome, error) {
	inner.record("StartRun")
	return deploymodels.RunOutcome{RunID: "run-20261128T090000-0a1b2c"}, inner.err
}

// DecideRun records the call.
func (inner *liveProbeFakeDeployService) DecideRun(ctx context.Context, decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, error) {
	inner.record("DecideRun")
	return deploymodels.RunOutcome{RunID: decision.RunID}, inner.err
}

// record appends one call to the fake's own list and to the shared call order.
func (inner *liveProbeFakeDeployService) record(call string) {
	inner.calls = append(inner.calls, call)
	if inner.callOrder != nil {
		*inner.callOrder = append(*inner.callOrder, call)
	}
}

// liveProbeLogLines returns the log lines that contain every given part.
func liveProbeLogLines(logText string, parts ...string) []string {
	matching := []string{}
	for _, line := range strings.Split(logText, "\n") {
		matchesAll := line != ""
		for _, part := range parts {
			if !strings.Contains(line, part) {
				matchesAll = false
			}
		}
		if matchesAll {
			matching = append(matching, line)
		}
	}
	return matching
}

// liveProbeExistsFailingStore fails FileExists for one path and passes every other call to the store inside.
type liveProbeExistsFailingStore struct {
	storage.FileStore
	failPath string
}

// FileExists fails for the scripted path.
func (store liveProbeExistsFailingStore) FileExists(relativePath string) (bool, error) {
	if relativePath == store.failPath {
		return false, testutil.ErrDiskFull
	}
	return store.FileStore.FileExists(relativePath)
}
