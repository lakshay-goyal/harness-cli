// sidecar_host.ts is the host: it answers every line Forge sends on stdin (spec R05–R11, R20–R23, R28).
// handleLine reads one frame and sends it to its handler; each handler is one Forge method.
// Runs are kept in a map by run_id from the moment they start until their answer is written.

import {
  errorCodeCapabilityNotSupported, errorCodeInternal, errorCodeInvalidRequest, errorCodeMethodNotFound, errorCodeParse,
  errorCodeRunAborted, errorCodeUpstreamSdk, errorFrame, isPlainObject, notificationFrame, parseFrame, requestFrame, resultFrame,
} from "./json_rpc.ts";
import type { IncomingFrame, RequestId, RpcError } from "./json_rpc.ts";
import type { FrameWriter } from "./line_transport.ts";
import type { Logger } from "./logger.ts";
import { abortReasonAborted, abortReasonShutdown } from "./protocol_types.ts";
import type { AgentRunParams, ForgeEvent, ForkParams, HelloResult } from "./protocol_types.ts";
import { invalidParamsError, validateAbortParams, validateAgentRunParams, validateForkParams, validateHelloParams } from "./request_validation.ts";
import type { AgentSdkLoad } from "./sdk_loader.ts";
import { runAgent, upstreamSdkMessage } from "./agent_runner.ts";
import type { RunOutcome } from "./agent_runner.ts";
import { toAgentRunResult } from "./result_mapper.ts";
import { UsageTracker } from "./usage_tracker.ts";
import type { PolicyPlaces } from "./telemetry_settings.ts";
import { gateTimeoutMilliseconds } from "./tool_gate.ts";

// agentCapabilities are the methods this host announces when the SDK loaded.
export const agentCapabilities = ["agent.run", "agent.fork", "agent.abort"];

// protocolMethods are every method of the protocol a host may announce. One that is not announced is -32001;
// a method outside this list is -32601. test.not_a_capability is reserved and never announced (protocol README §1).
const protocolMethods = ["agent.run", "agent.fork", "agent.abort", "text.extract", "test.not_a_capability"];

// defaultShutdownWaitMilliseconds is how long shutdown and stdin end wait for aborted runs to answer (D19).
export const defaultShutdownWaitMilliseconds = 1000;

// HostDependencies are what the host needs; the two wait times and policyPlaces are for tests.
export type HostDependencies = {
  sdkLoad: AgentSdkLoad;
  clock: () => Date;
  logger: Logger;
  writer: FrameWriter;
  setExitCode: (code: number) => void;
  stopReading: () => void;
  gateTimeoutMilliseconds?: number;
  shutdownWaitMilliseconds?: number;
  policyPlaces?: PolicyPlaces;
};

// RunningRun is one agent.run that has not been answered yet.
type RunningRun = { abortController: AbortController; usageTracker: UsageTracker; model: string; answered: Promise<void> };

// PendingForgeRequest is a host-to-Forge request (a gate ask) still waiting for its answer. It is forgotten when
// Forge answers, when the gate stops waiting (forgetTimer) or when its run finishes; a later answer is dropped (R28).
type PendingForgeRequest = {
  runId: string;
  resolve: (result: unknown) => void;
  reject: (error: Error) => void;
  forgetTimer?: ReturnType<typeof setTimeout>;
};

// SidecarHost answers Forge's requests, runs agents and sends their events.
export class SidecarHost {
  private dependencies: HostDependencies;
  private logger: Logger;
  private helloAnswered = false;
  private unavailableCode: "sdk_not_installed" | "sdk_incomplete" | null;
  private runs = new Map<string, RunningRun>();
  private pendingForgeRequests = new Map<number, PendingForgeRequest>();
  private nextForgeRequestId = 1;
  private endFinished: Promise<void> | null = null;
  private shuttingDown = false;

  constructor(dependencies: HostDependencies) {
    this.dependencies = dependencies;
    this.logger = dependencies.logger;
    if (dependencies.sdkLoad.sdk === null) {
      this.unavailableCode = dependencies.sdkLoad.code ?? "sdk_not_installed";
      this.logger.warn("agent SDK not loaded; no agent capabilities", { reason: dependencies.sdkLoad.reason });
    } else {
      this.unavailableCode = null;
    }
  }

