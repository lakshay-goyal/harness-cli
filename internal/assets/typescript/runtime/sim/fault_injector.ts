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
  unsafeWriteKey?: string; // the idempotency key, when the call is a write with replay "unsafe"
}

/** The hooks the faulting wrappers call around every call of one fire attempt. */
export interface FaultInjector {
  beforeCall(site: CallSite): void; // counts the call; throws SimulatedKillError when killed, or the injected ConnectorError / TimeoutError
  afterCall(site: CallSite): void; // throws SimulatedKillError when a kill rule matches this call
  requireAlive(): void; // throws SimulatedKillError when killed
  isKilled(): boolean;
}

/** An error the injector threw in place of a call, with the fault behind it. */
export interface InjectedError {
  error: Error;
  kind: FaultRule["kind"];
  site: CallSite;
}

/** What one fire attempt's injector needs. */
export interface InjectorSettings {
  plan: FaultPlan;
  seed: number;
  fire: number;
  attempt: number;
  clock: VirtualClock;
  record: (event: TranscriptEventInput) => void;
  onErrorInjected?: (injectedError: InjectedError) => void; // told about every injected 429 and timeout
  onKilled?: (killError: SimulatedKillError, site: CallSite) => void; // told when a kill lands, and on which call
}

const millisecondsInSecond = 1000;
const tooManyRequestsStatus = 429;

/** Makes the injector of one fire attempt; its call numbers start at 1. */
export function createFaultInjector(settings: InjectorSettings): FaultInjector {
  return new SeededFaultInjector(settings);
}

/**
 * Returns the rule that hits this call, or undefined. Exact rules (fire + call, attempt 1 only) are checked first, so a
 * planned kill is never masked by a probability draw on the same call (S53 integration fix); then probability rules,
 * each drawn with its own plan index. Within each group the first matching rule in plan order wins.
 */
export function drawFault(plan: FaultPlan, seed: number, fire: number, attempt: number, call: number, site: CallSite): FaultRule | undefined {
  const exactRule = findExactRule(plan, fire, attempt, call, site);
  if (exactRule !== undefined) {
    return exactRule;
  }
  return drawProbabilityRule(plan, seed, fire, attempt, call, site);
}

// findExactRule returns the first fire + call rule aimed at this call of the fire's first attempt.
function findExactRule(plan: FaultPlan, fire: number, attempt: number, call: number, site: CallSite): FaultRule | undefined {
  if (attempt !== 1) {
    return undefined;
  }
  for (const rule of plan.faults) {
    if (rule.fire === fire && ruleMatchesCall(rule, fire, site) && exactRuleHitsCall(rule, call, site)) {
      return rule;
    }
  }
  return undefined;
}

// exactRuleHitsCall reports whether this is the rule's call. A kill that skips unsafe writes takes the first call from
// its number on that is not one; the kill ends the attempt, so it lands only once.
function exactRuleHitsCall(rule: FaultRule, call: number, site: CallSite): boolean {
  if (rule.skipUnsafeWrites === true && rule.call !== undefined) {
    return call >= rule.call && site.unsafeWriteKey === undefined;
  }
  return rule.call === call;
}

// drawProbabilityRule draws every matching probability rule in plan order and returns the first whose draw is below it.
function drawProbabilityRule(plan: FaultPlan, seed: number, fire: number, attempt: number, call: number, site: CallSite): FaultRule | undefined {
  for (let ruleIndex = 0; ruleIndex < plan.faults.length; ruleIndex += 1) {
    const rule = plan.faults[ruleIndex];
    if (rule.probability === undefined || !ruleMatchesCall(rule, fire, site)) {
      continue;
    }
    const draw = createSeededRandom(seedFromText(`${seed}:${fire}:${attempt}:${call}:${ruleIndex}`))();
    if (draw < rule.probability) {
      return rule;
    }
  }
  return undefined;
}

