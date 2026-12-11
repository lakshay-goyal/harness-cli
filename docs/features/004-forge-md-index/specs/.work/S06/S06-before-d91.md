# S06 · wire-wave-3: wrap PhaseService and ProfileService, prove it end to end

- **Feature:** 004-forge-md-index · **Tier:** light · **Wave:** 4 · **Depends on:** S04, S05 (and S02 for T07)
- **Requirements covered:** R01, R02, R04, R05, R08, R12 (R02 arrives as the S04 T22 hand-over, see section 1)
- **Implementation style:** beginner-first. Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action, checks in their own homes, no per-step file splits. That rule wins over the file split in section 5.

## 1. Problem
S04 builds `App.ForgeIndexService` and S05 builds two decorators, but nothing puts the decorators around the real
services yet. Until `app.go` wraps them, a completed phase never grows FORGE.md (`internal/app/app.go:371`
builds `PhaseService` unwrapped) and no builder prompt carries it (`app.go:410` builds `ProfileService` unwrapped).
This spec wires both decorators at construction, so every later consumer gets the wrapped service, and adds the
e2e file that proves the wiring through the production constructor `app.NewApp`. It also collects the e2e rows the
earlier specs handed over: S02 T31, S04 T21 and T22 (R02 is covered only through T22), and S05 T20 and T21.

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

## 3. Decisions
| id | decision | source |
|---|---|---|
| D80 | Both decorators wrap the service on its construction line (`app.go:371` and `:410`), not after `newApplication` returns, because `addEventLogService` (`app.go:400`) and `NewToolGateService` (`app.go:411`) read the services during construction | `internal/app/app.go:194-201`, `:400`, `:411` |
| D81 | The wrapped services use `application.ForgeIndexService` built by S04 in `addProjectServices`; no second ForgeIndexService is built | D63, S04 section 4 |
| D82 | The e2e file is one new file `tests/e2e/forge_md_e2e_test.go` with `//go:build e2e`, package `e2e`. This departs from testing.md's `wave_<NN>_e2e_test.go` naming on purpose: the file holds the whole feature's e2e rows, as 08-workflow.md S06 and 05-architecture.md (tests row) name it | 08-workflow.md S06 row, 05-architecture.md tests row |
| D83 | "Recorded system prompt" means the value `ProfileService.GetSystemPrompt` returns for a builder-side profile, which is what the builder call site passes on as `SystemPrompt` (`internal/services/build/build_service.go:192`). The scripted core neither records nor matches the system prompt (`internal/adapters/scriptedadapters/scripted_core_adapter.go:107-115`). Open question OQ1 | default |
| D84 | R12.1 is proved by a direct `CompletePhase(intake)` through the wired PhaseService, after StartPhase and an approved intent gate, the same calls `waveFivePassIntake` makes (`tests/e2e/wave_05_e2e_test.go:115-130`); no interviewer run. Open question OQ2 | default |
| D85 | Rows T04 to T07 build the App with `app.NewApp(config.Load())` after `t.Setenv` of `FORGE_DIR=<project>/.forge`, `FORGE_PROJECT_DIR=<project>`, `FORGE_CORE=scripted`, `FORGE_CORE_SCRIPT` and `FORGE_JUDGE=scripted`; rows T01 to T03 run only the binary. `NewApp` is the production constructor, so the production stores and the link-checking repository are used (`app.go:163-167`). Core and judge settings are read inside `NewApp` (`app.go:512-534`); a bad setting becomes a stand-in adapter, not an error | `tests/e2e/wave_05_e2e_test.go:407-411`, `app.go:499-509` |
| D86 | Every new e2e test calls `requireGit(t)` first and skips with `t.Skip("NOT RUN (git missing)")`, the shape `requireNode` uses (`tests/e2e/wave_02_e2e_test.go:66`). Kept on every row, although T03 to T07 would pass without git, because these e2e tests need git and must never pass silently | D65 (S04), `.claude/rules/testing.md` |
| D87 | `GIT_CEILING_DIRECTORIES` is set to the parent of each temp project folder, so no test sees a parent repository (S04 E23) | S04 E23 |
| D88 | Secret fixtures use the sentinel text `S06-SENTINEL-NOT-A-KEY`, not a key-shaped string | `.claude/rules/simple-code.md` "Production-ready means" (no secrets in fixtures) |
| D89 | `forge new` cancel-path alignment (S04 E06c) stays out of S06 | S04 E06c |

## 4. Contracts
The only place in this spec where signatures and formats are defined. Every signature is used exactly as S03, S04 and
S05 section 4 define it; nothing is repeated here.

