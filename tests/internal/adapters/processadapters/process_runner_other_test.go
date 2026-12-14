//go:build !unix

package processadapters_test

// Without unix there is no process group and no signal, so the fake program just reports a failure code.
const processHelperUnsupportedExitCode = 96

// processHelperSpawnSleepingChild is not supported here.
func processHelperSpawnSleepingChild() int { return processHelperUnsupportedExitCode }

// processHelperKillOwnProcess is not supported here.
func processHelperKillOwnProcess() int { return processHelperUnsupportedExitCode }

// processHelperExitLeavingChild is not supported here.
func processHelperExitLeavingChild() int { return processHelperUnsupportedExitCode }
