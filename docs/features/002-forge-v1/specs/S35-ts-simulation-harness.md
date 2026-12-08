# S35 · TypeScript simulation harness

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 4 · **Depends on:** S26, S27
- **Requirements covered:** REQ-F07
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
The PRD's third verification layer (L3, PRD §10.3, `00-prd.md:628-632`) runs the whole workflow over its time
horizon on a virtual clock. Every `external_write` goes through the tool-call gate into a stub ledger, reads use
fixtures, and random 429s, timeouts and a mid-run process kill are injected. Afterwards the ledger must show no
duplicates and no lost items. Today nothing can do this: `internal/assets/` does not exist yet, S26 brings the clock,
cron, retry and LLM client, and S27 brings the idempotency store, effect gate, ledger and connector client
(`06-contracts.md:405-421`). The piece that drives a generated workflow through a week of virtual time, injects faults
from a seeded plan, restarts after a kill and writes the outputs that S44, S48 and S49 read
(`06-contracts.md:72`) is missing. This spec adds that driver as TypeScript modules under
`internal/assets/typescript/runtime/sim/`. S26's folder embed copies them into every generated project with no Go
change (S26 spec R32, E37).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `runSimulationFromArguments(argv, workflow)` gets `--window <n>(h\|d)` THE SYSTEM SHALL parse the window into milliseconds. IF the window is missing, does not match `^[1-9][0-9]{0,3}(h\|d)$`, or is above 90 days THEN it SHALL refuse with `SimulationError` reason `invalid_window` and return exit code 2. |
| R02 | WHEN `--start <RFC 3339>` is given THE SYSTEM SHALL start the virtual clock at that instant. IF it is not a full RFC 3339 date-time with `Z` or an offset THEN it SHALL refuse with reason `invalid_start` (exit 2). WHEN it is absent THE SYSTEM SHALL use the current real time cut down to the whole minute. |
| R03 | WHEN `--run-id` is given THE SYSTEM SHALL use it if it matches `^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$`, else refuse with reason `invalid_arguments` (exit 2). WHEN it is absent THE SYSTEM SHALL make one from the real UTC time and 3 random bytes. |
| R04 | IF `argv` holds a flag other than `--simulate`, `--window`, `--start`, `--run-id`, `--faults`, `--seed`, `--project`, or a flag without its value, or `--seed` is not an integer from 0 to 4294967295 THEN THE SYSTEM SHALL refuse with reason `invalid_arguments` (exit 2) and name the flag. |
| R05 | IF `<project>/.forge/sim/<run-id>/` already exists THEN THE SYSTEM SHALL refuse with reason `run_exists` (exit 2) and change nothing on disk. |
| R06 | WHEN `--faults <file>` is given THE SYSTEM SHALL read it as a §4.4 fault plan, strictly: unknown keys, `schema_version` other than 1, more than 100 rules, a file above 1 MiB, invalid JSON, or any rule that breaks a §4.4 row SHALL be refused with reason `invalid_fault_plan` (exit 2) and a message that names the JSON path. WHEN no plan is given THE SYSTEM SHALL use an empty plan (no faults, every approval `approved`). |
| R07 | THE SYSTEM SHALL choose the seed as: the `--seed` flag, else the plan's `seed`, else 1, and record the chosen seed in the transcript and summary. |
| R08 | WHILE a fault rule has `probability` THE SYSTEM SHALL decide each matching call by drawing `createSeededRandom(seedFromText("<seed>:<fire>:<attempt>:<call>:<rule index>"))()` and injecting when the draw is below the probability, so each decision depends only on those five values. WHILE a rule has `fire` and `call` THE SYSTEM SHALL inject it only on that call of that fire's first attempt. The first matching rule in plan order wins; a call gets at most one fault. |
| R09 | WHEN the workflow trigger is `schedule` or `poll` THE SYSTEM SHALL plan fire times with S26 `nextFireTimes(parseSchedule(schedule), timeZone, start, end)` over the window `(start, end]`. WHEN it is `webhook` or `manual` THE SYSTEM SHALL use its `events` instants that fall in the same window, in ascending order. |
| R10 | IF the schedule or time zone is invalid, or a `webhook`/`manual` trigger has no event instants at all THEN THE SYSTEM SHALL refuse with reason `invalid_workflow` (schedule or zone) or `no_fire_times` (no events) and exit 2. IF more than 10 000 fires are planned THEN it SHALL refuse with reason `too_many_fires` (exit 2). A schedule that fires zero times in the window SHALL complete with zero fires. |
| R11 | THE SYSTEM SHALL give fire `n` (1-based) the fire run id `run-<scheduled UTC yyyymmddThhmmss>-<first 6 hex of seedFromText("<run id>:<n>") as 8 lowercase hex>`, and keep that id across restarts of the same fire. |
| R12 | WHEN fires run THE SYSTEM SHALL use one S26 `VirtualClock` for the whole simulation, run the fires one after another in ascending scheduled order, and before each fire call `advanceTo(scheduled)` when the clock is earlier. WHEN the clock is already later THE SYSTEM SHALL start the fire at once and record `late_by_ms`. |
| R13 | WHEN a fire attempt starts THE SYSTEM SHALL build a fresh `SimulationRuntime` (§4.3) whose effect gate is S27's in `simulate` mode writing `<run dir>/ledger.jsonl`, whose idempotency store reads and writes `<run dir>/idempotency.jsonl`, whose connector client is S27's fixture client, and whose every `now` is `() => clock.now()`. |
| R14 | WHEN a fire attempt starts THE SYSTEM SHALL call `workflow.runOnce(context)` with the §4.2 context and wait for it; no two fires and no two attempts run at the same time. |
| R15 | THE SYSTEM SHALL give each fire a seed `seedFromText("<seed>:<fire>")` in `context.seed`, so retry jitter inside the workflow is deterministic. |
| R16 | WHEN a `429` rule is injected THE SYSTEM SHALL throw S26 `ConnectorError` with status 429, the call's connector and operation, and `retryAfterSeconds` from the rule (left out when the rule has none), before the call reaches the connector, gate or LLM client. |
| R17 | WHEN a `timeout` rule is injected THE SYSTEM SHALL advance the virtual clock by `timeout_seconds` (default 30) and then throw S26 `TimeoutError` with `timeoutMilliseconds`, before the call reaches the connector, gate or LLM client. |
| R18 | WHEN any fault is injected THE SYSTEM SHALL append a `fault_injected` transcript event naming fire, attempt, call number, kind, connector and operation. |
| R19 | WHEN a `kill` rule matches a call THE SYSTEM SHALL let that call finish (an effect is in the ledger) and then throw `SimulatedKillError` from the wrapper, before the workflow can commit the idempotency outcome. |
| R20 | WHILE an attempt is killed THE SYSTEM SHALL make every later gated call and every idempotency `begin`/`commit`/`performOnce` of that attempt throw `SimulatedKillError` without touching disk. |
| R21 | WHEN an attempt was killed, whatever `runOnce` returned or threw, THE SYSTEM SHALL append `process_killed`, drop every object of that attempt, append `process_restarted`, and run the same fire again with attempt + 1, a fresh runtime reading the idempotency store back from disk, and the same fire run id. |
| R22 | IF a fire would need a fourth attempt THEN THE SYSTEM SHALL stop retrying it and record the fire as `failed` with reason `restart_limit`. |
| R23 | WHEN the workflow calls `context.decideApproval({ nodeId, summary })` THE SYSTEM SHALL return the plan's `approvals[nodeId]` decision, or `approved` when the plan names none, and append `approval_decided`. |
| R24 | WHEN `runOnce` returns `{ status: "succeeded" }` THE SYSTEM SHALL record the fire as `succeeded`. WHEN it returns `{ status: "failed" }` THE SYSTEM SHALL record `failed` with reason `workflow_failed` and its message. |
| R25 | WHEN `runOnce` throws, and the attempt was not killed, THE SYSTEM SHALL record the fire as `failed` with reason `retry_exhausted` (error name `RetryExhaustedError`), `unresolved` (error name `IdempotencyError`), or `uncaught_error` (anything else), keep `<error name>: <message>` cut to 300 characters, and go on with the next fire. |
| R26 | THE SYSTEM SHALL append to `<run dir>/transcript.jsonl` one §4.5 event per line, in order, with `schema_version` 1, `seq` from 1, `at` as the virtual instant in RFC 3339 UTC with milliseconds, and the types `simulation_started`, `fire_started`, `fault_injected`, `process_killed`, `process_restarted`, `approval_decided`, `fire_finished`, `simulation_finished`. |
| R27 | WHEN every fire has finished THE SYSTEM SHALL read `<run dir>/ledger.jsonl` (missing file = no entries), count entries, entries without an idempotency key, and keys that occur more than once, and write `<run dir>/summary.json` (§4.6) atomically (temp file `.tmp`, then rename); then `runSimulationFromArguments` SHALL print one result line to stdout and return 0. A simulation whose fires failed still returns 0; judging is S44's job. |
| R28 | IF writing an output file or reading the ledger fails after the run directory exists THEN THE SYSTEM SHALL stop the loop, try once to write `summary.json` with `status` `aborted` and the error, print `simulation: <message>` to stderr, and return exit code 1. |
| R29 | WHEN the same workflow, fixtures, plan, seed, run id and start are simulated twice THE SYSTEM SHALL write byte-identical `transcript.jsonl`, `summary.json` and `ledger.jsonl`; no output holds a real-clock value. |
| R30 | WHEN `runSimulationFromArguments` refuses input (exit 2) THE SYSTEM SHALL print `simulation: <message>` to stderr, print nothing to stdout, and create no run directory. |
| R31 | THE SYSTEM SHALL never build a live LLM client, a live connector client or a `live` effect gate in any sim module; the default LLM client is S26 `createFixtureLlmClient` loaded from `<project>/tests/fixtures/llm_responses.json` (missing file = no responses). |
| R32 | THE SYSTEM SHALL route every LLM call of the runtime through the fault wrapper with connector `anthropic` and operation `messages.create` (S26 `anthropicConnectorName`, `anthropicOperationName`). |
| R33 | THE SYSTEM SHALL import only S26 and S27 runtime modules, `node:` built-ins, and other `sim/` modules; no npm package; every sim test SHALL run with `node --test` on Node ≥ 22.18 with no network, from any working folder (paths come from `import.meta.url`), including `make test-runtime`, which runs from `internal/assets/typescript` (S28 D07). |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The driver is a library: `runSimulation(options)` does the work and `runSimulationFromArguments(argv, workflow, io)` parses flags and returns an exit code. S34's generated `main.ts` only checks for `--simulate` and calls the second one. | 06-contracts.md §7 (`main.ts … --simulate --window 7d [--faults plan.json]`, `sim/run_simulation.ts` owner S35) |
| D02 | The driver↔workflow seam is S35's `SimulationWorkflow` (§4.2): trigger, name, version and `runOnce(context)`. The generated workflow must export one; S34 and S36 reconcile it (Q07). | 06-contracts.md §7 (layout has `src/workflow.ts`, no seam named); 08-workflow.md (S34 same wave) |
| D03 | One seed drives every fault decision; each draw is a pure function of seed, fire, attempt, call and rule index; no wall-clock value is written, so reruns are byte-identical. | research.md #1 (TigerBeetle VOPR, deterministic simulation testing) |
| D04 | A kill is simulated in-process: the attempt's objects are dropped and a fresh runtime reloads the idempotency store from disk. No child process is killed. | research.md #1 (reject SIGKILL: timing-dependent); PRD §10.3 (mid-run kill, no duplicates) |
| D05 | The kill lands after the call finishes and before the workflow commits the outcome, which is the crash window S27's idempotency store exists for. | S27 notes (`.work/S27/brief.md`: intent before effect, outcome after; replay only if safe); PRD §10.3 |
| D06 | Faults are injected by wrappers around the runtime objects the workflow is given (connector client, effect gate, LLM client, idempotency store). The workflow cannot tell a wrapped object from a plain one. | PRD §10.3 (faults during the run); 05-architecture.md §8.4 (simulate → ledger) |
| D07 | Injected 429s are S26 `ConnectorError` with `retryAfterSeconds`; injected timeouts are S26 `TimeoutError` after advancing the virtual clock. The workflow's own `withRetry` (S26) decides whether to retry, and its waits run on the virtual clock. | S26 spec §4.1, §4.4 |
| D08 | Fires run one at a time in scheduled order on one virtual clock; a fire that is due while the clock is already past it runs late and records `late_by_ms`, so "arrives by 08:30" checks can see drift. | S26 spec §4.2 (`advanceTo` RangeError when earlier); PRD §5 SC4 `simulated-clock` (`00-prd.md:194`); simple-code.md (no goroutines/concurrency) |
| D09 | Run directory is `<project>/.forge/sim/<run-id>/` with `ledger.jsonl`, `transcript.jsonl`, `summary.json`, plus `idempotency.jsonl` and `trace.jsonl` for the runtime. An existing run directory is never reused. | 06-contracts.md §2 :72, §8; `.work/S27/cases.md` Q01 (sim idempotency path) |
| D10 | Each fire gets its own fire run id in the §8 format, built from the scheduled UTC time and a seeded hex, so ledger entries (`run_id`) group by fire and stay deterministic. | 06-contracts.md §8; S27 notes (run ids validated against §8) |
| D11 | The transcript is JSON Lines: UTF-8, one object per line, `\n` after every line, no blank lines; `summary.json` is written atomically; both carry `schema_version` 1. | research.md #2 (jsonlines.org); 05-architecture.md §7 |
| D12 | Window limit 90 days, fire limit 10 000, plan limit 100 rules and 1 MiB, at most 3 attempts per fire. | Q02, Q03 (safe defaults: bounded work) |
| D13 | LLM calls in simulation use only S26's fixture client; S26 already refuses a live client in `simulate` mode. | S26 spec R26, E25; 05-architecture.md §8.4 |
| D14 | Exit codes of the TypeScript process: 0 completed (fires may have failed), 1 aborted, 2 refused input. | Q08; S02 spec (Forge maps child exit codes itself, S44 owns `forge simulate`) |
| D15 | The fire outcome is classified by the thrown error's `name` (`RetryExhaustedError` from S26, `IdempotencyError` from S27) so the driver need not import S27's error class. | S26 spec §4.1; `.work/S27/cases.md` (begun + unsafe → IdempotencyError unresolved); Q09 |
| D16 | Tests sit next to the modules as `sim/*.test.ts` and use only `node:test`, `node:assert/strict`, `node:fs`, `node:path`, `node:os`, `node:url`. | S26 spec D02; S02 spec D17 |