```go
// internal/app/app.go (changed: two construction lines, no new function)
// addProjectServices (after S04, ForgeIndexService already built):
//   application.PhaseService = shared.NewForgeIndexingPhaseService(
//       shared.NewPhaseService(builtRepositories.projectRepository, builtRepositories.auditRepository,
//           application.Logger, application.CurrentTime),
//       application.ForgeIndexService, application.Logger)
// addAgentServices:
//   application.ProfileService = shared.NewForgeIndexProfileService(
//       shared.NewProfileService(builtRepositories.profileRepository, application.Logger),
//       application.ForgeIndexService, application.Logger)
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
| 1 | internal/app/app.go | changed | wiring | wrap the PhaseService assignment in `addProjectServices` with `NewForgeIndexingPhaseService`; wrap the ProfileService assignment in `addAgentServices` with `NewForgeIndexProfileService` (section 4) | the existing construction lines |
| 2 | tests/e2e/forge_md_e2e_test.go | new | test | helpers in section 4 and rows T01–T07 | tests/e2e/wave_05_e2e_test.go (App use) and tests/e2e/wave_01_e2e_test.go (binary use) |

No other file changes. `internal/cli/cli_test.go` is not touched here (S04 owns it).

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | git missing on PATH | every new test skips with the NOT RUN message (D86); nothing fails silently |
| E02 | FORGE.md is a symbolic link to `.forge/credentials.json` holding the sentinel | the builder prompt has no sentinel and no `<project_index`; after CompletePhase(intake) the link is still a link with the same target bytes (R12.2, S05 R09.4 and R12.8) |
| E03 | judge and verifier profiles | `GetSystemPrompt` returns the inner prompt unchanged; no block, FORGE.md not read (D22) |
| E04 | candidate App for an update workspace (`app.go:1330-1345`) | it gets the same decorators, but its project store has no FORGE.md, so its builder prompts carry none (OQ5). Nothing is written (S05 E26) |
| E05 | CompletePhase(intake) on a project whose FORGE.md is absent | nil error, no FORGE.md created (S03 D19) |
| E06 | `GIT_CEILING_DIRECTORIES` and `FORGE_PROJECT_DIR` | both set per row, so the binary and git use the temp folder (D87, S04 E23) |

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

## 8. Out of scope
- A recorded run that shows the system prompt sent to the core (OQ1 default is the seam proof; a recording hook is a later decision).
- A scripted interviewer run that completes intake through `forge intake` (OQ2).
- Aligning `forge new` cancel paths (D89, S04 E06c).
- Changing `tests/e2e/wave_01_e2e_test.go` (S04 owns T20).
- Docs (docs-writing at the end of the feature).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| OQ1 | Can a test show the system prompt that a real builder run receives? The scripted core matches `Prompt` only and records nothing (`scripted_core_adapter.go:107-115`). | Prove the seam: the value `ProfileService.GetSystemPrompt` returns, which is what `build_service.go:192` passes on. A recording hook needs its own decision (ADR or spec change) and is left to the human |
| OQ2 | Should R12.1 prove a scripted run, not a direct CompletePhase? | Direct `CompletePhase(intake)` through the wired PhaseService (D84) |
| OQ3 | Does the `forge new` cancel path (S04 E06c) need aligning in this feature? | No: left open, S06 is wiring only (D89) |
| OQ4 | T07 cannot assert the warn lines: `NewApp` logs to stderr through the redacting logger, not to a buffer. S02 T31's "warning printed" is downgraded to the S05 unit tests (R09.4, R12.8 each log exactly one warn) | Accept the downgrade; a binary-level warning check needs a phase command the binary can run, which is a later decision for the human |
| OQ5 | The update candidate App (`app.go:1348`) builds its project store from the candidate folder, which has no FORGE.md (`update_workspace_repository.go:31-32`), so candidate builder runs during `forge update` get no FORGE.md. This contradicts 03-answers Q07 and D08 ("update gets FORGE.md") | Accept the gap for now and record it for the human. Option: point the candidate's ForgeIndexService at the live project store (no architecture change). Copying FORGE.md into the candidate folder needs an architecture change (05-architecture Boundaries). Not changed here |
| OQ6 | Git on PATH in CI | Each new test skips with NOT RUN and never passes silently (D86, D65) |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/app/... ./internal/services/shared/...
go test -tags e2e ./tests/e2e/ -run 'TestInitMakes|TestInitLeaves|TestInitWrites|TestBuilderPrompt|TestJudgeAndVerifier|TestCompletingIntake|TestForgeMdLinked' -v
make test-e2e
make verify
```
