# 06 · Contracts (binding)

Outside each spec's section 4, this file is **the only place** where command shapes, file formats,
exit codes, environment variables and cross-spec Go names are defined. A spec **refines** a contract
here (adds fields, methods, flags) and must not rename or contradict one. A spec that needs something
from another spec relies only on what is written here or in that spec's section 4.

Notation: `Sxx` = owning spec. "refines" = the owner may add to it; others may not.

---

## 1. Command surface

| command | owner | gate / notes |
|---|---|---|
| `forge init <name> [--goal]` | exists (refactored by S02) | — |
| `forge status [--json]` | S03 (changes output) | phase table, gates, build cost |
| `forge version` | exists | — |
| `forge intent show [--json]` · `forge intent validate` | S04 | — |
| `forge spec show [--json]` · `forge spec validate [--file]` · `forge spec schema` | S05 | `schema` prints the published JSON Schema |
| `forge lint [--file] [--json]` | S12 | exit 6 on any error-severity finding |
| `forge recipes list` · `forge recipes show <id>` | S14 | — |
| `forge intake "<goal>" [--answers file] [--use-defaults]` | S29 | ends at intent draft |
| `forge intent sign` | S29 | gate `intent_signed` |
| `forge gaps [--json]` · `forge gaps decide [--answers file]` | S37 | gate `gaps_acknowledged` |
| `forge design [--variants 1|2|3]` (default 1; one variant offers accept, change something or show alternatives) · `forge design pick <a|b|c>` · `forge diff <a> <b>` | S38, S05 | gate `variant_picked` |
| `forge compile [--target typescript|n8n|agent-sdk] [--out dir]` | S34 (command + typescript target); S57, S58 add targets | — |
| `forge build` | S46 | gate `build_compiled` |
| `forge simulate [--window 7d] [--faults] [--seed n]` | S44 | — |
| `forge accept [--answers file]` | S49 | gate `simulation_accepted` |
| `forge verify [--layer L0..L4] [--node id] [--k n] [--json]` | S54 | gate `verify_thresholds`; exit 6 fail, 7 blocked |
| `forge report [--file report.json] [--out file.html]` | S50 | — |
| `forge deploy --target local-cron` · `forge undeploy` · `forge runs` · `forge runs start [--scheduled]` (what cron/launchd calls) · `forge logs <run-id>` · `forge approvals` · `forge approve <run-id>` · `forge reject <run-id> --reason` | S51 | gate `canary_slo` |
| `forge monitor [--json]` | S55 | exit 6 when a monitor trips |
| `forge history` · `forge rollback [--to vX.Y.Z]` | S56 | — |
| `forge update "<change>"` | S63 | full §8.2 flow |
| `forge adopt <path>` | S64 | — |
| `forge claims recheck [--all]` | S65 | — |
| `forge recipes promote [--answers file]` | S60 | human review gate |
| `forge bench run [--tasks dir] [--filter] [--out dir]` | S67 | — |
| `forge bench score <run-dir> [--tasks] [--task]… [--skip-citation-check]` | S66 | exit 7 when the headline is withheld |
| `forge bench ab --baseline <binary> --candidate <binary>` | S70 | ship rule; exit 6 if it must not ship |
| `forge new "<goal>"` · `forge resume` · `forge research` | S69 | full pipeline, pauses at gates |
| `forge exec --json [--answers file] [--persona file] [--output-schema file] [--stop-after phase] "<goal>"` | S72 | headless; JSONL events on stdout |
| `forge metrics north-star [<project-dir>…] [--json]` | S74 (wave 12) | read-only; exit 0 when measured, 1 storage, 2 bad folder, 3 no project |
| `--ablation no-research\|l1-only` on `forge exec` and `forge bench ab` | S75 (wave 12) | ablated A/B verdict `ablated`, exit 6 (never shippable); refused outside a bench workspace (exit 2) |
| `forge bench contribute <run-id> --consent --category <c> --difficulty <d> [--feasibility f] [--redact term]…` | S76 (wave 12) | no `--consent` → exit 5, nothing read; draft for human review only |
| `forge probe [--node id] [--json]` · `forge deploy --probe` | S77 (wave 12) | read nodes only, every write refused; any non-pass → exit 6 |
| `forge diagram [--variant a\|b\|c] [--out file.mmd]` | S78 (wave 12) | Mermaid source on stdout |
| `forge eval labels` | S79 (wave 12) | acceptance labels → eval cases, idempotent |
| `forge design data-handling` | S80 (wave 12) | exit 3 not recorded, 4 stale; `forge design pick` exits 6 on undeclared egress |
| `forge runs` · `forge monitor` (changed) | S81 (wave 12) | add a `Notifications (n new):` block / `notifications` JSON field only when something is unseen |

Re-running a phase command whose phase already passed **marks every later phase `stale`** (S03's
`StartPhase` does this, so every phase command gets it for free).

## 2. Files Forge reads and writes

Paths under `.forge/` are relative to the FileStore root (`FORGE_DIR`). Paths marked *(root)* are relative to `FORGE_PROJECT_DIR`.

