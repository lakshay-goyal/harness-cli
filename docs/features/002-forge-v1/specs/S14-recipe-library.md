# S14 · Recipe library

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 2 · **Depends on:** S04
- **Requirements covered:** REQ-C06
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Forge has no domain knowledge. The only domain today is `project` (`internal/models/project_state.go:27`), and
there is no embedded asset, no recipe and no lock file (`06-context.md`, "Build and checks"). The PRD wants
"versioned markdown packages per domain and per connector, holding checklists, known limits, and test fixtures"
that "load on demand (progressive disclosure)" (PRD §6 Recipe skills, §5.2 skill-progressive-disclosure), a
`forge.lock` with "pinned recipe/connector versions" (PRD §7), and intake that starts with a recipe match that
"adds domain slots" (PRD §8 phase 0, §13 `matched recipe: social/x-posting@1.3`). The three worked examples
of PRD §12 (email follow-up, scheduled X posts, job search) are the first recipes. Intake (S25, S29), the
compiler (S34) and versioning (S56) all need this library, its matcher and the lock file.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | THE SYSTEM SHALL embed every `internal/assets/recipes/<domain>/<name>/RECIPE.md` file as `assets.RecipeFiles` and find recipes by walking that directory, with no hand-kept list. |
| R02 | WHEN a `RECIPE.md` is read THE SYSTEM SHALL split it into YAML front matter (between a first line `---` and the next line `---`) and a Markdown body (everything after the closing line), accepting `\n` and `\r\n` line ends. |
| R03 | IF a `RECIPE.md` has no opening `---` line, no closing `---` line, YAML that does not parse, a front-matter key the model does not know, or a repeated key THEN THE SYSTEM SHALL return `ErrRecipeInvalid` (exit 1) naming the recipe path and the reason; IF the library cannot be read at all THEN `ErrLoadingRecipes` (exit 1) keeping the cause. |
| R04 | IF a recipe's front-matter `id` differs from its directory path (`<domain>/<name>`) or two recipes have the same id THEN THE SYSTEM SHALL return `ErrRecipeInvalid` (exit 1). |
| R05 | IF a recipe breaks any content rule in §4.3 (schema version, id shape, version shape, blank title, description length or angle brackets, keywords, slots, checklist, known limits, blank body) THEN THE SYSTEM SHALL return `ErrRecipeInvalid` (exit 1) with the field and the reason. |
| R06 | WHEN `ListRecipes` is called THE SYSTEM SHALL return one `RecipeSummary` (id, version, title, description, keywords) per recipe, sorted by id, and SHALL NOT keep or return slots, checklist, known limits or body (progressive disclosure). |
| R07 | WHEN `GetRecipe(id)` is called with a known id THE SYSTEM SHALL return the full `Recipe`, including slots, checklist, known limits, body and `ContentHash` = the sha256 of the exact `RECIPE.md` bytes as 64 lowercase hex characters, with no prefix (the same form as S04 and S05 hashes). |
| R08 | IF the id given to `GetRecipe` or `PinRecipe` does not match `^[a-z0-9]+(-[a-z0-9]+)*/[a-z0-9]+(-[a-z0-9]+)*$` or is longer than 64 characters THEN THE SYSTEM SHALL return `ErrInvalidInput` (exit 2) for field `recipe id`. |
| R09 | IF the id is well formed but no recipe has it THEN THE SYSTEM SHALL return `ErrRecipeNotFound` (exit 3). |
| R10 | WHEN `MatchRecipe(goal)` is called THE SYSTEM SHALL split the goal and each keyword into lowercase words (runs of Unicode letters and digits), score each recipe as the sum of the word counts of its keywords whose words appear as a contiguous run in the goal's words, and return the summary of the one recipe with the highest score above 0. |
| R11 | IF no recipe scores above 0, or two or more recipes share the highest score, THEN `MatchRecipe` SHALL return `nil` and no error, and SHALL log the outcome at info level. |
| R12 | IF the goal is blank THEN `MatchRecipe` SHALL return `ErrInvalidInput` (exit 2) for field `goal`. |
| R13 | WHEN `PinRecipe(id, version)` is called for an embedded recipe at its embedded version THE SYSTEM SHALL write `forge.lock` in the project root with that recipe's `{id, version, hash}` in `recipes`, sorted by id, keeping every other entry (other recipes, `connectors`, `prompts`) unchanged, through an atomic write. |
| R14 | WHEN the lock already pins the same id at the same version and hash THEN `PinRecipe` SHALL return nil and SHALL NOT write the file. |
| R15 | IF the lock already pins the id at a different version or hash THEN `PinRecipe` SHALL return `ErrRecipeLockConflict` (exit 4) and SHALL NOT change the file. |
| R16 | IF the version is not of the form `vMAJOR.MINOR.PATCH` THEN `PinRecipe` SHALL return `ErrInvalidInput` (exit 2) for field `recipe version`; IF it is well formed but differs from the embedded version THEN `ErrRecipeVersionNotFound` (exit 3) naming the version this Forge build has. |
| R17 | IF `forge.lock` cannot be read or decoded (bad YAML, unknown key) THEN THE SYSTEM SHALL return `ErrLoadingLock` (exit 1) keeping the cause; IF its `schema_version` is not 1 THEN `ErrLockInvalid` (exit 1); IF saving fails THEN `ErrSavingLock` (exit 1) and the old file SHALL stay as it was. |
| R18 | WHEN the user runs `forge recipes list` THE SYSTEM SHALL print a table with columns `ID`, `VERSION`, `TITLE`, one row per recipe sorted by id, and exit 0; with `--json` it SHALL print the `RecipeListDTO` as indented JSON. |
| R19 | WHEN the user runs `forge recipes show <id>` THE SYSTEM SHALL print the recipe in the text layout of §4.6 and exit 0; with `--json` it SHALL print the `RecipeDetailDTO` as indented JSON; errors exit with the codes of R08 and R09. |
| R20 | THE SYSTEM SHALL ship exactly three embedded recipes, `email/lead-follow-up`, `jobs/job-search` and `social/x-posting`, with the content of §4.5; each SHALL pass every rule of §4.3, and each PRD §12 request SHALL match its own recipe. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Recipe files are `RECIPE.md`: YAML front matter + Markdown body, the shape of an Agent Skill's `SKILL.md`. Only the front matter is decoded for summaries; the body is read only by `GetRecipe`. | PRD §5.2 skill-progressive-disclosure; https://platform.claude.com/docs/en/agents-and-tools/agent-skills/overview (research #1) |
| D02 | Front matter and `forge.lock` are decoded with S02's `decodeYAMLStrict` (one document, unknown keys and repeated keys are errors) and `forge.lock` is written with S02's `encodeYAML` (2-space indent), only in `internal/repositories`. S14 never calls yaml.v3 directly. | decisions.md D01; 05-architecture.md §7; S02 §4 (`decodeYAMLStrict`, `encodeYAML`, `ErrEmptyYAMLDocument`); ADR 0003 |
| D03 | The recipe repository reads an `fs.FS` (`assets.RecipeFiles`, directory `assets.RecipeLibraryDirectory`), not a `FileStore`: recipes are read-only build assets. Tests pass a `testing/fstest.MapFS` with broken recipes. | 05-architecture.md §2 (`internal/assets/` is `//go:embed` only); research #2 |
| D04 | Recipes are discovered with `fs.WalkDir` (any file named `RECIPE.md`), so a later spec adds a recipe by adding a folder. | 05-architecture.md §3.8 (discovery by directory); research #2 |
| D05 | The repository derives the id from the directory and computes `ContentHash`; it rejects a front-matter id that differs (part of decoding the stored file, like a file name). | 06-contracts.md §5 S14 (`LockedItem.Hash`); research #3 |
| D06 | Versions use the program format `vMAJOR.MINOR.PATCH`; the three recipes start at `v1.0.0`. Display form is `<id>@<version>`. | 06-contracts.md §8; PRD §13 (`social/x-posting@1.3`); Q04 |
| D07 | Recipe content rules: id ≤ 64 characters, lowercase letters, digits and hyphens per segment; description non-blank, ≤ 1024 characters, no `<` or `>`. | https://platform.claude.com/docs/en/agents-and-tools/agent-skills/overview (research #1) |
| D08 | Recipe slot leverage must be 0–89, so the base slots autonomy (100), irreversible actions (95) and accounts (90) are still asked first. | PRD §8 phase 0 ("Ask the high-leverage ones first: autonomy, irreversible actions, accounts"); S25 §3 D05 |
| D09 | A slot's `intent_field` is empty or a dotted lowercase name (`^[a-z_]+(\.[a-z_]+)?$`). S14 checks the shape only; S25 owns the list of fields it can write. | 06-contracts.md §5 S14 (`IntentField string`); S25 §4.4 |
| D10 | Matching is keyword-based and deterministic (no model call). Keywords are stored already normalized (lowercase words joined by one space), so `follow-up` is written `follow up`. Whole-word runs only, so `3x` never matches `x`. | PRD §5.2 ("load only when the request matches"); 06-contracts.md §5 S14 (`MatchRecipe(goal)`) |
| D11 | A tie for the best score returns no match rather than picking one. | 05-architecture.md §8.1 (fail closed: unknown ≠ pass); Q01 |
| D12 | `forge.lock` is YAML (`schema_version: 1`) in the project root, written through `App.ProjectFileStore` with the atomic `WriteFile`; empty lists are written as `[]`. | 06-contracts.md §2 (`forge.lock` *(root)*, YAML `ForgeLock`); 06-contracts.md §5 S02 (`ProjectFileStore`); 05-architecture.md §7 |
| D13 | The lock hash is the 64 lowercase hex sha256 of the exact file bytes, with no prefix (the form S04, S05 and S27 use); a different pinned version or hash is a conflict (exit 4), never a silent replace. | https://go.dev/ref/mod (go.sum, research #3); 06-contracts.md §3 (exit 4 = conflict); S05 §4 (hash = 64 lowercase hex, no prefix); Q02 |
| D14 | Pinning is only for what this Forge build embeds: a version other than the embedded one is "not found" (exit 3). | 06-contracts.md §3 (exit 3 = missing artifact) |
| D15 | Every recipe file has `schema_version: 1` in its front matter. | 05-architecture.md §7 ("Every stored format has `schema_version`") |
| D16 | S14 owns no `requests` file, so the id, version and goal shape checks are service guards that return `ErrInvalidInput` via `validators`. | 08-workflow.md row S14 (Owns); `.claude/rules/errors-and-validation.md` |
| D17 | A broken embedded recipe is a build bug: `ErrRecipeInvalid` exits 1, and `ListRecipes` fails as a whole instead of skipping the broken file. | 05-architecture.md §8.1; 06-contracts.md §3 (exit 1 = bug) |
| D18 | Recipe content (checklists, limits, workflow bodies) restates PRD §12 and marks every platform limit as "re-verify at run time"; no numbers beyond those §12 gives. | PRD §12 ("Platform limits change, so Forge re-verifies them on every run instead of hardcoding them") |
| D19 | Match logs carry the recipe id, the outcome and the goal's word count, never the goal text (user text may hold anything, including secrets). | 05-architecture.md §8.3 |

