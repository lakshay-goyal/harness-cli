# S60 · Recipe promotion

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 7 · **Depends on:** S06, S14
- **Requirements covered:** REQ-F16
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Recipes are versioned Markdown packages built into the Forge binary (S14 §4.1 `assets.RecipeFiles`). PRD §6
(00-prd.md:157) says research output that proves useful can be promoted into a recipe after human review. PRD §9.3
(00-prd.md:585) says claims that recur across many runs get proposed as recipe updates, which a human reviews. Today
nothing compares claims across projects, nothing writes a proposal, and nothing asks a human. Each project's research
(`.forge/research/claims.jsonl`, S06) is thrown away when the project ends, so the library never learns.

This spec adds `forge recipes promote`. It finds verified claims that recur in several Forge projects that use the same
recipe, writes one proposal file per recipe with a readable diff, and asks the human to approve or reject each one.
Approval writes a new recipe version file. Nothing changes without approval, and the embedded library is never edited
at run time (S14 §9 Q03; semver, research #1).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `PromoteRecipes` runs THE SYSTEM SHALL scan the current project (settings `CurrentProjectDirectory`, `CurrentForgeDirectory`) first and then each `--from` directory in the given order, each `--from` directory using `<dir>/.forge` as its Forge folder, and SHALL scan a directory only once when it is given twice or equals the current project (cleaned absolute paths compared). |
| R02 | IF a scanned directory has no `<forge folder>/state.json` THEN THE SYSTEM SHALL return `ErrPromotionSourceNotProject` (exit 3) naming the directory and SHALL write nothing. |
| R03 | IF a project's `claims.jsonl` or `forge.lock` cannot be read or decoded THEN THE SYSTEM SHALL return `ErrLoadingPromotionEvidence` (exit 1) naming the directory and keeping the cause, and SHALL write nothing. |
| R04 | WHEN a project's `forge.lock` is missing, pins no recipe, pins two or more recipes, or pins a recipe id this Forge build does not have THEN THE SYSTEM SHALL skip that project, record it in `SkippedProjects` with the exact reason of §4.4, and go on. |
| R05 | WHEN claims are counted THE SYSTEM SHALL count only claims with `Status` `verified` and `Stale` false, and SHALL key each claim by its signature: the lowercase hex sha256 of its normalized claim text (S06 `Claim.Claim`, §4.3). |
| R06 | WHEN the same signature appears in two or more claims of one project THE SYSTEM SHALL count that project once. |
| R07 | WHEN a signature appears in at least `MinimumRuns` distinct projects that pin the same recipe THE SYSTEM SHALL make it a candidate addition for that recipe, taking text (`Claim.Claim`), level and facet from the first project (scan order) that has it, the list of project directories in scan order, and at most 5 distinct source URLs (`Claim.Sources[].URL`) in first-seen order. |
| R08 | WHEN a candidate is made THE SYSTEM SHALL target `known_limits` for facets `platform` and `failure_modes` and `checklist` for every other facet. |
| R09 | IF a candidate's normalized text equals the normalized text of an entry already in the recipe's checklist or known limits, or its signature is listed in a `rejected` proposal of the same recipe, THEN THE SYSTEM SHALL drop it. |
| R10 | IF a candidate's display text (whitespace runs collapsed to one space, trimmed) is longer than 500 characters or contains `<` or `>` THEN THE SYSTEM SHALL drop it and log the signature at info level. |
| R11 | WHEN a recipe has at least one candidate left and no proposal of that recipe is `pending`, and no `approved` proposal targets a version above the library version, THE SYSTEM SHALL save one new `pending` proposal with at most 20 additions (ordered by run count, highest first, then by signature) and report how many candidates were deferred. |
| R12 | WHEN a new proposal is saved THE SYSTEM SHALL set its base version and base hash to the library recipe's `Version` and `ContentHash`, its target version to the next minor version (`vX.Y+1.0`) after the highest of the library version and every existing proposal target of that recipe, and its id to `<recipe id>/<target version>`. |
| R13 | IF a recipe has candidates but a `pending` proposal already exists, or an `approved` proposal targets a version above the library version, THEN THE SYSTEM SHALL write no proposal for it and record it in `HeldBackRecipes` with the reason of §4.4. |
| R14 | WHEN detection starts THE SYSTEM SHALL mark every `pending` proposal whose base hash differs from the library recipe's current `ContentHash` as `stale` (saved, `DecidedAt` set) and list it in `StaleProposals`, before held-back checks run. |
| R15 | WHEN the review step runs THE SYSTEM SHALL ask one `single_choice` question per `pending` proposal (recipes by id, then target version) with options `approve`, `reject`, `later`, default `later`, and the proposal's diff and file location in `Why`. |
| R16 | WHEN the answer is `approve` THE SYSTEM SHALL write `proposals/recipes/<recipe id>/<target version>/RECIPE.md`, holding the library recipe with `Version` set to the target and the additions appended to `checklist` and `known_limits` (body unchanged), and only then save the proposal as `approved` with `DecidedAt`. |
| R17 | WHEN the answer is `reject` THE SYSTEM SHALL ask one `free_text` reason question (default `rejected by reviewer`) and save the proposal as `rejected` with the reason and `DecidedAt`. |
| R18 | WHEN the answer is `later`, or the answer file has no entry for the question, THE SYSTEM SHALL leave the proposal file unchanged and write no recipe file. |
| R19 | WHEN review reaches a pending proposal whose recipe is no longer in the library, or whose base hash no longer matches the library recipe, THE SYSTEM SHALL not ask about it, mark it `stale`, and write no recipe file. |
| R20 | IF the prompter returns an error THEN THE SYSTEM SHALL stop, return that error unchanged (for example `ErrPromptInputClosed`, exit 10), and keep the decisions already saved. |
| R21 | IF saving a proposal or a recipe file fails THEN THE SYSTEM SHALL return `ErrSavingRecipeProposal` (exit 1) with the path and the cause, and the earlier file content SHALL stay as it was (atomic write). |
| R22 | IF a proposal file cannot be decoded, has an unknown key, a `schema_version` other than 1, an unknown status or target, an id that differs from its path, a bad version shape, a `base_hash` that is not 64 lowercase hex characters, or no additions THEN THE SYSTEM SHALL return `ErrRecipeProposalInvalid` (exit 1) naming the path and the reason; IF the folder cannot be listed or read THEN `ErrLoadingRecipeProposals` (exit 1) keeping the cause. |
| R23 | IF `MinimumRuns` is below 2 or above 1000, or a `--from` value is blank THEN THE SYSTEM SHALL return `ErrInvalidInput` (exit 2) for field `min runs` or `from`, before reading any file. |
| R24 | IF the context is cancelled THEN THE SYSTEM SHALL stop before the next project scan or question and return `ctx.Err()` unchanged. |
| R25 | WHEN the user runs `forge recipes promote` THE SYSTEM SHALL run detection then review, print the text summary of §4.6 (or the `RecipePromotionDTO` as indented JSON with `--json`, prompts going to stderr), and exit 0 whatever the decisions were. |
| R26 | WHEN `--answers <file>` is given THE SYSTEM SHALL use `adapters.NewAnswerFilePrompter(file)`; otherwise `cli.NewTerminalPrompter(command.InOrStdin(), output)`. |
| R27 | THE SYSTEM SHALL never change the embedded library, `forge.lock`, or any scanned project's files, and SHALL write only under `<current forge folder>/proposals/recipes/`. |
| R28 | WHEN a proposal is saved, decided or marked stale THE SYSTEM SHALL log one info line with the proposal id and the new status (never the claim text). |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | A "run" is one Forge project's research: a folder with `.forge/state.json`. Evidence comes from the current project plus `--from` folders the user names. | PRD §9.3 (00-prd.md:585); 06-contracts.md §1 (`forge recipes promote`); §9 Q01 |
| D02 | Recurrence uses an exact signature of normalized text (lowercase, letters and digits kept, every other run turned into one space). No fuzzy matching: "17 posts" and "100 posts" must never merge. | research #2, #3 (`.work/S60/research.md`) |
| D03 | Only verified, non-stale claims count; unverified claims cannot drive design. | PRD §9.2 (00-prd.md:578, "Unsupported claims … can't drive design"); S06 §4 `ClaimStatusVerified` |
| D04 | Approval makes a new minor version; the released version is never edited; the approved file is written beside the proposal, never into the embedded library. | research #1 (https://semver.org/); S14 §9 Q03 (no project-local overrides) |
| D05 | Proposal files are Markdown with YAML front matter, read and written only by `proposal_repository.go` with S02's `decodeYAMLStrict` / `encodeYAML`. The front matter is the source of truth; the body is rendered from it. | decisions.md D01 (yaml.v3 in repositories only); S02 R12–R14; 06-contracts.md §2 (`proposals/recipes/<id>.md`) |
| D06 | The decision question defaults to `later`, so a missing answer never promotes anything. | REQ-F16 "nothing promoted without approval" (02-requirements.md:30); S19 R20 (missing entry → default) |
| D07 | The command picks the prompter (`--answers` → answer file, else terminal), the same as `forge gaps decide`. | S37 R27 |
| D08 | The service gets the clock as `func() time.Time` and is built with a dependencies struct. | internal/services/project_service.go:34,39; S38 `NewDesignService(DesignServiceDependencies{…})` |
| D09 | Other projects are read through a repository that opens a `FileStore` per folder, so tests use memory stores. | internal/storage/local_file_store.go:23; 05-architecture.md §2 (repositories own I/O) |
| D10 | One open (`pending`) proposal per recipe; rejected signatures are remembered per recipe and never proposed again. | research #2 (proposal queue with human sign-off); §9 Q03 |
| D11 | Claim text is untrusted web data: it is length-capped, refused if it holds `<` or `>`, shown to the human before approval, and never logged. | 05-architecture.md §8 (untrusted text is data); S14 §4.3 description rule (no `<` `>`) |

## 4. Contracts
Refines 06-contracts.md §1 (`forge recipes promote` gains `--from`, `--min-runs`, `--json`) and §2
(`proposals/recipes/<id>.md`, where `<id>` = `<recipe id>/<target version>`). Adds `RecipePromotionService`
to §5 "Later services". No existing name is changed.

### 4.1 Go
```go
// internal/models/recipe_proposal.go
const CurrentRecipeProposalSchemaVersion = 1

// Proposal statuses.
const (
    ProposalStatusPending  = "pending"
    ProposalStatusApproved = "approved"
    ProposalStatusRejected = "rejected"
    ProposalStatusStale    = "stale"
)

// Where an addition goes in the recipe front matter.
const (
    ProposalTargetChecklist   = "checklist"
    ProposalTargetKnownLimits = "known_limits"
)

// Review answers.
const (
    ProposalAnswerApprove = "approve"
    ProposalAnswerReject  = "reject"
    ProposalAnswerLater   = "later"
)

// RecipeProposal is one proposed recipe update, saved as proposals/recipes/<recipe id>/<target version>.md.
type RecipeProposal struct {
    SchemaVersion int                `json:"schema_version" yaml:"schema_version"`
    ID            string             `json:"id" yaml:"id"` // "social/x-posting/v1.1.0"
    RecipeID      string             `json:"recipe_id" yaml:"recipe_id"`
    BaseVersion   string             `json:"base_version" yaml:"base_version"`
    BaseHash      string             `json:"base_hash" yaml:"base_hash"` // Recipe.ContentHash: 64 lowercase hex, no prefix
    TargetVersion string             `json:"target_version" yaml:"target_version"`
    Status        string             `json:"status" yaml:"status"`
    CreatedAt     time.Time          `json:"created_at" yaml:"created_at"`
    DecidedAt     *time.Time         `json:"decided_at,omitempty" yaml:"decided_at,omitempty"`
    RejectReason  string             `json:"reject_reason,omitempty" yaml:"reject_reason,omitempty"`
    Additions     []ProposedAddition `json:"additions" yaml:"additions"`
}

// ProposedAddition is one recurring claim proposed as a new recipe entry.
type ProposedAddition struct {
    Signature  string   `json:"signature" yaml:"signature"` // 64 lowercase hex
    Target     string   `json:"target" yaml:"target"`       // checklist | known_limits
    Text       string   `json:"text" yaml:"text"`
    Level      string   `json:"level" yaml:"level"`
    Facet      string   `json:"facet" yaml:"facet"`
    RunCount   int      `json:"run_count" yaml:"run_count"`
    Projects   []string `json:"projects" yaml:"projects"`       // absolute folders, scan order
    SourceURLs []string `json:"source_urls" yaml:"source_urls"` // ≤ 5, first-seen order
}

// ProjectEvidence is what one scanned project offers: its pinned recipes and its claims.
type ProjectEvidence struct {
    Directory     string
    PinnedRecipes []LockedItem // from forge.lock; nil when the lock is missing
    LockMissing   bool
    Claims        []Claim
}

// RecipePromotionResult is the outcome of one `forge recipes promote` run.
type RecipePromotionResult struct {
    ProjectsScanned  int
    SkippedProjects  []SkippedProject
    CreatedProposals []CreatedProposal
    StaleProposals   []string // proposal ids
    HeldBackRecipes  []HeldBackRecipe
    Decisions        []ProposalDecision
}
type SkippedProject struct{ Directory, Reason string }
type CreatedProposal struct {
    ProposalID    string
    Location      string // absolute path of the .md file
    AdditionCount int
    DeferredCount int
}
type HeldBackRecipe struct{ RecipeID, Reason string }
type ProposalDecision struct {
    ProposalID     string
    Status         string // approved | rejected | pending | stale
    RecipeLocation string // absolute path of the written RECIPE.md; "" unless approved
}
```

```go
// internal/repositories/proposal_repository.go
type ProposalRepository interface {
    ListRecipeProposals(recipeID string) ([]models.RecipeProposal, error) // files directly in proposals/recipes/<recipe id>/, by target version
    SaveRecipeProposal(proposal *models.RecipeProposal) error              // atomic; renders front matter + body
    SaveApprovedRecipe(proposalID string, recipe *models.Recipe) error     // proposals/recipes/<proposal id>/RECIPE.md, atomic
    ProposalLocation(proposalID string) string                             // absolute .md path (RootDirectory + relative)
    ApprovedRecipeLocation(proposalID string) string                       // absolute RECIPE.md path
}
func NewProposalRepository(forgeFileStore storage.FileStore) ProposalRepository
const RecipeProposalsDirectory = "proposals/recipes"

// internal/repositories/proposal_repository_evidence.go
type ProjectEvidenceRepository interface {
    // FindProjectEvidence reads <forgeDirectory>/state.json (existence only), research/claims.jsonl and <projectDirectory>/forge.lock.
    // Returns (nil, nil) when state.json does not exist.
    FindProjectEvidence(projectDirectory string, forgeDirectory string) (*models.ProjectEvidence, error)
}
func NewProjectEvidenceRepository(openFileStore func(rootDirectory string) storage.FileStore) ProjectEvidenceRepository
// OpenLocalFileStore adapts storage.NewLocalFileStore to the openFileStore parameter (used by the wire spec).
func OpenLocalFileStore(rootDirectory string) storage.FileStore

// RenderProposalDiff returns the diff lines of §4.5. It lives here because the repository renders the file body
// with it and services may import repositories, not the other way round. The service uses it for the question's Why.
func RenderProposalDiff(proposal models.RecipeProposal) string // in proposal_repository.go
```
The evidence repository reuses `NewResearchRepository(forgeStore).FindClaims()` (S06) and
`NewLockRepository(projectStore).LockExists()/FindLock()` (S14), and the unexported `projectStateFileName`
(internal/repositories/project_repository.go:15). It returns their errors raw; the service wraps them (R03).

```go
// internal/services/recipe_promotion_service.go
// PromoteRecipesRequest holds the command's input (no requests file is owned; the guard checks it, R23).
type PromoteRecipesRequest struct {
    ExtraProjectDirectories []string // absolute, from --from
    MinimumRuns             int      // --min-runs, default DefaultMinimumRuns
}
const (
    DefaultMinimumRuns       = 3
    MinimumRunsLowerLimit    = 2
    MinimumRunsUpperLimit    = 1000
    MaxProposalAdditions     = 20
    MaxProposalSourceURLs    = 5
    MaxProposedTextLength    = 500
    DefaultRejectReason      = "rejected by reviewer"
)

// RecipePromotionService finds recurring verified claims and runs the human review of recipe proposals.
type RecipePromotionService interface {
    DetectProposals(ctx context.Context, request PromoteRecipesRequest) (models.RecipePromotionResult, error)
    ReviewProposals(ctx context.Context, prompter Prompter) ([]models.ProposalDecision, error)
    // PromoteRecipes runs DetectProposals then ReviewProposals and joins the results.
    PromoteRecipes(ctx context.Context, request PromoteRecipesRequest, prompter Prompter) (models.RecipePromotionResult, error)
}
type RecipePromotionDependencies struct {
    RecipeService             RecipeService // S14
    ProposalRepository        repositories.ProposalRepository
    ProjectEvidenceRepository repositories.ProjectEvidenceRepository
    CurrentTime               func() time.Time
    Logger                    *slog.Logger
}
type RecipePromotionSettings struct {
    CurrentProjectDirectory string // absolute
    CurrentForgeDirectory   string // absolute
}
func NewRecipePromotionService(dependencies RecipePromotionDependencies, settings RecipePromotionSettings) RecipePromotionService

// internal/services/recipe_promotion_service_rules.go (pure)
func NormalizeClaimText(text string) string      // §4.3
func ClaimSignature(text string) string          // lowercase hex sha256 of NormalizeClaimText(text)
func ProposalTargetFor(facet string) string      // R08
func NextMinorVersion(version string) (string, error) // "v1.0.0" → "v1.1.0"; bad shape → ErrInvalidInput "recipe version"
func CompareRecipeVersions(left, right string) (int, error) // -1, 0, 1 by major, minor, patch as integers

// internal/dtos/recipe_promotion_dto.go   (Owns extension, §9 Q06)
type RecipePromotionDTO struct {
    ProjectsScanned  int                    `json:"projects_scanned"`
    SkippedProjects  []SkippedProjectDTO    `json:"skipped_projects"`
    CreatedProposals []CreatedProposalDTO   `json:"created_proposals"`
    StaleProposals   []string               `json:"stale_proposals"`
    HeldBackRecipes  []HeldBackRecipeDTO    `json:"held_back_recipes"`
    Decisions        []ProposalDecisionDTO  `json:"decisions"`
}
type SkippedProjectDTO struct { Directory string `json:"directory"`; Reason string `json:"reason"` }
type CreatedProposalDTO struct { ProposalID string `json:"proposal_id"`; Location string `json:"location"`; AdditionCount int `json:"addition_count"`; DeferredCount int `json:"deferred_count"` }
type HeldBackRecipeDTO struct { RecipeID string `json:"recipe_id"`; Reason string `json:"reason"` }
type ProposalDecisionDTO struct { ProposalID string `json:"proposal_id"`; Status string `json:"status"`; RecipeLocation string `json:"recipe_location,omitempty"` }

// internal/mappers/recipe_promotion_mapper.go   (Owns extension, §9 Q06)
func ToRecipePromotionDTO(result models.RecipePromotionResult) dtos.RecipePromotionDTO // empty lists as [], never null

// internal/cli/recipes_promote_command.go
func newRecipesPromoteCommand(recipePromotionService services.RecipePromotionService) *cobra.Command // Use: "promote"
```

### 4.2 Errors (`internal/apperrors/recipe_promotion_errors.go`)
| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrPromotionSourceNotProject` | Directory | 3 | `promotion_source_not_project` | `"<dir>" is not a Forge project (no state.json in its Forge folder)` |
| `ErrLoadingPromotionEvidence` | Directory, Err (Unwrap) | 1 | `loading_promotion_evidence_failed` | `could not read research evidence in "<dir>": <cause>` |
| `ErrRecipeProposalInvalid` | Path, Reason | 1 | `recipe_proposal_invalid` | `recipe proposal "<path>" is not usable: <reason>` |
| `ErrLoadingRecipeProposals` | Err (Unwrap) | 1 | `loading_recipe_proposals_failed` | `could not read recipe proposals: <cause>` |
| `ErrSavingRecipeProposal` | Path, Err (Unwrap) | 1 | `saving_recipe_proposal_failed` | `could not save "<path>": <cause>` |

Shape errors reuse `ErrInvalidInput` (exit 2) for fields `min runs` (`must be between 2 and 1000`) and `from`
(`must not be blank`). Errors from `RecipeService` (S14) and the prompter (S19) are returned unchanged.
`ErrRecipeProposalInvalid` reasons (exact): `front matter: <decode error>` · `schema_version <n> is not 1` ·
`status "<s>" is unknown` · `addition <i> target "<t>" is unknown` · `id "<id>" does not match its path` ·
`<field> "<v>" must look like v1.0.0` · `base_hash must be 64 lowercase hex characters` · `has no additions`.

### 4.3 Signature
`NormalizeClaimText`: lowercase with `unicode.ToLower`; every rune that is a Unicode letter or digit is kept; every run
of other runes becomes one space; the result is trimmed. `ClaimSignature` = lowercase hex sha256 of the UTF-8 bytes of
that result (64 characters, no prefix). Example: `"The X API free tier allows 17 posts / 24 h."` →
`the x api free tier allows 17 posts 24 h`. `"X's"` → `x s`. An empty normalized text never becomes a candidate.

### 4.4 Fixed reason texts
| where | text |
|---|---|
| SkippedProjects | `forge.lock is missing` · `forge.lock pins no recipe` · `forge.lock pins <n> recipes; promotion needs exactly one` · `pinned recipe "<id>" is not in this Forge build` |
| HeldBackRecipes | `proposal <id> is waiting for review` · `approved proposal <id> is not in this Forge build yet` |

### 4.5 Proposal file
`.forge/proposals/recipes/social/x-posting/v1.1.0.md` after three projects verified the same platform claim:
~~~markdown
---
schema_version: 1
id: social/x-posting/v1.1.0
recipe_id: social/x-posting
base_version: v1.0.0
base_hash: 9b1f0c4e2d7a8b3c5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d
target_version: v1.1.0
status: pending
created_at: 2026-11-28T09:00:00Z
additions:
  - signature: 5d41402abc4b2a76b9719d911017c5925d41402abc4b2a76b9719d911017c592
    target: known_limits
    text: The X API free tier allows 17 posts per 24 hours per user.
    level: must
    facet: platform
    run_count: 3
    projects:
      - /work/x-poster-a
      - /work/x-poster-b
      - /work/x-poster-c
    source_urls:
      - https://docs.x.com/x-api/fundamentals/rate-limits
---
# Recipe update proposal: social/x-posting v1.0.0 to v1.1.0

Status: pending. Review it with `forge recipes promote`. Forge reads only the front matter above; editing this text changes nothing.

## Diff
```diff
 known_limits:
+  - The X API free tier allows 17 posts per 24 hours per user.
```

## Evidence
- The X API free tier allows 17 posts per 24 hours per user. (must, platform) seen in 3 projects; sources: https://docs.x.com/x-api/fundamentals/rate-limits
~~~
(Hashes are examples.) `RenderProposalDiff` returns the `## Diff` block content: for each target that has additions,
in the order `checklist`, `known_limits`, a line ` <target>:` then one `+  - <text>` line per addition. The `Why` of
the review question is `Proposal file: <location>\n` + that diff. The approved `RECIPE.md` is `---\n` +
`encodeYAML(recipe)` + `---\n` + `recipe.Body`; S14's parser (S14 R02, R04, §4.3) reads it back with the new version.

### 4.6 Command
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge recipes promote` | none | `--from dir` (repeatable), `--min-runs n` (default 3), `--answers file`, `--json` | text summary below, or `RecipePromotionDTO` JSON | 0, 1, 2, 3, 10 |

Text summary, one line per item, in this order (lines with nothing to say are left out; the last line always prints):
```
Scanned 3 projects.
Skipped /work/old-bot: forge.lock pins no recipe
Marked stale: email/triage/v1.1.0
Held back email/triage: proposal email/triage/v1.2.0 is waiting for review
Created proposal social/x-posting/v1.1.0 with 1 addition (0 deferred): /work/x-poster-a/.forge/proposals/recipes/social/x-posting/v1.1.0.md
Approved social/x-posting/v1.1.0: wrote /work/x-poster-a/.forge/proposals/recipes/social/x-posting/v1.1.0/RECIPE.md
Rejected email/triage/v1.2.0
Left pending: none
```
`Left pending:` lists pending proposal ids joined by `, `, or `none`. `--from` values are made absolute with
`filepath.Abs` in the command (an `Abs` error → `ErrInvalidInput` field `from`). With `--json` the terminal prompter
writes to `command.ErrOrStderr()` so stdout holds only JSON.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/recipe_proposal.go | new | model | §4.1 model types and consts | internal/models/project_state.go |
| 2 | internal/apperrors/recipe_promotion_errors.go (+ `_test.go`) | new | errors | §4.2 (implicit ownership D16) | internal/apperrors/project_errors.go |
| 3 | internal/repositories/proposal_repository.go (+ `_test.go`) | new | repository | list/save proposals (strict decode, body rendered from the model), save approved recipe, locations, `RenderProposalDiff` | internal/repositories/project_repository.go |
| 4 | internal/repositories/proposal_repository_evidence.go (+ `_test.go`) | new | repository | `ProjectEvidenceRepository`, `OpenLocalFileStore` | internal/repositories/project_repository.go |
| 5 | internal/services/recipe_promotion_service_rules.go (+ `_test.go`) | new | service | pure helpers of §4.1 / §4.3 | internal/services/project_service_guards.go |
| 6 | internal/services/recipe_promotion_service_guards.go | new | service | request guard (R23), proposal-state guards (pending exists, approved unshipped) | internal/services/project_service_guards.go |
| 7 | internal/services/recipe_promotion_service.go | new | service | interface, constructor, `PromoteRecipes`, `DetectProposals` (scan, count, propose, stale marking) | internal/services/project_service.go |
| 8 | internal/services/recipe_promotion_service_review.go | new | service | `ReviewProposals`, approve/reject/later | internal/services/project_service.go |
| 9 | internal/services/recipe_promotion_service_test.go, `recipe_promotion_service_review_test.go` | new | test | §7 service rows; fakes (`scriptedPrompter`, `failingProposalRepository`) in the test files | internal/services/project_service_test.go |
| 10 | internal/dtos/recipe_promotion_dto.go | new | dto | §4.1 DTOs (Owns extension, Q06) | internal/dtos/project_status_dto.go |
| 11 | internal/mappers/recipe_promotion_mapper.go (+ `_test.go`) | new | mapper | `ToRecipePromotionDTO` (Owns extension, Q06) | internal/mappers/project_mapper.go |
| 12 | internal/cli/recipes_promote_command.go (+ `_test.go`) | new | cli | flags, prompter choice, Abs, print | internal/cli/init_command.go |
| 13 | docs/features/002-forge-v1/built/S60-recipe-promotion.md | new | docs | what was built | — |

Detection order inside `DetectProposals`: guard request (R23) → for each library recipe (`RecipeService.ListRecipes`)
list proposals and mark stale ones (R14) → scan projects in order (R01–R04, R24) → count (R05–R07) → per recipe
in id order: `GetRecipe`, filter (R08–R10), held-back check (R13), save (R11, R12). No file is written before every
project has been read (R02, R03 "write nothing" includes stale marking: stale marks are saved after the scan).
Each function stays ≤ 40 lines; counting uses a plain `map[string]map[string]*candidate` (recipe id → signature).

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | only the current project, `--min-runs 3` | nothing recurs; `Scanned 1 project.` then `Left pending: none`; no file written; exit 0 |
| E02 | `--from` given twice for the same folder, or equal to the current project | scanned once; `ProjectsScanned` counts it once |
| E03 | `--from /tmp/empty` (no `.forge/state.json`) | exit 3 `"/tmp/empty" is not a Forge project …`; no file written |
| E04 | `--min-runs 1` or `--min-runs 1001` | exit 2, field `min runs`; nothing read |
| E05 | a claims line is corrupt in a `--from` project | exit 1 `could not read research evidence in "<dir>": …`; `errors.As` finds `ErrResearchFileCorrupt`; no file written |
| E06 | forge.lock pins `social/x-posting` and `email/triage` | project skipped with `forge.lock pins 2 recipes; promotion needs exactly one` |
| E07 | the same claim twice in one project | counts as one run |
| E08 | claim `single_source`, or `verified` with `stale: true` | not counted |
| E09 | claim text already in the recipe's known limits with different case and punctuation | dropped (R09) |
| E10 | claim text of 501 characters, or containing `<script>` | dropped; info log with the signature only |
| E11 | 23 candidates for one recipe | proposal holds 20 (highest run count first, then signature); `DeferredCount` 3 |
| E12 | a pending proposal v1.1.0 exists and new candidates appear | no new file; held back `proposal social/x-posting/v1.1.0 is waiting for review` |
| E13 | rejected v1.1.0 exists; the same claim recurs again | dropped (R09); other new claims go into v1.2.0 |
| E14 | approved v1.1.0 exists, library still v1.0.0 | held back `approved proposal social/x-posting/v1.1.0 is not in this Forge build yet` |
| E15 | pending proposal's base hash differs from the library (new Forge build) | marked `stale` with `DecidedAt`; not asked; listed in `Marked stale:` |
| E16 | answer file has no entry for the proposal | answer `later` (default); file bytes unchanged; no RECIPE.md |
| E17 | answer `reject` with no reason entry | reason `rejected by reviewer` |
| E18 | terminal input ends during review | exit 10 (`ErrPromptInputClosed`); decisions already answered stay saved |
| E19 | saving RECIPE.md fails on approve | exit 1 `ErrSavingRecipeProposal` with the RECIPE.md path; proposal stays `pending` |
| E20 | saving the proposal fails after RECIPE.md was written | exit 1; the next approve rewrites the same RECIPE.md bytes and then saves `approved` |
| E21 | proposal file has `status: done` | exit 1 `recipe proposal "<path>" is not usable: status "done" is unknown` |
| E22 | proposal file at `…/x-posting/v1.1.0.md` has `id: social/x-posting/v1.2.0` | exit 1 `… id "social/x-posting/v1.2.0" does not match its path` |
| E23 | context cancelled before the second project | returns `context.Canceled`; nothing written |
| E24 | `--json` with the terminal prompter | questions on stderr; stdout parses as one JSON object; empty lists are `[]` |
| E25 | a project pins a recipe id not in this Forge build | skipped with `pinned recipe "<id>" is not in this Forge build` |
| E26 | library version v1.9.0 | next target v1.10.0 (integer compare, not text) |

## 7. Test plan (TDD order)
All service tests use `storage.NewMemoryFileStore()` stores (one per project folder, handed out by an `openFileStore`
func over a `map[string]*storage.MemoryFileStore`), `testutil.FixedClock()`, `testutil.DiscardLogger()`, claims from
S06's `testutil.NewTestClaim`, the real embedded library through S14's `NewRecipeService(NewRecipeRepository(
assets.RecipeFiles, assets.RecipeLibraryDirectory), …)`, and a `scriptedPrompter` (answers by question id, records the
questions) defined in the test file. Question ids: `promote:<proposal id>` and `reject_reason:<proposal id>`.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R21, R22 | unit | TestRecipePromotionErrorsKeepExitCodesAndCauses | internal/apperrors/recipe_promotion_errors_test.go | table: each error's exit code, error code, message; `errors.Is` through Unwrap |
| T02 | R05 | unit | TestNormalizeClaimTextKeepsLettersAndDigitsOnly | internal/services/recipe_promotion_service_rules_test.go | table: §4.3 examples, Unicode letters, empty text |
| T03 | R05 | unit | TestClaimSignatureIsSameForTextsThatDifferOnlyInCaseAndPunctuation | internal/services/recipe_promotion_service_rules_test.go | equal signatures; "17 posts" vs "100 posts" differ |
| T04 | R08 | unit | TestProposalTargetForMapsFacetsToRecipeSections | internal/services/recipe_promotion_service_rules_test.go | table over the six facets |
| T05 | R12 | unit | TestNextMinorVersionAndCompareUseIntegerParts | internal/services/recipe_promotion_service_rules_test.go | v1.0.0→v1.1.0, v1.9.0→v1.10.0, bad shape → exit 2 (E26) |
| T06 | R22 | unit | TestSaveAndListRecipeProposalsRoundTrip | internal/repositories/proposal_repository_test.go | saved file equals §4.5 example bytes (fixed hashes); listed back equal; sorted by target version |
| T07 | R22 | unit | TestListRecipeProposalsRejectsBrokenFiles | internal/repositories/proposal_repository_test.go | table: bad YAML, unknown key, schema 2, unknown status, unknown target, id/path mismatch, bad version, `base_hash: sha256:<hex>` (prefixed) or short hash, no additions (E21, E22) |
| T08 | R22 | unit | TestListRecipeProposalsReturnsEmptyListWhenFolderIsMissing | internal/repositories/proposal_repository_test.go | empty non-nil list |
| T09 | R16 | unit | TestSaveApprovedRecipeWritesAFileTheRecipeLibraryCanRead | internal/repositories/proposal_repository_test.go | file under a `fstest.MapFS` at `recipes/social/x-posting/RECIPE.md` loads with S14 `GetRecipe`, passes §4.3 rules, version v1.1.0, body unchanged |
| T10 | R21 | unit | TestProposalRepositoryReturnsStorageErrorsRaw | internal/repositories/proposal_repository_test.go | `testutil.FailingFileStore` → `errors.Is(err, testutil.ErrDiskFull)` for save, approved save, list |
| T11 | R02, R04 | unit | TestFindProjectEvidenceReadsClaimsAndPins | internal/repositories/proposal_repository_evidence_test.go | table: no state.json → nil,nil; no lock → `LockMissing`; lock + claims read |
| T12 | R03 | unit | TestFindProjectEvidenceReturnsCorruptClaimsErrorRaw | internal/repositories/proposal_repository_evidence_test.go | `errors.As` → S06 `ErrResearchFileCorrupt` |
| T13 | R23 | unit | TestDetectProposalsRejectsBadMinimumRunsAndBlankFrom | internal/services/recipe_promotion_service_test.go | table: 1, 1001, blank `from` → exit 2 with field; no store read (E04) |
| T14 | R01, R07, R11, R12 | unit | TestDetectProposalsCreatesAProposalForAClaimVerifiedInThreeProjects | internal/services/recipe_promotion_service_test.go | one pending proposal; base = library v1.0.0 and hash; target v1.1.0; addition fields, projects in scan order |
| T15 | R01 | unit | TestDetectProposalsScansARepeatedDirectoryOnce | internal/services/recipe_promotion_service_test.go | E02: `ProjectsScanned` and `RunCount` not inflated |
| T16 | R05, R06 | unit | TestDetectProposalsCountsOnlyVerifiedFreshClaimsOncePerProject | internal/services/recipe_promotion_service_test.go | E07, E08: two runs → no proposal |
| T17 | R02 | unit | TestDetectProposalsReturnsNotProjectForAFolderWithoutState | internal/services/recipe_promotion_service_test.go | exit 3; current store has no new file (E03) |
| T18 | R03 | unit | TestDetectProposalsWrapsEvidenceErrorsAndWritesNothing | internal/services/recipe_promotion_service_test.go | exit 1, directory in message, cause kept; no file (E05) |
| T19 | R04 | unit | TestDetectProposalsSkipsProjectsWithoutExactlyOnePinnedRecipe | internal/services/recipe_promotion_service_test.go | table: no lock, no pin, two pins, unknown recipe → §4.4 reasons (E06, E25) |
| T20 | R09, R10 | unit | TestDetectProposalsDropsKnownRejectedLongAndAngledClaims | internal/services/recipe_promotion_service_test.go | E09, E10, E13: dropped; log has no claim text |
| T21 | R08, R11 | unit | TestDetectProposalsCapsAdditionsAtTwentyAndReportsDeferred | internal/services/recipe_promotion_service_test.go | E11: 20 kept in order, deferred 3; targets by facet |
| T22 | R13 | unit | TestDetectProposalsHoldsBackRecipesWithPendingOrUnshippedApprovedProposals | internal/services/recipe_promotion_service_test.go | E12, E14: no new file; reasons exact |
| T23 | R12 | unit | TestDetectProposalsTargetsTheVersionAfterEveryExistingProposal | internal/services/recipe_promotion_service_test.go | rejected v1.1.0 exists → new v1.2.0 |
| T24 | R14 | unit | TestDetectProposalsMarksPendingProposalsWithAnOldBaseHashStale | internal/services/recipe_promotion_service_test.go | E15: status stale, `DecidedAt` = fixed time |
| T25 | R24 | unit | TestDetectProposalsStopsWhenTheContextIsCancelled | internal/services/recipe_promotion_service_test.go | E23: `errors.Is(err, context.Canceled)`; nothing written |
| T26 | R15, R16 | unit | TestReviewProposalsApproveWritesTheNewRecipeVersionThenMarksApproved | internal/services/recipe_promotion_service_review_test.go | question kind/options/default/Why; RECIPE.md written; proposal approved; decision location |
| T27 | R17 | unit | TestReviewProposalsRejectSavesTheReason | internal/services/recipe_promotion_service_review_test.go | given reason and default reason (E17) |
| T28 | R18 | unit | TestReviewProposalsLaterLeavesEveryFileUnchanged | internal/services/recipe_promotion_service_review_test.go | E16: proposal bytes equal, no RECIPE.md, decision pending |
| T29 | R19 | unit | TestReviewProposalsMarksProposalsForAChangedRecipeStaleWithoutAsking | internal/services/recipe_promotion_service_review_test.go | no question asked; stale |
| T30 | R20 | unit | TestReviewProposalsReturnsPrompterErrorAndKeepsEarlierDecisions | internal/services/recipe_promotion_service_review_test.go | E18: first approved stays approved; error unchanged |
| T31 | R21 | unit | TestReviewProposalsLeavesProposalPendingWhenRecipeSaveFails | internal/services/recipe_promotion_service_review_test.go | E19, E20 with `failingProposalRepository`; exit 1 |
| T32 | R27 | unit | TestPromoteRecipesNeverWritesOutsideTheProposalsFolder | internal/services/recipe_promotion_service_review_test.go | after detect + approve: every changed path in every memory store starts with `proposals/recipes/` in the current Forge store; project stores and lock bytes unchanged |
| T33 | R28 | unit | TestRecipePromotionLogsStatusChangesWithoutClaimText | internal/services/recipe_promotion_service_review_test.go | JSON log handler over a buffer: one info line per save/decision with id and status; no claim text |
| T34 | R25 | unit | TestToRecipePromotionDTOWritesEmptyListsAsArrays | internal/mappers/recipe_promotion_mapper_test.go | all fields mapped; `[]` not `null` |
| T35 | R25, R26 | command | TestRecipesPromoteCommandUsesTheAnswerFileAndPrintsTheSummary | internal/cli/recipes_promote_command_test.go | fake service records request (absolute `--from`, `--min-runs`) and an answer-file prompter; §4.6 lines |
| T36 | R25 | command | TestRecipesPromoteCommandPrintsJSONOnlyOnStdout | internal/cli/recipes_promote_command_test.go | E24: stdout is one JSON object; prompter output goes to stderr |
| T37 | R23, R20 | command | TestRecipesPromoteCommandExitsWithTheServiceErrorCode | internal/cli/recipes_promote_command_test.go | table: invalid input 2, not project 3, prompt closed 10; message once |
| T38 | R01, R11, R16 | e2e (handed to wire-wave-7) | TestUserCanPromoteARecurringClaimIntoANewRecipeVersion | tests/e2e/wave_07_e2e_test.go | three temp projects (init + claims.jsonl + forge.lock pinning social/x-posting); `forge recipes promote --from b --from c --answers approve.json` exits 0; RECIPE.md v1.1.0 exists; embedded `forge recipes show social/x-posting` still v1.0.0 |
| T39 | R18 | e2e (handed to wire-wave-7) | TestRecipesPromoteWithoutAnAnswerChangesNoRecipe | tests/e2e/wave_07_e2e_test.go | empty answers file → proposal pending, no RECIPE.md, exit 0 |

## 8. Out of scope
- Shipping an approved recipe into the Forge build (a maintainer copies `RECIPE.md` into `internal/assets/recipes/`
  and releases); project-local recipe overrides (S14 Q03); re-pinning projects to the new version (S56).
- Fuzzy or LLM-based claim matching; proposing new slots or body text; proposing a brand new recipe.
- A global cross-project claim store; Forge only reads the folders the user names.
- Wiring (S61): build `repositories.NewProposalRepository(app.FileStore)`,
  `repositories.NewProjectEvidenceRepository(repositories.OpenLocalFileStore)` and
  `services.NewRecipePromotionService(RecipePromotionDependencies{RecipeService: <S14 service>, ProposalRepository,
  ProjectEvidenceRepository, CurrentTime: time.Now, Logger}, RecipePromotionSettings{absolute Config.ProjectDirectory,
  absolute Config.ForgeDirectory})`; attach `newRecipesPromoteCommand(recipePromotionService)` under S14's `recipes`
  parent in `root_command.go`; add e2e rows T38–T39.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | What is a "run" for recurrence, and where do other runs come from? | One Forge project = one run; the user names other projects with `--from`; no global store |
| Q02 | How many runs make a claim "recur"? | `--min-runs` default 3, allowed 2–1000 |
| Q03 | Which recipe section gets a claim? | `platform` and `failure_modes` → `known_limits`; others → `checklist`; one pending proposal per recipe; rejected claims never re-proposed |
| Q04 | Where does an approved recipe go, given the library is embedded? | `proposals/recipes/<recipe id>/<version>/RECIPE.md` in the current Forge folder, for a maintainer to ship |
| Q05 | A project that pins two or more recipes: which recipe gets its claims? | None; the project is skipped with a reason |
| Q06 | The Owns cell has no `dtos` / `mappers` files, but a command must print a DTO (AGENTS.md §9). | Add the new files `internal/dtos/recipe_promotion_dto.go` and `internal/mappers/recipe_promotion_mapper.go(+_test)`; no other spec touches them; orchestrator to confirm the Owns extension |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/apperrors/... ./internal/repositories/... ./internal/services/... ./internal/mappers/... ./internal/cli/...
go test -run 'Promot|Proposal|ClaimSignature|NormalizeClaim|NextMinor|ProjectEvidence' ./internal/...
make verify
```

## 11. Research notes
- Minor bump for added entries; never edit a released version (`.work/S60/research.md` #1).
- Exact normalized signatures and a proposal file with a human gate, no fuzzy merges (#2, #3).
