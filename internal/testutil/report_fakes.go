package testutil

import "harness_cli/internal/models"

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

// prdVerifyReportText holds PRD §10.6 (architecture.html) exactly as printed.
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
func NewTestVerifyReport() *models.VerifyReport {
	judgeHumanAgreement := testReportJudgeHumanAgreement
	return &models.VerifyReport{
		SchemaVersion:   models.CurrentVerifyReportSchemaVersion,
		Workflow:        "x-scheduled-posts",
		SpecHash:        "9f2c",
		Verdict:         models.VerdictPassWithWarnings,
		MandatoryLayers: []string{models.LayerL0, models.LayerL1, models.LayerL3, models.LayerL4},
		Layers: map[string]models.LayerResult{
			models.LayerL0: {Status: models.CheckStatusPass, Rules: 14},
			models.LayerL1: {Status: models.CheckStatusPass, Nodes: newTestReportNodes()},
			models.LayerL3: {
				Status: models.CheckStatusPass,
				Simulation: &models.SimulationResult{
					Window: "7d",
					Ledger: map[string]string{"posts": "15", "duplicates": "0", "failures_notified": "2/2"},
				},
			},
			models.LayerL4: {
				Status: models.CheckStatusWarn,
				Criteria: []models.CriterionResult{
					{ID: fixtureCriterionOneID, Status: models.CheckStatusPass},
					{ID: fixtureCriterionThreeID, Status: models.CheckStatusWarn, Note: "2/12 drafts below voice rubric"},
				},
				JudgeHumanAgreement: &judgeHumanAgreement,
			},
		},
		Cost:          models.ReportCost{BuildUSD: 1.42, ProjectedRunUSDMonth: 3.10},
		CreatedAt:     FixedTime,
		JudgeFellBack: false,
	}
}

// newTestReportNodes returns the three L1 nodes of the canonical report.
func newTestReportNodes() []models.NodeResult {
	return []models.NodeResult{
		{
			ID:      fixtureDraftNodeID,
			Kind:    "llm",
			Status:  models.CheckStatusPass,
			Metrics: map[string]string{"schema_valid": "1.0", "rubric_pass": "0.92", "consistency_k5": "0.86"},
		},
		{
			ID:      "guard",
			Kind:    "check",
			Status:  models.CheckStatusPass,
			Metrics: map[string]string{"mutants_killed": "9/9"},
		},
		{
			ID:      fixturePublishNodeID,
			Kind:    "action",
			Status:  models.CheckStatusPass,
			Metrics: map[string]string{"error_paths": "6/6", "idempotent": "true"},
		},
	}
}

// NewTestLayers returns one layer per entry with only Status set, for verdict tests.
func NewTestLayers(statuses map[string]models.CheckStatus) map[string]models.LayerResult {
	layers := map[string]models.LayerResult{}
	for layerName, status := range statuses {
		layers[layerName] = models.LayerResult{Status: status}
	}
	return layers
}

// NewTestTraceabilityMatrix returns SC1 (test pass + judge pass), SC2 (node only), SC3 (judge warn).
func NewTestTraceabilityMatrix() *models.TraceabilityMatrix {
	return &models.TraceabilityMatrix{
		SchemaVersion: models.CurrentTraceabilitySchemaVersion,
		Criteria: []models.TracedCriterion{
			{
				ID:   fixtureCriterionOneID,
				Text: "every scheduled post is published once at its time",
				Covers: []models.CoverRef{
					{Kind: models.CoverKindTest, ID: "tests/nodes/publish.test.ts", Status: models.CheckStatusPass},
					{Kind: models.CoverKindJudge, ID: "rubrics/schedule.md", Status: models.CheckStatusPass},
				},
				Status: models.CheckStatusPass,
			},
			{
				ID:     "SC2",
				Text:   "no post is published twice",
				Covers: []models.CoverRef{{Kind: models.CoverKindNode, ID: fixturePublishNodeID, Status: models.CheckStatusPass}},
				Status: models.CheckStatusUnknown,
			},
			{
				ID:     fixtureCriterionThreeID,
				Text:   "drafts match the account voice",
				Covers: []models.CoverRef{{Kind: models.CoverKindJudge, ID: "rubrics/voice.md", Status: models.CheckStatusWarn}},
				Status: models.CheckStatusWarn,
			},
		},
	}
}