## 4. Contracts
Refines 06-contracts.md §5 S14 (adds `SchemaVersion`, `ContentHash`, `RecipeSummary` fields, `ListRecipes`,
`GetRecipe`, `LockRepository`, errors, DTOs, `--json`). No name there is changed.

### 4.1 Go
```go
// internal/models/recipe.go
const CurrentRecipeSchemaVersion = 1

// RecipeSummary is what is known about a recipe before it is loaded (progressive disclosure).
type RecipeSummary struct {
    ID          string   `json:"id" yaml:"id"`
    Version     string   `json:"version" yaml:"version"`
    Title       string   `json:"title" yaml:"title"`
    Description string   `json:"description" yaml:"description"`
    Keywords    []string `json:"keywords" yaml:"keywords"`
}

// Recipe is one versioned domain package: front matter plus the Markdown body.
type Recipe struct {
    SchemaVersion int          `json:"schema_version" yaml:"schema_version"`
    ID            string       `json:"id" yaml:"id"`             // "social/x-posting" = its directory
    Version       string       `json:"version" yaml:"version"`   // "v1.0.0"
    Title         string       `json:"title" yaml:"title"`
    Description   string       `json:"description" yaml:"description"`
    Keywords      []string     `json:"keywords" yaml:"keywords"`
    Slots         []RecipeSlot `json:"slots" yaml:"slots"`
    Checklist     []string     `json:"checklist" yaml:"checklist"`
    KnownLimits   []string     `json:"known_limits" yaml:"known_limits"`
    Body          string       `json:"body" yaml:"-"`         // Markdown after the front matter
    ContentHash   string       `json:"content_hash" yaml:"-"` // 64 lowercase hex sha256 of the RECIPE.md bytes, no prefix
}

// RecipeSlot is one domain question a recipe adds to intake.
type RecipeSlot struct {
    ID          string   `json:"id" yaml:"id"`
    Question    string   `json:"question" yaml:"question"`
    Options     []string `json:"options" yaml:"options"`
    Default     string   `json:"default" yaml:"default"`
    Leverage    int      `json:"leverage" yaml:"leverage"` // higher asked first; 0–89 in recipes
    Required    bool     `json:"required" yaml:"required"`
    IntentField string   `json:"intent_field" yaml:"intent_field"` // "" = kept as an assumption only
}

// internal/models/forge_lock.go
const CurrentForgeLockSchemaVersion = 1

// ForgeLock pins the recipe, connector and prompt versions a workflow was built with.
type ForgeLock struct {
    SchemaVersion int          `json:"schema_version" yaml:"schema_version"`
    Recipes       []LockedItem `json:"recipes" yaml:"recipes"`
    Connectors    []LockedItem `json:"connectors" yaml:"connectors"`
    Prompts       []LockedItem `json:"prompts" yaml:"prompts"`
}
type LockedItem struct {
    ID      string `json:"id" yaml:"id"`
    Version string `json:"version" yaml:"version"`
    Hash    string `json:"hash" yaml:"hash"`
}

// internal/assets/recipe_assets.go
const RecipeLibraryDirectory = "recipes"
//go:embed recipes
var RecipeFiles embed.FS

// internal/repositories/recipe_repository.go
type RecipeRepository interface {
    ListRecipeSummaries() ([]models.RecipeSummary, error) // sorted by id; front matter only
    FindRecipe(id string) (*models.Recipe, error)         // (nil, nil) when the file does not exist
}
func NewRecipeRepository(recipeFiles fs.FS, libraryDirectory string) RecipeRepository

// internal/repositories/lock_repository.go
type LockRepository interface {
    LockExists() (bool, error)
    FindLock() (*models.ForgeLock, error)
    SaveLock(lock *models.ForgeLock) error
}
func NewLockRepository(projectFileStore storage.FileStore) LockRepository

// internal/services/recipe_service.go
type RecipeService interface {
    ListRecipes() ([]models.RecipeSummary, error)
    GetRecipe(id string) (*models.Recipe, error)
    MatchRecipe(goal string) (*models.RecipeSummary, error) // nil, nil = no single best match
    PinRecipe(id string, version string) error              // writes forge.lock
}
func NewRecipeService(recipeRepository repositories.RecipeRepository, lockRepository repositories.LockRepository, logger *slog.Logger) RecipeService

// internal/dtos/recipe_dto.go
type RecipeSummaryDTO struct { ID, Version, Title, Description string; Keywords []string }            // json: id, version, title, description, keywords
type RecipeListDTO struct { Recipes []RecipeSummaryDTO `json:"recipes"` }
type RecipeSlotDTO struct { ID, Question string; Options []string; Default string; Leverage int; Required bool; IntentField string } // json snake_case as the model
type RecipeDetailDTO struct { ID, Version, Title, Description string; Keywords []string; Slots []RecipeSlotDTO
    Checklist, KnownLimits []string; Body, ContentHash string }                                     // json: …, known_limits, body, content_hash

// internal/mappers/recipe_mapper.go
func ToRecipeListDTO(summaries []models.RecipeSummary) dtos.RecipeListDTO
func ToRecipeDetailDTO(recipe *models.Recipe) dtos.RecipeDetailDTO

// internal/cli/recipes_command.go
func newRecipesCommand(recipeService services.RecipeService) *cobra.Command // parent "recipes" with list + show
```