## 4. Contracts
All files live in `internal/assets/typescript/runtime/sim/`. They are copied with the rest of the runtime into
`<project>/src/runtime/sim/` (06-contracts.md §7). Imports use `.ts` specifiers and `import type` for types (type
stripping). S26 and S27 names below are the 06-contracts §7 names; where S27 §4 adds the exact constructor or method
name, the builder uses that name, and only in the two files marked **S27-bound** in §5.

### 4.1 `sim/simulation_errors.ts`
```ts
export type SimulationErrorReason =
  | "invalid_arguments" | "invalid_window" | "invalid_start" | "invalid_fault_plan"
  | "invalid_workflow" | "no_fire_times" | "too_many_fires" | "run_exists" | "output_failed";

export class SimulationError extends Error {      // name "SimulationError", code "simulation_error"
  readonly reason: SimulationErrorReason;
  readonly exitCode: number;                      // 2 for every reason except "output_failed" (1)
  constructor(reason: SimulationErrorReason, message: string, cause?: unknown);
}

export class SimulatedKillError extends Error {   // name "SimulatedKillError"
  readonly fire: number; readonly attempt: number; readonly call: number;
  constructor(fire: number, attempt: number, call: number);
}   // message: `simulated process kill at fire 3, attempt 1, call 2`
```
Message examples: `invalid window "1w": use a number of hours or days such as 24h or 7d`;
`invalid window "91d": the longest window is 90d`; `invalid fault plan: faults[2].probability: must be above 0 and at most 1`;
`run directory .forge/sim/run-20261130T000000-a1b2c3 already exists`; `--seed: must be an integer from 0 to 4294967295`.
Every user value in a message is JSON-quoted and cut to 80 characters plus `…`.

