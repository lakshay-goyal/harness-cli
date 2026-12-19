package shared

import "harness_cli/internal/models/sharedmodels"

// IsMadeForTarget reports whether a saved result belongs to the framework of the signed contract. A contract without
// a target is from before the target existed, so every result counts as its own. For a contract with a target, a
// result that names no framework does not count.
func IsMadeForTarget(savedTarget *sharedmodels.ProductTarget, signedTarget *sharedmodels.ProductTarget) bool {
	if signedTarget == nil {
		return true
	}
	return savedTarget != nil && savedTarget.Framework == signedTarget.Framework
}
