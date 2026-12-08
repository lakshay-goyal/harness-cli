# S24 review (fresh context)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F1 | block | R03 / §4.2 / T10 | The classifier request never set `AgentRunRequest.WorkingDirectory`. S17 R04 rejects a blank or relative `WorkingDirectory` with `ErrInvalidInput` before it starts anything, so with the real sidecar core every classification would fail with `core_error` (exit 9) and intake could never pass the policy step. | Added `WorkingDirectory string` (absolute) to `UsePolicySettings`. R03 now sends it and T10 asserts it. cross-spec: S28 must set `UsePolicySettings.WorkingDirectory` to the absolute project directory. |
| F2 | minor | §8 wiring | §8 did not mention the S36 hand-off or the `DefaultHelperModel` fallback that S28 R05/D05 use. | §8 now says that S28 builds the service (helper model falls back to `config.DefaultHelperModel`), and that S36 hands it to S29 and runs T28–T29. |
| F3 | minor | R03 | R03 did not mention the system prompt or user prompt sent with the request. §4.5 already defined them. | R03 now names "the §4.5 system prompt and user prompt". |
| F4 | minor | Q02 | Profile `interviewer` has model `claude-opus-5-5` in S08. S24 overrides `Model` with the helper model, which S17 accepts (the model is taken from the request). | No change. Q02 already records this. |

Checked and found consistent: 06-contracts §5 S24 (`PolicyVerdict` fields, `ClassifyRequest` signature; S24 adds fields without renaming any); exit codes 8, 9 and 10 (06-contracts §3); S07 `AgentRunRequest`/`AgentRunResult` field names, `StopReasonCompleted`, `EventSink`, `DefaultHelperModel`; S08 profile `interviewer`; `testutil.FixedClock`/`DiscardLogger` and `logger.NewWithWriter` exist in code. The rule file is JSON decoded in the service (no YAML outside repositories, D11). Typed errors live only in `apperrors/policy_errors.go`. The service fails closed (an infra failure gives exit 9, never allow). The goal is quoted as data and never logged. No goroutines. §5 matches the Owns cell. Dependencies S04 and S07 are in waves 1 and 2. No CROSS-SPEC lines and no REFINEMENTS flag for S24.

VERDICT: pass
