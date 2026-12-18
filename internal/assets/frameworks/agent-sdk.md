# Agent SDK

## Strengths
- Uses the Claude Agent SDK through OpenRouter with the key Forge saves.
- Agents run inside the Node engine, so approvals, checks and failure routes keep one implementation.
- Tool guard and step limits apply to every agent step.

## Limits
- Agents never receive send or write tools: they return data and the engine sends it after approval.
- Pinned `@anthropic-ai/claude-agent-sdk==0.3.332`, Node 22.18 or newer.
- Configure MCP servers in `connectors.json`; an unconfigured connector fails closed.
- A cheap model must support tools for `agent.task`; test it once per model with the bench and pick a tool-capable model until then.

## Official links
Version: 1 · Checked: 2026-12-18
- https://docs.claude.com/en/api/agent-sdk/overview — Anthropic Agent SDK documentation

## Step mapping
- `text.write` / `agent.task`: an agent run with no tools or with the listed MCP tools.
- `code.custom`: TypeScript source in the Node engine.
- `approval.ask`: the shared Node approval file.
- Other blocks use the Node runtime's shared helpers.
- The compiled project prints one JSON summary line from `node src/main.ts --run-once`.

## Correct example
```ts
// A text.write block passes the prompt to the model without tools.
const answer = await context.llm.complete({ prompt: inputs.prompt, maxTokens: 4096 });
return { text: answer.text };
```
