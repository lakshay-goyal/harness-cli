// effect_gate.ts is the one door every write node passes through (spec S27 §4.3, REQ-SAFE04).
// In simulate mode the gate appends the write to the simulation ledger and never calls a connector.
// In live mode it calls the connector exactly once. In probe mode (spec S77) it refuses every write, so a live read
// probe can make real read calls but can never write. The gate decides by mode only (D05); it neither retries
// nor checks idempotency (D07): the node wrapper puts IdempotencyStore.performOnce around it.

import type { ConnectorClient } from "./connector_client.ts";
import { appendLedger, isBlankText, isJsonValue, nodeIdPattern, readNow, runIdPattern } from "./ledger.ts";
import type { LedgerEntry } from "./ledger.ts";

// EffectMode is how the gate handles a write: really send it, capture it in the ledger, or refuse it (probe).
export type EffectMode = "live" | "simulate" | "probe";

// EffectRequest is one write a node wants to make.
export interface EffectRequest {
  run_id: string;
  node_id: string;
  connector: string;
  operation: string;
  effects: string;
  payload: unknown;
  idempotency_key: string;
}

// EffectResult says how the gate handled a write and what came back.
export interface EffectResult {
  mode: EffectMode;
  status: "performed" | "captured";
  result: unknown;
  ledger_entry: LedgerEntry | undefined;
}

// EffectGateOptions build a gate. mode is a plain string because it comes from config, so a typo is refused.
export interface EffectGateOptions {
  mode: string;
  now: () => Date;
  connector?: ConnectorClient;
  ledgerPath?: string;
  simulateResult?: (request: EffectRequest) => unknown;
}

// EffectGateReason says why the gate refused to be built or to pass a write.
export type EffectGateReason = "unknown_mode" | "missing_connector" | "missing_ledger" | "not_a_write" | "invalid_request" | "connector_mismatch"
  | "invalid_probe_gate" | "probe_refuses_writes";

// EffectGateError is thrown when the gate refuses. Its message never repeats the payload.
export class EffectGateError extends Error {
  readonly code = "effect_gate_refused";
  readonly reason: EffectGateReason;

  constructor(reason: EffectGateReason, message: string) {
    super(message);
    this.name = "EffectGateError";
    this.reason = reason;
  }
}

// safeConnectorNamePattern is the connector name a probe refusal may repeat; anything else is "the connector".
const safeConnectorNamePattern = /^[A-Za-z0-9_.-]{1,64}$/;

// simulatedResult is what a simulated write returns when no simulateResult is given.
const simulatedResult = { simulated: true };

// EffectGate sends or captures writes, depending on its mode.
export class EffectGate {
  readonly mode: EffectMode;
  private readonly now: () => Date;
  private readonly connector: ConnectorClient | undefined;
  private readonly ledgerPath: string;
  private readonly simulateResult: ((request: EffectRequest) => unknown) | undefined;

  // The constructor accepts only live with a connector, simulate with a ledger path (R14), or probe with neither (S77 R01).
  constructor(options: EffectGateOptions) {
    this.mode = requireEffectMode(options.mode);
    if (this.mode === "probe" && (options.connector !== undefined || options.ledgerPath !== undefined)) {
      throw new EffectGateError("invalid_probe_gate", "a probe effect gate may hold neither a connector nor a ledger path");
    }
    if (this.mode === "live" && options.connector === undefined) {
      throw new EffectGateError("missing_connector", "a live effect gate needs a connector");
    }
    if (this.mode === "simulate" && isBlankText(options.ledgerPath)) {
      throw new EffectGateError("missing_ledger", "a simulate effect gate needs a ledger path");
    }
    this.now = options.now;
    this.connector = options.connector;
    this.ledgerPath = options.ledgerPath ?? "";
    this.simulateResult = options.simulateResult;
  }

