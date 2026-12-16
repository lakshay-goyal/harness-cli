package simulate

import "harness_cli/internal/models/verifymodels"

// DefaultSimulationSeed is the seed `forge simulate` uses when no --seed is given.
const DefaultSimulationSeed int64 = 1

// Defaults of the seeded fault plan (S44 §4.4).
const (
	defaultTooManyRequestsProbability = 0.2
	defaultRetryAfterSeconds          = 30
	defaultTimeoutProbability         = 0.05
	defaultTimeoutSeconds             = 20
	killCallChoices                   = 2 // the kill hits the first or the second call of its fire
	firstFireWithFaults               = 2 // with two or more fires the first one stays free of faults (D34 c)
)

// BuildFaultPlan returns the default seeded fault plan for a run with plannedFires fires. It is pure:
// the same seed and fire count always give the same plan. With two or more fires the first one gets no fault, so a
// working workflow always has a run that works. The only fire of a window gets just the kill: a killed run is
// resumed, while a 429 or a timeout is only retried when its step has a retry block. That kill skips writes with
// replay "unsafe": a run killed there stops on purpose, because the write may already have happened (D41).
func BuildFaultPlan(seed int64, plannedFires int) verifymodels.FaultPlan {
	if plannedFires == 1 {
		killRule := buildKillRule(seed, plannedFires)
		killRule.SkipUnsafeWrites = true
		return newFaultPlan(seed, []verifymodels.FaultRule{killRule})
	}
	faults := []verifymodels.FaultRule{
		{Kind: verifymodels.FaultKindTooManyRequests, Probability: defaultTooManyRequestsProbability, RetryAfterSeconds: defaultRetryAfterSeconds},
		{Kind: verifymodels.FaultKindTimeout, Probability: defaultTimeoutProbability, TimeoutSeconds: defaultTimeoutSeconds},
	}
	// A webhook or an unreadable schedule has no planned fires, so there is no fire to kill.
	if plannedFires > 1 {
		faults[0].FromFire = firstFireWithFaults
		faults[1].FromFire = firstFireWithFaults
		faults = append(faults, buildKillRule(seed, plannedFires))
	}
	return newFaultPlan(seed, faults)
}

// UntriedFaultKinds lists the fault kinds BuildFaultPlan leaves out because the window has only one fire.
func UntriedFaultKinds(plannedFires int) []string {
	if plannedFires != 1 {
		return nil
	}
	return []string{verifymodels.FaultKindTooManyRequests, verifymodels.FaultKindTimeout}
}

// newFaultPlan wraps the rules in a plan of the current schema version.
func newFaultPlan(seed int64, faults []verifymodels.FaultRule) verifymodels.FaultPlan {
	return verifymodels.FaultPlan{SchemaVersion: verifymodels.CurrentSimulationSchemaVersion, Seed: seed, Faults: faults}
}

// buildKillRule picks the fire (1 + seed mod plannedFires) and the call (1 + (seed div plannedFires) mod 2) to kill.
// A kill aimed at the first of several fires moves to the second one.
func buildKillRule(seed int64, plannedFires int) verifymodels.FaultRule {
	fireCount := int64(plannedFires)
	fire := 1 + seed%fireCount
	if fire == 1 && fireCount > 1 {
		fire = firstFireWithFaults
	}
	call := 1 + (seed/fireCount)%killCallChoices
	return verifymodels.FaultRule{Kind: verifymodels.FaultKindKill, Fire: int(fire), Call: int(call)}
}
