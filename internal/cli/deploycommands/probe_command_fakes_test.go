package deploycommands

import (
	"context"
	"time"

	"harness_cli/internal/models"
	"harness_cli/internal/requests"
)

// probeCommandRunID is the run id of the spec §4.10 example.
const probeCommandRunID = "run-20261209T100000-0a1b2c"

// probeCommandFakeLiveProbeService records every call and returns a canned record and error.
type probeCommandFakeLiveProbeService struct {
	record           *models.LiveProbeRecord
	err              error
	liveRequests     []requests.ProbeRequest
	workspaceTargets []models.LiveProbeTarget
}

// ProbeLive records the request and returns the canned answer.
func (service *probeCommandFakeLiveProbeService) ProbeLive(ctx context.Context, request requests.ProbeRequest) (*models.LiveProbeRecord, error) {
	service.liveRequests = append(service.liveRequests, request)
	return service.record, service.err
}

// ProbeWorkspace records the target; no command calls it.
func (service *probeCommandFakeLiveProbeService) ProbeWorkspace(ctx context.Context, target models.LiveProbeTarget) (*models.LiveProbeRecord, error) {
	service.workspaceTargets = append(service.workspaceTargets, target)
	return service.record, service.err
}

// calls counts every service call.
func (service *probeCommandFakeLiveProbeService) calls() int {
	return len(service.liveRequests) + len(service.workspaceTargets)
}

// probeCommandFailedRecord is the spec §4.4 / §4.10 example: next_post ok, fetch_mentions scope_missing.
func probeCommandFailedRecord() *models.LiveProbeRecord {
	return &models.LiveProbeRecord{
		SchemaVersion: 1, RunID: probeCommandRunID, Trigger: models.LiveProbeTriggerManual, ProjectDirectory: ".",
		SpecHash: "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3", Version: "spec-9f2c41aa07be",
		Status: models.LiveProbeStatusFailed,
		Nodes: []models.LiveProbeNodeResult{
			{NodeID: "next_post", Connector: "sheets", Operation: "read_rows", Status: models.LiveProbeNodeOK, LatencyMilliseconds: 412},
			{NodeID: "fetch_mentions", Connector: "x", Operation: "list_mentions", Status: models.LiveProbeNodeScopeMissing, ErrorCode: "unauthorized", HTTPStatus: 403, LatencyMilliseconds: 98},
		},
		StartedAt:  time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC),
		FinishedAt: time.Date(2026, 12, 9, 10, 0, 2, 0, time.UTC),
	}
}

// probeCommandPassedRecord is the example with only next_post, which passed.
func probeCommandPassedRecord() *models.LiveProbeRecord {
	record := probeCommandFailedRecord()
	record.Status = models.LiveProbeStatusPassed
	record.Nodes = record.Nodes[:1]
	return record
}

// probeCommandFailedText is the spec §4.10 text of probeCommandFailedRecord.
const probeCommandFailedText = "Live read probe run-20261209T100000-0a1b2c: failed (1 of 2 read nodes ok)\n" +
	"  next_post  sheets.read_rows  ok  412ms\n" +
	"  fetch_mentions  x.list_mentions  scope_missing  unauthorized 403  98ms\n" +
	"Nothing was written. Record: probes/run-20261209T100000-0a1b2c.json\n"

// probeCommandPassedText is the §4.10 text of probeCommandPassedRecord.
const probeCommandPassedText = "Live read probe run-20261209T100000-0a1b2c: passed (1 of 1 read nodes ok)\n" +
	"  next_post  sheets.read_rows  ok  412ms\n" +
	"Nothing was written. Record: probes/run-20261209T100000-0a1b2c.json\n"
