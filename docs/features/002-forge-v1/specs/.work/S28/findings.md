# S28 findings
- S22 §4.8: NewCostService(assets.ModelPricesJSON, clock) (CostService, error) — error stops start-up (exit 1); NewCostBudgetRule(projector MonthlyCostProjector) (CostService satisfies: ProjectMonthlyCost).
- S23 §4.10: NewExternalWriteRule(), NewAutonomyGateRule(), NewLiteralSecretsRule(finder LiteralSecretFinder{FindLiteralSecrets}), NewRateLimitClaimRule(), NewTraceabilityRule(), NewDataEgressRule(); fixtures testutil.NewXPostingIntent() (budget 15), NewXPostingClaims(); T21.
- S24 §4: NewUsePolicyService(coreAdapter, eventSink, UsePolicySettings{RulesJSON: assets.UsePolicyRulesJSON, VerdictSchemaJSON: assets.UsePolicyVerdictSchemaJSON, HelperModel}, logger, currentTime); expose App.UsePolicyService; e2e → S36.
- S25 §4: LoadIntentSlotCatalog(assets.IntentSlotsYAML) (catalog, error) — return error from app construction (Q07); NewSlotEngine(catalog); App.SlotEngine; T29 wave_03.
- S07 §4: config.DefaultHelperModel = "claude-haiku-5-5"; CoreConfig.HelperModel.
- S04 §4: IntentBudget.LLMUSDPerMonth (yaml llm_usd_per_month); IntentRepository.SaveIntent. S06: ResearchRepository.AppendClaims.
- S12: text `Lint spec.yaml: PASS · 0 errors · 1 warning · 2 rules` → count becomes 9.
- S02 §4.9: run_or_not_run.sh runs the command inside <suite-directory>; Makefile test-runtime line at S02 §4 (:243-244).
- S21 (→S61), S26 T43 (→S36), S27 T50 (→S45): nothing here.
