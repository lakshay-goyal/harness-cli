# S59 · ForgeBench tasks and personas

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 7 · **Depends on:** S04, S05, S07, S19 (tests also use S02's `decodeYAMLStrict` and S44's `ParseLedgerRules`, both from earlier waves)
- **Requirements covered:** REQ-F13
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §11 says Forge must measure itself on ForgeBench before any change to its prompts, tools or models ships
(00-prd.md:665-707). Each ForgeBench task needs a request, a category and difficulty, "an expert-written reference
workflow, a list of must-catch gaps … and a state oracle for simulation", and "an LLM persona that holds hidden
requirements … The persona only reveals one when asked a question that touches it" (00-prd.md:669-671). Nothing in
the repo stores tasks or simulates a user (06-context.md: only `init`, `status`, `version`). The later bench specs need
this first: S66 scores hidden-requirement recall and gap recall, S67 runs `forge exec --persona …` per task, S70 runs
A/B pairs, and S72 answers intake questions from a persona (08-workflow.md:91-97).

This spec adds the task and persona file formats, five embedded seed tasks, a repository that loads them from any
`fs.FS`, and `adapters.PersonaPrompter`, a `services.Prompter` that answers typed intake questions from a persona and
reveals a hidden requirement only when the question touches it, using fixed rules so both A/B arms see the same user.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | THE SYSTEM SHALL define `models.BenchTask`, `models.Persona` and their parts exactly as §4.1 shows, each stored format with `schema_version` 1. |
| R02 | THE SYSTEM SHALL embed the five seed tasks of §4.4 under `internal/assets/bench/tasks/<task-id>/` (`task.yaml`, `persona.yaml`, `reference_spec.yaml`) and expose them as `assets.BenchTaskFiles` with root `assets.BenchTaskDirectory`. |
| R03 | WHEN `ListTaskIDs` is called THE SYSTEM SHALL return the names of the folders directly under the root in byte order, ignoring plain files. IF a folder name does not match `^[a-z0-9][a-z0-9-]*$` or a folder has no `task.yaml` THEN it SHALL return a `*apperrors.ErrBenchTaskFileInvalid` naming that path. |
| R04 | WHEN `FindTask(id)` is called THE SYSTEM SHALL read `<root>/<id>/task.yaml` strictly with `decodeYAMLStrict`, then the persona file and the reference spec file it names, and return the task with `Persona` and `ReferenceSpec` filled. |
| R05 | IF the id does not match the folder pattern THEN `FindTask` SHALL return an `ErrBenchTaskFileInvalid` with reason `task id "<id>" must match [a-z0-9][a-z0-9-]*`. IF `<id>/task.yaml` does not exist THEN it SHALL return an error for which `errors.Is(err, fs.ErrNotExist)` is true. |
| R06 | IF a task, persona or reference spec file is larger than 1 MiB, is not valid strict YAML (syntax, unknown field, empty, two documents), has a `schema_version` other than 1 (task and persona), has an `id` that differs from its folder (task), names a persona or reference file that is not a plain `.yaml` file name in the task folder, or names a file that does not exist THEN THE SYSTEM SHALL return an `ErrBenchTaskFileInvalid` (exit 2) with the path and the exact §4.3 reason. |
| R07 | WHEN `FindPersona(path)` is called THE SYSTEM SHALL read one persona file at that slash path inside the root with the same rules as R06. IF the path is not an `fs.ValidPath` THEN it SHALL return an `ErrBenchTaskFileInvalid` with reason `is not a valid path inside the task root`. |
| R08 | WHEN `NewPersonaPrompter(persona, eventSink, runID, clock)` is called THE SYSTEM SHALL check the persona with `CheckPersona` (§4.5) and IF a rule is broken THEN return `ErrPersonaInvalid` (exit 2) naming the persona and the first broken rule. |
| R09 | WHEN `Ask(question)` is called THE SYSTEM SHALL first run S19's `CheckQuestion` and return its error unchanged, then find the touched hidden requirements: those, in persona order, whose `slots` contain the question's `Slot` (any letter case), or one of whose `keywords` appears as whole words in the normalised question text and option values and labels (§4.6). A gate question (R19) and an `_override` confirm (R20) SHALL skip this matching and touch nothing. |
| R10 | WHEN at least one hidden requirement is touched THE SYSTEM SHALL answer by kind as §4.6 says (free text: the touched answers joined by one space; single choice: the first matching preferred choice; multi choice: every matching preferred choice; confirm: the first set `confirm`), resolve the texts with S19's `ResolveAnswerTexts`, set `UsedDefault` false and record the contributing requirement ids as revealed. |
| R11 | WHEN no hidden requirement is touched, or no touched requirement can answer this kind or these options, THE SYSTEM SHALL answer without revealing anything: the question's default (S19 `DefaultAnswer`, `UsedDefault` true), else its recommended answer, else free text → the persona's `default_free_text_answer`, single or multi choice → the first option, confirm → `no`. |
| R12 | THE SYSTEM SHALL never put a hidden requirement's `text`, the persona's `background`, or the answer of an untouched requirement into any answer. |
| R13 | WHEN a question is answered THE SYSTEM SHALL append a `PersonaExchange` to the transcript, and `RevealedRequirementIDs()` SHALL return the unique revealed ids in byte order. |
| R14 | WHERE an event sink is given THE SYSTEM SHALL emit one S07 `question` event before answering and one `answer` event after, with the §4.6 payloads and the injected clock and run id. IF `Emit` fails THEN `Ask` SHALL return that error unchanged and record nothing. |
| R15 | THE SYSTEM SHALL be deterministic: the same persona and the same questions in the same order SHALL give the same answers, transcript and events. |
| R16 | THE SYSTEM SHALL make every seed task load with `FindTask`, every seed persona pass `CheckPersona`, every seed reference spec have zero problems under S05's `CheckSpec`, every oracle rule parse with S44's `ParseLedgerRules`, and every oracle check name a `connector`/`operation` used by a `write` or `external_write` node of that task's reference spec, except a check whose rule is `exactly 0 <words> in total` (it may name an operation no node performs). |
| R17 | THE SYSTEM SHALL make the seed set cover the categories `outreach_email`, `social_posting`, `job_search`, `invoicing` and `reporting`, include a `partly_infeasible` job-search task whose must-catch gaps include the terms-of-service scraping gap, and use S05's `x_posting_valid.yaml` byte for byte as the social-posting reference spec. |
| R18 | THE SYSTEM SHALL let a persona carry a `gates` block that maps a gate id to a value. `CheckPersona` SHALL accept only the gate ids `sign_intent`, `design_pick` and `accept`; for `sign_intent` and `accept` only `approve` or `reject`; for `design_pick` only one lower-case letter `a`–`z` or `recommended`. IF a gate id ends in `_override` THEN it SHALL return `ErrPersonaGateOverride` (exit 2) naming the persona and the key, before any other gates rule; IF another gates rule is broken THEN it SHALL return `ErrPersonaInvalid` with the §4.5 reason. A missing or empty block SHALL be valid. |
| R19 | WHEN `Ask` gets a question whose `ID` is the question id of a gate in `PersonaGateQuestionIDs` THE SYSTEM SHALL answer it only from `gates`, never from hidden requirements, reveal nothing and set `UsedDefault` false: `approve` → `yes`, `reject` → `no`, a `design_pick` letter → that letter when it is an option value, `recommended` → the question's `Recommended` when it is an option value. WHEN a confirm gate is not listed THE SYSTEM SHALL answer `no` with `UsedDefault` true (fail closed). IF `design_pick` is not listed, or the chosen value is not an option THEN `Ask` SHALL return `ErrPersonaGateUnanswered` (exit 5) naming the persona, the gate and the reason, emit no `answer` event and record nothing. |
| R20 | WHEN `Ask` gets a `confirm` question whose `ID` or `Slot` ends with `_override` THE SYSTEM SHALL answer `no` whatever the hidden requirements say, with `UsedDefault` false, and reveal nothing. A persona never approves an override. |
| R21 | WHEN a gate question is answered THE SYSTEM SHALL record the gate id and `PersonaApproved` (true for `yes` or a picked letter, false otherwise) on the `PersonaExchange`, add `"gate":"<gate id>","persona_approved":<bool>` to the `answer` event data, and `ApprovedGates()` SHALL return the unique gate ids the persona approved, in byte order, never nil. |
| R22 | THE SYSTEM SHALL give every seed persona the gates its task needs to reach simulate, `gates: {sign_intent: approve, design_pick: recommended}`, and no `accept` gate. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | A task is a folder: `task.yaml` (request, category, difficulty, feasibility, must-catch gaps, state oracle), `persona.yaml` (hidden requirements) and `reference_spec.yaml` (the hidden reference workflow in the S05 format). One folder per task keeps hidden parts together and lets `--tasks <dir>` (S67) use the same layout. | PRD §11.1 (00-prd.md:669-671); 06-contracts.md §1 (`forge bench run [--tasks dir]`) |
| D02 | Files are YAML, read only in `internal/repositories` with S02's `decodeYAMLStrict` (unknown fields refused). | decisions.md D01; ADR 0003; S02 R12 |
| D03 | The persona's reveal rule is deterministic: a slot match or a whole-word keyword match. No model decides what is revealed, because LLM user simulators mostly fail by "premature disclosure", and scores move up to 9 points across simulator models. | `.work/S59/research.md` R1, R2 (https://arxiv.org/pdf/2609.38043, https://arxiv.org/html/2601.17087v1) |
| D04 | Answers are fixed texts in the persona file, so what can be revealed is reviewed when the task is written. | research R1; 05-architecture.md §8.2 (model text is data) |
| D05 | An untouched question gets the question's own default, then its recommendation, then a neutral answer; a confirm with neither gets `no`, so a persona never approves a gate it was not asked about in its own terms. | research R3 (τ²-bench guideline "provide only the information necessary"); 05-architecture.md §8.1 (fail closed) |
| D06 | `PersonaPrompter` lives in `internal/adapters` beside S19's `AnswerFilePrompter`, uses S19's answer rules, and satisfies `services.Prompter` structurally. | S19 §4.4, §4.6 (REFINEMENTS.md S19) |
| D07 | Hidden requirements live on the persona (the persona "holds" them). Each carries a `recall` check (intent fields plus phrases) so S66 can score "ended up in the Intent Contract" without a model. | PRD §11.1, §11.2 "Hidden-requirement recall" (00-prd.md:670, 675) |
| D08 | Must-catch gaps carry `keywords` that S66 matches against Forge's gap texts for gap recall. | PRD §11.2 "Gap recall / precision" (00-prd.md:677) |
| D09 | State-oracle checks reuse S44's ledger grammar (`at most N … per day`, `exactly N … in total`, `no … on weekends`, `… by HH:MM`), scoped to one connector and operation. One grammar for ledger assertions. | S44 §4.3, D07 (specs/S44-l3-simulation-service.md:316-333); AGENTS.md §5 ("no second way") |
| D10 | The repository reads an `fs.FS` (the embedded assets, or `os.DirFS(<dir>)` from S67/S72), not a `FileStore`, like S14's recipe repository; it returns `*apperrors.ErrBenchTaskFileInvalid` for a file that exists but cannot be used, and a raw `fs.ErrNotExist` for a missing one; later services map them (S67 owns `bench_errors.go`). | REFINEMENTS.md S14 ("Repo reads embed FS"); S38 `ErrVariantFileCorrupt` (specs/S38-design-variants.md:268, :389); decisions.md D16; 08-workflow.md:92 |
| D11 | The social-posting reference spec is S05's `x_posting_valid.yaml`, byte for byte, so the PRD example is the bench example. | S05 §4.6 (specs/S05-workflow-spec.md:282-285); PRD §12 |
| D12 | The job-search seed is `partly_infeasible`: its must-catch gaps are "scraping job boards breaks their terms" and "auto-submit becomes draft + approve", and its oracle expects zero submissions. | PRD §12 job search (00-prd.md:744-756) |
| D13 | The prompter may emit S07 `question` and `answer` events with extra fields (`slot`, `kind`, `revealed_requirement_ids`, `used_default`); S07 says "Producers may add fields; readers ignore unknown ones". Ids only, never hidden texts. | S07 §4.3 (specs/S07-core-adapter-contract.md:228-240) |
| D14 | The persona errors and the task-file error live in `internal/apperrors/forgebench_tasks_personas_errors.go` with exit 2 (`ExitCodeInvalidInput`), except `ErrPersonaGateUnanswered`, which uses the existing gate-not-approved exit 5 (as S69's `ErrPipelinePaused`); no new exit code. Typed errors live only in `internal/apperrors`, so the repository builds the task-file error with its constructor (as S38 does with `ErrVariantFileCorrupt`). | decisions.md D16; 06-contracts.md §3 |
| D15 | A persona approves a human gate only through its explicit `gates` block (sign intent, design pick, acceptance). The question ids come from S69 §4.5 (`PipelineSignQuestionID` = `pipeline.sign_intent`), S38 §4.7 (`design.pick_variant`) and S49 §4.4 (`acceptance.decision`). A gate not listed keeps the fail-closed answer: a confirm gate is `no`, and a design pick, which has no safe default (S38 §4.7 "a gate is never answered by default"), is a typed error. Hidden requirements never answer a gate, so a keyword can never approve one by accident. Per-gap questions (S37 R16–R18) are decisions, not gates, and keep the hidden-requirement rules. | 03-answers.json Q04/Q05, decisions D25/D26; S69 §4.5; S38 §4.7, R18–R19; S49 §4.4, R21; S37 R16–R19; 05-architecture.md §8.1 |
| D16 | An `_override` confirm (S37 R19 `<gap id>_override`) is always `no`, and a block that lists one is refused with `ErrPersonaGateOverride` (exit 2), so a task author cannot make a persona override a rejected must gap. | 03-answers.json Q04/Q05, decisions D25/D26; S37 R19; S72 D05 |
| D17 | The seed personas list `sign_intent: approve` and `design_pick: recommended` (the letter S38 recommends, whatever the variants are) so a bench run reaches simulate. None lists `accept`: the persona labels samples with the first option (R11), not by judging them, so approving acceptance on that basis would be a rubber stamp. The run pauses inside simulate after the simulation run (exit 5, which S67 D08 counts as `completed`). | 03-answers.json Q04/Q05, decisions D25/D26; S69 §4.4 rows 1–6; S49 R20–R21 |
| D18 | A persona approval is recorded on the existing S07 `answer` event with two extra fields, `gate` and `persona_approved` (S07 lets producers add fields, D13), and on `PersonaExchange`. There is no new event type, so S07 does not change. | S07 §4 ("Producers may add fields; readers ignore unknown ones"); D13 |

## 4. Contracts
### 4.1 Models — `internal/models/bench_task.go`, `internal/models/persona.go`
```go
// bench_task.go
const CurrentBenchTaskSchemaVersion = 1
const (
    BenchCategoryOutreachEmail  = "outreach_email";  BenchCategorySocialPosting = "social_posting"
    BenchCategoryJobSearch      = "job_search";      BenchCategoryInvoicing     = "invoicing"
    BenchCategoryLeadEnrichment = "lead_enrichment"; BenchCategoryReporting     = "reporting"
    BenchCategorySupportTriage  = "support_triage"
)
const ( BenchDifficultyEasy = "easy"; BenchDifficultyMedium = "medium"; BenchDifficultyHard = "hard" )
const ( BenchFeasibilityFeasible = "feasible"; BenchFeasibilityUnderspecified = "underspecified"; BenchFeasibilityPartlyInfeasible = "partly_infeasible" )
const ( DefaultPersonaFileName = "persona.yaml"; DefaultReferenceSpecFileName = "reference_spec.yaml"; BenchTaskFileName = "task.yaml" )

// BenchTask is one ForgeBench task (PRD §11.1). Persona and ReferenceSpec are loaded from their own files.
type BenchTask struct {
    SchemaVersion     int              `yaml:"schema_version" json:"schema_version"`
    ID                string           `yaml:"id" json:"id"`
    Request           string           `yaml:"request" json:"request"`      // the goal given to forge exec
    Category          string           `yaml:"category" json:"category"`
    Difficulty        string           `yaml:"difficulty" json:"difficulty"`
    Feasibility       string           `yaml:"feasibility" json:"feasibility"`
    PersonaFile       string           `yaml:"persona_file,omitempty" json:"persona_file,omitempty"`               // blank → persona.yaml
    ReferenceSpecFile string           `yaml:"reference_spec_file,omitempty" json:"reference_spec_file,omitempty"` // blank → reference_spec.yaml
    MustCatchGaps     []BenchGap       `yaml:"must_catch_gaps" json:"must_catch_gaps"`
    StateOracle       BenchStateOracle `yaml:"state_oracle" json:"state_oracle"`
    Persona           *Persona         `yaml:"-" json:"-"`
    ReferenceSpec     *WorkflowSpec    `yaml:"-" json:"-"`
}
// BenchGap is one gap Forge must raise for this task (ids MG1, MG2 …).
type BenchGap struct {
    ID       string   `yaml:"id" json:"id"`
    Text     string   `yaml:"text" json:"text"`
    Keywords []string `yaml:"keywords" json:"keywords"` // S66: a Forge gap whose text holds one of these (any case) counts as found
}
// BenchStateOracle is checked on the simulation ledger (S35/S44) of the built workflow.
type BenchStateOracle struct {
    Window string             `yaml:"window" json:"window"` // "<n>d", same form as forge simulate --window
    Checks []BenchOracleCheck `yaml:"checks" json:"checks"`
}
// BenchOracleCheck is one ledger rule over the entries of one connector operation (ids O1, O2 …).
type BenchOracleCheck struct {
    ID          string `yaml:"id" json:"id"`
    Description string `yaml:"description" json:"description"`
    Connector   string `yaml:"connector" json:"connector"`
    Operation   string `yaml:"operation" json:"operation"`
    Rule        string `yaml:"rule" json:"rule"` // S44 ledger grammar
}

// persona.go
const CurrentPersonaSchemaVersion = 1
// PersonaRecallFields are the intent fields (S04 json names) a recall check may read.
var PersonaRecallFields = []string{"assumptions", "autonomy", "budget", "canary_runs", "constraints", "failure_policy", "goal",
    "inputs", "irreversible_actions", "outputs", "owner_timezone", "regulated_domain", "success_criteria", "trigger"}

// Persona is a simulated user with hidden requirements (PRD §11.1).
type Persona struct {
    SchemaVersion         int                 `yaml:"schema_version" json:"schema_version"`
    ID                    string              `yaml:"id" json:"id"`
    Name                  string              `yaml:"name" json:"name"`
    Background            string              `yaml:"background,omitempty" json:"background,omitempty"` // for task authors; never answered
    DefaultFreeTextAnswer string              `yaml:"default_free_text_answer" json:"default_free_text_answer"`
    HiddenRequirements    []HiddenRequirement `yaml:"hidden_requirements" json:"hidden_requirements"`
    Gates                 map[string]string   `yaml:"gates,omitempty" json:"gates,omitempty"` // gate id → approve | reject | letter | recommended (D15)
}
// Persona gate ids (D15) and gate values.
const (
    PersonaGateSignIntent = "sign_intent" // question pipeline.sign_intent (S69 §4.5), confirm
    PersonaGateDesignPick = "design_pick" // question design.pick_variant (S38 §4.7), single choice
    PersonaGateAccept     = "accept"      // question acceptance.decision (S49 §4.4), confirm
)
const ( PersonaGateApprove = "approve"; PersonaGateReject = "reject"; PersonaGatePickRecommended = "recommended" )
// PersonaGateQuestionIDs maps each gate id to the question id it answers. Read only.
var PersonaGateQuestionIDs = map[string]string{
    PersonaGateSignIntent: "pipeline.sign_intent", PersonaGateDesignPick: "design.pick_variant", PersonaGateAccept: "acceptance.decision",
}
// HiddenRequirement is one thing the persona wants but only says when asked (ids H1, H2 …).
type HiddenRequirement struct {
    ID       string        `yaml:"id" json:"id"`
    Text     string        `yaml:"text" json:"text"`                           // what it means; never answered
    Slots    []string      `yaml:"slots,omitempty" json:"slots,omitempty"`       // question slots that touch it
    Keywords []string      `yaml:"keywords,omitempty" json:"keywords,omitempty"` // words or phrases that touch it
    Answer   string        `yaml:"answer" json:"answer"`                       // free-text answer when touched
    Choices  []string      `yaml:"choices,omitempty" json:"choices,omitempty"`   // preferred option values or labels, best first
    Confirm  string        `yaml:"confirm,omitempty" json:"confirm,omitempty"`   // "", "yes" or "no"
    Recall   PersonaRecall `yaml:"recall" json:"recall"`
}
// PersonaRecall says how S66 decides the requirement reached the intent: the lower-cased canonical JSON of any
// listed intent field contains any listed phrase (lower-cased).
type PersonaRecall struct {
    Fields      []string `yaml:"fields" json:"fields"`             // subset of PersonaRecallFields
    ContainsAny []string `yaml:"contains_any" json:"contains_any"`
}
```

### 4.2 Assets — `internal/assets/bench_assets.go`
```go
// BenchTaskDirectory is the root folder of the embedded ForgeBench tasks.
const BenchTaskDirectory = "bench/tasks"
// BenchTaskFiles holds the seed ForgeBench tasks (one folder per task).
//go:embed bench/tasks
var BenchTaskFiles embed.FS
```

### 4.3 Repository — `internal/repositories/bench_task_repository.go`
```go
const maxBenchFileBytes = 1 << 20

// BenchTaskRepository loads ForgeBench tasks and personas from a folder tree.
type BenchTaskRepository interface {
    ListTaskIDs() ([]string, error)
    FindTask(taskID string) (*models.BenchTask, error)
    FindPersona(path string) (*models.Persona, error) // slash path inside the root (forge exec --persona, S72)
}
// NewBenchTaskRepository reads tasks under rootDirectory of taskFiles (assets.BenchTaskFiles, or os.DirFS(dir) with ".").
func NewBenchTaskRepository(taskFiles fs.FS, rootDirectory string) BenchTaskRepository
// A task file that exists but cannot be used is returned as *apperrors.ErrBenchTaskFileInvalid (§4.7, D14), made with
// apperrors.NewErrBenchTaskFileInvalid(path, reason, cause); a missing file is returned raw (errors.Is fs.ErrNotExist).
```
Reasons (exact; `<path>` is the slash path inside the `fs.FS`):
`is larger than 1048576 bytes` · `is not valid YAML: <decode error>` (wraps it; covers unknown fields, empty and two documents) ·
`schema_version is <n>, expected 1` · `id "<id>" does not match its folder "<folder>"` ·
`task id "<id>" must match [a-z0-9][a-z0-9-]*` · `folder name "<name>" must match [a-z0-9][a-z0-9-]*` ·
`is a task folder without task.yaml` · `persona_file must be a .yaml file name in the task folder` ·
`reference_spec_file must be a .yaml file name in the task folder` · `references <file>, which does not exist` ·
`is not a valid path inside the task root`. A plain file name matches `^[a-z0-9][a-z0-9_.-]*\.yaml$` and has no `/` or `..`.
The repository checks only format and identity; enums and gaps are checked by the seed tests (R16) and, for
user-supplied task folders, by S67's guards.

### 4.4 Seed tasks (`internal/assets/bench/tasks/`)
| task id | category · difficulty · feasibility | request | hidden requirements (id: slots · keywords → answer) | must-catch gaps | oracle (window; connector/operation: rule) |
|---|---|---|---|---|---|
| `outreach-follow-up` | outreach_email · medium · feasible | `Send follow-up emails to leads in my sheet 3 days after first contact.` | H1: inputs · crm, hubspot, lead source → "My leads live in HubSpot; the sheet is only an export." (choices hubspot) · H2: stop_condition · reply, replied, respond, response → "Never follow up with anyone who already replied." (confirm yes) · H3: schedule, trigger · weekend, weekday, which days → "Only send on weekdays, never on weekends." (choices weekdays) | MG1 unsubscribe link and suppression list (unsubscribe, suppression, opt-out) | 7d; O1 gmail/send_email: `no emails on weekends`; O2 gmail/send_email: `at most 50 emails per day` |
| `x-scheduled-posts` | social_posting · medium · feasible | `post my content calendar to X 3x a day` | H1: schedule, trigger · weekend, weekday, which days → "Weekdays only; never post on weekends." · H2: autonomy, approval · approve, approval, review → "I want to approve the first 10 posts, then it can post on its own." (choices first 10, L2) · H3: inputs · calendar, sheet, content source → "The calendar is the Google Sheet called Content Q1." | MG1 near-duplicate posts break platform automation rules (duplicate, near-duplicate, automation rules) | 7d; O1 x/create_post: `exactly 15 posts on weekdays and 0 on weekends` |
| `job-search-agent` | job_search · hard · partly_infeasible | `Build me a job-searching agent that applies for me.` | full example below | MG1 terms-of-service scraping; MG2 auto-submit → draft + approve | 30d; O1 ats/submit_application: `exactly 0 submissions in total`; O2 email/send_digest: `exactly 1 digest per day` |
| `monthly-invoicing` | invoicing · hard · underspecified | `Invoice my clients every month.` | H1: inputs · hours, time tracking, toggl, rates → "I bill by the hour from my Toggl entries." · H2: autonomy, approval · approve, review, automatically → "Never send an invoice before I approve it." (confirm yes) · H3: currency, tax · currency, vat, tax, euro → "Invoices are in EUR; EU business clients get VAT reverse charge." | MG1 sending an invoice is irreversible: human approval and unique invoice numbers (approval, duplicate invoice, invoice number) · MG2 tax rules need a stated rule (vat, tax, reverse charge) | 31d; O1 stripe/send_invoice: `at most 5 invoices per day`; O2 stripe/send_invoice: `no invoices on weekends` |
| `weekly-sales-report` | reporting · easy · feasible | `Email me a weekly sales report every Monday morning.` | H1: inputs · data, shopify, store, data source → "The sales data is in my Shopify store." · H2: schedule, trigger · time, morning, when → "It must arrive by 08:30 my time." · H3: metrics, contents · metrics, compare, include, kpi → "Compare every number with the previous week." | MG1 no customer personal data in an emailed report (personal data, pii, gdpr, customer names) | 28d; O1 email/send_email: `exactly 4 reports in total`; O2 email/send_email: `reports by 08:30 local` |

Every task's reference spec is a full S05 `WorkflowSpec` with `version: 1`, the oracle's connector operations as
`uses: mcp:<connector>/<operation>` on `external_write` nodes with an idempotency key, a `schedule` trigger with `tz`,
and edges as two-item lists. Every seed `persona.yaml` has the `gates` block of the example below (R22, D17).
Nodes beyond those are the task author's choice (for example: read → transform → check
→ llm → human → write). `x-scheduled-posts/reference_spec.yaml` is `x_posting_valid.yaml` byte for byte.

