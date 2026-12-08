# S68 review (fresh context, RW pass)

Checked against owners' §4: S62 `FixConfig`/`LoadFixConfig`, `FixLoopDependencies` (12 fields), `FixLoopSettings`, `FixBudget`, `FixLoopService` (2 methods, stand-in matches), `NewBlockedReportRepository`, `newVerifyCommandWithFixLoop`; S63 `UpdateDependencies` (19 fields), `NewUpdateService(deps) (UpdateService, error)`, `CandidateServices` (8 fields), `CandidateServicesFactory.OpenWorkspace(workspace, currentTime)`, `UpdateWorkspace` folders, `NewUpdateWorkspaceRepository`, `NewShadowRunService`, `newUpdateCommand`; S64 `AdoptDependencies` (14 fields), `NewAdoptService`; S65 `ClaimRecheckDependencies` (8 fields), `ClaimRecheckSettings`, `NewClaimRecheckService`, `NewClaimCheckedDeployService`, `newClaimsCommand`; S66 `BenchScorecardDependencies`, `ScorecardTaskArtifacts` (7 repos), `NewBenchScorecardService`, `newBenchScoreCommand`; S67 runner deps/settings, `NewBenchRunRepository(projectFileStore)`, `newBenchCommand`; S59 `NewBenchTaskRepository`, `assets.BenchTaskFiles/BenchTaskDirectory`. Handed rows exist: S62 T35–T36, S63 T33, S64 T25, S65 T22–T23, S66 T21, S67 T31–T32, S59 T23; all commands they use are registered by wave 9. §5 = Owns + D19.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §4.1 addUpdateService, R11 | Used `services.NewUpdateWorkspaceStore` into `WorkspaceStore`; S63 §4 (D21) has `repositories.NewUpdateWorkspaceRepository(forge, project)` in field `WorkspaceRepository`. | Fixed in the table and R11. |
| F02 | major | R08, §4.2, D04, §4.1 | `OpenWorkspace(workspace)` lacked S63's `currentTime func() time.Time`, and the candidate App had no way to use it. | `OpenWorkspace(workspace, currentTime)`; `newApplication(..., shared, currentTime)`; new `App.CurrentTime` set first; every helper's `time.Now` clock in `app.go` becomes `application.CurrentTime` (D04); live App passes `time.Now`. T03 now checks the clock. |
| F03 | major | R04, §4.1 table | `ReportRepository` passed into `ClaimRecheckDependencies`, which S65 §4 no longer has. | Dropped. |
| F04 | major | R08, T03, E02 | Workspace folder `updates/current/candidate/forge/` does not match S63 (`updates/current/<name>/project/.forge`). | R08, T03, E02 use S63's layout. |
| F05 | major | §4.1, D11 | `absoluteProjectDirectory(...)` helper is gone (S28 D11). | `application.AbsoluteProjectDirectory`. |
| F06 | major | T13, T12 | Bench child `FORGE_DIR` is `<run-dir>/<task-id>/workspace/.forge` (S66 R04, S67 D02/D18), not `<run-dir>/<task>/forge`. | T13 and T12 fixed. |
| F07 | — | §4.3 | S63 added `--reinstall` and `--claims`. | Checked: the command owns them; `ReinstallLiveVersion` needs only `VersionRepository` + deploy service, already passed; flags listed in the §4.3 table. |
| F08 | minor | §4.1 openScorecardTaskArtifacts, Q04 | With the new layout the project store of the scorecard's simulation repository could be `filepath.Dir(forgeDirectory)` (`workspace/`). | Left: S66 reads only Forge-side files; Q04 default stays safe. |
| F09 | minor | Q02 | `forge update` installs through the unwrapped deploy service. | Left as REVIEW FLAG for the closeout. |

Cross-spec:
- cross-spec: S71 and S73 must pass `application.CurrentTime` (not `time.Now`) as every service clock in their new `app.go` helpers (D04 here) — applied in their reviews.
- cross-spec (minor): S66 T21 text still says "missing `forge/` folder"; must say `workspace/.forge/` (S66 R04).

check_spec.sh: ok

VERDICT: pass
