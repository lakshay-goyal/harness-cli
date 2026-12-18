"""Starts the host: guards stdout, loads the SDK, then serves stdin lines until shutdown, end of input or a signal.

Exit codes (spec section 4.2): 0 after shutdown, end of input, a signal or a lost stdout; 1 when start-up fails.
"""

import asyncio
import functools
import logging
import os
import signal
import sys
from datetime import datetime, timezone

from forge_sidecar.host_services import HostServices
from forge_sidecar.line_transport import TOO_LONG_ITEM, FrameWriter, LineSplitter
from forge_sidecar.logger import create_logger
from forge_sidecar.sdk_loader import AgentSdk, AgentSdkLoad, load_agent_sdk
from forge_sidecar.sidecar_host import SidecarHost
from forge_sidecar.stdio_guard import install_stdio_guard

EXIT_CODE_START_UP_FAILED = 1
STDIN_CHUNK_BYTES = 65536
LOG_LEVEL_VARIABLE = "FORGE_LOG_LEVEL"
STOP_SIGNALS = (signal.SIGTERM, signal.SIGINT)


def main() -> int:
    """Runs the host and returns its exit code."""
    # 1. Keep stdout for protocol frames only, then set up logging on stderr.
    try:
        private_stdout = install_stdio_guard()
        logger = create_logger(os.environ.get(LOG_LEVEL_VARIABLE), sys.stderr)
    except Exception as error:
        report_start_up_failure(error)
        return EXIT_CODE_START_UP_FAILED
    # 2. Load the Claude Agent SDK once; without it the host still serves, with no agent capabilities.
    sdk_load = load_agent_sdk()
    if sdk_load.agent_sdk is None:
        logger.warning("claude_agent_sdk is not available, agent capabilities are off: %s", sdk_load.reason)
    # 3. Serve Forge until it is done with us.
    try:
        return asyncio.run(serve(private_stdout, sdk_load, logger))
    except Exception as error:
        logger.error("the host stopped on an unexpected %s", type(error).__name__)
        return EXIT_CODE_START_UP_FAILED


def report_start_up_failure(error: Exception) -> None:
    """Writes the failure's type straight to fd 2; stderr itself may be what failed."""
    message = f"forge-sidecar: start-up failed: {type(error).__name__}\n"
    try:
        os.write(2, message.encode("utf-8"))
    except OSError:
        return


async def serve(private_stdout: int, sdk_load: AgentSdkLoad, logger: logging.Logger) -> int:
    """Connects stdin and stdout to the event loop, reads lines into the host, then stops the host."""
    loop = asyncio.get_running_loop()
    # 1. Connect the protocol pipes and build the host.
    writer = await open_frame_writer(loop, private_stdout)
    stdin_reader, stdin_transport = await open_stdin_reader(loop)
    services_factory = functools.partial(build_host_services, sdk_load.agent_sdk, logger)
    host = SidecarHost(services_factory, sdk_load, writer, logger)
    # 2. Read stdin until shutdown, end of input, a signal or a lost stdout. A later signal has nothing more to stop.
    stop_reading_on_signals(loop, host)
    try:
        await read_until_stopped(stdin_reader, host, logger)
    finally:
        ignore_stop_signals()
    # 3. Abort what still runs, flush stdout and return the exit code.
    exit_code = await host.handle_end()
    await writer.close()
    stdin_transport.close()
    return exit_code


def stop_reading_on_signals(loop: asyncio.AbstractEventLoop, host: SidecarHost) -> None:
    """Makes SIGTERM and SIGINT stop the reading of stdin.

    This is not loop.add_signal_handler: a closing loop puts the system's handlers back, and a signal between that moment
    and the end of the process would kill it with another exit code than 0.
    """

    def stop_reading() -> None:
        if host.on_stop is not None:
            host.on_stop()

    for stop_signal in STOP_SIGNALS:
        signal.signal(stop_signal, lambda _number, _frame: loop.call_soon_threadsafe(stop_reading))


def ignore_stop_signals() -> None:
    """Ignores SIGTERM and SIGINT until the process is gone, because it is ending already."""
    for stop_signal in STOP_SIGNALS:
        signal.signal(stop_signal, signal.SIG_IGN)


async def read_until_stopped(stdin_reader: asyncio.StreamReader, host: SidecarHost, logger: logging.Logger) -> None:
    """Reads stdin into the host; host.on_stop (a signal or a lost stdout) stops the reading even while it waits (R23)."""
    reading = asyncio.create_task(read_lines_into_host(stdin_reader, host))
    host.on_stop = reading.cancel
    try:
        await reading
    except asyncio.CancelledError:
        logger.info("stopping on a signal or a lost stdout")


async def open_frame_writer(loop: asyncio.AbstractEventLoop, private_stdout: int) -> FrameWriter:
    """Wraps the private stdout descriptor in an asyncio StreamWriter that supports drain() (D13).

    stdout must be a pipe, socket or terminal (how Forge starts the host); a regular file raises ValueError.
    """
    stdout_file = os.fdopen(private_stdout, "wb", buffering=0)
    try:
        transport, protocol = await loop.connect_write_pipe(asyncio.streams.FlowControlMixin, stdout_file)
    except ValueError:
        stdout_file.close()
        raise
    stream_writer = asyncio.StreamWriter(transport, protocol, None, loop)
    return FrameWriter(stream_writer)


async def open_stdin_reader(loop: asyncio.AbstractEventLoop) -> tuple[asyncio.StreamReader, asyncio.BaseTransport]:
    """Connects stdin to an asyncio StreamReader (D13)."""
    stdin_reader = asyncio.StreamReader()
    stdin_transport, _ = await loop.connect_read_pipe(
        functools.partial(asyncio.StreamReaderProtocol, stdin_reader), sys.stdin
    )
    return stdin_reader, stdin_transport


def build_host_services(agent_sdk: AgentSdk | None, logger: logging.Logger, host: SidecarHost) -> HostServices:
    """Builds the services every capability handler gets, talking to Forge through host."""
    return HostServices(
        agent_sdk=agent_sdk,
        clock=utc_now,
        logger=logger,
        ask_forge=host.ask_forge,
        send_notification=host.send_notification,
        running_runs={},
        reject_run_requests=host.reject_pending_answers_for_run,
    )


def utc_now() -> datetime:
    """The current time in UTC (the production clock)."""
    return datetime.now(timezone.utc)


async def read_lines_into_host(stdin_reader: asyncio.StreamReader, host: SidecarHost) -> None:
    """Reads stdin in chunks and hands each complete line to the host, until the host stops or stdin ends."""
    splitter = LineSplitter()
    while not host.wants_to_stop():
        chunk = await stdin_reader.read(STDIN_CHUNK_BYTES)
        if chunk == b"":
            await hand_lines_to_host(splitter.finish(), host)
            return
        await hand_lines_to_host(splitter.push(chunk), host)


async def hand_lines_to_host(items: list, host: SidecarHost) -> None:
    """Gives each line (or line-too-long report) to the host, in order, while it still reads."""
    for kind, line in items:
        if host.wants_to_stop():
            return
        if kind == TOO_LONG_ITEM:
            await host.handle_line_too_long()
        else:
            await host.handle_line(line)