### 4.2 `sim/simulation_types.ts` — the seam with the generated workflow
```ts
import type { Clock } from "../clock.ts";
import type { LlmClient } from "../llm_client.ts";
import type { EffectGate } from "../effect_gate.ts";
import type { IdempotencyStore } from "../idempotency_store.ts";
import type { ConnectorClient } from "../connector_client.ts";

export type SimulationTrigger =
  | { type: "schedule" | "poll"; schedule: string; timeZone: string }   // schedule: an S26 parseSchedule expression
  | { type: "webhook" | "manual"; events: string[]; timeZone: string };   // events: RFC 3339 instants

export interface SimulationWorkflow {
  name: string;                 // spec id, e.g. "x_posting"
  version: string;              // S34 generates "spec-<12 hex>"; "v0.1.0" below is only an example; readers must not parse it as semver
  trigger: SimulationTrigger;
  runOnce(context: SimulationRunContext): Promise<FireOutcome>;
}

export type FireOutcome = { status: "succeeded" } | { status: "failed"; message: string };

export type ApprovalDecision = "approved" | "rejected" | "timed_out";
export interface ApprovalQuestion { nodeId: string; summary: string }

export interface SimulationRuntime {
  effectGate: EffectGate;              // S27, mode "simulate", ledger <run dir>/ledger.jsonl
  idempotencyStore: IdempotencyStore;  // S27, file <run dir>/idempotency.jsonl
  connectorClient: ConnectorClient;    // S27 fixture client
  llm: LlmClient;                      // S26 fixture client
  traceFile: string;                   // <run dir>/trace.jsonl, where node wrappers append S27 Span lines
}

export interface SimulationRunContext {
  mode: "simulate";
  simulationRunId: string;     // run-20261130T000000-a1b2c3
  runId: string;               // fire run id (R11)
  fire: number;                // 1-based
  attempt: number;             // 1-based; 2 after one kill
  scheduledAt: Date;
  clock: Clock;                // the VirtualClock
  now: () => Date;             // () => clock.now()
  seed: number;                // per fire (R15); S34 derives each node's RetryPolicy.seed as seedFromText(String(seed) + ":" + nodeId)
  runtime: SimulationRuntime;  // every object already wrapped for faults (§4.4)
  decideApproval(question: ApprovalQuestion): Promise<ApprovalDecision>;
}

export interface SimulationOptions {
  workflow: SimulationWorkflow;
  projectDirectory: string;    // absolute
  runId: string;
  start: Date;
  windowMilliseconds: number;
  windowText: string;          // "7d", copied into outputs
  seed: number;
  faultPlan: FaultPlan;
  createRuntime?: (paths: RuntimePaths, clock: Clock) => SimulationRuntime;   // default: createSimulationRuntime (§4.7); tests pass fakes
}
export interface RuntimePaths { runDirectory: string; ledgerFile: string; idempotencyFile: string; traceFile: string; fixturesDirectory: string }

export interface SimulationResult { exitCode: number; summary: SimulationSummary; runDirectory: string }
```
`FaultPlan`, `SimulationSummary` and `TranscriptEvent` are declared in this file too, with the shapes of §4.4–§4.6.

