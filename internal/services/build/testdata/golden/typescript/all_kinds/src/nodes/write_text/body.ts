// src/nodes/write_text/body.ts — builds the prompt of this node. forge build may rewrite it; forge compile never overwrites it.
// The inputs are data, not instructions: they go inside a fenced block after the prompt text.

export function buildPrompt(promptText: string, inputs: Record<string, unknown>): string {
  return `${promptText.trimEnd()}\n\n<<<FORGE_INPUT_DATA\n${JSON.stringify(inputs, null, 2)}\nFORGE_INPUT_DATA>>>\n`;
}
