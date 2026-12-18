package agentcommands

import "os"

// getJudgeEnv and getCodexCommandEnv read the judge settings without importing the config package.
func getJudgeEnv() string        { return os.Getenv("FORGE_JUDGE") }
func getCodexCommandEnv() string { return os.Getenv("FORGE_CODEX_COMMAND") }