  // handleLine answers one stdin line. It never throws.
  handleLine(line: string): void {
    const frame = parseFrame(line);
    if (frame.kind === "invalid") {
      this.sendAnswer(frame.id, errorFrame(frame.id, { code: frame.code, message: frame.message }));
      return;
    }
    if (frame.kind === "notification") {
      this.logger.debug("notification ignored", { method: frame.method });
      return;
    }
    if (frame.kind === "response") {
      this.handleForgeAnswer(frame);
      return;
    }
    this.handleRequest(frame.id, frame.method, frame.params);
  }

  // handleLineTooLong answers a line over 8 MiB; the line reader already skipped it.
  handleLineTooLong(): void {
    this.sendAnswer(null, errorFrame(null, { code: errorCodeParse, message: "line too long" }));
  }

  // handleEnd runs when stdin ends or a signal arrives: abort every run (denying pending gate asks), wait for
  // their answers, flush stdout and exit 0. Calling it again returns the same promise.
  handleEnd(): Promise<void> {
    if (this.endFinished === null) {
      this.endFinished = this.finishAfterEnd();
    }
    return this.endFinished;
  }

  private async finishAfterEnd(): Promise<void> {
    this.shuttingDown = true;
    await this.abortAllRunsAndWait();
    this.dependencies.stopReading();
    await this.dependencies.writer.flush();
    this.dependencies.setExitCode(0);
  }

  // handleRequest checks the session order and capabilities, then calls the method's handler.
  // A handler that throws is answered -32603 "internal error"; the error is logged by name only (R09, R26).
  private handleRequest(id: RequestId, method: string, params: Record<string, unknown>): void {
    this.logger.debug("request received", { method, id });
    try {
      this.dispatchRequest(id, method, params);
    } catch (error) {
      this.answerInternalError(id, method, error);
    }
  }

  private dispatchRequest(id: RequestId, method: string, params: Record<string, unknown>): void {
    if (method !== "sidecar.hello" && !this.helloAnswered) {
      this.sendError(id, { code: errorCodeInvalidRequest, message: "sidecar.hello must be first" });
      return;
    }
    if (method === "sidecar.hello") {
      this.answerHello(id, params);
      return;
    }
    if (method === "sidecar.shutdown") {
      this.answerShutdown(id).catch((error: unknown) => this.answerInternalError(id, method, error));
      return;
    }
    if (!protocolMethods.includes(method)) {
      this.sendError(id, { code: errorCodeMethodNotFound, message: `method not found: ${method}` });
      return;
    }
    if (!this.capabilities().includes(method)) {
      this.sendError(id, { code: errorCodeCapabilityNotSupported, message: `capability not supported: ${method}` });
      return;
    }
    this.dispatchAgentMethod(id, method, params);
  }

  private dispatchAgentMethod(id: RequestId, method: string, params: Record<string, unknown>): void {
    if (method === "agent.run") {
      this.startRun(id, params);
      return;
    }
    if (method === "agent.fork") {
      this.forkSession(id, params);
      return;
    }
    this.abortRun(id, params);
  }

  // capabilities lists the agent methods when the SDK loaded, and nothing otherwise (R07, R25).
  private capabilities(): string[] {
    return this.dependencies.sdkLoad.sdk === null ? [] : [...agentCapabilities];
  }

  // answerHello answers sidecar.hello; only a valid hello opens the session (R06, R07).
  private answerHello(id: RequestId, params: Record<string, unknown>): void {
    const validation = validateHelloParams(params);
    if (validation.error !== null) {
      this.sendError(id, validation.error);
      return;
    }
    const sdk = this.dependencies.sdkLoad.sdk;
    const hello: HelloResult = { protocol_version: 1, language: "typescript", sdk_version: sdk === null ? "" : sdk.version, capabilities: this.capabilities() };
    if (sdk !== null && typeof sdk.tool === "function" && typeof sdk.createSdkMcpServer === "function") {
      hello.custom_tools = true;
    }
    if (this.unavailableCode !== null) {
      hello.unavailable = { code: this.unavailableCode };
    }
    this.sendAnswer(id, resultFrame(id, hello));
    this.helloAnswered = true;
  }