| path | format | owner (writes) | readers |
|---|---|---|---|
| `state.json` | JSON, `schema_version: 2` | S03 | everyone |
| `audit.jsonl` | JSONL `AuditEntry` | S03 | S37, S38, S63 |
| `events.jsonl` | JSONL `adapters.Event` | S07 | S72, S66 |
| `sessions/<session-id>.json` | JSON session record | S07 | builder only (never judges) |
| `intent.yaml` | YAML `IntentContract` | S04 (repo), S29 (writes via intake) | all phases |
| `research/claims.jsonl` | JSONL `Claim` | S06 (repo), S30, S31 | S23, S33, S37, S38, S65 |
| `research/facets.json` | JSON facet progress (resume) | S30 | S30 |
| `research/facet_outputs/<facet>.json` | staged facet output before claims are appended | S30 | S30 |
| `research/reference.json` | JSON `ReferenceWorkflow` | S06 (repo), S37 | S38, S47 |
| `research/gaps.json` | JSON `GapList` | S06 (repo), S37 | S38, S47 |
| `research/brief.md` | Markdown, generated | S37 | user |
| `research/pages/<sha256>.txt` | extracted page text (cache) | S31 | S31 |
| `spec.yaml` | YAML `WorkflowSpec` | S05 (repo), S38 | build, verify, deploy |
| `variants/<a|b|c>/spec.yaml`, `score.json`, `review.json`, `lint.json`, `variant.json` | VariantRecord written last | S38 | S38 |
| `reports/verify-<UTC yyyy-mm-ddThh-mm>.json` | JSON `VerifyReport` | S21 (repo), S54 | S50, S56, S62 |
| `reports/verify-<…>.html` | HTML | S50 | user |
| `reports/blocked-<…>.json` | JSON `BlockedReport` | S62 | user |
| `traceability.json` | JSON `TraceabilityMatrix` | S47 | S48, S54 |
| `judge/` | rubrics in use, held-out cases | S48 | judges only |
| `sim/<run-id>/ledger.jsonl` · `transcript.jsonl` · `summary.json` | ledger / sim output | S35 (TS writes), S44 (reads) | S48, S49 |
| `sim/fault-plans/<run-id>.json` · `sim/<run-id>/result.json` · `sim/latest.json` | fault plan used · Go-side L3 result · pointer to latest run | S44 | S48, S49, S54 |
| `judge/holistic/<run-id>.json` | holistic judge record (verdict, attempts, 2×2 agreement counts) | S48 | S54, S55 |
| `acceptance/labels.jsonl` | JSONL `AcceptanceLabel` | S49 | S40, S48 |
| `evals/<node-id>/results.json` | eval results | S40 (S41 writes nothing) | S54 |
| `evals/<node-id>/run/` | runtime state folder for eval runs (never the live `.forge/`) | S40 | S40 |
| `runs/<run-id>/agent_run.json` · `agent_events.jsonl` | agent-SDK target run record and events; eval mode writes `agent-eval-<12 hex>-<node>-<case>` runs (D26) | S58 | S54, S41 |
| `updates/current/{baseline,candidate}/project/.forge/` · `updates/current/update.json` · `updates/history/<id>.json` | update workspaces and records | S63 | S63, S65 |
| `deploy/deployment.json` | JSON `Deployment` | S51 | S55, S63 |
| `idempotency.jsonl` · `sim/<run-id>/idempotency.jsonl` | JSONL idempotency records (live / simulation) | S27 runtime | S35, S44, S51 |
| `deploy/runs.jsonl` · `deploy/run.lock` · `deploy/crontab.backup` · `deploy/scheduler.log` · `deploy/fake_scheduler.json` · `runs/<run-id>/output.log` | run index · single-live-run lock · crontab backup · scheduler log · fake scheduler state · run output | S51 | S55, S63 |
| `approvals/<run-id>.json` | pending/decided approval | S51 (Go) and S27 runtime | S51 |
| `runs/<run-id>/trace.jsonl` · `run.json` | production traces | S27 runtime | S51, S55 |
| `regressions/<run-id>.json` | immutable regression fixture per failed production run | S55 | S56, S63 |
| `alerts.jsonl` | JSONL `Alert` | S55 | S63 |
| `versions/<semver>/{spec.yaml, report.json, forge.lock, prompts/*, diff.json, meta.json}` · `versions/live.json` · `versions/index.json` | version store (meta.json written last) | S56 | S56, S63 (S51 runs read only the project folder + spec-hash check, S51 D19) |
| `proposals/recipes/<id>.md` | recipe update proposals | S60 | user |
| `forge.lock` *(root)* | YAML `ForgeLock` | S14 | S34, S56 |
| `src/`, `tests/`, `evals/`, `prompts/`, `package.json`, `tsconfig.json` *(root)* | generated TS project | S34, S39, S40, S43 | node |
| `judge/sim-inputs/<sim-run>/<fire>/inputs.jsonl` | JSONL `NodeInputRecord` (simulate mode only; judge-readable only, S08) | S79 (TS sim tracing) | S79 |
| `evals/<node-id>/…` labelled cases (`EvalCase.Label`, id `acceptance-<run>-<sample>`) | S40 eval files, extended | S79 | S40, S84 |
| `contributions/bench/<task-id>/{task.yaml, persona.yaml, reference_spec.yaml, contribution.json}` | draft ForgeBench task (S59 formats) | S76 | user (review) |
| `probes/<run-id>.json` | JSON `LiveProbeRecord` | S77 | user, S63 |
| `data_handling.json` | JSON `DataHandlingRecord` of the picked variant | S80 | S80 |
| `notifications.jsonl` · `notifications_seen.json` | JSONL `Notification` · `{schema_version, seen_count}` | S81 | S81 (`forge runs`, `forge monitor`) |

## 3. Exit codes (all added by S02 in wave 0; table in docs by S01)

