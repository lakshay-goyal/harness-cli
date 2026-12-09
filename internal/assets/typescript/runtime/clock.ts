// Clocks: the real one and a virtual one that never waits.

/** A source of time and a way to wait. */
export interface Clock {
  now(): Date;
  sleep(milliseconds: number): Promise<void>;
}

const maxTimerMilliseconds = 2147483647;
const badMillisecondsMessage = "milliseconds must be a finite whole number that is not negative";

/** Throws a RangeError unless the value is a finite whole number that is not negative. */
export function requireSleepMilliseconds(milliseconds: number): void {
  if (!Number.isInteger(milliseconds) || milliseconds < 0) {
    throw new RangeError(badMillisecondsMessage);
  }
}

/** The real clock: the current time, and waits that use a timer. */
export class SystemClock implements Clock {
  now(): Date {
    return new Date();
  }

  sleep(milliseconds: number): Promise<void> {
    try {
      requireSleepMilliseconds(milliseconds);
    } catch (error) {
      return Promise.reject(error);
    }
    return sleepInChunks(milliseconds);
  }
}

// setTimeout treats delays above 2^31-1 ms as 1 ms, so long waits are made of several timers.
async function sleepInChunks(milliseconds: number): Promise<void> {
  let remaining = milliseconds;
  while (remaining > maxTimerMilliseconds) {
    await waitOnTimer(maxTimerMilliseconds);
    remaining = remaining - maxTimerMilliseconds;
  }
  await waitOnTimer(remaining);
}

function waitOnTimer(milliseconds: number): Promise<void> {
  return new Promise((resolve) => {
    setTimeout(resolve, milliseconds);
  });
}

/** A fake clock for tests and simulations. Sleeping moves its time forward at once. */
export class VirtualClock implements Clock {
  private currentMilliseconds: number;

  constructor(start: Date) {
    if (Number.isNaN(start.getTime())) {
      throw new RangeError("start must be a valid date");
    }
    this.currentMilliseconds = start.getTime();
  }

  now(): Date {
    return new Date(this.currentMilliseconds);
  }

  sleep(milliseconds: number): Promise<void> {
    try {
      this.advanceBy(milliseconds);
    } catch (error) {
      return Promise.reject(error);
    }
    return Promise.resolve();
  }

  /** Moves virtual time forward by whole milliseconds; RangeError on bad input. */
  advanceBy(milliseconds: number): void {
    requireSleepMilliseconds(milliseconds);
    const target = this.currentMilliseconds + milliseconds;
    if (Number.isNaN(new Date(target).getTime())) {
      throw new RangeError("time would leave the valid Date range");
    }
    this.currentMilliseconds = target;
  }

  /** Sets virtual time to an instant not earlier than now(); RangeError otherwise. */
  advanceTo(instant: Date): void {
    if (Number.isNaN(instant.getTime())) {
      throw new RangeError("instant must be a valid date");
    }
    if (instant.getTime() < this.currentMilliseconds) {
      throw new RangeError("time cannot go backwards");
    }
    this.currentMilliseconds = instant.getTime();
  }
}
