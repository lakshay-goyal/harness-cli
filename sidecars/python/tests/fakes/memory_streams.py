"""In-memory stand-ins for the host's stdout: a StreamWriter target and a FrameWriter target."""

import asyncio
import json


class MemoryStreamWriter:
    """Stands in for asyncio.StreamWriter: keeps every written byte and counts drain() calls."""

    def __init__(self) -> None:
        self.written = bytearray()
        self.drain_count = 0
        self.closed = False

    def write(self, data: bytes) -> None:
        """Appends data, or fails like a closed pipe after close()."""
        if self.closed:
            raise BrokenPipeError("memory stream is closed")
        self.written.extend(data)

    async def drain(self) -> None:
        """Counts the call; memory never needs to wait."""
        self.drain_count += 1

    def close(self) -> None:
        """Marks the stream closed."""
        self.closed = True

    def is_closing(self) -> bool:
        """Reports whether close() was called."""
        return self.closed

    async def wait_closed(self) -> None:
        """Nothing to wait for in memory."""
        return None

    def lines(self) -> list[bytes]:
        """Returns every complete line written so far, without its newline."""
        text = bytes(self.written)
        if not text:
            return []
        return text.split(b"\n")[:-1]


class MemoryFrameWriter:
    """Stands in for FrameWriter in host tests: keeps every frame the host sends, in order."""

    def __init__(self) -> None:
        self.frames: list[dict] = []
        self.failure: BaseException | None = None
        self.closed = False

    def break_pipe(self, failure: BaseException) -> None:
        """Makes every later send() raise failure, like a reader that went away."""
        self.failure = failure

    async def send(self, frame: dict) -> None:
        """Records a copy of frame after checking it is one JSON line."""
        if self.failure is not None:
            raise self.failure
        encoded = json.dumps(frame, separators=(",", ":"), ensure_ascii=False)
        if "\n" in encoded:
            raise AssertionError("a frame must be one line: " + encoded)
        self.frames.append(json.loads(encoded))

    async def close(self) -> None:
        """Marks the writer closed."""
        self.closed = True

    def responses_for(self, request_id: object) -> list[dict]:
        """Returns every response frame (result or error) with this id."""
        found = []
        for frame in self.frames:
            if "method" in frame:
                continue
            if frame.get("id") == request_id and type(frame.get("id")) is type(request_id):
                found.append(frame)
        return found

    def requests_for(self, method: str) -> list[dict]:
        """Returns every request frame the host sent to Forge for this method."""
        return [frame for frame in self.frames if frame.get("method") == method and "id" in frame]

    def events_of_type(self, event_type: str) -> list[dict]:
        """Returns the event objects of every agent.event notification of this type."""
        found = []
        for frame in self.frames:
            if frame.get("method") != "agent.event" or "id" in frame:
                continue
            if frame["params"]["event"]["type"] == event_type:
                found.append(frame["params"]["event"])
        return found

    async def wait_for_response(self, request_id: object, timeout_seconds: float = 2.0) -> dict:
        """Waits until a response with this id was sent and returns it."""
        await wait_until(lambda: len(self.responses_for(request_id)) > 0, timeout_seconds, self.describe)
        return self.responses_for(request_id)[0]

    async def wait_for_request(self, method: str, count: int = 1, timeout_seconds: float = 2.0) -> dict:
        """Waits until the host sent count requests of this method and returns the last of them."""
        await wait_until(lambda: len(self.requests_for(method)) >= count, timeout_seconds, self.describe)
        return self.requests_for(method)[count - 1]

    async def wait_for_frame_count(self, count: int, timeout_seconds: float = 2.0) -> list[dict]:
        """Waits until at least count frames were sent and returns all frames."""
        await wait_until(lambda: len(self.frames) >= count, timeout_seconds, self.describe)
        return self.frames

    def describe(self) -> str:
        """Lists the frames sent so far, for failure messages."""
        return "frames sent so far:\n" + "\n".join(json.dumps(frame) for frame in self.frames)


async def wait_until(condition, timeout_seconds: float = 2.0, describe=None) -> None:
    """Polls condition() on the running loop and fails the test when it stays false too long."""
    loop = asyncio.get_running_loop()
    deadline = loop.time() + timeout_seconds
    while not condition():
        if loop.time() > deadline:
            details = describe() if describe is not None else ""
            raise AssertionError(f"condition not met within {timeout_seconds}s. {details}")
        await asyncio.sleep(0.001)
