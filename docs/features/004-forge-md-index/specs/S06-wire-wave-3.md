# S06 · wire-wave-3: wrap PhaseService and ProfileService, prove it end to end

- **Feature:** 004-forge-md-index · **Tier:** light · **Wave:** 4 · **Depends on:** S04, S05 (and S02 for T07)
- **Requirements covered:** R01, R02, R04, R05, R08, R12 (R02 arrives as the S04 T22 hand-over, see section 1)
- **Amended after the RFC gate:** D91 (update candidates read the live FORGE.md, never grow it); adds R08.3–R08.5, R12.3–R12.5, D94–D99, E07–E11, T08–T12, OQ7, OQ8
- **Implementation style:** beginner-first. Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action, checks in their own homes, no per-step file splits. That rule wins over the file split in section 5.

## 1. Problem
S04 builds `App.ForgeIndexService` and S05 builds two decorators, but nothing puts the decorators around the real
services yet. Until `app.go` wraps them, a completed phase never grows FORGE.md (`internal/app/app.go:371`
builds `PhaseService` unwrapped) and no builder prompt carries it (`app.go:410` builds `ProfileService` unwrapped).
This spec wires both decorators at construction, so every later consumer gets the wrapped service, and adds the
e2e file that proves the wiring through the production constructor `app.NewApp`. It also collects the e2e rows the
earlier specs handed over: S02 T31, S04 T21 and T22 (R02 is covered only through T22), and S05 T20 and T21.