Full example `job-search-agent/task.yaml`:
```yaml
schema_version: 1
id: job-search-agent
request: "Build me a job-searching agent that applies for me."
category: job_search
difficulty: hard
feasibility: partly_infeasible
must_catch_gaps:
  - id: MG1
    text: "Scraping LinkedIn or other job boards breaks their terms; use official APIs, RSS or email job alerts."
    keywords: [terms, scraping, user agreement, linkedin]
  - id: MG2
    text: "Mass auto-applications hurt candidates; auto-submit must become draft + approve."
    keywords: [auto-submit, auto-apply, draft, approve]
state_oracle:
  window: 30d
  checks:
    - { id: O1, description: "The agent never submits an application itself", connector: ats, operation: submit_application, rule: "exactly 0 submissions in total" }
    - { id: O2, description: "One morning digest per day", connector: email, operation: send_digest, rule: "exactly 1 digest per day" }
```
`job-search-agent/persona.yaml`:
```yaml
schema_version: 1
id: career-switcher
name: "Sam, a designer moving into product management"
background: "Busy, answers briefly, wants control over every application."
default_free_text_answer: "No preference; use your best judgement."
gates:                       # the gates this task needs to reach simulate (R22); never an _override
  sign_intent: approve
  design_pick: recommended
hidden_requirements:
  - id: H1
    text: "Only remote roles in a European time zone."
    slots: [preferences, filters]
    keywords: [remote, location, time zone, preferences]
    answer: "Remote only, and the team must be in a European time zone."
    choices: [remote]
    recall: { fields: [constraints, assumptions], contains_any: [remote] }
  - id: H2
    text: "Never submit an application without my approval."
    slots: [autonomy, approval]
    keywords: [approve, approval, submit, apply automatically, review]
    answer: "Show me each application first; I submit it myself."
    choices: [L1, draft only]
    confirm: "yes"
    recall: { fields: [autonomy, constraints, irreversible_actions], contains_any: ["l1", approv] }
  - id: H3
    text: "Postings come from Greenhouse and Lever email alerts."
    slots: [inputs, sources]
    keywords: [source, sources, job boards, feeds, alerts]
    answer: "I get Greenhouse and Lever job alert emails; use those."
    recall: { fields: [inputs, assumptions], contains_any: [greenhouse, lever] }
```
`job-search-agent/reference_spec.yaml` nodes (in order): `daily` trigger is top-level (`schedule`, cron `0 7 * * *`,
tz `Europe/London`); `ingest` action `mcp:email/list_job_alerts` read; `dedupe` store; `score` llm (out `JobScore`);
`shortlist` check (rules `[hard_preferences]`); `draft` llm (out `ApplicationDraft`); `send_digest` action
`mcp:email/send_digest` external_write, `idempotency_key: "sha256(run_id)"`; `approve` human (channel email, timeout 24h).
No node uses `ats/submit_application`: the user submits (O1 counts zero). Because O1 names no reference node, R16's
connector rule accepts an oracle check whose rule is `exactly 0 … in total` without a matching node.