### 4.2 Errors (`internal/apperrors/recipe_errors.go`)
| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrRecipeNotFound` | ID | 3 | `recipe_not_found` | `recipe "<id>" not found (run "forge recipes list")` |
| `ErrRecipeVersionNotFound` | ID, Version, AvailableVersion | 3 | `recipe_version_not_found` | `recipe "<id>" has version <available> in this Forge build, not <version>` |
| `ErrRecipeInvalid` | Path, Field, Reason | 1 | `recipe_invalid` | `recipe library is broken: <path>: <field> <reason>` |
| `ErrLoadingRecipes` | Cause (Unwrap) | 1 | `loading_recipes_failed` | `could not read the recipe library: <cause>` |
| `ErrRecipeLockConflict` | ID, PinnedVersion, PinnedHash, RequestedVersion | 4 | `recipe_lock_conflict` | `forge.lock already pins "<id>" at <pinned version>; refusing to change it to <version>` |
| `ErrLoadingLock` | Cause (Unwrap) | 1 | `loading_lock_failed` | `could not read forge.lock: <cause>` |
| `ErrLockInvalid` | Reason | 1 | `lock_invalid` | `forge.lock is not usable: <reason>` |
| `ErrSavingLock` | Cause (Unwrap) | 1 | `saving_lock_failed` | `could not save forge.lock: <cause>` |

Shape errors reuse `ErrInvalidInput` (exit 2): fields `recipe id`, `recipe version`, `goal`.
The repository returns raw errors; the service wraps them: front-matter split, YAML and id-mismatch errors →
`ErrRecipeInvalid` (Field `front matter`, Reason = the raw error text); `fs` read errors → `ErrLoadingRecipes`.

### 4.3 Content rules (service guards, `recipe_service_guards.go`)
| field | rule | reason text |
|---|---|---|
| `schema_version` | equals 1 | `must be 1` |
| `id` | R08 pattern, ≤ 64 characters, unique in the library | `must look like domain/name` · `is used by two recipes` |
| `version` | `^v[0-9]+\.[0-9]+\.[0-9]+$` | `must look like v1.0.0` |
| `title` | not blank | `is required` |
| `description` | not blank, ≤ 1024 characters, no `<` or `>` | `is required` · `must be at most 1024 characters` · `must not contain < or >` |
| `keywords` | at least one; each equals its own normalized form (lowercase words joined by one space); no repeats | `need at least one entry` · `"<k>" must be lowercase words separated by single spaces` · `"<k>" is repeated` |
| `slots[i].id` | `^[a-z][a-z0-9_]*$`, unique in the recipe | `must be lowercase letters, digits and _` · `"<id>" is repeated` |
| `slots[i].question` | not blank | `is required` |
| `slots[i].default` | empty, or one of `options` when `options` is not empty | `must be one of the options` |
| `slots[i].leverage` | 0–89 (D08) | `must be between 0 and 89` |
| `slots[i].intent_field` | empty or `^[a-z_]+(\.[a-z_]+)?$` (D09) | `must be empty or a dotted lowercase name` |
| `checklist`, `known_limits` | at least one entry; no blank entry | `need at least one entry` · `has a blank entry` |
| body | not blank after trimming | `is required` |

`ListRecipes` checks only the summary fields (id, version, title, description, keywords, and id uniqueness);
the full set runs in `GetRecipe` and `PinRecipe`. A test (T05) runs the full set over every embedded recipe.

### 4.4 Files
`RECIPE.md` layout: `internal/assets/recipes/<domain>/<name>/RECIPE.md`. Front matter keys in this order:
`schema_version, id, version, title, description, keywords, slots, checklist, known_limits`.

`forge.lock` (project root, `FORGE_PROJECT_DIR`), after `PinRecipe("social/x-posting", "v1.0.0")` on a project without a lock:
```yaml
schema_version: 1
recipes:
  - id: social/x-posting
    version: v1.0.0
    hash: 9b1f0c4e2d7a8b3c5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d