// ruleMatchesCall reports whether the rule may hit this fire and every filter it names equals the call's value.
function ruleMatchesCall(rule: FaultRule, fire: number, site: CallSite): boolean {
  if (rule.fromFire !== undefined && fire < rule.fromFire) {
    return false;
  }
  if (rule.connector !== undefined && rule.connector !== site.connector) {
    return false;
  }
  return rule.operation === undefined || rule.operation === site.operation;
}

// CallInFlight is a call that passed beforeCall and has not reached afterCall yet.
interface CallInFlight {
  call: number;
  site: CallSite;
  // killWhenDone is set when a kill rule picked this call: the kill lands when this very call finishes.
  killWhenDone: boolean;
}

// SeededFaultInjector counts the calls of one attempt and injects the faults drawFault picks.
class SeededFaultInjector implements FaultInjector {
  private readonly settings: InjectorSettings;
  private callCount: number;
  // callsInFlight keeps each started call with its own number, so a kill stays bound to its call even when a
  // workflow runs calls side by side (Promise.all). A call whose inner method failed never reaches afterCall and stays here.
  private readonly callsInFlight: CallInFlight[];
  private killError: SimulatedKillError | undefined;

  constructor(settings: InjectorSettings) {
    this.settings = settings;
    this.callCount = 0;
    this.callsInFlight = [];
    this.killError = undefined;
  }

  // beforeCall counts the call and throws an injected 429 or timeout before the call reaches anything.
  beforeCall(site: CallSite): void {
    this.requireAlive();
    this.callCount = this.callCount + 1;
    const settings = this.settings;
    const rule = drawFault(settings.plan, settings.seed, settings.fire, settings.attempt, this.callCount, site);
    if (rule === undefined || rule.kind === "kill") {
      this.callsInFlight.push({ call: this.callCount, site, killWhenDone: rule !== undefined });
      return;
    }
    if (rule.kind === "429") {
      this.recordFault(rule, site, this.callCount);
      this.throwInjectedError(rule, site, new ConnectorError({ connector: site.connector, operation: site.operation, status: tooManyRequestsStatus, retryAfterSeconds: rule.retryAfterSeconds }));
    }
    this.injectTimeout(rule, site);
  }

  // afterCall lands a kill picked for the call that just finished: the call's effect stays, the attempt is over.
  // A call that finishes after the attempt was killed throws the kill too, so its result never reaches the workflow.
  afterCall(site: CallSite): void {
    this.requireAlive();
    const finishedCall = this.takeCallInFlight(site);
    if (finishedCall === undefined || !finishedCall.killWhenDone) {
      return;
    }
    this.recordFault({ kind: "kill" }, site, finishedCall.call);
    this.killError = new SimulatedKillError(this.settings.fire, this.settings.attempt, finishedCall.call);
    this.settings.onKilled?.(this.killError, site);
    throw this.killError;
  }

  // takeCallInFlight removes and returns the newest started call at this site. Newest first, so a call that failed
  // earlier (and never reached afterCall) is never mistaken for the call that is finishing now.
  private takeCallInFlight(site: CallSite): CallInFlight | undefined {
    for (let index = this.callsInFlight.length - 1; index >= 0; index -= 1) {
      const callInFlight = this.callsInFlight[index];
      if (callInFlight.site.connector === site.connector && callInFlight.site.operation === site.operation) {
        this.callsInFlight.splice(index, 1);
        return callInFlight;
      }
    }
    return undefined;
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
    this.recordFault(rule, site, this.callCount);
    this.settings.clock.advanceBy(timeoutMilliseconds);
    this.throwInjectedError(rule, site, new TimeoutError({ connector: site.connector, operation: site.operation, timeoutMilliseconds }));
  }

  // throwInjectedError tells the driver which error is the fault's, then throws it in place of the call's result.
  private throwInjectedError(rule: FaultRule, site: CallSite, error: Error): never {
    this.settings.onErrorInjected?.({ error, kind: rule.kind, site });
    throw error;
  }

  // recordFault appends a fault_injected event; retry_after_seconds is only there when the rule has it.
  private recordFault(rule: FaultRule, site: CallSite, call: number): void {
    const settings = this.settings;
    const data: Record<string, unknown> = {
      fire: settings.fire,
      attempt: settings.attempt,
      call,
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
