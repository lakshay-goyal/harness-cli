"""The wire shapes of the messages this host reads and writes (S09 section 4.2), as TypedDicts."""

from typing import NotRequired, TypedDict


class HelloParams(TypedDict):
    """Params of sidecar.hello."""

    forge_version: str
    protocol_version: int


class HelloResult(TypedDict):
    """Result of sidecar.hello."""

    protocol_version: int
    language: str
    sdk_version: str
    capabilities: list[str]
    unavailable: NotRequired[dict]


class AgentRunParams(TypedDict):
    """Params of agent.run; the five required fields first."""

    run_id: str
    phase: str
    profile_name: str
    prompt: str
    model: str
    system_prompt: NotRequired[str]
    allowed_tools: NotRequired[list[str]]
    write_allowlist: NotRequired[list[str]]
    max_turns: NotRequired[int]
    token_budget: NotRequired[int]
    output_schema_json: NotRequired[dict | None]
    resume_session_id: NotRequired[str]
    working_directory: NotRequired[str]
    thinking_level: NotRequired[str]
    thinking_token_limit: NotRequired[int]


class SessionModelUsage(TypedDict):
    """What one model used in the whole session so far."""

    model: str
    input_tokens: int
    output_tokens: int
    thinking_tokens: int
    thinking_tokens_known: bool
    cache_read_tokens: int
    cache_write_tokens: int
    web_search_requests: NotRequired[int]


class ReportedCost(TypedDict):
    """The cost the provider named in its answers during this run, and the tokens of those answers."""

    model: str
    input_tokens: int
    output_tokens: int
    cache_read_tokens: int
    cache_write_tokens: int
    cost_usd: float


class HelperCall(TypedDict):
    """One call the SDK made on its own, such as reading a web page. Forge asks OpenRouter what it cost."""

    generation_id: str
    model: str


class RunUsage(TypedDict):
    """Tokens and cost of one run.

    session_models is left out when the SDK reports no per-model totals, reported_cost when the provider names no cost,
    over_budget_tokens when the run stayed within its token budget.
    """

    model: str
    input_tokens: int
    output_tokens: int
    cache_read_tokens: int
    cache_write_tokens: int
    cost_usd: float
    session_models: NotRequired[list[SessionModelUsage]]
    reported_cost: NotRequired[ReportedCost]
    helper_calls: NotRequired[list[HelperCall]]
    has_unreadable_helper_calls: NotRequired[bool]
    over_budget_tokens: NotRequired[int]


class AgentRunResult(TypedDict):
    """Result of agent.run (also the data of its -32002/-32003/-32004 errors)."""

    session_id: str
    final_text: str
    structured_output_json: NotRequired[object]
    usage: RunUsage
    stop_reason: str
    num_turns: NotRequired[int]
    # "answer_format" when the model used up the SDK's tries for an answer in the asked JSON form; left out otherwise.
    error_reason: NotRequired[str]


class ForgeEvent(TypedDict):
    """One agent.event the host streams while a run is going."""

    at: str
    run_id: str
    type: str
    data: dict
    schema_version: int


class ToolCallRequestParams(TypedDict):
    """Params of gate.decide_tool_call, the request the host sends before every tool call."""

    run_id: str
    phase: str
    profile_name: str
    tool_name: str
    input_json: object
