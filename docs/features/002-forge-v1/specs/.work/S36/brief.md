# S36 brief (wire-wave-4)
Row: S36 | wire-wave-4 | REQ-X03 | S28–S35 | wave 5 | light | Owns: int/app/app.go, int/cli/root_command.go, tests/e2e/wave_04_e2e_test.go, feature README, features index (+ D19: execute.go, cli_test.go, config.go, Makefile, glossary).
Wires: S29 (intake + intent sign), S30 (ResearchFacetService, no cmd), S31 (QuoteVerifierService, no cmd), S32 (SpecReviewService), S33 (DesignScoringService), S34 (compile), S35 (TS only; seam check).
e2e handed here: S29 T46–T48; S19 T31–T32; S24 T28–T29; S25 T30; S26 T43; S34 T43–T44. S31 T34–T35 need `forge research` → S69. S32 T12 needs `forge design` (S38) → S45.
REVIEW FLAG: S35 "S36 must confirm S34's generated workflow matches the S35 seam".
Previous wave names (from §8 of S03–S27): phaseService, intentRepository/intentService, specService, researchRepository, eventLogService, coreAdapter (ClosableCoreAdapter), judgeAdapter, processRunner, profileService, toolGateService, recipeService, usePolicyService, slotEngine, coreConfig.
