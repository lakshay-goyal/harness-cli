# S36 review (fresh context, wiring)

Checked against owners' §4: S29 NewIntakeService(IntakeDependencies{9 fields}, IntakeSettings{WorkingDirectory, CallTimeout}, logger, clock), newIntakeCommand, newIntentSignCommand;
S30 NewResearchFacetService(deps{7 fields}, settings, logger, clock), NewFacetProgressRepository; S31 NewQuoteVerifierService(research, pageCache, fetcher, extractor, judge, settings, logger, clock),
NewPageCacheRepository, NewWebFetcher(DefaultWebFetcherSettings(version)), NewTextExtractor(sidecar.Client nil-ok); S32 NewSpecReviewService(spec, profile, judge, logger, clock);
S33 NewDesignScoringService(DefaultDesignWeights()) (…, error); S34 LoadNodeConfig, NodeConfig.Command, NewNodeRunner(cmd, ProcessRunner, clock), NewTypeScriptTarget(templates, runtime, SpecHash) (…, error),
NewCompileService(8 args) (…, error), NodeCheckTimeout, NodeCommandEnvName, newCompileCommand; CheckVersion's ErrNodeVersionUnreadable does not change T13 (missing program = start error → exit 9). All match.
Handed rows exist: S29 T46–T48, S19 T31–T32, S24 T28–T29, S25 T30, S26 T43, S34 T43–T44, S07 T33 (2nd), S17 T37 (2nd); every one needs only intake/sign/compile/status/version, registered here.
Handed on correctly: S30 T25–T26/S31 T34–T35 → S69, S32 T12 + S35/S27 T50 → S45, S18 T25 (2nd) → S61. §5 edits only Owns + D19 (cli_test.go).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F1 | major | §8 | CROSS-SPEC: stale line "extending `make test-runtime` … S45"; S28 D07 already widened it, and S34 project tests are `*.test.ts.tmpl` run by S34 T42. | Fixed: line removed. |
| F2 | major | §3 D02/D14, §4.1, §2 R03, §5 | Cross-spec consistency with S28 (after its WorkingDirectory fix): S28 now ends with `addSlotEngine`/`addUsePolicyService` (no `addIntakeServices`) and keeps `App.AbsoluteProjectDirectory`; S36 re-computed the same folder with its own `absoluteProjectDirectory` helper (two ways to do one thing). | Fixed: S36 uses `application.AbsoluteProjectDirectory`; helper and the `filepath.Abs` clause of R03 removed; references renamed to `addUsePolicyService`. |
| F3 | minor | §2, §3, §6 | Row order R15/R16 before R14, D14 before D13, E13 before E12. | Left: ids are unique; order is cosmetic. |
| F4 | minor | §9 Q03 | Depends on S29 passing `ErrPromptInputClosed` through. | Left: already in CROSS-SPEC for S29; T07 asserts the hint so a wrap shows up as a failure. |

- cross-spec: S53, S61, S68, S71 must replace `absoluteProjectDirectory(application.Config)` with `application.AbsoluteProjectDirectory` (S28 D11).
VERDICT: pass