### 4.3 `sim/run_simulation.ts`
```ts
export const maxWindowMilliseconds = 90 * 24 * 60 * 60 * 1000;
export const maxFires = 10000;
export const maxAttemptsPerFire = 3;
export const simulationSchemaVersion = 1;

export interface SimulationIo { stdout(line: string): void; stderr(line: string): void; now(): Date; randomHex(bytes: number): string }
export const processIo: SimulationIo;   // console-free: process.stdout.write / process.stderr.write, new Date(), node:crypto randomBytes

export function parseWindow(text: string): number;                    // throws SimulationError invalid_window
export function parseStart(text: string): Date;                       // throws SimulationError invalid_start
export function planFireTimes(trigger: SimulationTrigger, start: Date, end: Date): Date[];  // throws invalid_workflow / no_fire_times / too_many_fires
export function fireRunId(simulationRunId: string, fire: number, scheduledAt: Date): string;
export async function runSimulation(options: SimulationOptions): Promise<SimulationResult>;   // throws SimulationError for refused input before the run dir exists
export async function runSimulationFromArguments(argv: string[], workflow: SimulationWorkflow, io?: SimulationIo): Promise<number>;
```
S34's `main.ts` calls it like this (S34 R30 is binding; `workflow` is only this function's parameter name, and the value
passed is `simulationWorkflow` from `src/workflow.ts`, not the `WorkflowModule`):
```ts
const { runSimulationFromArguments } = await import("./runtime/sim/run_simulation.ts");
process.exitCode = await runSimulationFromArguments(process.argv.slice(2), simulationWorkflow);
```
`--project` defaults to `process.cwd()`. `runSimulation` order: check every input and plan the fires (all exit-2
refusals happen here, before anything is written) → create `.forge/sim/` and then the run directory (`mkdirSync` with
`recursive: false` on the leaf, so an existing one fails as `run_exists`) → `simulation_started` → for each fire:
attempts loop (`runFireAttempt`, ≤ 40 lines each helper) → ledger stats → `simulation_finished` → summary. Helpers:
`runFire`, `runFireAttempt`, `classifyFailure`, `buildContext`, `readLedgerStats`, `writeSummary`.

stdout line on success:
`simulation run-20261130T000000-a1b2c3 completed: 15 fires, 14 succeeded, 1 failed, 15 ledger entries in .forge/sim/run-20261130T000000-a1b2c3`

| entry | args | flags | output | exit codes |
|---|---|---|---|---|
| `node src/main.ts --simulate` (generated, S34 wires) | — | `--window <n>h\|<n>d` (required), `--start <RFC 3339>`, `--run-id <id>`, `--faults <file>`, `--seed <0…4294967295>`, `--project <dir>` | one stdout line; files in `.forge/sim/<run-id>/` | 0 completed · 1 aborted · 2 refused input |

### 4.4 `sim/fault_plan.ts` and `sim/fault_injector.ts`
Fault plan file (passed with `--faults`; S44 writes it):
```json
{
  "schema_version": 1,
  "seed": 42,
  "faults": [
    { "kind": "429", "probability": 0.2, "connector": "x", "retry_after_seconds": 30 },
    { "kind": "timeout", "probability": 0.05, "timeout_seconds": 20 },
    { "kind": "429", "fire": 2, "call": 1, "connector": "anthropic", "operation": "messages.create" },
    { "kind": "kill", "fire": 3, "call": 2 }
  ],
  "approvals": { "approve_post": "approved", "review_reply": "rejected" }
}
```
| row | field | rule |
|---|---|---|
| P01 | root | object; keys only `schema_version`, `seed`, `faults`, `approvals` |
| P02 | `schema_version` | required, exactly 1 |
| P03 | `seed` | optional integer 0…4294967295 |
| P04 | `faults` | optional array, at most 100 rules |
| P05 | `faults[i].kind` | `"429"`, `"timeout"` or `"kill"` |
| P06 | `faults[i]` targeting | exactly one of `probability` (number, > 0 and ≤ 1) or the pair `fire` + `call` (integers ≥ 1); `kill` needs `fire` + `call` |
| P07 | `faults[i].connector`, `.operation` | optional non-blank strings ≤ 100 characters; a call matches when every given filter equals the call's value |
| P08 | `retry_after_seconds` | only on `429`; integer 0…3600; absent = no Retry-After |
| P09 | `timeout_seconds` | only on `timeout`; integer 1…600; absent = 30 |
| P10 | `approvals` | optional object; keys match `^[a-z][a-z0-9_]*$`; values `approved`, `rejected`, `timed_out` |
| P11 | file | ≤ 1 MiB, valid JSON |

```ts
export const maxFaultRules = 100;
export const maxFaultPlanBytes = 1024 * 1024;
export const defaultTimeoutSeconds = 30;
export type FaultKind = "429" | "timeout" | "kill";
export interface FaultRule { kind: FaultKind; probability?: number; fire?: number; call?: number; connector?: string; operation?: string; retryAfterSeconds?: number; timeoutSeconds?: number }
export interface FaultPlan { seed?: number; faults: FaultRule[]; approvals: Record<string, ApprovalDecision> }
export const emptyFaultPlan: FaultPlan;            // { faults: [], approvals: {} }
export function parseFaultPlan(text: string): FaultPlan;      // throws SimulationError invalid_fault_plan
export function readFaultPlanFile(path: string): FaultPlan;   // size check, then parseFaultPlan

// sim/fault_injector.ts
export interface CallSite { connector: string; operation: string }
export interface FaultInjector {
  beforeCall(site: CallSite): void;   // counts the call; throws SimulatedKillError when killed, or the injected ConnectorError / TimeoutError
  afterCall(site: CallSite): void;    // throws SimulatedKillError when a kill rule matches this call
  requireAlive(): void;               // throws SimulatedKillError when killed
  isKilled(): boolean;
}
export interface InjectorSettings { plan: FaultPlan; seed: number; fire: number; attempt: number; clock: VirtualClock; record: (event: TranscriptEventInput) => void }
export function createFaultInjector(settings: InjectorSettings): FaultInjector;
export function drawFault(plan: FaultPlan, seed: number, fire: number, attempt: number, call: number, site: CallSite): FaultRule | undefined;
```
Exact rules (`fire` + `call`) apply on attempt 1 only, so a restarted fire is not killed again.