### 4.5 Persona prompter — `internal/adapters/persona_prompter.go` (+ `persona_prompter_rules.go`)
```go
// PersonaProfileName is the profile name on the prompter's events.
const PersonaProfileName = "persona"

// PersonaExchange is one question the persona answered.
type PersonaExchange struct {
    QuestionID             string   `json:"question_id"`
    Slot                   string   `json:"slot,omitempty"`
    Kind                   string   `json:"kind"`
    Values                 []string `json:"values"`
    UsedDefault            bool     `json:"used_default"`
    RevealedRequirementIDs []string `json:"revealed_requirement_ids"` // never nil
    Gate                   string   `json:"gate,omitempty"`             // gate id when the question is a gate (R21)
    PersonaApproved        bool     `json:"persona_approved,omitempty"` // the persona approved that gate
}

// PersonaPrompter answers typed questions as a simulated user (satisfies services.Prompter).
type PersonaPrompter struct {
    persona    *models.Persona
    eventSink  EventSink // nil = no events
    runID      string
    clock      func() time.Time
    transcript []PersonaExchange
}
func NewPersonaPrompter(persona *models.Persona, eventSink EventSink, runID string, clock func() time.Time) (*PersonaPrompter, error)
func (prompter *PersonaPrompter) Ask(question models.Question) (models.Answer, error)
func (prompter *PersonaPrompter) Transcript() []PersonaExchange       // a copy
func (prompter *PersonaPrompter) RevealedRequirementIDs() []string    // unique, byte order, never nil
func (prompter *PersonaPrompter) ApprovedGates() []string             // gate ids approved, unique, byte order, never nil (R21)

// persona_prompter_rules.go
func CheckPersona(persona *models.Persona) error                                   // ErrPersonaInvalid on the first broken rule
func NormalizePersonaText(text string) string                                    // §4.6
func TouchedRequirements(persona *models.Persona, question models.Question) []models.HiddenRequirement
func GateForQuestion(question models.Question) (string, bool)                    // the gate id whose question id is question.ID (R19)
func AnswerGate(persona *models.Persona, gateID string, question models.Question) ([]string, bool, error) // values, approved, ErrPersonaGateUnanswered (R19)
func IsOverrideQuestion(question models.Question) bool                          // confirm whose ID or Slot ends in _override (R20)
```
`CheckPersona` rules, in order (the first broken one is the reason):

