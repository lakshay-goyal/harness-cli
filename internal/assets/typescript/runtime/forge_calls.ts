// forge_calls.ts marks the network calls Forge's own runtime makes: a reading block that reads a website, and the model
// call of an edge test. The offline guard (forge/offline_guard.ts) lets these through and refuses step code.
import { AsyncLocalStorage } from "node:async_hooks";

const forgeCalls = new AsyncLocalStorage<boolean>();

/** Runs a network call of Forge's own runtime. */
export function runForgeCall<T>(call: () => Promise<T>): Promise<T> {
  return forgeCalls.run(true, call);
}

/** Says whether the code that runs now belongs to a call of Forge's own runtime. */
export function isForgeCall(): boolean {
  return forgeCalls.getStore() === true;
}