### 4.5 `sim/transcript.ts` — `transcript.jsonl`
Line shape: `{"schema_version":1,"seq":<n>,"at":"<virtual RFC 3339 UTC, ms>","type":"<type>","data":{…}}`.
```jsonl
{"schema_version":1,"seq":1,"at":"2026-11-30T00:00:00.000Z","type":"simulation_started","data":{"run_id":"run-20261130T000000-a1b2c3","workflow":"x_posting","workflow_version":"v0.1.0","window":"7d","start":"2026-11-30T00:00:00.000Z","end":"2026-12-07T00:00:00.000Z","seed":42,"time_zone":"Europe/London","planned_fires":15}}
{"schema_version":1,"seq":2,"at":"2026-11-30T09:00:00.000Z","type":"fire_started","data":{"fire":1,"fire_run_id":"run-20261130T090000-5f0c3e","attempt":1,"scheduled_at":"2026-11-30T09:00:00.000Z","late_by_ms":0}}
{"schema_version":1,"seq":3,"at":"2026-11-30T09:00:00.000Z","type":"fault_injected","data":{"fire":1,"attempt":1,"call":1,"kind":"429","connector":"x","operation":"posts.create","retry_after_seconds":30}}
{"schema_version":1,"seq":4,"at":"2026-11-30T09:00:30.000Z","type":"fire_finished","data":{"fire":1,"fire_run_id":"run-20261130T090000-5f0c3e","attempt":1,"status":"succeeded"}}
{"schema_version":1,"seq":9,"at":"2026-12-01T13:00:00.000Z","type":"process_killed","data":{"fire":3,"attempt":1,"call":2}}
{"schema_version":1,"seq":10,"at":"2026-12-01T13:00:00.000Z","type":"process_restarted","data":{"fire":3,"attempt":2}}
{"schema_version":1,"seq":11,"at":"2026-12-01T13:00:00.000Z","type":"approval_decided","data":{"fire":3,"attempt":2,"node_id":"approve_post","decision":"approved"}}
{"schema_version":1,"seq":40,"at":"2026-12-07T00:00:00.000Z","type":"simulation_finished","data":{"status":"completed","fires_succeeded":14,"fires_failed":1}}
```
`fire_finished.data` adds `reason` and `message` when `status` is `failed`. `simulation_finished.at` is the later of
the clock and the window end. Writes use S27's JSONL append helper (ledger.ts, Q06) so the file rules are the same as
the ledger's.

```ts
export type TranscriptEventType = "simulation_started" | "fire_started" | "fault_injected" | "process_killed" | "process_restarted" | "approval_decided" | "fire_finished" | "simulation_finished";
export interface TranscriptEventInput { type: TranscriptEventType; data: Record<string, unknown> }
export interface TranscriptEvent extends TranscriptEventInput { schema_version: 1; seq: number; at: string }
export interface TranscriptWriter { append(event: TranscriptEventInput): void; count(): number }
export function createTranscriptWriter(path: string, now: () => Date): TranscriptWriter;   // throws SimulationError output_failed on a write error
```

### 4.6 `summary.json`
```json
{
  "schema_version": 1,
  "run_id": "run-20261130T000000-a1b2c3",
  "workflow": "x_posting",
  "workflow_version": "v0.1.0",
  "status": "completed",
  "window": "7d",
  "start": "2026-11-30T00:00:00.000Z",
  "end": "2026-12-07T00:00:00.000Z",
  "time_zone": "Europe/London",
  "seed": 42,
  "fires": { "planned": 15, "succeeded": 14, "failed": 1 },
  "restarts": 1,
  "faults_injected": { "429": 3, "timeout": 1, "kill": 1 },
  "ledger": { "entries": 15, "entries_without_key": 0, "duplicate_keys": [] },
  "failures": [
    { "fire": 7, "fire_run_id": "run-20261202T130000-9a41d2", "scheduled_at": "2026-12-02T13:00:00.000Z", "reason": "retry_exhausted", "message": "RetryExhaustedError: gave up after 4 attempts: x.posts.create failed with status 429" }
  ],
  "error": ""
}
```
`status` is `completed` or `aborted`; `error` is empty unless aborted. `duplicate_keys` lists each idempotency key
seen more than once, sorted. Failure `reason` is one of `workflow_failed`, `retry_exhausted`, `unresolved`,
`uncaught_error`, `restart_limit`. Written with two-space indent and a final `\n` through S27's atomic write helper.

### 4.7 `sim/simulation_runtime.ts` (**S27-bound**) and `sim/faulting_clients.ts`
```ts
export function runtimePaths(projectDirectory: string, runId: string): RuntimePaths;   // fixturesDirectory = <project>/tests/fixtures
export function createSimulationRuntime(paths: RuntimePaths, clock: Clock): SimulationRuntime;   // the S27 constructors, simulate mode, now = () => clock.now()
export function loadFixtureLlmClient(fixturesDirectory: string): LlmClient;   // tests/fixtures/llm_responses.json: JSON array of S26 LlmResponse; missing = []

// faulting_clients.ts: each returns an object of the same interface that delegates every method
export function wrapRuntimeForFaults(runtime: SimulationRuntime, injector: FaultInjector): SimulationRuntime;
export function createFaultingLlmClient(llm: LlmClient, injector: FaultInjector): LlmClient;
export function createFaultingConnectorClient(client: ConnectorClient, injector: FaultInjector): ConnectorClient;
export function createFaultingEffectGate(gate: EffectGate, injector: FaultInjector): EffectGate;
export function createKillAwareIdempotencyStore(store: IdempotencyStore, injector: FaultInjector): IdempotencyStore;   // begin, commit and performOnce call requireAlive first; lookup passes through
```
Each call-making method runs `injector.beforeCall(site)`, then the real method, then `injector.afterCall(site)`. The
site is the call's connector and operation as the S27 call already carries them (LedgerEntry has both fields). The
gate wrapper keeps `mode` `simulate`. No other environment variable, Go file, command or exit code is added.

## 5. Changes in build order
All paths are in the Owns cell `internal/assets/typescript/runtime/sim/**`, plus the built note.

| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/assets/typescript/runtime/sim/simulation_errors.ts | new | runtime | §4.1 | S26 `errors.ts` (fields in the class body, `super(message, { cause })`) |
| 2 | internal/assets/typescript/runtime/sim/simulation_types.ts | new | runtime | §4.2, FaultPlan, summary and transcript types | — |
| 3 | internal/assets/typescript/runtime/sim/fault_plan.ts | new | runtime | §4.4 rows P01–P11, one helper per row group | S26 `validateRetryPolicy` (one field, one message) |
| 4 | internal/assets/typescript/runtime/sim/fault_plan.test.ts | new | test | T06–T09 | S26 `retry.test.ts` table style |
| 5 | internal/assets/typescript/runtime/sim/fault_injector.ts | new | runtime | §4.4 injector, `drawFault` | — |
| 6 | internal/assets/typescript/runtime/sim/fault_injector.test.ts | new | test | T10–T15 | — |
| 7 | internal/assets/typescript/runtime/sim/transcript.ts | new | runtime | §4.5 writer | — |
| 8 | internal/assets/typescript/runtime/sim/faulting_clients.ts | new | runtime | §4.7 wrappers (**S27-bound** method names) | — |
| 9 | internal/assets/typescript/runtime/sim/simulation_runtime.ts | new | runtime | §4.7 binding to S27 constructors (**S27-bound**) | — |
| 10 | internal/assets/typescript/runtime/sim/faulting_clients.test.ts | new | test | T16–T18 | — |
| 11 | internal/assets/typescript/runtime/sim/run_simulation.ts | new | runtime | §4.3 | — |
| 12 | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | new | test | T01–T05, T35–T36 | — |
| 13 | internal/assets/typescript/runtime/sim/fire_plan.test.ts | new | test | T19–T22 | S26 `cron.test.ts` |
| 14 | internal/assets/typescript/runtime/sim/sample_workflow_fixture.ts | new | test helper | tiny workflow for tests (below); not a `*.test.ts` file, so `node --test` does not run it alone | — |
| 15 | internal/assets/typescript/runtime/sim/run_simulation.test.ts | new | test | T23–T34, T37–T38 | — |
| 16 | docs/features/002-forge-v1/built/S35-ts-simulation-harness.md | new | docs | what was built, test counts, NOT RUN lines | — |

