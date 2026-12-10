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
)

// BuildFaultPlan returns the default seeded fault plan for a run with plannedFires fires. It is pure:
// the same seed and fire count always give the same plan.
func BuildFaultPlan(seed int64, plannedFires int) verifymodels.FaultPlan {
	faults := []verifymodels.FaultRule{
		{Kind: verifymodels.FaultKindTooManyRequests, Probability: defaultTooManyRequestsProbability, RetryAfterSeconds: defaultRetryAfterSeconds},
		{Kind: verifymodels.FaultKindTimeout, Probability: defaultTimeoutProbability, TimeoutSeconds: defaultTimeoutSeconds},
	}
	// A webhook or an unreadable schedule has no planned fires, so there is no fire to kill.
	if plannedFires > 0 {
		faults = append(faults, buildKillRule(seed, plannedFires))
	}
	return verifymodels.FaultPlan{SchemaVersion: verifymodels.CurrentSimulationSchemaVersion, Seed: seed, Faults: faults}
}

// buildKillRule picks the fire (1 + seed mod plannedFires) and the call (1 + (seed div plannedFires) mod 2) to kill.
func buildKillRule(seed int64, plannedFires int) verifymodels.FaultRule {
	fireCount := int64(plannedFires)
	fire := 1 + seed%fireCount
	call := 1 + (seed/fireCount)%killCallChoices
	return verifymodels.FaultRule{Kind: verifymodels.FaultKindKill, Fire: int(fire), Call: int(call)}
}
