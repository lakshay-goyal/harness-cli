# S15 · Agent sidecar (TypeScript)

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 2 · **Depends on:** S07, S09
- **Requirements covered:** REQ-C03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Forge's agent core is the Claude Agent SDK, and the default core is `FORGE_CORE=sidecar-ts` (06-contracts.md §4, S07 R02).
The SDK is a TypeScript (and Python) library, so Go cannot call it directly. The human asked that "the same codebase
should provide the Python or TS integration and Go talks to them directly" (03-answers.json Q02, decisions.md D02).
S09 defines the protocol (JSON-RPC 2.0 over stdio, `sidecars/protocol/`) and the Go client, but no host exists that
speaks it: there is no `sidecars/` folder at all (`.work/S15/findings.md`, repo root listing). Without the host,
every agent phase (research, build, fix, judge fallback) has no real core.

This spec builds `sidecars/typescript/`: a small Node ≥ 22.18 program that reads JSON-RPC lines on stdin, runs
`agent.run` with the SDK's `query()`, streams what happens as `agent.event` notifications, asks Forge's gate
(`gate.decide_tool_call`, S08) before **every** tool call, and answers with an `AgentRunResult`. It must keep
stdout clean (only protocol frames), fail closed on every doubt (05-architecture.md §8.1), and be fully testable
with `node --test` and no npm packages installed (decisions.md D07), by injecting a fake SDK. It must pass every
S09 conformance transcript whose capability it announces (05-architecture.md §4).

