//go:build !unix

package sidecar_test

import . "harness_cli/internal/sidecar"

// processIsRunning cannot check a process id without Unix signals, so it says "gone".
// Windows process handling is out of scope for S09 (spec §9 Q06).
func processIsRunning(pid int) bool {
	return false
}