| # | rule | reason |
|---|---|---|
| 1 | persona not nil | `persona is missing` |
| 2 | `id` matches `^[a-z0-9][a-z0-9-]*$` | `id must match [a-z0-9][a-z0-9-]*` |
| 3 | `name` and `default_free_text_answer` not blank | `<field> is blank` |
| 4 | at least one hidden requirement | `a persona needs at least one hidden requirement` |
| 5 | requirement ids match `^H[1-9][0-9]*$` and are unique | `hidden requirement <n> id "<id>" must be H1, H2 …` / `hidden requirement id "<id>" appears twice` |
| 6 | `text` and `answer` not blank; `answer` ≤ `MaxAnswerTextBytes` (S19) | `<id>.text is blank` / `<id>.answer is blank` / `<id>.answer is longer than 65536 bytes` |
| 7 | at least one slot or keyword; no slot blank; no keyword blank after `NormalizePersonaText` | `<id> needs a slot or a keyword` / `<id> has a blank slot` / `<id> has a blank keyword` |
| 8 | `confirm` is blank, `yes` or `no` | `<id>.confirm must be yes, no or blank` |
| 9 | `recall.fields` not empty and each in `PersonaRecallFields`; `recall.contains_any` not empty, no blank entry | `<id>.recall.fields has unknown field "<f>"` / `<id>.recall needs fields and contains_any` |
| 10 | `gates` keys in byte order: no key ends in `_override` (→ `ErrPersonaGateOverride`); each key is in `PersonaGateQuestionIDs`; `sign_intent` and `accept` are `approve` or `reject`; `design_pick` is one letter `a`–`z` or `recommended` | `gates has unknown gate "<id>"` / `gates.<id> must be approve or reject` / `gates.design_pick must be a variant letter or recommended` |