## 2. Requirements
| id | requirement |
|---|---|
| R01 | THE SYSTEM SHALL read stdin as UTF-8 lines split on `\n`, strip one trailing `\r`, ignore blank lines, and parse each line as one JSON value. |
| R02 | THE SYSTEM SHALL write to stdout only protocol frames: one compact JSON object followed by `\n` per frame. `console.log`, `console.info`, `console.debug`, `console.warn`, `console.error`, `console.trace` and every other `process.stdout.write` call SHALL go to stderr. |
| R03 | WHEN a stdout write returns `false` THE SYSTEM SHALL queue later frames until `drain`, keep frame order, and never drop a frame. |
| R04 | IF a stdin line is longer than 8 MiB (8 388 608 bytes) THEN THE SYSTEM SHALL answer `{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"line too long"}}`, discard bytes up to the next `\n`, and keep serving. |
| R05 | IF a line is not valid JSON THEN THE SYSTEM SHALL answer error -32700 with `id: null` and keep serving. IF it is valid JSON but not an object, is an array (batch), lacks `"jsonrpc":"2.0"`, has a non-string `method`, or has `params` that is present and not an object THEN THE SYSTEM SHALL answer -32600 (with the request's `id` when it is a string or integer, else `null`). |
| R06 | WHEN a request arrives before `sidecar.hello` has been answered and its method is not `sidecar.hello` THEN THE SYSTEM SHALL answer -32600 with message `sidecar.hello must be first`. |
| R07 | WHEN `sidecar.hello` arrives with params `forge_version` (string) and `protocol_version` (integer) THE SYSTEM SHALL answer `{protocol_version: 1, language: "typescript", sdk_version, capabilities}` where capabilities is `["agent.run","agent.fork","agent.abort"]` when the SDK loaded and `[]` when it did not, and `sdk_version` is the SDK package version or `""`. IF either param is missing or of the wrong type THEN it SHALL answer -32602 naming the field. |
| R08 | IF a request names a method of the protocol (`agent.run`, `agent.fork`, `agent.abort`, `text.extract`) that is not in the announced capabilities THEN THE SYSTEM SHALL answer -32001 `capability not supported: <method>`. IF the method is not in the protocol THEN it SHALL answer -32601. A notification (no `id`) from Forge SHALL be ignored and get no answer. |
| R09 | IF a handler throws an unexpected error THEN THE SYSTEM SHALL answer -32603 `internal error` (no stack trace on stdout), log the error on stderr, and keep serving. |
| R10 | WHEN `agent.run` arrives THE SYSTEM SHALL validate the params of §4.4 and IF any is invalid THEN answer -32602 with message `invalid params: <field> <reason>` and `data: {field}` and not start the SDK. Unknown params fields SHALL be ignored. |
| R11 | IF `agent.run` names a `run_id` that is still running THEN THE SYSTEM SHALL answer -32602 `invalid params: run_id is already running`. |
| R12 | WHEN a valid `agent.run` starts THE SYSTEM SHALL call the SDK `query({prompt, options})` with exactly the option mapping of §4.5; it SHALL never set `allowedTools`, never set `permissionMode` to anything but `"default"`, and SHALL load no file-based settings (`settingSources: []`). |
| R13 | WHILE a run is going THE SYSTEM SHALL turn SDK messages into `agent.event` notifications as in §4.6, each sent before the run's response, in the order the SDK produced them, with `at` from the injected clock. It SHALL never emit `run_started`, `usage` or `run_finished` (the Go adapter adds those, S07 §4.4). |
| R14 | WHEN the SDK yields a result message THE SYSTEM SHALL build the `AgentRunResult` with the mapping of §4.7 and answer: a `result` for stop reasons `completed` and `max_turns`; error -32002 for `aborted`, -32004 for `budget`, -32003 for `error`, each with `data` = the partial `AgentRunResult`. |
| R15 | IF the SDK throws after it yielded a result message THEN THE SYSTEM SHALL keep the result it already built, log the throw at debug, and answer as R14. |
| R16 | IF the SDK throws before any result, or the iteration ends without a result THEN THE SYSTEM SHALL answer with an `AgentRunResult` in `data` whose `stop_reason` is `aborted` or `budget` when the run was aborted (R19, R20, R22, R23) and `error` otherwise, using the R14 codes; WHEN the stop reason is `error` it SHALL first emit one `error` event, and the message SHALL be `upstream SDK error: <message>` cut to 2 000 characters. |
| R17 | BEFORE every tool call THE SYSTEM SHALL send `gate.decide_tool_call` to Forge with `{run_id, phase, profile_name, tool_name, input_json}` and let the tool run only when the answer is a valid decision with `allow: true` and `capture: false`. |
| R18 | IF the gate answer is an error response, does not arrive within 5 s, is malformed (`allow` not boolean, `capture` present and not boolean, or `allow` and `capture` both true), or the run is aborted or stdin closes while waiting THEN THE SYSTEM SHALL deny the tool. WHEN `capture` is true THE SYSTEM SHALL deny the tool and give the model the stub message of §4.8. Every decision SHALL emit one `gate_decision` event (`allow`, `deny` or `capture`). |
| R19 | WHEN the run has a `token_budget` and the deduplicated tokens of the run (§4.7) exceed it THE SYSTEM SHALL abort the SDK run and finish it with stop reason `budget` (error -32004). |
| R20 | WHEN `agent.abort {run_id}` arrives for a running run THE SYSTEM SHALL abort it, deny its pending gate asks, answer `{aborted: true}`, and later answer the run with -32002; for an unknown, finished or already-aborting run it SHALL answer `{aborted: false}`. IF `run_id` is missing or blank THEN it SHALL answer -32602. |
| R21 | WHEN `agent.fork {session_id}` arrives THE SYSTEM SHALL call SDK `forkSession(session_id, {dir})` (`dir` = optional `working_directory` param) and answer `{session_id: <new id>}`; IF `session_id` is blank THEN -32602; IF the SDK throws THEN -32003. |
| R22 | WHEN `sidecar.shutdown` arrives THE SYSTEM SHALL abort every running run, wait at most 1 s for their responses, answer `{}`, stop reading stdin, flush stdout and leave the process with exit code 0. |
| R23 | WHEN stdin reaches EOF, or the process gets SIGTERM or SIGINT, THE SYSTEM SHALL abort every running run, deny pending gate asks, flush stdout and leave with exit code 0, without calling `process.exit()` while frames are pending. |
| R24 | IF the launcher runs on Node older than 22.18.0 THEN it SHALL write `forge-sidecar: Node >= 22.18.0 is required, found <version>` to stderr, write nothing to stdout, and exit 1. |
| R25 | THE SYSTEM SHALL load the SDK lazily at start-up through one loader; IF the package cannot be imported THEN it SHALL log the reason at warn on stderr and announce no agent capabilities (R07), and no other module SHALL import the SDK at run time. |
| R26 | THE SYSTEM SHALL log to stderr only, at the level in `FORGE_LOG_LEVEL` (`debug`, `info`, `warn`, `error`; default and any other value `warn`), and SHALL never log params, prompts, tool inputs, tool outputs or environment values; log lines name the method, id and run id only. |
| R27 | THE SYSTEM SHALL replay every transcript in `sidecars/protocol/conformance/` (S09 §4.5) whose `requires_capabilities` are all announced, with the SDK stubbed from its `fake_core`, and each SHALL pass. |
| R28 | WHEN Forge answers a request the host never sent, or with an unknown id THE SYSTEM SHALL drop the answer and log it at debug. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The host is plain TypeScript run by Node's type stripping: no build step, no `dist/`. Imports carry `.ts` extensions; every SDK or Node type import is `import type`. | https://nodejs.org/api/typescript.html (research R4); decisions.md D07 |
| D02 | A plain `bin/forge-sidecar.mjs` launcher checks the Node version first, then `import`s `src/main.ts`, so an old Node fails with a clear message instead of a syntax error. | research R4; 05-architecture.md §2 row `sidecars/typescript/` (Node ≥ 22.18) |
| D03 | The SDK is used only behind an `AgentSdk` interface (§4.3). `sdk_loader.ts` is the one place that imports `@anthropic-ai/claude-agent-sdk`, with `await import()`. Tests pass a fake. | decisions.md D07 ("SDK-backed clients load lazily"); research R1 |
| D04 | The tool set is restricted with the SDK `tools` option (the available set), never with `allowedTools`, because `allowedTools` auto-approves and "does not restrict Claude to only these tools", and "auto-approved tools never reach canUseTool". | https://code.claude.com/docs/en/agent-sdk/typescript, https://code.claude.com/docs/en/agent-sdk/permissions (research R1, R2); S08 D19 |
| D05 | The gate is a `PreToolUse` hook with no matcher (all tools), `timeout: 10` s and `onFailure: "block"`, plus `canUseTool` as a back-stop for calls the hook did not settle. The hook runs even for calls an allow rule or a permission mode would approve. | https://code.claude.com/docs/en/agent-sdk/hooks, /permissions (research R2) |
| D06 | The host rejects (-32602) any `allowed_tools` entry not in `Read, Write, Edit, NotebookEdit, Glob, Grep, WebSearch, WebFetch`. `Bash` and `Agent` can never reach the SDK even if Go had a bug. | S08 D12 (`Bash`, `Agent` not in the catalog); 05-architecture.md §8.1 (fail closed) |
| D07 | `permissionMode: "default"`, `settingSources: []`, `persistSession: true`. No user, project or local settings can add allow rules; sessions persist so `resume` and `forkSession` work. | research R1 (`settingSources` `[]` disables settings; `persistSession` default true) |
| D08 | Gate params omit `target_path` and `effect_class`. Both are optional; Go's catalog reads the path from `input_json` itself and the host has no better knowledge. | S08 §4.2 example (no `target_path`); S09 §4.2 (optional fields) |
| D09 | `capture: true` denies the tool and returns the §4.8 stub as the deny message: the tool does not run and the model learns why. | S09 §4.1 ("the host answers the model with a stub") |
| D10 | Wire names follow S09 §4.2: `output_schema_json`, `structured_output_json`, `input_json`; the result carries exactly `session_id`, `final_text`, `structured_output_json` (omitted when none), `usage`, `stop_reason`. No `num_turns` on the wire (S09 result schemas forbid extra keys; see Q01). | S09 §4.2, §4.5 ("a sidecar message may not have extra keys in result") |
| D11 | Stop-reason mapping is S07's table: `success`→`completed`, `error_max_turns`→`max_turns`, `error_max_budget_usd`→`budget`, abort→`aborted`, any other `error_*`→`error`. A `success` result with `is_error: true` maps to `error` (Q02). The host's own token budget gives `budget`. | S07 §4.1 table, S07 D07 |
| D12 | Non-success answers are JSON-RPC errors with the partial result in `data`: -32002 aborted, -32003 error, -32004 budget. `completed` and `max_turns` are results (the run ended normally; Go decides what a turn cap means). | 06-contracts.md §6 error codes; S09 §4.6 transcript 05 (abort → -32002) |
| D13 | Usage on the result comes from the result message (`usage.*`, `total_cost_usd`), never from summing steps. The token budget counts assistant-message usage deduplicated by `message.id`, input + output tokens (Q03). | S07 §4.1 table and D04; https://code.claude.com/docs/en/agent-sdk/cost-tracking (research R3) |
| D14 | The host never emits `run_started`, `usage` or `run_finished`. The Go adapter adds them, exactly as the scripted adapter does, so cost is counted once. | S07 §4.4 (adapter adds those), S07 D04 |
| D15 | A result seen before a trailing throw is kept: "a single-shot query() throws after yielding an error result". | https://code.claude.com/docs/en/agent-sdk/agent-loop (research R3) |
| D16 | stdout is guarded by replacing `console.*` writers and `process.stdout.write` with stderr writers at start-up; frames go through a private bound copy of the real `process.stdout.write`. | https://modelcontextprotocol.io/specification/2025-06-18/basic/transports (research R5); S09 §4.1 |
| D17 | Never call `process.exit()` while frames are pending; set `process.exitCode` and let the event loop end. | https://nodejs.org/api/process.html#a-note-on-process-io (research R4) |
| D18 | Max line 8 MiB; an over-long line is answered -32700 and skipped, not fatal (the next `\n` resynchronises). | S09 §4.1 (8 MiB); S09 §4.6 transcript 07 (keep serving after a bad line) |
| D19 | Gate wait 5 s; shutdown waits ≤ 1 s for runs, so the 2 s exit limit holds. | 06-contracts.md §6 (5 s); S09 §4.1 (exit within 2 s) |
| D20 | Pinned exact versions: `@anthropic-ai/claude-agent-sdk` 0.3.332, peers `@anthropic-ai/sdk` 1.14.0, `zod` 4.6.7, `@modelcontextprotocol/sdk` 1.32.2; dev `typescript` 5.9.3, `@types/node` 22.20.7. TypeScript 7.x is a new major the SDK types were not checked against. | `npm view` 2026-11-28 (research "Versions checked"); `onFailure` needs SDK ≥ 0.3.317 (research R2) |
| D21 | Event text fields are cut to 8 192 characters with the suffix `…[truncated]`; a tool input whose JSON is over 32 768 bytes is sent **in the `tool_call` event** as `{"truncated":true,"bytes":<n>}`. The gate request always gets the full input (as S16 D20), because S08 reads `file_path` from it. Keeps events far below the 8 MiB line cap and S07's 64 KiB data cap. | S07 open question (64 KiB data cap); S09 §4.1 (8 MiB) |
| D22 | Host-to-Forge request ids are integers from 1, separate from Forge's ids (direction tells them apart). | S09 §4.1 ("any JSON string or integer and are echoed back") |

## 4. Contracts

### 4.1 Package layout (`sidecars/typescript/`)
```
sidecars/typescript/
  package.json          tsconfig.json          .gitignore (node_modules/)       README.md
  package-lock.json     (generated by `npm install`, never hand-edited)
  bin/forge-sidecar.mjs        launcher: Node version check, then import("../src/main.ts")
  bin/node_version_check.mjs   export function isSupportedNodeVersion(version: string): boolean
  src/main.ts                  wires real stdin/stdout, stdio guard, logger, clock, SDK loader, host
  src/json_rpc.ts              envelope types, parseFrame(), error-code constants, response builders
  src/line_transport.ts        LineReader (split + 8 MiB cap) and FrameWriter (backpressure, flush)
  src/stdio_guard.ts           installStdioGuard(): returns the private stdout writer
  src/logger.ts                createLogger(levelName, writeLine)
  src/protocol_types.ts        wire types of §4.4 (snake_case)
  src/request_validation.ts    validateHelloParams / validateAgentRunParams / validateForkParams / validateAbortParams
  src/sdk_types.ts             the SDK subset the host reads (structural types, cited)
  src/sdk_loader.ts            loadAgentSdk(): the only SDK import
  src/options_mapper.ts        toQueryOptions(request, gateCallbacks, abortController, logger)
  src/event_mapper.ts          toForgeEvents(sdkMessage, runId, clock)
  src/result_mapper.ts         toAgentRunResult(resultMessage, runState)
  src/usage_tracker.ts         UsageTracker (dedupe by message id, budget check)
  src/tool_gate.ts             ToolGate (asks Forge, timeout, decision cache by tool_use_id)
  src/agent_runner.ts          runAgent(request, dependencies): one SDK run to one AgentRunResult
  src/sidecar_host.ts          SidecarHost: dispatch, runs map, outgoing requests, shutdown
  test/*.test.ts               node --test suites (§7)
  test/fakes/fake_sdk.ts       FakeAgentSdk: scripted SDK messages, invokes hooks/canUseTool
  test/fakes/fake_core_sdk.ts  turns an S09 transcript `fake_core` into a FakeAgentSdk script
  test/fakes/fake_clock.ts     fixedClock(): 2026-11-28T09:00:00.000Z (same instant as internal/testutil FixedTime)
  test/fakes/memory_streams.ts in-memory stdin/stdout pair for host tests
```

`package.json` (exact):
```json
{
  "name": "forge-sidecar-typescript",
  "version": "0.1.0",
  "private": true,
  "type": "module",
  "engines": { "node": ">=22.18.0" },
  "bin": { "forge-sidecar": "bin/forge-sidecar.mjs" },
  "scripts": {
    "test": "node --test \"test/**/*.test.ts\"",
    "typecheck": "tsc --noEmit"
  },
  "dependencies": {
    "@anthropic-ai/claude-agent-sdk": "0.3.332",
    "@anthropic-ai/sdk": "1.14.0",
    "@modelcontextprotocol/sdk": "1.32.2",
    "zod": "4.6.7"
  },
  "devDependencies": { "typescript": "5.9.3", "@types/node": "22.20.7" }
}
```
`tsconfig.json`: `{"compilerOptions":{"noEmit":true,"target":"esnext","module":"nodenext","rewriteRelativeImportExtensions":true,"erasableSyntaxOnly":true,"verbatimModuleSyntax":true,"strict":true,"allowImportingTsExtensions":true},"include":["src","test","bin"]}` (Node's recommended set, research R4). `erasableSyntaxOnly` forbids `enum`, `namespace` and parameter properties, which type stripping cannot run.

### 4.2 Launch
Command (for S17's factory): `node <FORGE_SIDECAR_HOME>/typescript/bin/forge-sidecar.mjs`, working directory
`<FORGE_SIDECAR_HOME>/typescript`. No arguments. Env is inherited from Forge (`ProcessSpec.Env`, S09); the host reads
only `FORGE_LOG_LEVEL`. The SDK reads its own credentials from the environment; the host never reads or logs them.
Exit codes: `0` after shutdown, EOF or signal; `1` on Node too old (R24) or an error thrown during start-up
(logged on stderr).

### 4.3 Module exports (TypeScript)
```ts
// src/json_rpc.ts
export const errorCodeParse = -32700, errorCodeInvalidRequest = -32600, errorCodeMethodNotFound = -32601,
  errorCodeInvalidParams = -32602, errorCodeInternal = -32603, errorCodeCapabilityNotSupported = -32001,
  errorCodeRunAborted = -32002, errorCodeUpstreamSdk = -32003, errorCodeBudgetExceeded = -32004;
export type RequestId = string | number;
export type IncomingFrame =
  | { kind: "request"; id: RequestId; method: string; params: Record<string, unknown> }
  | { kind: "notification"; method: string; params: Record<string, unknown> }
  | { kind: "response"; id: RequestId; result?: unknown; error?: RpcError }
  | { kind: "invalid"; id: RequestId | null; code: number; message: string };
export type RpcError = { code: number; message: string; data?: unknown };
export function parseFrame(line: string): IncomingFrame;
export function resultFrame(id: RequestId, result: unknown): object;
export function errorFrame(id: RequestId | null, error: RpcError): object;
export function requestFrame(id: number, method: string, params: object): object;
export function notificationFrame(method: string, params: object): object;

// src/line_transport.ts
export const maxLineBytes = 8 * 1024 * 1024;
export type LineHandlers = { onLine(line: string): void; onLineTooLong(): void; onEnd(): void };
export class LineReader { constructor(handlers: LineHandlers); push(chunk: Buffer): void; end(): void }
export type WriteFunction = (text: string, done: (error?: Error | null) => void) => boolean;
export class FrameWriter {
  constructor(write: WriteFunction, waitForDrain: (resume: () => void) => void);
  send(frame: object): void;          // JSON.stringify + "\n", queued while draining
  flush(): Promise<void>;             // resolves when every queued frame was written
}

// src/stdio_guard.ts
export function installStdioGuard(): WriteFunction; // returns the private real-stdout writer

// src/logger.ts
export type Logger = { debug(message: string, fields?: Record<string, string | number>): void;
  info(...): void; warn(...): void; error(...): void };
export function createLogger(levelName: string | undefined, writeLine: (line: string) => void): Logger;
// line format: `level=<level> msg="<message>" key=value …`

// src/sdk_loader.ts
export type AgentSdk = {
  version: string;
  query(input: { prompt: string; options: QueryOptions }): AsyncIterable<SdkMessage>;
  forkSession(sessionId: string, options: { dir?: string }): Promise<{ sessionId: string }>;
};
export type AgentSdkLoad = { sdk: AgentSdk } | { sdk: null; reason: string };
export function loadAgentSdk(packageRoot: string): Promise<AgentSdkLoad>;
// imports "@anthropic-ai/claude-agent-sdk" (query, forkSession) and reads
// <packageRoot>/node_modules/@anthropic-ai/claude-agent-sdk/package.json for "version"

// src/tool_gate.ts
export const gateTimeoutMilliseconds = 5000;
export type GateDecision = { allow: boolean; capture: boolean; rule: string; reason: string };
export type AskForge = (method: string, params: object) => Promise<unknown>; // rejects on error response
export class ToolGate {
  constructor(askForge: AskForge, run: { runId: string; phase: string; profileName: string },
              emitEvent: (type: string, data: object) => void, abortSignal: AbortSignal,
              timeoutMilliseconds?: number); // default gateTimeoutMilliseconds; tests pass a small value
  decide(toolName: string, input: unknown, toolUseId: string): Promise<GateDecision>; // never rejects
  preToolUseHook(input: PreToolUseHookInput, toolUseId: string | undefined, options: { signal: AbortSignal }): Promise<HookOutput>;
  canUseTool(toolName: string, input: Record<string, unknown>, options: { signal: AbortSignal; toolUseID: string }): Promise<PermissionResult>;
}
export function readGateDecision(answer: unknown): GateDecision | null; // null = malformed

// src/usage_tracker.ts
export class UsageTracker {
  constructor(tokenBudget: number);
  addAssistantMessage(message: SdkAssistantMessage): void; // counts each message.id once
  usedTokens(): number;
  isOverBudget(): boolean;                                  // usedTokens() > tokenBudget
}

// src/agent_runner.ts
export type RunDependencies = { sdk: AgentSdk; clock: () => Date; logger: Logger;
  askForge: AskForge; emit: (event: ForgeEvent) => void; abortController: AbortController };
export type RunOutcome = { result: AgentRunResult; error: RpcError | null }; // error null ⇒ send result
export function runAgent(request: AgentRunParams, dependencies: RunDependencies): Promise<RunOutcome>; // never rejects

// src/sidecar_host.ts
export type HostDependencies = { sdkLoad: AgentSdkLoad; clock: () => Date; logger: Logger;
  writer: FrameWriter; setExitCode: (code: number) => void; stopReading: () => void;
  gateTimeoutMilliseconds?: number; shutdownWaitMilliseconds?: number }; // defaults 5000 and 1000
// Abort reasons passed to AbortController.abort(reason): "aborted" (agent.abort), "shutdown" (R22/R23), "budget" (R19).
// runAgent reads signal.reason: "budget" → stop_reason budget; "aborted"/"shutdown" → stop_reason aborted.
// ToolGate deny reason: "run aborted" for "aborted"/"budget", "sidecar shutting down" for "shutdown".
export class SidecarHost {
  constructor(dependencies: HostDependencies);
  handleLine(line: string): void;
  handleLineTooLong(): void;
  handleEnd(): Promise<void>;            // stdin EOF or signal (R23)
}
```
`main.ts` is the only file that touches `process`: it calls `installStdioGuard()`, builds the `FrameWriter`
over the private writer and `process.stdout.once("drain", …)`, the logger over `process.stderr`, calls
`loadAgentSdk`, builds `SidecarHost`, feeds `process.stdin` chunks into a `LineReader`, and maps `SIGTERM`/`SIGINT`
to `host.handleEnd()`.

### 4.4 Wire types (`src/protocol_types.ts`; snake_case, S09 §4.2)
```ts
export type HelloParams = { forge_version: string; protocol_version: number };
export type HelloResult = { protocol_version: 1; language: "typescript"; sdk_version: string; capabilities: string[] };
export type AgentRunParams = {
  run_id: string; phase: string; profile_name: string; prompt: string; model: string; // required (S09 §4.2 bold)
  system_prompt?: string; allowed_tools?: string[]; write_allowlist?: string[]; max_turns?: number; token_budget?: number;
  output_schema_json?: Record<string, unknown> | null; resume_session_id?: string; working_directory?: string;
};
export type Usage = { model: string; input_tokens: number; output_tokens: number;
  cache_read_tokens: number; cache_write_tokens: number; cost_usd: number };
export type AgentRunResult = { session_id: string; final_text: string;
  structured_output_json?: unknown; usage: Usage; stop_reason: "completed" | "max_turns" | "budget" | "aborted" | "error" };
export type ForgeEvent = { at: string; run_id: string; type: string; data: Record<string, unknown>; schema_version: 1 };
export type ToolCallRequestParams = { run_id: string; phase: string; profile_name: string; tool_name: string; input_json: unknown };
```

`agent.run` validation (R10), first failure wins, in this order:

| field | rule | message |
|---|---|---|
| `run_id` | string, not blank, ≤ 128 chars | `invalid params: run_id must be a non-blank string of at most 128 characters` |
| `phase`, `profile_name`, `model`, `prompt` | string, not blank | `invalid params: <field> must be a non-blank string` |
| `system_prompt` | string when present (default `""`) | `invalid params: system_prompt must be a string` |
| `allowed_tools` | array of strings, each in the D06 list, no duplicates (default `[]`) | `invalid params: allowed_tools has unsupported tool "<name>"` |
| `write_allowlist` | array of strings (default `[]`); not enforced here, the S08 gate is the authority | `invalid params: write_allowlist must be an array of strings` |
| `max_turns`, `token_budget` | absent, or integer > 0 (absent: `maxTurns` not set / no host token budget; S09 marks both optional and S17 omits them when 0) | `invalid params: <field> must be an integer greater than 0` |
| `output_schema_json` | absent, `null`, or a JSON object | `invalid params: output_schema_json must be a JSON object` |
| `resume_session_id` | absent, `""` or a string matching `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` | `invalid params: resume_session_id is not a valid session id` |
| `working_directory` | absent, `""`, or an absolute path string (absent or `""`: `cwd` not set; S09 marks it optional, S17 always sends an absolute one) | `invalid params: working_directory must be an absolute path` |

Example `agent.run` request line:
```json
{"jsonrpc":"2.0","id":2,"method":"agent.run","params":{"run_id":"run-20261128T090000-a1b2c3","phase":"build","profile_name":"builder","system_prompt":"You build Forge workflows.","prompt":"Write src/nodes/draft_post/body.ts","model":"claude-opus-5-5","allowed_tools":["Read","Write"],"write_allowlist":["src/**"],"max_turns":60,"token_budget":300000,"working_directory":"/home/a/project"}}
```

### 4.5 Option mapping (`toQueryOptions`; names from https://code.claude.com/docs/en/agent-sdk/typescript)
| SDK `Options` field | value |
|---|---|
| `prompt` (argument of `query`) | `prompt` (a string; single-shot query) |
| `systemPrompt` | `system_prompt` (omitted when `""`) |
| `model` | `model` |
| `tools` | `allowed_tools` (the available set, D04) |
| `allowedTools` | never set |
| `maxTurns` | `max_turns` only when present |
| `outputFormat` | `{ type: "json_schema", schema: output_schema_json }` only when present |
| `resume` | `resume_session_id` only when non-empty |
| `cwd` | `working_directory` only when non-empty |
| `abortController` | the run's `AbortController` |
| `permissionMode` | `"default"` |
| `settingSources` | `[]` |
| `persistSession` | `true` |
| `hooks` | `{ PreToolUse: [{ hooks: [gate.preToolUseHook], timeout: 10, onFailure: "block" }] }` (no `matcher` = every tool) |
| `canUseTool` | `gate.canUseTool` |
| `stderr` | `(data) => logger.debug("sdk stderr", {bytes: data.length})` (content not logged, R26) |

### 4.6 SDK message → Forge event (`toForgeEvents`)
| SDK message (`sdk_types.ts`) | events (S07 §4.3 payloads) |
|---|---|
| `{type:"system", subtype:"init", session_id, model}` | none; the run remembers `session_id` and `model` |
| `{type:"assistant", message:{id, content, usage}}` | per content block, in order: `text` → `assistant_text {text}`; `tool_use {id, name, input}` → `tool_call {tool_use_id, tool_name, input}`; other blocks (thinking …) → none. `usage` feeds `UsageTracker` (no event). |
| `{type:"user", message:{content}}` with `tool_result` blocks | per block: `tool_result {tool_use_id, is_error (default false), text}`; `text` = the block's string content, or its text parts joined with `\n`, with each non-text part written as `[<type>]` |
| `{type:"result", …}` | none (§4.7 builds the answer) |
| any other type or subtype | none (ignored, logged at debug by type name) |
| SDK throw (R16) | `error {message, code: "upstream_sdk_error"}` |
| gate decision (R18) | `gate_decision {tool_name, decision, reason}` |

Example notification:
```json
{"jsonrpc":"2.0","method":"agent.event","params":{"run_id":"run-20261128T090000-a1b2c3","event":{"at":"2026-11-28T09:00:00.000Z","run_id":"run-20261128T090000-a1b2c3","type":"tool_call","data":{"tool_use_id":"toolu_01","tool_name":"Write","input":{"file_path":"src/nodes/draft_post/body.ts","content":"export {}"}},"schema_version":1}}}
```

### 4.7 Result mapping (`toAgentRunResult`; S07 §4.1 table)
| SDK `SDKResultMessage` | `AgentRunResult` |
|---|---|
| `session_id` (else the init message's, else `resume_session_id`, else `""`) | `session_id` |
| `result` when subtype is `success` and `is_error` is not true, else `""` | `final_text` |
| `structured_output` when present | `structured_output_json` (key omitted otherwise) |
| `usage.input_tokens` / `output_tokens` / `cache_read_input_tokens` / `cache_creation_input_tokens` (missing → 0) | `usage.input_tokens` / `output_tokens` / `cache_read_tokens` / `cache_write_tokens` |
| `total_cost_usd` (missing or not finite → 0) | `usage.cost_usd` |
| the init message `model`, else `model` param | `usage.model` |
| subtype per D11; the run's abort reason overrides (`aborted` from R20/R22/R23, `budget` from R19) | `stop_reason` |

Budget counting (D13): `UsageTracker` adds `usage.input_tokens + usage.output_tokens` of each assistant message the
first time its `message.id` is seen. After each assistant message, if `isOverBudget()`, the run sets abort reason
`budget` and calls `abortController.abort()`.

### 4.8 Gate flow (`ToolGate`)
1. `decide(toolName, input, toolUseId)`: if a decision for `toolUseId` is cached, return it. Else send request
   `gate.decide_tool_call` with `ToolCallRequestParams` (`input_json` = the full `input`; the D21 cap applies only to events), race it with a
   5 s timer and the run's abort signal, read the answer with `readGateDecision`, cache and emit `gate_decision`.
2. Deny reasons the host writes itself: `gate timeout after 5s`, `gate error <code>: <message>`,
   `gate answer malformed`, `run aborted`, `sidecar shutting down`. Their `rule` is `sidecar_fail_closed`.
3. `preToolUseHook` returns `{ hookSpecificOutput: { hookEventName: "PreToolUse", permissionDecision: "allow" | "deny", permissionDecisionReason } }`.
4. `canUseTool` returns `{ behavior: "allow", updatedInput: input }` or `{ behavior: "deny", message }`.
5. Capture stub message: `Forge captured this call instead of running it (<reason>). The effect is recorded for review; continue without it.`
6. `gate_decision.decision` = `capture` when `capture` is true, `allow` when allowed, else `deny`; `reason` = the decision's reason.

Example gate request line: `{"jsonrpc":"2.0","id":1,"method":"gate.decide_tool_call","params":{"run_id":"run-20261128T090000-a1b2c3","phase":"build","profile_name":"builder","tool_name":"Write","input_json":{"file_path":".forge/judge/x","content":"y"}}}`

### 4.9 Errors (all answered on stdout as JSON-RPC errors)
| situation | code | message |
|---|---|---|
| bad JSON / line too long | -32700 | `parse error` / `line too long` |
| not a request object, batch, before hello | -32600 | `invalid request` / `sidecar.hello must be first` |
| unknown method | -32601 | `method not found: <method>` |
| bad params | -32602 | §4.4 table |
| handler crash | -32603 | `internal error` |
| capability not announced | -32001 | `capability not supported: <method>` |
| run aborted | -32002 | `run aborted` (data = result) |
| SDK failure / `error` stop | -32003 | `upstream SDK error: <message>` (data = result) |
| token budget | -32004 | `token budget exceeded: <used> > <budget>` (data = result) |

## 5. Changes in build order
All files are new. There is no TypeScript in the repo yet; each file copies the shape of the Go reference domain
in spirit (one job per file, full-word names, ≤ 40-line functions, ≤ 2 nesting levels, `.claude/rules/simple-code.md`).

1. `sidecars/typescript/package.json`, `tsconfig.json`, `.gitignore`, `README.md` (how to run, test, install).
2. `src/json_rpc.ts`, `src/protocol_types.ts` + `test/json_rpc.test.ts`.
3. `src/line_transport.ts`, `src/stdio_guard.ts`, `src/logger.ts` + their tests; `test/fakes/memory_streams.ts`, `test/fakes/fake_clock.ts`.
4. `src/request_validation.ts` + test.
5. `src/sdk_types.ts`, `src/sdk_loader.ts` (no unit test needs the package; T07 covers the "missing" branch).
6. `src/options_mapper.ts`, `src/event_mapper.ts`, `src/result_mapper.ts`, `src/usage_tracker.ts` + tests.
7. `src/tool_gate.ts` + test.
8. `src/agent_runner.ts` + test, with `test/fakes/fake_sdk.ts`.
9. `src/sidecar_host.ts` + tests (dispatch, fork, abort, shutdown, EOF).
10. `test/fakes/fake_core_sdk.ts` + `test/conformance_replay.test.ts`.
11. `src/main.ts`, `bin/node_version_check.mjs`, `bin/forge-sidecar.mjs` + `test/process.test.ts`.
12. `package-lock.json` from `npm install` (generated; never hand-edited). If the network is unavailable the lockfile is left out and the built note says so.
13. `docs/features/002-forge-v1/built/S15-agent-sidecar-typescript.md`.

## 6. Edge cases
| id | case | expected |
|---|---|---|
| E01 | line `{not json` | `{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"parse error"}}`; next line served |
| E02 | line `[{"jsonrpc":"2.0","id":1,"method":"sidecar.hello"}]` | -32600, `id: null` |
| E03 | `{"jsonrpc":"1.0","id":4,"method":"x"}` | -32600, `id: 4` |
| E04 | `params` is `[1]` | -32600 |
| E05 | `agent.run` before hello | -32600 `sidecar.hello must be first` |
| E06 | hello without `protocol_version` | -32602 `invalid params: protocol_version must be an integer` |
| E07 | `text.extract` on this host | -32001 `capability not supported: text.extract` |
| E08 | method `agent.dance` | -32601 `method not found: agent.dance` |
| E09 | notification `{"jsonrpc":"2.0","method":"agent.run","params":{}}` | nothing written |
| E10 | SDK package missing (no `node_modules`) | hello capabilities `[]`, `sdk_version` `""`, warn log; `agent.run` -32001 |
| E11 | 9 MiB line, then hello | -32700 `line too long`, then hello answered |
| E12 | line ending `\r\n`, blank lines | treated as the line without `\r`; blank lines ignored |
| E13 | prompt with emoji and U+2028 | passed unchanged to the SDK; frames still one line each |
| E14 | blank `run_id`, `max_turns: 0`, `token_budget: -1`, `max_turns: 2.5` | -32602 naming the first bad field (§4.4 order). A request with only the five required fields (S09 transcript 02 shape) is valid: no `maxTurns`, no `cwd`, no host budget, `tools: []` |
| E15 | `allowed_tools: ["Bash"]` or `["Agent"]` or `["Read","Read"]` | -32602 `allowed_tools has unsupported tool "Bash"` / duplicate message; SDK not called |
| E16 | `output_schema_json: "x"` | -32602 |
| E17 | `resume_session_id: "../state"` | -32602 |
| E18 | `working_directory: "relative/dir"` | -32602 |
| E19 | same `run_id` while running | -32602 `run_id is already running`; first run unaffected |
| E20 | same `run_id` after it finished | accepted as a new run |
| E21 | SDK throws before any message | one `error` event; -32003 with data `{session_id:"", …, stop_reason:"error"}` |
| E22 | SDK yields `error_during_execution` result then throws | answer -32003 with the mapped result; throw only logged |
| E23 | result `success` with `is_error: true` | `stop_reason: error`, `final_text: ""`, -32003 |
| E24 | result `error_max_structured_output_retries` | `stop_reason: error`, -32003 |
| E25 | result `error_max_turns` | result (not error) with `stop_reason: max_turns` |
| E26 | iteration ends with no result | -32003 `upstream SDK error: SDK ended without a result` |
| E27 | two assistant messages with the same `message.id` | tokens counted once |
| E28 | tokens exceed budget mid-run | abort; -32004 `token budget exceeded: 300120 > 300000`; data `stop_reason: budget` |
| E29 | gate answers after 5 s | tool denied with `gate timeout after 5s`; the late answer is dropped (R28) |
| E30 | gate answers error -32603 | tool denied `gate error -32603: …` |
| E31 | gate answers `{"allow":"yes"}` or `{"allow":true,"capture":true}` | denied `gate answer malformed` |
| E32 | gate answers `{"allow":false,"capture":true,"rule":"external_write_captured","reason":"deploy only"}` | denied with the capture stub; `gate_decision` decision `capture` |
| E33 | hook and `canUseTool` both fire for one `tool_use_id` | Forge asked once (cached decision) |
| E34 | `agent.abort` while a gate ask is pending | the ask is denied `run aborted`; abort answers `{aborted:true}`; run answers -32002 |
| E35 | `agent.abort` unknown run, or twice | `{aborted:false}` (second time too) |
| E36 | `agent.fork` with an id the SDK rejects | -32003 with the SDK message |
| E37 | stdin EOF mid-run | run aborted, pending gate asks denied, -32002 written, exit code 0 |
| E38 | `sidecar.shutdown` with a run that does not settle in 1 s | `{}` answered anyway after 1 s, exit code 0 |
| E39 | stdout write returns `false` | later frames wait for `drain`; order kept |
| E40 | a dependency calls `console.log("hi")` during a run | `hi` appears on stderr; stdout stays frames only |
| E41 | tool_result content with an image part | `text` contains `[image]` |
| E42 | assistant text of 20 000 characters | event `text` is 8 192 characters + `…[truncated]` |
| E43 | tool input JSON of 40 000 bytes | `tool_call.input` = `{"truncated":true,"bytes":40000}`; gate still gets the full input |
| E44 | Forge sends a response with an unknown id | dropped, debug log |
| E45 | `FORGE_LOG_LEVEL=verbose` | logger uses `warn` |
| E46 | Node 22.17.0 | launcher stderr message, exit 1, empty stdout |
| E47 | `agent.run` params with an unknown field `extra` | accepted, field ignored |
| E48 | `total_cost_usd` missing | `cost_usd: 0` |

Gate deny inside one run (E29–E32) never fails the run: the SDK continues and the run answers by its own result.

## 7. Test plan (TDD order)
All tests use `node:test` and `node:assert/strict`, run with `node --test` and type stripping, and import no npm
package. Host tests use `test/fakes/memory_streams.ts`, `fixedClock()` and `FakeAgentSdk`; no real SDK, no network,
no timers longer than needed (the gate timeout is injected as a parameter in unit tests; R18's 5 s default is
asserted as the constant).

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R05 | unit | parseFrame classifies requests, notifications, responses and invalid frames | sidecars/typescript/test/json_rpc.test.ts | table: E01–E04, valid request, notification, response with result, response with error |
| T02 | R01, R04 | unit | LineReader splits chunks, strips CR, skips blank lines and caps long lines | sidecars/typescript/test/line_transport.test.ts | a frame split over 3 chunks, E11, E12, multi-byte UTF-8 split across chunks |
| T03 | R03 | unit | FrameWriter waits for drain and keeps order | sidecars/typescript/test/line_transport.test.ts | write returns false once (E39); flush resolves after all writes |
| T04 | R02 | unit | installStdioGuard sends console output and stray stdout writes to stderr | sidecars/typescript/test/stdio_guard.test.ts | runs in a child `node` process: E40; stdout has only the frame written through the private writer |
| T05 | R26 | unit | createLogger honours the level and never prints fields it was not given | sidecars/typescript/test/logger.test.ts | table debug/info/warn/error/unset/`verbose` (E45) |
| T06 | R06, R07 | unit | host answers hello first and refuses other methods before it | sidecars/typescript/test/sidecar_host_dispatch.test.ts | E05, E06; hello result with fake SDK version `0.3.332` and three capabilities |
| T07 | R07, R08, R25 | unit | host without an SDK announces no agent capabilities and refuses agent methods | sidecars/typescript/test/sidecar_host_dispatch.test.ts | `sdkLoad = {sdk:null}`: E10, E07; `loadAgentSdk` on an empty temp dir returns `sdk:null` with a reason |
| T08 | R08, R09 | unit | host answers unknown methods, ignores notifications and reports handler crashes | sidecars/typescript/test/sidecar_host_dispatch.test.ts | E08, E09; a fake SDK whose `version` getter throws a TypeError during hello → -32603 `internal error`, no stack on stdout, error logged on stderr, next request served |
| T09 | R10 | unit | validateAgentRunParams rejects each bad field with its message | sidecars/typescript/test/request_validation.test.ts | table E14–E18, E47, one full valid request and one with only the five required fields |
| T10 | R12 | unit | toQueryOptions maps a request to SDK options and never pre-approves tools | sidecars/typescript/test/options_mapper.test.ts | every §4.5 row; `allowedTools` absent; `permissionMode` `"default"`; no `outputFormat`/`resume` when absent |
| T11 | R13 | unit | toForgeEvents maps assistant, user and other messages | sidecars/typescript/test/event_mapper.test.ts | table: text, tool_use, thinking, tool_result string, tool_result parts with image (E41), unknown type; E42, E43; `at` = fixed clock |
| T12 | R14 | unit | toAgentRunResult maps every result subtype | sidecars/typescript/test/result_mapper.test.ts | table: 5 subtypes + E23 + E48 + abort override; S07 mapping table |
| T13 | R19 | unit | UsageTracker counts each message id once and reports over budget | sidecars/typescript/test/usage_tracker.test.ts | E27; budget 100: 60 + 60 → over |
| T14 | R17 | unit | ToolGate allows only on a valid allow decision and asks Forge once per tool use | sidecars/typescript/test/tool_gate.test.ts | params sent equal §4.8 example; E33; hook output and canUseTool result shapes |
| T15 | R18 | unit | ToolGate denies on timeout, error, malformed answer, abort and capture | sidecars/typescript/test/tool_gate.test.ts | table E29–E32, E34; each emits one `gate_decision`; hook `permissionDecision` `deny` |
| T16 | R13, R14 | unit | runAgent streams events then returns the completed result | sidecars/typescript/test/agent_runner.test.ts | fake SDK: init, assistant text, tool_use, gate allow, tool_result, success; events in order, no `run_started`/`usage`/`run_finished` |
| T17 | R14, R15, R16 | unit | runAgent maps SDK failures to upstream errors and keeps a result before a trailing throw | sidecars/typescript/test/agent_runner.test.ts | E21, E22, E24, E25, E26 |
| T18 | R19 | unit | runAgent aborts a run that goes over its token budget | sidecars/typescript/test/agent_runner.test.ts | E28: abort signal fired, -32004, `stop_reason: budget` |
| T19 | R11, R20 | unit | host aborts a running run and refuses a duplicate run id | sidecars/typescript/test/sidecar_host_runs.test.ts | E19, E20, E34, E35; abort answer before the run's -32002; blank `run_id` → -32602 |
| T20 | R21 | unit | host forks a session through the SDK | sidecars/typescript/test/sidecar_host_runs.test.ts | `{session_id:"sess-1", working_directory:"/w"}` → fake `forkSession("sess-1",{dir:"/w"})` → `{session_id:"sess-2"}`; blank → -32602; E36 |
| T21 | R22 | unit | host shuts down after aborting runs | sidecars/typescript/test/sidecar_host_lifecycle.test.ts | `{}` last frame, stopReading called, exit code 0; E38 with a fake that never settles |
| T22 | R23 | unit | host aborts runs and exits cleanly on stdin end | sidecars/typescript/test/sidecar_host_lifecycle.test.ts | E37; pending gate ask denied `sidecar shutting down` |
| T23 | R28 | unit | host drops answers to requests it never sent | sidecars/typescript/test/sidecar_host_runs.test.ts | E44; late gate answer after timeout dropped |
| T24 | R27 | conformance | every S09 transcript the host supports replays exactly | sidecars/typescript/test/conformance_replay.test.ts | reads `../protocol/conformance/*.json`; `fake_core` → `FakeAgentSdk` (events → SDK messages, `tool_calls` → hook calls in order, `result` → a `success`/`error_*` result message, `error` → a throw); matches `$any_*` placeholders; no extra keys in `result`; `01`–`08` pass with the fake SDK loaded; a transcript whose `requires_capabilities` are not all announced is reported as skipped by name, never silently passed |
| T25 | R24 | unit | isSupportedNodeVersion accepts 22.18.0 and later | sidecars/typescript/test/process.test.ts | table: `v22.17.0` false (E46), `v22.18.0` true, `v23.0.0` true, `v24.22.0` true, `v18.20.0` false, garbage false |
| T26 | R02, R07, R22, R25 | process | real launcher answers hello and shutdown with only frames on stdout | sidecars/typescript/test/process.test.ts | spawns `node bin/forge-sidecar.mjs`; hello, a `{not json` line, shutdown; every stdout line parses; `agent.run` in capabilities iff `node_modules/@anthropic-ai/claude-agent-sdk/package.json` exists; exit code 0 within 2 s |
| T27 | R23 | process | real launcher exits 0 when stdin closes | sidecars/typescript/test/process.test.ts | hello then close stdin; exit 0, nothing extra on stdout |
| T28 | R27, R17 | e2e (handed to wire-wave-2, S20) | `FORGE_CORE=sidecar-ts` with the real host and a stubbed SDK is out of reach of Go tests; the wire spec adds a guarded e2e that starts the real host through S09's client, runs hello and shutdown, and prints `NOT RUN (node missing)` when Node is absent | tests/e2e/wave_02_e2e_test.go | the Go client and the TS host agree on hello and shutdown |

## 8. Out of scope
- The Go side: `sidecar.Client` (S09), `NewSidecarCoreAdapter` and the factory that picks the host from `FORGE_CORE` (S17), the gate decisions (S08), redaction of event data (S13 via S07's `EventRedactor`).
- `make test-sidecars` itself (S02 owns the Makefile). It must run `node --test "test/**/*.test.ts"` inside `sidecars/typescript` and print `NOT RUN (node missing)` or `NOT RUN (node < 22.18)` when the toolchain is absent.
- Installing npm packages on a user's machine (`npm ci` in `sidecars/typescript`); install docs belong to S01's docs and the release spec.
- Wiring (S17 / wire wave): build `sidecar.ProcessSpec{Language: "typescript", Command: ["node", "<home>/typescript/bin/forge-sidecar.mjs"], WorkingDirectory: "<home>/typescript"}`; fill `phase` in every `agent.run`; check that gate `run_id`/`phase`/`profile_name` match the run (S09 §8); add `run_started`, one `usage` and `run_finished` events from the request and the result (D14); map -32002/-32003/-32004 with `data` to stop reasons.
- Streaming input (`interrupt()`), MCP servers, subagents, `AskUserQuestion`; `text.extract` (Python, S16/S31).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | S07's `AgentRunResult.NumTurns` has no wire field because S09's result schema forbids extra keys. Should S09 add `num_turns`? | Not sent; S17 reports 0 until S09's schema adds it. Then the host adds `num_turns` from the result message's `num_turns`. |
| Q02 | A `success` result with `is_error: true` is not in S07's table. | `stop_reason: error` (fail closed: the text may be an error message, not an answer). |
| Q03 | What counts toward `token_budget`? | Deduplicated input + output tokens of assistant messages; cache tokens not counted. |
| Q04 | Exit code after SIGTERM. | 0, same as EOF (Forge caused it). |
| Q05 | Should the host enforce `write_allowlist` itself? | No; validated as strings only. S08's gate is the single authority and gets every call. |
| Q06 | Event text cap and tool-input cap. | 8 192 characters / 32 768 bytes (D21). |
| Q07 | S07 §4.3 `Event` has `schema_version`; S09's example event has none. | Sent (`schema_version: 1`); S09 allows extra keys outside `result`. |

## 10. Verification
```bash
cd sidecars/typescript && node --version        # >= v22.18.0
cd sidecars/typescript && node --test "test/**/*.test.ts"
cd sidecars/typescript && npm install && npm run typecheck   # needs network; reported NOT RUN if offline
make test-sidecars
make verify
```

## 11. Research notes
Details are in `.work/S15/research.md`.
- `tools` restricts, `allowedTools` auto-approves → D04, R12.
- PreToolUse hook with `onFailure: "block"` runs for every call; `canUseTool` misses auto-approved ones → D05.
- Trailing throw after the result; usage dedupe by message id; `taskBudget` rejected for the hard budget → D13, D15.
- Node pipes are async; never `process.exit()` with pending output; type stripping rules → D01, D02, D17.
- MCP stdio rule "MUST NOT write anything to its stdout that is not a valid message" → D16, R02.
