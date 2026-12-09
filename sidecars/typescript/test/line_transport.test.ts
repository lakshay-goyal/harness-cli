import { test } from "node:test";
import assert from "node:assert/strict";

import { LineReader, FrameWriter, maxLineBytes } from "../src/line_transport.ts";

// lineTransportRecorder collects what a LineReader reports, in order.
type LineTransportRecord = { kind: "line"; line: string } | { kind: "too_long" } | { kind: "end" };

function newLineTransportRecorder(): { records: LineTransportRecord[]; reader: LineReader; lines: () => string[]; tooLongCount: () => number } {
  const records: LineTransportRecord[] = [];
  const reader = new LineReader({
    onLine: (line: string) => {
      records.push({ kind: "line", line });
    },
    onLineTooLong: () => {
      records.push({ kind: "too_long" });
    },
    onEnd: () => {
      records.push({ kind: "end" });
    },
  });
  const lines = (): string[] => records.filter((record) => record.kind === "line").map((record) => (record as { line: string }).line);
  const tooLongCount = (): number => records.filter((record) => record.kind === "too_long").length;
  return { records, reader, lines, tooLongCount };
}

// lineTransportPushInChunks pushes a buffer in chunks of the given size, like a pipe delivers it.
function lineTransportPushInChunks(reader: LineReader, buffer: Buffer, chunkSize: number): void {
  for (let start = 0; start < buffer.length; start += chunkSize) {
    reader.push(buffer.subarray(start, start + chunkSize));
  }
}

// T02 · R01, R04
test("LineReader splits chunks, strips CR, skips blank lines and caps long lines", async (t) => {
  await t.test("a frame split over 3 chunks is one line", () => {
    const recorder = newLineTransportRecorder();

    recorder.reader.push(Buffer.from('{"jsonrpc":'));
    recorder.reader.push(Buffer.from('"2.0","id":1}'));
    recorder.reader.push(Buffer.from("\n"));

    assert.deepEqual(recorder.lines(), ['{"jsonrpc":"2.0","id":1}']);
  });

  await t.test("E12 CRLF endings lose the CR and blank lines are skipped", () => {
    const recorder = newLineTransportRecorder();

    recorder.reader.push(Buffer.from("first\r\n\n\r\nsecond\n"));

    assert.deepEqual(recorder.lines(), ["first", "second"]);
  });

  await t.test("multi-byte UTF-8 split across chunks stays intact", () => {
    const recorder = newLineTransportRecorder();
    const text = "é € 😀 ü";
    const bytes = Buffer.from(`${text}\n`, "utf8");

    lineTransportPushInChunks(recorder.reader, bytes, 1);

    assert.deepEqual(recorder.lines(), [text]);
  });

  await t.test("E11 a 9 MiB line is reported too long and the next line is served", () => {
    const recorder = newLineTransportRecorder();
    const hello = '{"jsonrpc":"2.0","id":1,"method":"sidecar.hello","params":{}}';
    const longLine = Buffer.alloc(9 * 1024 * 1024, "a");

    lineTransportPushInChunks(recorder.reader, Buffer.concat([longLine, Buffer.from(`\n${hello}\n`)]), 1024 * 1024);

    assert.equal(recorder.tooLongCount(), 1);
    assert.deepEqual(recorder.lines(), [hello]);
  });
});

// T03 · R03
test("FrameWriter waits for drain and keeps order", { timeout: 5000 }, async () => {
  const written: string[] = [];
  let resumeAfterDrain: (() => void) | null = null;
  let writeCount = 0;
  const writer = new FrameWriter(
    (text: string, done: (error?: Error | null) => void): boolean => {
      written.push(text);
      writeCount += 1;
      setImmediate(() => done(null));
      return writeCount !== 1;
    },
    (resume: () => void): void => {
      resumeAfterDrain = resume;
    },
  );
  let flushed = false;

  writer.send({ order: 1 });
  writer.send({ order: 2 });
  writer.send({ order: 3 });
  const flushing = writer.flush().then(() => {
    flushed = true;
  });
  await new Promise((resolve) => setImmediate(resolve));

  assert.deepEqual(written, ['{"order":1}\n'], "frames after a false write wait for drain");
  assert.equal(flushed, false, "flush waits for the queued frames");
  assert.notEqual(resumeAfterDrain, null, "the writer asked to be told about drain");

  (resumeAfterDrain as unknown as () => void)();
  await flushing;

  assert.deepEqual(written, ['{"order":1}\n', '{"order":2}\n', '{"order":3}\n']);
  assert.equal(flushed, true);
});

