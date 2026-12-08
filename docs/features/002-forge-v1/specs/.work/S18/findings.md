# S18 findings
- go.mod:3 go 1.24 (exec.Cmd.Cancel/WaitDelay available since 1.20).
- internal/config/config.go:44-46 bad env value → ErrInvalidInput (pattern S07 copies); S07 §4.6 private readTrimmedEnvOrDefault, loadXWith(lookup) for tests.
- internal/apperrors/project_errors.go:6-71 error shape, Unwrap on wrapping errors; validation_errors.go:6 ErrInvalidInput.
- S07 §4.2 JudgeAdapter types; §4.4 NewScriptedJudgeAdapter(scriptPath) (JudgeAdapter, error); §4.6 config.CoreScriptEnvName; D21 tests in adapters_test; R01 adapters import only stdlib + internal.
- S07 §4.8 ErrCoreUpstream exit 9; context cancellation returned raw.
- S08 §4.1 models.ProfileJudge; §4.4 judge profile row; AgentProfile{Name, Model, Mode, AllowedTools, MaxTurns, TokenBudget,…}.
- S09 §4.4 process_unix.go Setpgid + group kill pattern (S18 repeats it for ProcessRunner in its own files).
- PRD §10.5 (00-prd.md:642-650): different family, fresh context, error(infra) never pass or fail, agent-judge with tools for high stakes.
- 06-context.md:52 codex on PATH locally; CI must not assume it.
