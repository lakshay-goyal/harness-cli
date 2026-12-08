# S53 review (fresh context, RW pass)

Checked: every constructor in §4.1 against the owner's §4 (S46 NewBuildService/BuildDependencies/BuildSettings, S47, S48, S49, S50, S51 deploy types and seven command constructors, S52, S21 NewReportRepository, the seven repositories); handed-over e2e rows exist in S46 T26–T28, S49 T36–T37, S50 T27–T28, S51 T48–T49, S44 T32–T33, S27 T50, S35 T39–T40; §5 files are Owns + D24 + D19 (`cli_test.go`).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | R05, D05, §4.1, E03, T05, Q02 | Bad `FORGE_DEPLOYER` failed start-up with exit 1, so `forge version` broke (CROSS-SPEC; contradicts S20 D03 stand-in pattern). | Stand-in `unavailableDeployService{reason}` in `app.go` (whole service, because `DeploySettings` needs resolved timeout/executable, so a stand-in deployer alone would let `runs start` run with zero values); approvals/runs/logs stay real; `deploySettingsPart` removed; T05 renamed and rewritten; E03, Q02 updated. |
| F02 | major | §4.1 addVerificationHelpers, addAcceptanceAndReport | `NewHolisticJudgeService` and `NewAcceptanceService` gained a third arg `simulationOutputReader` (S48 §4, S49 §4). | Pass `builtRepositories.simulationRepository` (S45 §4.1) in third position. |
| F03 | major | §4.1 newDeployer | `NewCrontabDeployer` takes `backupPath string` (S51 §4), not a FileStore. | Pass `filepath.Join(forgeDirectory, "deploy", "crontab.backup")`; `newDeployer` gains `forgeDirectory`. |
| F04 | major | §4.1 addWaveSixServices | `absoluteProjectDirectory(...)` helper is gone (S28 D11). | Use `application.AbsoluteProjectDirectory`; no error to handle. |
| F05 | major | §4.2 table | `ErrRunSecretMissing` (exit 9, S51 R39) not listed. | Added to the deploy/run row with the stand-in exit 2. |
| F06 | major | §4.1 note | `config.DeployerFake` / `config.DeployerLaunchd` do not exist in S51 §4 (`DeployConfig.Deployer` is a plain string). | cross-spec: S51 must export `DeployerCrontab`, `DeployerLaunchd`, `DeployerFake` constants in `internal/config/deploy_config.go` (and use them in `ResolveDeployerName`). S53 text now names that dependency. |
| F07 | minor | T14 | Merges S50 T27 and T28 (`TestReportWithoutAnyReportExitsNotFound`) into one test name. | Left: both behaviours are asserted in T14; the builder may split it. |
| F08 | minor | §8 | REVIEW FLAG S39 `"inputs": null` and the three S35-file readers stay review items. | Left in §8 (not wiring); S45 now names `simulationRepository` as the shared reader. |

check_spec.sh: ok

VERDICT: pass
