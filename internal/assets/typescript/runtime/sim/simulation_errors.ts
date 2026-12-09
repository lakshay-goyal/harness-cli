// Typed errors of the simulation driver (spec S35 §4.1).
// Only erasable TypeScript syntax is used (no enum, no parameter properties) so Node can strip the types.

/** Why the driver refused its input or stopped. */
export type SimulationErrorReason =
  | "invalid_arguments"
  | "invalid_window"
  | "invalid_start"
  | "invalid_fault_plan"
  | "invalid_workflow"
  | "no_fire_times"
  | "too_many_fires"
  | "run_exists"
  | "output_failed";

// refusedInputExitCode is the exit code of every refusal of the input; abortedExitCode is the exit code of a run that stopped.
const refusedInputExitCode = 2;
const abortedExitCode = 1;

// maxQuotedValueCharacters is how many characters of a user value a message repeats.
const maxQuotedValueCharacters = 80;

/** Quotes a user value as JSON and cuts it to 80 characters plus "…", never splitting a surrogate pair. */
export function quoteUserValue(value: string): string {
  const characters = Array.from(value);
  if (characters.length <= maxQuotedValueCharacters) {
    return JSON.stringify(value);
  }
  return JSON.stringify(characters.slice(0, maxQuotedValueCharacters).join("")) + "…";
}

/** Returns the message of a failure, with its cause's message when it has one (S27 wraps fs errors in its own). */
export function messageOfFailure(failure: unknown): string {
  if (!(failure instanceof Error)) {
    return String(failure);
  }
  if (failure.cause instanceof Error) {
    return `${failure.message} (${failure.cause.message})`;
  }
  return failure.message;
}

/** The driver refused its input (exit code 2) or could not write its output (exit code 1). */
export class SimulationError extends Error {
  readonly name: string;
  readonly code: string;
  readonly reason: SimulationErrorReason;
  readonly exitCode: number;

  constructor(reason: SimulationErrorReason, message: string, cause?: unknown) {
    super(message, cause === undefined ? undefined : { cause });
    this.name = "SimulationError";
    this.code = "simulation_error";
    this.reason = reason;
    this.exitCode = reason === "output_failed" ? abortedExitCode : refusedInputExitCode;
  }
}

/** A simulated process kill: the attempt is over, and every later call of it fails. */
export class SimulatedKillError extends Error {
  readonly name: string;
  readonly code: string;
  readonly fire: number;
  readonly attempt: number;
  readonly call: number;

  constructor(fire: number, attempt: number, call: number) {
    super(`simulated process kill at fire ${fire}, attempt ${attempt}, call ${call}`);
    this.name = "SimulatedKillError";
    this.code = "simulated_kill";
    this.fire = fire;
    this.attempt = attempt;
    this.call = call;
  }
}