| code | constant | meaning | example error |
|---|---|---|---|
| 0 | `ExitCodeSuccess` | success | — |
| 1 | `ExitCodeInternalError` | bug, disk failure | `ErrSavingProject` |
| 2 | `ExitCodeInvalidInput` | bad input shape | `ErrInvalidInput` |
| 3 | `ExitCodeNotFound` | missing project/artifact | `ErrProjectNotFound`, `ErrIntentNotFound` |
| 4 | `ExitCodeConflict` | already exists / already decided | `ErrProjectAlreadyInitialized` |
| 5 | `ExitCodeGateNotPassed` | phase order or a required gate is not approved yet | `ErrGateNotApproved`, `ErrPhaseOutOfOrder` |
| 6 | `ExitCodeCheckFailed` | a check ran and failed (lint, verify, monitor, A/B ship rule) | `ErrLintFailed`, `ErrVerificationFailed` |
| 7 | `ExitCodeBlocked` | work stopped and needs a human (fix budget spent, rejected must gap) | `ErrFixBudgetExhausted`, `ErrMustGapRejected` |
| 8 | `ExitCodePolicyRefused` | the use policy refuses the request (§14) | `ErrRequestRefused` |
| 9 | `ExitCodeDependencyUnavailable` | a needed tool is missing or broken (node, sidecar, codex, crontab) | `ErrSidecarUnavailable`, `ErrNodeNotInstalled` |
| 10 | `ExitCodeCancelled` | the user or a budget aborted the run | `ErrRunCancelled` |

Each domain's errors live in `internal/apperrors/<domain>_errors.go`, owned by the spec that introduces the domain.

## 4. Environment variables (each loaded by the owning spec's `internal/config/<domain>_config.go`)

| variable | default | owner |
|---|---|---|
| `FORGE_DIR` | `.forge` | exists |
| `FORGE_PROJECT_DIR` | `.` | S02 (`config.go`, the last change to it) |
| `FORGE_LOG_LEVEL` | `warn` | exists |
| `FORGE_CORE` | `sidecar-ts` (`sidecar-py`, `scripted`) | S07 |
| `FORGE_CORE_SCRIPT` | — (required when `scripted`) | S07 |
| `FORGE_BUILDER_MODEL` | `claude-opus-5-5` | S07 |
| `FORGE_HELPER_MODEL` | `claude-haiku-5-5` | S07 |
| `FORGE_SIDECAR_HOME` | `<dir of forge binary>/../sidecars`, else `./sidecars` | S09 |
| `FORGE_SIDECAR_TIMEOUT` | `30s` handshake, per-call from request | S09 |
| `FORGE_JUDGE` | `codex` (`core`, `scripted`) | S18 |
| `FORGE_CODEX_COMMAND` | `codex` | S18 |
| `FORGE_JUDGE_FALLBACK_MODEL` | `claude-sonnet-5-5` | S18 |
| `FORGE_NODE_COMMAND` | `node` | S34 |
| `FORGE_EVAL_LLM_FIXTURE` | — (test/e2e only: replay LLM outputs in eval runs) | S40 |
| `FORGE_FIX_MAX_TRIES` · `FORGE_FIX_TOKEN_BUDGET` | `3` · `200000` | S62 |
| `FORGE_CRONTAB_COMMAND` · `FORGE_LAUNCHCTL_COMMAND` · `FORGE_LAUNCH_AGENTS_DIR` · `FORGE_DEPLOY_RUN_TIMEOUT` | `crontab` · `launchctl` · `~/Library/LaunchAgents` · per spec | S51 |
| `FORGE_DEPLOYER` | `auto` (`crontab`, `launchd`, `fake`) | S51 |

## 5. Go contracts by spec

Only the names other specs depend on are listed. Owners add methods, fields and private helpers in their section 4.

### S02 · seams
```go
// internal/storage/file_store.go — FileStore gains:
AppendFile(relativePath string, data []byte) error        // creates folders; appends; no partial line on error
ListFiles(relativeDirectory string) ([]string, error)     // sorted relative paths, files only, non-recursive; missing dir → empty
DeleteFile(relativePath string) error                     // missing file → nil
// internal/services/parallel_runner.go
func RunBounded(ctx context.Context, tasks []func(context.Context) error, workerLimit int) []error // errors[i] for tasks[i]
// internal/cli/command_test_helpers_test.go
func runCommandForTest(t *testing.T, command *cobra.Command, standardInput string, arguments ...string) commandTestResult // {Stdout, Stderr, ExitCode}
// internal/app/app.go — App gains ProjectFileStore storage.FileStore (root = FORGE_PROJECT_DIR)
```

### S03 · phase state machine
```go
type ProjectPhase string // intake research design build verify simulate deploy monitor
type PhaseStatus string  // pending running passed blocked stale
type GateName string     // intent_signed gaps_acknowledged variant_picked build_compiled verify_thresholds simulation_accepted canary_slo
type ProjectState struct { SchemaVersion int /*2*/; Name, Goal string; Phase ProjectPhase; Phases map[ProjectPhase]PhaseRecord
    Gates []GateRecord; BuildCostUSD float64; CreatedAt, UpdatedAt time.Time }
type PhaseRecord struct { Status PhaseStatus; StartedAt, FinishedAt *time.Time; BlockedReason string }
type GateRecord struct { Gate GateName; Decision string /*approved|rejected*/; DecidedBy string /*user|verifier*/; DecidedAt time.Time; Note string }
type AuditEntry struct { At time.Time; Kind string; Subject string; Detail string; By string }
type PhaseService interface {
    CurrentState() (*models.ProjectState, error)
    StartPhase(phase models.ProjectPhase) error                 // guard: previous phase passed (except intake); re-run marks later phases stale
    RecordGate(gate models.GateRecord) error
    CompletePhase(phase models.ProjectPhase) error             // guard: the phase's gate approved
    BlockPhase(phase models.ProjectPhase, reason string) error
    AddBuildCost(costUSD float64) error
    AppendAudit(entry models.AuditEntry) error
}
```
Gate per phase: intake→intent_signed, research→gaps_acknowledged, design→variant_picked, build→build_compiled,
verify→verify_thresholds, simulate→simulation_accepted, deploy→canary_slo, monitor→(none).

