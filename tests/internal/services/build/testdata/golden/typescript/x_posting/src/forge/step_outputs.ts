// step_outputs.ts keeps what every finished step gave in runs/<run-id>/outputs/<node>.json, so a run that was
// stopped goes on from there. run.json holds the SHA-256 of each file; a file that changed is refused.

import { createHash } from "node:crypto";
import { existsSync, readFileSync } from "node:fs";

import { writeTextFileAtomically } from "../runtime/ledger.ts";
import { runOutputPath } from "../runtime/tracing.ts";
import { WorkflowError } from "./workflow_errors.ts";

// SavedOutput is an output as it reads back from disk, and the hash of its file.
export interface SavedOutput {
  output: unknown;
  hash: string;
}

// toJsonText writes an output as JSON. A step that returned nothing gave null.
export function toJsonText(nodeId: string, output: unknown): string {
  try {
    return JSON.stringify(output) ?? "null";
  } catch (cause) {
    throw new WorkflowError("bad_output_shape", nodeId, `node ${nodeId} gave an output that cannot be written as JSON`, cause);
  }
}

// saveStepOutput writes one step's output. The caller then saves the hash in run.json: until that is done the step
// counts as not finished, so a run killed in between runs the step again and never takes the file for an edited one.
export function saveStepOutput(stateDirectory: string, runId: string, nodeId: string, output: unknown): SavedOutput {
  const text = toJsonText(nodeId, output);
  writeTextFileAtomically(runOutputPath(stateDirectory, runId, nodeId), text);
  return { output: JSON.parse(text), hash: sha256Hex(Buffer.from(text, "utf8")) };
}

// loadStepOutputs reads the output of every step that finished before. A missing file is left out, so its step runs
// again; a file that is not the one the run wrote throws output_file_edited.
export function loadStepOutputs(stateDirectory: string, runId: string, outputHashes: Record<string, string>): Map<string, SavedOutput> {
  const savedOutputs = new Map<string, SavedOutput>();
  for (const [nodeId, hash] of Object.entries(outputHashes)) {
    const path = runOutputPath(stateDirectory, runId, nodeId);
    if (!existsSync(path)) {
      continue;
    }
    const bytes = readFileSync(path);
    if (sha256Hex(bytes) !== hash) {
      throw new WorkflowError("output_file_edited", nodeId, `runs/${runId}/outputs/${nodeId}.json was changed after the run wrote it; delete the file to run the step again, or start a new run`);
    }
    savedOutputs.set(nodeId, { output: JSON.parse(bytes.toString("utf8")), hash });
  }
  return savedOutputs;
}

// sha256Hex returns the SHA-256 of bytes as 64 lowercase hex characters.
function sha256Hex(bytes: Buffer): string {
  return createHash("sha256").update(bytes).digest("hex");
}