  // startRun validates agent.run, refuses a run_id that is still running, and starts the run (R10, R11).
  // Once shutdown or stdin end has begun, a new run is answered aborted without starting the SDK.
  private startRun(id: RequestId, params: Record<string, unknown>): void {
    const validation = validateAgentRunParams(params);
    if (validation.error !== null) {
      this.sendError(id, validation.error);
      return;
    }
    if (this.shuttingDown) {
      this.refuseRunWhileShuttingDown(id, validation.params);
      return;
    }
    const runId = validation.params.run_id;
    if (this.runs.has(runId)) {
      this.sendError(id, invalidParamsError("run_id", "is already running"));
      return;
    }
    const usageTracker = new UsageTracker(validation.params.token_budget);
    const runningRun: RunningRun = { abortController: new AbortController(), usageTracker, model: validation.params.model, answered: Promise.resolve() };
    this.runs.set(runId, runningRun);
    this.logger.debug("run started", { id, run_id: runId });
    runningRun.answered = this.runAndAnswer(id, validation.params, runningRun);
  }

  // refuseRunWhileShuttingDown answers -32002 "run aborted" with the empty result of a run that shutdown aborted
  // before its first SDK message, so Forge gets an answer before the process leaves.
  private refuseRunWhileShuttingDown(id: RequestId, request: AgentRunParams): void {
    const runState = { initSessionId: "", initModel: "", requestModel: request.model, resumeSessionId: request.resume_session_id ?? "", abortReason: abortReasonShutdown };
    this.logger.debug("run refused: shutting down", { id, run_id: request.run_id });
    this.sendError(id, { code: errorCodeRunAborted, message: "run aborted", data: toAgentRunResult(null, runState) });
  }

  // runAndAnswer runs the agent, forgets the run, and only then writes its answer: Forge may start a new run with the
  // same run_id as soon as it reads the answer, and that run must never be refused as "already running".
  private async runAndAnswer(id: RequestId, request: AgentRunParams, runningRun: RunningRun): Promise<void> {
    let outcome: RunOutcome | null = null;
    try {
      outcome = await runAgent(request, {
        sdk: this.dependencies.sdkLoad.sdk as NonNullable<AgentSdkLoad["sdk"]>,
        clock: this.dependencies.clock,
        logger: this.logger,
        askForge: (method: string, gateParams: object) => this.askForge(method, gateParams, request.run_id),
        emit: (event: ForgeEvent) => this.sendEvent(event),
        abortController: runningRun.abortController,
        usageTracker: runningRun.usageTracker,
        gateTimeoutMilliseconds: this.gateTimeout(),
        policyPlaces: this.dependencies.policyPlaces,
      });
    } catch (error) {
      this.logger.error("run failed", { id, run_id: request.run_id, error: errorName(error) });
    }
    this.forgetForgeRequestsOfRun(request.run_id);
    this.runs.delete(request.run_id);
    this.sendRunAnswer(id, request.run_id, outcome);
  }

  private sendRunAnswer(id: RequestId, runId: string, outcome: RunOutcome | null): void {
    this.logger.debug("run finished", { id, run_id: runId, stop_reason: outcome === null ? "internal" : outcome.result.stop_reason });
    if (outcome === null) {
      this.sendError(id, { code: errorCodeInternal, message: "internal error" });
      return;
    }
    if (outcome.error !== null) {
      this.sendError(id, outcome.error);
      return;
    }
    this.sendAnswer(id, resultFrame(id, outcome.result));
  }

