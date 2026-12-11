# S06 amendment for D91 (feature-spec stages 2–3, after the RFC gate)

D91 (human, RFC gate): `forge update` candidate builds get the live project's FORGE.md in builder-side prompts, read
only; the candidate never adds index points to the live FORGE.md. Closes S06 OQ5.

## Findings (path:line, today's code)
- Candidate App = second `newApplication` over workspace folders: `internal/app/app.go:1332-1358`
  (`candidateConfig.ProjectDirectory` = `<FORGE_DIR>/<workspace.ProjectDirectory>`, `:1339`; candidate project store
  `:1341`; `newApplication(..., &factory.sharedAdapters, currentTime)` `:1342-1343`).
- `CandidateServices` exposes PhaseService, SpecService, BuildService, VerifyService, SimulationService, two
  repositories and LockRepository, not ProfileService: `app.go:1347-1356`.
- `agentAdapters` already carries live parts into a candidate (LoginService, CredentialsDirectory): `app.go:176-186`;
  `useLiveLogin` is the precedent shape (candidate copies the live value and returns early): `app.go:375-390`.
- The factory's shared adapters are filled in `addUpdateService`: `app.go:1285-1293`.
- `newApplication` order: addProjectServices `:195`, useLiveLogin `:196`, addContractServices `:200`,
  addEventLogService `:201` (reads PhaseService), addAgentServices `:202` (builds ProfileService): `app.go:189-236`.
- Candidate builder-side runs read the candidate App's ProfileService: BuildService `app.go:831-840` (`:834`), fix
  loop `app.go:1158-1170` (`:1163`). The update flow calls them at `update_service.go:911`, `:1099`, `:1561`.
- Candidate phases complete on the candidate PhaseService: build (`build_service.go:155`, `:171`) and simulate
  (`update_service.go:1272-1280`). The update flow never completes a phase on the live PhaseService (only
  `AppendAudit`, `update_service.go:722`).
- Update's own architect call uses the live ProfileService (`update_service.go:815-819`), already decorated by S06.
- Copy lists hold no FORGE.md (`update_workspace_repository.go:27-37`); 05-architecture Boundaries keeps it so.
- Package-internal candidate tests exist: `internal/app/app_login_test.go:28-46` (candidate via `newApplication`
  with `agentAdapters`) and `:48-66` (factory's `sharedAdapters` via a type assertion).
- Live FORGE.md reads go through S02's link check because the live project store is a `LocalFileStore`
  (`app.go:162-167`; S02 R04.11–R04.12, D28, D41, D44).

## Design (smallest change, all in app.go)
1. `agentAdapters` gains `ForgeIndexService shared.ForgeIndexService` (the live one).
2. `addUpdateService` fills it with `application.ForgeIndexService`.
3. New `useLiveForgeIndex(application, sharedAdapters)` in the shape of `useLiveLogin`, called in `newApplication`
   right after `useLiveLogin`, before `addEventLogService` and `addAgentServices`:
   - candidate with a shared ForgeIndexService → `application.ForgeIndexService = shared one`; PhaseService left
     unwrapped; return.
   - candidate without one (nil) → keep its own; PhaseService left unwrapped; return.
   - live App → wrap PhaseService with `NewForgeIndexingPhaseService`.
4. `addProjectServices` no longer wraps PhaseService (the wrap moves to step 3; D80's reason still holds because
   step 3 runs before addEventLogService). `addAgentServices` wrap is unchanged and now reads the live service in a
   candidate.
Rejected: wrapping the candidate PhaseService with its own (candidate-folder) ForgeIndexService — no live write,
but a planted or builder-written candidate FORGE.md would grow, and the reader must follow which service a decorator
holds; unwrapped is plainer. Accepted cost (review F07): a candidate App still holds two index services (its S04
ProjectService keeps the candidate-folder one; App.ForgeIndexService is the live one, read only). Guarded by the
App.ForgeIndexService doc comment and by T10, which fails if either service wraps the candidate PhaseService.
After review: the single function was split into useLiveForgeIndex and wrapPhaseServiceToGrowForgeIndex (F11).

## Cases
- C1 candidate builder prompt holds the live FORGE.md (goal line) inside the block (R08.3).
- C2 factory hands the live ForgeIndexService (R08.4).
- C3 candidate CompletePhase (intake, through `OpenWorkspace`): nil, live FORGE.md byte-identical, no candidate
  FORGE.md; contrast: the live App's CompletePhase still grows the live file (R12.3).
- C4 live FORGE.md linked to a sentinel: candidate builder prompt and log hold no sentinel, no block, link kept (R12.4).
- C5 shared adapters without a ForgeIndexService: candidate builds, prompt has no block, PhaseService unwrapped (E07).
- C6 FORGE.md planted in the candidate project folder: ignored by the candidate prompt, never grown (E08).
- C7 live FORGE.md absent: candidate prompt carries no block, nothing written anywhere (E09).
- C8 judge/verifier in the candidate: no block (D22 unchanged).

## Open question (no source)
- After `forge update` installs a candidate, the live FORGE.md gets no index points for what the candidate built,
  because no live phase completes. Default: accept; the live file grows on the next live phase. Human may revisit.