### S04 · intent
```go
type IntentContract struct { SchemaVersion int; Goal, OwnerTimezone string; Trigger IntentTrigger
    Inputs []NamedSource; Outputs []NamedSource; Autonomy AutonomyLevel /*L0..L3*/; CanaryRuns int
    Constraints []string; SuccessCriteria []SuccessCriterion; Budget IntentBudget; FailurePolicy FailurePolicy
    Assumptions []Assumption; RegulatedDomain string; RecipeID string; Signature *IntentSignature }
type IntentTrigger struct { Type string /*schedule|webhook|poll|manual*/; Every string; Cron string }
type SuccessCriterion struct { ID string /*SC1…*/; Text string; Check string /*deterministic|judge|simulated-clock*/; Rubric string }
type Assumption struct { Slot, Value string; Assumed bool }
type IntentSignature struct { SignedBy string; SignedAt time.Time; ContentHash string /*sha256 of canonical intent without Signature*/ }
type IntentRepository interface { SaveIntent(*models.IntentContract) error; FindIntent() (*models.IntentContract, error); IntentExists() (bool, error) }
type IntentService interface { GetIntent() (*models.IntentContract, error); ValidateIntent() ([]models.ValidationProblem, error) }
// internal/assets/intent_schema_assets.go: var IntentSchemaJSON []byte
```

### S05 · workflow spec
```go
type WorkflowSpec struct { Version int; ID, Intent string; Trigger SpecTrigger; Nodes []SpecNode; Edges [][2]string
    Schemas map[string]JSONSchemaSubset; Secrets []string }
type SpecNode struct { ID, Kind /*trigger|action|llm|agent|transform|check|branch|map|wait|human|store*/ string
    Uses string; Effects string /*none|read|write|external_write*/; In map[string]string /*input → "node.out.field"*/
    Out NodeOutput; Prompt, Model string; IdempotencyKey string; Retry *RetryPolicy; Replay string /*safe|unsafe*/
    RateLimit string /*research://claims/Cnn*/; DataEgress []string; Tools []string; StepCap int; Timeout string
    Human *HumanGate; Covers []string /*SC ids*/; Verify NodeVerify }
type NodeVerify struct { Fixtures []string; Assert []string; Evals string; Mutants []string; K int }
type SpecRepository interface { SaveSpec(path string, spec *models.WorkflowSpec) error; FindSpec(path string) (*models.WorkflowSpec, error); SpecExists(path string) (bool, error) }
type SpecService interface { GetSpec(path string) (*models.WorkflowSpec, error); ValidateSpec(path string) ([]models.ValidationProblem, error); SpecHash(spec *models.WorkflowSpec) (string, error) }
// models.ValidationProblem { Path string /*e.g. nodes[2].effects*/; Message string } — defined by S04; S05 keeps its own SpecValidationProblem of the same shape (S05 D17, review R1 2026-11-28)
// internal/assets/workflow_spec_schema_assets.go: var WorkflowSpecSchemaJSON []byte
```
Because S04 and S05 are in the same wave, **S05 defines its own `models.SpecValidationProblem`** with the same fields; S11 may later alias them. Default spec path is `spec.yaml`; variants use `variants/<x>/spec.yaml`.

### S06 · research artifacts
```go
type Claim struct { ID string /*C1…*/; Facet string /*best_practice|platform|legal|failure_modes|prior_art|benchmarks*/
    Claim string; Level string /*must|should|could|info*/; Sources []ClaimSource; Corroboration int
    Confidence string /*high|medium|low*/; Status string /*unverified|verified|single_source|rejected*/
    AppliesTo []string; CheckedAt *time.Time; Stale bool }
type ClaimSource struct { URL, Quote string; Retrieved, Published string /*YYYY-MM-DD or YYYY-MM*/; Primary bool }
type ReferenceWorkflow struct { Steps []ReferenceStep }  // ReferenceStep{ Order int; Text string; ClaimIDs []string }
type Gap struct { ID string /*G1…*/; Severity string /*must|should|could*/; RequestSays, PracticeSays string; ClaimIDs []string
    Decision string /*pending|adopted|rejected|deferred*/; Reason string; Override bool }
type GapList struct { SchemaVersion int; Gaps []Gap }
type ResearchRepository interface { AppendClaims([]models.Claim) error; FindClaims() ([]models.Claim, error); ReplaceClaims([]models.Claim) error
    SaveReference(*models.ReferenceWorkflow) error; FindReference() (*models.ReferenceWorkflow, error)
    SaveGaps(*models.GapList) error; FindGaps() (*models.GapList, error); SaveBrief(markdown []byte) error }
```