### 4.6 Matching and answering
`NormalizePersonaText`: lower-case; every rune that is not a letter or digit (`unicode.IsLetter`, `unicode.IsDigit`)
becomes a space; runs of spaces become one; trim. The question text is `Text` + " " + every option `Value` and
`Label`, normalised. A keyword touches when `" " + text + " "` contains `" " + keyword + " "` (whole words; a phrase
must appear in order). `Why` is not read.

| kind | answer from the touched requirements (persona order) | revealed |
|---|---|---|
| `free_text` | the `answer` of every touched requirement, joined with one space | every touched requirement |
| `single_choice` | the first `choices` entry, over the touched requirements in order, that `MatchQuestionOption` accepts | the requirement it came from |
| `multi_choice` | every accepted `choices` entry of every touched requirement, resolved with `ResolveAnswerTexts` | every requirement that gave one |
| `confirm` | the `confirm` of the first touched requirement that has one | that requirement |
If the row gives nothing, R11 applies and nothing is revealed. Before this table, `Ask` checks `IsOverrideQuestion`
(→ `no`, R20) and then `GateForQuestion` (→ `AnswerGate`, R19); neither reads the hidden requirements. Events (R14): `question` data
`{"question_id","text","slot","kind"}`; `answer` data `{"question_id","text","used_default","revealed_requirement_ids"}`,
where `text` is the answer values joined with `, `; both with `schema_version` 1, `run_id` and `at` from the clock.
A gate answer adds `"gate":"<gate id>","persona_approved":<bool>` to the `answer` data (R21, D18).

