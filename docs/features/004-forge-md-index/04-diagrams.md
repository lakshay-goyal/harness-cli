# Diagrams · forge init: git init and the FORGE.md index

Terms follow `docs/glossary.md` (FORGE.md, Forge block, Index point, Project root, Builder-side agent,
Inside a git repository). Boxes name real or planned packages and files; the binding names are in
`05-architecture.md`.

## 1. Context

```mermaid
flowchart LR
    user([User]) -->|forge init / forge new| forge[forge CLI]
    forge -->|git rev-parse, git init| git[(git program)]
    forge -->|state.json| forgeFolder[(".forge/ (FORGE_DIR)")]
    forge -->|FORGE.md: write, add index points| projectRoot[("project root (FORGE_PROJECT_DIR)")]
    forge -->|phase commands| phases[intake … deploy]
    phases -->|CompletePhase| forge
    forge -->|system prompt + FORGE.md text| builders[Builder-side agents]
    forge -->|own prompt, no FORGE.md| judges[Judges, use-policy classifier, golden-case generator]
    user -->|edits lines outside the Forge block| projectRoot
```

What to notice: git is an outside program that Forge calls; it is never required (D01). FORGE.md lives in
the project root, not in `.forge/`. Only builder-side agents receive FORGE.md; judges and the two
self-prompted helpers do not (D08, D11).

## 2. User flow: `forge init <name> [--goal]`

```mermaid
flowchart TD
    start([forge init demo --goal ...]) --> validate{input valid?}
    validate -->|no| exit2[Error line, exit 2]
    validate -->|yes| exists{".forge/state.json exists?"}
    exists -->|yes| exit4[Error: already initialized, nothing touched]
    exists -->|no| gitCheck{inside a git repository?}
    gitCheck -->|yes| gitKept[git: left alone]
    gitCheck -->|no| gitInit[run git init]
    gitCheck -->|git missing or unclear answer| gitSkip[git: skipped, warning]
    gitInit -->|fails| gitSkip
    gitInit -->|ok| forgeMd
    gitKept --> forgeMd{FORGE.md exists?}
    gitSkip --> forgeMd
    forgeMd -->|yes| keep[FORGE.md: kept as is]
    forgeMd -->|no| write[FORGE.md: written, 10-15 lines]
    keep --> state[save state.json]
    write --> state
    state --> done([Created line + git line + FORGE.md line, exit 0])
```

What to notice: a git problem never fails init (D01); it becomes a warning line. FORGE.md is written
before `state.json`, so any failure leaves a folder where `forge init` can simply be run again (D15).
A FORGE.md that already exists is never touched at init (D03).

## 3. Sequence: `forge init`

```mermaid
sequenceDiagram
    participant Command as init_command.go
    participant Request as InitProjectRequest
    participant Project as ProjectService.InitProject
    participant Git as processadapters.GitRunner
    participant Index as ForgeIndexService
    participant IndexRepo as ForgeIndexRepository
    participant StateRepo as ProjectRepository
    Command->>Request: Validate()
    Command->>Project: InitProject(ctx, request)
    Project->>StateRepo: ProjectStateExists() (guard)
    Project->>Git: IsInsideRepository(ctx, projectRoot)
    alt outside a repository
        Project->>Git: InitRepository(ctx, projectRoot)
    end
    Project->>Index: CreateForgeIndex(name, goal)
    Index->>IndexRepo: ForgeIndexExists() then SaveForgeIndex(index)
    Project->>StateRepo: SaveProjectState(state)
    Project-->>Command: ProjectInitOutcome{State, Git, ForgeIndex}
    Command->>Command: ToProjectInitDTO, print three lines
```

What to notice: the command still calls one service method. Git answers come back as data; the
service turns them into a `GitSetupResult`, never into an error (D01).

## 4. Sequence: a phase grows the index, an agent reads it

```mermaid
sequenceDiagram
    participant Phase as any phase service
    participant Indexing as forgeIndexingPhaseService
    participant Inner as phaseService
    participant Index as ForgeIndexService
    participant Prompting as forgeIndexProfileService
    participant Profiles as profileService
    Phase->>Indexing: CompletePhase(design)
    Indexing->>Inner: CompletePhase(design)
    Indexing->>Index: AddIndexPointsForPhase(design)
    Note over Index: missing FORGE.md: nothing written; no block: append one; same path: replace the line
    Phase->>Prompting: GetSystemPrompt(architect profile)
    Prompting->>Profiles: GetSystemPrompt(profile)
    Prompting->>Index: ReadForgeIndexText()
    Prompting-->>Phase: profile prompt + project_index block (or the profile prompt alone)
```

What to notice: no phase service changes. Two decorators, built once in `app.go`, do all the work:
one on `PhaseService.CompletePhase` (R12) and one on `ProfileService.GetSystemPrompt` (R08, D09).
A failure in either is a logged warning, never a failed command (D18).

## 5. Data model and files

```mermaid
classDiagram
    class ProjectInitOutcome {
        State *ProjectState
        Git GitSetupResult
        ForgeIndex ForgeIndexWriteResult
    }
    class GitSetupResult {
        Status initialized|already_repository|skipped
        Warning string
    }
    class ForgeIndexWriteResult {
        Status written|kept
        Path string
        LineCount int
    }
    class ForgeIndex {
        TextBeforeBlock string
        HasForgeBlock bool
        Points []ForgeIndexPoint
        TextAfterBlock string
    }
    class ForgeIndexPoint {
        Path string
        Description string
    }
    class FORGE_md["FORGE.md (project root)"]
    ProjectInitOutcome --> GitSetupResult
    ProjectInitOutcome --> ForgeIndexWriteResult
    ForgeIndex --> ForgeIndexPoint
    FORGE_md ..> ForgeIndex : parsed / rendered by ForgeIndexRepository
```

What to notice: FORGE.md has no schema version and needs no migration: it is Markdown that the user
owns, and Forge only recognises its own block by the two marker lines (D13). `state.json` does not
change. The outcome structs are returned, never saved.

## Requirement coverage

| Requirement | Diagram |
|---|---|
| R01, R02, R03 | 1, 2, 3 |
| R04, R05, R11 | 2, 3, 5 |
| R06, R07, R12 | 4, 5 |
| R08, R09 | 1, 4 |
| R10 | 2, 3 |
