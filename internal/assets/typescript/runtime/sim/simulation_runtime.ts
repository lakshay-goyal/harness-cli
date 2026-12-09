// Builds the real runtime objects of one simulation attempt from the S26 and S27 modules (spec S35 §4.7, S27-bound).
// Everything is in simulate mode: the gate writes to the run's ledger, connectors and the LLM answer from fixtures,
// and every clock reading is the virtual clock. No live client is ever built here (R31).
import { readFileSync } from "node:fs";
import { basename, join } from "node:path";

import type { Clock } from "../clock.ts";
import { createFixtureConnectorClient } from "../connector_client.ts";
import type { ConnectorClient, ConnectorFixtureFile } from "../connector_client.ts";
import { EffectGate } from "../effect_gate.ts";
import type { EffectRequest } from "../effect_gate.ts";
import { IdempotencyStore, simulationIdempotencyStorePath } from "../idempotency_store.ts";
import { simulationLedgerPath } from "../ledger.ts";
import { createFixtureLlmClient } from "../llm_client.ts";
import type { LlmClient, LlmResponse } from "../llm_client.ts";
import { buildSimulatedResult } from "./simulated_result.ts";
import type { OutputSchemas, RuntimePaths, SharedSimulationParts, SimulationRuntime } from "./simulation_types.ts";

// simulateMode is the only effect gate mode a simulation uses.
const simulateMode = "simulate";
// llmFixtureFileName holds a JSON array of S26 LlmResponse objects, answered in order.
const llmFixtureFileName = "llm_responses.json";
// connectorFixtureFileName holds one S27 ConnectorFixtureFile; without it every connector call fails closed.
const connectorFixtureFileName = "connector_responses.json";
// emptyConnectorName names the connector of the empty fixture used when no connector fixture file exists.
const emptyConnectorName = "fixtures";

/** Lists the files of a run in <project>/.forge/sim/<run id>/ and the fixtures folder <project>/tests/fixtures. */
export function runtimePaths(projectDirectory: string, runId: string): RuntimePaths {
  const stateDirectory = join(projectDirectory, ".forge");
  const runDirectory = join(stateDirectory, "sim", runId);
  return {
    runDirectory,
    ledgerFile: simulationLedgerPath(stateDirectory, runId),
    idempotencyFile: simulationIdempotencyStorePath(stateDirectory, runId),
    traceFile: join(runDirectory, "trace.jsonl"),
    fixturesDirectory: join(projectDirectory, "tests", "fixtures"),
  };
}

/** Builds a fresh runtime for one attempt: the idempotency store is read back from disk every time. The connector and
 * the LLM client come from the simulation's shared parts (one each per simulation); without them they are new. */
export function createSimulationRuntime(
  paths: RuntimePaths,
  clock: Clock,
  shared: SharedSimulationParts = createSharedSimulationParts(paths.fixturesDirectory, {}),
): SimulationRuntime {
  const now = (): Date => clock.now();
  // A simulated write answers like the writing node's output schema, so a later node can bind its fields.
  const simulateResult = (request: EffectRequest): unknown => buildSimulatedResult(request, shared.outputSchemas, clock.now());
  return {
    effectGate: new EffectGate({ mode: simulateMode, now, ledgerPath: paths.ledgerFile, simulateResult }),
    idempotencyStore: new IdempotencyStore(paths.idempotencyFile, now),
    connectorClient: shared.connectorClient,
    llm: shared.llm,
    traceFile: paths.traceFile,
  };
}

/** Builds what every attempt of one simulation shares: one fixture connector from <fixtures>/connector_responses.json
 * and one fixture LLM client from <fixtures>/llm_responses.json, whose recorded answers advance across fires, and the
 * output schemas of the generated project. */
export function createSharedSimulationParts(fixturesDirectory: string, outputSchemas: OutputSchemas): SharedSimulationParts {
  return {
    connectorClient: loadFixtureConnectorClient(fixturesDirectory),
    llm: loadFixtureLlmClient(fixturesDirectory),
    outputSchemas,
  };
}

/** Builds the S26 fixture LLM client from <fixtures>/llm_responses.json; a missing file means no responses. */
export function loadFixtureLlmClient(fixturesDirectory: string): LlmClient {
  const parsed = readFixtureJson(join(fixturesDirectory, llmFixtureFileName), []);
  if (!Array.isArray(parsed)) {
    throw new Error(`invalid ${llmFixtureFileName}: must be a JSON array of LLM responses`);
  }
  return createFixtureLlmClient(parsed as LlmResponse[]);
}

// loadFixtureConnectorClient builds the S27 fixture connector from <fixtures>/connector_responses.json.
// A missing file gives a connector with no fixtures, so every read fails with ConnectorFixtureError "exhausted".
function loadFixtureConnectorClient(fixturesDirectory: string): ConnectorClient {
  const emptyFixtureFile: ConnectorFixtureFile = { schema_version: 1, connector: emptyConnectorName, calls: [] };
  const parsed = readFixtureJson(join(fixturesDirectory, connectorFixtureFileName), emptyFixtureFile);
  return createFixtureConnectorClient(parsed as ConnectorFixtureFile);
}

// readFixtureJson parses a fixture file, returns the fallback when the file does not exist,
// and throws an error naming the file when it cannot be read or is not JSON.
function readFixtureJson(path: string, fallback: unknown): unknown {
  const fileName = basename(path);
  let text: string;
  try {
    text = readFileSync(path, "utf8");
  } catch (cause) {
    if (isMissingFileError(cause)) {
      return fallback;
    }
    throw new Error(`cannot read ${fileName}`, { cause });
  }
  try {
    return JSON.parse(text);
  } catch (cause) {
    throw new Error(`invalid ${fileName}: not valid JSON`, { cause });
  }
}

// isMissingFileError reports whether an fs error means "no such file".
function isMissingFileError(error: unknown): boolean {
  return typeof error === "object" && error !== null && (error as { code?: unknown }).code === "ENOENT";
}
