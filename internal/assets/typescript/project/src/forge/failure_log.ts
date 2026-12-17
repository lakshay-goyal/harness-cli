// failure_log.ts is the built-in "log:" target: one line per failed run in logs/failures.log of the state folder.
// It also takes the secrets out of an error message, before the message is logged, sent or saved.

import fs from "node:fs";
import { dirname, join } from "node:path";

import { readSavedOpenRouterApiKey } from "../runtime/openrouter.ts";
import type { RunFailure } from "../runtime/tracing.ts";

// hiddenText stands in a message where a secret was.
const hiddenText = "[hidden]";

// minSecretLength keeps a short value such as "1" from hiding half of a message.
const minSecretLength = 4;

// secretNamePattern matches the names of environment variables that hold a secret. A connector gets the whole
// environment of the process, so its secrets may be there without the workflow naming them.
const secretNamePattern = /TOKEN|SECRET|PASSWORD|PASSWD|CREDENTIAL|API_?KEY|PRIVATE_?KEY/i;

// failureLogPath returns <stateDirectory>/logs/failures.log.
export function failureLogPath(stateDirectory: string): string {
  return join(stateDirectory, "logs", "failures.log");
}

// appendFailureLine adds one line for a failed run. It is one write at the end of the file, so two runs that fail
// at the same moment give two whole lines.
export function appendFailureLine(path: string, at: Date, runId: string, failure: RunFailure): void {
  const line = `${at.toISOString()} ${runId} ${failure.failed_node} ${failure.error_code ?? "-"} ${toOneLine(failure.message)}\n`;
  fs.mkdirSync(dirname(path), { recursive: true });
  const fileDescriptor = fs.openSync(path, "a");
  try {
    fs.writeSync(fileDescriptor, line);
    fs.fsyncSync(fileDescriptor);
  } finally {
    fs.closeSync(fileDescriptor);
  }
}

// toOneLine puts a message with line breaks on one line.
function toOneLine(message: string): string {
  return message.split(/\s+/).join(" ").trim();
}

// secretValuesOf returns the secrets the product really uses: the variables the workflow names, every variable whose
// name says it is a secret, and the saved OpenRouter key.
export function secretValuesOf(secretNames: string[], environment: Record<string, string | undefined>, stateDirectory: string): string[] {
  const values: string[] = [];
  for (const [name, value] of Object.entries(environment)) {
    if (value !== undefined && (secretNames.includes(name) || secretNamePattern.test(name))) {
      values.push(value);
    }
  }
  try {
    values.push(readSavedOpenRouterApiKey(stateDirectory));
  } catch {
    // Nobody logged in, so there is no key that could leak.
  }
  return values;
}

// hideSecrets replaces every secret in a text. The longest goes first, so a secret inside another one leaves no rest.
export function hideSecrets(text: string, secretValues: string[]): string {
  const trimmedValues = secretValues.map((value) => value.trim()).filter((value) => value.length >= minSecretLength);
  const longestFirst = trimmedValues.sort((first, second) => second.length - first.length);
  let safeText = text;
  for (const value of longestFirst) {
    safeText = safeText.replaceAll(value, hiddenText);
  }
  return safeText;
}
