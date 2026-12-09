// Decides, call by call, which fault a fire attempt gets, and injects it (spec S35 §4.4, R08, R16–R20).
// Every decision is a pure function of seed, fire, attempt, call number and rule index, so a rerun injects the same faults.
import type { VirtualClock } from "../clock.ts";
import { ConnectorError, TimeoutError } from "../errors.ts";
import { createSeededRandom, seedFromText } from "../retry.ts";
import { defaultTimeoutSeconds } from "./fault_plan.ts";
import { SimulatedKillError } from "./simulation_errors.ts";
import type { FaultPlan, FaultRule, TranscriptEventInput } from "./simulation_types.ts";

/** The connector and operation of one call. */
export interface CallSite {
  connector: string;
  operation: string;
}

/** The hooks the faulting wrappers call around every call of one fire attempt. */
export interface FaultInjector {
  beforeCall(site: CallSite): void; // counts the call; throws SimulatedKillError when killed, or the injected ConnectorError / TimeoutError
  afterCall(site: CallSite): void; // throws SimulatedKillError when a kill rule matches this call
  requireAlive(): void; // throws SimulatedKillError when killed
  isKilled(): boolean;
}

/** What one fire attempt's injector needs. */
export interface InjectorSettings {
  plan: FaultPlan;
  seed: number;
  fire: number;
  attempt: number;
  clock: VirtualClock;
  record: (event: TranscriptEventInput) => void;
}

const millisecondsInSecond = 1000;
const tooManyRequestsStatus = 429;

/** Makes the injector of one fire attempt; its call numbers start at 1. */
export function createFaultInjector(settings: InjectorSettings): FaultInjector {
  return new SeededFaultInjector(settings);
}

/** Returns the first rule of the plan that hits this call, or undefined. Exact rules only hit on attempt 1. */
export function drawFault(plan: FaultPlan, seed: number, fire: number, attempt: number, call: number, site: CallSite): FaultRule | undefined {
  for (let ruleIndex = 0; ruleIndex < plan.faults.length; ruleIndex += 1) {
    const rule = plan.faults[ruleIndex];
    if (!ruleMatchesSite(rule, site)) {
      continue;
    }
    if (rule.probability !== undefined) {
      const draw = createSeededRandom(seedFromText(`${seed}:${fire}:${attempt}:${call}:${ruleIndex}`))();
      if (draw < rule.probability) {
        return rule;
      }
      continue;
    }
    if (attempt === 1 && rule.fire === fire && rule.call === call) {
      return rule;
    }
  }
  return undefined;
}

// ruleMatchesSite reports whether every filter the rule names equals the call's value.
function ruleMatchesSite(rule: FaultRule, site: CallSite): boolean {
  if (rule.connector !== undefined && rule.connector !== site.connector) {
    return false;
  }
  return rule.operation === undefined || rule.operation === site.operation;
}

// SeededFaultInjector counts the calls of one attempt and injects the faults drawFault picks.
class SeededFaultInjector implements FaultInjector {
  private readonly settings: InjectorSettings;
  private callCount: number;
  // pendingKillCall is the call a kill rule picked; the kill lands when that call finishes.
  private pendingKillCall: number | undefined;
  private killError: SimulatedKillError | undefined;

  constructor(settings: InjectorSettings) {
    this.settings = settings;
    this.callCount = 0;
    this.pendingKillCall = undefined;
    this.killError = undefined;
  }

  // beforeCall counts the call and throws an injected 429 or timeout before the call reaches anything.
  beforeCall(site: CallSite): void {
    this.requireAlive();
    this.callCount = this.callCount + 1;
    // A kill picked for an earlier call that failed never lands.
    this.pendingKillCall = undefined;
    const settings = this.settings;
    const rule = drawFault(settings.plan, settings.seed, settings.fire, settings.attempt, this.callCount, site);
    if (rule === undefined) {
      return;
    }
    if (rule.kind === "kill") {
      this.pendingKillCall = this.callCount;
      return;
    }
    if (rule.kind === "429") {
      this.recordFault(rule, site);
      throw new ConnectorError({ connector: site.connector, operation: site.operation, status: tooManyRequestsStatus, retryAfterSeconds: rule.retryAfterSeconds });
    }
    this.injectTimeout(rule, site);
  }

  // afterCall lands a kill picked for the call that just finished: the call's effect stays, the attempt is over.
  afterCall(site: CallSite): void {
    if (this.pendingKillCall === undefined || this.pendingKillCall !== this.callCount) {
      return;
    }
    this.pendingKillCall = undefined;
    this.recordFault({ kind: "kill" }, site);
    this.killError = new SimulatedKillError(this.settings.fire, this.settings.attempt, this.callCount);
    throw this.killError;
  }

  requireAlive(): void {
    if (this.killError !== undefined) {
      throw this.killError;
    }
  }

  isKilled(): boolean {
    return this.killError !== undefined;
  }

  // injectTimeout lets the virtual clock run for the timeout, then throws TimeoutError.
  private injectTimeout(rule: FaultRule, site: CallSite): void {
    const timeoutMilliseconds = (rule.timeoutSeconds ?? defaultTimeoutSeconds) * millisecondsInSecond;
    this.recordFault(rule, site);
    this.settings.clock.advanceBy(timeoutMilliseconds);
    throw new TimeoutError({ connector: site.connector, operation: site.operation, timeoutMilliseconds });
  }

  // recordFault appends a fault_injected event; retry_after_seconds is only there when the rule has it.
  private recordFault(rule: FaultRule, site: CallSite): void {
    const settings = this.settings;
    const data: Record<string, unknown> = {
      fire: settings.fire,
      attempt: settings.attempt,
      call: this.callCount,
      kind: rule.kind,
      connector: site.connector,
      operation: site.operation,
    };
    if (rule.retryAfterSeconds !== undefined) {
      data.retry_after_seconds = rule.retryAfterSeconds;
    }
    settings.record({ type: "fault_injected", data });
  }
}
