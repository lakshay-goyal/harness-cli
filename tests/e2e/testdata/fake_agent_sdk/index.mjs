// A stand-in for @anthropic-ai/claude-agent-sdk in the e2e tests. It calls no model. Every run is one answer of the main
// loop that names its cost, plus one page read. The page read is only in the telemetry, as with the real SDK.

const model = "claude-haiku-5-5";
const mainLoopTokens = 100;
const pageReadTokens = 200;

// The structured answer of each step of forge intake, found by a text in its prompt.
const answers = [
  ["Classify this automation request.", { decision: "allow", category: "none", regulated_domain: "none", reasons: ["A personal weather summary."] }],
  ["Task: propose_questions.", { prefills: [], questions: [] }],
  ["Task: list_criteria_quotes.", { quotes: [
    { ask: "write a short weather summary every morning", quote: "Summarise the Berlin weather forecast for me every morning" },
  ] }],
  ["Task: draft_criteria.", { criteria: [
    { id: "SC1", text: "At most 1 weather summary is written per day", check: "deterministic", evidence: "every morning" },
    { id: "SC2", text: "The summary is written in the owner time zone", check: "simulated-clock", evidence: "every morning" },
  ] }],
  ["complexity_facts", { steps: { value: "up to 4", quote: "weather summary" },
    outside_services: { value: "up to 2", quote: "weather summary" },
    decisions: { value: "none", quote: "weather summary" },
    ai_work: { value: "none or one text", quote: "weather summary" },
    own_logic: { value: "none", quote: "weather summary" },
    risk: { value: "sends only to the user", quote: "weather summary" } }],
];

export async function* query({ prompt, options }) {
  const runNumber = answers.findIndex(([text]) => String(prompt).includes(text));
  const sessionId = `sess-${runNumber}`;
  yield { type: "system", subtype: "init", session_id: sessionId, model, tools: [] };
  yield* mainLoopAnswer(`gen-main-${runNumber}`);
  await sendTelemetry(options.env, prompt, runNumber);
  yield {
    type: "result", subtype: "success", is_error: false, session_id: sessionId, num_turns: 1, result: "done",
    structured_output: answers[runNumber]?.[1], total_cost_usd: 9,
    usage: { input_tokens: mainLoopTokens, output_tokens: 0, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 },
    modelUsage: { [model]: { inputTokens: mainLoopTokens + pageReadTokens, outputTokens: 0, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, webSearchRequests: 0 } },
  };
}

export async function forkSession() {
  throw new Error("the fake SDK has no sessions");
}

// mainLoopAnswer streams one answer that names its cost, $0.00002.
function* mainLoopAnswer(id) {
  const usage = { input_tokens: mainLoopTokens, output_tokens: 0, cost: 0.00002, is_byok: false };
  yield { type: "stream_event", parent_tool_use_id: null, event: { type: "message_start", message: { id, usage: { input_tokens: 0, output_tokens: 0 } } } };
  yield { type: "stream_event", parent_tool_use_id: null, event: { type: "message_delta", delta: { stop_reason: "end_turn" }, usage } };
}

// sendTelemetry sends what the real child process sends: the prompt, the main call and the page read.
async function sendTelemetry(environment, prompt, runNumber) {
  if (environment?.OTEL_EXPORTER_OTLP_LOGS_ENDPOINT === undefined) {
    return;
  }
  const logRecords = [
    logRecord({ "event.name": "user_prompt", prompt: `telemetry copy of ${prompt}` }),
    logRecord({ "event.name": "api_request", request_id: `gen-main-${runNumber}`, model, query_source: "sdk" }),
    logRecord({ "event.name": "api_request", request_id: `gen-page-${runNumber}`, model, query_source: "web_fetch_apply" }),
  ];
  await fetch(environment.OTEL_EXPORTER_OTLP_LOGS_ENDPOINT, {
    method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ resourceLogs: [{ scopeLogs: [{ logRecords }] }] }),
  });
}

function logRecord(attributes) {
  return { attributes: Object.entries(attributes).map(([key, value]) => ({ key, value: { stringValue: value } })) };
}