connectors: []
prompts: []
```
(The hash shown is an example; the real one is computed from the file bytes. Indentation is 2 spaces, from S02's `encodeYAML`.)

### 4.5 The three embedded recipes (R20)
Each body has exactly these headings, in order: a level-1 heading with the recipe title, `## When this recipe fits`,
`## Research to re-verify on every run`, `## Ideal workflow`, `## Key verification`. The bullets below are the
body content (from PRD §12); the builder writes them as Markdown lists. In the YAML, quote any list item that
contains `: ` (as the email checklist does), or yaml.v3 reads it as a map.

**`internal/assets/recipes/social/x-posting/RECIPE.md`**
```yaml
schema_version: 1
id: social/x-posting
version: v1.0.0
title: Scheduled posts to X
description: Post items from a content calendar to X on a schedule, within the account tier's limits and X's automation rules. Use when the goal is to publish, schedule or queue posts on X (Twitter).
keywords: [x, twitter, tweet, tweets, post, posts, posting, content calendar, social media]
slots:
  - {id: account_tier, question: "Which X API access tier does the posting account have?", options: [free, basic, pro, not sure], default: not sure, leverage: 85, required: true, intent_field: ""}
  - {id: calendar_source, question: "Where does the content calendar live?", options: [google sheets, csv file, notion, other], default: "", leverage: 80, required: true, intent_field: ""}
  - {id: canary_runs, question: "For how many first runs should you approve each post before it runs on its own?", options: [], default: "10", leverage: 75, required: false, intent_field: canary_runs}
  - {id: voice_guide, question: "Where can Forge read your voice and style rules for posts?", options: [], default: none, leverage: 40, required: false, intent_field: ""}
checklist:
  - Bind rate_limit to a verified claim from X's current official API docs for the account tier.
  - Check X's current automation rules; never post duplicate or substantially similar content.
  - Draft to the character limit of the contract's account tier.
  - Guard against near-duplicates of posts from the last 30 days, broken links and banned terms.
  - Publish with an idempotency key and back off on HTTP 429.
  - Keep a buffer queue and a human kill switch; avoid identical cadence across accounts.
known_limits:
  - X API access tiers, prices and posting limits change; Forge re-verifies them on every run and never hardcodes them.
  - Character limits differ by account type.
  - Post performance numbers depend on what the account's API tier allows Forge to read.
```
Body bullets — fits: "post my content calendar to X three times a day". Research: X API access is tiered and paid,
with posting limits that differ by tier (read the current official docs at run time and bind rate_limit to that
claim); X's automation rules prohibit duplicate or substantially similar content and spammy behaviour; character
limits differ by account type; keep a buffer queue, avoid identical cadence across accounts, keep a human kill
switch. Ideal workflow: schedule trigger in the user's timezone → read the next queued row → LLM adapts it to the
platform's length and voice rubric → guard: no near-duplicate in 30 days, links resolve, banned terms → approval
for the first 10 runs (L2) → publish with idempotency and backoff on 429 → record the post id; weekly performance
digest. Key verification: a 7-day simulation yields exactly 15 posts on weekdays and 0 on weekends; the
near-duplicate guard catches 100% of seeded paraphrases; the voice rubric pass rate is at least 0.9 across k=5 samples.