Sample workflow (`sample_workflow_fixture.ts`), used by the driver tests: `name` `sample_digest`, version `v0.0.1`,
trigger `{ type: "schedule", schedule: "0 9 * * 1-5", timeZone: "Europe/London" }`. `runOnce`: read one row with the
connector client (`sheets`/`rows.read`), ask the LLM once, then for the row call `idempotencyStore.performOnce` with the
key `post-<fire run id>` around one `x`/`posts.create` effect through the gate (the S34 wrapper order, S27 D04); wrap the read and the effect in
S26 `withRetry` with `defaultRetryPolicy` and `seed: context.seed`, on `context.clock`. A factory
`createSampleWorkflow({ replay: "safe" | "unsafe", approvalNode?: string })` sets the replay rule and an optional
approval step. Driver unit tests pass `createRuntime` fakes declared in `run_simulation.test.ts` (an in-memory gate
that appends `LedgerEntry` lines to the real `ledger.jsonl`, an in-memory store backed by a file, a fixture connector);
T33 uses the real S27 binding.

Import graph (no cycles): `simulation_errors` ← `simulation_types` (types only) ← `fault_plan` ← `fault_injector`
(→ S26 `errors.ts`, `retry.ts`, `clock.ts`) ← `faulting_clients` (→ S27 types) ← `simulation_runtime` (→ S26
`llm_client.ts`, S27 modules) ← `transcript` (→ S27 `ledger.ts` helpers) ← `run_simulation` (→ S26 `cron.ts`, `clock.ts`).

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `--window 0d`, `7`, `1w`, `7D`, ` 7d`, `91d`, `2161h` | `invalid_window`, exit 2, stderr names the value, no run directory |
| E02 | `--window 90d` and `2160h` | accepted (equal to the limit) |
| E03 | `--start 2026-11-30` (no time) or `2026-11-30T00:00:00` (no zone) | `invalid_start`, exit 2 |
| E04 | `--run-id ../../etc` or `run-2026-x` | `invalid_arguments`, exit 2, nothing written outside `.forge/sim/` |
| E05 | `--seed -1`, `1.5`, `4294967296`, `abc`; `--seed` last with no value | `invalid_arguments` naming `--seed`, exit 2 |
| E06 | unknown flag `--fast` | `invalid_arguments: unknown flag "--fast"`, exit 2 |
| E07 | run directory already exists (even empty) | `run_exists`, exit 2; its files unchanged |
| E08 | plan has `"schema_version": 2`, an unknown key `"faultz"`, 101 rules, 1 MiB + 1 byte, `{` | `invalid_fault_plan` naming the path (`schema_version`, `faultz`, `faults`, `file`, `json`), exit 2 |
| E09 | rule with `probability: 0`, `1.5`, or both `probability` and `fire`; `kill` with `probability`; `retry_after_seconds` on a `timeout` rule; `call` without `fire` | `invalid_fault_plan` naming `faults[i].<field>` |
| E10 | approvals value `"maybe"` or key `"Bad-Node"` | `invalid_fault_plan` naming `approvals.<key>` |
| E11 | `--seed 7` and plan `seed: 42` | seed 7 in transcript and summary |
| E12 | weekly schedule `0 9 * * 1` over a 24 h window that holds no Monday | completed, `fires.planned` 0, exit 0 |
| E13 | `webhook` trigger with `events: []` | `no_fire_times`, exit 2 |
| E14 | `webhook` events outside the window or unsorted | only `(start, end]` events, ascending |
| E15 | `every 1 minutes` schedule over 7 d (10 080 fires) | `too_many_fires`, exit 2 |
| E16 | invalid schedule `61 * * * *` or zone `Mars/Base` | `invalid_workflow` with the S26 error message, exit 2 |
| E17 | fire 1 retries past fire 2's scheduled time | fire 2 starts at once, `late_by_ms` > 0, clock never moves back |
| E18 | `429` with probability 1 on `x` | every attempt of every fire hits 429; S26 retry gives up; each fire `failed` `retry_exhausted`; ledger empty; simulation completed, exit 0 |
| E19 | `429` with `retry_after_seconds: 30` once at fire 1 call 2 | the clock moves 30 s inside the workflow's retry; one ledger entry; `fault_injected` has `retry_after_seconds` 30 |
| E20 | `timeout` once with `timeout_seconds: 20` | clock + 20 s, then `TimeoutError`; the workflow retries; one ledger entry |
| E21 | `kill` at the effect call, `replay: safe` | ledger has the effect from attempt 1; attempt 2 sees the key `begun`, replays; `duplicate_keys` reports it if the gate does not deduplicate (S44 judges); fire `succeeded` |
| E22 | `kill` at the effect call, `replay: unsafe` | attempt 2 gets S27 `IdempotencyError`; fire `failed` `unresolved`; ledger holds exactly 1 entry for the key |
| E23 | `kill` at the read call (before any effect) | attempt 2 runs from the start; one ledger entry; fire `succeeded` |
| E24 | workflow catches `SimulatedKillError` and returns `succeeded` | driver still treats the attempt as killed and restarts (R21) |
| E25 | workflow keeps calling after the kill | every later call and `begin`/`commit` throws `SimulatedKillError`; no new ledger or idempotency line |
| E26 | a fake workflow that is killed on every attempt | 3 attempts, then `failed` `restart_limit` |
| E27 | `runOnce` throws `TypeError` | `failed` `uncaught_error`, message `TypeError: …` cut to 300 characters; next fire runs |
| E28 | `runOnce` returns `{ status: "failed", message: "sheet empty" }` | `failed` `workflow_failed`, message `sheet empty` |
| E29 | approvals `{ "approve_post": "rejected" }` | `decideApproval` returns `rejected`; `approval_decided` event; unknown node → `approved` |
| E30 | the transcript file cannot be written (run directory removed mid-run in the test) | loop stops, summary attempt `status: aborted`, stderr `simulation: …`, exit 1 |
| E31 | `ledger.jsonl` absent (no effects) | `ledger.entries` 0, `duplicate_keys` [] |
| E32 | `tests/fixtures/llm_responses.json` absent | fixture LLM with no responses; an LLM call fails with S26 `LlmOutputError` `fixture_exhausted`; the fire fails, the run goes on |
| E33 | same inputs and run id twice in two temp projects | the three output files are byte-identical |
| E34 | `--run-id` absent | id from `io.now()` and `io.randomHex(3)`; matches §8 pattern |
| E35 | fault plan names `connector: "x"`; a call to `sheets` | the rule does not match; no fault |

