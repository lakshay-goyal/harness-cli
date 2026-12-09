"""Tests for LineSplitter and FrameWriter (R01, R03, R04, D13, D14)."""

import asyncio
import json
import os

from fakes.memory_streams import MemoryStreamWriter
from forge_sidecar.line_transport import MAX_LINE_BYTES, FrameWriter, LineSplitter

CHUNK_BYTES = 65536


def push_in_chunks(splitter: LineSplitter, data: bytes) -> list:
    """Pushes data the way main.py reads stdin: in 64 KiB chunks."""
    items = []
    for start in range(0, len(data), CHUNK_BYTES):
        items.extend(splitter.push(data[start : start + CHUNK_BYTES]))
    return items


# T03
def test_line_splitter_splits_chunks_strips_cr_and_skips_long_lines():
    splitter = LineSplitter()
    nine_mebibytes = b"x" * (9 * 1024 * 1024)

    items = []
    items += splitter.push(b'{"jsonrpc":"2.0",')
    items += splitter.push(b'"id":1,"method":')
    items += splitter.push(b'"sidecar.hello"}\r\n\n\r\n{"text":"caf\xc3')
    items += splitter.push(b'\xa9"}\n')
    items += push_in_chunks(splitter, nine_mebibytes)
    items += splitter.push(b'\n{"after":"long line"}\n')
    items += splitter.push(b'{"last":"no newline"}')
    items += splitter.finish()

    assert MAX_LINE_BYTES == 8 * 1024 * 1024
    assert items == [
        ("line", b'{"jsonrpc":"2.0","id":1,"method":"sidecar.hello"}'),
        ("line", '{"text":"café"}'.encode("utf-8")),
        ("too_long", b""),
        ("line", b'{"after":"long line"}'),
        ("line", b'{"last":"no newline"}'),
    ]


# T34
def test_line_splitter_limit_is_exact_reported_once_and_dropped_at_eof():
    exactly_the_limit = b"a" * MAX_LINE_BYTES
    one_byte_over = b"a" * (MAX_LINE_BYTES + 1)

    at_limit_items = push_in_chunks(LineSplitter(), exactly_the_limit + b"\n")
    over_splitter = LineSplitter()
    over_items = push_in_chunks(over_splitter, one_byte_over)
    over_items += over_splitter.push(b"more bytes of the same long line")
    over_items += over_splitter.push(b"\r\n\r\n\nnext\n")
    eof_splitter = LineSplitter()
    eof_items = push_in_chunks(eof_splitter, one_byte_over) + eof_splitter.finish()
    carriage_return_splitter = LineSplitter()
    carriage_return_items = carriage_return_splitter.push(b"\r\n\r\n\r") + carriage_return_splitter.finish()

    assert at_limit_items == [("line", exactly_the_limit)]
    assert over_items == [("too_long", b""), ("line", b"next")]
    assert eof_items == [("too_long", b"")]
    assert carriage_return_items == []


async def line_transport_open_pipe_pair() -> tuple[FrameWriter, asyncio.StreamReader, asyncio.BaseTransport]:
    """Connects a FrameWriter and a StreamReader to the two ends of a real os.pipe()."""
    loop = asyncio.get_running_loop()
    read_descriptor, write_descriptor = os.pipe()
    write_file = os.fdopen(write_descriptor, "wb", buffering=0)
    read_file = os.fdopen(read_descriptor, "rb", buffering=0)
    transport, protocol = await loop.connect_write_pipe(asyncio.streams.FlowControlMixin, write_file)
    stream_writer = asyncio.StreamWriter(transport, protocol, None, loop)
    stream_reader = asyncio.StreamReader(limit=1024 * 1024)
    read_transport, _ = await loop.connect_read_pipe(lambda: asyncio.StreamReaderProtocol(stream_reader), read_file)
    return FrameWriter(stream_writer), stream_reader, read_transport


async def line_transport_send_through_memory(frames: list[dict]) -> tuple[int, bool]:
    """Sends frames through a FrameWriter on a MemoryStreamWriter, closes it and returns its drain count and closed flag."""
    memory_writer = MemoryStreamWriter()
    memory_frame_writer = FrameWriter(memory_writer)
    for frame in frames:
        await memory_frame_writer.send(frame)
    await memory_frame_writer.close()
    return memory_writer.drain_count, memory_writer.closed


# T04
def test_frame_writer_writes_compact_frames_in_order_and_drains():
    frames = [
        {
            "jsonrpc": "2.0",
            "method": "agent.event",
            "params": {"index": index, "text": "emoji \U0001f600 line separator\nnewline " + "x" * 300},
        }
        for index in range(1000)
    ]

    async def scenario() -> tuple[list[bytes], int, bool]:
        frame_writer, stream_reader, read_transport = await line_transport_open_pipe_pair()

        async def write_all() -> None:
            for frame in frames:
                await frame_writer.send(frame)

        async def read_all() -> list[bytes]:
            return [await stream_reader.readline() for _ in frames]

        _, lines = await asyncio.gather(write_all(), read_all())
        await frame_writer.close()
        read_transport.close()
        drain_count, memory_closed = await line_transport_send_through_memory(frames[:3])
        return lines, drain_count, memory_closed

    lines, drain_count, memory_closed = asyncio.run(scenario())

    for index, line in enumerate(lines):
        expected = json.dumps(frames[index], separators=(",", ":"), ensure_ascii=False).encode("utf-8") + b"\n"
        assert line == expected
        assert line.count(b"\n") == 1
    assert drain_count >= 1
    assert memory_closed is True


# T35
def test_frame_writer_survives_lone_surrogates():
    frame = {"jsonrpc": "2.0", "method": "agent.event", "params": {"text": "a\ud800b"}}

    async def scenario() -> bytes:
        memory_writer = MemoryStreamWriter()
        await FrameWriter(memory_writer).send(frame)
        await FrameWriter(memory_writer).send({"jsonrpc": "2.0", "method": "after", "params": {}})
        return bytes(memory_writer.written)

    written = asyncio.run(scenario())

    lines = written.split(b"\n")
    assert len(lines) == 3 and lines[2] == b""
    assert json.loads(lines[0].decode("utf-8")) == frame
    assert json.loads(lines[1].decode("utf-8"))["method"] == "after"
