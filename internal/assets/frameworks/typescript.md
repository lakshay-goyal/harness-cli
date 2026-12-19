# TypeScript (Node runtime)

## Strengths
- Forge's reference runtime: the workflow runs as a typed Node project with type stripping.
- Node 22.18 or newer runs `src/main.ts` directly; no build step is needed.
- All helpers (bindings, retries, approvals, effect gate, failure log) live in `src/runtime/` and `src/forge/`.

## Limits
- A model step is a plain model call; an agent must use the MCP connectors in `connectors.json`.
- The generated project is the source of truth: never edit generated node wrappers by hand.
- Browser or server frameworks are not included; long waits use the wait node.

## Official links
Version: 1 · Checked: 2026-12-18
- https://nodejs.org/docs/latest-v22.x/api/ — Node.js 22 documentation
- https://openrouter.ai/docs — OpenRouter API documentation

## Step mapping
- `trigger.schedule`: schedule metadata on the run; cron is in the workflow trigger.
- `action`: `runActionNode` calls the named connector; writes go through `performWrite`.
- `llm` / `text.write`: `runLlmNode` reads `prompts/<id>.md` and calls OpenRouter.
- `file.write`: writes the real path only in a live `--run-once` run; tests, proofs and simulations write `<state>/sandbox/files/<path>` instead. `http.read_each` and `text.format` need no model.
- `agent`: a body in `src/nodes/<id>/body.ts`; `code.custom`: source in `src/nodes/<id>/node.ts`.
- `check` / `branch` / `transform` / `map` / `wait` / `human` / `store`: the matching `run*Node` helper in `run_node.ts`.

## Correct example
```ts
// src/nodes/summarize/node.ts
export const definition: NodeDefinition = {
  id: "summarize", kind: "llm", effects: "none", inputs: { items: { node: "read", field: "items" } },
  replay: "unsafe", retry: { retryOn: ["429", "5xx", "timeout"], maxRetries: 2, backoff: "exponential" },
};
export async function run(context: NodeContext, inputs: Record<string, unknown>) {
  return runLlmNode(definition, context, inputs, buildPrompt);
}
```