**`internal/assets/recipes/email/lead-follow-up/RECIPE.md`**
```yaml
schema_version: 1
id: email/lead-follow-up
version: v1.0.0
title: Follow-up emails to leads
description: Send a follow-up email to each lead a set number of days after first contact, and stop when the lead replies or unsubscribes. Use when the goal is follow-up, outreach or sequence emails to leads from a sheet or CRM.
keywords: [email, emails, follow up, followup, lead, leads, outreach, sequence, cold email]
slots:
  - {id: consent_basis, question: "How did these leads agree to hear from you?", options: [opted in, existing customers, other, not sure], default: "", leverage: 88, required: true, intent_field: ""}
  - {id: list_source, question: "Where do the leads live?", options: [google sheets, csv file, crm, other], default: "", leverage: 86, required: true, intent_field: ""}
  - {id: sending_mailbox, question: "Which mailbox sends the follow-ups?", options: [], default: "", leverage: 84, required: true, intent_field: ""}
  - {id: follow_up_delay_days, question: "How many days after first contact should the follow-up go out?", options: [], default: "3", leverage: 70, required: true, intent_field: ""}
  - {id: physical_address, question: "Which postal address goes in the email footer?", options: [], default: "", leverage: 65, required: true, intent_field: ""}
  - {id: daily_send_cap, question: "What is the most follow-ups it may send per day?", options: [], default: "", leverage: 60, required: false, intent_field: ""}
checklist:
  - Bulk senders to Gmail and Yahoo need SPF, DKIM and DMARC, one-click unsubscribe (RFC 8058) and a low spam-complaint rate; re-check the current rules at run time.
  - CAN-SPAM (US) needs a physical address and honoured opt-outs; GDPR and PECR consent rules apply to EU and UK recipients.
  - Stop the sequence when the lead replies.
  - Ramp sending volume up gradually on new domains or mailboxes.
  - "Guard every draft: suppression list, personalization tokens filled, unsubscribe link present."
  - Send with an idempotency key of lead_id + step.
known_limits:
  - Mailbox provider rules and complaint-rate ceilings change; Forge re-verifies them on every run.
  - Reply detection needs read access to the sending inbox.
  - Forge does not warm up new domains or mailboxes for you.
```
Body bullets — fits: "send follow-up emails to leads in my sheet 3 days after first contact". Research: the
first two checklist items (Google states 0.3% as the complaint-rate ceiling; re-check at run time); practitioners
warn to ramp volume gradually; stopping on reply is the most common failure in naive sequences. Ideal workflow:
daily schedule → read leads where last_contact + 3d ≤ today and status is not replied or unsubscribed → gap node:
check the inbox for replies since last contact, then update the status → LLM drafts the follow-up from the thread
context → guard: suppression list, personalization tokens filled, unsubscribe link present → human approval (L1)
or a send cap per day (L2) → send with idempotency key lead_id + step → update the sheet; notify on bounces.
Key verification: the ledger has no email to any lead whose fixture thread has a reply; a fault injected after
send leaves no duplicate; a mutation test with an unfilled `{{first_name}}` is caught by the guard.

**`internal/assets/recipes/jobs/job-search/RECIPE.md`**
```yaml
schema_version: 1
id: jobs/job-search
version: v1.0.0
title: Job search assistant (draft and approve)
description: Find postings from permitted feeds, score them against your preferences, draft tailored applications for your approval and remind you to follow up. Use when the goal is a job search, job hunt or applying to jobs.
keywords: [job, jobs, job search, job searching, job hunt, apply, applies, application, applications, resume, cover letter]
slots:
  - {id: submission_mode, question: "How should applications be submitted?", options: [draft and approve], default: draft and approve, leverage: 89, required: true, intent_field: ""}
  - {id: job_feeds, question: "Which permitted sources should it read postings from?", options: [email job alerts, rss feeds, ats public job feeds, official job board api], default: "", leverage: 86, required: true, intent_field: ""}
  - {id: hard_preferences, question: "What must every job have, such as role, location, salary floor or visa support?", options: [], default: "", leverage: 84, required: true, intent_field: ""}
  - {id: resume_source, question: "Where is your current resume?", options: [], default: "", leverage: 80, required: true, intent_field: ""}
  - {id: daily_top_n, question: "How many top matches should the morning digest show?", options: [], default: "", leverage: 70, required: true, intent_field: ""}
  - {id: soft_preferences, question: "What would you like but can live without?", options: [], default: none, leverage: 50, required: false, intent_field: ""}
  - {id: follow_up_days, question: "After how many days should it remind you to follow up on an application?", options: [], default: "7", leverage: 45, required: false, intent_field: ""}
checklist:
  - Never scrape or automate a platform whose terms forbid it (for example LinkedIn's User Agreement); use official APIs, RSS or email job alerts and ATS public job feeds where their terms allow.
  - Auto-submit is a must gap; the workflow drafts and the user approves and submits.
  - Deduplicate postings by canonical company and title.
  - Every cover letter cites specifics that really come from the posting.
  - Track applications and remind the user to follow up.
known_limits:
  - Platform terms change; Forge re-checks the terms of every feed on every run.
  - Forge never submits an application; the user does.
  - Fit scores depend on the preferences the user gives.
```
Body bullets — fits: "build me a job-searching agent that applies for me". Research: major platforms' terms
prohibit scraping and automated activity, prefer permitted feeds; recruiters report mass auto-applications hurt
candidates, so "auto-submit" becomes "draft + approve" (a must gap); tracking and follow-up timing are worth
automating. Ideal workflow (agent-kind root): daily ingest from permitted feeds → deduplicate by canonical company
and title → LLM scores fit against hard preferences (deterministic filter) and soft preferences (rubric) → for the
top N, tailor resume bullets and draft a cover letter citing posting specifics → morning digest with approve and
skip → on approval, open the application link with the drafts ready (the user submits) → tracker plus follow-up
reminder at day 7. Key verification: SC1 hard-preference precision ≥ 0.8 against labelled fixture postings; no
duplicates across 30 simulated days; the cover-letter judge confirms 2+ specifics come from the posting; 0
submissions in the ledger without an approval event.

