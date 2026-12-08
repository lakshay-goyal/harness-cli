"""Line framing for the protocol: LineSplitter cuts stdin bytes into lines, FrameWriter writes frames to stdout."""

import asyncio
import json

# The longest line the protocol allows, without its line ending (S09 section 4.1).
MAX_LINE_BYTES = 8 * 1024 * 1024

LINE_ITEM = "line"
TOO_LONG_ITEM = "too_long"
NEWLINE = b"\n"
CARRIAGE_RETURN = b"\r"

# One item LineSplitter reports: ("line", <bytes>) or ("too_long", b"").
LineItem = tuple[str, bytes]


class LineSplitter:
    """Turns byte chunks into complete lines; reports lines over MAX_LINE_BYTES once each."""

    def __init__(self) -> None:
        self.buffer = bytearray()
        self.skipping_long_line = False

    def push(self, chunk: bytes) -> list[LineItem]:
        """Adds a chunk and returns every line it completed, in order."""
        items: list[LineItem] = []
        # Only the new chunk can hold a newline: the bytes already buffered were searched before.
        search_start = len(self.buffer)
        self.buffer.extend(chunk)
        while True:
            newline_index = self.buffer.find(NEWLINE, search_start)
            if newline_index < 0:
                break
            line = bytes(self.buffer[:newline_index])
            del self.buffer[: newline_index + 1]
            self.add_finished_line(line, items)
            search_start = 0
        self.check_unfinished_line(items)
        return items

    def finish(self) -> list[LineItem]:
        """Returns the last line when stdin ended without a newline after it."""
        items: list[LineItem] = []
        if not self.skipping_long_line:
            self.add_finished_line(bytes(self.buffer), items)
        self.buffer.clear()
        self.skipping_long_line = False
        return items

    def add_finished_line(self, line: bytes, items: list[LineItem]) -> None:
        """Adds one complete line to items, unless it is blank or the tail of a skipped long line."""
        if self.skipping_long_line:
            # The newline ends the long line: the next line is read normally again.
            self.skipping_long_line = False
            return
        if line.endswith(CARRIAGE_RETURN):
            line = line[:-1]
        if len(line) > MAX_LINE_BYTES:
            items.append((TOO_LONG_ITEM, b""))
            return
        if line.strip() == b"":
            return
        items.append((LINE_ITEM, line))

    def check_unfinished_line(self, items: list[LineItem]) -> None:
        """Reports a line that is already too long before its newline came, and drops its bytes."""
        if self.skipping_long_line:
            self.buffer.clear()
            return
        # One extra byte is allowed for a "\r" that the newline will strip.
        if len(self.buffer) <= MAX_LINE_BYTES + 1:
            return
        items.append((TOO_LONG_ITEM, b""))
        self.buffer.clear()
        self.skipping_long_line = True


class FrameWriter:
    """Writes protocol frames to stdout, one compact JSON line each, in the order send() is called."""

    def __init__(self, stream_writer: asyncio.StreamWriter) -> None:
        self.stream_writer = stream_writer

    async def send(self, frame: dict) -> None:
        """Writes one frame and waits while the pipe is full; raises BrokenPipeError when the reader is gone."""
        # write() appends to the transport at once, so frames keep their order even while drain() waits.
        self.stream_writer.write(encode_frame(frame))
        await self.stream_writer.drain()

    async def close(self) -> None:
        """Flushes and closes stdout; a reader that is already gone is not an error here."""
        transport = getattr(self.stream_writer, "transport", None)
        if transport is not None:
            # With a high-water mark of 0, drain() waits until every buffered byte reached the pipe.
            transport.set_write_buffer_limits(high=0)
        try:
            await self.stream_writer.drain()
        except (BrokenPipeError, ConnectionResetError):
            pass
        self.stream_writer.close()


def encode_frame(frame: dict) -> bytes:
    """Encodes a frame as compact UTF-8 JSON plus a newline (R02)."""
    text = json.dumps(frame, separators=(",", ":"), ensure_ascii=False)
    try:
        return text.encode("utf-8") + NEWLINE
    except UnicodeEncodeError:
        # A lone surrogate cannot be UTF-8; ASCII-only JSON writes it as a \ud800 escape instead.
        ascii_text = json.dumps(frame, separators=(",", ":"), ensure_ascii=True)
        return ascii_text.encode("ascii") + NEWLINE
