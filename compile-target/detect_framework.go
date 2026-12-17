package compiletarget

import "harness_cli/internal/types"

// STUBS for the red tests of slice 5 (S01 step 2). The slice replaces them.

// FrameworkDetection is what DetectFramework found in one product folder.
type FrameworkDetection struct {
	// Framework is the framework whose detector passed in full; "" when none did.
	Framework string
	// Reasons names every condition that failed, one text each.
	Reasons []string
	// EvidenceMissing is true when the only failed conditions are a missing label or a missing spec hash: an older
	// product (D104).
	EvidenceMissing bool
}

// DetectFramework runs the detector of every framework on the folder of the product (relative to the store root;
// "." for the TypeScript project) and says which one the product is. expectedSpecHash is the current spec hash.
func DetectFramework(_ types.FileStore, _ string, _ string) FrameworkDetection {
	return FrameworkDetection{}
}
