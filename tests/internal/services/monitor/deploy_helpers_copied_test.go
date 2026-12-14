package monitor_test

import (
	"context"
	"strings"
	"time"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/testutil"
)

// Test helpers copied from the deploy package tests, because a test can only use helpers of its own package.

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

// liveProbeOKNode is one ok read node result.
func liveProbeOKNode(nodeID string, connector string, operation string) deploymodels.LiveProbeNodeResult {
	return deploymodels.LiveProbeNodeResult{NodeID: nodeID, Connector: connector, Operation: operation, Status: deploymodels.LiveProbeNodeOK, LatencyMilliseconds: 412}
}

// liveProbeFailedNode is one read node result that did not pass.
func liveProbeFailedNode(nodeID string, status string, errorCode string, httpStatus int) deploymodels.LiveProbeNodeResult {
	return deploymodels.LiveProbeNodeResult{NodeID: nodeID, Connector: "x", Operation: "list_mentions", Status: status, ErrorCode: errorCode, HTTPStatus: httpStatus, LatencyMilliseconds: 98}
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