  // abortRun answers agent.abort: {aborted:true} for a running run, {aborted:false} for an unknown, finished or
  // already aborting one (R20). The run itself answers -32002 later, after this answer. Forge may have stopped waiting
  // for that answer, so this one already has the usage counted so far.
  private abortRun(id: RequestId, params: Record<string, unknown>): void {
    const validation = validateAbortParams(params);
    if (validation.error !== null) {
      this.sendError(id, validation.error);
      return;
    }
    const runningRun = this.runs.get(validation.params.run_id);
    if (runningRun === undefined || runningRun.abortController.signal.aborted) {
      this.sendAnswer(id, resultFrame(id, { aborted: false }));
      return;
    }
    runningRun.abortController.abort(abortReasonAborted);
    const { usageTracker, model } = runningRun;
    this.sendAnswer(id, resultFrame(id, usageTracker.hasCalls() ? { aborted: true, usage: usageTracker.usage(model) } : { aborted: true }));
  }

  // forkSession answers agent.fork through the SDK; an SDK failure is -32003 (R21).
  private forkSession(id: RequestId, params: Record<string, unknown>): void {
    const validation = validateForkParams(params);
    if (validation.error !== null) {
      this.sendError(id, validation.error);
      return;
    }
    this.forkThroughSdk(id, validation.params).then(
      (answer) => this.sendAnswer(id, answer),
      (error: unknown) => this.answerInternalError(id, "agent.fork", error),
    );
  }

  private async forkThroughSdk(id: RequestId, params: ForkParams): Promise<object> {
    const sdk = this.dependencies.sdkLoad.sdk as NonNullable<AgentSdkLoad["sdk"]>;
    const options = params.working_directory === undefined ? {} : { dir: params.working_directory };
    let forked: unknown;
    try {
      forked = await sdk.forkSession(params.session_id, options);
    } catch (error) {
      return errorFrame(id, { code: errorCodeUpstreamSdk, message: upstreamSdkMessage(errorMessage(error)) });
    }
    if (!isPlainObject(forked) || typeof forked.sessionId !== "string" || forked.sessionId === "") {
      return errorFrame(id, { code: errorCodeUpstreamSdk, message: upstreamSdkMessage("forkSession returned no session id") });
    }
    return resultFrame(id, { session_id: forked.sessionId });
  }

  // answerShutdown answers sidecar.shutdown (R22). A second shutdown is answered {} again.
  private async answerShutdown(id: RequestId): Promise<void> {
    // 1. Refuse new runs, abort every run and wait (at most the shutdown wait) for their answers.
    this.shuttingDown = true;
    await this.abortAllRunsAndWait();
    // 2. Answer {}.
    this.sendAnswer(id, resultFrame(id, {}));
    // 3. Stop reading stdin, flush stdout and leave with exit code 0.
    this.dependencies.stopReading();
    await this.dependencies.writer.flush();
    this.dependencies.setExitCode(0);
  }

  // abortAllRunsAndWait aborts every running run with reason "shutdown" and waits for their answers, at most
  // shutdownWaitMilliseconds, so the process can always leave within Forge's 2 s grace.
  private async abortAllRunsAndWait(): Promise<void> {
    const answers: Promise<void>[] = [];
    for (const runningRun of this.runs.values()) {
      if (!runningRun.abortController.signal.aborted) {
        runningRun.abortController.abort(abortReasonShutdown);
      }
      answers.push(runningRun.answered);
    }
    if (answers.length === 0) {
      return;
    }
    await waitAtMost(Promise.all(answers), this.dependencies.shutdownWaitMilliseconds ?? defaultShutdownWaitMilliseconds);
  }

  // askForge sends a request to Forge with the next host id and waits for the answer (D22). The gate ask has
  // its short timeout and rejects when it expires; tool.call may wait for a page fetch and has no short timer.
  private askForge(method: string, params: object, runId: string): Promise<unknown> {
    const id = this.nextForgeRequestId;
    this.nextForgeRequestId += 1;
    const isGate = method === "gate.decide_tool_call";
    const answer = new Promise<unknown>((resolve, reject) => {
      let forgetTimer: ReturnType<typeof setTimeout> | undefined;
      if (isGate) {
        forgetTimer = setTimeout(() => {
          this.pendingForgeRequests.delete(id);
          reject(new Error(`gate timeout after ${this.gateTimeout() / 1000}s`));
        }, this.gateTimeout());
        forgetTimer.unref();
      }
      this.pendingForgeRequests.set(id, { runId, resolve, reject, forgetTimer });
    });
    try {
      this.dependencies.writer.send(requestFrame(id, method, params));
    } catch (error) {
      this.forgetForgeRequest(id);
      throw error;
    }
    this.logger.debug("request sent", { method, id, run_id: runId });
    return answer;
  }