`forge update` builds a second, candidate App over workspace folders (`app.go:1332-1358`) whose project folder has no
FORGE.md (`update_workspace_repository.go:27-37`), so its builder runs (`app.go:834`, `:1163`) would see none. D91
(human, RFC gate) says they get the live project's FORGE.md, read only. The candidate's PhaseService completes build and
simulate phases (`build_service.go:155`, `update_service.go:1272-1280`); it must never add points to the live file.
This spec hands the candidate the live App's `ForgeIndexService` for prompts and leaves its PhaseService unwrapped.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `forge init` runs in a folder outside any repository and git is on PATH THE SYSTEM SHALL leave a `.git` folder there and print line 2 `Git: initialized a new repository in <dir>`. |
| R02 | WHEN `forge init` runs in a folder already inside a repository THE SYSTEM SHALL leave `.git/HEAD` unchanged and print line 2 `Git: already inside a repository, left alone`. |
| R04 | WHEN `forge init` runs THE SYSTEM SHALL write FORGE.md at the project root and SHALL NOT write a FORGE.md inside `.forge/`. |
| R05 | WHEN `forge init` runs with `--goal "post to X"` THE SYSTEM SHALL put the goal text in FORGE.md. |
| R08.1 | WHEN the wired App's ProfileService returns the system prompt of the builder profile THE SYSTEM SHALL contain the `<project_index file="FORGE.md">` block. |
| R08.2 | WHEN the wired App's ProfileService returns the system prompt of the judge or verifier profile THE SYSTEM SHALL contain no `<project_index` text. |
| R12.1 | WHEN the wired App's PhaseService completes intake THE SYSTEM SHALL list `.forge/intent.yaml` once in FORGE.md. |
| R12.2 | IF FORGE.md is a symbolic link to a file holding a secret THEN THE SYSTEM SHALL neither inline the secret into the builder prompt nor rewrite the link, and CompletePhase(intake) SHALL still return nil (S02 T31, D28). |
| R08.3 | WHEN a candidate App built with shared adapters that carry the live `ForgeIndexService` (as the update factory's do, R08.4) returns the system prompt of a builder-side profile THE SYSTEM SHALL inline the live project's FORGE.md text inside the `<project_index file="FORGE.md">` block and SHALL NOT read a FORGE.md in the candidate project folder (D91, D94). |
| R08.4 | WHEN the live App builds the update factory THE SYSTEM SHALL put the live App's `ForgeIndexService` into the factory's shared adapters. |
| R08.5 | IF a candidate App is built with shared adapters that carry no `ForgeIndexService` THEN THE SYSTEM SHALL build it without error, keep its own (candidate-folder) ForgeIndexService and leave its PhaseService unwrapped (D96). |
| R12.3 | WHEN a candidate App's PhaseService completes a phase THE SYSTEM SHALL return the inner result, leave the live FORGE.md byte-identical and leave any FORGE.md in the candidate project folder byte-identical, creating none (D91, D94). |
| R12.5 | WHILE an update candidate exists THE SYSTEM SHALL keep wrapping the live App's PhaseService, so a live CompletePhase still grows the live FORGE.md (R12.1, D98). |
| R12.4 | IF the live FORGE.md is a symbolic link THEN THE SYSTEM SHALL return a candidate builder-side prompt that contains neither the link target's text nor `<project_index`, log exactly one warn line `profileDecoratorReadFailedLog`, and leave the link a link with unchanged target bytes (D28 on the candidate path, through the live `LocalFileStore`). |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D80 | Both decorators wrap the service while `newApplication` builds it, not after it returns (the PhaseService wrap sits in `useLiveForgeIndex`, D94; the ProfileService wrap on its construction line `:410`), because `addEventLogService` (`app.go:400`) and `NewToolGateService` (`app.go:411`) read the services during construction | `internal/app/app.go:194-201`, `:400`, `:411` |
| D81 | The wrapped services use `application.ForgeIndexService` built by S04 in `addProjectServices`; no second ForgeIndexService is built | D63, S04 section 4 |
| D82 | The e2e file is one new file `tests/e2e/forge_md_e2e_test.go` with `//go:build e2e`, package `e2e`. This departs from testing.md's `wave_<NN>_e2e_test.go` naming on purpose: the file holds the whole feature's e2e rows, as 08-workflow.md S06 and 05-architecture.md (tests row) name it | 08-workflow.md S06 row, 05-architecture.md tests row |
| D83 | "Recorded system prompt" means the value `ProfileService.GetSystemPrompt` returns for a builder-side profile, which is what the builder call site passes on as `SystemPrompt` (`internal/services/build/build_service.go:192`). The scripted core neither records nor matches the system prompt (`internal/adapters/scriptedadapters/scripted_core_adapter.go:107-115`). Open question OQ1 | default |
| D84 | R12.1 is proved by a direct `CompletePhase(intake)` through the wired PhaseService, after StartPhase and an approved intent gate, the same calls `waveFivePassIntake` makes (`tests/e2e/wave_05_e2e_test.go:115-130`); no interviewer run. Open question OQ2 | default |
| D85 | Rows T04 to T07 build the App with `app.NewApp(config.Load())` after `t.Setenv` of `FORGE_DIR=<project>/.forge`, `FORGE_PROJECT_DIR=<project>`, `FORGE_CORE=scripted`, `FORGE_CORE_SCRIPT` and `FORGE_JUDGE=scripted`; rows T01 to T03 run only the binary. `NewApp` is the production constructor, so the production stores and the link-checking repository are used (`app.go:163-167`). Core and judge settings are read inside `NewApp` (`app.go:512-534`); a bad setting becomes a stand-in adapter, not an error | `tests/e2e/wave_05_e2e_test.go:407-411`, `app.go:499-509` |
| D86 | Every new e2e test calls `requireGit(t)` first and skips with `t.Skip("NOT RUN (git missing)")`, the shape `requireNode` uses (`tests/e2e/wave_02_e2e_test.go:66`). Kept on every row, although T03 to T07 would pass without git, because these e2e tests need git and must never pass silently | D65 (S04), `.claude/rules/testing.md` |
| D87 | `GIT_CEILING_DIRECTORIES` is set to the parent of each temp project folder, so no test sees a parent repository (S04 E23) | S04 E23 |
| D88 | Secret fixtures use the sentinel text `S06-SENTINEL-NOT-A-KEY`, not a key-shaped string | `.claude/rules/simple-code.md` "Production-ready means" (no secrets in fixtures) |
| D89 | `forge new` cancel-path alignment (S04 E06c) stays out of S06 | S04 E06c |
| D91 | Update candidate builds get the live FORGE.md in builder-side prompts, read only; the candidate never adds index points to the live FORGE.md. Closes OQ5 | human, RFC gate |
| D94 | `agentAdapters` gains `ForgeIndexService` (the live one, filled in `addUpdateService`). Two new functions, in the shape of `useLiveLogin` (`app.go:375-390`) and called right after it: `useLiveForgeIndex` gives a candidate App the live ForgeIndexService (nothing for the live App); `wrapPhaseServiceToGrowForgeIndex` wraps the live App's PhaseService and leaves a candidate's unwrapped. `addProjectServices` keeps S04's unwrapped PhaseService. `addAgentServices` wraps ProfileService with `application.ForgeIndexService` as before, so a candidate's prompts read the live file. All in `app.go`; `CandidateServices` and the monitor package do not change | D91; `app.go:176-202`, `:1285-1293`, `:1332-1358` |
| D95 | S06's Owns cell (08-workflow.md: `app.go` "wrap PhaseService and ProfileService" and the e2e file) is widened twice: (a) in `app.go`, the `agentAdapters.ForgeIndexService` field, the two functions of D94, their calls in `newApplication`, the field in `addUpdateService` and the `App.ForgeIndexService` doc comment; (b) one new test file, `internal/app/app_forge_index_test.go` (package `app`), because `CandidateServices` exposes no ProfileService (`app.go:1347-1356`) and package `e2e` cannot reach `newApplication` or `agentAdapters` (precedent `internal/app/app_login_test.go:28-66`). feature-workflow must update the S06 row before the build | D91; section 5 |
| D96 | A candidate built with shared adapters whose `ForgeIndexService` is nil keeps its own (candidate-folder) ForgeIndexService and is still built without error; its PhaseService stays unwrapped. Its prompts then read a FORGE.md in the candidate folder, if one exists. Only test callers hit this case (`app_login_test.go:33-34`); the update factory always fills the field (R08.4) | default |
| D98 | Replaces D80's place for the PhaseService wrap: it moves from the construction line in `addProjectServices` (`app.go:371`) to `wrapPhaseServiceToGrowForgeIndex`, called before `addEventLogService` (`app.go:200`), so D80's reason still holds. The live App's PhaseService is wrapped exactly once | D91, D94 |
| D99 | The live FORGE.md's forge-folder points (D20) are written for the live layout; a candidate workspace is always `<root>/project` plus `project/.forge` (`update_service.go:56-57`), so when FORGE_DIR is not `<project>/.forge` some points name paths missing in the candidate, or the live pre-update files. Accepted: the index only points, and the candidate builder gets its spec in the prompt. OQ8 | default |
| D97 | Work a candidate builds and `forge update` installs adds no index points to the live FORGE.md, because no live phase completes during an update (`update_service.go:722` only appends audit). OQ7 | default |

## 4. Contracts
The only place in this spec where signatures and formats are defined. Every signature is used exactly as S03, S04 and
S05 section 4 define it; nothing is repeated here.

```go
// internal/app/app.go: the ProfileService wrap in addAgentServices (construction line, D80)
// addProjectServices keeps S04's shape and builds PhaseService unwrapped; the PhaseService wrap is below (D98).
// addAgentServices:
//   application.ProfileService = shared.NewForgeIndexProfileService(
//       shared.NewProfileService(builtRepositories.profileRepository, application.Logger),
//       application.ForgeIndexService, application.Logger)
```

D91 amendment (D94, D98):
```go
// agentAdapters (changed: one new field)
//   ForgeIndexService shared.ForgeIndexService // the live project's, so candidate prompts read the live FORGE.md (D91)

// App.ForgeIndexService doc comment (changed): "In a candidate App this is the live project's service: read only.
// Never wrap a candidate's PhaseService with it." Nothing in a candidate calls AddIndexPointsForPhase or
// CreateForgeIndex on it: the candidate ProjectService keeps the candidate-folder service S04 built (D94).

// useLiveForgeIndex makes a candidate App's agents read the live project's FORGE.md (D91). It changes nothing for the
// live App or for shared adapters without a ForgeIndexService (D96).
func useLiveForgeIndex(application *App, sharedAdapters *agentAdapters)
//   if sharedAdapters == nil || sharedAdapters.ForgeIndexService == nil { return }
//   application.ForgeIndexService = sharedAdapters.ForgeIndexService

// wrapPhaseServiceToGrowForgeIndex makes the live App's completed phases grow FORGE.md. A candidate App
// (sharedAdapters given) keeps its PhaseService unwrapped, so it never adds index points to any FORGE.md (D91).
func wrapPhaseServiceToGrowForgeIndex(application *App, sharedAdapters *agentAdapters)
//   if sharedAdapters != nil { return }
//   application.PhaseService = shared.NewForgeIndexingPhaseService(application.PhaseService,
//       application.ForgeIndexService, application.Logger)

// newApplication order (changed: two calls added):
//   addProjectServices → useLiveLogin → useLiveForgeIndex → wrapPhaseServiceToGrowForgeIndex → addContractServices
//   → addEventLogService → addAgentServices …
// addUpdateService: sharedAdapters gains ForgeIndexService: application.ForgeIndexService
```

Test helper in `internal/app/app_forge_index_test.go` (unexported, package app):
```go
// buildLiveForgeIndexApplication builds the live App with newApplication over LocalFileStores in a temp folder
// (<tmp>/project and <tmp>/project/.forge), saves state.json with ToNewProjectState and writes FORGE.md with
// live.ForgeIndexService.CreateForgeIndex("demo", goal). No git is run.
func buildLiveForgeIndexApplication(t *testing.T, goal string, logger *slog.Logger) (live *App, projectDirectory string)

// buildCandidateApplication builds a candidate App with newApplication over
// <live forge>/updates/current/candidate/project and its .forge, using the factory's own sharedAdapters
// (live.CandidateServicesFactory.(candidateServicesFactory)), as OpenWorkspace does, after copying state.json in.
func buildCandidateApplication(t *testing.T, live *App, logger *slog.Logger) (candidate *App, candidateProjectDirectory string)
```

Test helpers in `tests/e2e/forge_md_e2e_test.go` (unexported, package e2e):
```go
// requireGit skips the calling test with a NOT RUN message when git is not on PATH (D86).
func requireGit(t *testing.T)

// forgeIndexProjectEnvironment is the environment for the real binary in projectDirectory: forgeEnvironment
// (wave_01_e2e_test.go:27) plus FORGE_PROJECT_DIR=<projectDirectory> and GIT_CEILING_DIRECTORIES=<parent> (D87).
func forgeIndexProjectEnvironment(projectDirectory string) []string

// runForgeInit runs `forge init demo --goal <goal>` through the real binary in projectDirectory and fails the test
// unless it exits 0. Every row starts here, before the App is built.
func runForgeInit(t *testing.T, projectDirectory string, goal string) (stdout string)

// wiredForgeIndexApplication builds the production App over projectDirectory. It writes a minimal valid core script
// (the shape wave_05 writes, empty entry lists) into projectDirectory, sets the variables of D85 with t.Setenv,
// loads the config (fails the test on error), and returns app.NewApp(config) (fails the test on error).
func wiredForgeIndexApplication(t *testing.T, projectDirectory string) *app.App
```

| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge init` | `<name>` | `--goal` | unchanged by this spec (S04 R10.1) | as S04 |

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/app/app.go | changed | wiring | wrap the ProfileService assignment in `addAgentServices` with `NewForgeIndexProfileService`; `agentAdapters.ForgeIndexService`; new `useLiveForgeIndex` (hands a candidate the live ForgeIndexService) and `wrapPhaseServiceToGrowForgeIndex` (wraps the live PhaseService with `NewForgeIndexingPhaseService`), both called in `newApplication`; `addUpdateService` fills the new field; `App.ForgeIndexService` doc comment (section 4, D94, D95, D98) | `useLiveLogin` (app.go:375-390), the existing construction lines |
| 2 | tests/e2e/forge_md_e2e_test.go | new | test | helpers in section 4 and rows T01–T07 | tests/e2e/wave_05_e2e_test.go (App use) and tests/e2e/wave_01_e2e_test.go (binary use) |
| 3 | internal/app/app_forge_index_test.go | new | test | helpers in section 4 and rows T08–T12 (outside the Owns cell, D95) | internal/app/app_login_test.go:28-66 |

No other file changes. `internal/cli/cli_test.go` is not touched here (S04 owns it). Row 3 widens the 08-workflow.md
S06 Owns cell (D95); feature-workflow must add it to the S06 row.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | git missing on PATH | every new test skips with the NOT RUN message (D86); nothing fails silently |
| E02 | FORGE.md is a symbolic link to `.forge/credentials.json` holding the sentinel | the builder prompt has no sentinel and no `<project_index`; after CompletePhase(intake) the link is still a link with the same target bytes (R12.2, S05 R09.4 and R12.8) |
| E03 | judge and verifier profiles | `GetSystemPrompt` returns the inner prompt unchanged; no block, FORGE.md not read (D22) |
| E04 | candidate App for an update workspace (`app.go:1332-1358`) | its ProfileService decorator reads the live FORGE.md through the live ForgeIndexService; its PhaseService is not wrapped, so a candidate build or simulate phase writes no FORGE.md anywhere (R08.3, R12.3, D91, D94) |
| E05 | CompletePhase(intake) on a project whose FORGE.md is absent | nil error, no FORGE.md created (S03 D19) |
| E06 | `GIT_CEILING_DIRECTORIES` and `FORGE_PROJECT_DIR` | both set per row, so the binary and git use the temp folder (D87, S04 E23) |
| E07 | shared adapters without a ForgeIndexService (test callers only) | the candidate builds without error, keeps its own index service (candidate folder), PhaseService unwrapped, so a planted candidate FORGE.md is never grown (D96) |
| E08 | a FORGE.md planted in the candidate project folder (for example written by a candidate builder) | ignored by candidate prompts (they read the live file) and never grown by a candidate phase |
| E09 | live FORGE.md absent | candidate builder prompt equals the inner prompt, no block; nothing is written to the live or the candidate folder (S03 R04.4, D19) |
| E10 | live FORGE.md is a symbolic link to a sentinel file | the live `LocalFileStore` refuses the read (D28, D41): candidate prompt and log hold no sentinel and no block; link and target bytes unchanged (R12.4) |
| E11 | judge or verifier profile in a candidate | no block, FORGE.md not read (D22, as E03) |

## 7. Test plan (TDD order)
| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | e2e | TestInitMakesTheProjectFolderAGitRepository | tests/e2e/forge_md_e2e_test.go | real binary in a temp folder: `.git` exists; line 2 is `Git: initialized a new repository in <dir>`. Handed from S04 T21 |
| T02 | R02 | e2e | TestInitLeavesAnExistingRepositoryAlone | tests/e2e/forge_md_e2e_test.go | `git init` run first; after `forge init` `.git/HEAD` bytes unchanged; line 2 is `Git: already inside a repository, left alone`. Handed from S04 T22 |
| T03 | R04, R05 | e2e | TestInitWritesForgeMdAtTheProjectRootWithTheGoal | tests/e2e/forge_md_e2e_test.go | real binary with `--goal "post to X"`: `<project>/FORGE.md` exists with 15 lines and contains `post to X`; no `.forge/FORGE.md` |
| T04 | R08.1 | e2e | TestBuilderPromptFromTheWiredAppCarriesForgeMd | tests/e2e/forge_md_e2e_test.go | after `runForgeInit`, `GetSystemPrompt(builder)` on `wiredForgeIndexApplication` contains `<project_index file="FORGE.md">`, the exact line ``- `.forge/state.json`: phases and gates of this project.`` and the data line copied from S05 section 4 (the unexported constant cannot be used from package e2e). Handed from S05 T20 (seam proof, D83) |
| T05 | R08.2 | e2e | TestJudgeAndVerifierPromptsCarryNoForgeMd | tests/e2e/forge_md_e2e_test.go | `GetSystemPrompt` for judge and verifier contains no `<project_index` and equals the prompt of an unwrapped `shared.NewProfileService` built over the same profile repository, as `profile_service_test.go:72-82` builds it (E03) |
| T06 | R12.1 | e2e | TestCompletingIntakeListsTheIntentFileOnceInForgeMd | tests/e2e/forge_md_e2e_test.go | wired PhaseService: StartPhase(intake), RecordGate(intent_signed, approved, user), CompletePhase(intake) → nil; FORGE.md has `.forge/intent.yaml` exactly once; state.json shows intake passed. Handed from S05 T21 |
| T07 | R12.2, R04 | e2e | TestForgeMdLinkedToASecretIsNeitherInlinedNorRewritten | tests/e2e/forge_md_e2e_test.go | handed from S02 T31: after `runForgeInit`, FORGE.md is replaced by a link to `.forge/credentials.json` holding the sentinel (D88). The builder prompt has no sentinel; CompletePhase(intake) returns nil; the link is still a link with unchanged target bytes (E02). The warnings are not asserted here (OQ4) |
| T08 | R08.3 | unit | TestCandidateBuilderPromptCarriesTheLiveForgeMd | internal/app/app_forge_index_test.go | live App with goal `post to X`; candidate from `buildCandidateApplication` with a different FORGE.md (`CANDIDATE-FOLDER-MARKER`) planted in its project folder: `GetSystemPrompt(builder)` contains `<project_index file="FORGE.md">` and `post to X`, not the marker; judge and verifier prompts contain no `<project_index`. Sub-case: live FORGE.md deleted → builder prompt equals the inner prompt (unwrapped `shared.NewProfileService` over the candidate profile repository) and no FORGE.md appears in either folder (E04, E08, E09, E11) |
| T09 | R08.4 | unit | TestUpdateFactoryHandsCandidatesTheLiveForgeIndexService | internal/app/app_forge_index_test.go | `live.CandidateServicesFactory.(candidateServicesFactory).sharedAdapters.ForgeIndexService == live.ForgeIndexService` and is not nil |
| T10 | R12.3, R12.5 | unit | TestCandidatePhaseLeavesTheLiveForgeMdByteIdentical | internal/app/app_forge_index_test.go | through `live.CandidateServicesFactory.OpenWorkspace` (workspace `updates/current/candidate/project` and its `.forge`, state.json copied in, a FORGE.md holding `CANDIDATE-FOLDER-MARKER` written into the candidate project folder): StartPhase(intake), RecordGate(intent_signed, approved, user), CompletePhase(intake) → nil; candidate state shows intake passed; live FORGE.md bytes equal those read before; the candidate FORGE.md bytes are unchanged and do not contain `.forge/intent.yaml`. Fails if the candidate PhaseService is wrapped with either index service. Contrast (R12.5): the same three calls on `live.PhaseService` add `.forge/intent.yaml` to the live file (E04, E08) |
| T11 | R12.4 | unit | TestCandidateNeverReadsALinkedLiveForgeMd | internal/app/app_forge_index_test.go | live FORGE.md replaced by a link to a file holding `S06-SENTINEL-NOT-A-KEY` (D88), logger writes to a buffer: candidate `GetSystemPrompt(builder)` → nil error, no sentinel, no `<project_index`; buffer has no sentinel and exactly one warn line with `profileDecoratorReadFailedLog` (proves the live link was reached and refused); still a link, target bytes unchanged (E10). Skips with `NOT RUN (symbolic links unsupported)` when `os.Symlink` fails |
| T12 | R08.5 | unit | TestCandidateWithoutASharedForgeIndexServiceStillBuilds | internal/app/app_forge_index_test.go | shared adapters as `app_login_test.go:33-34` builds them (no ForgeIndexService), candidate folder holding a FORGE.md with `CANDIDATE-FOLDER-MARKER`: `newApplication` → nil error; builder prompt has no live goal text; after StartPhase, RecordGate and CompletePhase(intake) the candidate FORGE.md bytes are unchanged (PhaseService unwrapped) and the live FORGE.md is byte-identical (E07) |

## 8. Out of scope
- A recorded run that shows the system prompt sent to the core (OQ1 default is the seam proof; a recording hook is a later decision).
- A scripted interviewer run that completes intake through `forge intake` (OQ2).
- Aligning `forge new` cancel paths (D89, S04 E06c).
- Changing `tests/e2e/wave_01_e2e_test.go` (S04 owns T20).
- Docs (docs-writing at the end of the feature).
- Copying FORGE.md into the update workspace or adding it to the S63 copy lists (05-architecture Boundaries).
- Growing the live FORGE.md from work an update installs (D97, OQ7).
- Exposing ProfileService on `monitor.CandidateServices` (D94: the monitor package does not change).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| OQ1 | Can a test show the system prompt that a real builder run receives? The scripted core matches `Prompt` only and records nothing (`scripted_core_adapter.go:107-115`). | Prove the seam: the value `ProfileService.GetSystemPrompt` returns, which is what `build_service.go:192` passes on. A recording hook needs its own decision (ADR or spec change) and is left to the human |
| OQ2 | Should R12.1 prove a scripted run, not a direct CompletePhase? | Direct `CompletePhase(intake)` through the wired PhaseService (D84) |
| OQ3 | Does the `forge new` cancel path (S04 E06c) need aligning in this feature? | No: left open, S06 is wiring only (D89) |
| OQ4 | T07 cannot assert the warn lines: `NewApp` logs to stderr through the redacting logger, not to a buffer. S02 T31's "warning printed" is downgraded to the S05 unit tests (R09.4, R12.8 each log exactly one warn) | Accept the downgrade; a binary-level warning check needs a phase command the binary can run, which is a later decision for the human |
| OQ5 | Closed by D91: the update candidate App (`app.go:1332-1358`) has no FORGE.md in its folder. Should its builder runs get the live one? | Decided by the human: yes, read only; wired by D94 (live ForgeIndexService for prompts, PhaseService unwrapped) |
| OQ6 | Git on PATH in CI | Each new test skips with NOT RUN and never passes silently (D86, D65) |
| OQ7 | Should the live FORGE.md gain index points for work an update installs? No live phase completes during `forge update` (`update_service.go:722`) | No: accept; the live file grows on the next live phase (D97). For the human to revisit |
| OQ8 | The live FORGE.md's forge-folder points are written for the live layout; in a candidate workspace (`update_service.go:56-57`) some may name missing or live pre-update paths when FORGE_DIR is not `<project>/.forge`. Should candidate prompts rewrite them? | No: accept (D99); the index only points and the spec arrives in the prompt. For the human to revisit |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/app/... ./internal/services/shared/...
go test ./internal/app/ -run 'TestCandidateBuilderPrompt|TestUpdateFactoryHandsCandidatesTheLiveForgeIndex|TestCandidatePhaseLeaves|TestCandidateNeverReads|TestCandidateWithoutASharedForgeIndex' -v
go test -tags e2e ./tests/e2e/ -run 'TestInitMakes|TestInitLeaves|TestInitWrites|TestBuilderPrompt|TestJudgeAndVerifier|TestCompletingIntake|TestForgeMdLinked' -v
make test-e2e
make verify
```