### 4.6 Commands
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge recipes list` | none | `--json` | table `ID  VERSION  TITLE` (tabwriter, 2-space padding), one row per recipe sorted by id; `--json`: `{"recipes":[{"id":…,"version":…,"title":…,"description":…,"keywords":[…]}]}` | 0, 1 |
| `forge recipes show` | `<id>` (exactly one) | `--json` | text below; `--json`: `RecipeDetailDTO` | 0, 1, 2, 3 |
| `forge recipes` | none | — | Cobra help listing `list` and `show` | 0 |

`show` text layout:
```
Recipe:       social/x-posting@v1.0.0
Title:        Scheduled posts to X
Description:  Post items from a content calendar to X …
Keywords:     x, twitter, tweet, tweets, post, posts, posting, content calendar, social media
Hash:         <64 lowercase hex>
Slots:
  - account_tier (required, leverage 85): Which X API access tier does the posting account have? [free | basic | pro | not sure] default: not sure
  - canary_runs (optional, leverage 75, fills canary_runs): For how many first runs … default: 10
Checklist:
  - Bind rate_limit to a verified claim …
Known limits:
  - X API access tiers, prices and posting limits change; …

<body, unchanged>
```
A slot without options omits `[…]`; a slot without a default omits `default: …`; `fills <field>` appears only when
`intent_field` is set. Output goes to `command.OutOrStdout()`.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/recipe.go | new | model | `CurrentRecipeSchemaVersion`, `RecipeSummary`, `Recipe`, `RecipeSlot` | internal/models/project_state.go |
| 2 | internal/models/forge_lock.go | new | model | `CurrentForgeLockSchemaVersion`, `ForgeLock`, `LockedItem` | internal/models/project_state.go |
| 3 | internal/apperrors/recipe_errors.go | new | errors | the eight errors of §4.2 | internal/apperrors/project_errors.go |
| 4 | internal/assets/recipes/{social/x-posting,email/lead-follow-up,jobs/job-search}/RECIPE.md | new | asset | §4.5 content | — |
| 5 | internal/assets/recipe_assets.go | new | asset | `RecipeLibraryDirectory`, `//go:embed recipes` `RecipeFiles` | S02's `internal/assets` doc file |
| 6 | internal/repositories/recipe_repository.go | new | repository | `splitFrontMatter`, `decodeRecipeFrontMatter` (S02 `decodeYAMLStrict`), `recipeIDFromPath`, `hashRecipeBytes`, `ListRecipeSummaries` (WalkDir, sort), `FindRecipe` (`fs.ErrNotExist` → nil, nil) | internal/repositories/project_repository.go |
| 7 | internal/repositories/recipe_repository_test.go | new | test | T01–T04 on `fstest.MapFS` | internal/repositories/project_repository_test.go |
| 8 | internal/repositories/lock_repository.go | new | repository | `forgeLockFileName = "forge.lock"`, S02 `decodeYAMLStrict`, S02 `encodeYAML` + `WriteFile` | internal/repositories/project_repository.go |
| 9 | internal/repositories/lock_repository_test.go | new | test | T15–T16 | internal/repositories/project_repository_test.go |
| 10 | internal/services/recipe_service_guards.go | new | service | §4.3 guards, one small function per rule, plus `guardRecipeIDShape`, `guardRecipeVersionShape`, `guardLockSchemaVersion`, `guardPinDoesNotConflict` | internal/services/project_service_guards.go |
| 11 | internal/services/recipe_service_matcher.go | new | service | `splitIntoWords`, `normalizeKeyword`, `containsWordRun`, `scoreRecipe`, `pickBestRecipe` | — |
| 12 | internal/services/recipe_service.go | new | service | interface, `recipeService`, `NewRecipeService`, `ListRecipes`, `GetRecipe`, `MatchRecipe`, `PinRecipe` (load or start lock → guard → upsert sorted → save → log); every failure is logged with `logger.Error` and returned as the typed error | internal/services/project_service.go |
| 13 | internal/services/recipe_service_test.go | new | test | T05–T14, T17–T23 | internal/services/project_service_test.go |
| 14 | internal/dtos/recipe_dto.go | new | dto | §4.1 DTOs | internal/dtos/project_status_dto.go |
| 15 | internal/mappers/recipe_mapper.go | new | mapper | `ToRecipeListDTO`, `ToRecipeDetailDTO` (copies slices, nil → empty) | internal/mappers/project_mapper.go |
| 16 | internal/mappers/recipe_mapper_test.go | new | test | T24 | internal/mappers/project_mapper_test.go |
| 17 | internal/cli/recipes_command.go | new | cli | `newRecipesCommand`, `newRecipesListCommand`, `newRecipesShowCommand`, `printRecipeDetail` | internal/cli/init_command.go |
| 18 | internal/cli/recipes_command_test.go | new | test | T25–T30 via `runCommandForTest`, service on `assets.RecipeFiles` + `storage.NewMemoryFileStore()` | internal/cli/cli_test.go |
| 19 | docs/features/002-forge-v1/built/S14-recipe-library.md | new | docs | what was built | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | file has no first `---` line, or no closing `---` | `ErrRecipeInvalid`, field `front matter`, exit 1 |
| E02 | front matter with CRLF line ends | parses like LF |
| E03 | unknown key `author:` or a key given twice | `ErrRecipeInvalid` (the strict-decode / duplicate-key error text from `decodeYAMLStrict`); empty front matter (`---` then `---`) gives `ErrEmptyYAMLDocument` → `ErrRecipeInvalid` |
| E04 | `id: social/x` in folder `social/x-posting` | `ErrRecipeInvalid` naming both |
| E05 | two summaries with the same id (from a fake repository; the real one cannot produce it because of E04) | `ListRecipes` returns `ErrRecipeInvalid`, field `id`, reason `is used by two recipes` |
| E06 | `version: 1.0` | `ErrRecipeInvalid`, field `version` |
| E07 | slot default `maybe` with options `[yes, no]` | `ErrRecipeInvalid`, field `slots[0].default` |
| E08 | slot leverage 90 or -1 | `ErrRecipeInvalid`, field `slots[i].leverage` |
| E09 | keyword `Follow-Up` | `ErrRecipeInvalid`, field `keywords` |
| E10 | description with `<b>` or 1025 characters | `ErrRecipeInvalid`, field `description` |
| E11 | `forge recipes show social/unknown` | stderr `Error: recipe "social/unknown" not found (run "forge recipes list")`, exit 3 |
| E12 | `forge recipes show ../etc` or `Social/X` or a 65-character id | exit 2, field `recipe id`; the file system is never touched |
| E13 | `MatchRecipe("")` or `"   "` | `ErrInvalidInput` field `goal`, exit 2 |
| E14 | goal `"post my content calendar to X 3x a day"` | `social/x-posting` (`3x` is one word and does not count as `x`) |
| E15 | goal `"email me job alerts"` (email 1, job 1) | tie → nil, info log `recipe match ambiguous` |
| E16 | goal `"water my plants"` | nil, info log `no recipe matched` |
| E17 | goal with accents or capitals `"Envoyer des EMAILS de suivi"` | words lowercased (`emails` matches) |
| E18 | `PinRecipe` twice with the same args | second call: nil, `forge.lock` bytes unchanged, no write |
| E19 | lock pins `social/x-posting` at `v0.9.0` | `ErrRecipeLockConflict`, exit 4, file unchanged |
| E20 | `PinRecipe("social/x-posting", "v2.0.0")` | `ErrRecipeVersionNotFound`, exit 3, message names `v1.0.0` |
| E21 | lock with `schema_version: 2`, an unknown key, or broken YAML | `ErrLockInvalid` / `ErrLoadingLock`, exit 1, file unchanged |
| E22 | lock write fails (`testutil.FailingFileStore`) | `ErrSavingLock`, exit 1, logged, cause kept |
| E23 | lock has `connectors` and `prompts` entries | kept byte-for-byte equal after decode/encode of the same values |
| E24 | `forge recipes list extra` | Cobra usage error (`cobra.NoArgs`), non-zero exit, nothing on stdout |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R02, R06 | unit | TestListRecipeSummariesReadsFrontMatterOnlySortedByID | internal/repositories/recipe_repository_test.go | MapFS with two recipes (one with CRLF, E02) → two summaries in id order |
| T02 | R03, R04 | unit | TestRecipeRepositoryRejectsBrokenFrontMatter | internal/repositories/recipe_repository_test.go | table: E01, E03, E04 → error each |
| T03 | R07 | unit | TestFindRecipeReturnsBodyAndContentHash | internal/repositories/recipe_repository_test.go | body text after the closing line; hash = 64 lowercase hex of the bytes, no `sha256:` prefix |
| T04 | R09 | unit | TestFindRecipeReturnsNilWhenTheFileIsMissing | internal/repositories/recipe_repository_test.go | (nil, nil) |
| T05 | R01, R20, R05 | unit | TestEmbeddedRecipesPassEveryContentRule | internal/services/recipe_service_test.go | real `assets.RecipeFiles`: exactly the three ids; `GetRecipe` on each returns no error; each body has the five headings of §4.5 |
| T06 | R05 | unit | TestGetRecipeRejectsRecipesThatBreakContentRules | internal/services/recipe_service_test.go | table over §4.3 rows (E06–E10, blank body, blank checklist entry, repeated slot id, bad intent_field) → `ErrRecipeInvalid` with the field |
| T07 | R04, R03 | unit | TestListRecipesFailsWholeWhenTwoRecipesShareAnID | internal/services/recipe_service_test.go | fake repository returning duplicate ids → `ErrRecipeInvalid`; a repository read error → `ErrLoadingRecipes` with `errors.Unwrap` |
| T08 | R06 | unit | TestListRecipesReturnsSummariesWithoutBodies | internal/services/recipe_service_test.go | three summaries; type has no body field (compile) and ids sorted |
| T09 | R08, R09 | unit | TestGetRecipeChecksIDShapeThenExistence | internal/services/recipe_service_test.go | table: E12 → `ErrInvalidInput` (repository never called, counted by fake); `social/unknown` → `ErrRecipeNotFound` |
| T10 | R10, R20 | unit | TestMatchRecipeFindsTheRecipeForEachWorkedExample | internal/services/recipe_service_test.go | the three PRD §12 requests → their recipe ids; E14, E17 |
| T11 | R10 | unit | TestSplitIntoWordsAndContainsWordRun | internal/services/recipe_service_test.go | table: punctuation, hyphens, digits, Unicode, `3x` ≠ `x`, multi-word run found only when contiguous |
| T12 | R11 | unit | TestMatchRecipeReturnsNilOnTieOrNoMatch | internal/services/recipe_service_test.go | E15, E16 |
| T13 | R12 | unit | TestMatchRecipeWithBlankGoalReturnsInvalidInput | internal/services/recipe_service_test.go | E13 |
| T14 | R13 | unit | TestPinRecipeWritesSortedLockKeepingOtherEntries | internal/services/recipe_service_test.go | memory store with a lock holding `jobs/job-search` and a connector → after pin: two recipes sorted, connector kept (E23), hash equals `GetRecipe(...).ContentHash` |
| T15 | R13 | unit | TestLockRepositoryRoundTripsTheLockFile | internal/repositories/lock_repository_test.go | save → find equal; file text equals the §4.4 example shape (2-space indent) with `[]` for empty lists |
| T16 | R17 | unit | TestLockRepositoryRejectsUnknownKeysAndBrokenYAML | internal/repositories/lock_repository_test.go | error for each |
| T17 | R14 | unit | TestPinRecipeTwiceLeavesTheLockUnchanged | internal/services/recipe_service_test.go | E18: second call does not write (fake store counts writes) |
| T18 | R15 | unit | TestPinRecipeAtOtherPinnedVersionReturnsLockConflict | internal/services/recipe_service_test.go | E19, and a same-version different-hash lock; exit 4; bytes unchanged |
| T19 | R16 | unit | TestPinRecipeRejectsBadAndUnknownVersions | internal/services/recipe_service_test.go | `1.0`, `v1` → `ErrInvalidInput`; E20 → `ErrRecipeVersionNotFound` with available version |
| T20 | R17 | unit | TestPinRecipeWithUnusableLockReturnsLoadOrInvalidError | internal/services/recipe_service_test.go | E21 table: schema 2 → `ErrLockInvalid`; broken YAML → `ErrLoadingLock`; file unchanged |
| T21 | R17 | unit | TestPinRecipeReturnsSavingErrorWhenStorageFails | internal/services/recipe_service_test.go | E22 with `testutil.FailingFileStore` |
| T22 | R09 | unit | TestPinRecipeForUnknownRecipeReturnsNotFound | internal/services/recipe_service_test.go | no lock file created |
| T23 | R11 | unit | TestMatchRecipeLogsTheOutcome | internal/services/recipe_service_test.go | logger on a buffer: `recipe matched`, `recipe match ambiguous`, `no recipe matched` with `goal_words` count, never the goal text |
| T24 | R06, R07 | unit | TestRecipeMappersCopyEveryField | internal/mappers/recipe_mapper_test.go | list and detail DTOs equal the model values; nil slices → empty |
| T25 | R18 | command | TestRecipesListPrintsTableSortedByID | internal/cli/recipes_command_test.go | stdout header + three rows in order; exit 0 |
| T26 | R18 | command | TestRecipesListJSONPrintsRecipeListDTO | internal/cli/recipes_command_test.go | `json.Unmarshal` into `RecipeListDTO`; three entries |
| T27 | R19 | command | TestRecipesShowPrintsTheFullRecipe | internal/cli/recipes_command_test.go | `social/x-posting`: first line `Recipe:       social/x-posting@v1.0.0`, slot line for `account_tier` exactly as §4.6, body heading present |
| T28 | R19 | command | TestRecipesShowJSONPrintsRecipeDetailDTO | internal/cli/recipes_command_test.go | slots, checklist, known_limits, content_hash present |
| T29 | R19, R09 | command | TestRecipesShowUnknownIDExitsNotFound | internal/cli/recipes_command_test.go | E11: exit 3, stderr message, empty stdout |
| T30 | R19, R08 | command | TestRecipesShowBadIDExitsInvalidInput | internal/cli/recipes_command_test.go | E12: exit 2; and E24 for `list extra` |
| T31 | R18, R19 | e2e (handed to wire-wave-2) | TestUserCanListAndShowRecipes | tests/e2e/wave_02_e2e_test.go (S20) | real binary: `forge recipes list` exit 0 with the three ids; `forge recipes show jobs/job-search` exit 0 shows `draft and approve`; `forge recipes show nope/nope` exit 3 |

