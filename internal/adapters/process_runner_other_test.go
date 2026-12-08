//go:build !unix

package adapters_test

// Without unix there is no process group and no signal, so the fake program just reports a failure code.
const processHelperUnsupportedExitCode = 96

// spawnSleepingChild is not supported here.
func spawnSleepingChild() int { return processHelperUnsupportedExitCode }

// killOwnProcess is not supported here.
func killOwnProcess() int { return processHelperUnsupportedExitCode }
