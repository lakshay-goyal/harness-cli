import { test } from "node:test";
import assert from "node:assert/strict";

import { createLogger } from "../src/logger.ts";

// loggerLevelsPrinted logs one line at each level and returns which levels came out.
function loggerLevelsPrinted(levelName: string | undefined): string[] {
  const lines: string[] = [];
  const logger = createLogger(levelName, (line: string) => {
    lines.push(line);
  });
  logger.debug("debug message");
  logger.info("info message");
  logger.warn("warn message");
  logger.error("error message");
  const printed: string[] = [];
  for (const line of lines) {
    printed.push(line.split(" ")[0]);
  }
  return printed;
}

// T05 · R26 (E45)
test("createLogger honours the level and never prints fields it was not given", async (t) => {
  const testCases = [
    { name: "debug", levelName: "debug", expected: ["level=debug", "level=info", "level=warn", "level=error"] },
    { name: "info", levelName: "info", expected: ["level=info", "level=warn", "level=error"] },
    { name: "warn", levelName: "warn", expected: ["level=warn", "level=error"] },
    { name: "error", levelName: "error", expected: ["level=error"] },
    { name: "unset defaults to warn", levelName: undefined, expected: ["level=warn", "level=error"] },
    { name: "E45 verbose falls back to warn", levelName: "verbose", expected: ["level=warn", "level=error"] },
  ];

  for (const testCase of testCases) {
    await t.test(testCase.name, () => {
      const printed = loggerLevelsPrinted(testCase.levelName);

      assert.deepEqual(printed, testCase.expected);
    });
  }

  await t.test("a line has the message and only the given fields", () => {
    const lines: string[] = [];
    const logger = createLogger("debug", (line: string) => {
      lines.push(line);
    });

    logger.warn("request done");
    logger.warn("request done", { method: "agent.run", id: 2, run_id: "run-1" });

    assert.deepEqual(lines, ['level=warn msg="request done"', 'level=warn msg="request done" method=agent.run id=2 run_id=run-1']);
  });
});

// T51 · R26 · edge case EC54 (decision: exact level names only, like parseLogLevel in internal/logger/logger.go:26;
// "DEBUG", " debug " and "" fall back to warn)
test("createLogger treats level names with other case or spaces as unknown", async (t) => {
  for (const levelName of ["DEBUG", " debug ", "Info", ""]) {
    await t.test(JSON.stringify(levelName), () => {
      const printed = loggerLevelsPrinted(levelName);

      assert.deepEqual(printed, ["level=warn", "level=error"]);
    });
  }
});