  // perform checks a write and then captures it (simulate) or sends it once (live) (R15–R17).
  async perform(request: EffectRequest): Promise<EffectResult> {
    // 0. A probe gate refuses every write before reading anything but the connector name (S77 R02).
    if (this.mode === "probe") {
      throw new EffectGateError("probe_refuses_writes", `probe mode refuses every write; nothing was sent to ${safeConnectorName(request)}`);
    }
    // 1. Only valid write requests pass the gate.
    requireValidWriteRequest(request);
    // 2. A simulation captures the write in the ledger; this path has no connector call at all.
    if (this.mode === "simulate") {
      return this.captureInLedger(request);
    }
    // 3. A live run sends the write to its connector exactly once.
    return this.sendToConnector(request);
  }

  // captureInLedger appends one ledger entry and returns the simulated result.
  private captureInLedger(request: EffectRequest): EffectResult {
    const at = readNow(this.now).toISOString();
    const result = this.buildSimulatedResult(request);
    const ledgerEntry = appendLedger(this.ledgerPath, {
      at,
      run_id: request.run_id,
      node_id: request.node_id,
      connector: request.connector,
      operation: request.operation,
      effects: request.effects as LedgerEntry["effects"],
      payload: request.payload,
      idempotency_key: request.idempotency_key,
    });
    return { mode: "simulate", status: "captured", result, ledger_entry: ledgerEntry };
  }

  // buildSimulatedResult asks simulateResult for a fake result (S35 may return a fake post id), or uses { simulated: true }.
  private buildSimulatedResult(request: EffectRequest): unknown {
    if (this.simulateResult === undefined) {
      return { ...simulatedResult };
    }
    return this.simulateResult(request);
  }

  // sendToConnector calls the connector once with the idempotency key; a connector error is rethrown unchanged.
  private async sendToConnector(request: EffectRequest): Promise<EffectResult> {
    const connector = this.connector as ConnectorClient;
    // A node may only write through the connector it declared.
    if (request.connector !== connector.name) {
      throw new EffectGateError("connector_mismatch", `node ${request.node_id} writes through ${request.connector}, but the gate holds ${connector.name}`);
    }
    const result = await connector.call(request.operation, request.payload, { idempotencyKey: request.idempotency_key });
    return { mode: "live", status: "performed", result, ledger_entry: undefined };
  }
}

// requireEffectMode returns the mode when it is exactly "live", "simulate" or "probe", else throws unknown_mode.
function requireEffectMode(mode: unknown): EffectMode {
  if (mode === "live" || mode === "simulate" || mode === "probe") {
    return mode;
  }
  throw new EffectGateError("unknown_mode", 'the effect gate mode must be "live", "simulate" or "probe"');
}

// safeConnectorName returns request.connector when it is a short plain name, else "the connector".
// It reads no other field, so a probe refusal never depends on (or repeats) the payload.
function safeConnectorName(request: unknown): string {
  if (typeof request !== "object" || request === null) {
    return "the connector";
  }
  const connector = (request as { connector?: unknown }).connector;
  if (typeof connector === "string" && safeConnectorNamePattern.test(connector)) {
    return connector;
  }
  return "the connector";
}

// requireValidWriteRequest throws not_a_write for reads, and invalid_request for a bad id, a blank field or
// a payload that is not JSON. The messages name the field, never the payload.
function requireValidWriteRequest(request: EffectRequest): void {
  if (request.effects !== "write" && request.effects !== "external_write") {
    throw new EffectGateError("not_a_write", 'the effect gate only passes effects "write" and "external_write"');
  }
  if (typeof request.run_id !== "string" || !runIdPattern.test(request.run_id)) {
    throw invalidRequest("run_id");
  }
  if (typeof request.node_id !== "string" || !nodeIdPattern.test(request.node_id)) {
    throw invalidRequest("node_id");
  }
  if (isBlankText(request.connector)) {
    throw invalidRequest("connector");
  }
  if (isBlankText(request.operation)) {
    throw invalidRequest("operation");
  }
  if (isBlankText(request.idempotency_key)) {
    throw invalidRequest("idempotency_key");
  }
  if (!isJsonValue(request.payload)) {
    throw invalidRequest("payload");
  }
}

// invalidRequest builds the invalid_request error for one field.
function invalidRequest(field: string): EffectGateError {
  return new EffectGateError("invalid_request", `effect request field ${field} is missing or not valid`);
}