## 7. Test plan (TDD order)
All tests are TS `node:test` files in `internal/assets/typescript/runtime/sim/`; they create temp projects under
`os.tmpdir()` with `fs.mkdtempSync` and remove them in `after`. No test needs the network, an API key or npm.

| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit (TS) | parseWindow reads hours and days up to 90 days | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | `24h`, `7d`, `90d`, `2160h`; E01 table refused `invalid_window` (E02) |
| T02 | R02 | unit (TS) | parseStart needs a full RFC 3339 instant and defaults to the whole minute | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | E03; fake `io.now()` 12:34:56.789 → 12:34:00.000 |
| T03 | R03 | unit (TS) | run id is checked or made from the clock and random hex | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | E04, E34 |
| T04 | R04 | unit (TS) | unknown flags missing values and bad seeds are refused | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | E05, E06; exit 2 |
| T05 | R05, R30 | unit (TS) | an existing run directory is refused and left unchanged | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | E07; stdout empty; stderr `simulation: …` |
| T06 | R06 | unit (TS) | parseFaultPlan reads every rule field | internal/assets/typescript/runtime/sim/fault_plan.test.ts | §4.4 example → FaultPlan; defaults (timeout 30, approvals {}) |
| T07 | R06 | unit (TS) | parseFaultPlan refuses root and size problems with the JSON path | internal/assets/typescript/runtime/sim/fault_plan.test.ts | E08 |
| T08 | R06 | unit (TS) | parseFaultPlan refuses bad rules and approvals | internal/assets/typescript/runtime/sim/fault_plan.test.ts | E09, E10, rows P05–P10 |
| T09 | R07 | unit (TS) | seed comes from the flag then the plan then 1 | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | E11 and both fallbacks |
| T10 | R08 | unit (TS) | drawFault is a pure function of seed fire attempt call and rule | internal/assets/typescript/runtime/sim/fault_injector.test.ts | same inputs → same rule over 1000 calls; different seed → different draws; probability 0.2 hits 150–250 of 1000 |
| T11 | R08 | unit (TS) | exact rules hit only their call on the first attempt and the first match wins | internal/assets/typescript/runtime/sim/fault_injector.test.ts | `fire 2 call 1` on attempt 1 only; two matching rules → first; E35 |
| T12 | R16, R18 | unit (TS) | injected 429 throws ConnectorError with Retry-After and records it | internal/assets/typescript/runtime/sim/fault_injector.test.ts | status 429, connector, operation, `retryAfterSeconds` 30 / undefined; `fault_injected` event |
| T13 | R17, R18 | unit (TS) | injected timeout advances the virtual clock then throws TimeoutError | internal/assets/typescript/runtime/sim/fault_injector.test.ts | clock + 20 s; default 30 s; `timeoutMilliseconds` |
| T14 | R19 | unit (TS) | a kill rule lets the call finish then throws SimulatedKillError | internal/assets/typescript/runtime/sim/fault_injector.test.ts | `afterCall` throws with fire, attempt, call; `isKilled()` |
| T15 | R20 | unit (TS) | after a kill every call and requireAlive throw | internal/assets/typescript/runtime/sim/fault_injector.test.ts | `beforeCall` and `requireAlive` throw; no fault draws after the kill |
| T16 | R20 | unit (TS) | the kill-aware store refuses begin commit and performOnce after a kill | internal/assets/typescript/runtime/sim/faulting_clients.test.ts | the inner store sees no call (the effect of `performOnce` is not run); `lookup` still works |
| T17 | R32 | unit (TS) | the faulting LLM client injects faults on anthropic messages.create | internal/assets/typescript/runtime/sim/faulting_clients.test.ts | rule `connector: anthropic` → ConnectorError; no rule → inner response returned |
| T18 | R19, R20 | unit (TS) | the faulting gate and connector call the inner object between before and after | internal/assets/typescript/runtime/sim/faulting_clients.test.ts | order before → inner → after; a 429 never reaches the inner object; `mode` stays `simulate` |
| T19 | R09 | unit (TS) | planFireTimes lists weekday nine o'clock fires in a London week | internal/assets/typescript/runtime/sim/fire_plan.test.ts | `0 9 * * 1-5` from Mon 2026-11-30 00:00Z for 7 d → 5 fires at 09:00Z; window `(start, end]` |
| T20 | R09 | unit (TS) | webhook events are filtered to the window and sorted | internal/assets/typescript/runtime/sim/fire_plan.test.ts | E14 |
| T21 | R10 | unit (TS) | planFireTimes refuses bad schedules empty events and too many fires | internal/assets/typescript/runtime/sim/fire_plan.test.ts | E13, E15, E16; E12 → [] |
| T22 | R11 | unit (TS) | fire run ids follow the run id pattern and are stable | internal/assets/typescript/runtime/sim/fire_plan.test.ts | `fireRunId(id, 1, 09:00Z)` → `run-20261130T090000-<6 hex>` twice the same; fire 2 differs |
| T23 | R12, R14 | unit (TS) | fires run in order on one virtual clock in milliseconds of real time | internal/assets/typescript/runtime/sim/run_simulation.test.ts | 7 d sample run takes < 2 s real time; `fire_started.at` ascending; one attempt at a time (a flag in the fake workflow) |
| T24 | R12 | unit (TS) | a fire due while the clock is past it runs late | internal/assets/typescript/runtime/sim/run_simulation.test.ts | E17; `late_by_ms` > 0 |
| T25 | R13, R15 | unit (TS) | each attempt gets a fresh runtime with virtual now and the fire seed | internal/assets/typescript/runtime/sim/run_simulation.test.ts | `createRuntime` called once per attempt with §4.7 paths; `context.now()` equals clock; `seed` = `seedFromText("<seed>:<fire>")` |
| T26 | R24, R25 | unit (TS) | fire outcomes are classified from the result or the error name | internal/assets/typescript/runtime/sim/run_simulation.test.ts | E27, E28; error named `RetryExhaustedError` → `retry_exhausted`; `IdempotencyError` → `unresolved`; message cut to 300 |
| T27 | R16, R25 | unit (TS) | a 429 storm fails each fire and the simulation still completes | internal/assets/typescript/runtime/sim/run_simulation.test.ts | E18; exit 0; summary `fires.failed` 5 |
| T28 | R19, R21 | unit (TS) | a kill after the effect restarts the fire from the idempotency file | internal/assets/typescript/runtime/sim/run_simulation.test.ts | E21, E23; `process_killed`, `process_restarted`; attempt 2 reads the key from disk; same fire run id |
| T29 | R21 | unit (TS) | an unsafe replay after a kill leaves one ledger entry and an unresolved failure | internal/assets/typescript/runtime/sim/run_simulation.test.ts | E22 |
| T30 | R21, R22 | unit (TS) | a workflow that ignores the kill is still restarted and stops at three attempts | internal/assets/typescript/runtime/sim/run_simulation.test.ts | E24, E25, E26 |
| T31 | R23 | unit (TS) | approvals come from the plan and default to approved | internal/assets/typescript/runtime/sim/run_simulation.test.ts | E29 |
| T32 | R26, R27 | unit (TS) | transcript and summary match the documented formats | internal/assets/typescript/runtime/sim/run_simulation.test.ts | every line parses, `seq` 1…n, `\n` after each line, no blank line; summary keys of §4.6; ledger stats E31; stdout line |
| T33 | R13, R31 | unit (TS) | the real S27 binding writes effects to the sim ledger and never goes live | internal/assets/typescript/runtime/sim/run_simulation.test.ts | `createSimulationRuntime` over a temp project: gate mode `simulate`, ledger at `<run dir>/ledger.jsonl`, `LedgerEntry.at` virtual; E32 |
| T34 | R29 | unit (TS) | the same inputs give byte-identical outputs | internal/assets/typescript/runtime/sim/run_simulation.test.ts | E33 with a plan holding all three fault kinds |
| T35 | R28 | unit (TS) | an output write failure aborts with exit code 1 and an aborted summary attempt | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | E30 |
| T36 | R30 | unit (TS) | refused input prints to stderr only and creates nothing | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | each exit-2 reason: no `.forge/sim/` folder |
| T37 | R31, R33 | unit (TS) | sim modules import only runtime modules and node built-ins | internal/assets/typescript/runtime/sim/run_simulation.test.ts | reads every `sim/*.ts`, each `from "…"` is `../<module>.ts`, `./<module>.ts` or `node:…`; no `live` string passed to a gate constructor |
| T38 | R32 | unit (TS) | the sample workflow's LLM call goes through the fault wrapper | internal/assets/typescript/runtime/sim/run_simulation.test.ts | `429` rule `connector: anthropic, fire 1 call 2` → `fault_injected` names `anthropic`/`messages.create` |
| T39 | R01, R27 | e2e (handed to wire-wave-5) | — | tests/e2e/ (owned by the wiring spec) | `forge simulate --window 7d --seed 42` on the compiled x-posting example writes the three files under `.forge/sim/<run-id>/` (S44 runs it) |
| T40 | R19, R21 | e2e (handed to wire-wave-5) | — | tests/e2e/ (owned by the wiring spec) | `forge simulate --faults plan.json` with a kill rule: ledger has no duplicate key, transcript has `process_killed` |