// T30 · R01, R04 · edge cases EC06, EC07, EC09, EC10 (decisions: a whitespace-only line is blank; a BOM at
// the start of the stream is dropped; invalid UTF-8 becomes U+FFFD; an over-long line cut off by EOF is
// reported too long; a last line without "\n" is still delivered before onEnd)
test("LineReader handles the 8 MiB boundary, resync, EOF without newline, BOM, bad UTF-8 and whitespace lines", async (t) => {
  await t.test("the cap is 8 MiB", () => {
    assert.equal(maxLineBytes, 8 * 1024 * 1024);
  });

  await t.test("a line of exactly 8 MiB is delivered", () => {
    const recorder = newLineTransportRecorder();

    lineTransportPushInChunks(recorder.reader, Buffer.concat([Buffer.alloc(maxLineBytes, "a"), Buffer.from("\n")]), 65536);

    assert.equal(recorder.tooLongCount(), 0);
    assert.equal(recorder.lines().length, 1);
    assert.equal(recorder.lines()[0].length, maxLineBytes);
  });

  await t.test("a line of 8 MiB + 1 byte is too long", () => {
    const recorder = newLineTransportRecorder();

    lineTransportPushInChunks(recorder.reader, Buffer.concat([Buffer.alloc(maxLineBytes + 1, "a"), Buffer.from("\n")]), 65536);

    assert.equal(recorder.tooLongCount(), 1);
    assert.deepEqual(recorder.lines(), []);
  });

  await t.test("the cap counts bytes, not characters", () => {
    const recorder = newLineTransportRecorder();
    const twoByteCharacters = "é".repeat(maxLineBytes / 2 + 1);

    lineTransportPushInChunks(recorder.reader, Buffer.from(`${twoByteCharacters}\nnext\n`, "utf8"), 65536);

    assert.equal(recorder.tooLongCount(), 1);
    assert.deepEqual(recorder.lines(), ["next"]);
  });

  await t.test("the end of a long line and the next line in one chunk do not leak into each other", () => {
    const recorder = newLineTransportRecorder();

    recorder.reader.push(Buffer.alloc(maxLineBytes, "a"));
    recorder.reader.push(Buffer.from("bbbb\nnext\nlast\n"));

    assert.equal(recorder.tooLongCount(), 1);
    assert.deepEqual(recorder.lines(), ["next", "last"]);
  });

  await t.test("a last line without a newline is delivered before the end", () => {
    const recorder = newLineTransportRecorder();

    recorder.reader.push(Buffer.from("first\nlast"));
    recorder.reader.end();

    assert.deepEqual(recorder.records, [{ kind: "line", line: "first" }, { kind: "line", line: "last" }, { kind: "end" }]);
  });

  await t.test("an over-long line cut off by EOF is reported too long, then the end", () => {
    const recorder = newLineTransportRecorder();

    recorder.reader.push(Buffer.alloc(maxLineBytes + 10, "a"));
    recorder.reader.end();

    assert.deepEqual(recorder.records, [{ kind: "too_long" }, { kind: "end" }]);
  });

  await t.test("a byte order mark at the start of the stream is dropped", () => {
    const recorder = newLineTransportRecorder();

    recorder.reader.push(Buffer.from([0xef, 0xbb]));
    recorder.reader.push(Buffer.from([0xbf]));
    recorder.reader.push(Buffer.from('{"a":1}\n'));

    assert.deepEqual(recorder.lines(), ['{"a":1}']);
  });

  await t.test("invalid UTF-8 bytes become U+FFFD instead of throwing", () => {
    const recorder = newLineTransportRecorder();

    recorder.reader.push(Buffer.from([0xff, 0x0a]));

    assert.deepEqual(recorder.lines(), ["�"]);
  });

  await t.test("whitespace-only lines are blank and skipped", () => {
    const recorder = newLineTransportRecorder();

    recorder.reader.push(Buffer.from("   \n\t\n \r\nreal\n"));

    assert.deepEqual(recorder.lines(), ["real"]);
  });
});

// T31 · R03, R09 · edge cases EC19, EC20 (decisions: send throws a TypeError for a frame JSON cannot encode and
// writes nothing, so the caller can answer -32603; after a write error the writer drops later frames, because
// Forge is gone, and flush resolves instead of hanging or rejecting)
test("FrameWriter refuses unencodable frames and survives a broken stdout", { timeout: 5000 }, async (t) => {
  await t.test("BigInt and circular frames throw and write nothing; the next frame is written", async () => {
    const written: string[] = [];
    const writer = new FrameWriter((text: string, done: (error?: Error | null) => void): boolean => {
      written.push(text);
      queueMicrotask(() => done(null));
      return true;
    }, (resume: () => void) => resume());
    const circular: Record<string, unknown> = { name: "loop" };
    circular.self = circular;

    assert.throws(() => writer.send({ big: 10n }), TypeError);
    assert.throws(() => writer.send(circular), TypeError);
    writer.send({ ok: true });
    await writer.flush();

    assert.deepEqual(written, ['{"ok":true}\n']);
  });

  await t.test("a write error makes flush resolve and later frames are dropped", async () => {
    let writeCalls = 0;
    const writer = new FrameWriter((_text: string, done: (error?: Error | null) => void): boolean => {
      writeCalls += 1;
      queueMicrotask(() => done(new Error("write EPIPE")));
      return true;
    }, (resume: () => void) => resume());

    writer.send({ order: 1 });
    await writer.flush();
    writer.send({ order: 2 });
    await writer.flush();

    assert.equal(writeCalls, 1);
  });
});