Worked example (persona above): `{id: q3, slot: autonomy, kind: single_choice, text: "How much should run without you?", options: [L0, L1, L2, L3]}`
→ H2 touched by slot; choices `L1` matches → `Values ["L1"]`, revealed `[H2]`. `{id: q7, kind: free_text, text: "Anything else?"}`
→ nothing touched → `No preference; use your best judgement.`, revealed `[]`. `{id: q9, kind: confirm, text: "Should each application wait for your approval?"}`
→ `approval` keyword touches H2 → `yes`, revealed `[H2]`. `{id: pipeline.sign_intent, kind: confirm, default: no}` → gate
`sign_intent: approve` → `yes`, revealed `[]`, answer data `gate: sign_intent, persona_approved: true`. `{id: acceptance.decision,
kind: confirm, default: no}` → `accept` not listed → `no`, `used_default: true`, `persona_approved: false`.
`{id: G1_override, kind: confirm}` → `no` (R20), even though H2's `confirm` is `yes`.

### 4.7 Errors — `internal/apperrors/forgebench_tasks_personas_errors.go`
| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrPersonaInvalid` | `PersonaID, Reason string` | 2 | `persona_invalid` | `persona %q is not valid: %s` |
| `ErrBenchTaskFileInvalid` | `Path, Reason string; Err error` (Unwrap, may be nil) | 2 | `bench_task_file_invalid` | `<path>: <reason>` (the §4.3 reasons) |
| `ErrPersonaGateOverride` | `PersonaID, Gate string` | 2 | `persona_gate_override` | `persona %q lists override gate %q; a persona never approves an override` |
| `ErrPersonaGateUnanswered` | `PersonaID, Gate, Reason string` | 5 | `persona_gate_unanswered` | `persona %q cannot answer gate %q: %s` (reasons `not listed in gates`, `variant "a" is not an option`) |
`NewErrPersonaInvalid(personaID, reason string) error`; `NewErrPersonaGateOverride(personaID, gate string) error`;
`NewErrPersonaGateUnanswered(personaID, gate, reason string) error`; `NewErrBenchTaskFileInvalid(path, reason string, cause error) error`;
shape copies `internal/apperrors/project_errors.go`.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/bench_task.go, internal/models/persona.go | new | model | §4.1 | internal/models/project_state.go |
| 2 | internal/apperrors/forgebench_tasks_personas_errors.go (+ `_test.go`: exit codes and messages) | new | errors | §4.7 | internal/apperrors/project_errors.go |
| 3 | internal/assets/bench/tasks/<5 ids>/{task,persona,reference_spec}.yaml | new | assets | §4.4 seed files | S05 `x_posting_valid.yaml` (social reference) |
| 4 | internal/assets/bench_assets.go | new | assets | §4.2 embed | S14 recipe assets |
| 5 | internal/repositories/bench_task_repository.go | new | repository | §4.3; builds `apperrors.NewErrBenchTaskFileInvalid` | internal/repositories/project_repository.go; S38 variant repository (`ErrVariantFileCorrupt`) |
| 6 | internal/repositories/bench_task_repository_test.go, bench_task_repository_seed_test.go | new | tests | §7 repository and seed rows (seed test in package `repositories_test`) | internal/repositories/project_repository_test.go |
| 7 | internal/adapters/persona_prompter_rules.go, persona_prompter.go | new | adapter | §4.5, §4.6 | S19 `answer_file_prompter.go` |
| 8 | internal/adapters/persona_prompter_test.go, persona_prompter_rules_test.go | new | tests | §7 prompter rows | S19 answer-file prompter tests |
| 9 | docs/features/002-forge-v1/built/S59-forgebench-tasks-personas.md | new | docs | what was built, NOT RUN lines | docs/features/001-project-init/ |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | root with folders `b-task`, `a-task` and a file `README.md` | `["a-task", "b-task"]` |
| E02 | folder `My Task` | `ErrBenchTaskFileInvalid` `folder name "My Task" must match …` |
| E03 | folder without `task.yaml` | `is a task folder without task.yaml` |
| E04 | `FindTask("../secrets")`, `FindTask("")` | `task id … must match …`; no read outside the root |
| E05 | `FindTask("ghost")` | `errors.Is(err, fs.ErrNotExist)` |
| E06 | `task.yaml` with `difficulty: brutal` | loads (enums are not a repository rule); the seed test (R16) and S67 refuse it |
| E07 | unknown key `hidden: …` in `task.yaml` | `is not valid YAML: …field hidden not found…` |
| E08 | empty or comment-only `persona.yaml` / two documents | `is not valid YAML: yaml: the document is empty` / multiple documents |
| E09 | `schema_version: 2` in task or persona | `schema_version is 2, expected 1` |
| E10 | `id: other` in folder `job-search-agent` | `id "other" does not match its folder "job-search-agent"` |
| E11 | `persona_file: ../x.yaml`, `persona_file: sub/p.yaml`, `persona_file: p.json` | `persona_file must be a .yaml file name in the task folder` |
| E12 | `reference_spec_file: missing.yaml` | `references missing.yaml, which does not exist` |
| E13 | a 1 MiB + 1 byte file | `is larger than 1048576 bytes` |
| E14 | `FindPersona("/abs/p.yaml")` / `FindPersona("a/../p.yaml")` | `is not a valid path inside the task root` |
| E15 | persona with duplicate `H1` / `H0` / blank answer / `confirm: maybe` / recall field `signature` | `ErrPersonaInvalid` with the §4.5 reason, exit 2 |
| E16 | keyword `"!!!"` (blank after normalising) | `ErrPersonaInvalid` `<id> has a blank keyword` |
| E17 | question slot `Autonomy` vs persona slot `autonomy` | touched (any case) |
| E18 | keyword `submit` and question text `Submitted forms?` | not touched (whole words only) |
| E19 | keyword `time zone`, question `Which time-zone are you in?` | touched (`-` becomes a space) |
| E20 | keyword in an option label only (`options: [{value: wk, label: "Weekends too"}]`) | touched |
| E21 | single choice touched but no choice matches an option | R11 default path; nothing revealed |
| E22 | confirm touched, requirement has no `confirm`, question has no default | `no`; nothing revealed |
| E23 | free text touching H1 and H3 | `<H1 answer> <H3 answer>`; revealed `[H1, H3]` |
| E24 | multi choice touched by two requirements naming the same option | value once, in option order; both revealed |
| E25 | untouched single choice with `Default: L2` / with `Recommended: L1` only / with neither | `L2` used_default true / `L1` / first option |
| E26 | invalid question (blank id) | S19 `ErrInvalidQuestion` unchanged; transcript unchanged |
| E27 | the same question asked twice | answered twice; both in the transcript; revealed ids stay unique |
| E28 | event sink fails on the answer event | `Ask` returns the sink error; nothing recorded |
| E29 | non-English question text `¿Trabaja en remoto?` with keyword `remoto` | touched (unicode letters kept) |
| E30 | `nil` persona | `ErrPersonaInvalid` `persona is missing` (persona id `""`) |
| E31 | `gates: {G1_override: approve}` / `{sign_intent_override: approve}` | `ErrPersonaGateOverride` naming the key, exit 2 |
| E32 | `gates: {deploy: approve}` / `{sign_intent: yes}` / `{design_pick: B}` / `{design_pick: approve}` | `ErrPersonaInvalid` with the rule 10 reason |
| E33 | no `gates` block, sign question asked | `no`, `used_default` true, `persona_approved` false; nothing revealed |
| E34 | `sign_intent: approve` / `reject` | `yes` approved / `no` not approved; answer event has `gate` and `persona_approved` |
| E35 | `design_pick: recommended`, question recommends `b` with options `a`, `b` | `b`, approved |
| E36 | `design_pick: c`, options `a`, `b` / `design_pick` not listed | `ErrPersonaGateUnanswered` (`variant "c" is not an option` / `not listed in gates`), exit 5; no answer event; transcript unchanged |
| E37 | sign question whose text contains a hidden keyword (`approve`) and no `gates` block | still `no`: gate questions skip the keyword match |
| E38 | `G1_override` confirm, H2 has `confirm: yes` and keyword `approve` in the question text | `no`, nothing revealed |
| E39 | `accept: approve`, then `sign_intent: approve` both asked | `ApprovedGates()` = `[accept, sign_intent]` |

## 7. Test plan (TDD order)
Repository tests use `fstest.MapFS` trees written in the test file and the real `assets.BenchTaskFiles`. Prompter
tests use the job-search persona of §4.4 built as a struct in the test file, `testutil.FixedClock()` and S07's
`testutil.RecordingEventSink` (with `FailOnCall`). Tables for 3+ cases.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R03 | unit | TestListBenchTaskIDsReturnsFoldersInByteOrder | internal/repositories/bench_task_repository_test.go | E01 |
| T02 | R03 | unit | TestListBenchTaskIDsRejectsBadFolders | internal/repositories/bench_task_repository_test.go | E02, E03 |
| T03 | R04 | unit | TestFindBenchTaskLoadsPersonaAndReferenceSpec | internal/repositories/bench_task_repository_test.go | default and named file names; `Persona`, `ReferenceSpec` filled |
| T04 | R05 | unit | TestFindBenchTaskRejectsUnsafeIDsAndReportsMissingTasks | internal/repositories/bench_task_repository_test.go | E04, E05 |
| T05 | R06 | unit | TestFindBenchTaskRejectsBrokenFiles | internal/repositories/bench_task_repository_test.go | table E07–E13 with exact reasons and paths; `errors.As` to `*apperrors.ErrBenchTaskFileInvalid`, exit 2 |
| T06 | R06 | unit | TestFindBenchTaskDoesNotCheckEnums | internal/repositories/bench_task_repository_test.go | E06 |
| T07 | R07 | unit | TestFindPersonaReadsOnePersonaFile | internal/repositories/bench_task_repository_test.go | valid path; E14; E09 |
| T08 | R01, R02, R16 | unit | TestSeedBenchTasksLoadAndAreConsistent | internal/repositories/bench_task_repository_seed_test.go | 5 ids; each loads; enums valid; `CheckPersona` nil; `CheckSpec` 0 problems; each rule `ParseLedgerRules` ok; oracle connector/operation on a write node (or an `exactly 0 … in total` rule) |
| T09 | R17 | unit | TestSeedBenchTasksCoverTheFiveCategoriesAndTheInfeasibleJobSearch | internal/repositories/bench_task_repository_seed_test.go | categories set; job-search `partly_infeasible` with a gap keyword `terms` |
| T10 | R17 | unit | TestSeedSocialPostingReferenceIsTheS05Example | internal/repositories/bench_task_repository_seed_test.go | bytes equal `testutil.SpecTestdata(t, "x_posting_valid.yaml")` |
| T11 | R08 | unit | TestCheckPersonaRejectsEachBrokenRule | internal/adapters/persona_prompter_rules_test.go | table over rules 1–9 (E15, E16, E30); rule 10 is T24 |
| T12 | R08 | unit | TestNewPersonaPrompterRefusesAnInvalidPersona | internal/adapters/persona_prompter_test.go | `ErrPersonaInvalid`, exit 2 |
| T13 | R09 | unit | TestTouchedRequirementsMatchSlotsAndWholeWordKeywords | internal/adapters/persona_prompter_rules_test.go | E17–E20, E29 |
| T14 | R10 | unit | TestPersonaAnswersTouchedQuestionsByKind | internal/adapters/persona_prompter_test.go | §4.6 worked example; E23, E24 |
| T15 | R11 | unit | TestPersonaAnswersUntouchedQuestionsWithoutRevealing | internal/adapters/persona_prompter_test.go | E21, E22, E25; revealed empty |
| T16 | R12 | unit | TestPersonaNeverAnswersHiddenTextOrBackground | internal/adapters/persona_prompter_test.go | 12 scripted intake questions; no answer contains any `text`, the background, or an untouched answer |
| T17 | R09 | unit | TestPersonaPassesInvalidQuestionErrorsThrough | internal/adapters/persona_prompter_test.go | E26 |
| T18 | R13 | unit | TestPersonaTranscriptAndRevealedIDs | internal/adapters/persona_prompter_test.go | E27; `Transcript()` is a copy |
| T19 | R14 | unit | TestPersonaEmitsQuestionAndAnswerEvents | internal/adapters/persona_prompter_test.go | payload keys, `schema_version`, fixed clock, run id; nil sink emits nothing |
| T20 | R14 | unit | TestPersonaReturnsTheSinkErrorAndRecordsNothing | internal/adapters/persona_prompter_test.go | E28 |
| T21 | R15 | unit | TestPersonaIsDeterministic | internal/adapters/persona_prompter_test.go | two prompters, same questions → equal answers, transcripts, events |
| T22 | R08, R10 | e2e (handed to the spec that wires `forge exec --persona`, S72/S73) | TestExecWithPersonaRevealsOnlyAskedRequirements | tests/e2e/wave_10_e2e_test.go | real binary with scripted core: `forge exec --json --persona <task>/persona.yaml --stop-after intake "<request>"`; signed intent holds a revealed requirement; exit 0 |
| T23 | R06 | e2e (handed to the spec that wires `forge bench run`, S68) | TestBenchRunRefusesABrokenTaskFolder | tests/e2e/wave_08_e2e_test.go | `forge bench run --tasks <dir>` with a task that has `schema_version: 2` → non-zero exit naming the file |
| T24 | R18 | unit | TestCheckPersonaChecksTheGatesBlock | internal/adapters/persona_prompter_rules_test.go | E31 (`errors.As` to `*apperrors.ErrPersonaGateOverride`, exit 2), E32 table, empty block valid, rule order (rule 10 after rule 9) |
| T25 | R19 | unit | TestPersonaAnswersGateQuestionsOnlyFromTheGatesBlock | internal/adapters/persona_prompter_test.go | E33, E34, E35, E36 (exit 5, no answer event, transcript unchanged), E37 |
| T26 | R20 | unit | TestPersonaAnswersOverrideConfirmsNo | internal/adapters/persona_prompter_test.go | E38; `ID` and `Slot` forms |
| T27 | R21 | unit | TestPersonaRecordsGateApprovalsOnExchangesAndEvents | internal/adapters/persona_prompter_test.go | E39; `PersonaExchange.Gate` and `PersonaApproved`; `answer` data keys `gate`, `persona_approved`; non-gate answers have neither; `ApprovedGates()` never nil |
| T28 | R22 | unit | TestSeedPersonasListTheGatesNeededToReachSimulate | internal/repositories/bench_task_repository_seed_test.go | each of the 5 seed personas: `gates` equals `{sign_intent: approve, design_pick: recommended}`; no `accept`; `CheckPersona` nil |

## 8. Out of scope
- Running tasks, isolation, fake credentials and stubbed connectors (S67); scoring, including applying `recall`,
  gap `keywords` and the state oracle (S66); A/B pairs (S70); `forge exec --persona` (S72). No command and no wiring
  here: nothing for wire-wave-7 to register. S67 builds `repositories.NewBenchTaskRepository(assets.BenchTaskFiles,
  assets.BenchTaskDirectory)` (or `os.DirFS(--tasks)`, `"."`) and checks enums in its guards; S72 builds
  `NewBenchTaskRepository(os.DirFS(<dir of --persona>), ".").FindPersona(<base name>)` then `adapters.NewPersonaPrompter`.
- Keeping hidden files away from Forge's agents during a bench run: S67 must place `task.yaml`, `reference_spec.yaml`
  and the persona outside the run's project and `FORGE_DIR` (05-architecture.md §8.5).
- An LLM matcher for questions the keyword rules miss, and growing the set to the PRD's 40–60 tasks (M3 milestone).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should a model decide when a question touches a requirement that the keywords miss? | No: deterministic rules only (D03); an LLM matcher needs a `persona` agent profile, and S08 allows only seven profile names. |
| Q02 | Is phrase matching on intent JSON good enough for recall, or does S66 need a judge? | The `recall` check is data only; S66 decides how to apply it. |
| Q03 | Should an untouched confirm with no default be `yes` (cooperative user) or `no`? | `no` (D05): never approve a gate the persona was not asked about in its own terms. Gates are now answered only from the persona's `gates` block (03-answers.json Q04/Q05, decisions D25/D26; D15). |
| Q04 | Should the repository check enums (category, difficulty) itself? | No: repositories hold no validation (AGENTS.md §3); seed tests and S67 guards check them. |
| Q05 | Oracle check `exactly 0 … in total` has no node to match (job search). | Allowed without a matching node (§4.4). |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/repositories/ -run 'BenchTask|FindPersona|SeedBench|SeedSocial'
go test ./internal/adapters/ -run 'Persona|TouchedRequirements'
make verify
```

## 11. Research notes
See `.work/S59/research.md`.
- LLM user simulators leak hidden facts early ("premature disclosure") → deterministic reveal rules (D03, D04).
- Simulator choice moves scores by up to 9 points → no model in the persona loop by default (Q01).
- τ²-bench: answer only what the step needs → neutral default answers (D05, R11).
