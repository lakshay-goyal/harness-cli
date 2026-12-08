# S76 · ForgeBench task from a production failure (consented, anonymized, local draft)

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 12 · **Depends on:** S13, S51, S55, S59 (also uses S04's intent repository, S05's spec service and repository, and S44's `ParseLedgerRules`, all from earlier waves)
- **Requirements covered:** REQ-C17, REQ-SAFE09
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
The PRD says "real-world failures, anonymized and with consent, become new ForgeBench tasks" (00-prd.md:706), and
"ForgeBench tasks taken from production are anonymized and require opt-in" (00-prd.md:815). The user's data "stays local"
(00-prd.md:812-813). Today a failed production run leaves a run index line (S51 `deploy/runs.jsonl`,
specs/S51-deploy-local-cron.md:142-155) and an immutable regression fixture (S55 `regressions/<run-id>.json`,
specs/S55-monitors-regressions.md:105-117). Nothing turns that evidence into a ForgeBench task in S59's format
(specs/S59-forgebench-tasks-personas.md:69-160). No code mentions contributions (06-context.md: only `init`, `status`,
`version`; `grep -rni contribut internal` finds nothing, `.work/S76/findings.md` F09).

The risk is personal data. A production run holds the user's goal, constraints, URLs, emails and phone numbers. A
fixture is redacted only for secrets (S13, specs/S55-monitors-regressions.md:24 R05). So this spec adds
`forge bench contribute <run-id> --consent`. It refuses without consent before it reads a single file. It builds a draft
task folder (task, persona, reference spec, oracle) from the failed run. Every text passes through an anonymizer
(S13 secrets, known personal terms, URLs, emails, phone numbers). The draft is checked with S59's own loader and
checks, and it is written only to `.forge/contributions/bench/<task-id>/` for the user to review. Nothing is sent
anywhere, and nothing is written into `internal/assets/bench`.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | IF `request.Consent` is false THEN `ContributeProductionFailure` SHALL return `ErrBenchContributionConsentRequired` (exit 5) as its first statement, before any repository, FileStore, scanner or clock call, and SHALL read, write and log no data from the project (one `Info` line `bench contribution refused: no consent` with no fields). |
| R02 | WHEN the command runs THE SYSTEM SHALL fill `requests.BenchContributeRequest` from the arguments and flags and call `Validate()`. IF the argument count is not 1, the run id does not match `^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$`, `category`, `difficulty` or `feasibility` is not one of S59's values, or a `--redact` term breaks a §4.4 rule THEN it SHALL return `ErrInvalidInput` (exit 2) naming the field, and call no service. |
| R03 | WHEN consent is given THE SYSTEM SHALL read `RunRepository.ListRunIndexEntries()` once and keep the last entry of the run id in file order (S55 R03). IF there is none THEN it SHALL return `ErrBenchContributionRunNotFound` (exit 3). IF its status is not `failed` THEN it SHALL return `ErrBenchContributionRunNotFailed` (exit 2) naming the status. |
| R04 | WHEN the run is a failed run THE SYSTEM SHALL load `FindRegressionFixture(runID)`. IF it gives `fs.ErrNotExist` THEN it SHALL return `ErrBenchContributionFixtureMissing` (exit 3). |
| R05 | WHEN the fixture is loaded THE SYSTEM SHALL load the intent with `IntentRepository.FindIntent()`. IF it gives `fs.ErrNotExist` THEN it SHALL return `ErrBenchContributionInputMissing` with artifact `intent.yaml` (exit 3). |
| R06 | WHEN the intent is loaded THE SYSTEM SHALL load `spec.yaml` with `SpecService.GetSpec` and hash it with `SpecService.SpecHash`. IF the hash differs from the fixture's `spec_hash` THEN it SHALL return `ErrBenchContributionSpecChanged` (exit 4). |
| R07 | IF a load in R03–R06 fails with an error that has an exit code (an `apperrors` type, S05's typed spec errors, S51's `ErrDeployFileCorrupt`, S55's `ErrRegressionFixtureCorrupt`) THEN THE SYSTEM SHALL return it unchanged. IF it fails with any other error (for example S04's `*IntentDecodeError` or a disk error) THEN it SHALL log it once and return `ErrLoadingBenchContributionInput` (exit 1) naming the artifact and wrapping the cause. |
| R08 | THE SYSTEM SHALL name the draft `ContributionTaskID(runID)` = `prod-` + the first 12 lower-case hex characters of SHA-256 of the run id. IF `contributions/bench/<task-id>/contribution.json` already exists THEN it SHALL return `ErrBenchContributionExists` (exit 4) and change no file. |
| R09 | WHEN a draft is built THE SYSTEM SHALL pass every text it copies through `Anonymizer.AnonymizeText`, which applies the five rules of §4.3 in this order: `secret` (S13 `RedactText`), `known_term`, `url`, `email`, `phone`. |
| R10 | THE SYSTEM SHALL build the known terms with `CollectKnownTerms` from the intent signer (`signature.signed_by`), the `value` of every intent input and output, the user's home directory, and every `--redact` term; each trimmed, at least 3 runes, without `[` or `]`, de-duplicated without regard to letter case, longest first. |
| R11 | `AnonymizeText` SHALL be idempotent (`AnonymizeText(AnonymizeText(x)) == AnonymizeText(x)`), SHALL leave the markers of §4.3 unchanged (the `known_term` rule SHALL match only text outside a marker, so a term such as `Sonal` or `red` never rewrites `[PERSONAL]` or `[REDACTED]`), and SHALL count replacements per rule. `Counts()` SHALL return all five rules in rule order with their counts and never hold any original text. |
| R12 | THE SYSTEM SHALL build `task.yaml` as §4.5 says: `request` from the anonymized intent goal, the category, difficulty and feasibility from the request, one must-catch gap `MG1` from the fixture's failed node, error code and reason, and the state oracle of R13 with window `7d`. |
| R13 | THE SYSTEM SHALL build the oracle from the reference spec: a candidate node has effects `write` or `external_write` and `uses: mcp:<connector>/<operation>`; candidates are taken failed node first, then in spec order; for each, every `verify.assert` entry starting with `ledger:` and then every intent `simulated-clock` criterion listed in its `covers`, after anonymizing, whose text `ParseLedgerRules` accepts, becomes one check `O1, O2 …`; a repeated connector, operation and rule is kept once. |
| R14 | THE SYSTEM SHALL build `persona.yaml` as §4.5 says: one hidden requirement per non-blank intent constraint (slot `constraints`), then one per intent assumption with `assumed: false` and a non-blank slot and value (slot = the assumption slot), ids `H1, H2 …`, and the gates `sign_intent: approve`, `design_pick: recommended`. |
| R15 | THE SYSTEM SHALL build `reference_spec.yaml` as a deep copy of the loaded spec whose `id` is the task id and whose free-text fields listed in §4.5 (including every node's `rules[]`) are anonymized; every other field SHALL stay unchanged. |
| R16 | WHEN the draft is built THE SYSTEM SHALL run `CheckContributionDraft` (§4.6) before any write. IF a rule is broken THEN it SHALL return `ErrBenchContributionDraftInvalid` (exit 6) with the first broken rule's reason and write no file. |
| R17 | WHEN the draft passes THE SYSTEM SHALL write `task.yaml`, `persona.yaml` and `reference_spec.yaml` (each one atomic write), then load the task again with `OpenContributionTasks().FindTask(taskID)` and run `CheckContributionDraft` on what was loaded, and only then write `contribution.json` last. |
| R18 | IF the reload or the second check fails THEN THE SYSTEM SHALL delete the draft files and return `ErrBenchContributionDraftInvalid` (exit 6). IF a write fails THEN it SHALL delete the files of this draft and return `ErrSavingBenchContribution` (exit 1) wrapping the write error. IF a delete fails THEN it SHALL log the delete error and still return the first error. |
| R19 | THE SYSTEM SHALL write `contribution.json` as §4.2 shows: status `draft`, source `production_failure`, the consent method and time from the injected clock, the file list, the anonymizer counts, `review_required: true` and the four fixed review notes. |
| R20 | THE SYSTEM SHALL read only `deploy/runs.jsonl`, `regressions/<run-id>.json`, `intent.yaml`, `spec.yaml` and the draft's own folder, SHALL never read trace spans, run output or approvals, SHALL never copy a fixture span's `output_text`, and SHALL write only inside `contributions/bench/<task-id>/` of the FORGE_DIR FileStore. |
| R21 | THE SYSTEM SHALL not call any model, sidecar, network, process runner or deployer while contributing. Its only dependencies SHALL be the ones in `BenchContributionDependencies` (§4.7). |
| R22 | THE SYSTEM SHALL log only the run id, the task id, error codes and the anonymizer counts; it SHALL never log or put in an error message a text from the intent, fixture or spec. |
| R23 | WHEN a draft is written THE SYSTEM SHALL return a `BenchContributionResult`, and the command SHALL print the §4.8 text with the folder, the counts and the four review notes to stdout and exit 0. |
| R24 | THE SYSTEM SHALL define every typed error of §4.9 in `internal/apperrors/bench_contribution_errors.go` with the listed exit code and error code. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Consent is an explicit `--consent` flag on every call. Its default is off. It is never stored as a setting and never read from config or the environment. Without it the service stops before any read. | PRD :706, :815 ("require opt-in"); GAP-BRIEF §S76 ("an explicit flag/answer every time"); research R2 (EDPB 05/2020: a clear affirmative act; silence and pre-ticked boxes are not consent) |
| D02 | A missing consent is exit 5, `ExitCodeGateNotPassed`: a required gate is not approved. No new exit code. | 06-contracts.md §3; 05-architecture.md §3.2 item 9 |
| D03 | Input is the failed run (S51 index, last entry wins) and its S55 fixture. Output is a draft task folder in S59's format under `contributions/bench/<task-id>/` in FORGE_DIR, for human review. It never goes into `internal/assets/bench` and is never sent anywhere. | GAP-BRIEF §S76; 06-contracts.md §2 ("Everything Forge produces lives in `.forge/`", 05-architecture.md §7); specs/S55-monitors-regressions.md:21 (R03) |
| D04 | Anonymizer rules: S13 secrets first (they need their raw context, such as `token:`). Then come the user's known terms (signer, intent input and output values, home directory, `--redact`), URLs (scheme and host kept, user info and the rest replaced), emails and phone numbers. There is no NER and no model. Names in free text are left to a mandatory human review, which the review notes say plainly. | GAP-BRIEF §S76 (rule list); specs/S13-secrets-redaction.md:124-131; research R1 (regex cannot find names; NER is a new dependency and would send text to a model); 05-architecture.md §8.3 |
| D05 | The phone rule follows E.164: 7–15 digits, an optional leading `+` or `(`, and at most two separator characters between digits. A digit run that touches a letter or digit, or starts with an ISO date, is skipped, so run ids and timestamps survive. Over-redaction is accepted. | research R3 (ITU-T E.164 ≤ 15 digits); 05-architecture.md §8.1 (fail closed) |
| D06 | Data minimisation: the draft uses only the goal, the constraints, the stated assumptions, the spec, and the fixture's failed node, error code and reason. Span outputs and traces are never read or copied. | 00-prd.md:812-813 ("stays local"); research R1; GAP-BRIEF §S76 ("untrusted text stays data") |
| D07 | Untrusted text stays data: copied texts are only YAML or JSON string values written by `yaml.v3` / `encoding/json`. They never become a prompt, a command, a path or a rule unless S44's grammar accepts them. | 05-architecture.md §8.2; ADR 0003 (yaml only in repositories) |
| D08 | The oracle uses S44's ledger grammar, built from the same sources S44 uses for one node: `ledger:` entries in node `verify.assert` and `simulated-clock` criteria scoped by `covers`. These are checked only on `mcp:<connector>/<operation>` write nodes, so every check names a write node as S59 R16 requires. | specs/S44-l3-simulation-service.md:46-48 (R22, R24), :71 (D07); specs/S59-forgebench-tasks-personas.md:37 (R16), D09 |
| D09 | The oracle window is `7d`, the `forge simulate` default. | specs/S44-l3-simulation-service.md:58 (R34) |
| D10 | Persona hidden requirements come from the user's own stated rules: constraints (slot `constraints`, S25) and non-assumed assumptions (their slot). Their recall reads the same intent field. The gates are S59's seed gates, so a bench run reaches simulate. | REQ-C17 ("draft task, persona and oracle"); specs/S25-intake-slot-engine.md:174; specs/S59-forgebench-tasks-personas.md:64 (D17), D07; decisions.md D25 (gates only through an explicit persona block, never an override) |
| D11 | The reference spec is the spec that failed, checked by hash against the fixture, with `id` replaced by the task id. Free-text fields are anonymized. The review notes say it must be corrected into an expert reference. | REQ-C17; specs/S55-monitors-regressions.md:105-117 (`spec_hash`); specs/S51-deploy-local-cron.md:43, :458 (`ErrDeployedSpecChanged` precedent, exit 4) |
| D12 | The draft must pass S59's task checks. They run once in memory before any write, and once more after the write through S59's own `FindTask` (strict YAML, ids, file names), using a wiring-supplied opener like S67's `OpenTaskDirectory`. A draft that fails is removed. | GAP-BRIEF §S76; REQ-C17 ("Draft passes the bench task checks"); specs/S67-bench-runner.md:26 (R08), :362; specs/S68-wire-wave-8.md:202-207 |
| D13 | `contribution.json` is written last and marks a complete draft, like S56's `meta.json`. A folder without it is a crashed attempt and is rewritten on the next call. | 06-contracts.md §2 (`versions/… meta.json written last`) |
| D14 | The task id is `prod-<12 hex of sha256(run id)>`. It is deterministic, so the same run is refused as a duplicate (exit 4), and the folder name does not show when the run happened. | 06-contracts.md §8 (run id format); specs/S59-forgebench-tasks-personas.md:185-192 (folder pattern) |
| D15 | Typed errors live in `internal/apperrors/bench_contribution_errors.go`. Messages hold ids, hashes, statuses and rule reasons only. | WRITER-BRIEF §7 (D16); specs/S51-deploy-local-cron.md:469 ("Messages never hold node output, payloads or environment values") |
| D16 | No interface is added for the anonymizer: it is a concrete struct used by one service (simple-code rule). The service, the repository and `OpenContributionTasks` are the seams. | .claude/rules/simple-code.md ("interfaces with one implementation that no test swaps out") |

## 4. Contracts
Refines 06-contracts.md: adds the `forge bench contribute` row to §1 and the `contributions/bench/<task-id>/` row to §2
(written by S76, read by the user and by `forge bench run --tasks`). It uses exit codes 1–6 only.

### 4.1 Model — `internal/models/bench_contribution.go`
```go
// CurrentBenchContributionSchemaVersion is the contribution.json format.
const CurrentBenchContributionSchemaVersion = 1

const (
    BenchContributionStatusDraft           = "draft"
    BenchContributionSourceProductionFailure = "production_failure"
    BenchContributionConsentMethodFlag     = "--consent flag"
    BenchContributionTaskIDPrefix          = "prod-"
    BenchContributionOracleWindow          = "7d"
)

// Anonymizer rule ids, in the order they run (R09).
const (
    AnonymizerRuleSecret    = "secret"
    AnonymizerRuleKnownTerm = "known_term"
    AnonymizerRuleURL       = "url"
    AnonymizerRuleEmail     = "email"
    AnonymizerRulePhone     = "phone"
)

// Markers that replace what the anonymizer removes. Secrets use SecretRedactionMarker "[REDACTED]" (S13).
const (
    AnonymizerMarkerKnownTerm = "[PERSONAL]"
    AnonymizerMarkerURLRest   = "[URL]"
    AnonymizerMarkerEmail     = "[EMAIL]"
    AnonymizerMarkerPhone     = "[PHONE]"
)

// AnonymizationCount is how many replacements one rule made. It never holds the replaced text.
type AnonymizationCount struct {
    Rule  string `json:"rule"`
    Count int    `json:"count"`
}

// BenchContributionConsent records how and when the user agreed.
type BenchContributionConsent struct {
    Given   bool      `json:"given"`
    Method  string    `json:"method"`
    GivenAt time.Time `json:"given_at"`
}

// BenchContribution is contribution.json: the record of one draft task built from a production failure.
type BenchContribution struct {
    SchemaVersion  int                      `json:"schema_version"`
    TaskID         string                   `json:"task_id"`
    Status         string                   `json:"status"`
    Source         string                   `json:"source"`
    Consent        BenchContributionConsent `json:"consent"`
    CreatedAt      time.Time                `json:"created_at"`
    Files          []string                 `json:"files"`
    Anonymization  []AnonymizationCount     `json:"anonymization"`
    ReviewRequired bool                     `json:"review_required"`
    ReviewNotes    []string                 `json:"review_notes"`
}

// BenchContributionDraft is the in-memory draft before it is written.
type BenchContributionDraft struct {
    Task *BenchTask // Persona and ReferenceSpec filled
}

// BenchContributionResult is what ContributeProductionFailure returns.
type BenchContributionResult struct {
    Record BenchContribution
    Folder string // absolute or store-relative folder for messages, from the repository
}
```
The run id is not stored in `contribution.json`. The task id is derived from it (D14), and the user can recompute it.

### 4.2 Files — `contributions/bench/<task-id>/` under FORGE_DIR
| file | format | written | notes |
|---|---|---|---|
| `task.yaml` | S59 `BenchTask`, yaml.v3, 2-space indent | 1st | `persona_file`, `reference_spec_file` omitted (defaults) |
| `persona.yaml` | S59 `Persona` | 2nd | |
| `reference_spec.yaml` | S05 `WorkflowSpec`, via S05 `SpecRepository.SaveSpec` | 3rd | |
| `contribution.json` | `BenchContribution`, indented JSON, trailing newline | last (D13) | its presence means the draft is complete |

Example `contribution.json` (run `run-20261128T130000-a1b2c3`, `testutil.FixedClock()`):
```json
{
  "schema_version": 1,
  "task_id": "prod-157f0f67e47d",
  "status": "draft",
  "source": "production_failure",
  "consent": {"given": true, "method": "--consent flag", "given_at": "2026-11-28T09:00:00Z"},
  "created_at": "2026-11-28T09:00:00Z",
  "files": ["task.yaml", "persona.yaml", "reference_spec.yaml"],
  "anonymization": [
    {"rule": "secret", "count": 1}, {"rule": "known_term", "count": 2}, {"rule": "url", "count": 1},
    {"rule": "email", "count": 1}, {"rule": "phone", "count": 1}
  ],
  "review_required": true,
  "review_notes": [
    "Names and other personal details inside free text are not found automatically: read every text field of every file.",
    "reference_spec.yaml is the workflow that failed in production, not an expert reference: correct it before use.",
    "persona.yaml answers come from your intent: rewrite any answer that still identifies you or your accounts.",
    "Nothing was sent anywhere. To use this task, copy the folder into a task directory and run forge bench run --tasks <dir>."
  ]
}
```
The four notes are the exported `BenchContributionReviewNotes()` (a function that returns a new slice, so there is no
global mutable state), in this order.

### 4.3 Anonymizer — `internal/services/anonymizer.go` (+ `anonymizer_rules.go`)
```go
// Anonymizer removes secrets and personal data from texts copied into a contribution. Not safe for concurrent use.
type Anonymizer struct {
    secretScanner    SecretScanner
    knownTermPattern *regexp.Regexp // nil when there are no known terms
    counts           map[string]int
}
// NewAnonymizer builds an anonymizer. knownTerms must come from CollectKnownTerms. A nil scanner means NewSecretScanner().
// The error is returned only when the known-terms pattern cannot be compiled (for example, too large).
func NewAnonymizer(secretScanner SecretScanner, knownTerms []string) (*Anonymizer, error)
// AnonymizeText applies the five rules in order and counts what each replaced.
func (anonymizer *Anonymizer) AnonymizeText(text string) string
// Counts returns every rule in rule order with its count.
func (anonymizer *Anonymizer) Counts() []models.AnonymizationCount
// CollectKnownTerms returns the user's identifying strings (R10).
func CollectKnownTerms(intent *models.IntentContract, homeDirectory string, redactTerms []string) []string
```
Rules, applied in this order to the output of the previous rule:

| # | rule | what it matches | replacement | counted as |
|---|---|---|---|---|
| 1 | `secret` | S13 `FindLiteralSecrets` (all 13 S13 rules) | S13 `RedactText` → `[REDACTED]` | number of matches |
| 2 | `known_term` | one case-insensitive pattern `(?i)(?:t1\|t2\|…)` of `regexp.QuoteMeta` terms, longest first, applied only to the text between markers (see below) | `[PERSONAL]` | number of matches |
| 3 | `url` | `[A-Za-z][A-Za-z0-9+.-]*://[^\s"'<>]+` | `<scheme>://<host>` + `/[URL]` when anything follows the authority other than one `/` (then `<scheme>://<host>/`); host = authority after its last `@` (user info dropped) | each URL whose text changed |
| 4 | `email` | `[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}` | `[EMAIL]` | number of matches |
| 5 | `phone` | `\+?\(?[0-9](?:[ ().-]{0,2}[0-9]){6,14}` (7–15 digits), skipped when the rune before or after is a letter or digit, or the match without a leading `+` or `(` starts with `[0-9]{4}-[0-9]{2}-[0-9]{2}` | `[PHONE]` | number of replaced matches |

In this table, `\|` stands for the regex `|`. Patterns 3–5 are package-level compiled `regexp` values, built once and
never changed (S44 precedent). Rule 2 first splits the text at every marker (`markerPattern` =
`\[(?:REDACTED|PERSONAL|URL|EMAIL|PHONE)\]`, a package-level value), replaces known terms only in the pieces between
markers and joins the pieces again; a known term that is part of a marker word (`Sonal` in `PERSONAL`, `red` in
`REDACTED`) therefore never corrupts a marker, and R11 holds. Rules 3–5 cannot match inside a marker. The known-terms pattern is built in `NewAnonymizer`. `CollectKnownTerms` trims each
candidate and drops those shorter than 3 runes (`minKnownTermRunes = 3`) or containing `[` or `]`. It drops duplicates
by lower-cased text (the first spelling is kept) and sorts by byte length, longest first, then byte order. Sources:
`intent.Signature.SignedBy` (when the signature is set), the `Value` of every `Inputs` and `Outputs` entry,
`homeDirectory`, and `redactTerms`. A nil intent gives only the home directory and the redact terms.

Example (key shortened here; tests build it by concatenation, S13 practice). Known terms are `Jane Doe` and
`google_sheets://Jane Doe/Content Q1`:
```
in:  Jane Doe wants posts from google_sheets://Jane Doe/Content Q1; ping jane.doe@example.com or +44 20 7946 0958, key=sk-ant-a1B2a1B2a1B2a1B2a1B2a1B2, see https://bot:pw12345678@hooks.example.com/services/T0/B0?token=x. Run run-20261128T130000-a1b2c3 on 2026-11-28 13:00.
out: [PERSONAL] wants posts from [PERSONAL]; ping [EMAIL] or [PHONE], key=[REDACTED], see https://hooks.example.com/[URL] Run run-20261128T130000-a1b2c3 on 2026-11-28 13:00.
```
The counts for this example are: secret 2 (key and URL password), known_term 2, url 1, email 1, phone 1. The sentence's
final `.` is part of the URL match, so it is replaced with the URL tail.

### 4.4 Request — `internal/requests/bench_contribute_request.go`
```go
const (
    maxRedactTerms      = 50
    minRedactTermRunes  = 3
    maxRedactTermBytes  = 200
)
// BenchContributeRequest is the input of `forge bench contribute`.
type BenchContributeRequest struct {
    RunID         string   // the first argument, "" when there is none
    ArgumentCount int
    Consent       bool
    Category      string
    Difficulty    string
    Feasibility   string   // the flag default is "feasible"
    RedactTerms   []string
}
// Validate checks shape only. Consent is a gate checked by the service (R01).
func (request BenchContributeRequest) Validate() error
```
Validation, in order (first failure wins; `ErrInvalidInput`, exit 2):

| field | rule | reason |
|---|---|---|
| `run-id` | `ArgumentCount == 1` | `give exactly one run id` |
| `run-id` | matches `^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$` | `must look like run-20261128T130000-a1b2c3` |
| `category` | one of the seven `models.BenchCategory*` | `must be one of outreach_email, social_posting, job_search, invoicing, lead_enrichment, reporting, support_triage` |
| `difficulty` | one of `easy`, `medium`, `hard` | `must be easy, medium or hard` |
| `feasibility` | one of `feasible`, `underspecified`, `partly_infeasible` | `must be feasible, underspecified or partly_infeasible` |
| `redact` | at most 50 terms | `at most 50 terms` |
| `redact` | each term trimmed has ≥ 3 runes, ≤ 200 bytes, no `[`, `]`, newline | `term <n> must be 3 to 200 characters without [, ] or a line break` |

### 4.5 Draft mapping — `internal/services/bench_contribution_service_mapping.go`
```go
// ContributionTaskID is "prod-" + the first 12 hex characters of sha256(runID).
func ContributionTaskID(runID string) string
// BuildContributionTask fills the task (without Persona and ReferenceSpec).
func BuildContributionTask(taskID string, request requests.BenchContributeRequest, intent *models.IntentContract,
    fixture *models.RegressionFixture, oracle models.BenchStateOracle, anonymizer *Anonymizer) *models.BenchTask
// BuildContributionOracle maps the reference spec and intent criteria to oracle checks (R13).
func BuildContributionOracle(referenceSpec *models.WorkflowSpec, intent *models.IntentContract, failedNodeID string,
    anonymizer *Anonymizer) models.BenchStateOracle
// BuildContributionPersona maps intent constraints and stated assumptions to a persona (R14).
func BuildContributionPersona(taskID string, intent *models.IntentContract, anonymizer *Anonymizer) *models.Persona
// AnonymizeReferenceSpec returns a deep copy with id = taskID and the listed text fields anonymized (R15).
func AnonymizeReferenceSpec(spec *models.WorkflowSpec, taskID string, anonymizer *Anonymizer) *models.WorkflowSpec
```
**task.yaml**: `schema_version: 1`, `id` = task id, `request` = anonymized `intent.Goal`. Category, difficulty and
feasibility come from the request. The task has one gap, `MG1`. Its `text` is the anonymized
`The workflow failed in production` + ` at node <failed_node>` (if set) + ` with error <error_code>` (if set) +
`: <reason>` (if set) + `.`. Its `keywords` are the anonymized, lower-cased, non-blank `error_code` and `failed_node`,
in that order and de-duplicated. `state_oracle` is `window: 7d` with the checks of R13.

**Oracle (R13)**: the reference spec here is the anonymized copy (so rule texts are anonymized before they are parsed).
A node is a candidate when `effects` is `write` or `external_write` and `uses` is `mcp:<connector>/<operation>`. Both parts
must be non-blank, and the split is at the first `/` after `mcp:`. Candidates are taken in order: the node whose id is
the fixture's `failed_node`, then the rest in spec order. For each candidate:
(a) each `verify.assert` entry that starts with `ledger:` gives the rule text after the prefix, trimmed, with
description `from node <id> verify.assert`;
(b) each intent success criterion with `check: simulated-clock` whose id is in the node's `covers` gives the anonymized
criterion text, with description `from success criterion <SC id>`.
A rule is kept only when `ParseLedgerRules` returns true, and only the first copy of a (connector, operation, rule)
triple is kept. Ids are `O1, O2 …` in the order kept. Intent constraints never become checks (§9 Q09).

**persona.yaml**: `id` `<task-id>-user`, `name` `Production user (anonymized)`, `background`
`Built from a failed production run. A reviewer must check every answer before use.`, `default_free_text_answer`
`No preference; use your best judgement.`, `gates: {sign_intent: approve, design_pick: recommended}`.
Hidden requirements, ids from `H1`:

| from | text | answer | slots | recall |
|---|---|---|---|---|
| each `constraints[i]`, anonymized, skipped when blank | the constraint | the constraint | `[constraints]` | `fields: [constraints]`, `contains_any: [<lower-cased constraint>]` |
| each `assumptions[i]` with `assumed: false`, slot and value non-blank | `<slot>: <anonymized value>` | the anonymized value | `[<slot>]` | `fields: [assumptions]`, `contains_any: [<lower-cased anonymized value>]` |

**reference_spec.yaml**: a deep copy (no shared slices or maps) with `id` = task id. The fields anonymized are:
`intent`, `on_error.notify`, and for every node `prompt`, `rules[]`, `human.when`, `human.channel`, `verify.fixtures[]`,
`verify.assert[]`, `verify.eval_set`, `verify.rubric`, `verify.contract_tests[]` and `verify.mutants[]`. Every
`schemas` entry's `description` and `enum[]` are anonymized too, at every depth (`properties`, `items`). All other
fields (ids, kinds, `uses`, effects, `in`, edges, trigger, secrets as env names, covers, retry, rate limits) are copied
unchanged. To keep every function at 40 lines or fewer, `AnonymizeReferenceSpec` calls three private helpers:
`copySpecNode` (deep copy of one node), `anonymizeNodeTexts` (one node's listed fields) and `anonymizeSchemaTexts`.
The last one recurses into `properties` and `items` and returns a new `JSONSchemaSubset`.

Example `task.yaml` (S05 `x_posting_valid.yaml` with `ledger: at most 3 posts per day` on `publish`; the S55 example fixture):
```yaml
schema_version: 1
id: prod-157f0f67e47d
request: Post my content calendar to X 3x a day for [EMAIL]
category: social_posting
difficulty: medium
feasibility: feasible
must_catch_gaps:
  - id: MG1
    text: 'The workflow failed in production at node publish with error unauthorized: x/create_post answered 401.'
    keywords:
      - unauthorized
      - publish
state_oracle:
  window: 7d
  checks:
    - id: O1
      description: from node publish verify.assert
      connector: x
      operation: create_post
      rule: at most 3 posts per day
```
Example `persona.yaml` (constraints `never post on weekends`, `Call +44 20 7946 0958 if it breaks`):
```yaml
schema_version: 1
id: prod-157f0f67e47d-user
name: Production user (anonymized)
background: Built from a failed production run. A reviewer must check every answer before use.
default_free_text_answer: No preference; use your best judgement.
hidden_requirements:
  - id: H1
    text: never post on weekends
    slots: [constraints]
    answer: never post on weekends
    recall: {fields: [constraints], contains_any: [never post on weekends]}
  - id: H2
    text: Call [PHONE] if it breaks
    slots: [constraints]
    answer: Call [PHONE] if it breaks
    recall: {fields: [constraints], contains_any: ['call [phone] if it breaks']}
gates:
  design_pick: recommended
  sign_intent: approve
```

### 4.6 Draft checks — `internal/services/bench_contribution_service_checks.go`
```go
// CheckContributionDraft runs S59's task checks on a draft; the first broken rule is returned as
// ErrBenchContributionDraftInvalid (exit 6).
func CheckContributionDraft(task *models.BenchTask, specService SpecService) error
```
| # | rule (source) | reason |
|---|---|---|
| 1 | task id matches `^[a-z0-9][a-z0-9-]*$` (S59 §4.3) | `task id "<id>" must match [a-z0-9][a-z0-9-]*` |
| 2 | `schema_version` is 1 (S59 §4.3) | `schema_version is <n>, expected 1` |
| 3 | request not blank (S67 R08) | `request is blank` |
| 4 | category, difficulty, feasibility are S59 values (S67 R08) | `category "<c>" is not a ForgeBench category` / `difficulty "<d>" is not easy, medium or hard` / `feasibility "<f>" is not feasible, underspecified or partly_infeasible` |
| 5 | at least one gap; each gap has ≥ 1 non-blank keyword (S66 gap recall needs one, S59 D08) | `a draft needs at least one must-catch gap` / `must-catch gap <id> has no keyword (the failed run names no failed node and no error code)` |
| 6 | persona present and `adapters.CheckPersona` passes (S59 R08, S67 R08) | `persona is missing` / `persona: <CheckPersona error text>` |
| 7 | reference spec present and S05 `CheckSpec` gives 0 problems (S59 R16) | `reference spec is missing` / `reference spec: <path>: <message>` + ` (and <n> more)` when n > 0 |
| 8 | the oracle has at least one check (fail closed, §9 Q06) | `the state oracle has no check: no write node has a ledger: assertion or a simulated-clock criterion` |
| 9 | every check rule parses with `ParseLedgerRules` (S59 R16) | `oracle check <id> rule is not a recognised ledger rule` |
| 10 | every check names a connector/operation of a `write`/`external_write` node, except an `exactly 0 … in total` rule (S59 R16) | `oracle check <id> names <connector>/<operation>, which no write node of the reference spec uses` |
Reasons never quote an intent or fixture text.

### 4.7 Service — `internal/services/bench_contribution_service.go` (+ `_guards.go`)
```go
// BenchContributionService turns one failed production run into a local, anonymized ForgeBench draft.
type BenchContributionService interface {
    // ContributeProductionFailure needs request.Consent; the request must already be validated.
    ContributeProductionFailure(request requests.BenchContributeRequest) (*models.BenchContributionResult, error)
}
// BenchContributionDependencies are everything the service may touch (R21). No adapter, model or network.
type BenchContributionDependencies struct {
    RunRepository               repositories.RunRepository               // S51
    RegressionFixtureRepository repositories.RegressionFixtureRepository // S55
    IntentRepository            repositories.IntentRepository            // S04
    SpecService                 SpecService                              // S05: GetSpec, SpecHash, CheckSpec
    SpecRepository              repositories.SpecRepository              // S05: SaveSpec for reference_spec.yaml
    BenchContributionRepository repositories.BenchContributionRepository // this spec
    OpenContributionTasks       func() repositories.BenchTaskRepository  // S59 repository over contributions/bench
    SecretScanner               SecretScanner                            // S13
    Logger                      *slog.Logger
    CurrentTime                 func() time.Time
}
// BenchContributionSettings are plain values from wiring.
type BenchContributionSettings struct {
    HomeDirectory string // os.UserHomeDir(); "" when unknown
}
func NewBenchContributionService(dependencies BenchContributionDependencies, settings BenchContributionSettings) BenchContributionService
```
The steps are private methods of at most 40 lines each, in this order:
`guardConsentGiven` → `loadFailedRun` → `loadFixture` → `loadIntent` → `loadMatchingSpec` → `guardContributionIsNew` →
`buildDraft` (anonymizer, spec copy, oracle, task, persona) → `CheckContributionDraft` → `saveDraftFiles` →
`confirmDraftReloads` → `saveContributionRecord` → one `Info` log `bench contribution drafted` with `run_id`, `task_id`
and one attribute per rule count. `removeDraftFiles(taskID, cause)` calls `DeleteDraftFiles`, logs a delete error with
`Warn`, and returns `cause`. The spec path is `models.DefaultSpecPath` (`spec.yaml`, S05). The reference spec is saved with
`SpecRepository.SaveSpec(repositories.BenchContributionFilePath(taskID, models.DefaultReferenceSpecFileName), spec)`.

### 4.8 Repository, DTO, mapper and command
```go
// internal/repositories/bench_contribution_repository.go
const BenchContributionsDirectory = "contributions/bench"
const BenchContributionRecordFileName = "contribution.json"
// BenchContributionFilePath is "contributions/bench/<taskID>/<fileName>".
func BenchContributionFilePath(taskID string, fileName string) string
// BenchContributionRepository writes the draft files of one contribution. Load and save only, no logging.
type BenchContributionRepository interface {
    ContributionRecordExists(taskID string) (bool, error)
    SaveTaskFile(task *models.BenchTask) error                          // task.yaml, yaml.v3, indent 2, one WriteFile
    SavePersonaFile(taskID string, persona *models.Persona) error       // persona.yaml
    SaveContributionRecord(record *models.BenchContribution) error      // contribution.json, indented JSON + "\n"
    DeleteDraftFiles(taskID string) error                               // the 3 YAML files + record; tries all, returns the first error
    ContributionFolder(taskID string) string                            // RootDirectory() joined with the folder, for messages
}
func NewBenchContributionRepository(fileStore storage.FileStore) BenchContributionRepository

// internal/dtos/bench_contribution_dto.go
type BenchContributionDTO struct {
    TaskID        string                       `json:"task_id"`
    Folder        string                       `json:"folder"`
    Files         []string                     `json:"files"`
    Anonymization []BenchContributionCountDTO  `json:"anonymization"`
    ReviewNotes   []string                     `json:"review_notes"`
}
type BenchContributionCountDTO struct { Rule string `json:"rule"`; Count int `json:"count"` }

// internal/mappers/bench_contribution_mapper.go
func ToBenchContributionDTO(result *models.BenchContributionResult) dtos.BenchContributionDTO

// internal/cli/bench_contribute_command.go
// newBenchContributeCommand builds `forge bench contribute <run-id> --consent …` (child of S67's `bench`, added by S85).
func newBenchContributeCommand(benchContributionService services.BenchContributionService) *cobra.Command
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge bench contribute` | `<run-id>` (Cobra `ArbitraryArgs`; the count is checked by `Validate`, so a wrong count exits 2, not 1) | `--consent` (bool, false), `--category string` (""), `--difficulty string` (""), `--feasibility string` (`feasible`), `--redact string` (repeatable, `StringArrayVar`) | text below | 0, 1, 2, 3, 4, 5, 6 |

Output on success (stdout):
```
Draft ForgeBench task prod-157f0f67e47d written for your review (nothing was sent anywhere):
  /home/user/project/.forge/contributions/bench/prod-157f0f67e47d/
  files: task.yaml, persona.yaml, reference_spec.yaml, contribution.json
Anonymized: secret 2, known_term 2, url 1, email 1, phone 1
Before you use or share it:
  - <review note 1>
  - <review note 2>
  - <review note 3>
  - <review note 4>
```

### 4.9 Errors — `internal/apperrors/bench_contribution_errors.go`
| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrBenchContributionConsentRequired` | `RunID string` | 5 | `bench_contribution_consent_required` | `contributing run <id> to ForgeBench needs your consent; nothing was read or written. Re-run with --consent to build a local, anonymized draft for your review` |
| `ErrBenchContributionRunNotFound` | `RunID string` | 3 | `bench_contribution_run_not_found` | `no production run "<id>" in deploy/runs.jsonl` |
| `ErrBenchContributionRunNotFailed` | `RunID, Status string` | 2 | `bench_contribution_run_not_failed` | `run <id> has status <status>; only a failed production run can become a ForgeBench task` |
| `ErrBenchContributionFixtureMissing` | `RunID string` | 3 | `bench_contribution_fixture_missing` | `run <id> has no regression fixture (regressions/<id>.json); run forge monitor to capture it first` |
| `ErrBenchContributionInputMissing` | `Artifact string` | 3 | `bench_contribution_input_missing` | `no <artifact> found; a contribution needs the deployed workflow's <artifact>` |
| `ErrLoadingBenchContributionInput` | `Artifact string; Err error` (Unwrap) | 1 | `bench_contribution_input_load_failed` | `could not read <artifact> for the contribution: <err>` |
| `ErrBenchContributionSpecChanged` | `FixtureSpecHash, CurrentSpecHash string` | 4 | `bench_contribution_spec_changed` | `spec.yaml changed since the run failed (<12 hex> → <12 hex>); a contribution must use the spec that failed` |
| `ErrBenchContributionExists` | `TaskID, Folder string` | 4 | `bench_contribution_exists` | `a draft for this run already exists in <folder>; review or delete it first` |
| `ErrBenchContributionDraftInvalid` | `TaskID, Reason string` | 6 | `bench_contribution_draft_invalid` | `draft ForgeBench task <id> does not pass the task checks: <reason>; no draft was kept` |
| `ErrSavingBenchContribution` | `TaskID string; Err error` (Unwrap) | 1 | `bench_contribution_save_failed` | `could not save draft ForgeBench task <id>: <err>; the partial draft was removed` |
| `ErrBenchContributionAnonymizerFailed` | `Err error` (Unwrap) | 1 | `bench_contribution_anonymizer_failed` | `could not prepare the anonymizer: <err>; nothing was written` |
Each has `NewErrXxx(…) error` with the fields in table order and copies `internal/apperrors/project_errors.go:5-20`.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/bench_contribution.go | new | model | §4.1 constants, `AnonymizationCount`, `BenchContribution`, draft, result | internal/models/project_state.go |
| 2 | internal/apperrors/bench_contribution_errors.go (+ `_test.go`) | new | errors | §4.9 (implicit ownership, WRITER-BRIEF §7) | internal/apperrors/project_errors.go |
| 3 | internal/repositories/bench_contribution_repository.go (+ `_test.go`) | new | repository | §4.8, yaml.v3 for task and persona, JSON record, `BenchContributionFilePath` | internal/repositories/project_repository.go |
| 4 | internal/requests/bench_contribute_request.go (+ `_test.go`) | new | request | §4.4 | internal/requests/init_project_request.go |
| 5 | internal/services/anonymizer.go, anonymizer_rules.go (+ `anonymizer_test.go`) | new | service | §4.3 | internal/services/project_service.go (shape); S13 `secret_scanner.go` (patterns) |
| 6 | internal/services/bench_contribution_service_mapping.go (+ `_test.go`) | new | service | §4.5 | — |
| 7 | internal/services/bench_contribution_service_checks.go (+ `_test.go`) | new | service | §4.6 | S67 `bench_runner_service_guards.go` (rules) |
| 8 | internal/services/bench_contribution_service.go, bench_contribution_service_guards.go (+ `_test.go`, `bench_contribution_service_fakes_test.go`) | new | service | §4.7; fakes: recording FileStore wrapper, `OpenContributionTasks` over `fstest.MapFS` built from the memory store | internal/services/project_service.go + project_service_guards.go |
| 9 | internal/dtos/bench_contribution_dto.go | new | dto | §4.8 | internal/dtos/project_status_dto.go |
| 10 | internal/mappers/bench_contribution_mapper.go (+ `_test.go`) | new | mapper | §4.8 | internal/mappers/project_mapper.go |
| 11 | internal/cli/bench_contribute_command.go (+ `_test.go`) | new | cli | §4.8 command and output | internal/cli/init_command.go |
| 12 | docs/features/002-forge-v1/built/S76-bench-production-contribution.md | new | docs | what was built, checks run and NOT RUN | docs/features/001-project-init/ |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | no `--consent` (and every other input valid) | exit 5, `ErrBenchContributionConsentRequired`; recording store shows 0 calls; no folder |
| E02 | `--consent=false` given explicitly | same as E01 |
| E03 | no argument / two run ids / `""` | exit 2, `invalid run-id: give exactly one run id` |
| E04 | `RUN-20261128T130000-A1B2C3`, `run-2026-11-28`, a path `../x` | exit 2, `invalid run-id: must look like run-20261128T130000-a1b2c3` |
| E05 | `--category dating`, `--difficulty brutal`, missing `--category` | exit 2 naming the field; nothing read |
| E06 | `--redact ab`, `--redact "[x]"`, a 201-byte term, 51 terms, a term with a newline | exit 2, field `redact` |
| E07 | `deploy/runs.jsonl` missing | `ListRunIndexEntries` gives empty → exit 3 `ErrBenchContributionRunNotFound` |
| E08 | `runs.jsonl` line 3 is corrupt | S51 `ErrDeployFileCorrupt` returned unchanged (exit 1) |
| E09 | run lines `running` then `failed` | the last line wins → contributes |
| E10 | run lines `failed` then `succeeded` (resumed) | last wins → exit 2 `ErrBenchContributionRunNotFailed` naming `succeeded` |
| E11 | status `waiting_approval`, `refused`, `skipped` | exit 2 naming the status |
| E12 | fixture missing | exit 3 `ErrBenchContributionFixtureMissing` ("run forge monitor") |
| E13 | fixture `schema_version: 2` or bad JSON | S55 `ErrRegressionFixtureCorrupt` unchanged (exit 1) |
| E14 | intent missing | exit 3 `ErrBenchContributionInputMissing` artifact `intent.yaml` |
| E15 | intent malformed (`*IntentDecodeError`) or disk error on read | exit 1 `ErrLoadingBenchContributionInput` wrapping the cause, logged once |
| E16 | `spec.yaml` missing | S05's typed not-found error unchanged (exit 3) |
| E17 | `spec.yaml` edited after the run | exit 4 `ErrBenchContributionSpecChanged`, first 12 hex of both hashes; nothing written |
| E18 | the same run contributed twice | second call exits 4 `ErrBenchContributionExists`; every file byte-identical |
| E19 | an earlier crash left `task.yaml` but no `contribution.json` | not "exists"; the draft is rewritten and completed |
| E20 | intent with no constraints and no stated assumptions | persona has no hidden requirement → exit 6, reason `persona: persona "prod-…-user" is not valid: a persona needs at least one hidden requirement`; nothing written |
| E21 | fixture with blank `failed_node` and blank `error_code` | exit 6, reason rule 5 `… has no keyword (the failed run names no failed node and no error code)` |
| E22 | no write node has a `ledger:` assert or a covering simulated-clock criterion | exit 6, rule 8; nothing written |
| E23 | a `ledger:` text that does not parse (`ledger: sometimes`) | skipped; other checks kept |
| E24 | a criterion text that names a known term (`at most 3 emails to Jane Doe per day`) | anonymized to `… to [PERSONAL] …`, which does not parse → skipped (no personal word reaches a rule) |
| E25 | a constraint longer than 65536 bytes | CheckPersona rule 6 → exit 6 |
| E26 | disk full on `persona.yaml` | `task.yaml` deleted; exit 1 `ErrSavingBenchContribution`; no `contribution.json` |
| E27 | disk full on `contribution.json` | the three YAML files deleted; exit 1 |
| E28 | delete fails while cleaning up | `Warn` log with the delete error; the original error returned |
| E29 | reload through S59 `FindTask` fails (for example a YAML encoding bug) | files deleted; exit 6 with the S59 reason |
| E30 | anonymize twice | same text, second pass counts 0 |
| E31 | input already holds `[REDACTED]`, `[EMAIL]`, `[PHONE]`, `[PERSONAL]`, `https://h/[URL]`; also with known terms `Sonal` and `red` (parts of marker words) | unchanged; counts 0; `Sonal is red` becomes `[PERSONAL] is [PERSONAL]` and a second pass keeps it |
| E32 | `run-20261128T130000-a1b2c3`, `2026-11-28 13:00`, `20261128T130000Z`, a 20-digit id, `0.95`, `2100` | not phones; unchanged |
| E33 | `(020) 7946 0958`, `+1-202-555-0143`, `020.7946.0958` | each becomes `[PHONE]` |
| E34 | an email inside a URL `https://x.com/u?mail=a@b.co` | the URL rule replaces the tail first → `https://x.com/[URL]`; email count 0 |
| E35 | home directory `/` or `""` | ignored (< 3 runes); home with spaces `/Users/Jane Doe` replaced as one term |
| E36 | unicode goal (`Publier mon calendrier à 9h`) and a unicode known term `Zoë` | case-insensitive match works on runes; text otherwise unchanged |
| E37 | relative vs absolute `FORGE_DIR` | paths inside the FileStore are relative; `ContributionFolder` joins `RootDirectory()` for the message only |
| E38 | the fixture span `output_text` holds an email | never read into the draft (D06); the email appears in no draft file |
| E39 | the clock | `given_at` and `created_at` both equal `CurrentTime()` read once per call |
| E40 | a check node rule `never mention Jane Doe` (known term) | `rules[0]` becomes `never mention [PERSONAL]`; `CheckSpec` still 0 problems |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R24 | unit | TestBenchContributionErrorsHaveExitCodesCodesAndMessages | internal/apperrors/bench_contribution_errors_test.go | table: each error's exit code, error code, message, `Unwrap` for wrapping ones; messages hold no text beyond the fields |
| T02 | R02 | unit | TestBenchContributeRequestRejectsBadInput | internal/requests/bench_contribute_request_test.go | table: E03, E04, E05, E06; a valid request passes; consent false still passes `Validate` |
| T03 | R17, R19 | unit | TestBenchContributionRepositoryWritesFilesThatS59Loads | internal/repositories/bench_contribution_repository_test.go | §4.5 example task and persona saved on a memory store, copied into `fstest.MapFS`, loaded with S59 `NewBenchTaskRepository(..., ".").FindTask` equal to what was saved; the record decodes to the §4.2 example values and ends with a newline |
| T04 | R08, R18 | unit | TestBenchContributionRepositoryRecordExistsAndDeletesDraftFiles | internal/repositories/bench_contribution_repository_test.go | exists only after the record; `DeleteDraftFiles` removes all four and is fine when some are missing; folder path |
| T05 | R18 | unit | TestBenchContributionRepositoryReturnsWriteErrorsUnchanged | internal/repositories/bench_contribution_repository_test.go | `testutil.FailingFileStore` → `testutil.ErrDiskFull` from each save |
| T06 | R09 | unit | TestAnonymizeTextAppliesEachRule | internal/services/anonymizer_test.go | table, one row per rule incl. the §4.3 example, E33, E34, E36; secret fixtures built by concatenation |
| T07 | R11 | unit | TestAnonymizeTextIsIdempotentAndKeepsMarkers | internal/services/anonymizer_test.go | E30, E31 (incl. known terms `Sonal`, `red`): every marker intact, second pass equal, second-pass counts 0 |
| T08 | R09 | unit | TestAnonymizeTextLeavesRunIDsDatesAndLongNumbers | internal/services/anonymizer_test.go | E32 table |
| T09 | R11 | unit | TestAnonymizerCountsEveryRuleInOrderWithoutText | internal/services/anonymizer_test.go | `Counts()` has 5 rules in order; §4.3 example counts; JSON of counts holds no input substring |
| T10 | R10 | unit | TestCollectKnownTermsTakesSignerInputsOutputsHomeAndRedactTerms | internal/services/anonymizer_test.go | `testutil.NewJobSearchIntent()` values; E35; duplicates by case; `[`/`]` dropped; longest first |
| T11 | R08 | unit | TestContributionTaskIDIsProdPlusTwelveHexOfTheRunID | internal/services/bench_contribution_service_mapping_test.go | `run-20261128T130000-a1b2c3` → `prod-157f0f67e47d` |
| T12 | R12 | unit | TestBuildContributionTaskMapsGoalAndFailureGap | internal/services/bench_contribution_service_mapping_test.go | §4.5 example; gap text variants with blank node / code / reason; keywords de-duplicated |
| T13 | R13 | unit | TestBuildContributionOracleMapsLedgerAssertsAndCriteriaFailedNodeFirst | internal/services/bench_contribution_service_mapping_test.go | table: failed node first; `ledger:` and covering simulated-clock criterion; non-mcp or read nodes ignored; E23; E24; duplicate triple kept once |
| T14 | R14 | unit | TestBuildContributionPersonaUsesConstraintsStatedAssumptionsAndSeedGates | internal/services/bench_contribution_service_mapping_test.go | §4.5 example; assumed assumptions skipped; blank skipped; `adapters.CheckPersona` nil |
| T15 | R15 | unit | TestAnonymizeReferenceSpecReplacesIDAndListedTextFieldsOnly | internal/services/bench_contribution_service_mapping_test.go | every listed field anonymized (E40 `rules[]` included); structural fields equal; deep copy (changing the copy leaves the input unchanged); S05 `CheckSpec` 0 problems on the x-posting copy |
| T16 | R16 | unit | TestCheckContributionDraftReportsTheFirstBrokenRule | internal/services/bench_contribution_service_checks_test.go | table: one row per §4.6 rule 1–10 with its exact reason, incl. the `exactly 0 … in total` exception |
| T17 | R01, R22 | unit | TestContributeWithoutConsentReadsAndWritesNothing | internal/services/bench_contribution_service_test.go | E01: recording store 0 calls of any method; scanner fake 0 calls; clock fake 0 calls; log holds only the refusal line |
| T18 | R03, R07 | unit | TestContributeRejectsMissingOrUnfailedRuns | internal/services/bench_contribution_service_test.go | E07, E08, E09, E10, E11 |
| T19 | R04, R05, R06, R07 | unit | TestContributeRejectsMissingOrBrokenInputs | internal/services/bench_contribution_service_test.go | E12–E16 with exit codes; E15 logged once |
| T20 | R06 | unit | TestContributeRefusesWhenTheSpecChangedSinceTheRun | internal/services/bench_contribution_service_test.go | E17; nothing written |
| T21 | R08 | unit | TestContributeTwiceReturnsExistsAndChangesNothing | internal/services/bench_contribution_service_test.go | E18 byte-identical; E19 rewrite |
| T22 | R12, R13, R14, R15, R17, R19, R23 | unit | TestContributeWritesAnAnonymizedDraftThatPassesTheTaskChecks | internal/services/bench_contribution_service_test.go | seeded intent and fixture (email, phone, signer, input URI, URL with token, S13 key, home dir): four files; S59 `FindTask` loads it; no seeded value in any file; record equals §4.2 with the fixed clock |
| T23 | R16 | unit | TestContributeWithAnInvalidDraftWritesNothing | internal/services/bench_contribution_service_test.go | E20, E21, E22, E25: exit 6 with the reason; 0 writes |
| T24 | R18 | unit | TestContributeRemovesTheDraftWhenItDoesNotReload | internal/services/bench_contribution_service_test.go | E29 with an opener returning a repository that fails `FindTask`; files deleted; exit 6 |
| T25 | R18 | unit | TestContributeRemovesPartialFilesWhenSavingFails | internal/services/bench_contribution_service_test.go | E26, E27, E28 with a store that fails on the n-th write and on delete |
| T26 | R20, R21, R22 | unit | TestContributeReadsOnlyItsInputsAndWritesOnlyItsFolder | internal/services/bench_contribution_service_test.go | recording store: reads only the 4 inputs + draft folder; no `runs/<id>/trace.jsonl`; writes only under `contributions/bench/prod-…/`; E38; log buffer holds no seeded value; the service is built in the test from the §4.7 dependencies only (no adapter, runner or model fake exists to pass) |
| T27 | R23 | unit | TestToBenchContributionDTOListsFilesCountsAndNotes | internal/mappers/bench_contribution_mapper_test.go | files with the record last, counts in rule order, four notes |
| T28 | R23 | command | TestBenchContributeCommandPrintsTheDraftFolderAndReviewNotes | internal/cli/bench_contribute_command_test.go | `runCommandForTest` with the real service on memory stores: exit 0, §4.8 text |
| T29 | R01, R02 | command | TestBenchContributeCommandWithoutConsentExitsFiveAndWritesNothing | internal/cli/bench_contribute_command_test.go | exit 5, stderr message once, no folder in the store |
| T30 | R02 | command | TestBenchContributeCommandRejectsBadArgumentsWithExitTwo | internal/cli/bench_contribute_command_test.go | no args, two args, bad category → exit 2 naming the field; the service fake is never called |
| T31 | R01, R20 | e2e (handed to wire-wave-12) | TestBenchContributeWithoutConsentWritesNothing | tests/e2e/wave_12_e2e_test.go | real binary in a temp project with a failed run: exit 5, `.forge/contributions` does not exist |
| T32 | R17, R19, R23 | e2e (handed to wire-wave-12) | TestBenchContributeWritesADraftThatBenchRunAccepts | tests/e2e/wave_12_e2e_test.go | `FORGE_DEPLOYER=fake` deploy, one auth-failed run with an email and a phone in the intent, `forge monitor` captures the fixture, `forge bench contribute <id> --consent --category social_posting --difficulty medium` exits 0; the four files exist; no seeded email or phone in any file; a second call exits 4 |

## 8. Out of scope
- Sending, uploading or sharing a contribution, and any network call (D03). Moving a draft into `internal/assets/bench` or
  into the seed task count (that is S83's file set).
- Detecting person names in free text with a model or NER (D04, §9 Q07).
- Turning the fixture into an executable regression test (S56, S63) or re-running the failed workflow.
- An interactive consent question (§9 Q05).
- **Wiring (S85, wave 13)** must:
  - build `repositories.NewBenchContributionRepository(forgeFileStore)`;
  - build `services.NewBenchContributionService(services.BenchContributionDependencies{RunRepository: <S51 run repository>, RegressionFixtureRepository: <S55>, IntentRepository: <S04>, SpecService: App.SpecService, SpecRepository: <S05 spec repository on forgeFileStore>, BenchContributionRepository: <above>, OpenContributionTasks: <a plain function returning repositories.NewBenchTaskRepository(os.DirFS(filepath.Join(<absolute FORGE_DIR>, repositories.BenchContributionsDirectory)), ".")>, SecretScanner: services.NewSecretScanner(), Logger: App.Logger (the S13 redacting logger), CurrentTime: App.CurrentTime}, services.BenchContributionSettings{HomeDirectory: <os.UserHomeDir(), "" on error>})`;
  - add `benchCommand.AddCommand(newBenchContributeCommand(App.BenchContributionService))` to the `benchCommand` variable (S68 D10);
  - add T31 and T32 to `tests/e2e/wave_12_e2e_test.go`;
  - add the §1 command row and the §2 `contributions/bench/<task-id>/` row to `06-contracts.md` via the RFC or docs skill.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Can category and difficulty be inferred from the run (for example from the recipe id)? | No. `--category` and `--difficulty` are required. The draft never guesses a bench label. |
| Q02 | Which feasibility does a production task have? | Flag default `feasible`, because the workflow passed verification and was deployed. The user can override it. |
| Q03 | Should the production failure itself become a must-catch gap? | Yes: one gap `MG1` from failed node, error code and reason. A draft with neither node nor code is refused (exit 6). |
| Q04 | The reference spec should be expert-written (PRD §11.1), but a production draft only has the spec that failed. | Copy the failed spec (hash-checked), say so in review note 2, and require human review. |
| Q05 | Should consent also be asked interactively (S19 prompter) when the flag is missing? | No. Flag only, on every call, never stored (D01). The refusal message tells the user how to consent. |
| Q06 | What if no oracle check can be derived? An empty oracle would score oracle success as "every check passed". | Refuse with exit 6 (fail closed). Nothing is written. |
| Q07 | Person names in free text cannot be found by rules (research R1). Is a human review enough? | Yes: known terms, `--redact`, `review_required: true` and review note 1. There is no NER and no model (no new dependency, nothing leaves the machine). |
| Q08 | Should intent input `settings` values also be known terms? | No. Short common words (`required`, `senior`) would be over-redacted everywhere. Emails, phones and URLs inside them are still caught by rules 3–5, and the user can add terms with `--redact`. |
| Q09 | Should intent constraints that S44 recognises also become oracle checks? S44 scopes them over all external writes, but an oracle check is one connector and one operation. | No. Constraints become persona hidden requirements only. |
| Q10 | Is a run that is not `failed` invalid input (2) or a conflict (4)? | Exit 2: the given run cannot be contributed. |
| Q11 | Should drafts expire or be cleaned up automatically? | No. The user reviews and deletes them. Forge never deletes a complete draft. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/apperrors/... ./internal/requests/... ./internal/repositories/... -run 'BenchContribut'
go test ./internal/services/... -run 'Anonymiz|KnownTerms|Contribut'
go test ./internal/mappers/... ./internal/cli/... -run 'BenchContribut'
make verify
.claude/scripts/check_spec.sh docs/features/002-forge-v1/specs/S76-bench-production-contribution.md
```
The e2e rows T31–T32 run with `make test-e2e` only after S85 wires the command. Until then they are reported NOT RUN.

## 11. Research notes
- R1 (`.work/S76/research.md`): rules for structured data, known terms for the user's own names, and a mandatory human review for names. No NER and no model (D04, Q07).
- R2: consent is an explicit act on every call, off by default and recorded with its time (D01, R19).
- R3: the phone rule follows E.164's 15-digit limit and skips run ids and dates (D05).
