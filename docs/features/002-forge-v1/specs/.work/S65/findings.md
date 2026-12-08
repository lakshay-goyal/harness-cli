# S65 findings (code today + dependency contracts)
## Code today (commit d8d6c6d)
- internal/cli/init_command.go:16 command constructor; :22 `cobra.ExactArgs(1)`; :23 `RunE` — shape to copy (S02 changes it to take a service).
- internal/services/project_service.go:24 interface, :39 constructor with injected clock, :52 guard → work → save → log.
- internal/apperrors/project_errors.go:11 `NewErr…` constructor, :19 `ExitCode()`, :20 `ErrorCode()`; wrapping errors implement `Unwrap` (:53, :71).
- internal/apperrors/exit_codes.go:6-12 codes 0–4 today; S02 adds 5–10 (06-contracts §3).
- internal/testutil/testutil.go:14 `FixedTime` 2026-11-28 09:00 UTC; :17 `FixedClock`; :22 `DiscardLogger`; :31 `FailingFileStore`.
- internal/storage/memory_file_store.go:16 in-memory store for tests.
- internal/cli/execute.go:48 the one place errors are printed (`Error: %v`) and the exit code chosen.
## Dependency contracts (from written specs' §4)
- S06 (06-contracts §5): `Claim{ID, Facet, Claim, Level, Sources, Corroboration, Confidence, Status, AppliesTo, CheckedAt *time.Time, Stale bool}`, `ClaimSource{URL, Quote, Retrieved, Published, Primary}`; `ResearchRepository.FindClaims()` (missing file → empty), `ReplaceClaims([]Claim)`; consts `ClaimFacetPlatform`, `ClaimStatusVerified`…; errors `ErrLoadingResearch`, `ErrSavingResearch` (exit 1); fixtures `testutil.NewTestClaim(id, facet, level)`.
- S31 §4.2: `QuoteVerifierService.CheckClaim(ctx, claim) (ClaimCheck, error)` does not save; `ClaimCheck.Claim` has Status/Confidence/Corroboration/Stale/CheckedAt updated. §4.10 `ClaimRecencyApplies(claim)` (facet platform or pricing words), `IsClaimStale(dates, now)`; `recencyMonths = 12` (unexported); verified = load-bearing with 2 domains or 1 primary https, non-load-bearing with ≥ 1 supported source (§4.9).
- S30 §4.3/§4.5/§4.6: researcher request built from `ProfileService.GetProfile(ProfileResearcher)` (model, system prompt, MaxTurns, allowed tools minus Write/Edit/NotebookEdit), `OutputSchemaJSON = assets.FacetClaimsSchemaJSON` (`{facet, claims[]}`), run id `run-<UTC yyyymmddThhmmss>-<6 hex>` via crypto/rand; output rules table §4.5 (decoder is unexported, so S65 repeats the rules for one claim); prompt marks intent and pages as data.
- S07 (06-contracts §5): `CoreAdapter.Run(ctx, AgentRunRequest, EventSink) (AgentRunResult, error)`; `StopReason completed|max_turns|budget|aborted|error`; `ErrCoreUpstream` exit 9; cost added by the event log (S30 note, REFINEMENTS).
- S08: `ProfileService.GetProfile(name)` (3/2/1), `GetSystemPrompt(profile)` (1); `ProfileResearcher = "researcher"`.
- S05: `SpecService.GetSpec(path)` → `ErrSpecNotFound` exit 3 when missing; default path `spec.yaml`; `SpecNode.RateLimit` is `research://claims/C<n>` (W26).
- S52 §4: `SpecDiffService{Diff, Impact, PlanReverify, NextVersion}`, `NewSpecDiffService()`; `SpecDiff.ChangedClaims []string` set by caller; Impact marks every node whose rate_limit cites a changed claim (R07); PlanReverify adds `re_research_claims`, `ClaimsToRecheck` (R13); stale claim = minor, re-accept `if_limit_tightened` (D09).
- S03: `PhaseService.CurrentState()` (ErrProjectNotFound 3), `AppendAudit(models.AuditEntry{At, Kind, Subject, Detail, By})`; audit.jsonl readers include S63 (06-contracts §2).
- S51 §4: `DeployService{Deploy(ctx, target) (*models.Deployment, error); Undeploy; StartRun; DecideRun}`.
- S23 R12/D11: L0-06 fails a rate_limit bound to a claim "marked stale; re-check it"; platform claims also fail when newest source date (published, else retrieved) > 12 months.
