// Writes transcript.jsonl, the ordered story of a simulation (spec S35 §4.5).
// Each event is one JSON line, appended and fsynced with S27's appendJsonLine, so the file rules match the ledger's.
import { appendJsonLine } from "../ledger.ts";
import { SimulationError, messageOfFailure } from "./simulation_errors.ts";
import type { TranscriptEvent, TranscriptEventInput } from "./simulation_types.ts";

export type { TranscriptEvent, TranscriptEventInput, TranscriptEventType } from "./simulation_types.ts";

const transcriptSchemaVersion = 1;

/** Appends numbered events to one transcript file. */
export interface TranscriptWriter {
  append(event: TranscriptEventInput): void;
  count(): number;
}

/** Makes a writer whose events are stamped with now() (the virtual clock); a failed write is SimulationError output_failed. */
export function createTranscriptWriter(path: string, now: () => Date): TranscriptWriter {
  let writtenEvents = 0;
  return {
    append(event: TranscriptEventInput): void {
      const line: TranscriptEvent = {
        schema_version: transcriptSchemaVersion,
        seq: writtenEvents + 1,
        at: now().toISOString(),
        type: event.type,
        data: event.data,
      };
      try {
        appendJsonLine(path, line);
      } catch (cause) {
        throw new SimulationError("output_failed", `cannot write transcript.jsonl: ${messageOfFailure(cause)}`, cause);
      }
      writtenEvents = writtenEvents + 1;
    },
    count(): number {
      return writtenEvents;
    },
  };
}
