// offline_guard.ts keeps step code away from the network while Forge tests or simulates it. Writes made through Forge's
// connectors are stubbed in those runs, but a step that calls a service itself would really send, once per virtual run.
// The guard stops such a mistake and says what to use instead. It is not a wall against an attacker: code that wants to
// can get around it, and it does not cover files or other programs.
//
// It must be on before any step code loads, so it starts on import: main.ts imports it first, and `node --import` loads
// it for a step test. Every other run, such as a live run or a proof run, loads it too but stays without it.
import net from "node:net";

import { isForgeCall } from "../runtime/forge_calls.ts";

const refusal = "a step may not open a network connection itself in a test or a simulation: read with context.connectors.get(name).call(operation, input), and send with a connector step, which goes through performWrite";

const isStepTest = process.argv[1]?.endsWith(".test.ts") === true;
const isSimulation = process.argv[2] === "--simulate";
const isEdgeTest = process.env.FORGE_EDGE_TEST === "1"; // edge_harness.ts sets it for the steps it runs

if (isStepTest || isSimulation || isEdgeTest) {
  refuseStepConnections();
}

// refuseStepConnections replaces the one function every connection of http, https, fetch and most packages goes through.
// fetch can also reuse a connection that a Forge read opened, so it is replaced as well.
function refuseStepConnections(): void {
  const realConnect = net.Socket.prototype.connect;
  net.Socket.prototype.connect = function (this: net.Socket, ...connectArguments: unknown[]) {
    refuseStepCode();
    return Reflect.apply(realConnect, this, connectArguments);
  } as typeof realConnect;
  const realFetch = globalThis.fetch;
  globalThis.fetch = async (...fetchArguments: Parameters<typeof realFetch>) => {
    refuseStepCode();
    return realFetch(...fetchArguments);
  };
}

function refuseStepCode(): void {
  if (!isForgeCall()) {
    throw new Error(refusal);
  }
}
