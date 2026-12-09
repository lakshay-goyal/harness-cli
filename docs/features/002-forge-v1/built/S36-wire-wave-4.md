# S36 wire-wave-4: what was built

Wave 4 is wired into the App and the root command. Three commands are now reachable: `forge intake`, `forge intent sign`, `forge compile`.

## Files
- `internal/app/app.go` (wiring): eight new `App` fields (`IntakeService`, `ResearchFacetService`, `QuoteVerifierService`,
  `SpecReviewService`, `DesignScoringService`, `CompileService`, `NodeConfig`, `NodeRunner`); two new repositories
  (`facetProgressRepository`, `pageCacheRepository`); steps `addWaveFourServices`, `addIntakeInterviewer`,
  `addResearchHelpers`, `addDesignHelpers`, `addCompileService`, `openLocalFileStore`.
- `internal/cli/root_command.go` (command wiring): `intentCommand` variable with `sign` child; `intake` and `compile` registered.
- `internal/services/use_policy_service.go` (outside Owns, smallest change): a wrong setting such as `FORGE_CORE=nope` keeps its
  `ErrInvalidInput` (exit 2) instead of being wrapped as a classifier failure (exit 9). Needed for R15/T16.
- `docs/features/002-forge-v1/README.md`, `docs/features/README.md`: wave 4 commands listed.

## Rules
- Any wave-4 constructor or `LoadNodeConfig` error stops start-up with `ErrBuildingApplication` naming the part (exit 1).
- Bad `FORGE_CORE` never stops the App; the first agent call fails with exit 2 naming `FORGE_CORE`.
- The quote verifier uses the Go text extractor (nil sidecar client) until `forge research` (S69).

## Data on disk
`.forge/intent.yaml` (intake, sign), `src/` of the compiled project (compile).

## Try it
`make test-e2e` runs T05-T17 (T14 needs Node >= 22.18, otherwise it skips: NOT RUN).
