# S45 review (fresh context, wiring)

Checked against owners' §4: S37 NewGapService(GapDependencies{6}, GapSettings, logger, clock), newGapsCommand (adds decide);
S38 NewDesignService(DesignServiceDependencies{18 fields incl. SpecReviewService, DesignScoringService, LintRules, RandomSource}), NewVariantRepository, newDesignCommand (adds pick), newDiffCommand;
S39 NewTestGenerationService(fs.FS, logger) (…, error), assets.NodeTestTemplateFiles; S42 NewNodeTestFileRunner(nodeRunner, projectFileStore, settings) *NodeTestFileRunner, DefaultNodeTestFileRunnerSettings,
NewL1RunnerService(spec, *NodeTestFileRunner, settings, logger), DefaultL1RunnerSettings; S43 NewEdgeTestService(spec, EdgeTestFileRunner, store, settings, logger) (the S42 runner has CheckVersion + RunTestFile);
S40 NewEvalSetGenerator, NewLLMEvalService(10 args), NewEvalRepository(project, forge), LLMEvalSettings; S41 NewTrajectoryEvalService(5 args), NewNoTrajectorySource;
S44 NewSimulationService(deps{5}, settings{ProjectDirectory, StateDirectory, HarnessTimeout, RandomSource, NodeCommand}, logger, clock), NewSimulationRepository(forge, project) (embeds the exported SimulationOutputReader), newSimulateCommand;
S07 DefaultBuilderModel / CoreConfig.BuilderModel. All match. Handed rows exist: S37 T35–T36, S38 T47–T49, S32 T12, S42 T26, S43 T23, S44 T34 (run here); S44 T32–T33, S27 T50, S35 T39–T40 → S53; S40 T29, S41 T17 → S61 (need build/verify, D08).
§5 edits only Owns + D19 (cli_test.go); Makefile untouched (S28 R06).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F1 | major | §7, §4.3 | CROSS-SPEC: S32 T12 (TestDesignReviewsEachVariantWithTheScriptedJudge) was only folded into T07, and the judge script returned `findings: []`, so "each review.json has the scripted findings" was vacuous. | Fixed: judge entry returns one minor finding (S38 R20: findings never block a pick); new T14 with S32's test name checks every `review.json` decodes with tag, reviewer, spec path and the scripted `F1` finding; §5 row 4 lists T14. |
| F2 | major | §4.1 | CROSS-SPEC: S33's scoring service must reach S38's DesignService. | Already met: `DesignScoringService: application.DesignScoringService` (and `SpecReviewService`) in `DesignServiceDependencies`; T07 (score.json among 15 files) and T14 prove the path. Recorded, no change. |
| F3 | major | §4.1, §2 R04, §3 D04 | Called S36's `absoluteProjectDirectory` helper, which no longer exists (S36 now reads S28's `App.AbsoluteProjectDirectory`). | Fixed: uses `application.AbsoluteProjectDirectory`; R04/D04 updated; `absoluteForgeDirectory` kept for `FORGE_DIR`. |
| F4 | minor | §8 | For S53: no pointer to the S44 exported reader that S48/S49 now need. | Fixed: §8 "For S53" names `builtRepositories.simulationRepository` (embeds `SimulationOutputReader`) and `AbsoluteProjectDirectory`. |
| F5 | minor | §8 | S27 T50 listed twice. | Fixed: duplicate line removed. |
| F6 | minor | §7 | No T10 (numbering gap); T14 placed before T13. | Left: ids are unique. |

- cross-spec: S53, S61, S68, S71 must replace `absoluteProjectDirectory(application.Config)` with `application.AbsoluteProjectDirectory` (S28 D11).
VERDICT: pass