### S07 · core adapter contract
```go
type CoreAdapter interface {
    Run(ctx context.Context, request AgentRunRequest, sink EventSink) (AgentRunResult, error)
    Fork(ctx context.Context, sessionID string) (string, error)   // returns the new session id
}
type AgentRunRequest struct { RunID, ProfileName, SystemPrompt, Prompt, Model string; AllowedTools, WriteAllowlist []string
    MaxTurns, TokenBudget int; OutputSchemaJSON []byte; ResumeSessionID, WorkingDirectory string }
type AgentRunResult struct { SessionID, FinalText string; StructuredOutputJSON []byte; Usage Usage; StopReason string /*completed|max_turns|budget|aborted|error*/ }
type Usage struct { Model string; InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens int; CostUSD float64 }
type Event struct { At time.Time; RunID, Type string /*run_started|assistant_text|tool_call|tool_result|gate_decision|usage|run_finished|error|phase_changed|question|answer*/; Data json.RawMessage }
type EventSink interface { Emit(event Event) error }
type JudgeAdapter interface { Judge(ctx context.Context, request JudgeRequest) (JudgeResult, error) }
type JudgeRequest struct { RunID, RubricText string; MaterialsJSON, OutputSchemaJSON []byte; Model string }
type JudgeResult struct { VerdictJSON []byte; ModelFamily string; FellBack bool; Usage Usage }
// scripted implementations for tests/e2e: NewScriptedCoreAdapter(scriptPath) / NewScriptedJudgeAdapter(scriptPath)
// services.EventLogService (S07) — an EventSink that appends to events.jsonl and redaction-ready (S13 hooks in via wiring)
```

### S08 · agent profiles and tool-call gate
```go
type AgentProfile struct { Name string /*interviewer|researcher|architect|builder|verifier|judge|spec_reviewer*/; Model, SystemPromptFile string
    Mode string /*plan|build|readonly*/; AllowedTools, WriteAllowlist, ReadDenylist []string; MaxTurns, TokenBudget int; ExternalWrites string /*deny|capture|allow*/ }
type ToolCallRequest struct { Phase, ProfileName, ToolName string; InputJSON []byte; TargetPath string; EffectClass string /*read|write|external_write|unknown*/ }
type ToolCallDecision struct { Allow, Capture bool; Reason string }
type ProfileRepository interface { FindProfile(name string) (*models.AgentProfile, error); ListProfiles() ([]models.AgentProfile, error) }
type ToolGateService interface { DecideToolCall(request models.ToolCallRequest) models.ToolCallDecision } // never errors: any internal failure → deny
```
Profiles load from `internal/assets/profiles/*.yaml` with a project override in `.forge/profiles/*.yaml`.

### S09 · sidecar client
```go
type Client interface {
    Call(ctx context.Context, method string, params any, result any) error
    Capabilities() []string
    Close(ctx context.Context) error
}
type Handlers struct { OnNotification func(method string, params json.RawMessage); OnRequest func(method string, params json.RawMessage) (any, error) }
func Start(ctx context.Context, spec ProcessSpec, handlers Handlers) (Client, error) // spawns, runs sidecar.hello, checks protocol_version
type ProcessSpec struct { Language string /*typescript|python*/; Command []string; WorkingDirectory string; Env []string; HandshakeTimeout time.Duration }
```

### S10 · cron
```go
type Schedule struct { /* parsed */ }
func Parse(expression string) (Schedule, error)               // 5-field cron, plus "daily HH:MM", "weekday HH:MM", "every N minutes|hours"
func NextFireTimes(schedule Schedule, location *time.Location, from time.Time, until time.Time) []time.Time
func CountFireTimes(schedule Schedule, location *time.Location, from, until time.Time) int
// internal/assets/conformance_assets.go: var CronConformanceJSON []byte  (shared with the TS runtime, S26)
```

