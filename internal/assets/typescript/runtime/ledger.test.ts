import { after, test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import { chmodSync, existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { syncBuiltinESMExports } from "node:module";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";

import {
  appendJsonLine,
  appendLedger,
  canonicalJson,
  newRunId,
  nodeIdPattern,
  readJsonFile,
  readJsonLines,
  readLedger,
  readNow,
  requireNodeId,
  requireRunId,
  runIdPattern,
  runtimeSchemaVersion,
  RuntimeFileError,
  simulationLedgerPath,
  writeJsonFileAtomically,
} from "./ledger.ts";

const ledgerRunId = "run-20261128T090000-3fa9c1";
const ledgerFixedTime = "2026-12-01T18:00:00.000Z";

// ledgerTemporaryRoot holds every folder these tests create; it is removed after the file runs.
const ledgerTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-runtime-"));
after(() => {
  rmSync(ledgerTemporaryRoot, { recursive: true, force: true });
});

let ledgerFolderCounter = 0;

// ledgerNewFolder returns a fresh empty folder for one test.
function ledgerNewFolder(): string {
  ledgerFolderCounter += 1;
  const folder = join(ledgerTemporaryRoot, `case-${ledgerFolderCounter}`);
  mkdirSync(folder, { recursive: true });
  return folder;
}

// ledgerReplaceFileSystemFunction swaps one node:fs function for a fake and returns the function that puts it back.
// syncBuiltinESMExports makes named imports of node:fs see the swap too.
function ledgerReplaceFileSystemFunction(functionName: string, replacement: (...parts: any[]) => unknown): () => void {
  const fileSystem = fs as unknown as Record<string, unknown>;
  const original = fileSystem[functionName];
  fileSystem[functionName] = replacement;
  syncBuiltinESMExports();
  return () => {
    fileSystem[functionName] = original;
    syncBuiltinESMExports();
  };
}

// ledgerDiskFullError is the error a full disk gives.
function ledgerDiskFullError(): Error {
  return Object.assign(new Error("ENOSPC: no space left on device"), { code: "ENOSPC" });
}

// ledgerIsRuntimeFileError returns an assert.throws matcher for a RuntimeFileError with the given reason.
function ledgerIsRuntimeFileError(reason: string, line?: number): (error: unknown) => boolean {
  return (error: unknown) => {
    assert.ok(error instanceof RuntimeFileError, `expected RuntimeFileError, got ${String(error)}`);
    assert.equal(error.reason, reason);
    if (line !== undefined) {
      assert.equal(error.line, line);
    }
    return true;
  };
}

// ledgerTemporaryFiles lists the *.tmp files left in a folder.
function ledgerTemporaryFiles(folder: string): string[] {
  return readdirSync(folder).filter((name) => name.endsWith(".tmp"));
}

// ledgerExampleEntry is the §4.1 ledger line without its schema_version.
function ledgerExampleEntry() {
  return {
    at: ledgerFixedTime,
    run_id: ledgerRunId,
    node_id: "publish",
    connector: "x",
    operation: "create_post",
    effects: "external_write" as const,
    payload: { text: "Shipping notes for week 49" },
    idempotency_key: "5f0c-e2",
  };
}

// T01 · R01 · E03
test("appendJsonLine writes one fsynced line and creates folders", () => {
  const folder = ledgerNewFolder();
  const filePath = join(folder, "missing", "deeper", "log.jsonl");
  let writeCalls = 0;
  let fsyncCalls = 0;
  const originalWriteSync = fs.writeSync;
  const originalFsyncSync = fs.fsyncSync;
  const restoreWrite = ledgerReplaceFileSystemFunction("writeSync", (...parts: any[]) => {
    writeCalls += 1;
    return (originalWriteSync as (...parts: any[]) => number)(...parts);
  });
  const restoreFsync = ledgerReplaceFileSystemFunction("fsyncSync", (...parts: any[]) => {
    fsyncCalls += 1;
    return (originalFsyncSync as (...parts: any[]) => void)(...parts);
  });

  try {
    appendJsonLine(filePath, { a: 1 });
    appendJsonLine(filePath, { b: "two" });
  } finally {
    restoreFsync();
    restoreWrite();
  }

  assert.equal(readFileSync(filePath, "utf8"), '{"a":1}\n{"b":"two"}\n');
  assert.equal(writeCalls, 2, "each record must be written with a single write");
  assert.ok(fsyncCalls >= 2, "each append must fsync the file before returning");
});

// T02 · R01 · E04
test("appendJsonLine reports a write failure without a partial line", async (t) => {
  await t.test("the parent folder is a file", () => {
    const folder = ledgerNewFolder();
    writeFileSync(join(folder, "blocker"), "I am a file");
    const filePath = join(folder, "blocker", "sim", "ledger.jsonl");

    assert.throws(
      () => appendJsonLine(filePath, { a: 1 }),
      (error: unknown) => {
        ledgerIsRuntimeFileError("write_failed")(error);
        assert.equal((error as RuntimeFileError).path, filePath);
        assert.notEqual((error as Error).cause, undefined, "the cause must be kept");
        return true;
      },
    );

    assert.equal(readFileSync(join(folder, "blocker"), "utf8"), "I am a file");
  });

  await t.test("the folder is not writable", (subtest) => {
    if (typeof process.getuid === "function" && process.getuid() === 0) {
      subtest.skip("root can write to a read-only folder");
      return;
    }
    const folder = ledgerNewFolder();
    const readOnlyFolder = join(folder, "read-only");
    mkdirSync(readOnlyFolder);
    chmodSync(readOnlyFolder, 0o500);
    const filePath = join(readOnlyFolder, "ledger.jsonl");

    try {
      assert.throws(() => appendJsonLine(filePath, { a: 1 }), ledgerIsRuntimeFileError("write_failed"));
    } finally {
      chmodSync(readOnlyFolder, 0o700);
    }

    assert.equal(existsSync(filePath), false);
  });
});

// T03 · R02 · E01, E02, missing file
test("readJsonLines skips a torn last line and rejects a corrupt middle line", async (t) => {
  await t.test("a torn last line is skipped", () => {
    const filePath = join(ledgerNewFolder(), "log.jsonl");
    writeFileSync(filePath, '{"a":1}\n{"b":2}\n{"schema_ver');

    assert.deepEqual(readJsonLines(filePath), [{ a: 1 }, { b: 2 }]);
  });

  await t.test("a missing file has no records", () => {
    assert.deepEqual(readJsonLines(join(ledgerNewFolder(), "absent.jsonl")), []);
  });

  const corruptCases = [
    { name: "a middle line that is not JSON", middleLine: "not json" },
    { name: "a middle line that is an array", middleLine: "[1]" },
  ];
  for (const corruptCase of corruptCases) {
    await t.test(corruptCase.name, () => {
      const filePath = join(ledgerNewFolder(), "log.jsonl");
      writeFileSync(filePath, `{"a":1}\n${corruptCase.middleLine}\n{"b":2}\n`);

      assert.throws(
        () => readJsonLines(filePath),
        (error: unknown) => {
          ledgerIsRuntimeFileError("corrupt_line", 2)(error);
          assert.equal((error as RuntimeFileError).path, filePath);
          assert.ok((error as Error).message.includes(filePath), "the message names the file");
          assert.ok((error as Error).message.includes("line 2"), "the message names the line");
          return true;
        },
      );
    });
  }
});

// T04 · R03 · E05
test("writeJsonFileAtomically replaces the file and leaves no temp file", async (t) => {
  await t.test("a new file is written through a pid-and-random temp file in the same folder", () => {
    const folder = ledgerNewFolder();
    const filePath = join(folder, "run.json");
    writeFileSync(filePath, JSON.stringify({ version: 1 }));
    const renamedFrom: string[] = [];
    const originalRenameSync = fs.renameSync;
    const restoreRename = ledgerReplaceFileSystemFunction("renameSync", (from: string, to: string) => {
      renamedFrom.push(String(from));
      return originalRenameSync(from, to);
    });

    try {
      writeJsonFileAtomically(filePath, { version: 2 });
    } finally {
      restoreRename();
    }

    assert.deepEqual(JSON.parse(readFileSync(filePath, "utf8")), { version: 2 });
    assert.deepEqual(ledgerTemporaryFiles(folder), []);
    assert.equal(renamedFrom.length, 1);
    assert.equal(dirname(renamedFrom[0]), folder);
    const temporaryNamePattern = new RegExp(`^${filePath.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}\\.${process.pid}\\.[0-9a-f]+\\.tmp$`);
    assert.match(renamedFrom[0], temporaryNamePattern);
  });

  await t.test("a failed rename keeps the old file and removes the temp file", () => {
    const folder = ledgerNewFolder();
    const filePath = join(folder, "run.json");
    writeFileSync(filePath, JSON.stringify({ version: 1 }));
    const restoreRename = ledgerReplaceFileSystemFunction("renameSync", () => {
      throw Object.assign(new Error("EXDEV: cross-device link not permitted"), { code: "EXDEV" });
    });

    try {
      assert.throws(() => writeJsonFileAtomically(filePath, { version: 2 }), ledgerIsRuntimeFileError("write_failed"));
    } finally {
      restoreRename();
    }

    assert.deepEqual(JSON.parse(readFileSync(filePath, "utf8")), { version: 1 });
    assert.deepEqual(ledgerTemporaryFiles(folder), []);
  });
});

// T05 · R04 · E06; newRunId uses UTC
test("run and node ids are checked before any path is built", async (t) => {
  const badRunIds = ["../../etc", "run-1", "RUN-20261128T090000-3fa9c1", "run-20261128T090000-3FA9C1", ""];
  for (const badRunId of badRunIds) {
    await t.test(`run id ${JSON.stringify(badRunId)} is refused`, () => {
      const stateFolder = ledgerNewFolder();

      assert.throws(() => requireRunId(badRunId), (error: unknown) => {
        ledgerIsRuntimeFileError("invalid_run_id")(error);
        assert.equal((error as RuntimeFileError).path, "");
        return true;
      });
      assert.throws(() => simulationLedgerPath(stateFolder, badRunId), ledgerIsRuntimeFileError("invalid_run_id"));
      assert.deepEqual(readdirSync(stateFolder), [], "no file or folder may be touched");
    });
  }

  const badNodeIds = ["Publish", "9x", "a/b", "", "_hidden"];
  for (const badNodeId of badNodeIds) {
    await t.test(`node id ${JSON.stringify(badNodeId)} is refused`, () => {
      assert.throws(() => requireNodeId(badNodeId), ledgerIsRuntimeFileError("invalid_node_id"));
    });
  }

  await t.test("good ids pass and the patterns are exported", () => {
    requireRunId(ledgerRunId);
    requireNodeId("publish_2");

    assert.equal(runIdPattern.source, "^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$");
    assert.equal(nodeIdPattern.source, "^[a-z][a-z0-9_]*$");
    assert.equal(runtimeSchemaVersion, 1);
  });

  await t.test("newRunId builds a valid id from the UTC time even when TZ is not UTC", () => {
    const originalTimeZone = process.env.TZ;
    process.env.TZ = "America/Los_Angeles";
    let firstRunId = "";
    let secondRunId = "";
    try {
      firstRunId = newRunId(() => new Date("2026-12-01T01:30:05.000Z"));
      secondRunId = newRunId(() => new Date("2026-12-01T01:30:05.000Z"));
    } finally {
      if (originalTimeZone === undefined) {
        delete process.env.TZ;
      } else {
        process.env.TZ = originalTimeZone;
      }
    }

    assert.match(firstRunId, runIdPattern);
    assert.ok(firstRunId.startsWith("run-20261201T013005-"), `got ${firstRunId}`);
    assert.notEqual(firstRunId, secondRunId, "the 3 random bytes must differ between calls");
  });
});

// T06 · R05 · E07
test("an invalid now value stops the write", () => {
  const folder = ledgerNewFolder();
  const ledgerPath = join(folder, "ledger.jsonl");

  assert.throws(() => readNow(() => new Date("x")), RangeError);
  assert.throws(() => newRunId(() => new Date("x")), RangeError);
  assert.throws(() => appendLedger(ledgerPath, { ...ledgerExampleEntry(), at: new Date("x").toString() }));

  assert.equal(readNow(() => new Date(ledgerFixedTime)).toISOString(), ledgerFixedTime);
  assert.equal(existsSync(ledgerPath), false, "nothing may be written");
});

// T07 · R18
test("appendLedger stores a versioned entry and readLedger returns it", async (t) => {
  await t.test("the §4.1 example round-trips", () => {
    const ledgerPath = simulationLedgerPath(ledgerNewFolder(), ledgerRunId);

    const stored = appendLedger(ledgerPath, ledgerExampleEntry());

    const expected = { schema_version: 1, ...ledgerExampleEntry() };
    assert.deepEqual(stored, expected);
    assert.deepEqual(JSON.parse(readFileSync(ledgerPath, "utf8").trimEnd()), expected);
    assert.deepEqual(readLedger(ledgerPath), [expected]);
  });

  await t.test("an unknown schema_version is refused", () => {
    const ledgerPath = join(ledgerNewFolder(), "ledger.jsonl");
    writeFileSync(ledgerPath, `${JSON.stringify({ ...ledgerExampleEntry(), schema_version: 2 })}\n`);

    assert.throws(() => readLedger(ledgerPath), ledgerIsRuntimeFileError("unsupported_version"));
  });

  await t.test("a missing ledger has no entries", () => {
    assert.deepEqual(readLedger(join(ledgerNewFolder(), "ledger.jsonl")), []);
  });
});

// T08 · R19
test("simulationLedgerPath follows the contracts layout", () => {
  assert.equal(simulationLedgerPath("/state", ledgerRunId), join("/state", "sim", ledgerRunId, "ledger.jsonl"));
  assert.throws(() => simulationLedgerPath("/state", "run-1"), ledgerIsRuntimeFileError("invalid_run_id"));
});

// T51 · R02 · finder EC01: an empty file, a torn-only file and a blank middle line
test("readJsonLines returns no records for an empty or torn-only file and rejects a blank middle line", async (t) => {
  await t.test("an empty file has no records", () => {
    const filePath = join(ledgerNewFolder(), "log.jsonl");
    writeFileSync(filePath, "");

    assert.deepEqual(readJsonLines(filePath), []);
  });

  await t.test("a file holding only a torn line has no records", () => {
    const filePath = join(ledgerNewFolder(), "log.jsonl");
    writeFileSync(filePath, '{"schema_ver');

    assert.deepEqual(readJsonLines(filePath), []);
  });

  await t.test("a blank middle line is a corrupt line", () => {
    const filePath = join(ledgerNewFolder(), "log.jsonl");
    writeFileSync(filePath, '{"a":1}\n\n{"b":2}\n');

    assert.throws(() => readJsonLines(filePath), ledgerIsRuntimeFileError("corrupt_line", 2));
  });
});

// T52 · R01, R02 · finder EC02: a torn tail followed by a new append
test("appendJsonLine after a torn last line drops the torn text so the file stays readable", () => {
  const filePath = join(ledgerNewFolder(), "log.jsonl");
  writeFileSync(filePath, '{"a":1}\n{"schema_ver');

  appendJsonLine(filePath, { b: 2 });

  assert.equal(readFileSync(filePath, "utf8"), '{"a":1}\n{"b":2}\n');
  assert.deepEqual(readJsonLines(filePath), [{ a: 1 }, { b: 2 }]);
});

// T53 · R01 · finder EC03: a short write (disk full) leaves no partial line
test("a short write leaves no partial line", () => {
  const filePath = join(ledgerNewFolder(), "log.jsonl");
  appendJsonLine(filePath, { a: 1 });
  const contentBefore = readFileSync(filePath, "utf8");
  const originalWriteSync = fs.writeSync as (...parts: any[]) => number;
  let writeCalls = 0;
  // The first write puts only half of the bytes on disk; any later write finds the disk full.
  const restoreWrite = ledgerReplaceFileSystemFunction("writeSync", (fileDescriptor: number, data: string | Uint8Array, ...rest: unknown[]) => {
    writeCalls += 1;
    if (writeCalls > 1) {
      throw ledgerDiskFullError();
    }
    let bytes: Buffer;
    if (typeof data === "string") {
      bytes = Buffer.from(data, "utf8");
    } else {
      const whole = Buffer.from(data.buffer, data.byteOffset, data.byteLength);
      const offset = typeof rest[0] === "number" ? rest[0] : 0;
      const length = typeof rest[1] === "number" ? rest[1] : whole.length - offset;
      bytes = whole.subarray(offset, offset + length);
    }
    return originalWriteSync(fileDescriptor, bytes, 0, Math.floor(bytes.length / 2));
  });

  try {
    assert.throws(() => appendJsonLine(filePath, { b: "a longer record so half of it is a torn line" }), ledgerIsRuntimeFileError("write_failed"));
  } finally {
    restoreWrite();
  }

  assert.equal(readFileSync(filePath, "utf8"), contentBefore);
  assert.deepEqual(readJsonLines(filePath), [{ a: 1 }]);
});

// ledgerCloseFailedError is the error a failing network disk gives on close.
function ledgerCloseFailedError(): Error {
  return Object.assign(new Error("EIO: i/o error, close"), { code: "EIO" });
}

// ledgerReplaceCloseWithFailingClose makes closeSync really close the descriptor and then throw EIO.
function ledgerReplaceCloseWithFailingClose(): () => void {
  const originalCloseSync = fs.closeSync as (fileDescriptor: number) => void;
  return ledgerReplaceFileSystemFunction("closeSync", (fileDescriptor: number) => {
    originalCloseSync(fileDescriptor);
    throw ledgerCloseFailedError();
  });
}

// T85 · R01 · review F01: a failing close or cut-back still gives write_failed with the real cause
test("appendJsonLine turns close and cut-back failures into write_failed", async (t) => {
  await t.test("the close fails after a good write", () => {
    const filePath = join(ledgerNewFolder(), "log.jsonl");
    const restoreClose = ledgerReplaceCloseWithFailingClose();

    let caught: unknown;
    try {
      appendJsonLine(filePath, { a: 1 });
    } catch (error) {
      caught = error;
    } finally {
      restoreClose();
    }

    ledgerIsRuntimeFileError("write_failed")(caught);
    assert.equal(((caught as Error).cause as { code?: string }).code, "EIO");
  });

  await t.test("the write fails and then the close fails too", () => {
    const filePath = join(ledgerNewFolder(), "log.jsonl");
    const restoreFsync = ledgerReplaceFileSystemFunction("fsyncSync", () => {
      throw ledgerDiskFullError();
    });
    const restoreClose = ledgerReplaceCloseWithFailingClose();

    let caught: unknown;
    try {
      appendJsonLine(filePath, { a: 1 });
    } catch (error) {
      caught = error;
    } finally {
      restoreClose();
      restoreFsync();
    }

    ledgerIsRuntimeFileError("write_failed")(caught);
    assert.equal(((caught as Error).cause as { code?: string }).code, "ENOSPC", "the write error must not be replaced by the close error");
    assert.equal(readFileSync(filePath, "utf8"), "");
  });

  await t.test("the write fails and then the cut-back fails too", () => {
    const filePath = join(ledgerNewFolder(), "log.jsonl");
    const restoreFsync = ledgerReplaceFileSystemFunction("fsyncSync", () => {
      throw ledgerDiskFullError();
    });
    const restoreTruncate = ledgerReplaceFileSystemFunction("ftruncateSync", () => {
      throw ledgerCloseFailedError();
    });

    let caught: unknown;
    try {
      appendJsonLine(filePath, { a: 1 });
    } catch (error) {
      caught = error;
    } finally {
      restoreTruncate();
      restoreFsync();
    }

    ledgerIsRuntimeFileError("write_failed")(caught);
    assert.equal(((caught as Error).cause as { code?: string }).code, "ENOSPC", "the write error must not be replaced by the cut-back error");
  });
});

// T56 · R02 · finder EC05: CRLF line endings, a 1 MB line and unicode round-trip
test("long lines CRLF lines and unicode records read back", async (t) => {
  await t.test("CRLF line endings are read", () => {
    const filePath = join(ledgerNewFolder(), "log.jsonl");
    writeFileSync(filePath, '{"a":1}\r\n{"b":2}\r\n');

    assert.deepEqual(readJsonLines(filePath), [{ a: 1 }, { b: 2 }]);
  });

  await t.test("a 1 MB record round-trips", () => {
    const filePath = join(ledgerNewFolder(), "log.jsonl");
    const longText = "x".repeat(1024 * 1024);

    appendJsonLine(filePath, { text: longText });

    const records = readJsonLines(filePath) as Array<{ text: string }>;
    assert.equal(records.length, 1);
    assert.equal(records[0].text.length, longText.length);
  });

  await t.test("unicode and emoji round-trip", () => {
    const filePath = join(ledgerNewFolder(), "log.jsonl");
    const record = { "clé 🔑": "Grüße 🚀 — 東京 end" };

    appendJsonLine(filePath, record);

    assert.deepEqual(readJsonLines(filePath), [record]);
  });
});

// T57 · R03 · finder EC06: the atomic write fails before the rename
test("an atomic write that fails before the rename keeps the old file and leaves no temp file", async (t) => {
  const failurePoints = [
    { name: "the temp file write fails", functionNames: ["writeSync", "writeFileSync"] },
    { name: "the temp file fsync fails", functionNames: ["fsyncSync"] },
  ];
  for (const failurePoint of failurePoints) {
    await t.test(failurePoint.name, () => {
      const folder = ledgerNewFolder();
      const filePath = join(folder, "approvals.json");
      writeFileSync(filePath, JSON.stringify({ version: 1 }));
      const restorers: Array<() => void> = [];
      for (const functionName of failurePoint.functionNames) {
        restorers.push(ledgerReplaceFileSystemFunction(functionName, () => {
          throw ledgerDiskFullError();
        }));
      }

      try {
        assert.throws(() => writeJsonFileAtomically(filePath, { version: 2 }), ledgerIsRuntimeFileError("write_failed"));
      } finally {
        for (const restore of restorers) {
          restore();
        }
      }

      assert.deepEqual(JSON.parse(readFileSync(filePath, "utf8")), { version: 1 });
      assert.deepEqual(ledgerTemporaryFiles(folder), []);
    });
  }
});

// T59 · §4.1 readJsonFile · finder EC09: empty, truncated and non-object files
test("readJsonFile refuses empty truncated and non-object files", async (t) => {
  await t.test("a missing file is undefined and an object is returned", () => {
    const folder = ledgerNewFolder();
    writeFileSync(join(folder, "good.json"), '{"a":1}');

    assert.equal(readJsonFile(join(folder, "absent.json")), undefined);
    assert.deepEqual(readJsonFile(join(folder, "good.json")), { a: 1 });
  });

  const badContents = ["", '{"a":', "[]", "null", '"x"', "42"];
  for (const badContent of badContents) {
    await t.test(`content ${JSON.stringify(badContent)} is a corrupt line 1`, () => {
      const filePath = join(ledgerNewFolder(), "file.json");
      writeFileSync(filePath, badContent);

      assert.throws(() => readJsonFile(filePath), ledgerIsRuntimeFileError("corrupt_line", 1));
    });
  }
});

// T80 · R21, §4.1 canonicalJson · finder EC35: odd keys and values follow JSON rules
test("canonicalJson sorts keys at every level and follows JSON rules for odd values", async (t) => {
  await t.test("keys are sorted at every level with no spaces", () => {
    assert.equal(canonicalJson({ b: 1, a: { d: [3, { f: 1, e: 2 }], c: "x y" } }), '{"a":{"c":"x y","d":[3,{"e":2,"f":1}]},"b":1}');
  });

  await t.test("a __proto__ key is kept as data", () => {
    assert.equal(canonicalJson(JSON.parse('{"a":1,"__proto__":{"x":1}}')), '{"__proto__":{"x":1},"a":1}');
  });

  await t.test("odd numbers and undefined follow JSON.stringify", () => {
    assert.equal(canonicalJson({ z: -0, y: Number.NaN, x: Number.POSITIVE_INFINITY, w: undefined, v: [undefined, 1] }), '{"v":[null,1],"x":null,"y":null,"z":0}');
  });

  await t.test("unicode keys sort by code unit", () => {
    assert.equal(canonicalJson({ "é": 1, a: 2 }), '{"a":2,"é":1}');
  });

  const unserializableCases = [
    { name: "undefined", value: undefined as unknown },
    { name: "a BigInt", value: { n: 1n } as unknown },
    { name: "a circular object", value: (() => {
      const circular: Record<string, unknown> = {};
      circular.self = circular;
      return circular;
    })() },
  ];
  for (const unserializableCase of unserializableCases) {
    await t.test(`${unserializableCase.name} is a TypeError`, () => {
      assert.throws(() => canonicalJson(unserializableCase.value), TypeError);
    });
  }
});
