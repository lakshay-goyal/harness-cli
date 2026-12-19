// memory_streams.ts is the in-memory stdout the host tests write frames to.
// The host tests feed stdin by calling host.handleLine(line), so no stdin stream is needed.

// WriteDone is the callback a write function calls when the text was written.
export type WriteDone = (error?: Error | null) => void;

// MemoryStdout records every text written to it, like a real stdout pipe that never blocks.
export class MemoryStdout {
  text = "";
  writeCalls = 0;
  // afterWrite, when set, sees each written text at once, like a Forge that reacts the moment it reads a frame.
  afterWrite: ((text: string) => void) | null = null;

  // write has the shape of the FrameWriter's WriteFunction: it reports "written" on the next microtask.
  readonly write = (text: string, done: WriteDone): boolean => {
    this.text += text;
    this.writeCalls += 1;
    if (this.afterWrite !== null) {
      this.afterWrite(text);
    }
    queueMicrotask(() => done(null));
    return true;
  };

  // waitForDrain is never needed because write always returns true; it resumes at once to be safe.
  readonly waitForDrain = (resume: () => void): void => {
    resume();
  };

  // lines returns every non-empty line written so far.
  lines(): string[] {
    const lines: string[] = [];
    for (const line of this.text.split("\n")) {
      if (line !== "") {
        lines.push(line);
      }
    }
    return lines;
  }

  // frames parses every line as JSON. A line that is not JSON makes the test fail loudly.
  frames(): Record<string, unknown>[] {
    const frames: Record<string, unknown>[] = [];
    for (const line of this.lines()) {
      frames.push(JSON.parse(line) as Record<string, unknown>);
    }
    return frames;
  }
}