### S12 · lint engine
```go
type LintFinding struct { RuleID string /*L0-01…*/; Severity string /*error|warning*/; NodeID, Message string }
type LintInput struct { Spec *models.WorkflowSpec; Intent *models.IntentContract; Claims []models.Claim; Now time.Time
    ProjectedMonthlyCostUSD float64; CostKnown bool; TestIndex map[string][]string /*SC id → test ids; empty before build*/ }
type Rule interface { ID() string; Title() string; Check(input LintInput) []models.LintFinding } // package lintrules
type SpecLintService interface { LintSpec(specPath string) (models.LintReport, error) } // LintReport{ Findings; RulesRun int; Passed bool }
```
Rule ids: L0-01 dag-acyclic-and-reachable (S12) · L0-02 inputs-bound-and-types-match (S12) · L0-03 external-write-reliability (S23) ·
L0-04 autonomy-human-gate (S23) · L0-05 no-literal-secrets (S23) · L0-06 rate-limit-bound-to-verified-claim (S23) ·
L0-07 success-criteria-traceable (S23) · L0-08 projected-cost-within-budget (S22) · L0-09 data-egress-declared (S23) ·
L0-17 can-be-built (feature 012: everything the build for the chosen framework would refuse; the rule lists the broken spec rules and then calls the target's own `CheckSpec`) · L0-18 field-formats (feature 012: warns when a `*_at`, `*_date`, `url` or `email` field has no `format`, with the suggested format). `forge update` lints its proposal
with the same rules before the build and sends the errors to its one repair.

### S13 · secrets
```go
func ParseSecretReference(value string) (models.SecretReference, bool)   // "$NAME" or "!command"; package services or validators (owner decides)
type SecretScanner interface { FindLiteralSecrets(text string) []models.SecretMatch }
type LiteralSecretFinder interface { FindLiteralSecrets(text string) []models.SecretMatch } // package logger; avoids a services import cycle (S13 review)
func NewRedactingHandler(next slog.Handler, finder LiteralSecretFinder) slog.Handler  // package logger, new file; also NewRedacting(level, finder), NewRedactingWithWriter(writer, level, finder)
func RedactText(text string, scanner SecretScanner) string
```

### S14 · recipes
```go
type Recipe struct { ID /*social/x-posting*/, Version, Title, Description string; Keywords []string; Slots []RecipeSlot; Checklist []string; KnownLimits []string; Body string }
type RecipeSlot struct { ID, Question string; Options []string; Default string; Leverage int /*higher asked first*/; Required bool; IntentField string }
type RecipeRepository interface { ListRecipeSummaries() ([]models.RecipeSummary, error); FindRecipe(id string) (*models.Recipe, error) }
type RecipeService interface { MatchRecipe(goal string) (*models.RecipeSummary, error); PinRecipe(id, version string) error /*writes forge.lock*/ }
type ForgeLock struct { SchemaVersion int; Recipes []LockedItem; Connectors []LockedItem; Prompts []LockedItem } // LockedItem{ID, Version, Hash}
```

### S17 · sidecar core adapter · S18 · judge adapters
```go
func NewSidecarCoreAdapter(starter SidecarStarter, decider ToolCallDecider) ClosableCoreAdapter // starts the sidecar lazily on first Run/Fork (S17 Q05; a running client can't be passed because sidecar.Start fixes its handlers)
type ToolCallDecider interface { DecideToolCall(request models.ToolCallRequest) models.ToolCallDecision } // satisfied by S08's service
func NewCodexJudgeAdapter(codexCommand string, runner ProcessRunner) adapters.JudgeAdapter
func NewCoreJudgeAdapter(core adapters.CoreAdapter, judgeProfile models.AgentProfile) adapters.JudgeAdapter // fresh context, FellBack=true when used as fallback
```

### S19 · prompter
```go
type Question struct { ID, Slot, Text, Kind /*single_choice|multi_choice|free_text|confirm*/ string; Options []QuestionOption; Default string; Recommended string; Why string }
type Answer struct { QuestionID string; Values []string; UsedDefault bool }
type Prompter interface { Ask(question models.Question) (models.Answer, error) } // package services (port)
// implementations: cli.NewTerminalPrompter(in io.Reader, out io.Writer); adapters.NewAnswerFilePrompter(path) (one JSON object `{"schema_version": 1, "answers": {questionID|slot: value}}`, ≤ 1 MiB; S19 D11)
```

### S21 · reports
```go
type CheckStatus string // pass fail warn error_infra unknown skipped
type VerifyReport struct { SchemaVersion int; Workflow, SpecHash, Verdict /*pass|pass_with_warnings|fail|blocked|error*/ string
    Layers map[string]LayerResult /*"L0".."L5"*/; Cost ReportCost; CreatedAt time.Time; JudgeFellBack bool }
type LayerResult struct { Status CheckStatus; Rules int; Nodes []NodeResult; Edges []EdgeResult; Simulation *SimulationResult; Criteria []CriterionResult; Notes []string; JudgeHumanAgreement *float64 }
type NodeResult struct { ID, Kind string; Status CheckStatus; Metrics map[string]string; Failures []CheckFailure }
type CheckFailure struct { Assertion, Message, NodeID string }
type TraceabilityMatrix struct { Criteria []TracedCriterion }  // TracedCriterion{ ID, Text string; Covers []CoverRef; Status CheckStatus }
func AggregateVerdict(layers map[string]models.LayerResult, mandatoryLayers []string) string // services; unknown or error_infra on a mandatory layer is never pass
type ReportRepository interface { SaveReport(*models.VerifyReport) (path string, err error); FindLatestReport() (*models.VerifyReport, error); FindReport(relativePath string) (*models.VerifyReport, error) } // S21 §4 adds further fields; hashes are bare lowercase hex
```

### S22 · cost
```go
type ModelPrice struct { Model string; InputPerMillionUSD, OutputPerMillionUSD, CacheReadPerMillionUSD float64 }
type CostProjection struct { RunsPerMonth int; LLMUSDPerMonth, APIUSDPerMonth, TotalUSDPerMonth float64; PerNode map[string]float64; Assumptions []string }
type CostService interface { PriceUsage(usage adapters.Usage) (float64, error); ProjectMonthlyCost(spec *models.WorkflowSpec, intent *models.IntentContract) (models.CostProjection, error) }
```

### S24 · policy · S25 · slot engine
```go
type PolicyVerdict struct { Decision string /*allow|refuse|allow_with_conditions*/; Category string; Reasons []string; Alternatives []string; ForcedAutonomy string; RegulatedDomain string }
type UsePolicyService interface { ClassifyRequest(ctx context.Context, goal string) (models.PolicyVerdict, error) }
type SlotState struct { Slot RecipeSlot; Filled bool; Value string; Confidence string /*high|low*/; Assumed bool }
type SlotEngine interface { OpenSlots(intent *models.IntentContract, recipe *models.Recipe) []models.SlotState
    AmbiguityScore(states []models.SlotState) int; NextQuestions(states []models.SlotState, budgetLeft int) []models.Question
    ApplyAnswer(intent *models.IntentContract, slot models.RecipeSlot, answer models.Answer) error; UntestableCriteria(intent *models.IntentContract) []string }
```

### S26 / S27 / S34 / S35 · generated TypeScript (see §7)
```go
type NodeRunner interface { Run(ctx context.Context, request NodeRunRequest) (NodeRunResult, error); CheckVersion(ctx context.Context) (string, error) } // S34, internal/adapters
type NodeRunRequest struct { Directory string; Arguments, Environment []string; Timeout time.Duration }
type NodeRunResult struct { ExitCode int; Stdout, Stderr []byte; Duration time.Duration }
type CompileTarget interface { Name() string; Compile(spec *models.WorkflowSpec, intent *models.IntentContract, out storage.FileStore) (models.CompileResult, error) } // S34, package services
type CompileResult struct { Target string; Files []string; TemplatedFiles, LLMFiles int; SpecHash string }
```

### Later services (owners define the rest in section 4)
| interface | owner | key method |
|---|---|---|
| `IntakeService` | S29 | `RunIntake(ctx, request, prompter) (*models.IntentContract, error)`; `SignIntent(ctx, requests.SignIntentRequest) (*models.IntentContract, error)` (D15) |
| `ResearchFacetService` | S30 | `RunFacets(ctx, intent) ([]models.Claim, error)` |
| `QuoteVerifierService` | S31 | `VerifyClaims(ctx, claims) ([]models.Claim, error)` |
| `WebFetcher` (adapter) | S31 | `Fetch(ctx, url) (FetchedPage, error)` |
| `SpecReviewService` | S32 | `ReviewSpec(ctx, specPath) (models.SpecReview, error)` |
| `DesignScoringService` | S33 | `ScoreVariant(spec, intent, claims, cost) models.DesignScore` |
| `GapService` | S37 | `AnalyzeGaps(ctx) (*models.GapList, error)`; `DecideGaps(prompter) error` |
| `DesignService` | S38 | `RunDesign(ctx, count, prompter) (models.DesignOutcome, error)`; `ProposeVariants(ctx, count) ([]models.DesignVariant, error)`; `PickVariant(letter) error`; `DiffVariants(a, b) (models.VariantDiff, error)` (D17) |
| `TestGenerationService` | S39 | `GenerateNodeTests(spec, out) ([]string, error)` |
| `LLMEvalService` | S40 | `EvaluateNode(ctx, nodeID, k) (models.NodeResult, error)` |
| `TrajectoryEvalService` | S41 | `EvaluateAgentNode(ctx, nodeID) (models.NodeResult, error)` |
| `L1RunnerService` | S42 | `RunNodeTests(ctx, nodeIDs) (models.LayerResult, error)` |
| `EdgeTestService` | S43 | `RunEdgeTests(ctx) (models.LayerResult, error)` |
| `SimulationService` | S44 | `Simulate(ctx, request) (models.LayerResult, string /*run id*/, error)` |
| `BuildService` | S46 | `Build(ctx) (models.BuildResult, error)` |
| `TraceabilityService` | S47 | `BuildMatrix(ctx) (*models.TraceabilityMatrix, error)` |
| `HolisticJudgeService` | S48 | `JudgeWorkflow(ctx, simulationRunID) (models.LayerResult, error)` |
| `AcceptanceService` | S49 | `CollectAcceptance(ctx, simulationRunID, prompter) (models.AcceptanceResult, error)` |
| `ReportRenderService` | S50 | `RenderHTML(report) ([]byte, error)` |
| `DeployService` / `Deployer` (adapter) | S51 | `Deploy(ctx, target)`; `Install(entry)` / `Uninstall(id)` |
| `SpecDiffService` | S52 | `Diff(old, new) models.SpecDiff`; `Impact(diff, spec) models.ImpactAnalysis`; `PlanReverify(diff, impact) models.ReverifyPlan` |
| `VerifyService` | S54 | `Verify(ctx, requests.VerifyRequest) (*models.VerifyReport, error)`; `RunVerification(...) (VerifyOutcome, error)`; scoped runs via `VerifyRequest.ScopedNodeIDs` (D18) |
| `MonitorService` | S55 | `CheckMonitors(ctx) (models.MonitorReport, error)` |
| `VersionService` | S56 | `RecordVersion`, `History`, `Rollback`, `CanPromote(candidate, live)` |
| `FixLoopService` | S62 | `VerifyUntilGreen(ctx, request) (*models.VerifyReport, *models.BlockedReport, error)` |
| `UpdateService` | S63 | `Update(ctx, change string, prompter) (models.UpdateResult, error)` |
| `PipelineService` | S69 | `RunNew(ctx, goal, prompter, sink) error`; `Resume(ctx, prompter, sink) error` |

## 6. Sidecar protocol (S09 owns `sidecars/protocol/`; S15, S16 implement)

JSON-RPC 2.0, one JSON object per line on stdin/stdout, UTF-8. stderr = logs. `protocol_version: 1`.

| direction | method | params → result |
|---|---|---|
| Forge → sidecar | `sidecar.hello` | `{forge_version}` → `{protocol_version, language, sdk_version, capabilities: ["agent.run","agent.fork","agent.abort","text.extract"…]}` |
| Forge → sidecar | `agent.run` | `AgentRunRequest` (snake_case JSON of §5 S07) → `AgentRunResult` |
| Forge → sidecar | `agent.fork` | `{session_id}` → `{session_id}` |
| Forge → sidecar | `agent.abort` | `{run_id}` → `{aborted: bool}` |
| Forge → sidecar | `text.extract` (Python only) | `{html, url}` → `{text, title}` |
| Forge → sidecar | `sidecar.shutdown` | `{}` → `{}` then the process exits |
| sidecar → Forge (notification) | `agent.event` | `{run_id, event: Event}` |
| sidecar → Forge (request) | `gate.decide_tool_call` | `ToolCallRequest` → `ToolCallDecision`; timeout (5 s) or error ⇒ deny |

Error codes: `-32001` capability not supported · `-32002` run aborted · `-32003` upstream SDK error · `-32004` budget exceeded · standard `-32700…-32603`.

## 7. Generated TypeScript project (S34 owns the layout)

```
<project root>/
  package.json  tsconfig.json  forge.lock
  src/runtime/…            copied verbatim from internal/assets/typescript/runtime/ (S26, S27, S35)
  src/workflow.ts          the DAG: node order, edges, trigger (generated)
  src/main.ts              entry: --run-once | --simulate --window 7d [--faults plan.json] | --eval-node <id> --case <file>
  src/nodes/<node-id>/node.ts   template wrapper per kind (retry, idempotency, tracing, effect gate)
  src/nodes/<node-id>/body.ts   llm/agent/transform/check/branch: LLM-written (S46) or a .stub.tmpl stub written only when absent (S34)
  src/forge/*.ts            plain TS helpers copied verbatim (S34)
  prompts/<node-id>.md
  tests/nodes/<node-id>.test.ts    S39      tests/edges/<from>__<to>.test.ts   S43
  tests/fixtures/…                 S39      evals/<node-id>/cases.jsonl         S40
```
Runtime modules (TypeScript, zero npm dependencies, runnable with `node --test` and type stripping, Node ≥ 22.18):

| module | owner | exports |
|---|---|---|
| `clock.ts` | S26 | `Clock`, `SystemClock`, `VirtualClock` (advanceTo, now) |
| `cron.ts` | S26 | `parseSchedule`, `nextFireTimes` — passes `internal/assets/conformance/cron_cases.json` |
| `retry.ts` | S26 | `withRetry(operation, policy, clock)`; honours `Retry-After`; exponential backoff with jitter (seeded) |
| `errors.ts` | S26 | `ConnectorError{status, retryAfterSeconds}`, `TimeoutError`, `MalformedResponseError` |
| `llm_client.ts` | S26 | `LlmClient` interface + `createAnthropicLlmClient()` loaded lazily only in live mode |
| `idempotency_store.ts` | S27 | `IdempotencyStore` (file-backed): `begin(key)`, `commit(key, outcome)`, `lookup(key)` |
| `effect_gate.ts` | S27 | `EffectGate` mode `live|simulate`; simulate → ledger, never calls the connector |
| `ledger.ts` | S27 | `LedgerEntry{at, run_id, node_id, connector, operation, payload, idempotency_key}`; `appendLedger` |
| `tracing.ts` | S27 | `Span{run_id, node_id, started_at, latency_ms, inputs_hash, output, cost_usd, version, status, cost_source?, tokens?, model_calls?: [{model, input_tokens, output_tokens}]}` (the last three only when the node called a model, feature 012) |
| `connector_client.ts` | S27 | `ConnectorClient` interface; fixture client; MCP client loaded lazily in live mode |
| `approvals.ts` | S27 | human node queue under `.forge/approvals/` |
| `sim/run_simulation.ts` | S35 | virtual-clock driver, fault plan (`429|timeout|kill`), writes `.forge/sim/<run-id>/…` |

## 8. Ids and enums used everywhere
`SC1…` success criteria · `C1…` claims · `G1…` gaps · `L0-01…` lint rules · node ids `[a-z][a-z0-9_]*`, at most 100 characters ·
variants `a|b|c` · run ids `run-<UTC yyyymmddThhmmss>-<6 hex>` · versions semver `vMAJOR.MINOR.PATCH` · generated-code version string `spec-<12 hex>` (S34; never parse as semver) · hashes bare lowercase hex (never `sha256:`).

## 9. Bench files (outside `.forge/`)
| path | written by | read by |
|---|---|---|
| `<run-dir>/<task-id>/workspace/.forge/` (child FORGE_DIR) · `<run-dir>/<task-id>/stdout.jsonl` | S67 (child `forge exec`) | S66, S70 |
| `<task>/persona.yaml` with `gates:` block (only listed gates approved; overrides always refused) | S59 | S72 (D25) |
| `<out>/ab/<run-id>/ab_result.json` | S70 | user |

## 10. Wave 12 additions (D27–D37, 2026-12-09)
- Event types: 13th type `ablation_applied` (S75; S07's closed list extended, D35).
- `ab_result.json`, `Scorecard`, `ScorecardTask`, `ScorecardHeadline` gain `ablation` (omitempty; S75).
- TS runtime: `EffectMode` adds `"probe"` (S77); simulate-mode tracing records node inputs to the judge-only path above (S79).
- DeployService decorator chain, built by S85: S51 → S75 ablation guard → S65 claim check → S81 monitors → S77 probe (outermost).
- `UpdateDependencies.LiveProbeService` is optional; nil when a probe is needed → exit 9 (S77).
- New typed errors use existing exit codes only (1–10); notable: `ErrAblatedGateNotDeployable` 5, `ErrAblatedCandidateNotShippable` 6, `ErrDataHandlingUndeclared` 6, `ErrLiveProbeUnavailable` 9.
- Embedded content: recipes 3 → 10 (S82), ForgeBench seed tasks 5 → 20 (S83).

