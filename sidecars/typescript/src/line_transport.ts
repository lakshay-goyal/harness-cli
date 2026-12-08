// line_transport.ts moves lines in and frames out.
// LineReader cuts the stdin byte stream into UTF-8 lines (at most 8 MiB each).
// FrameWriter writes one JSON frame per line to stdout, waiting for "drain" when the pipe is full.

// maxLineBytes is the longest line the host reads, without its "\n" (sidecars/protocol/README.md §1).
export const maxLineBytes = 8 * 1024 * 1024;

const newlineByte = 0x0a;
const byteOrderMark = "\uFEFF";

// LineHandlers are told about every line, every over-long line and the end of the stream.
export type LineHandlers = { onLine(line: string): void; onLineTooLong(): void; onEnd(): void };

// LineReader splits chunks into lines. A line over maxLineBytes is reported once and skipped up to the next "\n".
export class LineReader {
  private handlers: LineHandlers;
  private pieces: Buffer[] = [];
  private lineBytes = 0;
  private isFirstLine = true;

  constructor(handlers: LineHandlers) {
    this.handlers = handlers;
  }

  // push adds one chunk of stdin bytes; every complete line in it is handed on at once.
  push(chunk: Buffer): void {
    let start = 0;
    while (start < chunk.length) {
      const newlineIndex = chunk.indexOf(newlineByte, start);
      if (newlineIndex === -1) {
        this.addPiece(chunk.subarray(start));
        return;
      }
      this.addPiece(chunk.subarray(start, newlineIndex));
      this.finishLine();
      start = newlineIndex + 1;
    }
  }

  // end hands on a last line that had no "\n", then reports the end of the stream.
  end(): void {
    if (this.lineBytes > 0) {
      this.finishLine();
    }
    this.handlers.onEnd();
  }

  // addPiece keeps the bytes of the current line, or only counts them once the line is too long.
  private addPiece(piece: Buffer): void {
    if (piece.length === 0) {
      return;
    }
    this.lineBytes += piece.length;
    if (this.lineBytes > maxLineBytes) {
      this.pieces = [];
      return;
    }
    this.pieces.push(Buffer.from(piece));
  }

  // finishLine decodes the current line and hands it on; blank lines are skipped.
  private finishLine(): void {
    const tooLong = this.lineBytes > maxLineBytes;
    const bytes = Buffer.concat(this.pieces);
    this.pieces = [];
    this.lineBytes = 0;
    if (tooLong) {
      this.isFirstLine = false;
      this.handlers.onLineTooLong();
      return;
    }
    const line = this.decodeLine(bytes);
    if (line.trim() === "") {
      return;
    }
    this.handlers.onLine(line);
  }

  // decodeLine reads UTF-8 (bad bytes become U+FFFD), drops a byte order mark at the start of the stream
  // and strips one trailing "\r".
  private decodeLine(bytes: Buffer): string {
    let line = bytes.toString("utf8");
    if (this.isFirstLine && line.startsWith(byteOrderMark)) {
      line = line.slice(byteOrderMark.length);
    }
    this.isFirstLine = false;
    if (line.endsWith("\r")) {
      line = line.slice(0, -1);
    }
    return line;
  }
}

// WriteFunction writes text and calls done when it was written; false means "wait for drain".
export type WriteFunction = (text: string, done: (error?: Error | null) => void) => boolean;

// FrameWriter writes frames in order. While the pipe is full it queues them; it never drops one,
// unless the pipe broke (Forge is gone), in which case later frames are dropped and flush still resolves.
export class FrameWriter {
  private write: WriteFunction;
  private waitForDrain: (resume: () => void) => void;
  private queue: string[] = [];
  private waitingForDrain = false;
  private writesInFlight = 0;
  private broken = false;
  private flushWaiters: (() => void)[] = [];

  constructor(write: WriteFunction, waitForDrain: (resume: () => void) => void) {
    this.write = write;
    this.waitForDrain = waitForDrain;
  }

  // send writes one frame as compact JSON plus "\n". It throws a TypeError for a frame JSON cannot encode,
  // and then writes nothing.
  send(frame: object): void {
    const text = encodeFrame(frame);
    if (this.broken) {
      return;
    }
    this.queue.push(text);
    this.writeQueuedFrames();
  }

  // flush resolves once every queued frame was written (or the pipe broke).
  flush(): Promise<void> {
    if (this.isIdle()) {
      return Promise.resolve();
    }
    return new Promise((resolve) => {
      this.flushWaiters.push(resolve);
    });
  }

  private writeQueuedFrames(): void {
    while (!this.waitingForDrain && !this.broken && this.queue.length > 0) {
      const text = this.queue.shift() as string;
      this.writesInFlight += 1;
      const accepted = this.writeOneFrame(text);
      if (!accepted) {
        this.waitingForDrain = true;
        this.waitForDrain(() => this.resumeAfterDrain());
      }
    }
  }

  // writeOneFrame calls the write function; a write that throws counts as a broken pipe.
  private writeOneFrame(text: string): boolean {
    try {
      return this.write(text, (error?: Error | null) => this.frameWritten(error));
    } catch (error) {
      this.frameWritten(error as Error);
      return true;
    }
  }

  private resumeAfterDrain(): void {
    this.waitingForDrain = false;
    this.writeQueuedFrames();
    this.resolveFlushWaitersWhenIdle();
  }

  private frameWritten(error?: Error | null): void {
    this.writesInFlight -= 1;
    if (error) {
      this.broken = true;
      this.queue = [];
    }
    this.resolveFlushWaitersWhenIdle();
  }

  private isIdle(): boolean {
    return this.queue.length === 0 && this.writesInFlight === 0;
  }

  private resolveFlushWaitersWhenIdle(): void {
    if (!this.isIdle()) {
      return;
    }
    const waiters = this.flushWaiters;
    this.flushWaiters = [];
    for (const resolve of waiters) {
      resolve();
    }
  }
}

// encodeFrame turns a frame into one line. U+2028 and U+2029 are escaped, so readers that treat them as line
// breaks still see one frame per line (both can only appear inside JSON strings, where the escape is valid).
function encodeFrame(frame: object): string {
  const json = JSON.stringify(frame);
  if (typeof json !== "string") {
    throw new TypeError("frame is not a JSON value");
  }
  return `${json.replaceAll("\u2028", "\\u2028").replaceAll("\u2029", "\\u2029")}\n`;
}
