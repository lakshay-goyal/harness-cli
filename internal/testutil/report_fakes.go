package testutil

import (
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// CanonicalVerifyReportJSON is the exact stored form of NewTestVerifyReport (S21 spec §4.2):
// the bytes of json.MarshalIndent(NewTestVerifyReport(), "", "  "), with no trailing newline.
const CanonicalVerifyReportJSON = canonicalVerifyReportText

// PRDVerifyReportExampleJSON is the PRD §10.6 example text as printed: flattened metrics,
// no schema_version, "9f2c…" and 3.10.
const PRDVerifyReportExampleJSON = prdVerifyReportText

// canonicalVerifyReportText holds the 82 lines of S21 spec §4.2.
const canonicalVerifyReportText = `{
  "schema_version": 1,
  "workflow": "x-scheduled-posts",
  "spec_hash": "9f2c",
  "verdict": "pass_with_warnings",
  "mandatory_layers": [
    "L0",
    "L1",
    "L3",
    "L4"
  ],
  "layers": {
    "L0": {
      "status": "pass",
      "rules": 14
    },
    "L1": {
      "status": "pass",
      "nodes": [
        {
          "id": "draft",
          "kind": "llm",
          "status": "pass",
          "metrics": {
            "consistency_k5": "0.86",
            "rubric_pass": "0.92",
            "schema_valid": "1.0"
          }
        },
        {
          "id": "guard",
          "kind": "check",
          "status": "pass",
          "metrics": {
            "mutants_killed": "9/9"
          }
        },
        {
          "id": "publish",
          "kind": "action",
          "status": "pass",
          "metrics": {
            "error_paths": "6/6",
            "idempotent": "true"
          }
        }
      ]
    },
    "L3": {
      "status": "pass",
      "simulation": {
        "sim_window": "7d",
        "ledger": {
          "duplicates": "0",
          "failures_notified": "2/2",
          "posts": "15"
        }
      }
    },
    "L4": {
      "status": "warn",
      "criteria": [
        {
          "id": "SC1",
          "status": "pass"
        },
        {
          "id": "SC3",
          "status": "warn",
          "note": "2/12 drafts below voice rubric"
        }
      ],
      "judge_human_agreement": 0.88
    }
  },
  "cost": {
    "build_usd": 1.42,
    "projected_run_usd_month": 3.1
  },
  "created_at": "2026-11-28T09:00:00Z",
  "judge_fell_back": false
}`

// prdVerifyReportText holds PRD §10.6 (docs/reference/architecture.html) exactly as printed.
const prdVerifyReportText = `{
  "workflow": "x-scheduled-posts", "spec_hash": "9f2c…", "verdict": "pass_with_warnings",
  "layers": {
    "L0": {"status":"pass","rules":14},
    "L1": {"nodes":[
      {"id":"draft","kind":"llm","schema_valid":1.0,"rubric_pass":0.92,"consistency_k5":0.86,"status":"pass"},
      {"id":"guard","kind":"check","mutants_killed":"9/9","status":"pass"},
      {"id":"publish","kind":"action","error_paths":"6/6","idempotent":true,"status":"pass"}]},
    "L3": {"sim_window":"7d","ledger":{"posts":15,"duplicates":0,"failures_notified":"2/2"}},
    "L4": {"criteria":[{"id":"SC1","status":"pass"},{"id":"SC3","status":"warn","note":"2/12 drafts below voice rubric"}],
           "judge_human_agreement":0.88}
  },
  "cost": {"build_usd":1.42,"projected_run_usd_month":3.10}
}`

// testReportJudgeHumanAgreement is the L4 judge–human agreement of the canonical report.
const testReportJudgeHumanAgreement = 0.88

// NewTestVerifyReport returns the canonical x-scheduled-posts report, created at FixedTime.
// Every call returns new maps, slices and pointers, so a test may change its copy freely.
func NewTestVerifyReport() *verifymodels.VerifyReport {
	judgeHumanAgreement := testReportJudgeHumanAgreement
	return &verifymodels.VerifyReport{
		SchemaVersion:   verifymodels.CurrentVerifyReportSchemaVersion,
		Workflow:        "x-scheduled-posts",
		SpecHash:        "9f2c",
		Verdict:         verifymodels.VerdictPassWithWarnings,
		MandatoryLayers: []string{verifymodels.LayerL0, verifymodels.LayerL1, verifymodels.LayerL3, verifymodels.LayerL4},
		Layers: map[string]verifymodels.LayerResult{
			verifymodels.LayerL0: {Status: sharedmodels.CheckStatusPass, Rules: 14},
			verifymodels.LayerL1: {Status: sharedmodels.CheckStatusPass, Nodes: newTestReportNodes()},
			verifymodels.LayerL3: {
				Status: sharedmodels.CheckStatusPass,
				Simulation: &verifymodels.SimulationResult{
					Window: "7d",
					Ledger: map[string]string{"posts": "15", "duplicates": "0", "failures_notified": "2/2"},
				},
			},
			verifymodels.LayerL4: {
				Status: sharedmodels.CheckStatusWarn,
				Criteria: []verifymodels.CriterionResult{
					{ID: fixtureCriterionOneID, Status: sharedmodels.CheckStatusPass},
					{ID: fixtureCriterionThreeID, Status: sharedmodels.CheckStatusWarn, Note: "2/12 drafts below voice rubric"},
				},
				JudgeHumanAgreement: &judgeHumanAgreement,
			},
		},
		Cost:          verifymodels.ReportCost{BuildUSD: 1.42, ProjectedRunUSDMonth: 3.10},
		CreatedAt:     FixedTime,
		JudgeFellBack: false,
	}
}

// newTestReportNodes returns the three L1 nodes of the canonical report.
func newTestReportNodes() []verifymodels.NodeResult {
	return []verifymodels.NodeResult{
		{
			ID:      fixtureDraftNodeID,
			Kind:    "llm",
			Status:  sharedmodels.CheckStatusPass,
			Metrics: map[string]string{"schema_valid": "1.0", "rubric_pass": "0.92", "consistency_k5": "0.86"},
		},
		{
			ID:      "guard",
			Kind:    "check",
			Status:  sharedmodels.CheckStatusPass,
			Metrics: map[string]string{"mutants_killed": "9/9"},
		},
		{
			ID:      fixturePublishNodeID,
			Kind:    "action",
			Status:  sharedmodels.CheckStatusPass,
			Metrics: map[string]string{"error_paths": "6/6", "idempotent": "true"},
		},
	}
}

// NewTestLayers returns one layer per entry with only Status set, for verdict tests.
func NewTestLayers(statuses map[string]sharedmodels.CheckStatus) map[string]verifymodels.LayerResult {
	layers := map[string]verifymodels.LayerResult{}
	for layerName, status := range statuses {
		layers[layerName] = verifymodels.LayerResult{Status: status}
	}
	return layers
}

// NewTestTraceabilityMatrix returns SC1 (test pass + judge pass), SC2 (node only), SC3 (judge warn).
func NewTestTraceabilityMatrix() *designmodels.TraceabilityMatrix {
	return &designmodels.TraceabilityMatrix{
		SchemaVersion: designmodels.CurrentTraceabilitySchemaVersion,
		Criteria: []designmodels.TracedCriterion{
			{
				ID:   fixtureCriterionOneID,
				Text: "every scheduled post is published once at its time",
				Covers: []designmodels.CoverRef{
					{Kind: designmodels.CoverKindTest, ID: "tests/nodes/publish.test.ts", Status: sharedmodels.CheckStatusPass},
					{Kind: designmodels.CoverKindJudge, ID: "rubrics/schedule.md", Status: sharedmodels.CheckStatusPass},
				},
				Status: sharedmodels.CheckStatusPass,
			},
			{
				ID:     secondCriterionID,
				Text:   "no post is published twice",
				Covers: []designmodels.CoverRef{{Kind: designmodels.CoverKindNode, ID: fixturePublishNodeID, Status: sharedmodels.CheckStatusPass}},
				Status: sharedmodels.CheckStatusUnknown,
			},
			{
				ID:     fixtureCriterionThreeID,
				Text:   "drafts match the account voice",
				Covers: []designmodels.CoverRef{{Kind: designmodels.CoverKindJudge, ID: "rubrics/voice.md", Status: sharedmodels.CheckStatusWarn}},
				Status: sharedmodels.CheckStatusWarn,
			},
		},
	}
}