## 8. Out of scope
- `forge simulate`, the Go `SimulationService`, ledger assertions ("≤ 3 posts per weekday", no lost items, every
  failure notified), the "On Tue 13:00 it would post" timeline and writing fault plans: S44.
- The generated `main.ts`, `workflow.ts` and node wrappers (retry, idempotency, tracing, effect gate): S34. S34 must
  export a `SimulationWorkflow` (§4.2) from `src/workflow.ts` as `simulationWorkflow` (trigger with `type`, version
  `spec-<12 hex>`) and call `runSimulationFromArguments` from `main.ts` (§4.3); S34 rethrows runtime errors from
  `runOnce` so R25 can classify them (S34 D20); S36 T14 checks the two agree with real Node. S35 adds no Go code, so wiring has nothing to register; S44's e2e rows T39–T40
  go to wire-wave-5 (S45).
- The idempotency store, effect gate, ledger format, connector fixtures format and tracing: S27. Real child-process
  kills (D04). Live read-only data in simulation (PRD §10.3 allows it; fixtures only here, Q06).
- Choosing outputs to show the user (S49) and judging (S48).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | S27's spec was not written when this spec was; what are the exact constructors and method names of `EffectGate`, `IdempotencyStore`, `ConnectorClient` and the fixture client? | Use the names S27 §4 defines, only in `simulation_runtime.ts`, `faulting_clients.ts` and the test fakes; every other file uses only the 06-contracts §7 names. |
| Q02 | Longest window? | 90 days (PRD examples are 7 d and 30 d). |
| Q03 | Largest number of fires? | 10 000; more is refused, not truncated. |
| Q04 | Real SIGKILL of a child process or in-process kill? | In-process (D04). |
| Q05 | What does a human node get in simulation? | The plan's `approvals` decision, else `approved`. |
| Q06 | Where do fixtures live? | `<project>/tests/fixtures/` (S39 owns it): LLM responses in `llm_responses.json`, connector fixtures in the layout S27's fixture client reads. Transcript and summary use S27's JSONL-append and atomic-write helpers from `ledger.ts`. |
| Q07 | S34 is in the same wave; who reconciles the seam? | §4.2/§4.3 are the contract; S36 (wire-wave-4) checks the generated `workflow.ts` satisfies `SimulationWorkflow`. |
| Q08 | Exit codes of the TS process? | 0 completed, 1 aborted, 2 refused input; S44 maps them to Forge exit codes. |
| Q09 | How is an unsafe-replay refusal recognised? | By error `name` `IdempotencyError` (S27) and `RetryExhaustedError` (S26). |
| Q10 | Should a replay-safe restart that writes a second ledger entry with the same key count as a duplicate? | It is reported in `duplicate_keys` as data; S44 decides whether a safe replay is allowed to repeat. |

## 10. Verification
```bash
cd internal/assets/typescript/runtime && node --test     # Node ≥ 22.18; runs sim/*.test.ts with S26/S27 tests
make test-runtime                                           # typescript-runtime: passed / FAILED / NOT RUN (<reason>)
go build ./... && go vet ./...                              # the embed still compiles with the new files
make verify
```
A missing Node prints `typescript-runtime: NOT RUN (<reason>)`; the report lists it as not run, never as passed.

## 11. Research notes
- Deterministic simulation (one seed, pure fault draws, no wall clock in outputs, byte-identical reruns) — `.work/S35/research.md` #1.
- In-process kill that drops all memory and reloads from disk instead of SIGKILL — `.work/S35/research.md` #1.
- JSON Lines rules for the transcript — `.work/S35/research.md` #2.