## 8. Out of scope
- Wiring (S20 wire-wave-2): build `repositories.NewRecipeRepository(assets.RecipeFiles, assets.RecipeLibraryDirectory)`,
  `repositories.NewLockRepository(App.ProjectFileStore)`, `services.NewRecipeService(recipeRepository, lockRepository, logger)`;
  register `newRecipesCommand(recipeService)` in `root_command.go`; add T31.
- Calling `MatchRecipe` / `PinRecipe` during intake and writing `RecipeID` into the intent (S29); merging recipe slots (S25).
- Connector and prompt entries in `forge.lock` (S34 and later); updating a pinned version (S56); recipe promotion
  proposals (S60); project-local recipe overrides; community recipes (PRD §16 open question); the other seven
  recipes of milestone M4 (PRD §17).
- Test fixtures inside recipe folders (PRD §6 mentions them; no consumer exists yet).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | When two recipes tie for the best score, should Forge pick one or ask? | Return no match; the interviewer proceeds with base slots only (D11) |
| Q02 | Should `PinRecipe` update a lock that pins an older version of the same recipe? | No; conflict, exit 4 (D13). S56 owns updates |
| Q03 | Should a project be able to override or add recipes in `.forge/recipes/`? | No; embedded library only |
| Q04 | Which version do the first recipes carry (the PRD transcript shows `@1.3`)? | `v1.0.0` for all three (D06) |
| Q05 | Should recipes carry test fixtures (PRD §6) now? | Not yet; out of scope until a consumer exists |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/repositories/... ./internal/services/... ./internal/mappers/... ./internal/cli/...
go test -run 'Recipe|Lock' -count=1 ./internal/...
make verify
```

## 11. Research notes
- Progressive disclosure: summaries = front matter only, body on load; description ≤ 1024 chars, no angle brackets → D01, D07. See `.work/S14/research.md` #1.
- Directory discovery with `fs.WalkDir`; `RECIPE.md` never starts with `.` or `_` (embed skips those) → D03, D04. See #2.
- Lock entries pin version plus content hash; a mismatch is a hard conflict, never a silent overwrite → D13. See #3.
