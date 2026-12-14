package deploymappers_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	deploymappers "harness_cli/internal/mappers/deploymappers"

	"harness_cli/internal/dtos/deploydtos"
	"harness_cli/internal/models/deploymodels"
)

// liveProbeMapperRunID is the run id of the spec §4.4 example.
const liveProbeMapperRunID = "run-20261209T100000-0a1b2c"

// liveProbeMapperRecordPath is the FORGE_DIR-relative path of the example record.
const liveProbeMapperRecordPath = "probes/" + liveProbeMapperRunID + ".json"

// liveProbeMapperRecord is the §4.4 example record; its times are in Berlin time to prove the UTC output (finder E65).
func liveProbeMapperRecord() *deploymodels.LiveProbeRecord {
	berlin := time.FixedZone("CET", 60*60)
	return &deploymodels.LiveProbeRecord{
		SchemaVersion: 1, RunID: liveProbeMapperRunID, Trigger: deploymodels.LiveProbeTriggerDeploy, ProjectDirectory: ".",
		SpecHash: "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3", Version: "spec-9f2c41aa07be",
		Status: deploymodels.LiveProbeStatusFailed,
		Nodes: []deploymodels.LiveProbeNodeResult{
			{NodeID: "next_post", Connector: "sheets", Operation: "read_rows", Status: deploymodels.LiveProbeNodeOK, LatencyMilliseconds: 412},
			{NodeID: "fetch_mentions", Connector: "x", Operation: "list_mentions", Status: deploymodels.LiveProbeNodeScopeMissing, ErrorCode: "unauthorized", HTTPStatus: 403, LatencyMilliseconds: 98},
		},
		StartedAt:  time.Date(2026, 12, 9, 11, 0, 0, 0, berlin),
		FinishedAt: time.Date(2026, 12, 9, 11, 0, 2, 0, berlin),
	}
}

// liveProbeMapperJSON marshals a value and returns its text.
func liveProbeMapperJSON(t *testing.T, value any) string {
	t.Helper()

	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("could not marshal: %v", err)
	}
	return string(data)
}

// T24 (R25, R26; §4.8; finder E65): the probe DTO copies the record with RFC 3339 UTC times and the record path, omits
// an empty error code and http status, never prints null nodes, and a probed deployment without a deployment prints null.
func TestLiveProbeMapperBuildsDTOs(t *testing.T) {
	t.Run("probe", func(t *testing.T) {
		probeDTO := deploymappers.ToLiveProbeDTO(liveProbeMapperRecord(), liveProbeMapperRecordPath)

		wantDTO := deploydtos.LiveProbeDTO{
			RunID: liveProbeMapperRunID, Trigger: deploymodels.LiveProbeTriggerDeploy, Status: deploymodels.LiveProbeStatusFailed,
			SpecHash: "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3",
			Nodes: []deploydtos.LiveProbeNodeDTO{
				{NodeID: "next_post", Connector: "sheets", Operation: "read_rows", Status: "ok", LatencyMS: 412},
				{NodeID: "fetch_mentions", Connector: "x", Operation: "list_mentions", Status: "scope_missing", ErrorCode: "unauthorized", HTTPStatus: 403, LatencyMS: 98},
			},
			RecordPath: liveProbeMapperRecordPath, StartedAt: "2026-12-09T10:00:00Z", FinishedAt: "2026-12-09T10:00:02Z",
		}
		if !reflect.DeepEqual(probeDTO, wantDTO) {
			t.Errorf("expected\n%+v\ngot\n%+v", wantDTO, probeDTO)
		}
		text := liveProbeMapperJSON(t, probeDTO)
		for _, wanted := range []string{`"run_id":"` + liveProbeMapperRunID + `"`, `"record_path":"` + liveProbeMapperRecordPath + `"`, `"node_id":"next_post"`, `"latency_ms":412`, `"http_status":403`, `"error_code":"unauthorized"`, `"started_at":"2026-12-09T10:00:00Z"`} {
			if !strings.Contains(text, wanted) {
				t.Errorf("expected %s in %s", wanted, text)
			}
		}
		if strings.Count(text, `"error_code"`) != 1 || strings.Count(text, `"http_status"`) != 1 {
			t.Errorf("expected the ok node to omit error_code and http_status, got %s", text)
		}
	})

	t.Run("no nodes prints an empty list", func(t *testing.T) {
		record := liveProbeMapperRecord()
		record.Status = deploymodels.LiveProbeStatusNoReadNodes
		record.Nodes = nil

		text := liveProbeMapperJSON(t, deploymappers.ToLiveProbeDTO(record, liveProbeMapperRecordPath))

		if !strings.Contains(text, `"nodes":[]`) {
			t.Errorf("expected nodes [], got %s", text)
		}
	})

	t.Run("the DTO does not share the record's node list", func(t *testing.T) {
		record := liveProbeMapperRecord()

		probeDTO := deploymappers.ToLiveProbeDTO(record, liveProbeMapperRecordPath)
		record.Nodes[0].Status = deploymodels.LiveProbeNodeError

		if probeDTO.Nodes[0].Status != deploymodels.LiveProbeNodeOK {
			t.Errorf("expected the DTO to keep its own copy, got %s", probeDTO.Nodes[0].Status)
		}
	})

	t.Run("probed deployment without a deployment", func(t *testing.T) {
		probed := &deploymodels.ProbedDeployment{Probe: liveProbeMapperRecord(), Deployment: nil}

		probedDTO := deploymappers.ToProbedDeploymentDTO(probed, liveProbeMapperRecordPath)

		text := liveProbeMapperJSON(t, probedDTO)
		if !strings.Contains(text, `"deployment":null`) || !strings.HasPrefix(text, `{"probe":{`) {
			t.Errorf("expected probe then deployment null, got %s", text)
		}
		if probedDTO.Probe.RunID != liveProbeMapperRunID || probedDTO.Deployment != nil {
			t.Errorf("unexpected DTO %+v", probedDTO)
		}
	})

	t.Run("probed deployment with a deployment uses S51's DTO", func(t *testing.T) {
		deployment := &deploymodels.Deployment{
			SchemaVersion: 1, Target: deploymodels.DeployTargetLocalCron, Scheduler: "crontab", EntryID: "forge-1a2b3c4d5e6f",
			Status: deploymodels.DeploymentStatusCanary, CanaryRunsRequired: 3, RequiredSecrets: []string{"X_API_TOKEN"},
			DeployedAt: time.Date(2026, 12, 9, 10, 0, 3, 0, time.UTC),
		}
		probed := &deploymodels.ProbedDeployment{Probe: liveProbeMapperRecord(), Deployment: deployment}

		probedDTO := deploymappers.ToProbedDeploymentDTO(probed, liveProbeMapperRecordPath)

		wantDeployment := deploymappers.ToDeploymentDTO(deployment)
		if probedDTO.Deployment == nil || !reflect.DeepEqual(*probedDTO.Deployment, wantDeployment) {
			t.Errorf("expected S51's deployment DTO, got %+v", probedDTO.Deployment)
		}
		if !reflect.DeepEqual(probedDTO.Probe, deploymappers.ToLiveProbeDTO(liveProbeMapperRecord(), liveProbeMapperRecordPath)) {
			t.Errorf("expected the probe DTO, got %+v", probedDTO.Probe)
		}
	})
}
