package simulate_test

import (
	"encoding/json"
	"reflect"
	"testing"

	simulate "harness_cli/internal/services/simulate"

	"harness_cli/internal/models/verifymodels"
)

// faultPlanExampleJSON is the §4.2 example: BuildFaultPlan(1, 15) as written to sim/fault-plans/<run-id>.json.
const faultPlanExampleJSON = `{
  "schema_version": 1,
  "seed": 1,
  "faults": [
    {
      "kind": "429",
      "probability": 0.2,
      "from_fire": 2,
      "retry_after_seconds": 30
    },
    {
      "kind": "timeout",
      "probability": 0.05,
      "from_fire": 2,
      "timeout_seconds": 20
    },
    {
      "kind": "kill",
      "fire": 2,
      "call": 1
    }
  ]
}
`

// faultPlanKillRule returns the kill rule of a plan and whether there is one.
func faultPlanKillRule(plan verifymodels.FaultPlan) (verifymodels.FaultRule, bool) {
	for _, rule := range plan.Faults {
		if rule.Kind == verifymodels.FaultKindKill {
			return rule, true
		}
	}
	return verifymodels.FaultRule{}, false
}

// T05 (R12, R10; finder E14): the plan is pure and seeded: (1, 15) is the §4.2 example, the same input gives the
// same plan, seed 16 kills fire 2 call 2, and boundary seeds keep fire and call in range. With two or more fires a
// kill aimed at fire 1 moves to fire 2, so the first run stays free of faults (feature 012, D34 c).
func TestBuildFaultPlanIsSeededAndPure(t *testing.T) {
	firstPlan := simulate.BuildFaultPlan(1, 15)
	secondPlan := simulate.BuildFaultPlan(1, 15)

	encodedPlan, err := json.MarshalIndent(firstPlan, "", "  ")
	if err != nil {
		t.Fatalf("could not encode the plan: %v", err)
	}
	if string(encodedPlan)+"\n" != faultPlanExampleJSON {
		t.Errorf("expected the §4.2 example:\n%s\ngot:\n%s", faultPlanExampleJSON, encodedPlan)
	}
	if !reflect.DeepEqual(firstPlan, secondPlan) {
		t.Errorf("expected the same plan twice, got %+v and %+v", firstPlan, secondPlan)
	}
	if simulate.DefaultSimulationSeed != 1 {
		t.Errorf("expected the default seed 1, got %d", simulate.DefaultSimulationSeed)
	}

	testCases := []struct {
		name         string
		seed         int64
		plannedFires int
		expectedFire int
		expectedCall int
	}{
		{name: "seed 16 of 15", seed: 16, plannedFires: 15, expectedFire: 2, expectedCall: 2},
		{name: "seed 0 of 15", seed: 0, plannedFires: 15, expectedFire: 2, expectedCall: 1},
		{name: "seed 15 of 15", seed: 15, plannedFires: 15, expectedFire: 2, expectedCall: 2},
		{name: "largest seed of 1", seed: 4294967295, plannedFires: 1, expectedFire: 1, expectedCall: 2},
		{name: "largest seed of 2", seed: 4294967295, plannedFires: 2, expectedFire: 2, expectedCall: 2},
		{name: "largest seed of 10000", seed: 4294967295, plannedFires: 10000, expectedFire: 7296, expectedCall: 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			plan := simulate.BuildFaultPlan(testCase.seed, testCase.plannedFires)

			killRule, found := faultPlanKillRule(plan)
			if !found {
				t.Fatalf("expected a kill rule, got %+v", plan.Faults)
			}
			if killRule.Fire != testCase.expectedFire || killRule.Call != testCase.expectedCall {
				t.Errorf("expected kill fire %d call %d, got fire %d call %d", testCase.expectedFire, testCase.expectedCall, killRule.Fire, killRule.Call)
			}
			if plan.Seed != testCase.seed || plan.SchemaVersion != verifymodels.CurrentSimulationSchemaVersion {
				t.Errorf("expected seed %d and schema version 1, got %d and %d", testCase.seed, plan.Seed, plan.SchemaVersion)
			}
		})
	}
}

