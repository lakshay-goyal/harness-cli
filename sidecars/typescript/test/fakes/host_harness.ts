// host_harness.ts builds a real SidecarHost over in-memory stdout, the fixed clock and a capturing logger,
// so the host tests read like conversations: send a line, then read the frames the host wrote.

import { SidecarHost } from "../../src/sidecar_host.ts";
import { FrameWriter } from "../../src/line_transport.ts";
import { createLogger } from "../../src/logger.ts";
import type { AgentSdkLoad } from "../../src/sdk_loader.ts";
import type { PolicyPlaces } from "../../src/telemetry_settings.ts";
import { MemoryStdout } from "./memory_streams.ts";
import { fixedClock } from "./fake_clock.ts";

// hostWaitLimitMilliseconds bounds every wait, so a missing frame fails the test instead of hanging it.
const hostWaitLimitMilliseconds = 2000;

// A home and policy folders that do not exist, so the settings of this computer never change a host test.
// Node runs every test file in its own process, so the changed environment stays in that file.
process.env.HOME = "/no-such-folder/home";
delete process.env.CLAUDE_CONFIG_DIR;
const noPolicy: PolicyPlaces = { managedFolder: "/no-such-folder/managed", devicePolicyFolder: "/no-such-folder/device" };

// HostHarnessOptions are the knobs a host test may set.
export type HostHarnessOptions = {
  sdkLoad: AgentSdkLoad;
  gateTimeoutMilliseconds?: number;
  shutdownWaitMilliseconds?: number;
  logLevel?: string;
};

// HostHarness owns one host and everything it wrote.
export class HostHarness {
  stdout = new MemoryStdout();
  logLines: string[] = [];
  exitCodes: number[] = [];
  stopReadingCalls = 0;
  host: SidecarHost;
  readCursor = 0;

  constructor(options: HostHarnessOptions) {
    const writer = new FrameWriter(this.stdout.write, this.stdout.waitForDrain);
    const logger = createLogger(options.logLevel ?? "debug", (line: string) => {
      this.logLines.push(line);
    });
    this.host = new SidecarHost({
      sdkLoad: options.sdkLoad,
      clock: fixedClock(),
      logger,
      writer,
      setExitCode: (code: number) => {
        this.exitCodes.push(code);
      },
      stopReading: () => {
        this.stopReadingCalls += 1;
      },
      gateTimeoutMilliseconds: options.gateTimeoutMilliseconds,
      shutdownWaitMilliseconds: options.shutdownWaitMilliseconds,
      policyPlaces: noPolicy,
    });
  }

  // send writes one message to the host as a stdin line.
  send(message: object): void {
    this.host.handleLine(JSON.stringify(message));
  }

  // sendRaw writes a literal stdin line.
  sendRaw(line: string): void {
    this.host.handleLine(line);
  }

  // request sends a request with the given id, method and params.
  request(id: number, method: string, params: object): void {
    this.send({ jsonrpc: "2.0", id, method, params });
  }

  // frames returns every frame the host wrote so far.
  frames(): Record<string, unknown>[] {
    return this.stdout.frames();
  }

  // nextFrame waits for the next frame this harness has not read yet.
  async nextFrame(): Promise<Record<string, unknown>> {
    await this.waitUntil(() => this.frames().length > this.readCursor, "the next frame");
    const frame = this.frames()[this.readCursor];
    this.readCursor += 1;
    return frame;
  }

  // answerTo waits for the response with this id, wherever it is.
  async answerTo(id: number | string | null): Promise<Record<string, unknown>> {
    await this.waitUntil(() => this.findAnswer(id) !== undefined, `the answer to id ${String(id)}`);
    return this.findAnswer(id) as Record<string, unknown>;
  }

  findAnswer(id: number | string | null): Record<string, unknown> | undefined {
    for (const frame of this.frames()) {
      if (frame.method === undefined && "id" in frame && frame.id === id) {
        return frame;
      }
    }
    return undefined;
  }

  // gateRequests returns every gate.decide_tool_call request the host sent to Forge.
  gateRequests(): Record<string, unknown>[] {
    return this.frames().filter((frame) => frame.method === "gate.decide_tool_call");
  }

  // events returns the agent.event payloads, optionally only those of one run.
  events(runId?: string): Record<string, unknown>[] {
    const events: Record<string, unknown>[] = [];
    for (const frame of this.frames()) {
      if (frame.method !== "agent.event") {
        continue;
      }
      const params = frame.params as Record<string, unknown>;
      if (runId === undefined || params.run_id === runId) {
        events.push(params.event as Record<string, unknown>);
      }
    }
    return events;
  }

  // hello sends sidecar.hello with id 1 and returns its answer.
  async hello(): Promise<Record<string, unknown>> {
    this.request(1, "sidecar.hello", { forge_version: "dev", protocol_version: 1 });
    return this.answerTo(1);
  }

  // waitUntil polls the condition every few milliseconds and fails after hostWaitLimitMilliseconds.
  async waitUntil(condition: () => boolean, description: string): Promise<void> {
    const deadline = Date.now() + hostWaitLimitMilliseconds;
    while (!condition()) {
      if (Date.now() > deadline) {
        throw new Error(`timed out waiting for ${description}; stdout so far:\n${this.stdout.text}`);
      }
      await pause(2);
    }
  }

  // settle lets pending promises and short timers run, to prove that nothing more is written.
  async settle(): Promise<void> {
    await pause(30);
  }
}

// pause resolves after the given number of milliseconds.
export function pause(milliseconds: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, milliseconds));
}

// agentRunParams returns valid agent.run params with only the five required fields, plus any overrides.
export function agentRunParams(runId: string, overrides: Record<string, unknown> = {}): Record<string, unknown> {
  return { run_id: runId, phase: "build", profile_name: "builder", prompt: "Write src/nodes/draft_post/body.ts", model: "claude-opus-5-5", ...overrides };
}

// gateAnswer builds Forge's response to a gate request.
export function gateAnswer(id: unknown, allow: boolean, rule: string, reason: string): object {
  return { jsonrpc: "2.0", id, result: { allow, capture: false, rule, reason } };
}