  // handleForgeAnswer settles the host request this answer belongs to; an answer to an unknown id is dropped (R28).
  private handleForgeAnswer(frame: Extract<IncomingFrame, { kind: "response" }>): void {
    const pending = typeof frame.id === "number" ? this.pendingForgeRequests.get(frame.id) : undefined;
    if (pending === undefined) {
      this.logger.debug("answer dropped: unknown id", { id: frame.id });
      return;
    }
    this.forgetForgeRequest(frame.id as number);
    if (frame.error !== undefined) {
      pending.reject(rpcErrorToError(frame.error));
      return;
    }
    pending.resolve(frame.result);
  }

  // forgetForgeRequest stops waiting for one host request; an answer to it is then dropped as unknown.
  private forgetForgeRequest(id: number): void {
    const pending = this.pendingForgeRequests.get(id);
    if (pending === undefined) {
      return;
    }
    if (pending.forgetTimer !== undefined) {
      clearTimeout(pending.forgetTimer);
    }
    this.pendingForgeRequests.delete(id);
  }

  // forgetForgeRequestsOfRun rejects and forgets every pending host request of a run that finished.
  private forgetForgeRequestsOfRun(runId: string): void {
    for (const [id, pending] of this.pendingForgeRequests) {
      if (pending.runId === runId) {
        this.forgetForgeRequest(id);
        pending.reject(new Error("run ended before Forge answered"));
      }
    }
  }

  // gateTimeout is how long the gate waits for Forge's answer: the injected time in tests, else 5 s.
  private gateTimeout(): number {
    return this.dependencies.gateTimeoutMilliseconds ?? gateTimeoutMilliseconds;
  }

  private sendEvent(event: ForgeEvent): void {
    try {
      this.dependencies.writer.send(notificationFrame("agent.event", { run_id: event.run_id, event }));
    } catch (error) {
      this.logger.error("event dropped: cannot encode", { run_id: event.run_id, error: errorName(error) });
    }
  }

  private sendError(id: RequestId | null, error: RpcError): void {
    this.sendAnswer(id, errorFrame(id, error));
  }

  // sendAnswer writes a response. When it cannot be encoded as JSON, that id is answered -32603 instead (R09).
  private sendAnswer(id: RequestId | null, frame: object): void {
    try {
      this.dependencies.writer.send(frame);
    } catch (error) {
      this.answerInternalError(id, "answer", error);
    }
  }

  private answerInternalError(id: RequestId | null, method: string, error: unknown): void {
    this.logger.error("internal error", { method, id: id ?? "null", error: errorName(error) });
    this.dependencies.writer.send(errorFrame(id, { code: errorCodeInternal, message: "internal error" }));
  }
}

// waitAtMost resolves when the promise settles or after the given time, whichever comes first.
// The timer is cleared, so it never keeps the process alive.
async function waitAtMost(promise: Promise<unknown>, milliseconds: number): Promise<void> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const timeout = new Promise<void>((resolve) => {
    timer = setTimeout(resolve, milliseconds);
  });
  try {
    await Promise.race([promise, timeout]);
  } finally {
    clearTimeout(timer);
  }
}

// rpcErrorToError turns Forge's error response into an Error that carries its numeric code.
function rpcErrorToError(rpcError: unknown): Error {
  const errorObject = isPlainObject(rpcError) ? rpcError : {};
  const message = typeof errorObject.message === "string" ? errorObject.message : "";
  const code = typeof errorObject.code === "number" ? errorObject.code : errorCodeInternal;
  return Object.assign(new Error(message), { code });
}

// errorName names an error without its text, which may hold prompts or tool data (R26).
function errorName(error: unknown): string {
  return error instanceof Error ? error.name : typeof error;
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}