// T06 (R12, E28; finder E13): with no planned fires (webhook trigger, no schedule) there is no kill rule and no
// division by zero; the 429 and timeout rules stay.
func TestBuildFaultPlanWithoutFiresHasNoKillRule(t *testing.T) {
	plan := simulate.BuildFaultPlan(42, 0)

	if _, found := faultPlanKillRule(plan); found {
		t.Errorf("expected no kill rule with 0 planned fires, got %+v", plan.Faults)
	}
	expectedFaults := []verifymodels.FaultRule{
		{Kind: verifymodels.FaultKindTooManyRequests, Probability: 0.2, RetryAfterSeconds: 30},
		{Kind: verifymodels.FaultKindTimeout, Probability: 0.05, TimeoutSeconds: 20},
	}
	if !reflect.DeepEqual(plan.Faults, expectedFaults) {
		t.Errorf("expected only the 429 and timeout rules, got %+v", plan.Faults)
	}
	if plan.Seed != 42 {
		t.Errorf("expected seed 42, got %d", plan.Seed)
	}
}

// faultPlanRuleCanHit reports whether a rule can hit a call of the given fire.
func faultPlanRuleCanHit(rule verifymodels.FaultRule, fire int) bool {
	if fire < rule.FromFire {
		return false
	}
	return rule.Probability > 0 || rule.Fire == fire
}

// Feature 012, D34 c: with two or more runs no fault of any kind can hit run 1, and all three kinds can hit a later run.
func TestBuildFaultPlanLeavesTheFirstOfSeveralRunsFreeOfFaults(t *testing.T) {
	for _, plannedFires := range []int{2, 4, 5, 7, 15, 24} {
		for seed := int64(0); seed <= 50; seed++ {
			plan := simulate.BuildFaultPlan(seed, plannedFires)

			kindsAfterRunOne := map[string]bool{}
			for _, rule := range plan.Faults {
				if faultPlanRuleCanHit(rule, 1) {
					t.Errorf("seed %d of %d runs: expected no fault in run 1, got %+v", seed, plannedFires, rule)
				}
				for fire := 2; fire <= plannedFires; fire++ {
					if faultPlanRuleCanHit(rule, fire) {
						kindsAfterRunOne[rule.Kind] = true
					}
				}
			}
			if len(kindsAfterRunOne) != 3 {
				t.Errorf("seed %d of %d runs: expected all three kinds after run 1, got %v", seed, plannedFires, kindsAfterRunOne)
			}
		}
	}
}

// Feature 012, D34 c: the only run of a window gets the kill alone, because a kill is always resumed and a 429 or a
// timeout is only retried when its step has a retry block.
func TestBuildFaultPlanForOneRunHasOnlyTheKill(t *testing.T) {
	for seed := int64(0); seed <= 50; seed++ {
		plan := simulate.BuildFaultPlan(seed, 1)

		if len(plan.Faults) != 1 || plan.Faults[0].Kind != verifymodels.FaultKindKill || plan.Faults[0].Fire != 1 {
			t.Errorf("seed %d: expected only a kill of run 1, got %+v", seed, plan.Faults)
		}
		if !plan.Faults[0].SkipUnsafeWrites {
			t.Errorf("seed %d: expected the kill to skip unsafe writes, because that run could not go on (D41), got %+v", seed, plan.Faults[0])
		}
	}
}

// Feature 012, D41: with several runs the kill may hit any call, because another run shows that the workflow works.
func TestBuildFaultPlanForSeveralRunsDoesNotSkipUnsafeWrites(t *testing.T) {
	for _, plannedFires := range []int{0, 2, 7, 24} {
		for _, rule := range simulate.BuildFaultPlan(1, plannedFires).Faults {
			if rule.SkipUnsafeWrites {
				t.Errorf("%d runs: expected no rule to skip unsafe writes, got %+v", plannedFires, rule)
			}
		}
	}
}
