# S61 review (fresh context, RW pass)

Checked against owners' §4: S54 `VerifyDependencies` (16 fields, all passed) / `NewVerifyService` / `VerifyHTMLWriter.WriteHTMLReport` / `NewEventLogTrajectorySource(eventRepository, specService)`; S41 `NewTrajectoryEvalService`; S55 `MonitorDependencies`, `MonitorSettings`, `NewMonitorService(deps, settings, thresholds)`, both repositories; S56 `NewVersionService`, `NewVersionRepository`, `VersionSpecDiffer` = S52 `Diff`; S57 `NewN8nTarget`, S58 `NewAgentSDKTarget`, S34 `NewTypeScriptTarget`; S60 deps/settings, `NewProposalRepository`, `NewProjectEvidenceRepository(OpenLocalFileStore)`; S50 `RenderReportFile`; five command constructors. Handed rows exist: S54 T27–T28, S55 T21, S56 T34, S57 T18, S58 T37–T38, S60 T38–T39, S47 T20, S48 T22, S21 T24, S40 T29, S41 T17, S18 T25; every command they need (verify, compile, simulate, deploy, monitor, history, rollback, recipes promote, status) is registered by wave 8. §5 = Owns + D19 (`cli_test.go`).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §4.1 addWaveSevenServices | `absoluteProjectDirectory(...)` helper is gone (S28 D11). | Use `application.AbsoluteProjectDirectory`; no error to handle. |
| F02 | major | D07, E04, T02 | Assumed S53 fails start-up on a bad deploy setting; S53 now uses a stand-in `DeployService` (S53 D05), so T02's "or S53's deploy-settings error" branch made the test unable to fail. | D07 and E04 reworded; T02 now requires no error and a non-nil `MonitorService`. |
| F03 | — | CROSS-SPEC S54 | S54 takes L1 for llm/agent nodes from evals and branch nodes from L2 edges. | Checked: `LLMEvalService`, `TrajectoryEvalService`, `EdgeTestService` are all passed; nothing else is needed. |
| F04 | — | CROSS-SPEC S62 | S62 no longer calls `BlockPhase`. | Not used in S61 (S62 is wired by S68); nothing to change. |
| F08 | major | R14, D13, §4.1, E13–E14, T07, T22, §8 | Human decision D26 (Q05): S54 now has an `AgentEvalRunner` port and S58 exports `NewAgentSDKEvalRunner(AgentSDKEvalRunnerDependencies) (*AgentSDKEvalRunner, error)`; S61 did not build or pass it. | New `newAgentEvalRunner` helper: S58's eight dependencies from existing App fields (`NodeRunner`, `SpecService.SpecHash`, `eventRepository`, `ProjectFileStore`, abs `FORGE_DIR`/sandbox/agent-eval, abs project/tests/fixtures, `SidecarConfig.Home`/typescript/node_modules per S58 Q09 + S17 D15); passed as `VerifyDependencies.AgentEvalRunner`; bad sidecar setting → nil runner (S54's fail-closed nil path); constructor error → `ErrBuildingApplication` part `agent eval runner`; compile check `var _ services.AgentEvalRunner = (*services.AgentSDKEvalRunner)(nil)`. T07 now states no eval cases (the runner runs nothing); new T22. |
| F05 | minor | §4.1 const | `defaultMonitorRunTimeout = 30m` copies S51's default. | Left; a named S51 constant would be better if S51 exports one. |
| F06 | minor | Q02 | Nobody records the first version after deploy (S56 §8). | Left open as REVIEW FLAG: cross-spec: S63 or S69 must call `RecordVersion` + `Promote` after the first deploy. |
| F07 | minor | T14 | S55 auth monitor needs the `unauthorized` error code; the test plants run files itself, so it is not blocked by the S27/S34 flag. | Left; noted. |

check_spec.sh: ok

VERDICT: pass
