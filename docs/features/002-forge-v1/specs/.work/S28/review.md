# S28 review (fresh context, wiring)

Checked against owners' §4: S22 NewCostService(pricingJSON, clock) (CostService, error), assets.ModelPricesJSON, NewCostBudgetRule(MonthlyCostProjector);
S23 NewExternalWriteRule/NewAutonomyGateRule/NewLiteralSecretsRule(LiteralSecretFinder)/NewRateLimitClaimRule/NewTraceabilityRule/NewDataEgressRule,
testutil.NewXPostingIntent/NewXPostingClaims; S25 LoadIntentSlotCatalog([]byte) (models.IntentSlotCatalog, error), NewSlotEngine(catalog), assets.IntentSlotsYAML;
S24 NewUsePolicyService(core, eventSink, settings, logger, clock), UsePolicySettings{RulesJSON, VerdictSchemaJSON, HelperModel, WorkingDirectory}, assets.UsePolicy*;
S07 CoreConfig.HelperModel, config.DefaultHelperModel; S04 IntentBudget.LLMUSDPerMonth; EventLogService embeds adapters.EventSink. All match.
Handed rows exist: S22 T19, S23 T21, S25 T29 (wave 3 reachable: lint, version). Handed-on rows match their sources (S21 T24 → wave 7, S24 T28/T29 + S25 T30 + S26 T43 → S36, S27 T50 → S45).
§5 edits only app.go, cli_test.go (D19), Makefile (D19), wave_03 e2e, README, built note.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F1 | major | §2 R04, §4.1 | CROSS-SPEC: `UsePolicySettings.WorkingDirectory` (now required, absolute; S17 R04 rejects relative) was never set, so every classifier run through the sidecar core would fail with `ErrInvalidInput working_directory`. | Fixed: R04 + D11; `addUsePolicyService` sets `WorkingDirectory: filepath.Abs(Config.ProjectDirectory)` (failure → `ErrBuildingApplication` naming `FORGE_PROJECT_DIR`), kept on new `App.AbsoluteProjectDirectory`; E11, E12; T01 checks it is absolute. |
| F2 | minor | §4.1 | `addIntakeServices` did two jobs (slot engine and classifier). | Fixed while editing: split into `addSlotEngine` and `addUsePolicyService`. |
| F3 | minor | §8 | REVIEW FLAG "S22 errors in services" is stale (S22 D15 moved them to `apperrors/cost_errors.go`). | Fixed: text updated. |
| F4 | minor | §7 T01 | The WorkingDirectory value reaches S24 only through one wiring line; no test asserts the settings directly (they are not exposed). | Left: T01 checks the App field that the same line passes; S24 T10 proves the service forwards it. |

Note for later wire specs (not required): reuse `App.AbsoluteProjectDirectory` for any other agent run's `WorkingDirectory`.

- cross-spec: S36 (applied here by the same reviewer), S45 (applied), S53, S61, S68, S71 must use `application.AbsoluteProjectDirectory` instead of an own `filepath.Abs` helper; `addIntakeServices` is now `addSlotEngine` + `addUsePolicyService`.
VERDICT: pass
